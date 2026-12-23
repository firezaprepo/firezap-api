package instance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

// ErrInvalidPresence is returned for a presence request that cannot work.
var ErrInvalidPresence = errors.New("invalid presence request")

const (
	// maxPresenceDuration bounds how long "typing…" may be shown by one request.
	maxPresenceDuration = 30 * time.Second
	// unreadPerChat and unreadChats bound the memory used to remember unread messages.
	unreadPerChat = 100
	unreadChats   = 2000
	// maxReadIDs bounds one chats/read request that names the messages itself.
	maxReadIDs = 100
)

// presenceStates are the chat states a caller may show.
var presenceStates = map[string]struct {
	state types.ChatPresence
	media types.ChatPresenceMedia
}{
	"composing": {types.ChatPresenceComposing, types.ChatPresenceMediaText},  // "typing…"
	"recording": {types.ChatPresenceComposing, types.ChatPresenceMediaAudio}, // "recording audio…"
	"paused":    {types.ChatPresencePaused, types.ChatPresenceMediaText},     // stop showing either
}

// presenceTimer remembers, per chat, the request that will clear "typing…", so a newer request
// replaces an older one instead of being cut short by it.
type presenceTimer struct {
	mu     sync.Mutex
	timers map[string]*time.Timer
}

func (p *presenceTimer) set(chat string, d time.Duration, f func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.timers == nil {
		p.timers = map[string]*time.Timer{}
	}
	if t, ok := p.timers[chat]; ok {
		t.Stop()
	}
	if d <= 0 {
		delete(p.timers, chat)
		return
	}
	var t *time.Timer
	t = time.AfterFunc(d, func() {
		p.mu.Lock()
		if p.timers[chat] == t {
			delete(p.timers, chat)
		}
		p.mu.Unlock()
		f()
	})
	p.timers[chat] = t
}

// SendPresence shows "typing…" or "recording audio…" in a chat, or stops showing it. With a
// duration, the state is cleared by itself when it ends (at most 30 s). It is not a message,
// so it does not count in the sending limits.
//
// WhatsApp only shows the state while the account is "online", and a linked device that stays
// online stops the phone's notifications. So the API goes online for the state and offline
// again when it is cleared.
func (m *Manager) SendPresence(ctx context.Context, id, to, state string, duration time.Duration) error {
	st, ok := presenceStates[strings.ToLower(strings.TrimSpace(state))]
	if !ok {
		return fmt.Errorf("%w: state must be composing, recording or paused", ErrInvalidPresence)
	}
	if duration < 0 || duration > maxPresenceDuration {
		return fmt.Errorf("%w: durationMs must be between 0 and %d", ErrInvalidPresence, maxPresenceDuration.Milliseconds())
	}
	jid, err := ParseRecipient(to)
	if err != nil {
		return err
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return err
	}
	if jid, err = m.recipient(ctx, rt, cli, jid); err != nil {
		return err
	}
	chat := jid.String()
	if st.state == types.ChatPresencePaused {
		rt.presence.set(chat, 0, nil)
		return m.clearPresence(ctx, cli, jid)
	}
	// Without a push name WhatsApp refuses the "online" presence; the chat state still works
	// for chats where the other person already sees us online, so that error is not fatal.
	_ = cli.SendPresence(ctx, types.PresenceAvailable)
	if err := cli.SendChatPresence(ctx, jid, st.state, st.media); err != nil {
		return err
	}
	if duration > 0 {
		rt.presence.set(chat, duration, func() {
			c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := m.clearPresence(c, cli, jid); err != nil {
				m.log.Debug("presence: could not clear", "instance", rt.rec.ID, "error", err)
			}
		})
	}
	return nil
}

func (m *Manager) clearPresence(ctx context.Context, cli *whatsmeow.Client, jid types.JID) error {
	err := cli.SendChatPresence(ctx, jid, types.ChatPresencePaused, types.ChatPresenceMediaText)
	_ = cli.SendPresence(ctx, types.PresenceUnavailable)
	return err
}

// unreadMsg is a received message not marked as read yet.
type unreadMsg struct {
	id     types.MessageID
	sender types.JID
	at     time.Time
}

