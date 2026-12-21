package instance

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func quoteCI(id string) *waE2E.ContextInfo { return &waE2E.ContextInfo{StanzaID: proto.String(id)} }

// webpVP8X builds the header of an extended WebP image.
func webpVP8X(w, h uint32, animated bool) []byte {
	b := make([]byte, 40)
	copy(b[0:], "RIFF")
	copy(b[8:], "WEBP")
	copy(b[12:], "VP8X")
	if animated {
		b[20] = 0x02
	}
	w, h = w-1, h-1
	b[24], b[25], b[26] = byte(w), byte(w>>8), byte(w>>16)
	b[27], b[28], b[29] = byte(h), byte(h>>8), byte(h>>16)
	return b
}

func TestParseWebP(t *testing.T) {
	if w, err := parseWebP(webpVP8X(512, 512, true)); err != nil || w.width != 512 || w.height != 512 || !w.animated {
		t.Fatalf("VP8X: %+v %v", w, err)
	}
	if w, err := parseWebP(webpVP8X(300, 200, false)); err != nil || w.width != 300 || w.height != 200 || w.animated {
		t.Fatalf("VP8X static: %+v %v", w, err)
	}

	// Lossless: signature 0x2f, then 14 bits of width-1 and 14 bits of height-1.
	l := make([]byte, 40)
	copy(l[0:], "RIFF")
	copy(l[8:], "WEBP")
	copy(l[12:], "VP8L")
	l[20] = 0x2f
	bits := uint32(511) | uint32(255)<<14
	l[21], l[22], l[23], l[24] = byte(bits), byte(bits>>8), byte(bits>>16), byte(bits>>24)
	if w, err := parseWebP(l); err != nil || w.width != 512 || w.height != 256 {
		t.Fatalf("VP8L: %+v %v", w, err)
	}

	// Lossy: start code 9d 01 2a, then 16-bit width and height.
	v := make([]byte, 40)
	copy(v[0:], "RIFF")
	copy(v[8:], "WEBP")
	copy(v[12:], "VP8 ")
	v[23], v[24], v[25] = 0x9d, 0x01, 0x2a
	v[26], v[27], v[28], v[29] = 0x00, 0x02, 0x00, 0x02 // 512 x 512
	if w, err := parseWebP(v); err != nil || w.width != 512 || w.height != 512 {
		t.Fatalf("VP8: %+v %v", w, err)
	}

	for name, b := range map[string][]byte{
		"png":     append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 40)...),
		"short":   []byte("RIFF0000WEBP"),
		"badVP8L": append(append([]byte{}, l[:20]...), make([]byte, 20)...),
	} {
		if _, err := parseWebP(b); !errors.Is(err, ErrInvalidMedia) {
			t.Errorf("%s: got %v, want ErrInvalidMedia", name, err)
		}
	}
}

func TestStickerOutgoing(t *testing.T) {
	ok := OutgoingMedia{Kind: "sticker", Data: webpVP8X(512, 512, false), Mimetype: "application/octet-stream"}
	if err := prepareOutgoing(&ok); err != nil || ok.Mimetype != "image/webp" {
		t.Fatalf("valid sticker: %v %q", err, ok.Mimetype)
	}
	if mediaTypes["sticker"] != whatsmeow.MediaImage {
		t.Fatal("stickers are uploaded as images")
	}
	captioned := OutgoingMedia{Kind: "sticker", Data: webpVP8X(512, 512, false), Caption: "hi"}
	if err := prepareOutgoing(&captioned); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("caption: %v", err)
	}
	big := OutgoingMedia{Kind: "sticker", Data: append(webpVP8X(512, 512, false), make([]byte, maxStickerSize)...)}
	if err := prepareOutgoing(&big); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("too big: %v", err)
	}

	up := whatsmeow.UploadResponse{URL: "https://mmg/s", DirectPath: "/s", MediaKey: key(1), FileSHA256: key(2), FileEncSHA256: key(3), FileLength: 40}
	msg := buildMediaMessage(OutgoingMedia{Kind: "sticker", Data: webpVP8X(512, 400, true), Mimetype: "image/webp"}, up)
	s := msg.GetStickerMessage()
	if s == nil || s.GetMimetype() != "image/webp" || s.GetWidth() != 512 || s.GetHeight() != 400 || !s.GetIsAnimated() ||
		s.GetDirectPath() != "/s" || len(s.GetMediaKey()) != 32 || s.GetFileLength() != 40 {
		t.Fatalf("sticker message: %+v", s)
	}
	// Replies and mentions reach stickers too.
	if withContext(msg, quoteCI("X")).GetStickerMessage().GetContextInfo().GetStanzaID() != "X" {
		t.Fatal("sticker context")
	}
}

