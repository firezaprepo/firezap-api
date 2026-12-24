package instance

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/firezaprepo/firezap-api/internal/cloud"
	"github.com/firezaprepo/firezap-api/internal/store"
	"github.com/firezaprepo/firezap-api/internal/webhook"
)

// fakeCloudDB is an in-memory cloudStore.
type fakeCloudDB struct {
	mu      sync.Mutex
	cfgs    map[string]store.CloudConfig
	windows map[string]time.Time // instance|chat → last inbound
}

func newFakeCloudDB() *fakeCloudDB {
	return &fakeCloudDB{cfgs: map[string]store.CloudConfig{}, windows: map[string]time.Time{}}
}

func (f *fakeCloudDB) CloudConfigs(context.Context) (map[string]store.CloudConfig, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]store.CloudConfig{}
	for k, v := range f.cfgs {
		out[k] = v
	}
	return out, nil
}
func (f *fakeCloudDB) SetCloud(_ context.Context, id string, c store.CloudConfig) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for other, oc := range f.cfgs {
		if other != id && oc.PhoneNumberID == c.PhoneNumberID {
			return store.ErrPhoneInUse
		}
	}
	f.cfgs[id] = c
	return nil
}
func (f *fakeCloudDB) DeleteCloud(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.cfgs, id)
	return nil
}
func (f *fakeCloudDB) TouchWindow(_ context.Context, id, chat string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if at.After(f.windows[id+"|"+chat]) {
		f.windows[id+"|"+chat] = at
	}
	return nil
}
func (f *fakeCloudDB) LastInbound(_ context.Context, id string, chats []string) (time.Time, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var last time.Time
	ok := false
	for _, c := range chats {
		if at, found := f.windows[id+"|"+c]; found && at.After(last) {
			last, ok = at, true
		}
	}
	return last, ok, nil
}
func (f *fakeCloudDB) PruneWindows(context.Context, time.Time) (int64, error) { return 0, nil }

// fakeGraph is a fake Graph API that records the messages sent.
type fakeGraph struct {
	mu       sync.Mutex
	srv      *httptest.Server
	payloads []map[string]any
	calls    []string // template management requests: "METHOD path?query body"
}

func (g *fakeGraph) last() map[string]any {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.payloads) == 0 {
		return nil
	}
	return g.payloads[len(g.payloads)-1]
}

