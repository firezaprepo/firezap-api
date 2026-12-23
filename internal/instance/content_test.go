package instance

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
)

func TestCheckLocation(t *testing.T) {
	ok := Location{Latitude: -23.5613, Longitude: -46.6565, Name: " Office ", URL: "https://example.com/map"}
	if err := checkLocation(&ok); err != nil || ok.Name != "Office" {
		t.Fatalf("a valid location: %v %+v", err, ok)
	}
	for _, l := range []Location{
		{Latitude: 91}, {Longitude: -181}, {Latitude: math.NaN()},
		{Name: strings.Repeat("a", maxLocationText+1)},
		{URL: "javascript:alert(1)"}, {URL: "ftp://example.com"},
	} {
		if err := checkLocation(&l); !errors.Is(err, ErrInvalidLocation) {
			t.Errorf("%+v must be refused: %v", l, err)
		}
	}
}

func TestCheckPoll(t *testing.T) {
	p := Poll{Name: " Lunch? ", Options: []string{" Pizza", "Salad "}}
	if err := checkPoll(&p); err != nil || p.Name != "Lunch?" || p.Options[0] != "Pizza" || p.Options[1] != "Salad" {
		t.Fatalf("a valid poll: %v %+v", err, p)
	}
	for _, p := range []Poll{
		{Name: "", Options: []string{"a", "b"}},
		{Name: "q", Options: []string{"a"}},
		{Name: "q", Options: make([]string, maxPollOptions+1)},
		{Name: "q", Options: []string{"a", "a"}},
		{Name: "q", Options: []string{"a", "b\nc"}},
		{Name: "q", Options: []string{"a", strings.Repeat("x", maxPollOption+1)}},
	} {
		if err := checkPoll(&p); !errors.Is(err, ErrInvalidPoll) {
			t.Errorf("%+v must be refused: %v", p, err)
		}
	}
}

func TestMatchOptions(t *testing.T) {
	h := func(s string) []byte { sum := sha256.Sum256([]byte(s)); return sum[:] }
	got := matchOptions([]string{"Pizza", "Salad", "Soup"}, [][]byte{h("Soup"), h("Pizza"), h("Other")})
	if strings.Join(got, ",") != "Pizza,Soup" {
		t.Errorf("options in the poll's order: %v", got)
	}
	if got := matchOptions([]string{"Pizza"}, nil); got == nil || len(got) != 0 {
		t.Errorf("a vote taken back is an empty list, not null: %#v", got)
	}
}

func TestStatusMessage(t *testing.T) {
	msg, err := statusMessage(StatusPost{Text: " Open today ", Background: "#FF8800", Font: 8})
	if err != nil {
		t.Fatal(err)
	}
	x := msg.GetExtendedTextMessage()
	if x.GetText() != "Open today" || x.GetBackgroundArgb() != 0xFFFF8800 || x.GetTextArgb() != 0xFFFFFFFF ||
		x.GetFont() != waE2E.ExtendedTextMessage_CALISTOGA_REGULAR {
		t.Errorf("status %v", x)
	}
	if msg, _ := statusMessage(StatusPost{Text: "hi"}); msg.GetExtendedTextMessage().GetBackgroundArgb() != 0xFF1E3A5F {
		t.Error("a status without a color gets the default background")
	}
	for _, p := range []StatusPost{{Text: ""}, {Text: strings.Repeat("a", maxStatusText+1)},
		{Text: "hi", Background: "red"}, {Text: "hi", Background: "#12345"}, {Text: "hi", Font: 4}, {Text: "hi", Font: 11}} {
		if _, err := statusMessage(p); !errors.Is(err, ErrInvalidStatus) {
			t.Errorf("%+v must be refused: %v", p, err)
		}
	}
}