func TestMentionList(t *testing.T) {
	pn := func(u string) types.JID { return types.NewJID(u, types.DefaultUserServer) }
	lid := func(u string) types.JID { return types.NewJID(u, types.HiddenUserServer) }
	// A LID group: members are addressed by LID and their phone number is known.
	info := &types.GroupInfo{Participants: []types.GroupParticipant{
		{JID: lid("100"), LID: lid("100"), PhoneNumber: pn("558598765432")}, // 8-digit account (DDD 85)
		{JID: lid("200"), LID: lid("200"), PhoneNumber: pn("5511987654321")},
		{JID: lid("900"), LID: lid("900"), PhoneNumber: pn("5511987650000")}, // this number
	}}
	own := []types.JID{pn("5511987650000"), lid("900")}

	all, err := mentionList(info, own, Mentions{All: true})
	if err != nil || len(all) != 2 || all[0] != "100@lid" || all[1] != "200@lid" {
		t.Fatalf("all: %v %v", all, err)
	}
	// Numbers are matched with or without the ninth digit, and by LID; duplicates collapse.
	got, err := mentionList(info, own, Mentions{Numbers: []string{"5585998765432", "200@lid", "+55 11 98765-4321"}})
	if err != nil || len(got) != 2 || got[0] != "100@lid" || got[1] != "200@lid" {
		t.Fatalf("numbers: %v %v", got, err)
	}
	// "all" plus numbers does not repeat anyone.
	if both, _ := mentionList(info, own, Mentions{All: true, Numbers: []string{"558598765432"}}); len(both) != 2 {
		t.Fatalf("all + numbers: %v", both)
	}
	for name, x := range map[string]Mentions{
		"not a member": {Numbers: []string{"5521999990000"}},
		"group jid":    {Numbers: []string{"120363000000000000@g.us"}},
		"garbage":      {Numbers: []string{"abc"}},
		"too many":     {Numbers: make([]string, maxMentionNumbers+1)},
	} {
		if _, err := mentionList(info, own, x); !errors.Is(err, ErrInvalidMention) {
			t.Errorf("%s: got %v, want ErrInvalidMention", name, err)
		}
	}
	if !(Mentions{}).empty() || (Mentions{All: true}).empty() {
		t.Fatal("empty()")
	}
}

func TestWithMentionsOnlyInGroups(t *testing.T) {
	m := &Manager{}
	ci, err := m.withMentions(context.Background(), nil, types.NewJID("5511987654321", types.DefaultUserServer), nil, Mentions{})
	if err != nil || ci != nil {
		t.Fatalf("no mentions: %v %v", ci, err)
	}
	_, err = m.withMentions(context.Background(), nil, types.NewJID("5511987654321", types.DefaultUserServer), nil, Mentions{All: true})
	if !errors.Is(err, ErrInvalidMention) {
		t.Fatalf("private chat: %v", err)
	}
}

func TestCallBook(t *testing.T) {
	var b callBook
	now := time.Now()
	caller := types.NewJID("100", types.HiddenUserServer)
	b.add("CALL1", caller, now)
	if j, ok := b.caller("CALL1", now.Add(time.Minute)); !ok || j != caller {
		t.Fatalf("recent call: %v %v", j, ok)
	}
	if _, ok := b.caller("CALL1", now.Add(callMemory+time.Second)); ok {
		t.Fatal("expired call still remembered")
	}
	if _, ok := b.caller("OTHER", now); ok {
		t.Fatal("unknown call")
	}
	b.add("", caller, now)
	b.add("EMPTY", types.EmptyJID, now)
	if len(b.offers) != 1 {
		t.Fatalf("empty ids or callers must be ignored: %d", len(b.offers))
	}
	// Full: the oldest offer makes room.
	for i := 0; i < maxCallMemory+5; i++ {
		b.add(string(rune('A'+i%26))+time.Duration(i).String(), caller, now.Add(time.Duration(i)*time.Millisecond))
	}
	if len(b.offers) > maxCallMemory {
		t.Fatalf("call memory grew to %d", len(b.offers))
	}
	if _, ok := b.caller("CALL1", now.Add(time.Second)); ok {
		t.Fatal("the oldest offer should have been dropped")
	}
}

func TestRejectCallNeedsCallID(t *testing.T) {
	m := &Manager{instances: map[string]*runtime{}}
	if err := m.RejectCall(context.Background(), "x", "", " "); !errors.Is(err, ErrInvalidCall) {
		t.Fatalf("empty callId: %v", err)
	}
}

// fakeSent is an in-memory sentStore.
type fakeSent struct{ chats map[string]string }

func (f *fakeSent) RememberSent(_ context.Context, id, messageID, chat string) error {
	f.chats[id+"/"+messageID] = chat
	return nil
}

func (f *fakeSent) SentChat(_ context.Context, id, messageID string) (string, bool, error) {
	c, ok := f.chats[id+"/"+messageID]
	return c, ok, nil
}

func (f *fakeSent) PruneSent(context.Context, time.Time) (int64, error) { return 0, nil }

