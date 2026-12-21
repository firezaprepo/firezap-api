package instance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/firezaprepo/firezap-api/internal/store"
)

// ErrInvalidCall is returned for a call request that cannot work.
var ErrInvalidCall = errors.New("invalid call request")

// maxRejectMessage bounds the text sent to a caller after an automatic rejection.
const maxRejectMessage = 1000

// Settings are the per-instance options (see store.Settings).
type Settings = store.Settings

// GetSettings returns the per-instance options.
func (m *Manager) GetSettings(id string) (Settings, error) {
	rt, err := m.get(id)
	if err != nil {
		return Settings{}, err
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.rec.Settings, nil
}

// SetSettings changes the per-instance options.
func (m *Manager) SetSettings(ctx context.Context, id string, s Settings) (Settings, error) {
	s.RejectCallMessage = strings.TrimSpace(s.RejectCallMessage)
	if utf8.RuneCountInString(s.RejectCallMessage) > maxRejectMessage {
		return Settings{}, fmt.Errorf("%w: rejectCallMessage is too long (max %d characters)", ErrInvalidCall, maxRejectMessage)
	}
	rt, err := m.get(id)
	if err != nil {
		return Settings{}, err
	}
	if err := m.store.SetSettings(ctx, id, s); err != nil {
		return Settings{}, err
	}
	rt.mu.Lock()
	rt.rec.Settings = s
	rt.mu.Unlock()
	return s, nil
}

// RejectCall declines an incoming call. from is "from" of the call.update event.
func (m *Manager) RejectCall(ctx context.Context, id, from, callID string) error {
	callID = strings.TrimSpace(callID)
	if callID == "" || len(callID) > 128 {
		return fmt.Errorf("%w: callId is required", ErrInvalidCall)
	}
	jid, err := ParseRecipient(from)
	if err != nil {
		return err
	}
	_, cli, err := m.connected(id)
	if err != nil {
		return err
	}
	return cli.RejectCall(ctx, jid, callID)
}

// isVideoOffer tells whether a call offer is a video call.
func isVideoOffer(n *waBinary.Node) bool {
	if n == nil {
		return false
	}
	_, ok := n.GetOptionalChildByTag("video")
	return ok
}

// callData is the common part of every call.update event.
func callData(ctx context.Context, lids lidLookup, meta types.BasicCallMeta, status string) map[string]any {
	caller := meta.CallCreator
	if caller.IsEmpty() {
		caller = meta.From
	}
	d := map[string]any{
		"callId":    meta.CallID,
		"status":    status,
		"from":      meta.From.ToNonAD().String(),
		"caller":    jidString(caller),
		"callerPn":  phoneJID(ctx, lids, caller, meta.CallCreatorAlt),
		"timestamp": meta.Timestamp.UTC(),
	}
	if !meta.GroupJID.IsEmpty() {
		d["group"] = meta.GroupJID.String()
	}
	return d
}

// handleCall turns call events into call.update and declines calls when the instance is set to.
func (m *Manager) handleCall(rt *runtime, evt any) {
	rt.mu.Lock()
	cli, settings := rt.client, rt.rec.Settings
	rt.mu.Unlock()
	ctx, lids := context.Background(), lidsOf(cli)
	switch e := evt.(type) {
	case *events.CallOffer:
		d := callData(ctx, lids, e.BasicCallMeta, "offer")
		d["video"] = isVideoOffer(e.Data)
		reject := settings.RejectCalls && cli != nil && e.GroupJID.IsEmpty()
		m.log.Info("calls: incoming call", "instance", rt.rec.ID, "callId", e.CallID,
			"rejectCalls", settings.RejectCalls, "group", !e.GroupJID.IsEmpty(), "autoReject", reject)
		if reject {
			d["autoRejected"] = true
			go m.autoReject(rt, e.BasicCallMeta, settings.RejectCallMessage, d["callerPn"])
		}
		m.emit(rt, "call.update", d)
	case *events.CallOfferNotice: // a group call, or a call announced to the other devices
		d := callData(ctx, lids, e.BasicCallMeta, "offer")
		d["video"] = e.Media == "video"
		d["isGroup"] = e.Type == "group"
		m.emit(rt, "call.update", d)
	case *events.CallAccept:
		m.emit(rt, "call.update", callData(ctx, lids, e.BasicCallMeta, "accept"))
	case *events.CallReject:
		m.emit(rt, "call.update", callData(ctx, lids, e.BasicCallMeta, "reject"))
	case *events.CallTerminate:
		d := callData(ctx, lids, e.BasicCallMeta, "terminate")
		if e.Reason != "" {
			d["reason"] = e.Reason
		}
		m.emit(rt, "call.update", d)
	}
}

// autoReject declines a call and, when a message is set, tells the caller why. The message goes
// through the send queue and limits like any other.
func (m *Manager) autoReject(rt *runtime, meta types.BasicCallMeta, message string, callerPn any) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	rt.mu.Lock()
	cli := rt.client
	rt.mu.Unlock()
	if cli == nil {
		return
	}
	if err := cli.RejectCall(ctx, meta.From, meta.CallID); err != nil {
		m.log.Warn("calls: automatic rejection failed", "instance", rt.rec.ID, "error", err)
		return
	}
	m.log.Info("calls: rejected automatically", "instance", rt.rec.ID, "callId", meta.CallID)
	if message == "" {
		return
	}
	to := meta.From.ToNonAD()
	if pn, _ := callerPn.(string); pn != "" {
		if j, err := types.ParseJID(pn); err == nil {
			to = j // reply to the phone number when WhatsApp told it
		}
	}
	// The caller reached out first: answering them is not a first contact.
	m.markChats(rt, chatForms(ctx, cli, to)...)
	if _, err := m.paced(ctx, rt, cli, to, &waE2E.Message{Conversation: proto.String(message)}); err != nil {
		m.log.Warn("calls: message after rejection not sent", "instance", rt.rec.ID, "error", err)
	}
}
