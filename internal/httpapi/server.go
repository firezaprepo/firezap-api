// Package httpapi exposes the REST API.
//
// Authentication: "Authorization: Bearer <key>". Admin routes need the admin key (FZ_ADMIN_KEY);
// instance routes accept the admin key or the key of that instance.
package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	qrcode "github.com/skip2/go-qrcode"
	"golang.org/x/sync/semaphore"

	"github.com/firezaprepo/firezap-api/internal/auth"
	"github.com/firezaprepo/firezap-api/internal/docsite"
	"github.com/firezaprepo/firezap-api/internal/instance"
	"github.com/firezaprepo/firezap-api/internal/store"
	"github.com/firezaprepo/firezap-api/internal/webhook"
)

// Version is the API version reported by the root endpoint.
const Version = "0.18.0"

// whatsappRetryAfter is the wait, in seconds, suggested when WhatsApp itself rate limits.
const whatsappRetryAfter = 60

const (
	maxBody       = 1 << 20 // 1 MB
	maxTextLength = 4096
	maxNameLength = 80
)

// Server holds the HTTP handlers.
type Server struct {
	adminKey string
	manager  *instance.Manager
	store    *store.Store
	policy   webhook.AddressPolicy
	fetcher  *http.Client // downloads media URLs under the same address policy as webhooks
	mediaMax int64
	log      *slog.Logger

	publicURL string       // PUBLIC_URL: the address clients use (may differ behind a proxy)
	panelHost string       // host of PANEL_URL: its "/" opens the dashboard
	dashboard http.Handler // nil: no dashboard

	memory    *semaphore.Weighted // memory for large bodies (limits.go)
	memBudget int64
	guard     authGuard   // blocks addresses that keep sending wrong keys
	streams   streamSlots // open event streams

	hooks    *webhook.Dispatcher // global webhook and event monitor (nil: routes not served)
	routes   http.Handler        // the router without request logging, for MCP tool calls
	stopping chan struct{}       // closed by StopStreams
	stopOnce sync.Once
}

// WithDashboard serves the web dashboard at /dashboard/ and, on panelHost, at "/".
func (s *Server) WithDashboard(h http.Handler, panelHost string) *Server {
	s.dashboard, s.panelHost = h, strings.ToLower(panelHost)
	return s
}

// New creates the server. mediaMax is the largest attachment, in bytes, sent or downloaded.
func New(adminKey string, manager *instance.Manager, st *store.Store, policy webhook.AddressPolicy, mediaMax int64, log *slog.Logger) *Server {
	s := &Server{adminKey: adminKey, manager: manager, store: st, policy: policy,
		fetcher: webhook.SafeClient(time.Minute, policy), mediaMax: mediaMax, log: log,
		stopping: make(chan struct{})}
	return s.WithMediaMemory(defaultMediaMemory)
}