func TestCheckProfile(t *testing.T) {
	s := func(v string) *string { return &v }
	sites := []string{" https://example.com ", ""}
	u := ProfileUpdate{Name: s(" Store "), Email: s("hi@example.com"), Vertical: s("retail"), Websites: &sites}
	blank := ProfileUpdate{About: s(" ")}
	if err := checkProfile(&blank); err != nil || *blank.About != " " {
		t.Errorf("the about text goes as written: %v %q", err, *blank.About)
	}
	if err := checkProfile(&u); err != nil || *u.Name != "Store" || *u.Vertical != "RETAIL" || len(*u.Websites) != 1 || (*u.Websites)[0] != "https://example.com" {
		t.Fatalf("a valid update: %v %+v", err, u)
	}
	three := []string{"https://a.example", "https://b.example", "https://c.example"}
	bad := []string{"ftp://example.com"}
	for _, u := range []ProfileUpdate{
		{}, {Name: s("")}, {Name: s(strings.Repeat("a", maxProfileName+1))}, {About: s(strings.Repeat("a", maxProfileAbout+1))},
		{Email: s("not an email")}, {Vertical: s("retail-shop")}, {Websites: &three}, {Websites: &bad},
	} {
		if err := checkProfile(&u); !errors.Is(err, ErrInvalidProfile) {
			t.Errorf("%+v must be refused: %v", u, err)
		}
	}
}

func TestCloudLocationPollStatusProfile(t *testing.T) {
	m, g, _, _ := cloudManager(t)
	configured(t, m)
	ctx := context.Background()

	if _, err := m.SendLocation(ctx, "x", "5511900000002", Location{Latitude: -23.5, Longitude: -46.6, Name: "Office", Quote: &Quote{MessageID: "wamid.IN1="}}); err != nil {
		t.Fatal(err)
	}
	p := g.last()
	loc := p["location"].(map[string]any)
	if p["type"] != "location" || loc["latitude"] != -23.5 || loc["longitude"] != -46.6 || loc["name"] != "Office" || p["context"] == nil {
		t.Errorf("payload %v", p)
	}
	if _, err := m.SendLocation(ctx, "x", "5511900000002", Location{Latitude: 1, Longitude: 1, URL: "https://example.com"}); !errors.Is(err, ErrInvalidLocation) {
		t.Errorf("url is Web mode only: %v", err)
	}
	if _, err := m.SendPoll(ctx, "x", "5511900000002", Poll{Name: "q", Options: []string{"a", "b"}}); !errors.Is(err, ErrCloudUnsupported) {
		t.Errorf("polls need Web mode: %v", err)
	}
	if _, err := m.PostStatus(ctx, "x", StatusPost{Text: "hi"}); !errors.Is(err, ErrCloudUnsupported) {
		t.Errorf("statuses need Web mode: %v", err)
	}
	if err := m.SetProfilePhoto(ctx, "x", []byte("x")); !errors.Is(err, ErrCloudUnsupported) {
		t.Errorf("the photo of an official number is changed at Meta: %v", err)
	}

	prof, err := m.GetProfile(ctx, "x")
	if err != nil {
		t.Fatal(err)
	}
	if prof.Name != "Example Store" || prof.Phone != "5511900000001" || prof.About != "Open 9 to 6" || prof.Photo == "" ||
		prof.Business == nil || prof.Business.Vertical != "RETAIL" || prof.Business.Websites[0] != "https://example.com" {
		t.Errorf("profile %+v %+v", prof, prof.Business)
	}
	name := "New name"
	if err := m.UpdateProfile(ctx, "x", ProfileUpdate{Name: &name}); !errors.Is(err, ErrCloudUnsupported) {
		t.Errorf("the display name is changed at Meta: %v", err)
	}
	about, sites := "Open 8 to 8", []string{"https://example.com/new"}
	if err := m.UpdateProfile(ctx, "x", ProfileUpdate{About: &about, Websites: &sites}); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	last := g.calls[len(g.calls)-1]
	g.mu.Unlock()
	_, body, _ := strings.Cut(last, " {")
	var sent map[string]any
	if err := json.Unmarshal([]byte("{"+body), &sent); err != nil {
		t.Fatalf("%s: %v", last, err)
	}
	if !strings.HasPrefix(last, "POST ") || sent["about"] != "Open 8 to 8" || sent["messaging_product"] != "whatsapp" ||
		sent["websites"].([]any)[0] != "https://example.com/new" || sent["description"] != nil {
		t.Errorf("only the fields asked are sent: %s", last)
	}
}
