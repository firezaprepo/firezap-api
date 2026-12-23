package cloud

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func sign(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerifySignature(t *testing.T) {
	body := []byte(`{"object":"whatsapp_business_account"}`)
	good := sign(body, "s3cret")
	cases := []struct {
		name   string
		header string
		secret string
		want   bool
	}{
		{"valid", good, "s3cret", true},
		{"wrong secret", good, "other", false},
		{"no secret configured", good, "", false},
		{"missing prefix", strings.TrimPrefix(good, "sha256="), "s3cret", false},
		{"not hex", "sha256=zz", "s3cret", false},
		{"empty", "", "s3cret", false},
	}
	for _, c := range cases {
		if got := VerifySignature(body, c.header, c.secret); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	if VerifySignature(append(body, ' '), good, "s3cret") {
		t.Error("a changed body must not verify")
	}
}

func TestValidators(t *testing.T) {
	for _, v := range []string{"v23.0", "v9.0", "v25.1"} {
		if !ValidVersion(v) {
			t.Errorf("%s should be valid", v)
		}
	}
	for _, v := range []string{"23.0", "v23", "v23.0/../x", "", "v123.0"} {
		if ValidVersion(v) {
			t.Errorf("%s should be invalid", v)
		}
	}
	if !ValidID("106540352242922") || ValidID("12a") || ValidID("1234") || ValidID("../me") {
		t.Error("ValidID")
	}
}

func TestParseError(t *testing.T) {
	raw := []byte(`{"error":{"message":"(#131047) Re-engagement message","type":"OAuthException","code":131047,"error_data":{"messaging_product":"whatsapp","details":"Message failed to send because more than 24 hours have passed"}}}`)
	err := parseError(400, raw)
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("got %T", err)
	}
	if e.Code != 131047 || e.Status != 400 || !strings.Contains(e.Message, "24 hours") || e.TokenInvalid() {
		t.Errorf("unexpected %+v", e)
	}
	err = parseError(502, []byte("<html>bad gateway</html>"))
	if !errors.As(err, &e) || e.Message != "Bad Gateway" {
		t.Errorf("non-JSON error: %+v", err)
	}
	if !(&Error{Code: 190}).TokenInvalid() {
		t.Error("code 190 is an invalid token")
	}
}

// graph is a fake Graph API.
type graph struct {
	t        *testing.T
	srv      *httptest.Server
	payloads []map[string]any
	uploads  []string // mimetypes
}

func newGraph(t *testing.T) *graph {
	g := &graph{t: t}
	g.srv = httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *graph) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer good" {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"Error validating access token","code":190}}`)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v23.0/111111":
		_, _ = io.WriteString(w, `{"display_phone_number":"+55 11 90000-0001","verified_name":"Example Store","quality_rating":"GREEN","id":"111111"}`)
	case r.Method == http.MethodPost && r.URL.Path == "/v23.0/111111/messages":
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		g.payloads = append(g.payloads, p)
		_, _ = io.WriteString(w, `{"messaging_product":"whatsapp","contacts":[{"input":"5511900000002","wa_id":"5511900000002"}],"messages":[{"id":"wamid.HBgNNTUxMTkwMDAwMDAwMhUCABEYEjAx="}]}`)
	case r.Method == http.MethodPost && r.URL.Path == "/v23.0/111111/media":
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			g.t.Error(err)
		}
		g.uploads = append(g.uploads, r.FormValue("type"))
		if r.FormValue("messaging_product") != "whatsapp" {
			g.t.Error("upload without messaging_product")
		}
		_, _ = io.WriteString(w, `{"id":"222222"}`)
	case r.Method == http.MethodGet && r.URL.Path == "/v23.0/222222":
		_, _ = io.WriteString(w, `{"url":"`+g.srv.URL+`/file","mime_type":"image/jpeg","file_size":5}`)
	case r.URL.Path == "/file":
		_, _ = io.WriteString(w, "hello")
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":{"message":"Unsupported get request","code":100}}`)
	}
}