func TestFillRefFromSentMessages(t *testing.T) {
	fs := &fakeSent{chats: map[string]string{"inst/3EB0AAA": "120363000000000000@g.us"}}
	m := &Manager{sent: fs, instances: map[string]*runtime{}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx := context.Background()

	r := MessageRef{MessageID: "3EB0AAA", Participant: "ignored"}
	if err := m.fillRef(ctx, "inst", &r); err != nil || r.Chat != "120363000000000000@g.us" || !r.FromMe || r.Participant != "" {
		t.Fatalf("fill: %+v %v", r, err)
	}
	// A chat given by the caller is kept as it is.
	given := MessageRef{Chat: "5511987654321", MessageID: "3EB0AAA"}
	if err := m.fillRef(ctx, "inst", &given); err != nil || given.Chat != "5511987654321" || given.FromMe {
		t.Fatalf("given chat: %+v %v", given, err)
	}
	// Unknown ids, other instances and invalid ids need the chat.
	for _, ref := range []MessageRef{{MessageID: "NOPE"}, {MessageID: "bad id!"}} {
		ref := ref
		if err := m.fillRef(ctx, "inst", &ref); !errors.Is(err, ErrInvalidMessageRef) {
			t.Errorf("%q: got %v, want ErrInvalidMessageRef", ref.MessageID, err)
		}
	}
	if err := m.fillRef(ctx, "other", &MessageRef{MessageID: "3EB0AAA"}); !errors.Is(err, ErrInvalidMessageRef) {
		t.Errorf("other instance: %v", err)
	}
	// Edit and delete look the chat up before anything else.
	if _, err := m.EditText(ctx, "inst", "", "NOPE", "new text"); !errors.Is(err, ErrInvalidMessageRef) {
		t.Errorf("edit unknown: %v", err)
	}
	if _, err := m.DeleteMessage(ctx, "inst", MessageRef{MessageID: "NOPE"}); !errors.Is(err, ErrInvalidMessageRef) {
		t.Errorf("delete unknown: %v", err)
	}
	// Without a store (tests, or a future in-memory mode) the chat is simply required.
	if _, err := (&Manager{}).sentChat(ctx, "inst", "3EB0AAA"); !errors.Is(err, ErrInvalidMessageRef) {
		t.Errorf("no store: %v", err)
	}
}

func TestRememberSentInBackground(t *testing.T) {
	fs := &fakeSent{chats: map[string]string{}}
	done := make(chan struct{})
	m := &Manager{sent: notifySent{fs, done}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	rt := &runtime{}
	rt.rec.ID = "inst"
	m.rememberSent(rt, "3EB0BBB", "5511987654321@s.whatsapp.net")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("not recorded")
	}
	if fs.chats["inst/3EB0BBB"] != "5511987654321@s.whatsapp.net" {
		t.Fatalf("recorded: %v", fs.chats)
	}
	m.rememberSent(rt, "", "x") // nothing to remember
	m.rememberSent(rt, "y", "")
}

type notifySent struct {
	*fakeSent
	done chan struct{}
}

func (n notifySent) RememberSent(ctx context.Context, id, messageID, chat string) error {
	defer close(n.done)
	return n.fakeSent.RememberSent(ctx, id, messageID, chat)
}

func TestSharedContactsAndLocation(t *testing.T) {
	one := &waE2E.Message{ContactMessage: &waE2E.ContactMessage{DisplayName: proto.String("Ana"), Vcard: proto.String("BEGIN:VCARD\nTEL;waid=5511987654321:+55 11 98765-4321\nEND:VCARD")}}
	d := Describe(one)
	if d.Kind != "contact" || len(d.Contacts) != 1 || d.Contacts[0].Name != "Ana" || d.Contacts[0].VCard == "" {
		t.Fatalf("one card: %+v", d)
	}
	many := &waE2E.Message{ContactsArrayMessage: &waE2E.ContactsArrayMessage{DisplayName: proto.String("2 contacts"), Contacts: []*waE2E.ContactMessage{
		{DisplayName: proto.String("Ana"), Vcard: proto.String("BEGIN:VCARD\nEND:VCARD")},
		{DisplayName: proto.String("Bia"), Vcard: proto.String("BEGIN:VCARD\nEND:VCARD")},
	}}}
	if d := Describe(many); d.Kind != "contacts" || !d.Deliver || len(d.Contacts) != 2 || d.Contacts[1].Name != "Bia" {
		t.Fatalf("several cards: %+v", d)
	}
	loc := &waE2E.Message{LocationMessage: &waE2E.LocationMessage{DegreesLatitude: proto.Float64(-3.73), DegreesLongitude: proto.Float64(-38.52),
		Name: proto.String("Praia de Iracema"), Address: proto.String("Fortaleza")}}
	if d := Describe(loc); d.Kind != "location" || d.Location == nil || d.Location.Latitude != -3.73 || d.Location.Address != "Fortaleza" {
		t.Fatalf("location: %+v", d)
	}
	if d := Describe(&waE2E.Message{Conversation: proto.String("hi")}); d.Contacts != nil || d.Location != nil {
		t.Fatalf("text has no cards: %+v", d)
	}
}
