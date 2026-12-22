package instance

import (
	"context"
	"errors"
	"testing"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func TestDescribeDropsPlumbing(t *testing.T) {
	// The first half of a group message: only the sender-key distribution part.
	skdm := &waE2E.Message{
		SenderKeyDistributionMessage: &waE2E.SenderKeyDistributionMessage{GroupID: proto.String("123@g.us")},
		MessageContextInfo:           &waE2E.MessageContextInfo{},
	}
	if d := Describe(skdm); d.Deliver {
		t.Fatalf("sender-key part delivered: %+v", d)
	}
	// The same, but carrying the text: delivered once, as text.
	withText := &waE2E.Message{
		SenderKeyDistributionMessage: &waE2E.SenderKeyDistributionMessage{GroupID: proto.String("123@g.us")},
		Conversation:                 proto.String("oi"),
	}
	if d := Describe(withText); !d.Deliver || d.Kind != "text" || d.Text != "oi" {
		t.Fatalf("text with sender-key part: %+v", d)
	}
	// Key share / history-sync notice: dropped.
	keyShare := &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_APP_STATE_SYNC_KEY_SHARE.Enum()}}
	if d := Describe(keyShare); d.Deliver {
		t.Fatalf("key share delivered: %+v", d)
	}
}

func TestDescribeRevokeAndEdit(t *testing.T) {
	revoke := &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Type: waE2E.ProtocolMessage_REVOKE.Enum(),
		Key:  &waCommon.MessageKey{ID: proto.String("3EB0AAA")},
	}}
	if d := Describe(revoke); !d.Deliver || d.Kind != "revoke" || d.Target != "3EB0AAA" {
		t.Fatalf("revoke: %+v", d)
	}
	edit := &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Type:          waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
		Key:           &waCommon.MessageKey{ID: proto.String("3EB0BBB")},
		EditedMessage: &waE2E.Message{Conversation: proto.String("texto corrigido")},
	}}
	if d := Describe(edit); !d.Deliver || d.Kind != "edit" || d.Target != "3EB0BBB" || d.Text != "texto corrigido" {
		t.Fatalf("edit: %+v", d)
	}
}

func TestDescribeKeepsUnknownContent(t *testing.T) {
	// A kind the API does not know is still real content: delivered, with its WhatsApp name.
	call := &waE2E.Message{ScheduledCallCreationMessage: &waE2E.ScheduledCallCreationMessage{Title: proto.String("Reunião")}}
	if d := Describe(call); !d.Deliver || d.Kind != "other" || d.RawType != "scheduledCallCreationMessage" {
		t.Fatalf("scheduled call: %+v", d)
	}
}

