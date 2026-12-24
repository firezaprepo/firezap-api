package httpapi

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/firezaprepo/firezap-api/internal/auth"
	"github.com/firezaprepo/firezap-api/internal/webhook"
)

// The global webhook and the live event monitor.
//
// The global webhook is set with the admin key and receives the events of every instance, in
// addition to each instance's own webhook: one receiver for a whole server, the way a platform
// that hosts many numbers needs it. The monitor streams the same events with Server-Sent
// Events, so they can be watched without a webhook at all.

// visible reports whether a key limited to some chats may see an event: those that name a chat
// must name an allowed one; the others (connection changes, for example) pass.
func visible(c caller, body []byte) bool {
	if c.full || len(c.chats) == 0 {
		return true
	}
	var env struct {
		Data struct {
			Chat     string `json:"chat"`
			ChatPn   string `json:"chatPn"`
			From     string `json:"from"`     // call.update
			Caller   string `json:"caller"`   // call.update
			CallerPn string `json:"callerPn"` // call.update
			Group    string `json:"group"`    // call.update in a group
		} `json:"data"`
	}
	if json.Unmarshal(body, &env) != nil {
		return false
	}
	d := env.Data
	switch {
	case d.Chat != "": // messages, receipts, group changes: the chat decides, not the sender
		return c.allowsAny(d.Chat, d.ChatPn)
	case d.Group != "": // a group call belongs to the group, whoever called
		return c.allows(d.Group)
	}
	return c.allowsAny(d.From, d.Caller, d.CallerPn)
}

// pingEvery keeps idle streams alive through proxies that close quiet connections.
const pingEvery = 25 * time.Second

// WithEvents gives the server the dispatcher behind the global webhook and the monitor.
func (s *Server) WithEvents(d *webhook.Dispatcher) *Server {
	s.hooks = d
	return s
}

// StopStreams ends every open event stream, so a shutdown does not wait for viewers to leave.
// Call it once, when the server shuts down.
func (s *Server) StopStreams() {
	s.stopOnce.Do(func() { close(s.stopping) })
}

func (s *Server) getGlobalWebhook(w http.ResponseWriter, r *http.Request) {
	t := s.hooks.Global()
	resp := map[string]any{"url": t.URL, "secretSet": t.Secret != ""}
	if c, err := s.store.Outbox().GlobalCounts(r.Context()); err == nil {
		resp["pending"], resp["failed"] = c.Pending, c.Failed
	} else {
		s.log.Error("global webhook counts", "error", err)
	}
	writeJSON(w, http.StatusOK, resp)
}

// setGlobalWebhook works like PUT /instances/{id}/webhook: an empty secret with a URL makes the
// server generate one, returned only this once; an empty URL turns the global webhook off.
func (s *Server) setGlobalWebhook(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL    string `json:"url"`
		Secret string `json:"secret"`
	}
	if !decode(w, r, &body) {
		return
	}
	body.URL = strings.TrimSpace(body.URL)
	given := strings.TrimSpace(body.Secret)
	secret := given
	if body.URL == "" {
		secret = ""
	} else {
		if err := webhook.ValidateURL(r.Context(), body.URL, s.policy, net.DefaultResolver.LookupNetIP); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if secret == "" {
			var err error
			if secret, err = auth.NewSecret(); err != nil {
				s.fail(w, err)
				return
			}
		}
	}
	if err := s.store.SetGlobalWebhook(r.Context(), body.URL, secret); err != nil {
		s.fail(w, err)
		return
	}
	s.hooks.SetGlobal(webhook.Target{URL: body.URL, Secret: secret})
	resp := map[string]any{"url": body.URL, "secretSet": secret != ""}
	if given == "" && secret != "" {
		resp["secret"] = secret
		resp["note"] = "Save the secret now: it is shown only once."
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) globalFailures(w http.ResponseWriter, r *http.Request) { s.listFailures(w, r, "") }

func (s *Server) globalFailuresAct(retry bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.actOnFailures(w, r, "", retry) }
}

// instanceEvents streams one instance's events; allEvents (admin) streams every instance's.
func (s *Server) instanceEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.manager.Get(id); err != nil {
		s.fail(w, err)
		return
	}
	s.stream(w, r, id)
}

func (s *Server) allEvents(w http.ResponseWriter, r *http.Request) { s.stream(w, r, "") }

// stream writes events as Server-Sent Events until the viewer leaves, falls too far behind or
// the server shuts down. Each event is "id: <n>", "event: <name>" and "data: <envelope>": the
// same JSON a webhook receives. ?history=0 skips the recent events sent first.
func (s *Server) stream(w http.ResponseWriter, r *http.Request, instanceID string) {
	rc := http.NewResponseController(w)
	// The server's write timeout would cut the stream after a few minutes.
	if err := rc.SetWriteDeadline(time.Time{}); err != nil {
		writeError(w, http.StatusInternalServerError, "streaming is not supported here")
		return
	}
	slot, ok := s.streams.take(auth.HashKey(auth.BearerToken(r.Header.Get("Authorization"))))
	if !ok {
		writeCode(w, http.StatusTooManyRequests, codeTooManyStreams, fmt.Sprintf("too many open event streams (at most %d per key and %d in all): close one first", maxStreamsPerKey, maxStreams))
		return
	}
	defer slot()
	past, ch, stop := s.hooks.Monitor().Subscribe(instanceID, r.URL.Query().Get("history") != "0")
	defer stop()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no") // nginx: do not hold the stream back
	w.WriteHeader(http.StatusOK)

	who := callerOf(r)
	send := func(ev webhook.MonitorEvent) error {
		if !visible(who, ev.Body) {
			return nil
		}
		// Event names are fixed words and the JSON has no line breaks, so each fits in one line.
		if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.Seq, ev.Event, ev.Body); err != nil {
			return err
		}
		return rc.Flush()
	}
	for _, ev := range past {
		if send(ev) != nil {
			return
		}
	}
	if _, err := fmt.Fprint(w, ": connected\n\n"); err != nil || rc.Flush() != nil {
		return
	}
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.stopping:
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if send(ev) != nil {
				return
			}
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		}
	}
}
