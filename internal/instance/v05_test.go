package instance

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

func TestBuildVCard(t *testing.T) {
	v := buildVCard(ContactCard{Name: "Ana; Souza, ME", Organization: "Loja\nCentro", Email: "ana@example.com"}, "5511987654321")
	for _, want := range []string{
		"BEGIN:VCARD\nVERSION:3.0\n",
		`FN:Ana\; Souza\, ME`,
		`ORG:Loja\nCentro;`,
		"EMAIL;type=INTERNET:ana@example.com",
		"TEL;type=CELL;type=VOICE;waid=5511987654321:+5511987654321",
		"END:VCARD",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("vcard misses %q:\n%s", want, v)
		}
	}
}

func TestContactMessage(t *testing.T) {
	one, err := contactMessage([]ContactCard{{Name: "Ana", Phone: "+55 (11) 98765-4321"}})
	if err != nil || one.GetContactMessage() == nil || one.GetContactMessage().GetDisplayName() != "Ana" {
		t.Fatalf("one card: %v %v", one, err)
	}
	if !strings.Contains(one.GetContactMessage().GetVcard(), "waid=5511987654321:") {
		t.Errorf("phone not normalized: %s", one.GetContactMessage().GetVcard())
	}
	two, err := contactMessage([]ContactCard{{Name: "Ana", Phone: "5511987654321"}, {Name: "Bia", Phone: "5521912345678"}})
	if err != nil || len(two.GetContactsArrayMessage().GetContacts()) != 2 {
		t.Fatalf("two cards: %v %v", two, err)
	}
	bad := [][]ContactCard{
		nil,
		{{Name: "", Phone: "5511987654321"}},
		{{Name: "Ana", Phone: "abc"}},
		{{Name: "Ana", Phone: "120363000000000000@g.us"}},
		{{Name: "Ana", Phone: "5511987654321", Email: "not an email"}},
		make([]ContactCard, 11),
	}
	for i, cards := range bad {
		if _, err := contactMessage(cards); !errors.Is(err, ErrInvalidContact) {
			t.Errorf("case %d should be refused, got %v", i, err)
		}
	}
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSquarePhoto(t *testing.T) {
	// 1200×800 PNG, transparent on the left half: cropped to the center, scaled to 640, on white.
	src := image.NewNRGBA(image.Rect(0, 0, 1200, 800))
	for y := 0; y < 800; y++ {
		for x := 600; x < 1200; x++ {
			src.Set(x, y, color.NRGBA{R: 200, A: 255})
		}
	}
	out, err := squarePhoto(encodePNG(t, src))
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("not a JPEG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != photoSide || b.Dy() != photoSide {
		t.Fatalf("size %v, want %dx%d", b, photoSide, photoSide)
	}
	if r, g, b, _ := img.At(10, 320).RGBA(); r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Errorf("transparent area should be white, got %d %d %d", r>>8, g>>8, b>>8)
	}
	if r, g, _, _ := img.At(630, 320).RGBA(); r>>8 < 170 || g>>8 > 40 {
		t.Errorf("right side should stay red, got r=%d g=%d", r>>8, g>>8)
	}

	// A small image is kept at its size (never scaled up), but must reach the minimum.
	small, err := squarePhoto(encodePNG(t, image.NewRGBA(image.Rect(0, 0, 300, 200))))
	if err != nil {
		t.Fatal(err)
	}
	if img, _ := jpeg.Decode(bytes.NewReader(small)); img.Bounds().Dx() != 200 {
		t.Errorf("small image should become 200x200, got %v", img.Bounds())
	}
	if _, err := squarePhoto(encodePNG(t, image.NewRGBA(image.Rect(0, 0, 100, 100)))); !errors.Is(err, ErrInvalidMedia) {
		t.Errorf("tiny image should be refused, got %v", err)
	}
	if _, err := squarePhoto([]byte("GIF89a not really")); !errors.Is(err, ErrInvalidMedia) {
		t.Errorf("non-image should be refused, got %v", err)
	}
}

