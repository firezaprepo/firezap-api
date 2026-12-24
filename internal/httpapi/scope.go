package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"go.mau.fi/whatsmeow/types"

	"github.com/firezaprepo/firezap-api/internal/auth"
	"github.com/firezaprepo/firezap-api/internal/instance"
	"github.com/firezaprepo/firezap-api/internal/store"
)

// Scoped keys (see store/keys.go): extra keys of an instance with less power than its own key.
//
//   - access "read": read the instance, its groups and contacts, check numbers, download media,
//     watch events.
//   - access "send": all of that, plus send, react, edit and delete messages, "typing…", mark
//     as read, and archive, pin, mute or mark a chat as unread.
//   - chats (optional): only these chats — phone numbers or group JIDs. Requests about any other
//     chat are refused, events of other chats are left out of the stream, and the group list
//     shows only the allowed groups.
//
// Everything else — connecting, unlinking, webhook, settings, changing groups, managing keys —
// needs the instance's own key or the admin key. A route missing from routeAccess is treated as
// "manage": a new route is closed to scoped keys until someone decides otherwise.

const (
	maxKeysPerInstance = 20
	maxKeyChats        = 100
	maxKeyYears        = 10
)

// routeAccess says what each instance route needs from a scoped key.
var routeAccess = map[string]string{
	"GET /instances/{id}":                          "read",
	"GET /instances/{id}/contacts/{jid}/photo":     "read",
	"POST /instances/{id}/contacts/check":          "read",
	"GET /instances/{id}/groups":                   "read",
	"GET /instances/{id}/groups/{jid}":             "read",
	"POST /instances/{id}/groups/invite-info":      "read",
	"GET /instances/{id}/communities/{jid}/groups": "read",
	"GET /instances/{id}/newsletters":              "read",
	"POST /instances/{id}/media/download":          "read",
	"GET /instances/{id}/events":                   "read",
	"GET /instances/{id}/labels":                   "read",
	"GET /instances/{id}/labels/{labelId}/chats":   "read",
	"GET /instances/{id}/chats/{jid}/labels":       "read",
	"GET /instances/{id}/templates":                "read",
	"GET /instances/{id}/profile":                  "read",
	"GET /instances/{id}/chats/{jid}":              "read",
	"GET /instances/{id}/blocklist":                "read",
	"GET /instances/{id}/privacy":                  "read",

	"POST /instances/{id}/messages/text":             "send",
	"POST /instances/{id}/messages/media":            "send",
	"POST /instances/{id}/messages/template":         "send",
	"POST /instances/{id}/messages/buttons":          "send",
	"POST /instances/{id}/messages/list":             "send",
	"POST /instances/{id}/messages/reaction":         "send",
	"POST /instances/{id}/messages/edit":             "send",
	"POST /instances/{id}/messages/delete":           "send",
	"POST /instances/{id}/messages/contact":          "send",
	"POST /instances/{id}/messages/location":         "send",
	"POST /instances/{id}/messages/poll":             "send",
	"POST /instances/{id}/chats/presence":            "send",
	"POST /instances/{id}/chats/read":                "send",
	"PATCH /instances/{id}/chats/{jid}":              "send",
	"POST /instances/{id}/labels/{labelId}/chats":    "send",
	"POST /instances/{id}/labels/{labelId}/messages": "send",
}

// chatBlind are read routes about every chat at once that cannot be narrowed to some chats: a
// key limited to chats may not use them.
var chatBlind = map[string]bool{
	"GET /instances/{id}/newsletters": true,
}

// caller is who made an instance request.
type caller struct {
	full   bool   // admin key or the instance's own key
	keyID  string // scoped key id
	access string // scoped: "read" or "send"
	chats  []string
}

type callerKey struct{}

func callerOf(r *http.Request) caller {
	if c, ok := r.Context().Value(callerKey{}).(caller); ok {
		return c
	}
	return caller{full: true} // routes that never see a scoped key
}

// can reports whether the caller may use a route that needs the given access.
func (c caller) can(need string) bool {
	if c.full {
		return true
	}
	switch need {
	case "read":
		return c.access == "read" || c.access == "send"
	case "send":
		return c.access == "send"
	}
	return false
}