// Handler returns the router with every route.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.root)
	if s.dashboard != nil {
		mux.Handle("GET /dashboard/", s.dashboard)
		mux.Handle("GET /dashboard", http.RedirectHandler("/dashboard/", http.StatusMovedPermanently))
	}
	mux.Handle("GET /docs/", docsite.Handler())
	mux.Handle("GET /docs", http.RedirectHandler("/docs/", http.StatusMovedPermanently))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("POST /instances", s.admin(s.createInstance))
	mux.HandleFunc("GET /instances", s.admin(s.listInstances))
	mux.HandleFunc("DELETE /instances/{id}", s.admin(s.deleteInstance))
	mux.HandleFunc("POST /instances/{id}/key", s.admin(s.rotateKey))

	mux.HandleFunc("GET /instances/{id}", s.inst(s.getInstance))
	mux.HandleFunc("POST /instances/{id}/connect", s.inst(s.connect))
	mux.HandleFunc("GET /instances/{id}/qr", s.inst(s.qr))
	mux.HandleFunc("POST /instances/{id}/pair", s.inst(s.pair))
	mux.HandleFunc("POST /instances/{id}/logout", s.inst(s.logout))
	mux.HandleFunc("GET /instances/{id}/webhook", s.inst(s.getWebhook))
	mux.HandleFunc("PUT /instances/{id}/webhook", s.inst(s.setWebhook))
	mux.HandleFunc("GET /instances/{id}/webhook/failures", s.inst(s.webhookFailures))
	mux.HandleFunc("POST /instances/{id}/webhook/failures/retry", s.inst(s.webhookFailuresAct(true)))
	mux.HandleFunc("POST /instances/{id}/webhook/failures/discard", s.inst(s.webhookFailuresAct(false)))
	mux.HandleFunc("POST /instances/{id}/messages/text", s.inst(s.sendText))
	mux.HandleFunc("POST /instances/{id}/messages/media", s.inst(s.sendMedia))
	mux.HandleFunc("POST /instances/{id}/messages/reaction", s.inst(s.sendReaction))
	mux.HandleFunc("POST /instances/{id}/messages/edit", s.inst(s.editMessage))
	mux.HandleFunc("POST /instances/{id}/messages/delete", s.inst(s.deleteMessage))
	mux.HandleFunc("POST /instances/{id}/messages/contact", s.inst(s.sendContact))
	mux.HandleFunc("POST /instances/{id}/messages/location", s.inst(s.sendLocation))
	mux.HandleFunc("POST /instances/{id}/messages/poll", s.inst(s.sendPoll))
	mux.HandleFunc("POST /instances/{id}/status", s.inst(s.postStatus))
	mux.HandleFunc("DELETE /instances/{id}/status/{messageId}", s.inst(s.deleteStatus))
	mux.HandleFunc("GET /instances/{id}/profile", s.inst(s.getProfile))
	mux.HandleFunc("PUT /instances/{id}/profile", s.inst(s.putProfile))
	mux.HandleFunc("PUT /instances/{id}/profile/photo", s.inst(s.profilePhoto(false)))
	mux.HandleFunc("DELETE /instances/{id}/profile/photo", s.inst(s.profilePhoto(true)))
	mux.HandleFunc("POST /instances/{id}/contacts/check", s.inst(s.checkNumbers))
	mux.HandleFunc("GET /instances/{id}/contacts/{jid}/photo", s.inst(s.contactPhoto))
	mux.HandleFunc("POST /instances/{id}/chats/presence", s.inst(s.chatPresence))
	mux.HandleFunc("POST /instances/{id}/chats/read", s.inst(s.chatRead))
	mux.HandleFunc("GET /instances/{id}/chats/{jid}", s.inst(s.getChat))
	mux.HandleFunc("PATCH /instances/{id}/chats/{jid}", s.inst(s.updateChat))
	mux.HandleFunc("DELETE /instances/{id}/chats/{jid}", s.inst(s.deleteChat))
	mux.HandleFunc("GET /instances/{id}/blocklist", s.inst(s.listBlocked))
	mux.HandleFunc("PUT /instances/{id}/blocklist/{jid}", s.inst(s.setBlocked(true)))
	mux.HandleFunc("DELETE /instances/{id}/blocklist/{jid}", s.inst(s.setBlocked(false)))
	mux.HandleFunc("GET /instances/{id}/privacy", s.inst(s.getPrivacy))
	mux.HandleFunc("PUT /instances/{id}/privacy", s.inst(s.putPrivacy))
	mux.HandleFunc("POST /instances/{id}/calls/reject", s.inst(s.rejectCall))
	mux.HandleFunc("GET /instances/{id}/keys", s.inst(s.listKeys))
	mux.HandleFunc("POST /instances/{id}/keys", s.inst(s.createKey))
	mux.HandleFunc("DELETE /instances/{id}/keys/{keyId}", s.inst(s.deleteKey))
	mux.HandleFunc("GET /instances/{id}/labels", s.inst(s.listLabels))
	mux.HandleFunc("POST /instances/{id}/labels", s.inst(s.createLabel))
	mux.HandleFunc("POST /instances/{id}/labels/sync", s.inst(s.syncLabels))
	mux.HandleFunc("PUT /instances/{id}/labels/{labelId}", s.inst(s.editLabel))
	mux.HandleFunc("DELETE /instances/{id}/labels/{labelId}", s.inst(s.deleteLabel))
	mux.HandleFunc("GET /instances/{id}/labels/{labelId}/chats", s.inst(s.labelChats))
	mux.HandleFunc("POST /instances/{id}/labels/{labelId}/chats", s.inst(s.labelChat))
	mux.HandleFunc("POST /instances/{id}/labels/{labelId}/messages", s.inst(s.labelMessage))
	mux.HandleFunc("GET /instances/{id}/chats/{jid}/labels", s.inst(s.chatLabels))
	mux.HandleFunc("GET /instances/{id}/settings", s.inst(s.getSettings))
	mux.HandleFunc("PUT /instances/{id}/settings", s.inst(s.putSettings))
	mux.HandleFunc("GET /instances/{id}/optouts", s.inst(s.listOptOuts))
	mux.HandleFunc("POST /instances/{id}/optouts", s.inst(s.addOptOut))
	mux.HandleFunc("DELETE /instances/{id}/optouts/{chat}", s.inst(s.removeOptOut))
	mux.HandleFunc("GET /instances/{id}/sends", s.inst(s.listSends))

	mux.HandleFunc("GET /instances/{id}/groups", s.inst(s.listGroups))
	mux.HandleFunc("POST /instances/{id}/groups", s.inst(s.createGroup))
	mux.HandleFunc("POST /instances/{id}/groups/join", s.inst(s.joinGroup))
	mux.HandleFunc("GET /instances/{id}/groups/{jid}", s.inst(s.getGroup))
	mux.HandleFunc("PATCH /instances/{id}/groups/{jid}", s.inst(s.updateGroup))
	mux.HandleFunc("POST /instances/{id}/groups/{jid}/participants", s.inst(s.groupParticipants))
	mux.HandleFunc("GET /instances/{id}/groups/{jid}/invite", s.inst(s.groupInvite(false)))
	mux.HandleFunc("POST /instances/{id}/groups/{jid}/invite/reset", s.inst(s.groupInvite(true)))
	mux.HandleFunc("POST /instances/{id}/groups/{jid}/leave", s.inst(s.leaveGroup))
	mux.HandleFunc("PUT /instances/{id}/groups/{jid}/photo", s.inst(s.groupPhoto(false)))
	mux.HandleFunc("DELETE /instances/{id}/groups/{jid}/photo", s.inst(s.groupPhoto(true)))
	mux.HandleFunc("POST /instances/{id}/groups/invite-info", s.inst(s.groupInviteInfo))
	mux.HandleFunc("POST /instances/{id}/communities", s.inst(s.createCommunity))
	mux.HandleFunc("GET /instances/{id}/communities/{jid}/groups", s.inst(s.communityGroups))
	mux.HandleFunc("POST /instances/{id}/communities/{jid}/groups", s.inst(s.communityLink))
	mux.HandleFunc("GET /instances/{id}/newsletters", s.inst(s.listNewsletters))
	mux.HandleFunc("POST /instances/{id}/media/download", s.inst(s.downloadMedia))
	mux.HandleFunc("GET /instances/{id}/cloud", s.inst(s.getCloud))
	mux.HandleFunc("PUT /instances/{id}/cloud", s.inst(s.putCloud))
	mux.HandleFunc("DELETE /instances/{id}/cloud", s.inst(s.deleteCloud))
	mux.HandleFunc("POST /instances/{id}/messages/template", s.inst(s.sendTemplate))
	mux.HandleFunc("POST /instances/{id}/messages/buttons", s.inst(s.sendButtons))
	mux.HandleFunc("POST /instances/{id}/messages/list", s.inst(s.sendList))
	mux.HandleFunc("GET /instances/{id}/templates", s.inst(s.listTemplates))
	mux.HandleFunc("POST /instances/{id}/templates", s.inst(s.createTemplate))
	mux.HandleFunc("PUT /instances/{id}/templates/{template}", s.inst(s.editTemplate))
	mux.HandleFunc("DELETE /instances/{id}/templates/{template}", s.inst(s.deleteTemplate))
	// Meta calls these (no API key: the GET checks the verify token, the POST the signature).
	mux.HandleFunc("GET /cloud/{id}/webhook", s.cloudVerify)
	mux.HandleFunc("POST /cloud/{id}/webhook", s.cloudWebhook)

	if s.hooks != nil {
		mux.HandleFunc("GET /webhook", s.admin(s.getGlobalWebhook))
		mux.HandleFunc("PUT /webhook", s.admin(s.setGlobalWebhook))
		mux.HandleFunc("GET /webhook/failures", s.admin(s.globalFailures))
		mux.HandleFunc("POST /webhook/failures/retry", s.admin(s.globalFailuresAct(true)))
		mux.HandleFunc("POST /webhook/failures/discard", s.admin(s.globalFailuresAct(false)))
		mux.HandleFunc("GET /events", s.admin(s.allEvents))
		mux.HandleFunc("GET /instances/{id}/events", s.inst(s.instanceEvents))
	}

	mux.HandleFunc("GET /metrics", s.admin(s.metrics))
	mux.HandleFunc("POST /mcp", s.mcp)
	mux.HandleFunc("GET /mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "this MCP server answers POST requests only (no event stream)")
	})

	s.routes = mux

	return s.logRequests(jsonFallback(mux))
}