func TestUnreadBook(t *testing.T) {
	var b unreadBook
	alice := types.NewJID("5511987654321", types.DefaultUserServer)
	for i := 0; i < unreadPerChat+5; i++ {
		b.add("chat", unreadMsg{id: types.MessageID(strings.Repeat("A", 1+i%3)), sender: alice})
	}
	if got := b.take("chat"); len(got) != unreadPerChat {
		t.Fatalf("kept %d, want the last %d", len(got), unreadPerChat)
	}
	if got := b.take("chat"); len(got) != 0 {
		t.Fatalf("take must forget, got %d", len(got))
	}
	b.add("other", unreadMsg{id: "X"})
	b.forget("other")
	if got := b.take("other"); len(got) != 0 {
		t.Fatalf("forget did not drop the chat")
	}
	// Bounded number of chats: the book starts over instead of growing forever.
	for i := 0; i <= unreadChats; i++ {
		b.add(strings.Repeat("c", 1)+string(rune('a'+i%26))+time.Duration(i).String(), unreadMsg{id: "X"})
	}
	if n := len(b.chats); n > unreadChats {
		t.Fatalf("book grew to %d chats", n)
	}
}

func TestPresenceTimerReplaces(t *testing.T) {
	var p presenceTimer
	var fired atomic.Int32
	p.set("chat", 30*time.Millisecond, func() { fired.Add(1) })
	p.set("chat", 60*time.Millisecond, func() { fired.Add(10) }) // replaces the first
	time.Sleep(120 * time.Millisecond)
	if got := fired.Load(); got != 10 {
		t.Fatalf("fired %d, want only the newer timer (10)", got)
	}
	p.set("chat", 30*time.Millisecond, func() { fired.Add(100) })
	p.set("chat", 0, nil) // cancel
	time.Sleep(60 * time.Millisecond)
	if got := fired.Load(); got != 10 {
		t.Fatalf("cancelled timer fired: %d", got)
	}
}

func TestSendPresenceValidates(t *testing.T) {
	m := &Manager{instances: map[string]*runtime{}}
	ctx := context.Background()
	if err := m.SendPresence(ctx, "x", "5511987654321", "dancing", 0); !errors.Is(err, ErrInvalidPresence) {
		t.Errorf("unknown state: %v", err)
	}
	if err := m.SendPresence(ctx, "x", "5511987654321", "composing", time.Minute); !errors.Is(err, ErrInvalidPresence) {
		t.Errorf("too long: %v", err)
	}
	if err := m.SendPresence(ctx, "x", "abc", "composing", 0); !errors.Is(err, ErrInvalidRecipient) {
		t.Errorf("bad recipient: %v", err)
	}
}

func TestMarkReadValidates(t *testing.T) {
	m := &Manager{instances: map[string]*runtime{}}
	ctx := context.Background()
	if _, err := m.MarkRead(ctx, "x", ReadRequest{Chat: "120363000000000000@g.us", MessageIDs: []string{"ABC"}}); !errors.Is(err, ErrInvalidMessageRef) {
		t.Errorf("group without participant: %v", err)
	}
	if _, err := m.MarkRead(ctx, "x", ReadRequest{Chat: "5511987654321", MessageIDs: []string{"bad id!"}}); !errors.Is(err, ErrInvalidMessageRef) {
		t.Errorf("bad id: %v", err)
	}
	if _, err := m.MarkRead(ctx, "x", ReadRequest{Chat: "5511987654321", MessageIDs: make([]string, maxReadIDs+1)}); !errors.Is(err, ErrInvalidMessageRef) {
		t.Errorf("too many ids: %v", err)
	}
}

func TestIsVideoOffer(t *testing.T) {
	audio := &waBinary.Node{Tag: "offer", Content: []waBinary.Node{{Tag: "audio"}}}
	video := &waBinary.Node{Tag: "offer", Content: []waBinary.Node{{Tag: "audio"}, {Tag: "video"}}}
	if isVideoOffer(nil) || isVideoOffer(audio) || !isVideoOffer(video) {
		t.Fatal("video detection is wrong")
	}
}