func TestDescribePollsAndNewKinds(t *testing.T) {
	opts := []*waE2E.PollCreationMessage_Option{{OptionName: proto.String("Sim")}, {OptionName: proto.String("Não")}}
	for name, m := range map[string]*waE2E.Message{
		"v1": {PollCreationMessage: &waE2E.PollCreationMessage{Name: proto.String("Almoço?"), Options: opts, SelectableOptionsCount: proto.Uint32(1)}},
		"v3": {PollCreationMessageV3: &waE2E.PollCreationMessage{Name: proto.String("Almoço?"), Options: opts, SelectableOptionsCount: proto.Uint32(1)}},
	} {
		d := Describe(m)
		if !d.Deliver || d.Kind != "poll" || d.Text != "Almoço?" || d.Poll == nil ||
			len(d.Poll.Options) != 2 || d.Poll.Options[1] != "Não" || d.Poll.Selectable != 1 {
			t.Fatalf("poll %s: %+v %+v", name, d, d.Poll)
		}
	}

	note := &waE2E.Message{PtvMessage: &waE2E.VideoMessage{Mimetype: proto.String("video/mp4"), Seconds: proto.Uint32(12),
		DirectPath: proto.String("/v/t62/x"), MediaKey: make([]byte, 32), FileSHA256: make([]byte, 32), FileEncSHA256: make([]byte, 32)}}
	if d := Describe(note); d.Kind != "video" || d.Media == nil || d.Media.Kind != "video" || !d.Media.VideoNote {
		t.Fatalf("video note: %+v %+v", d, d.Media)
	}

	live := &waE2E.Message{LiveLocationMessage: &waE2E.LiveLocationMessage{DegreesLatitude: proto.Float64(-3.73), DegreesLongitude: proto.Float64(-38.52)}}
	if d := Describe(live); d.Kind != "location" || d.Location == nil || !d.Location.Live || d.Location.Latitude != -3.73 {
		t.Fatalf("live location: %+v", d)
	}

	ev := &waE2E.Message{EventMessage: &waE2E.EventMessage{Name: proto.String("Churrasco")}}
	if d := Describe(ev); d.Kind != "event" || d.Text != "Churrasco" {
		t.Fatalf("event: %+v", d)
	}
	inv := &waE2E.Message{GroupInviteMessage: &waE2E.GroupInviteMessage{GroupName: proto.String("Vendas")}}
	if d := Describe(inv); d.Kind != "group_invite" || d.Text != "Vendas" {
		t.Fatalf("group invite: %+v", d)
	}

	// Votes, encrypted reactions and album headers are not shown to a person.
	for name, m := range map[string]*waE2E.Message{
		"vote":  {PollUpdateMessage: &waE2E.PollUpdateMessage{}},
		"album": {AlbumMessage: &waE2E.AlbumMessage{ExpectedImageCount: proto.Uint32(3)}},
		"pin":   {PinInChatMessage: &waE2E.PinInChatMessage{}},
	} {
		if d := Describe(m); d.Deliver {
			t.Fatalf("%s should not be delivered: %+v", name, d)
		}
	}
}

type fakeLIDs map[string]types.JID

func (f fakeLIDs) GetPNForLID(_ context.Context, lid types.JID) (types.JID, error) {
	if pn, ok := f[lid.String()]; ok {
		return pn, nil
	}
	return types.JID{}, errors.New("not found")
}

func TestPhoneJID(t *testing.T) {
	ctx := context.Background()
	pn := types.NewJID("5511987654321", types.DefaultUserServer)
	lid := types.NewJID("164012345678994", types.HiddenUserServer)
	other := types.NewJID("222012345678940", types.HiddenUserServer)
	lids := fakeLIDs{lid.String(): pn}

	if got := phoneJID(ctx, lids, pn, types.JID{}); got != "5511987654321@s.whatsapp.net" {
		t.Errorf("phone JID: %q", got)
	}
	// Alternate address sent with the message wins over the lookup.
	if got := phoneJID(ctx, nil, other, pn); got != "5511987654321@s.whatsapp.net" {
		t.Errorf("alt: %q", got)
	}
	if got := phoneJID(ctx, lids, lid, types.JID{}); got != "5511987654321@s.whatsapp.net" {
		t.Errorf("lookup: %q", got)
	}
	if got := phoneJID(ctx, lids, other, types.JID{}); got != "" {
		t.Errorf("unknown LID: %q", got)
	}
	// A device suffix (":12") is dropped.
	dev := types.JID{User: "5511987654321", Server: types.DefaultUserServer, Device: 12}
	if got := phoneJID(ctx, nil, dev, types.JID{}); got != "5511987654321@s.whatsapp.net" {
		t.Errorf("device: %q", got)
	}
}

func TestChatType(t *testing.T) {
	cases := map[string]string{
		"5511987654321@s.whatsapp.net":  "private",
		"164012345678994@lid":           "private",
		"120363000000000029@g.us":       "group",
		"status@broadcast":              "status",
		"1234567890@broadcast":          "broadcast",
		"120363000000000002@newsletter": "newsletter",
	}
	for raw, want := range cases {
		jid, err := types.ParseJID(raw)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if got := ChatType(jid); got != want {
			t.Errorf("%s: got %q, want %q", raw, got, want)
		}
	}
}
