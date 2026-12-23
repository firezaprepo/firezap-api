package instance

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.mau.fi/whatsmeow/types"

	"github.com/firezaprepo/firezap-api/internal/store"
)

// The send log keeps one line per message an instance sent or tried to send: the chat, the
// kind, where it came from and what happened to it, never the content. Delivery receipts move
// a line forward (sent → delivered → read → played).

// ErrSendLogOff is returned when the send log is turned off (SEND_LOG_DAYS=0).
var ErrSendLogOff = errors.New("the send log is off")

// ErrInvalidSendQuery is returned for a send log query that cannot work.
var ErrInvalidSendQuery = errors.New("invalid send log query")

// SendEntry is one line of the send log.
type SendEntry = store.SendEntry

// sendLogStore keeps the send log (store.Store).
type sendLogStore interface {
	LogSend(ctx context.Context, id string, e store.SendEntry) error
	UpdateSends(ctx context.Context, id string, messageIDs []string, status, errText string) error
	Sends(ctx context.Context, id string, q store.SendQuery) ([]store.SendEntry, string, error)
	PruneSendLog(ctx context.Context, before time.Time) (int64, error)
}

var sendStatuses = []string{"sent", "delivered", "read", "played", "failed", "blocked"}

const maxSendError = 500

type autoKey struct{}

// autoSend marks a send as an automatic reply of the API (the opt-out confirmation, the message
// after rejecting a call): it is logged as "auto" and does not check the opt-out list.
func autoSend(ctx context.Context) context.Context { return context.WithValue(ctx, autoKey{}, true) }

func isAuto(ctx context.Context) bool { v, _ := ctx.Value(autoKey{}).(bool); return v }

// WithSendLog keeps the send log for days days (0 turns it off).
func (m *Manager) WithSendLog(days int) *Manager {
	m.sendLogDays = days
	return m
}

func (m *Manager) sendLogOn() bool { return m.sendLog != nil && m.sendLogDays > 0 }

// logSend writes a line of the send log. It runs before the answer to the caller, so a receipt
// that arrives right away finds the line.
func (m *Manager) logSend(ctx context.Context, rt *runtime, e SendEntry) {
	if !m.sendLogOn() {
		return
	}
	e.Source = "api"
	if isAuto(ctx) {
		e.Source = "auto"
	}
	if e.Kind == "" {
		e.Kind = "other"
	}
	if utf8.RuneCountInString(e.Error) > maxSendError {
		e.Error = string([]rune(e.Error)[:maxSendError]) + "…"
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := m.sendLog.LogSend(wctx, rt.rec.ID, e); err != nil {
		m.log.Error("send log: record", "instance", rt.rec.ID, "error", err)
	}
}

// updateSends records a delivery status of messages, in the background.
func (m *Manager) updateSends(rt *runtime, ids []string, status, errText string) {
	if !m.sendLogOn() || len(ids) == 0 {
		return
	}
	id := rt.rec.ID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := m.sendLog.UpdateSends(ctx, id, ids, status, errText); err != nil {
			m.log.Error("send log: update status", "instance", id, "error", err)
		}
	}()
}

// SendQuery filters the send log: status, a chat (phone number or JID), the cursor of the next
// page and how many lines (1 to 200).
type SendQuery struct {
	Status string
	Chat   string
	Before string
	Limit  int
}

// SendList is a page of the send log.
type SendList struct {
	Sends []SendEntry `json:"sends"`
	Next  string      `json:"next,omitempty"`
}

// Sends returns a page of the send log, newest first.
func (m *Manager) Sends(ctx context.Context, id string, q SendQuery) (SendList, error) {
	rt, err := m.get(id)
	if err != nil {
		return SendList{}, err
	}
	if !m.sendLogOn() {
		return SendList{}, fmt.Errorf("%w: set SEND_LOG_DAYS to keep it", ErrSendLogOff)
	}
	sq := store.SendQuery{Status: strings.ToLower(strings.TrimSpace(q.Status)), Limit: q.Limit}
	if sq.Status != "" && !slices.Contains(sendStatuses, sq.Status) {
		return SendList{}, fmt.Errorf("%w: status must be one of %s", ErrInvalidSendQuery, strings.Join(sendStatuses, ", "))
	}
	if sq.Limit <= 0 {
		sq.Limit = 50
	}
	if sq.Limit > 200 {
		return SendList{}, fmt.Errorf("%w: limit is at most 200", ErrInvalidSendQuery)
	}
	if b := strings.TrimSpace(q.Before); b != "" {
		if sq.Before, err = strconv.ParseInt(b, 10, 64); err != nil || sq.Before <= 0 {
			return SendList{}, fmt.Errorf("%w: before must be the next value of the previous page", ErrInvalidSendQuery)
		}
	}
	if c := strings.TrimSpace(q.Chat); c != "" {
		if sq.Chats, err = m.sendChats(ctx, rt, c); err != nil {
			return SendList{}, err
		}
	}
	list, next, err := m.sendLog.Sends(ctx, rt.rec.ID, sq)
	if err != nil {
		return SendList{}, err
	}
	return SendList{Sends: list, Next: next}, nil
}

// sendChats returns the forms under which messages to a chat may be logged.
func (m *Manager) sendChats(ctx context.Context, rt *runtime, chat string) ([]string, error) {
	if rt.isCloud() {
		digits, err := cloudTarget(chat)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidSendQuery, err)
		}
		return optKeys(digits + "@" + types.DefaultUserServer), nil
	}
	jid, err := ParseRecipient(chat)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidSendQuery, err)
	}
	rt.mu.Lock()
	cli := rt.client
	rt.mu.Unlock()
	forms := chatForms(ctx, cli, jid)
	if len(forms) == 0 {
		return []string{jid.ToNonAD().String()}, nil // a group or a channel
	}
	var out []string
	for _, f := range forms {
		for _, k := range optKeys(f) {
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	return out, nil
}

// pruneSendLog forgets old lines every hour, for as long as the process runs.
func (m *Manager) pruneSendLog() {
	if !m.sendLogOn() {
		return
	}
	prune := func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		before := time.Now().Add(-time.Duration(m.sendLogDays) * 24 * time.Hour)
		if _, err := m.sendLog.PruneSendLog(ctx, before); err != nil {
			m.log.Error("send log: prune", "error", err)
		}
	}
	prune()
	for range time.Tick(time.Hour) {
		prune()
	}
}

// cloudKind is the kind of a Cloud API message for the send log.
func cloudKind(payload map[string]any) string {
	t, _ := payload["type"].(string)
	if t == "interactive" {
		if i, ok := payload["interactive"].(map[string]any); ok {
			switch i["type"] {
			case "button":
				return "buttons"
			case "list":
				return "list"
			}
		}
	}
	if t == "" {
		return "other"
	}
	return t
}