// unreadBook remembers, in memory only, the messages received in each chat since it was last
// marked as read, so chats/read can mark a whole chat without the caller listing the ids. It is
// lost on restart: then only messages received afterwards are marked.
type unreadBook struct {
	mu    sync.Mutex
	chats map[string][]unreadMsg
}

func (b *unreadBook) add(chat string, msg unreadMsg) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.chats == nil || (len(b.chats) >= unreadChats && b.chats[chat] == nil) {
		b.chats = map[string][]unreadMsg{} // bounded memory: start over rather than grow forever
	}
	list := append(b.chats[chat], msg)
	if len(list) > unreadPerChat {
		list = list[len(list)-unreadPerChat:]
	}
	b.chats[chat] = list
}

// take returns and forgets the unread messages of a chat.
func (b *unreadBook) take(chat string) []unreadMsg {
	b.mu.Lock()
	defer b.mu.Unlock()
	list := b.chats[chat]
	delete(b.chats, chat)
	return list
}

// forget drops a chat: the number answered or read it on another device.
func (b *unreadBook) forget(chat string) {
	b.mu.Lock()
	delete(b.chats, chat)
	b.mu.Unlock()
}

// ReadRequest marks messages as read (blue ticks for the sender).
type ReadRequest struct {
	Chat string
	// MessageIDs, when given, are the messages to mark. Empty: every message received in the
	// chat since it was last marked (remembered in memory since the server started).
	MessageIDs []string
	// Participant is the sender of MessageIDs in a group ("sender" from message.received).
	Participant string
}

// MarkRead sends read receipts and returns how many messages were marked. It is not a message,
// so it does not count in the sending limits.
func (m *Manager) MarkRead(ctx context.Context, id string, req ReadRequest) (int, error) {
	if rt, ok := m.cloudRuntime(id); ok {
		if len(req.MessageIDs) > maxReadIDs {
			return 0, fmt.Errorf("%w: at most %d messageIds per request", ErrInvalidMessageRef, maxReadIDs)
		}
		return m.cloudMarkRead(ctx, rt, req)
	}
	chat, err := ParseRecipient(req.Chat)
	if err != nil {
		return 0, err
	}
	if len(req.MessageIDs) > maxReadIDs {
		return 0, fmt.Errorf("%w: at most %d messageIds per request", ErrInvalidMessageRef, maxReadIDs)
	}
	var list []unreadMsg
	if len(req.MessageIDs) > 0 {
		var sender types.JID
		if chat.Server == types.GroupServer {
			if strings.TrimSpace(req.Participant) == "" {
				return 0, fmt.Errorf("%w: participant is required to mark messages of a group", ErrInvalidMessageRef)
			}
			if sender, err = ParseRecipient(req.Participant); err != nil {
				return 0, err
			}
		}
		for _, mid := range req.MessageIDs {
			mid = strings.TrimSpace(mid)
			if !validMessageID(mid) {
				return 0, fmt.Errorf("%w: messageId %q is invalid", ErrInvalidMessageRef, mid)
			}
			list = append(list, unreadMsg{id: mid, sender: sender})
		}
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return 0, err
	}
	if chat.Server == types.DefaultUserServer && len(list) == 0 {
		// The unread messages are remembered under the chat id WhatsApp delivered them in,
		// which may be the other form of a Brazilian number or the LID.
		if canon, err := m.recipient(ctx, rt, cli, chat); err == nil {
			chat = canon
		}
	}
	if len(list) == 0 {
		list = rt.unread.take(chat.String())
		if len(list) == 0 {
			for _, form := range chatForms(ctx, cli, chat) {
				if list = rt.unread.take(form); len(list) > 0 {
					if j, err := types.ParseJID(form); err == nil {
						chat = j
					}
					break
				}
			}
		}
	} else {
		rt.unread.forget(chat.String())
	}
	if len(list) == 0 {
		return 0, nil
	}
	// One receipt per sender: in a group, each person's messages are marked separately.
	bySender := map[types.JID][]types.MessageID{}
	var order []types.JID
	for _, u := range list {
		if _, ok := bySender[u.sender]; !ok {
			order = append(order, u.sender)
		}
		bySender[u.sender] = append(bySender[u.sender], u.id)
	}
	now := time.Now()
	for _, s := range order {
		if err := cli.MarkRead(ctx, bySender[s], now, chat, s); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}