func (s *Server) root(w http.ResponseWriter, r *http.Request) {
	if s.dashboard != nil && s.panelHost != "" && strings.EqualFold(hostOnly(r.Host), s.panelHost) {
		http.Redirect(w, r, "/dashboard/", http.StatusFound)
		return
	}
	resp := map[string]string{"name": "FireZAP API", "version": Version, "docs": "/docs/"}
	if s.publicURL != "" {
		resp["url"] = s.publicURL
		resp["docs"] = s.publicURL + "/docs/"
	}
	writeJSON(w, http.StatusOK, resp)
}

// ── Authentication ──────────────────────────────────────────────────────────

func (s *Server) admin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.refuseBlocked(w, r) {
			return
		}
		if !auth.Equal(auth.BearerToken(r.Header.Get("Authorization")), s.adminKey) {
			s.authFailed(r)
			writeError(w, http.StatusUnauthorized, "invalid or missing admin key")
			return
		}
		s.guard.ok(clientAddr(r))
		next(w, r)
	}
}

func (s *Server) inst(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := auth.BearerToken(r.Header.Get("Authorization"))
		if token == "" {
			writeError(w, http.StatusUnauthorized, "missing API key")
			return
		}
		if s.refuseBlocked(w, r) {
			return
		}
		// A right key: note the address as trusted and take memory for a large body.
		pass := func(r *http.Request, c *caller) {
			s.guard.ok(clientAddr(r))
			release, ok := s.holdMemory(w, r)
			if !ok {
				return
			}
			defer release()
			if c != nil {
				var allowed bool
				if r, allowed = s.authorize(w, r, *c); !allowed {
					return
				}
			}
			next(w, r)
		}
		if auth.Equal(token, s.adminKey) {
			pass(r, nil)
			return
		}
		id := r.PathValue("id")
		rec, err := s.store.GetByKeyHash(r.Context(), auth.HashKey(token))
		if err == nil && rec.ID == id {
			pass(r, nil)
			return
		}
		// Not the instance's own key: maybe one of its scoped keys. The same answer for "unknown
		// key" and "key of another instance": never reveal which instances exist to someone
		// holding a different key.
		c, ok := s.scopedKey(r.Context(), token, id)
		if !ok {
			s.authFailed(r)
			writeError(w, http.StatusUnauthorized, "invalid API key for this instance")
			return
		}
		pass(r.WithContext(context.WithValue(r.Context(), callerKey{}, c)), &c)
	}
}

