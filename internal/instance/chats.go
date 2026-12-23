package instance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	wastore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// Organizing chats: archive, pin, mute, mark as unread and delete. Like labels, these live in
// the account's app state: the API changes them by sending patches, as the phone does, and
// changes made on the phone arrive as chat.update events. They only touch the number's own
// devices: the other person sees nothing.

// ErrInvalidChatChange is a chat change that cannot be made.
var ErrInvalidChatChange = errors.New("invalid chat change")

// maxMuteHours bounds a timed mute (a year); without hours a mute lasts forever.
const maxMuteHours = 24 * 365

// ChatState is how a chat is organized on the number's devices.
type ChatState struct {
	Chat     string `json:"chat"`
	ChatPn   string `json:"chatPn,omitempty"`
	Archived bool   `json:"archived"`
	Pinned   bool   `json:"pinned"`
	Muted    bool   `json:"muted"`
	// MutedUntil is when a timed mute ends; empty while muted forever or not muted.
	MutedUntil *time.Time `json:"mutedUntil,omitempty"`
}

// ChatChange changes how a chat is organized; nil fields keep their value.
type ChatChange struct {
	Archived *bool
	Pinned   *bool
	Muted    *bool
	// MuteHours, with Muted true, ends the mute after that many hours (1 to 8760).
	MuteHours *int
	// Unread true marks the chat as unread on the number's devices (the badge); false marks
	// it as read there. Neither sends read receipts: that is chats/read.
	Unread *bool
}

func checkChatChange(c ChatChange) error {
	if c.Archived == nil && c.Pinned == nil && c.Muted == nil && c.MuteHours == nil && c.Unread == nil {
		return fmt.Errorf("%w: send archived, pinned, muted or unread", ErrInvalidChatChange)
	}
	if c.MuteHours != nil {
		if c.Muted == nil || !*c.Muted {
			return fmt.Errorf("%w: muteHours goes with muted: true", ErrInvalidChatChange)
		}
		if *c.MuteHours < 1 || *c.MuteHours > maxMuteHours {
			return fmt.Errorf("%w: muteHours must be 1 to %d (leave it out to mute forever)", ErrInvalidChatChange, maxMuteHours)
		}
	}
	if c.Archived != nil && *c.Archived && c.Pinned != nil && *c.Pinned {
		return fmt.Errorf("%w: an archived chat cannot be pinned", ErrInvalidChatChange)
	}
	return nil
}

// chatPatches are the app state patches of a change, in the order they are sent: archiving
// first (it unpins), then pinning, muting and the unread mark.
func chatPatches(target types.JID, c ChatChange) []appstate.PatchInfo {
	var out []appstate.PatchInfo
	if c.Archived != nil {
		out = append(out, appstate.BuildArchive(target, *c.Archived, time.Time{}, nil))
	}
	if c.Pinned != nil {
		out = append(out, appstate.BuildPin(target, *c.Pinned))
	}
	if c.Muted != nil {
		var d time.Duration
		if c.MuteHours != nil {
			d = time.Duration(*c.MuteHours) * time.Hour
		}
		out = append(out, appstate.BuildMute(target, *c.Muted, d))
	}
	if c.Unread != nil {
		out = append(out, appstate.BuildMarkChatAsRead(target, !*c.Unread, time.Time{}, nil))
	}
	return out
}

// mutedState turns WhatsApp's "muted until" into muted and, for a timed mute, its end.
func mutedState(until time.Time, now time.Time) (bool, *time.Time) {
	switch {
	case until.IsZero() || !until.After(now):
		return false, nil
	case !until.Before(wastore.MutedForever) || until.Year() >= 9999:
		return true, nil
	}
	u := until.UTC()
	return true, &u
}

// muteEnd reads the end of a mute from a mute action (-1 or none: forever).
func muteEnd(ms int64) *time.Time {
	if ms <= 0 {
		return nil
	}
	t := time.UnixMilli(ms).UTC()
	if t.Year() >= 9999 {
		return nil
	}
	return &t
}

// deviceClient is the client of a Web instance, connected or not (local state can be read
// offline).
func (m *Manager) deviceClient(id string) (*runtime, *whatsmeow.Client, error) {
	rt, err := m.get(id)
	if err != nil {
		return nil, nil, err
	}
	rt.mu.Lock()
	cli, isCloud := rt.client, rt.cloud != nil
	rt.mu.Unlock()
	if isCloud {
		return nil, nil, ErrCloudUnsupported
	}
	if cli == nil || cli.Store == nil || cli.Store.ID == nil {
		return nil, nil, ErrNotConnected
	}
	return rt, cli, nil
}

// chatJID checks that a chat can be organized: a private chat or a group.
func chatJID(chat string) (types.JID, error) {
	jid, err := ParseRecipient(chat)
	if err != nil {
		return jid, err
	}
	switch jid.Server {
	case types.DefaultUserServer, types.HiddenUserServer, types.GroupServer:
		return jid.ToNonAD(), nil
	}
	return jid, fmt.Errorf("%w: only private chats and groups can be organized", ErrInvalidRecipient)
}