func TestClient(t *testing.T) {
	g := newGraph(t)
	c := &Client{HTTP: g.srv.Client(), BaseURL: g.srv.URL}
	ctx := context.Background()
	a := Account{PhoneNumberID: "111111", Token: "good"}

	info, err := c.PhoneNumber(ctx, a)
	if err != nil || info.VerifiedName != "Example Store" || info.QualityRating != "GREEN" {
		t.Fatalf("PhoneNumber: %+v %v", info, err)
	}
	if _, err := c.PhoneNumber(ctx, Account{PhoneNumberID: "111111", Token: "bad"}); err == nil {
		t.Fatal("a bad token must fail")
	} else if e := (*Error)(nil); !errors.As(err, &e) || !e.TokenInvalid() {
		t.Fatalf("want an invalid token error, got %v", err)
	}

	res, err := c.Send(ctx, a, map[string]any{"to": "5511900000002", "type": "text", "text": map[string]any{"body": "hi"}})
	if err != nil || res.WaID != "5511900000002" || !strings.HasPrefix(res.MessageID, "wamid.") {
		t.Fatalf("Send: %+v %v", res, err)
	}
	if g.payloads[0]["messaging_product"] != "whatsapp" {
		t.Error("messaging_product missing")
	}

	id, err := c.Upload(ctx, a, []byte("\xff\xd8\xff"), "image/jpeg", `a"b.jpg`)
	if err != nil || id != "222222" || g.uploads[0] != "image/jpeg" {
		t.Fatalf("Upload: %q %v %v", id, err, g.uploads)
	}

	mi, err := c.Media(ctx, a, "222222")
	if err != nil || mi.FileSize != 5 {
		t.Fatalf("Media: %+v %v", mi, err)
	}
	if _, err := c.Media(ctx, a, "../me"); err == nil {
		t.Error("an invalid media id must be refused before any request")
	}
	var buf bytes.Buffer
	if n, err := c.Download(ctx, a, mi.URL, &buf, 10); err != nil || n != 5 || buf.String() != "hello" {
		t.Fatalf("Download: %d %v %q", n, err, buf.String())
	}
	buf.Reset()
	if _, err := c.Download(ctx, a, mi.URL, &buf, 3); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("Download over the limit: %v", err)
	}
}

func TestDownloadNeedsHTTPS(t *testing.T) {
	c := &Client{HTTP: http.DefaultClient} // production base URL
	if _, err := c.Download(context.Background(), Account{Token: "x"}, "http://example.com/f", io.Discard, 10); err == nil {
		t.Error("a plain http media URL must be refused")
	}
}

func TestVCard(t *testing.T) {
	var c Contact
	c.Name.FormattedName, c.Name.FirstName, c.Name.LastName = "Ana Souza", "Ana", "Souza"
	c.Phones = append(c.Phones, struct {
		Phone string `json:"phone"`
		WaID  string `json:"wa_id"`
		Type  string `json:"type"`
	}{Phone: "+55 11 90000-0003", WaID: "5511900000003"})
	v := c.VCard()
	for _, want := range []string{"BEGIN:VCARD", "FN:Ana Souza", "N:Souza;Ana;;;", "TEL;type=CELL;waid=5511900000003:+55 11 90000-0003", "END:VCARD"} {
		if !strings.Contains(v, want) {
			t.Errorf("vCard misses %q:\n%s", want, v)
		}
	}
	if c.DisplayName() != "Ana Souza" {
		t.Error("DisplayName")
	}
}

func TestPayloadDecode(t *testing.T) {
	raw := `{"object":"whatsapp_business_account","entry":[{"id":"999","changes":[{"field":"messages","value":{
		"messaging_product":"whatsapp","metadata":{"display_phone_number":"5511900000001","phone_number_id":"111111"},
		"contacts":[{"profile":{"name":"Ana"},"wa_id":"5511900000002"}],
		"messages":[{"from":"5511900000002","id":"wamid.A=","timestamp":"1766400000","type":"audio","audio":{"id":"333333","mime_type":"audio/ogg; codecs=opus","voice":true}}]}}]}]}`
	var p Payload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	v := p.Entry[0].Changes[0].Value
	kind, med := v.Messages[0].Media()
	if kind != "audio" || med.ID != "333333" || !med.Voice || v.Metadata.PhoneNumberID != "111111" {
		t.Errorf("decoded %+v %+v", kind, med)
	}
	if Time("1766400000").Unix() != 1766400000 || !Time("x").IsZero() {
		t.Error("Time")
	}
}