// ── Handlers ────────────────────────────────────────────────────────────────

func (s *Server) createInstance(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if !decode(w, r, &body) {
		return
	}
	body.ID = strings.TrimSpace(strings.ToLower(body.ID))
	body.Name = strings.TrimSpace(body.Name)
	if !auth.ValidInstanceID(body.ID) {
		writeError(w, http.StatusBadRequest, "id must have 3 to 40 lowercase letters, digits or hyphens")
		return
	}
	if body.Name == "" {
		body.Name = body.ID
	}
	if utf8.RuneCountInString(body.Name) > maxNameLength {
		writeError(w, http.StatusBadRequest, "name is too long")
		return
	}
	info, key, err := s.manager.Create(r.Context(), body.ID, body.Name)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"instance": info,
		"apiKey":   key,
		"note":     "Save the apiKey now: it is shown only once.",
	})
}

func (s *Server) listInstances(w http.ResponseWriter, r *http.Request) {
	list := s.manager.List()
	counts := s.webhookCounts(r.Context())
	for i := range list {
		c := counts[list[i].ID]
		list[i].Webhook = &c
	}
	writeJSON(w, http.StatusOK, map[string]any{"instances": list})
}

// webhookCounts reads the outbox counters; on error the instances are shown without them.
func (s *Server) webhookCounts(ctx context.Context) map[string]webhook.Counts {
	counts, err := s.store.Outbox().Counts(ctx)
	if err != nil {
		s.log.Error("read webhook outbox counts", "error", err)
		return map[string]webhook.Counts{}
	}
	return counts
}