// allows reports whether a chat (number, JID or LID) is within the key's chats.
func (c caller) allows(chat string) bool {
	if c.full || len(c.chats) == 0 {
		return true
	}
	for _, want := range c.chats {
		if sameChat(want, chat) {
			return true
		}
	}
	return false
}

// allowsAny is allows for an event or record that names its chat in several fields: one match
// is enough; nothing named passes (connection events, for example).
func (c caller) allowsAny(chats ...string) bool {
	if c.full || len(c.chats) == 0 {
		return true
	}
	named := false
	for _, ch := range chats {
		if ch == "" {
			continue
		}
		named = true
		if c.allows(ch) {
			return true
		}
	}
	return !named
}

// sameChat compares two ways of writing a chat: group, channel and LID JIDs exactly; phone
// numbers by their digits, with and without the Brazilian ninth digit.
func sameChat(a, b string) bool {
	na, nb := chatKey(a), chatKey(b)
	if na == "" || nb == "" {
		return false
	}
	if na == nb {
		return true
	}
	return phoneVariant(na) == nb
}

// chatKey reduces a chat to a comparable form: the digits of a phone number, or the lowercase
// JID of anything else. It reads the chat exactly as the routes do (instance.ParseRecipient), so
// what is checked is what is used: "551198765432.1@s.whatsapp.net" is the user 551198765432
// (WhatsApp reads ".1" as an agent), not 5511987654321. Anything the routes would refuse is "".
func chatKey(s string) string {
	jid, err := instance.ParseRecipient(strings.ToLower(strings.TrimSpace(s)))
	if err != nil || jid.User == "" {
		return ""
	}
	if jid.Server == types.DefaultUserServer || jid.Server == types.LegacyUserServer {
		for _, r := range jid.User {
			if r < '0' || r > '9' {
				return ""
			}
		}
		return jid.User
	}
	return jid.User + "@" + jid.Server
}

// phoneVariant is the same Brazilian mobile with or without the ninth digit ("" otherwise).
func phoneVariant(d string) string {
	if !strings.HasPrefix(d, "55") || strings.Contains(d, "@") {
		return ""
	}
	// Only mobiles: 9 + a number starting at 6–9. Landlines (2–5) never had the ninth digit,
	// and adding one to them would name somebody else's number.
	switch {
	case len(d) == 13 && d[4] == '9' && d[5] >= '6':
		return d[:4] + d[5:]
	case len(d) == 12 && d[4] >= '6':
		return d[:4] + "9" + d[4:]
	}
	return ""
}

// authorize checks a scoped key against the route it calls. It returns false after answering.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request, c caller) (*http.Request, bool) {
	if c.full {
		return r, true
	}
	need, ok := routeAccess[r.Pattern]
	if !ok {
		need = "manage"
	}
	if !c.can(need) {
		msg := "this key can only read"
		if c.access == "send" {
			msg = "this key can only read and send messages"
		}
		writeCode(w, http.StatusForbidden, codeKeyScope, msg)
		return r, false
	}
	if len(c.chats) == 0 {
		return r, true
	}
	if chatBlind[r.Pattern] {
		writeCode(w, http.StatusForbidden, codeKeyScope, "this key is limited to some chats and cannot list every chat")
		return r, false
	}
	if jid := r.PathValue("jid"); jid != "" && !c.allows(jid) {
		writeCode(w, http.StatusForbidden, codeKeyScope, "this key cannot reach this chat")
		return r, false
	}
	checking := r.Pattern == "POST /instances/{id}/contacts/check"
	if r.Method != http.MethodPost || (need != "send" && !checking) {
		return r, true
	}
	// Sends name their chat in the body ("to" or "chat"), and a number check its numbers. The
	// body is read here and put back.
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.mediaMax*2+maxBody))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
		return r, false
	}
	var target struct {
		To      string   `json:"to"`
		Chat    string   `json:"chat"`
		Numbers []string `json:"numbers"`
	}
	_ = json.Unmarshal(raw, &target)
	if checking {
		for _, n := range target.Numbers {
			if !c.allows(n) {
				writeCode(w, http.StatusForbidden, codeKeyScope, "this key cannot reach this chat: "+n)
				return r, false
			}
		}
	} else {
		chat := target.To
		if chat == "" {
			chat = target.Chat
		}
		if chat == "" {
			writeCode(w, http.StatusForbidden, codeKeyScope, "this key is limited to some chats: say which chat (\"to\" or \"chat\")")
			return r, false
		}
		if !c.allows(chat) {
			writeCode(w, http.StatusForbidden, codeKeyScope, "this key cannot reach this chat")
			return r, false
		}
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	r.ContentLength = int64(len(raw))
	return r, true
}

