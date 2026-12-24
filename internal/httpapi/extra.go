package httpapi

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/firezaprepo/firezap-api/internal/instance"
)

// Routes added in v0.5: presence, read receipts, calls and settings, contact cards, profile
// photos, invite previews, communities and channels.

func shortCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 30*time.Second)
}

// ── Chats ───────────────────────────────────────────────────────────────────

func (s *Server) chatPresence(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To         string `json:"to"`
		State      string `json:"state"`
		DurationMs int    `json:"durationMs"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := shortCtx(r)
	defer cancel()
	err := s.manager.SendPresence(ctx, r.PathValue("id"), body.To, body.State, time.Duration(body.DurationMs)*time.Millisecond)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"sent": true})
}

func (s *Server) chatRead(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Chat        string   `json:"chat"`
		MessageIDs  []string `json:"messageIds"`
		Participant string   `json:"participant"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := shortCtx(r)
	defer cancel()
	n, err := s.manager.MarkRead(ctx, r.PathValue("id"), instance.ReadRequest{
		Chat: body.Chat, MessageIDs: body.MessageIDs, Participant: body.Participant,
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"marked": n})
}

// ── Contact cards ───────────────────────────────────────────────────────────

func (s *Server) sendContact(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To       string                 `json:"to"`
		Contacts []instance.ContactCard `json:"contacts"`
		ReplyTo  *replyBody             `json:"replyTo"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	sent, err := s.manager.SendContacts(ctx, r.PathValue("id"), body.To, body.Contacts, body.ReplyTo.quote())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sent)
}

// ── Profile photos ──────────────────────────────────────────────────────────

func (s *Server) contactPhoto(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := shortCtx(r)
	defer cancel()
	preview := r.URL.Query().Get("preview")
	p, err := s.manager.Photo(ctx, r.PathValue("id"), r.PathValue("jid"), preview == "1" || strings.EqualFold(preview, "true"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) groupPhoto(remove bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		var data []byte
		if !remove {
			var body struct {
				URL    string `json:"url"`
				Base64 string `json:"base64"`
			}
			if !decodeLimit(w, r, &body, s.mediaMax*4/3+64<<10) {
				return
			}
			var ok bool
			if data, ok = s.fileFromBody(ctx, w, body.URL, body.Base64); !ok {
				return
			}
		}
		if err := s.manager.SetGroupPhoto(ctx, r.PathValue("id"), r.PathValue("jid"), data); err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"updated": true})
	}
}

// fileFromBody reads a file given as a URL or as base64 (plain or a data: URL). On failure it
// has already answered the request.
func (s *Server) fileFromBody(ctx context.Context, w http.ResponseWriter, rawURL, b64 string) ([]byte, bool) {
	rawURL, b64 = strings.TrimSpace(rawURL), strings.TrimSpace(b64)
	if (rawURL == "") == (b64 == "") {
		writeError(w, http.StatusBadRequest, "send the file in exactly one of url or base64")
		return nil, false
	}
	if b64 != "" {
		if strings.HasPrefix(b64, "data:") {
			_, rest, ok := strings.Cut(b64, ",")
			if !ok {
				writeError(w, http.StatusBadRequest, "base64 data URL must look like data:<mimetype>;base64,<data>")
				return nil, false
			}
			b64 = rest
		}
		data, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "base64 is not valid")
			return nil, false
		}
		if int64(len(data)) > s.mediaMax {
			s.fail(w, instance.ErrMediaTooLarge)
			return nil, false
		}
		return data, true
	}
	data, _, err := s.fetchMedia(ctx, rawURL)
	var fe errFetch
	switch {
	case errors.As(err, &fe):
		writeError(w, http.StatusBadRequest, fe.msg)
		return nil, false
	case err != nil:
		s.fail(w, err)
		return nil, false
	}
	return data, true
}

// ── Calls and settings ──────────────────────────────────────────────────────

func (s *Server) rejectCall(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CallID string `json:"callId"`
		From   string `json:"from"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := shortCtx(r)
	defer cancel()
	if err := s.manager.RejectCall(ctx, r.PathValue("id"), body.From, body.CallID); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"rejected": true})
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	st, err := s.manager.GetSettings(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// putSettings changes only the fields sent: {"rejectCalls": true} keeps the current message.
func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RejectCalls       *bool     `json:"rejectCalls"`
		RejectCallMessage *string   `json:"rejectCallMessage"`
		OptOut            *bool     `json:"optOut"`
		OptOutWords       *[]string `json:"optOutWords"`
		OptOutReply       *string   `json:"optOutReply"`
		OptInWords        *[]string `json:"optInWords"`
		OptInReply        *string   `json:"optInReply"`
	}
	if !decode(w, r, &body) {
		return
	}
	cur, err := s.manager.GetSettings(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if body.RejectCalls != nil {
		cur.RejectCalls = *body.RejectCalls
	}
	if body.RejectCallMessage != nil {
		cur.RejectCallMessage = *body.RejectCallMessage
	}
	if body.OptOut != nil {
		cur.OptOut = *body.OptOut
	}
	if body.OptOutWords != nil {
		cur.OptOutWords = *body.OptOutWords
	}
	if body.OptOutReply != nil {
		cur.OptOutReply = *body.OptOutReply
	}
	if body.OptInWords != nil {
		cur.OptInWords = *body.OptInWords
	}
	if body.OptInReply != nil {
		cur.OptInReply = *body.OptInReply
	}
	st, err := s.manager.SetSettings(r.Context(), r.PathValue("id"), cur)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// ── Invite preview and communities ──────────────────────────────────────────

func (s *Server) groupInviteInfo(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Link string `json:"link"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := s.groupCtx(r)
	defer cancel()
	g, err := s.manager.InviteInfo(ctx, r.PathValue("id"), body.Link)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) createCommunity(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := s.groupCtx(r)
	defer cancel()
	g, err := s.manager.CreateCommunity(ctx, r.PathValue("id"), body.Name, body.Description)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, g)
}

func (s *Server) communityGroups(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.groupCtx(r)
	defer cancel()
	gs, err := s.manager.CommunityGroups(ctx, r.PathValue("id"), r.PathValue("jid"))
	if err != nil {
		s.fail(w, err)
		return
	}
	// A key limited to some chats sees only the subgroups among them, as in GET /groups.
	if c := callerOf(r); !c.full && len(c.chats) > 0 {
		kept := gs[:0]
		for _, g := range gs {
			if c.allows(g.JID) {
				kept = append(kept, g)
			}
		}
		gs = kept
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": gs})
}

func (s *Server) communityLink(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string   `json:"action"`
		Groups []string `json:"groups"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := s.groupCtx(r)
	defer cancel()
	res, err := s.manager.LinkGroups(ctx, r.PathValue("id"), r.PathValue("jid"), body.Action, body.Groups)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": res})
}

// ── Channels ────────────────────────────────────────────────────────────────

func (s *Server) listNewsletters(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := shortCtx(r)
	defer cancel()
	ns, err := s.manager.Newsletters(ctx, r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"newsletters": ns})
}