// instanceCounts is webhookCounts for one instance: a single indexed query instead of a scan of
// the whole outbox, since it runs on every GET of an instance.
func (s *Server) instanceCounts(ctx context.Context, id string) webhook.Counts {
	c, err := s.store.Outbox().CountsFor(ctx, id)
	if err != nil {
		s.log.Error("read webhook outbox counts", "error", err)
	}
	return c
}

// rotateKey replaces the instance's API key (admin only). The new key is shown only once. With
// {"revokeKeys": true} the instance's scoped keys are revoked too: after a leak, whoever held the
// old key may have created scoped keys of their own. The body is optional.
func (s *Server) rotateKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RevokeKeys bool `json:"revokeKeys"`
	}
	if !decodeOptional(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	key, err := s.manager.RotateKey(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	resp := map[string]any{
		"apiKey": key,
		"note":   "Save the apiKey now: it is shown only once. The previous key no longer works.",
	}
	if body.RevokeKeys {
		n, err := s.store.DeleteKeys(r.Context(), id)
		if err != nil {
			// The new key is already in place: say so, or it would be lost.
			s.log.Error("revoke scoped keys after rotation", "instance", id, "error", err)
			resp["note"] = "Save the apiKey now: it is shown only once. The previous key no longer works, but the scoped keys could not be revoked: delete them one by one."
			resp["revokedKeys"] = 0
			writeJSON(w, http.StatusOK, resp)
			return
		}
		resp["revokedKeys"] = n
		resp["note"] = "Save the apiKey now: it is shown only once. The previous key and every scoped key no longer work."
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) getInstance(w http.ResponseWriter, r *http.Request) {
	info, err := s.manager.Get(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	c := s.instanceCounts(r.Context(), info.ID)
	info.Webhook = &c
	if !callerOf(r).full {
		// A limited key does not manage the webhook nor the settings: it does not see them
		// either (GET /webhook already needs the full key).
		info.WebhookURL, info.Settings = "", instance.Settings{}
		raw, _ := json.Marshal(info)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		delete(out, "settings")
		writeJSON(w, http.StatusOK, out)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) deleteInstance(w http.ResponseWriter, r *http.Request) {
	if err := s.manager.Delete(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) connect(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.manager.Connect(id); err != nil {
		s.fail(w, err)
		return
	}
	info, _ := s.manager.Get(id)
	writeJSON(w, http.StatusAccepted, info)
}

func (s *Server) qr(w http.ResponseWriter, r *http.Request) {
	q, err := s.manager.QR(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	resp := map[string]any{"status": q.Status}
	if q.Code != "" {
		resp["code"] = q.Code
		resp["expiresAt"] = q.ExpiresAt
		if png, err := qrcode.Encode(q.Code, qrcode.Medium, 512); err == nil {
			resp["image"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) pair(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Phone string `json:"phone"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	code, err := s.manager.Pair(ctx, r.PathValue("id"), body.Phone)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"code": code,
		"hint": "On the phone: WhatsApp > Linked devices > Link a device > Link with phone number instead.",
	})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if err := s.manager.Logout(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": string(instance.StatusLoggedOut)})
}

// WithPublicURL sets the address clients use to reach the API (PUBLIC_URL), shown by "/" and
// the dashboard. Empty: they use the address the request came to.
func (s *Server) WithPublicURL(u string) *Server {
	s.publicURL = strings.TrimRight(u, "/")
	return s
}

// getWebhook shows where the instance sends its events, like GET /webhook for the global one.
// The secret itself is never shown: only whether there is one.
func (s *Server) getWebhook(w http.ResponseWriter, r *http.Request) {
	url, hasSecret, err := s.manager.Webhook(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	c := s.instanceCounts(r.Context(), r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]any{"url": url, "secretSet": hasSecret, "pending": c.Pending, "failed": c.Failed})
}

func (s *Server) setWebhook(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL    string `json:"url"`
		Secret string `json:"secret"`
	}
	if !decode(w, r, &body) {
		return
	}
	body.URL = strings.TrimSpace(body.URL)
	if body.URL != "" {
		if err := webhook.ValidateURL(r.Context(), body.URL, s.policy, net.DefaultResolver.LookupNetIP); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	given := strings.TrimSpace(body.Secret)
	secret, err := s.manager.SetWebhook(r.Context(), r.PathValue("id"), body.URL, given)
	if err != nil {
		s.fail(w, err)
		return
	}
	// The secret is returned only when the server generated it (shown once, like an API key).
	// A secret sent by the caller is never echoed back: responses end up in proxy, terminal
	// and integration logs.
	resp := map[string]any{"url": body.URL, "secretSet": secret != ""}
	if given == "" && secret != "" {
		resp["secret"] = secret
		resp["note"] = "Save the secret now: it is shown only once."
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) sendText(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To       string       `json:"to"`
		Text     string       `json:"text"`
		ReplyTo  *replyBody   `json:"replyTo"`
		Mentions mentionsBody `json:"mentions"`
	}
	if !decode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Text) == "" {
		writeError(w, http.StatusBadRequest, "text is required")
		return
	}
	if utf8.RuneCountInString(body.Text) > maxTextLength {
		writeError(w, http.StatusBadRequest, "text is too long (max 4096 characters)")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	sent, err := s.manager.SendText(ctx, r.PathValue("id"), body.To, body.Text, body.ReplyTo.quote(), instance.Mentions(body.Mentions))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sent)
}

// refBody points to an existing message with the values of its message.received event.
type refBody struct {
	Chat        string `json:"chat"`
	MessageID   string `json:"messageId"`
	FromMe      bool   `json:"fromMe"`
	Participant string `json:"participant"`
}

func (b refBody) ref() instance.MessageRef {
	return instance.MessageRef{Chat: b.Chat, MessageID: strings.TrimSpace(b.MessageID), FromMe: b.FromMe, Participant: b.Participant}
}

// mentionsBody is "mentions": the string "all" (every member of the group) or a list of the
// phone numbers or LIDs of members.
type mentionsBody instance.Mentions

func (b *mentionsBody) UnmarshalJSON(data []byte) error {
	var all string
	if err := json.Unmarshal(data, &all); err == nil {
		if strings.EqualFold(strings.TrimSpace(all), "all") {
			*b = mentionsBody{All: true}
			return nil
		}
		return errors.New(`mentions must be "all" or a list of numbers`)
	}
	var numbers []string
	if err := json.Unmarshal(data, &numbers); err != nil {
		return errors.New(`mentions must be "all" or a list of numbers`)
	}
	*b = mentionsBody{Numbers: numbers}
	return nil
}

// replyBody makes a text or media message a reply ("replyTo").
type replyBody struct {
	MessageID   string `json:"messageId"`
	FromMe      bool   `json:"fromMe"`
	Participant string `json:"participant"`
	Text        string `json:"text"` // shown inside the reply bubble
}

func (b *replyBody) quote() *instance.Quote {
	if b == nil {
		return nil
	}
	return &instance.Quote{MessageID: strings.TrimSpace(b.MessageID), FromMe: b.FromMe, Participant: b.Participant, Text: b.Text}
}

func (s *Server) sendReaction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		refBody
		Emoji string `json:"emoji"`
	}
	if !decode(w, r, &body) {
		return
	}
	s.sent(w, r, func(ctx context.Context) (string, error) {
		return s.manager.SendReaction(ctx, r.PathValue("id"), instance.Reaction{MessageRef: body.ref(), Emoji: body.Emoji})
	})
}

func (s *Server) editMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Chat      string `json:"chat"`
		MessageID string `json:"messageId"`
		Text      string `json:"text"`
	}
	if !decode(w, r, &body) {
		return
	}
	s.sent(w, r, func(ctx context.Context) (string, error) {
		return s.manager.EditText(ctx, r.PathValue("id"), body.Chat, strings.TrimSpace(body.MessageID), body.Text)
	})
}

func (s *Server) deleteMessage(w http.ResponseWriter, r *http.Request) {
	var body refBody
	if !decode(w, r, &body) {
		return
	}
	s.sent(w, r, func(ctx context.Context) (string, error) {
		return s.manager.DeleteMessage(ctx, r.PathValue("id"), body.ref())
	})
}

// sent runs a send with the usual time limit and answers with the new message id.
func (s *Server) sent(w http.ResponseWriter, r *http.Request, send func(context.Context) (string, error)) {
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	id, err := send(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}

func (s *Server) checkNumbers(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Numbers []string `json:"numbers"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res, err := s.manager.CheckNumbers(ctx, r.PathValue("id"), body.Numbers)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"numbers": res})
}

// ── Helpers ─────────────────────────────────────────────────────────────────

func (s *Server) fail(w http.ResponseWriter, err error) {
	var limited *instance.RateLimitError
	switch {
	case errors.As(err, &limited):
		// Nothing was sent: the caller can retry after the given number of seconds.
		secs := int(math.Ceil(limited.RetryAfter.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeCodeWith(w, http.StatusTooManyRequests, codeRateLimited, limited.Reason, map[string]any{"retryAfter": secs})
	case errors.Is(err, store.ErrNotFound):
		writeCode(w, http.StatusNotFound, codeInstanceNotFound, "instance not found")
	case errors.Is(err, instance.ErrLabelsSyncing):
		w.Header().Set("Retry-After", "60")
		writeCodeWith(w, http.StatusConflict, codeLabelsSyncing, err.Error(), map[string]any{"retryAfter": 60})
	default:
		if status, code, ok := failStatus(err); ok {
			if status == http.StatusBadGateway {
				s.log.Warn("send failed", "error", err)
			}
			writeCode(w, status, code, err.Error())
			return
		}
		if errors.Is(err, context.DeadlineExceeded) {
			writeCode(w, http.StatusGatewayTimeout, codeTimeout, "the operation timed out: "+err.Error())
			return
		}
		if s.cloudFail(w, err) {
			return
		}
		if status, msg, ok := whatsappStatus(err); ok {
			code := whatsappCode(err, status)
			if status == http.StatusTooManyRequests {
				// WhatsApp does not say how long; a minute is what it usually takes to let go.
				w.Header().Set("Retry-After", strconv.Itoa(whatsappRetryAfter))
				writeCodeWith(w, status, code, msg, map[string]any{"retryAfter": whatsappRetryAfter})
				return
			}
			writeCode(w, status, code, msg)
			return
		}
		s.log.Error("request failed", "error", err)
		writeCode(w, http.StatusInternalServerError, codeInternal, "internal error")
	}
}

// failStatus maps the errors of the instance package to a status and a code. Errors that are
// not here are WhatsApp's own (whatsappStatus), Meta's (cloudFail) or unexpected (500).
func failStatus(err error) (int, string, bool) {
	for _, m := range failCodes {
		for _, e := range m.errs {
			if errors.Is(err, e) {
				return m.status, m.code, true
			}
		}
	}
	return 0, "", false
}

var failCodes = []struct {
	status int
	code   string
	errs   []error
}{
	{http.StatusConflict, codeInstanceExists, []error{instance.ErrExists}},
	{http.StatusConflict, codeNotConnected, []error{instance.ErrNotConnected}},
	{http.StatusConflict, codeAlreadyLinked, []error{instance.ErrAlreadyLinked}},
	{http.StatusConflict, codeCloudUnsupported, []error{instance.ErrCloudUnsupported}},
	{http.StatusConflict, codeCloudOnly, []error{instance.ErrNotCloud}},
	{http.StatusConflict, codeOptedOut, []error{instance.ErrOptedOut}},
	{http.StatusConflict, codeSendLogOff, []error{instance.ErrSendLogOff}},
	{http.StatusConflict, codeCloudLocked, []error{instance.ErrCloudLocked}},
	{http.StatusBadRequest, codeMessageNotRemembered, []error{instance.ErrMessageNotRemembered}},
	{http.StatusBadRequest, codeCallNotRemembered, []error{instance.ErrCallNotRemembered}},
	{http.StatusBadRequest, codeInvalidRequest, []error{
		instance.ErrCloudConfig, instance.ErrInvalidTemplate, instance.ErrInvalidInteractive,
		instance.ErrInvalidOptOut, instance.ErrInvalidLocation, instance.ErrInvalidPoll,
		instance.ErrInvalidStatus, instance.ErrInvalidProfile, instance.ErrInvalidSendQuery,
		instance.ErrInvalidChatChange, instance.ErrInvalidPrivacy, instance.ErrInvalidRecipient,
		instance.ErrInvalidMedia, instance.ErrInvalidReaction, instance.ErrInvalidMessageRef,
		instance.ErrInvalidGroup, instance.ErrOverLimit, instance.ErrInvalidPresence,
		instance.ErrInvalidCall, instance.ErrInvalidContact, instance.ErrInvalidMention,
		instance.ErrInvalidLabel,
	}},
	{http.StatusNotFound, codeNotOptedOut, []error{instance.ErrNotOptedOut}},
	{http.StatusNotFound, codeLabelNotFound, []error{instance.ErrLabelNotFound}},
	{http.StatusNotFound, codeNoPhoto, []error{instance.ErrNoPhoto}},
	{http.StatusForbidden, codePhotoHidden, []error{instance.ErrPhotoHidden}},
	{http.StatusUnprocessableEntity, codeOutsideWindow, []error{instance.ErrOutsideWindow}},
	{http.StatusUnprocessableEntity, codeNotOnWhatsApp, []error{instance.ErrNotOnWhatsApp}},
	{http.StatusRequestEntityTooLarge, codeTooLarge, []error{instance.ErrMediaTooLarge}},
	{http.StatusBadGateway, codeSendFailed, []error{instance.ErrSendFailed}},
	{http.StatusGone, codeMediaGone, []error{instance.ErrMediaGone}},
}

// hostOnly drops the port from a Host header.
func hostOnly(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		return host
	}
	return h
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	return decodeLimit(w, r, dst, maxBody)
}

// decodeOptional is decode for a body that may be left out: an empty body keeps dst as it is.
func decodeOptional(w http.ResponseWriter, r *http.Request, dst any) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
		return false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return true
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	return decode(w, r, dst)
}

func decodeLimit(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+jsonProblem(err))
		return false
	}
	return true
}

// jsonProblem says what is wrong with a JSON body, naming the field when there is one.
func jsonProblem(err error) string {
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	switch {
	case errors.Is(err, io.EOF):
		return "the body is empty"
	case errors.As(err, &syntax):
		return fmt.Sprintf("malformed JSON at byte %d", syntax.Offset)
	case errors.As(err, &typ) && typ.Field != "":
		return fmt.Sprintf("%q must be %s", clip(typ.Field), jsonKind(typ.Type))
	case errors.As(err, &typ):
		return "the body must be " + jsonKind(typ.Type)
	}
	if f, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return "unknown field " + clip(f)
	}
	return "malformed JSON"
}

func jsonKind(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		return "a string"
	case reflect.Bool:
		return "true or false"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "a whole number"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Slice, reflect.Array:
		return "a list"
	case reflect.Map, reflect.Struct:
		return "an object"
	}
	return "of another type"
}

// clip keeps what the caller sent short in an error message.
func clip(s string) string {
	if r := []rune(s); len(r) > 64 {
		return string(r[:64]) + "…"
	}
	return s
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the connection (event streams flush and lift the
// write timeout through it).
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		// The Authorization header is never logged.
		s.log.Debug("http", "method", r.Method, "path", r.URL.Path, "status", rec.status, "ms", time.Since(start).Milliseconds())
	})
}