// readChatState reads the state WhatsApp keeps for a chat, under any of its forms.
func readChatState(ctx context.Context, cli *whatsmeow.Client, jid types.JID) ChatState {
	forms := labelChatForms(ctx, cli, jid)
	st := ChatState{Chat: forms[0]}
	if cli.Store.ChatSettings != nil {
		for _, f := range forms {
			fj, err := types.ParseJID(f)
			if err != nil {
				continue
			}
			s, err := cli.Store.ChatSettings.GetChatSettings(ctx, fj)
			if err != nil || !s.Found {
				continue
			}
			st.Chat = f
			st.Archived, st.Pinned = s.Archived, s.Pinned
			st.Muted, st.MutedUntil = mutedState(s.MutedUntil, time.Now())
			break
		}
	}
	if cj, err := types.ParseJID(st.Chat); err == nil {
		if pn := phoneJID(ctx, lidsOf(cli), cj, types.JID{}); pn != "" && pn != st.Chat {
			st.ChatPn = pn
		}
	}
	return st
}

// ChatState reads how a chat is organized: archived, pinned, muted.
func (m *Manager) ChatState(ctx context.Context, id, chat string) (ChatState, error) {
	jid, err := chatJID(chat)
	if err != nil {
		return ChatState{}, err
	}
	_, cli, err := m.deviceClient(id)
	if err != nil {
		return ChatState{}, err
	}
	return readChatState(ctx, cli, jid), nil
}

// UpdateChat archives, pins, mutes or marks a chat as unread, and returns its state after.
func (m *Manager) UpdateChat(ctx context.Context, id, chat string, c ChatChange) (ChatState, error) {
	if err := checkChatChange(c); err != nil {
		return ChatState{}, err
	}
	if _, err := chatJID(chat); err != nil {
		return ChatState{}, err
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return ChatState{}, err
	}
	target, err := m.appStateTarget(ctx, rt, cli, chat, "only private chats and groups can be organized")
	if err != nil {
		return ChatState{}, err
	}
	for _, p := range chatPatches(target, c) {
		err := m.lookupPaced(ctx, rt, 1, func() error { return cli.SendAppState(ctx, p) })
		if err != nil {
			return ChatState{}, err
		}
	}
	st := readChatState(ctx, cli, target)
	// The local copy follows WhatsApp's answer; say what was asked even if it is late.
	if c.Archived != nil {
		st.Archived = *c.Archived
		if *c.Archived {
			st.Pinned = false
		}
	}
	if c.Pinned != nil {
		st.Pinned = *c.Pinned
	}
	if c.Muted != nil {
		st.Muted, st.MutedUntil = *c.Muted, nil
		if *c.Muted && c.MuteHours != nil {
			u := time.Now().Add(time.Duration(*c.MuteHours) * time.Hour).UTC().Truncate(time.Second)
			st.MutedUntil = &u
		}
	}
	return st, nil
}

// DeleteChat deletes a chat from the number's devices (not for the other person). With media,
// the files it received are deleted from the phone too.
func (m *Manager) DeleteChat(ctx context.Context, id, chat string, media bool) (ChatState, error) {
	if _, err := chatJID(chat); err != nil {
		return ChatState{}, err
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return ChatState{}, err
	}
	target, err := m.appStateTarget(ctx, rt, cli, chat, "only private chats and groups can be deleted")
	if err != nil {
		return ChatState{}, err
	}
	err = m.lookupPaced(ctx, rt, 1, func() error {
		return cli.SendAppState(ctx, appstate.BuildDeleteChat(target, time.Time{}, nil, media))
	})
	if err != nil {
		return ChatState{}, err
	}
	rt.unread.forget(target.String())
	out := ChatState{Chat: target.String()}
	if pn := phoneJID(ctx, lidsOf(cli), target, types.JID{}); pn != "" && pn != out.Chat {
		out.ChatPn = pn
	}
	return out, nil
}

// handleChatSetting reports chats organized on another device as chat.update.
func (m *Manager) handleChatSetting(rt *runtime, cli *whatsmeow.Client, evt any) {
	var jid types.JID
	var at time.Time
	data := map[string]any{}
	switch e := evt.(type) {
	case *events.Archive:
		if e.FromFullSync {
			return
		}
		jid, at = e.JID, e.Timestamp
		data["archived"] = e.Action.GetArchived()
	case *events.Pin:
		if e.FromFullSync {
			return
		}
		jid, at = e.JID, e.Timestamp
		data["pinned"] = e.Action.GetPinned()
	case *events.Mute:
		if e.FromFullSync {
			return
		}
		jid, at = e.JID, e.Timestamp
		data["muted"] = e.Action.GetMuted()
		if e.Action.GetMuted() {
			if u := muteEnd(e.Action.GetMuteEndTimestamp()); u != nil {
				data["mutedUntil"] = u
			}
		}
	case *events.MarkChatAsRead:
		if e.FromFullSync {
			return
		}
		jid, at = e.JID, e.Timestamp
		data["unread"] = !e.Action.GetRead()
	case *events.DeleteChat:
		if e.FromFullSync {
			return
		}
		jid, at = e.JID, e.Timestamp
		data["deleted"] = true
		rt.unread.forget(jid.ToNonAD().String())
	case *events.ClearChat:
		if e.FromFullSync {
			return
		}
		jid, at = e.JID, e.Timestamp
		data["cleared"] = true
	default:
		return
	}
	chat := jid.ToNonAD()
	data["chat"] = chat.String()
	if pn := phoneJID(context.Background(), lidsOf(cli), chat, types.JID{}); pn != "" && pn != chat.String() {
		data["chatPn"] = pn
	}
	if !at.IsZero() {
		data["timestamp"] = at.UTC()
	}
	m.emit(rt, "chat.update", data)
}