func newFakeGraph(t *testing.T) *fakeGraph {
	g := &fakeGraph{}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"Error validating access token","code":190}}`)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v23.0/111111":
			_, _ = io.WriteString(w, `{"display_phone_number":"+55 11 90000-0001","verified_name":"Example Store","quality_rating":"GREEN"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v23.0/111111/messages":
			var p map[string]any
			_ = json.NewDecoder(r.Body).Decode(&p)
			g.mu.Lock()
			g.payloads = append(g.payloads, p)
			g.mu.Unlock()
			if p["status"] == "read" {
				_, _ = io.WriteString(w, `{"success":true}`)
				return
			}
			_, _ = io.WriteString(w, `{"contacts":[{"wa_id":"`+p["to"].(string)+`"}],"messages":[{"id":"wamid.OUT1="}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v23.0/111111/media":
			_, _ = io.WriteString(w, `{"id":"444444"}`)
		case strings.HasPrefix(r.URL.Path, "/v23.0/999999/message_templates") || r.URL.Path == "/v23.0/888888":
			raw, _ := io.ReadAll(r.Body)
			g.mu.Lock()
			g.calls = append(g.calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery+" "+string(raw))
			g.mu.Unlock()
			switch r.Method {
			case http.MethodGet:
				_, _ = io.WriteString(w, `{"data":[{"id":"888888","name":"order_update","language":"pt_BR","status":"APPROVED","category":"UTILITY",
					"components":[{"type":"BODY","text":"Hi {{1}}"}],"rejected_reason":"NONE","quality_score":{"score":"GREEN"}}],
					"paging":{"cursors":{"before":"QVFI","after":"QVFIUjZA"},"next":"https://graph.example/next"}}`)
			case http.MethodPost:
				if r.URL.Path == "/v23.0/888888" {
					_, _ = io.WriteString(w, `{"success":true}`)
					return
				}
				_, _ = io.WriteString(w, `{"id":"888889","status":"PENDING","category":"UTILITY"}`)
			case http.MethodDelete:
				_, _ = io.WriteString(w, `{"success":true}`)
			}
		case r.URL.Path == "/v23.0/111111/whatsapp_business_profile":
			raw, _ := io.ReadAll(r.Body)
			g.mu.Lock()
			g.calls = append(g.calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery+" "+string(raw))
			g.mu.Unlock()
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, `{"data":[{"about":"Open 9 to 6","address":"Example St, 1","description":"We sell examples","email":"hi@example.com",
					"profile_picture_url":"https://pps.example/p.jpg","websites":["https://example.com"],"vertical":"RETAIL","messaging_product":"whatsapp"}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"success":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"Unknown path","code":100}}`)
		}
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func cloudManager(t *testing.T) (*Manager, *fakeGraph, *fakeCloudDB, <-chan webhook.MonitorEvent) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	g, db := newFakeGraph(t), newFakeCloudDB()
	m := &Manager{log: log, hooks: webhook.NewDispatcher(time.Second, log, webhook.AddressPolicy{}),
		instances: map[string]*runtime{}, cloudDB: db}
	m.WithCloud(&cloud.Client{HTTP: g.srv.Client(), BaseURL: g.srv.URL})
	m.instances["x"] = m.newRuntime(store.Instance{ID: "x"}, StatusDisconnected)
	_, ch, stop := m.hooks.Monitor().Subscribe("x", false)
	t.Cleanup(stop)
	return m, g, db, ch
}

func configured(t *testing.T, m *Manager) {
	t.Helper()
	if _, err := m.ConfigureCloud(context.Background(), "x", CloudSetup{PhoneNumberID: "111111", AccessToken: "good-token", AppSecret: "app-secret"}); err != nil {
		t.Fatal(err)
	}
}

func TestConfigureCloud(t *testing.T) {
	m, _, db, ch := cloudManager(t)
	ctx := context.Background()

	_, err := m.ConfigureCloud(ctx, "x", CloudSetup{PhoneNumberID: "111111", AccessToken: "wrong", AppSecret: "s"})
	if !errors.Is(err, ErrCloudConfig) || !strings.Contains(err.Error(), "access token") {
		t.Fatalf("a token Meta refuses must be refused: %v", err)
	}
	if _, err := m.ConfigureCloud(ctx, "x", CloudSetup{PhoneNumberID: "111111", AccessToken: "good-token"}); !errors.Is(err, ErrCloudConfig) {
		t.Fatalf("the app secret is required: %v", err)
	}
	if _, err := m.ConfigureCloud(ctx, "x", CloudSetup{PhoneNumberID: "abc", AccessToken: "good-token", AppSecret: "s"}); !errors.Is(err, ErrCloudConfig) {
		t.Fatalf("a non-numeric phone number id must be refused: %v", err)
	}

	v, err := m.ConfigureCloud(ctx, "x", CloudSetup{PhoneNumberID: "111111", AccessToken: "good-token", AppSecret: "app-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if v.VerifiedName != "Example Store" || v.VerifyToken == "" || !v.AccessTokenSet || !v.AppSecretSet ||
		v.WebhookPath != "/cloud/x/webhook" || v.GraphVersion != cloud.DefaultVersion {
		t.Errorf("view: %+v", v)
	}
	raw, _ := json.Marshal(v)
	if strings.Contains(string(raw), "good-token") || strings.Contains(string(raw), "app-secret") {
		t.Error("the view must never carry the token or the app secret")
	}
	if ev, data := nextEvent(t, ch); ev != "connection.update" || data["status"] != "connected" {
		t.Errorf("event %s %v", ev, data)
	}
	info, _ := m.Get("x")
	if info.Provider != "cloud" || info.Phone != "5511900000001" || info.Cloud == nil || info.Cloud.QualityRating != "GREEN" {
		t.Errorf("info: %+v", info)
	}

	// Changing only the version keeps the token, the secret and the verify token.
	v2, err := m.ConfigureCloud(ctx, "x", CloudSetup{GraphVersion: "v23.0"})
	if err != nil || v2.VerifyToken != v.VerifyToken || db.cfgs["x"].AccessToken != "good-token" {
		t.Fatalf("partial update: %+v %v", v2, err)
	}

	// Things a linked device does are refused with a clear error.
	if _, err := m.QR("x"); !errors.Is(err, ErrCloudUnsupported) {
		t.Errorf("QR: %v", err)
	}
	if _, err := m.Groups(ctx, "x"); !errors.Is(err, ErrCloudUnsupported) {
		t.Errorf("Groups: %v", err)
	}

	if err := m.Logout(ctx, "x"); err != nil {
		t.Fatal(err)
	}
	if _, ok := db.cfgs["x"]; ok {
		t.Error("logout must remove the Cloud API configuration")
	}
	if info, _ := m.Get("x"); info.Provider != "web" || info.Status != StatusLoggedOut {
		t.Errorf("after logout: %+v", info)
	}
	if _, err := m.CloudConfig("x"); !errors.Is(err, ErrNotCloud) {
		t.Errorf("CloudConfig after logout: %v", err)
	}
}

func TestCloudSend(t *testing.T) {
	m, g, db, _ := cloudManager(t)
	configured(t, m)
	ctx := context.Background()

	sent, err := m.SendText(ctx, "x", "+55 (11) 90000-0002", "see https://example.com", &Quote{MessageID: "wamid.IN1="}, Mentions{})
	if err != nil {
		t.Fatal(err)
	}
	if sent.ID != "wamid.OUT1=" || sent.To != "5511900000002@s.whatsapp.net" {
		t.Errorf("sent %+v", sent)
	}
	p := g.last()
	text := p["text"].(map[string]any)
	if p["to"] != "5511900000002" || p["type"] != "text" || text["body"] != "see https://example.com" || text["preview_url"] != true ||
		p["context"].(map[string]any)["message_id"] != "wamid.IN1=" {
		t.Errorf("payload %v", p)
	}

	if _, err := m.SendText(ctx, "x", "120363000000000001@g.us", "hi", nil, Mentions{}); !errors.Is(err, ErrInvalidRecipient) {
		t.Errorf("groups must be refused: %v", err)
	}
	if _, err := m.SendText(ctx, "x", "5511900000002", "hi", nil, Mentions{All: true}); !errors.Is(err, ErrInvalidMention) {
		t.Errorf("mentions must be refused: %v", err)
	}

	// A contact who last wrote 25 hours ago only gets templates.
	db.windows["x|5511900000002"] = time.Now().Add(-25 * time.Hour)
	if _, err := m.SendText(ctx, "x", "5511900000002", "hi", nil, Mentions{}); !errors.Is(err, ErrOutsideWindow) {
		t.Errorf("outside the window: %v", err)
	}
	// The same number written with the Brazilian ninth digit removed is the same contact.
	db.windows["x|551100000002"] = time.Now().Add(-time.Hour)
	if _, err := m.SendText(ctx, "x", "5511900000002", "hi", nil, Mentions{}); err != nil {
		t.Errorf("inside the window (other form of the number): %v", err)
	}

	tpl, err := m.SendTemplate(ctx, "x", "5511900000003", Template{Name: "order_update", Language: "pt_BR",
		Components: json.RawMessage(`[{"type":"body","parameters":[{"type":"text","text":"42"}]}]`)})
	if err != nil || tpl.ID == "" {
		t.Fatalf("template: %v", err)
	}
	pt := g.last()["template"].(map[string]any)
	if pt["name"] != "order_update" || pt["language"].(map[string]any)["code"] != "pt_BR" || len(pt["components"].([]any)) != 1 {
		t.Errorf("template payload %v", pt)
	}
	if _, err := m.SendTemplate(ctx, "x", "5511900000003", Template{Name: "Bad Name", Language: "pt_BR"}); !errors.Is(err, ErrInvalidTemplate) {
		t.Errorf("bad template name: %v", err)
	}
	if _, err := m.SendTemplate(ctx, "x", "5511900000003", Template{Name: "ok", Language: "pt_BR", Components: json.RawMessage(`{"a":1}`)}); !errors.Is(err, ErrInvalidTemplate) {
		t.Errorf("components must be an array: %v", err)
	}

	img := []byte("\x89PNG\r\n\x1a\n0000")
	if _, err := m.SendMedia(ctx, "x", "5511900000002", OutgoingMedia{Kind: "image", Data: img, Mimetype: "image/png", Caption: "look"}); err != nil {
		t.Fatal(err)
	}
	pi := g.last()
	if pi["type"] != "image" || pi["image"].(map[string]any)["id"] != "444444" || pi["image"].(map[string]any)["caption"] != "look" {
		t.Errorf("image payload %v", pi)
	}

	if _, err := m.SendReaction(ctx, "x", Reaction{MessageRef: MessageRef{Chat: "5511900000002", MessageID: "wamid.IN1="}, Emoji: "👍"}); err != nil {
		t.Fatal(err)
	}
	if r := g.last()["reaction"].(map[string]any); r["message_id"] != "wamid.IN1=" || r["emoji"] != "👍" {
		t.Errorf("reaction payload %v", r)
	}
}

func TestTemplateNeedsCloud(t *testing.T) {
	m, _, _, _ := cloudManager(t)
	if _, err := m.SendTemplate(context.Background(), "x", "5511900000002", Template{Name: "a", Language: "en"}); !errors.Is(err, ErrNotCloud) {
		t.Errorf("a Web mode instance has no templates: %v", err)
	}
}

func signBody(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

const inbound = `{"object":"whatsapp_business_account","entry":[{"id":"999","changes":[{"field":"messages","value":{
	"messaging_product":"whatsapp","metadata":{"display_phone_number":"5511900000001","phone_number_id":"111111"},
	"contacts":[{"profile":{"name":"Ana"},"wa_id":"5511900000002"}],
	"messages":[
		{"from":"5511900000002","id":"wamid.IN2=","timestamp":"1766400000","type":"text","text":{"body":"hello"},"context":{"from":"5511900000001","id":"wamid.OUT1="}},
		{"from":"5511900000002","id":"wamid.IN3=","timestamp":"1766400001","type":"image","image":{"id":"555555","mime_type":"image/jpeg","caption":"photo"}},
		{"from":"5511900000002","id":"wamid.IN4=","timestamp":"1766400002","type":"interactive","interactive":{"type":"button_reply","button_reply":{"id":"yes","title":"Yes"}}}
	],
	"statuses":[{"id":"wamid.OUT1=","status":"failed","timestamp":"1766400003","recipient_id":"5511900000002",
		"errors":[{"code":131047,"title":"Re-engagement message","message":"Re-engagement message","error_data":{"details":"more than 24 hours"}}]}]
}}]}]}`

func TestCloudWebhook(t *testing.T) {
	m, _, db, ch := cloudManager(t)
	configured(t, m)
	nextEvent(t, ch) // connection.update

	body := []byte(inbound)
	if err := m.CloudWebhook("x", body, signBody(body, "wrong")); !errors.Is(err, ErrCloudSignature) {
		t.Fatalf("a wrong signature must be refused: %v", err)
	}
	if err := m.CloudWebhook("nobody", body, signBody(body, "app-secret")); !errors.Is(err, ErrCloudSignature) {
		t.Fatalf("an unknown instance gets the same answer: %v", err)
	}
	noEvent(t, ch)

	if err := m.CloudWebhook("x", body, signBody(body, "app-secret")); err != nil {
		t.Fatal(err)
	}
	ev, d := nextEvent(t, ch)
	if ev != "message.received" || d["type"] != "text" || d["text"] != "hello" || d["pushName"] != "Ana" ||
		d["chat"] != "5511900000002@s.whatsapp.net" || d["chatType"] != "private" || d["fromMe"] != false {
		t.Errorf("text event %s %v", ev, d)
	}
	if rt, _ := d["replyTo"].(map[string]any); rt["id"] != "wamid.OUT1=" {
		t.Errorf("replyTo %v", d["replyTo"])
	}
	_, d = nextEvent(t, ch)
	med, _ := d["media"].(map[string]any)
	if d["type"] != "image" || d["text"] != "photo" || med["id"] != "555555" || med["kind"] != "image" {
		t.Errorf("image event %v", d)
	}
	if _, has := med["directPath"]; has {
		t.Error("Cloud API media must not carry the Web mode fields")
	}
	_, d = nextEvent(t, ch)
	if r, _ := d["reply"].(map[string]any); d["type"] != "button_reply" || r["id"] != "yes" {
		t.Errorf("button event %v", d)
	}
	ev, d = nextEvent(t, ch)
	errs, _ := d["errors"].([]any)
	if ev != "message.status" || d["status"] != "failed" || len(errs) != 1 || errs[0].(map[string]any)["code"] != float64(131047) {
		t.Errorf("status event %s %v", ev, d)
	}
	if _, ok := db.windows["x|5511900000002"]; !ok {
		t.Error("the contact's message must open the service window")
	}

	// Meta may send the same webhook again: messages are delivered once.
	if err := m.CloudWebhook("x", body, signBody(body, "app-secret")); err != nil {
		t.Fatal(err)
	}
	if ev, _ := nextEvent(t, ch); ev != "message.status" {
		t.Errorf("a repeated message was delivered again (%s)", ev)
	}

	// Marking the chat as read sends one receipt, for the newest message.
	n, err := m.MarkRead(context.Background(), "x", ReadRequest{Chat: "5511900000002"})
	if err != nil || n != 3 {
		t.Fatalf("mark read: %d %v", n, err)
	}
}

func TestCloudVerify(t *testing.T) {
	m, _, _, _ := cloudManager(t)
	configured(t, m)
	v, _ := m.CloudConfig("x")
	if !m.CloudVerify("x", "subscribe", v.VerifyToken) {
		t.Error("the right verify token must pass")
	}
	if m.CloudVerify("x", "subscribe", "nope") || m.CloudVerify("x", "unsubscribe", v.VerifyToken) || m.CloudVerify("y", "subscribe", v.VerifyToken) {
		t.Error("wrong token, mode or instance must fail")
	}
}

func TestCloudByPhoneNeedsTheSameApp(t *testing.T) {
	m, _, _, ch := cloudManager(t)
	configured(t, m)
	nextEvent(t, ch)
	// A second instance of another app: a webhook signed with the first app's secret must not
	// reach it even if it names its phone number.
	m.instances["y"] = m.newRuntime(store.Instance{ID: "y"}, StatusDisconnected)
	m.instances["y"].cloud = &cloudState{cfg: store.CloudConfig{PhoneNumberID: "777777", AppSecret: "other-secret", AccessToken: "t"}}
	if rt := m.cloudByPhone("777777", "app-secret"); rt != nil {
		t.Error("an instance of another app was reached")
	}
	if rt := m.cloudByPhone("111111", "app-secret"); rt == nil || rt.rec.ID != "x" {
		t.Error("the instance of the same app must be found")
	}
}

func TestValidMessageIDAcceptsWamid(t *testing.T) {
	for _, id := range []string{"wamid.HBgNNTUxMTkwMDAwMDAwMhUCABEYEjAx", "wamid.AB+/cd==", "3EB0C431C26A1916E07E"} {
		if !validMessageID(id) {
			t.Errorf("%s should be valid", id)
		}
	}
	for _, id := range []string{"wamid.", "wamid.a b", "a+b", "wamid.x\"y", strings.Repeat("a", 129)} {
		if validMessageID(id) {
			t.Errorf("%q should be invalid", id)
		}
	}
}

// An instance whose token and app secret could not be decrypted at start (another FZ_DATA_KEY)
// stays offline with a clear error, never asks Meta with an empty token, and works again once
// both are sent.
func TestCloudLockedSecrets(t *testing.T) {
	m, g, db, _ := cloudManager(t)
	ctx := context.Background()
	db.cfgs["x"] = store.CloudConfig{PhoneNumberID: "111111", VerifyToken: "vt", SecretsErr: store.ErrNoDataKey}
	m.restoreCloud(ctx)

	info, _ := m.Get("x")
	v, err := m.CloudConfig("x")
	if err != nil || info.Status != StatusDisconnected || v.AccessTokenSet || v.AppSecretSet || !strings.Contains(v.LastError, "FZ_DATA_KEY") {
		t.Fatalf("locked instance: %+v %+v %v", info, v, err)
	}
	if _, err := m.SendText(ctx, "x", "5511900000002", "hi", nil, Mentions{}); !errors.Is(err, ErrCloudLocked) {
		t.Fatalf("send: %v", err)
	}
	if g.last() != nil {
		t.Fatal("Meta was called with an empty token")
	}
	mac := hmac.New(sha256.New, []byte(""))
	mac.Write([]byte(`{}`))
	if err := m.CloudWebhook("x", []byte(`{}`), "sha256="+hex.EncodeToString(mac.Sum(nil))); !errors.Is(err, ErrCloudSignature) {
		t.Fatalf("a webhook signed with an empty secret was accepted: %v", err)
	}

	if _, err := m.ConfigureCloud(ctx, "x", CloudSetup{AccessToken: "good-token"}); !errors.Is(err, ErrCloudConfig) || !strings.Contains(err.Error(), "send both again") {
		t.Fatalf("only the token: %v", err)
	}
	if _, err := m.ConfigureCloud(ctx, "x", CloudSetup{AccessToken: "good-token", AppSecret: "app-secret"}); err != nil {
		t.Fatal(err)
	}
	if info, _ := m.Get("x"); info.Status != StatusConnected || db.cfgs["x"].SecretsErr != nil || db.cfgs["x"].VerifyToken != "vt" {
		t.Fatalf("after setting them again: %+v %+v", info, db.cfgs["x"])
	}
}