// scopedKey looks a token up among the scoped keys of an instance.
func (s *Server) scopedKey(ctx context.Context, token, instanceID string) (caller, bool) {
	k, err := s.store.KeyByHash(ctx, auth.HashKey(token))
	if err != nil || k.Instance != instanceID {
		return caller{}, false
	}
	go func(id string) {
		tctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := s.store.TouchKey(tctx, id); err != nil {
			s.log.Debug("record key use", "error", err)
		}
	}(k.ID)
	return caller{keyID: k.ID, access: k.Access, chats: k.Chats}, true
}

// ── Key management (instance's own key or admin key) ────────────────────────

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.manager.Get(id); err != nil {
		s.fail(w, err)
		return
	}
	keys, err := s.store.Keys(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys})
}

func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.manager.Get(id); err != nil {
		s.fail(w, err)
		return
	}
	var body struct {
		Name      string     `json:"name"`
		Access    string     `json:"access"`
		Chats     []string   `json:"chats"`
		ExpiresAt *time.Time `json:"expiresAt"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.ExpiresAt != nil {
		now := time.Now()
		if !body.ExpiresAt.After(now.Add(time.Minute)) || body.ExpiresAt.After(now.AddDate(maxKeyYears, 0, 0)) {
			writeError(w, http.StatusBadRequest, "expiresAt must be a future date and time (RFC 3339), at most 10 years ahead")
			return
		}
		utc := body.ExpiresAt.UTC().Truncate(time.Second)
		body.ExpiresAt = &utc
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" || utf8.RuneCountInString(body.Name) > maxNameLength {
		writeError(w, http.StatusBadRequest, "name is required (up to 80 characters)")
		return
	}
	if body.Access != "read" && body.Access != "send" {
		writeError(w, http.StatusBadRequest, `access must be "read" or "send"`)
		return
	}
	if len(body.Chats) > maxKeyChats {
		writeError(w, http.StatusBadRequest, "at most 100 chats per key")
		return
	}
	chats := []string{}
	seen := map[string]bool{}
	for _, c := range body.Chats {
		k := chatKey(c)
		if k == "" || len(k) > 128 {
			writeError(w, http.StatusBadRequest, "invalid chat: "+c)
			return
		}
		if !seen[k] {
			seen[k] = true
			chats = append(chats, k)
		}
	}
	key, err := auth.NewKey()
	if err != nil {
		s.fail(w, err)
		return
	}
	kid, err := auth.NewSecret()
	if err != nil {
		s.fail(w, err)
		return
	}
	rec := store.APIKey{ID: "k_" + kid[:12], Instance: id, Name: body.Name, Access: body.Access, Chats: chats,
		CreatedAt: time.Now().UTC(), ExpiresAt: body.ExpiresAt}
	err = s.store.CreateKey(r.Context(), rec, auth.HashKey(key), maxKeysPerInstance)
	if errors.Is(err, store.ErrTooManyKeys) {
		writeCode(w, http.StatusConflict, codeTooManyKeys, "this instance already has 20 keys: revoke one first")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"key":    rec,
		"apiKey": key,
		"note":   "Save the apiKey now: it is shown only once.",
	})
}

func (s *Server) deleteKey(w http.ResponseWriter, r *http.Request) {
	err := s.store.DeleteKey(r.Context(), r.PathValue("id"), r.PathValue("keyId"))
	if errors.Is(err, store.ErrKeyNotFound) {
		writeCode(w, http.StatusNotFound, codeKeyNotFound, "key not found")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}
