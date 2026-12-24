package instance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// sentRetention is how long the chat of this number's own messages is remembered. WhatsApp
// accepts edits for about 15 minutes and deletions for about 2 days, so 3 days covers both.
const sentRetention = 72 * time.Hour

// sentStore remembers which chat this number's own messages went to (store.Store).
type sentStore interface {
	RememberSent(ctx context.Context, id, messageID, chat string) error
	SentChat(ctx context.Context, id, messageID string) (chat string, ok bool, err error)
	PruneSent(ctx context.Context, before time.Time) (int64, error)
}

// rememberSent records, in the background, the chat a message of this number went to: sent by
// the API or typed on the phone.
func (m *Manager) rememberSent(rt *runtime, messageID, chat string) {
	if m.sent == nil || messageID == "" || chat == "" {
		return
	}
	id := rt.rec.ID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := m.sent.RememberSent(ctx, id, messageID, chat); err != nil {
			m.log.Error("sent messages: record", "instance", id, "error", err)
		}
	}()
}

// ErrMessageNotRemembered is a message given only by its id that this number did not send in
// the last days: the caller has to say the chat. It is also an ErrInvalidMessageRef.
var ErrMessageNotRemembered = errors.New("chat is required")

// errUnknownMessage explains why a message given only by its id cannot be found.
func errUnknownMessage() error {
	return fmt.Errorf("%w: %w — the message is not one this number sent in the last %d days",
		ErrInvalidMessageRef, ErrMessageNotRemembered, int(sentRetention.Hours()/24))
}

// sentChat returns the chat of a message this number sent recently.
func (m *Manager) sentChat(ctx context.Context, id, messageID string) (string, error) {
	if m.sent == nil || !validMessageID(messageID) {
		return "", errUnknownMessage()
	}
	chat, ok, err := m.sent.SentChat(ctx, id, messageID)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errUnknownMessage()
	}
	return chat, nil
}

// fillRef completes a reference given only by message id: when the chat is missing, the message
// must be one this number sent, so its chat is looked up and it is marked as its own.
func (m *Manager) fillRef(ctx context.Context, id string, r *MessageRef) error {
	if strings.TrimSpace(r.Chat) != "" {
		return nil
	}
	chat, err := m.sentChat(ctx, id, r.MessageID)
	if err != nil {
		return err
	}
	r.Chat, r.FromMe, r.Participant = chat, true, ""
	return nil
}

// pruneSent forgets old sent messages every hour, for as long as the process runs.
func (m *Manager) pruneSent() {
	if m.sent == nil {
		return
	}
	prune := func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := m.sent.PruneSent(ctx, time.Now().Add(-sentRetention)); err != nil {
			m.log.Error("sent messages: prune", "error", err)
		}
	}
	prune()
	for range time.Tick(time.Hour) {
		prune()
	}
}