func TestCallData(t *testing.T) {
	lid := types.NewJID("123456789", types.HiddenUserServer)
	pn := types.NewJID("5511987654321", types.DefaultUserServer)
	d := callData(context.Background(), nil, types.BasicCallMeta{From: lid, CallCreator: lid, CallCreatorAlt: pn, CallID: "C1"}, "offer")
	if d["callId"] != "C1" || d["caller"] != lid.String() || d["callerPn"] != pn.String() || d["status"] != "offer" {
		t.Fatalf("unexpected call data: %v", d)
	}
	if _, ok := d["group"]; ok {
		t.Error("private call must not have group")
	}
}

func TestSetSettingsValidates(t *testing.T) {
	m := &Manager{instances: map[string]*runtime{}}
	_, err := m.SetSettings(context.Background(), "x", Settings{RejectCalls: true, RejectCallMessage: strings.Repeat("a", maxRejectMessage+1)})
	if !errors.Is(err, ErrInvalidCall) {
		t.Fatalf("long message should be refused, got %v", err)
	}
}

func TestNewsletterMediaHasNoKeys(t *testing.T) {
	up := whatsmeow.UploadResponse{URL: "u", DirectPath: "/d", MediaKey: []byte("k"), FileEncSHA256: []byte("e"), FileSHA256: []byte("s"), FileLength: 3, Handle: "h"}
	img := newsletterMedia(OutgoingMedia{Kind: "image", Mimetype: "image/jpeg", Caption: "oi"}, up).GetImageMessage()
	if img == nil || img.MediaKey != nil || img.FileEncSHA256 != nil || string(img.FileSHA256) != "s" || img.GetCaption() != "oi" {
		t.Fatalf("channel image: %+v", img)
	}
	doc := newsletterMedia(OutgoingMedia{Kind: "document", Mimetype: "application/pdf", FileName: "a.pdf"}, up).GetDocumentMessage()
	if doc == nil || doc.MediaKey != nil || doc.FileEncSHA256 != nil {
		t.Fatalf("channel document: %+v", doc)
	}
}

func TestToNewsletter(t *testing.T) {
	n := &types.NewsletterMetadata{ID: types.NewJID("120363000000000001", types.NewsletterServer)}
	n.ThreadMeta.Name.Text = "Ofertas"
	n.ThreadMeta.InviteCode = "0029Va"
	n.ThreadMeta.SubscriberCount = 42
	n.ThreadMeta.VerificationState = types.NewsletterVerificationStateVerified
	n.ViewerMeta = &types.NewsletterViewerMetadata{Role: types.NewsletterRoleOwner}
	got := toNewsletter(n)
	if got.JID != "120363000000000001@newsletter" || got.Name != "Ofertas" || got.Role != "owner" ||
		got.Subscribers == nil || *got.Subscribers != 42 || !got.Verified || got.Invite != "https://whatsapp.com/channel/0029Va" {
		t.Fatalf("unexpected: %+v", got)
	}
	n.ViewerMeta.Role = types.NewsletterRoleSubscriber
	n.ThreadMeta.SubscriberCount = 0
	if got := toNewsletter(n); got.Subscribers != nil {
		t.Fatalf("followers are not told the count, got %d", *got.Subscribers)
	}
}

func TestToGroupCommunityFields(t *testing.T) {
	g := &types.GroupInfo{JID: types.NewJID("120363000000000002", types.GroupServer)}
	g.IsDefaultSubGroup = true
	g.LinkedParentJID = types.NewJID("120363000000000001", types.GroupServer)
	out := toGroup(g, false)
	if !out.IsAnnouncementGroup || out.Community != "120363000000000001@g.us" || out.IsCommunity {
		t.Fatalf("unexpected: %+v", out)
	}
}
