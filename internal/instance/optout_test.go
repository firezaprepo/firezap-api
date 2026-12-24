package instance

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/firezaprepo/firezap-api/internal/store"
)

// fakeOptDB keeps the opt-out list in memory, like store.Store.
type fakeOptDB struct {
	mu   sync.Mutex
	list []store.OptOut
}

func (f *fakeOptDB) OptOuts(context.Context, string) ([]store.OptOut, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.list), nil
}

func (f *fakeOptDB) AddOptOut(_ context.Context, _ string, o store.OptOut) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.list {
		if e.Chat == o.Chat {
			return nil
		}
	}
	f.list = append(f.list, o)
	return nil
}

func (f *fakeOptDB) RemoveOptOut(_ context.Context, _ string, forms []string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	before := len(f.list)
	f.list = slices.DeleteFunc(f.list, func(o store.OptOut) bool {
		return slices.Contains(forms, o.Chat) || (o.Alt != "" && slices.Contains(forms, o.Alt))
	})
	return int64(before - len(f.list)), nil
}

// fakeSendLog keeps the send log in memory, with the same status rules as store.Store.
type fakeSendLog struct {
	mu   sync.Mutex
	list []store.SendEntry
}

func (f *fakeSendLog) LogSend(_ context.Context, _ string, e store.SendEntry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	e.ID = int64(len(f.list) + 1)
	f.list = append(f.list, e)
	return nil
}

func (f *fakeSendLog) UpdateSends(_ context.Context, _ string, ids []string, status, errText string) error {
	rank := map[string]int{"sent": 1, "delivered": 2, "read": 3, "played": 4}
	f.mu.Lock()
	defer f.mu.Unlock()
	for n, e := range f.list {
		if !slices.Contains(ids, e.MessageID) || e.Status == "failed" || e.Status == "blocked" {
			continue
		}
		if (status == "failed" && rank[e.Status] <= 2) || rank[e.Status] < rank[status] {
			f.list[n].Status = status
			if errText != "" {
				f.list[n].Error = errText
			}
		}
	}
	return nil
}

func (f *fakeSendLog) Sends(_ context.Context, _ string, q store.SendQuery) ([]store.SendEntry, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []store.SendEntry{}
	for n := len(f.list) - 1; n >= 0; n-- {
		e := f.list[n]
		if (q.Status == "" || e.Status == q.Status) && (len(q.Chats) == 0 || slices.Contains(q.Chats, e.Chat)) {
			out = append(out, e)
		}
	}
	return out, "", nil
}

func (f *fakeSendLog) PruneSendLog(context.Context, time.Time) (int64, error) { return 0, nil }

func (f *fakeSendLog) entries() []store.SendEntry {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.list)
}

func TestNormalizeWord(t *testing.T) {
	for in, want := range map[string]string{
		"  Parar!! ":   "parar",
		"PARAR":        "parar",
		"Sair 🙏":       "sair",
		"Não   quero.": "nao quero",
		"¿STOP?":       "stop",
		"!!!":          "",
	} {
		if got := normalizeWord(in); got != want {
			t.Errorf("normalizeWord(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanOptSettings(t *testing.T) {
	s := Settings{OptOutWords: []string{"Parar", "parar!", "  ", "SAIR"}, OptOutReply: "  ok  "}
	if err := cleanOptSettings(&s); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.OptOutWords, []string{"parar", "sair"}) || s.OptOutReply != "ok" {
		t.Errorf("cleaned %v %q", s.OptOutWords, s.OptOutReply)
	}
	d := Settings{OptOutWords: slices.Clone(defaultOptOutWords), OptInWords: []string{"Voltar", "start"}}
	if err := cleanOptSettings(&d); err != nil || d.OptOutWords != nil || d.OptInWords != nil {
		t.Errorf("the defaults are kept as none set: %v %v %v", d.OptOutWords, d.OptInWords, err)
	}
	if got := withDefaultWords(d); !slices.Equal(got.OptOutWords, defaultOptOutWords) {
		t.Errorf("the words in effect are the defaults: %v", got.OptOutWords)
	}
	if err := cleanOptSettings(&Settings{OptOutWords: []string{"voltar"}}); !errors.Is(err, ErrInvalidOptOut) {
		t.Errorf("a word cannot be both: %v", err)
	}
	many := make([]string, maxOptWords+1)
	for n := range many {
		many[n] = strings.Repeat("a", n+1)
	}
	if err := cleanOptSettings(&Settings{OptOutWords: many}); !errors.Is(err, ErrInvalidOptOut) {
		t.Errorf("too many words: %v", err)
	}
}

const stopText = `{"object":"whatsapp_business_account","entry":[{"id":"999","changes":[{"field":"messages","value":{
	"messaging_product":"whatsapp","metadata":{"display_phone_number":"5511900000001","phone_number_id":"111111"},
	"contacts":[{"profile":{"name":"Ana"},"wa_id":"5511900000002"}],
	"messages":[{"from":"5511900000002","id":"wamid.%ID%","timestamp":"%TS%","type":"text","text":{"body":"%TEXT%"}}]}}]}]}`

func inboundText(t *testing.T, m *Manager, id, text string) {
	t.Helper()
	ts := strconv.FormatInt(time.Now().Unix(), 10) // within the service window
	body := []byte(strings.NewReplacer("%ID%", id, "%TEXT%", text, "%TS%", ts).Replace(stopText))
	if err := m.CloudWebhook("x", body, signBody(body, "app-secret")); err != nil {
		t.Fatal(err)
	}
}

func TestOptOutByStopWord(t *testing.T) {
	m, g, _, ch := cloudManager(t)
	optDB, log := &fakeOptDB{}, &fakeSendLog{}
	m.optDB, m.sendLog, m.sendLogDays = optDB, log, 30
	configured(t, m)
	nextEvent(t, ch) // connection.update
	ctx := context.Background()
	rt := m.instances["x"]

	// Off: a stop word is only a message.
	inboundText(t, m, "A1=", "PARAR")
	nextEvent(t, ch) // message.received
	noEvent(t, ch)

	rt.mu.Lock()
	rt.rec.Settings.OptOut, rt.rec.Settings.OptOutReply, rt.rec.Settings.OptInReply = true, "Pronto, não enviamos mais.", "Bem-vindo de volta."
	rt.mu.Unlock()

	inboundText(t, m, "A2=", " Parar! ")
	nextEvent(t, ch) // message.received
	ev, d := nextEvent(t, ch)
	if ev != "optout.update" || d["optedOut"] != true || d["chat"] != "5511900000002@s.whatsapp.net" || d["source"] != "keyword" || d["word"] != "parar" {
		t.Fatalf("opt-out event %s %v", ev, d)
	}
	waitFor(t, func() bool { return g.count() >= 1 })
	if p := g.last(); p["text"].(map[string]any)["body"] != "Pronto, não enviamos mais." {
		t.Errorf("the confirmation must be sent: %v", p)
	}

	// A new message is refused, in both forms of the ninth digit; a reaction is not.
	for _, to := range []string{"5511900000002", "551100000002"} {
		if _, err := m.SendText(ctx, "x", to, "promo", nil, Mentions{}); !errors.Is(err, ErrOptedOut) {
			t.Errorf("send to %s after opting out: %v", to, err)
		}
	}
	if _, err := m.SendTemplate(ctx, "x", "5511900000002", Template{Name: "promo", Language: "pt_BR"}); !errors.Is(err, ErrOptedOut) {
		t.Errorf("a template is a new message too: %v", err)
	}
	if _, err := m.SendReaction(ctx, "x", Reaction{MessageRef: MessageRef{Chat: "5511900000002", MessageID: "wamid.A2="}, Emoji: "👍"}); err != nil {
		t.Errorf("a reaction is not refused: %v", err)
	}
	list, _ := m.OptOuts(ctx, "x")
	if len(list) != 1 || list[0].Word != "parar" {
		t.Errorf("list %v", list)
	}

	// The opt-in word takes them off, and sending works again.
	inboundText(t, m, "A3=", "voltar")
	nextEvent(t, ch) // message.received
	if ev, d := nextEvent(t, ch); ev != "optout.update" || d["optedOut"] != false {
		t.Fatalf("opt-in event %s %v", ev, d)
	}
	if _, err := m.SendText(ctx, "x", "5511900000002", "hi", nil, Mentions{}); err != nil {
		t.Errorf("after opting back in: %v", err)
	}

	var blocked, auto int
	for _, e := range log.entries() {
		if e.Status == "blocked" {
			blocked++
		}
		if e.Source == "auto" {
			auto++
		}
	}
	if blocked != 3 || auto != 2 {
		t.Errorf("send log: %d blocked (want 3), %d automatic (want 2): %+v", blocked, auto, log.entries())
	}
}

func TestOptOutByRequest(t *testing.T) {
	m, _, _, ch := cloudManager(t)
	m.optDB = &fakeOptDB{}
	configured(t, m)
	nextEvent(t, ch)
	ctx := context.Background()

	o, err := m.AddOptOut(ctx, "x", "+55 (11) 90000-0002")
	if err != nil || o.Chat != "5511900000002@s.whatsapp.net" || o.Source != "api" {
		t.Fatalf("add %v %v", o, err)
	}
	if ev, d := nextEvent(t, ch); ev != "optout.update" || d["optedOut"] != true || d["source"] != "api" {
		t.Errorf("event %s %v", ev, d)
	}
	if _, err := m.SendText(ctx, "x", "5511900000002", "hi", nil, Mentions{}); !errors.Is(err, ErrOptedOut) {
		t.Errorf("send: %v", err)
	}
	if err := m.RemoveOptOut(ctx, "x", "551100000002"); err != nil {
		t.Fatalf("remove by the other form of the ninth digit: %v", err)
	}
	if err := m.RemoveOptOut(ctx, "x", "5511900000002"); !errors.Is(err, ErrNotOptedOut) {
		t.Errorf("removing twice: %v", err)
	}
	if _, err := m.AddOptOut(ctx, "x", "120363000000000000@g.us"); err == nil {
		t.Error("a group has no opt-out")
	}

	// The list survives a restart: a new runtime reads it from the database.
	if _, err := m.AddOptOut(ctx, "x", "5511900000003"); err != nil {
		t.Fatal(err)
	}
	rt := m.instances["x"]
	rt.mu.Lock()
	rt.optouts, rt.optLoaded = nil, false
	rt.mu.Unlock()
	if _, err := m.SendText(ctx, "x", "5511900000003", "hi", nil, Mentions{}); !errors.Is(err, ErrOptedOut) {
		t.Errorf("after reloading the list: %v", err)
	}
}

func TestSendLog(t *testing.T) {
	m, _, _, ch := cloudManager(t)
	log := &fakeSendLog{}
	m.sendLog = log
	configured(t, m)
	nextEvent(t, ch)
	ctx := context.Background()

	if _, err := m.Sends(ctx, "x", SendQuery{}); !errors.Is(err, ErrSendLogOff) {
		t.Errorf("with SEND_LOG_DAYS=0: %v", err)
	}
	m.sendLogDays = 30
	if _, err := m.SendButtons(ctx, "x", "5511987650002", ButtonsMessage{Text: "ok?", Buttons: []Button{{ID: "y", Title: "Yes"}}}); err != nil {
		t.Fatal(err)
	}
	e := log.entries()
	if len(e) != 1 || e[0].Kind != "buttons" || e[0].Status != "sent" || e[0].MessageID != "wamid.OUT1=" || e[0].Chat != "5511987650002@s.whatsapp.net" || e[0].Source != "api" {
		t.Fatalf("entry %+v", e)
	}

	// Meta's statuses move it forward, and never back.
	status := func(s string) {
		body := []byte(`{"object":"whatsapp_business_account","entry":[{"id":"999","changes":[{"field":"messages","value":{
			"messaging_product":"whatsapp","metadata":{"phone_number_id":"111111"},
			"statuses":[{"id":"wamid.OUT1=","status":"` + s + `","timestamp":"1766400100","recipient_id":"5511987650002"}]}}]}]}`)
		if err := m.CloudWebhook("x", body, signBody(body, "app-secret")); err != nil {
			t.Fatal(err)
		}
		nextEvent(t, ch)
	}
	status("read")
	waitFor(t, func() bool { return log.entries()[0].Status == "read" })
	status("delivered")
	time.Sleep(50 * time.Millisecond)
	if got := log.entries()[0].Status; got != "read" {
		t.Errorf("a late delivered must not move read back: %s", got)
	}

	list, err := m.Sends(ctx, "x", SendQuery{Chat: "551187650002"})
	if err != nil || len(list.Sends) != 1 {
		t.Errorf("filter by the other form of the number: %v %v", list, err)
	}
	if _, err := m.Sends(ctx, "x", SendQuery{Status: "lost"}); !errors.Is(err, ErrInvalidSendQuery) {
		t.Errorf("unknown status: %v", err)
	}
	if _, err := m.Sends(ctx, "x", SendQuery{Limit: 500}); !errors.Is(err, ErrInvalidSendQuery) {
		t.Errorf("limit too big: %v", err)
	}
}

func (g *fakeGraph) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.payloads)
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for n := 0; n < 100; n++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func TestReplyGate(t *testing.T) {
	var g replyGate
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	pn, lid := "5511900000001@s.whatsapp.net", "111111111111111@lid"
	for i := 0; i < optReplyMax; i++ {
		if !g.allow(now.Add(time.Duration(i)*time.Minute), pn, lid) {
			t.Fatalf("confirmation %d refused", i+1)
		}
	}
	if g.allow(now.Add(10*time.Minute), pn) {
		t.Fatal("one confirmation too many within the hour")
	}
	if g.allow(now.Add(10*time.Minute), lid) {
		t.Fatal("the same contact by its LID was allowed one too many")
	}
	if !g.allow(now.Add(10*time.Minute), "5511900000002@s.whatsapp.net") {
		t.Fatal("another contact was refused")
	}
	// An hour after the first one, there is room again.
	if !g.allow(now.Add(optReplyWindow), pn) {
		t.Fatal("confirmation refused after the window")
	}
	// Old entries are dropped once the table is large, instead of growing without end.
	later := now.Add(10 * time.Hour)
	for i := 0; i < 1000; i++ {
		g.allow(later, fmt.Sprintf("55119%08d@s.whatsapp.net", i))
	}
	g.allow(later.Add(optReplyWindow), "5511988888888@s.whatsapp.net")
	if len(g.sent) != 1 {
		t.Fatalf("table has %d entries, want only the newest", len(g.sent))
	}
}
