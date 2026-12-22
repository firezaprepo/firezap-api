package instance

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sort"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	wastore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/firezaprepo/firezap-api/internal/store"
	"github.com/firezaprepo/firezap-api/internal/webhook"
)

// fakeLabels is an in-memory labelStore.
type fakeLabels struct {
	labels map[string]store.Label
	chats  map[string]map[string]bool // label → chats
	msgs   map[string]bool
	synced *time.Time
}

func newFakeLabels() *fakeLabels {
	return &fakeLabels{labels: map[string]store.Label{}, chats: map[string]map[string]bool{}, msgs: map[string]bool{}}
}

func (f *fakeLabels) PutLabel(_ context.Context, _ string, l store.Label) error {
	f.labels[l.ID] = l
	return nil
}
func (f *fakeLabels) RemoveLabel(_ context.Context, _, id string) error {
	delete(f.labels, id)
	delete(f.chats, id)
	return nil
}
func (f *fakeLabels) Labels(context.Context, string) ([]store.Label, error) {
	out := []store.Label{}
	for _, l := range f.labels {
		l.Chats = len(f.chats[l.ID])
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (f *fakeLabels) GetLabel(_ context.Context, _, id string) (store.Label, error) {
	l, ok := f.labels[id]
	if !ok {
		return l, store.ErrLabelNotFound
	}
	return l, nil
}
func (f *fakeLabels) SetLabelChat(_ context.Context, _, id, chat string, on bool) error {
	if f.chats[id] == nil {
		f.chats[id] = map[string]bool{}
	}
	if on {
		f.chats[id][chat] = true
	} else {
		delete(f.chats[id], chat)
	}
	return nil
}
func (f *fakeLabels) SetLabelMessage(_ context.Context, _, id, chat, msg string, on bool) error {
	f.msgs[id+"|"+chat+"|"+msg] = on
	return nil
}
func (f *fakeLabels) LabelChats(_ context.Context, _, id string) ([]string, error) {
	out := []string{}
	for c := range f.chats[id] {
		out = append(out, c)
	}
	sort.Strings(out)
	return out, nil
}
func (f *fakeLabels) ChatLabels(_ context.Context, _ string, chats ...string) ([]string, error) {
	out := []string{}
	for id, cs := range f.chats {
		for _, c := range chats {
			if cs[c] {
				out = append(out, id)
				break
			}
		}
	}
	return out, nil
}
func (f *fakeLabels) ClearLabels(context.Context, string) error {
	f.labels, f.chats, f.synced = map[string]store.Label{}, map[string]map[string]bool{}, nil
	return nil
}
func (f *fakeLabels) MarkLabelsSynced(context.Context, string) error {
	now := time.Now()
	f.synced = &now
	return nil
}
func (f *fakeLabels) LabelsSynced(context.Context, string) (*time.Time, error) { return f.synced, nil }

func labelManager(t *testing.T) (*Manager, *runtime, *fakeLabels, <-chan webhook.MonitorEvent) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	f := newFakeLabels()
	m := &Manager{log: log, hooks: webhook.NewDispatcher(time.Second, log, webhook.AddressPolicy{}), instances: map[string]*runtime{}, labels: f}
	rt := m.newRuntime(store.Instance{ID: "x"}, StatusConnected)
	rt.client = whatsmeow.NewClient(&wastore.Device{}, nil)
	m.instances["x"] = rt
	_, ch, stop := m.hooks.Monitor().Subscribe("x", false)
	t.Cleanup(stop)
	return m, rt, f, ch
}

func nextEvent(t *testing.T, ch <-chan webhook.MonitorEvent) (string, map[string]any) {
	t.Helper()
	select {
	case ev := <-ch:
		var env struct {
			Event string         `json:"event"`
			Data  map[string]any `json:"data"`
		}
		if err := json.Unmarshal(ev.Body, &env); err != nil {
			t.Fatal(err)
		}
		return env.Event, env.Data
	case <-time.After(2 * time.Second):
		t.Fatal("no event")
	}
	return "", nil
}

func noEvent(t *testing.T, ch <-chan webhook.MonitorEvent) {
	t.Helper()
	select {
	case ev := <-ch:
		t.Fatalf("unexpected event %s", ev.Event)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestLabelEvents(t *testing.T) {
	m, rt, f, ch := labelManager(t)
	cli := rt.client

	// A full sync stores without reporting.
	m.handle(rt, cli, &events.LabelEdit{LabelID: "1", FromFullSync: true, Action: &waSyncAction.LabelEditAction{
		Name: proto.String("New customer"), Color: proto.Int32(2), PredefinedID: proto.Int32(1),
		Type: waSyncAction.LabelEditAction_PREDEFINED.Enum()}})
	m.handle(rt, cli, &events.AppStateSyncComplete{Name: appstate.WAPatchRegular})
	noEvent(t, ch)
	if f.labels["1"].Name != "New customer" || f.labels["1"].PredefinedID == nil || f.synced == nil {
		t.Fatalf("not stored: %+v synced=%v", f.labels["1"], f.synced)
	}

	// A change made on the phone is stored and reported.
	m.handle(rt, cli, &events.LabelEdit{LabelID: "5", Action: &waSyncAction.LabelEditAction{Name: proto.String("VIP"), Color: proto.Int32(7)}})
	name, d := nextEvent(t, ch)
	if name != "label.update" || d["labelId"] != "5" || d["name"] != "VIP" || d["deleted"] != false {
		t.Fatalf("label.update: %s %v", name, d)
	}

	chat := types.NewJID("5511900000001", types.DefaultUserServer)
	m.handle(rt, cli, &events.LabelAssociationChat{JID: chat, LabelID: "5", Action: &waSyncAction.LabelAssociationAction{Labeled: proto.Bool(true)}})
	name, d = nextEvent(t, ch)
	if name != "label.chat" || d["chat"] != chat.String() || d["labeled"] != true {
		t.Fatalf("label.chat: %s %v", name, d)
	}
	if !f.chats["5"][chat.String()] {
		t.Fatal("chat label not stored")
	}

	m.handle(rt, cli, &events.LabelAssociationMessage{JID: chat, LabelID: "5", MessageID: "M1", Action: &waSyncAction.LabelAssociationAction{Labeled: proto.Bool(true)}})
	name, d = nextEvent(t, ch)
	if name != "label.message" || d["messageId"] != "M1" {
		t.Fatalf("label.message: %s %v", name, d)
	}

	// Deleting removes the label and its chats.
	m.handle(rt, cli, &events.LabelEdit{LabelID: "5", Action: &waSyncAction.LabelEditAction{Name: proto.String("VIP"), Deleted: proto.Bool(true)}})
	if name, d = nextEvent(t, ch); name != "label.update" || d["deleted"] != true {
		t.Fatalf("delete: %s %v", name, d)
	}
	if _, ok := f.labels["5"]; ok || len(f.chats["5"]) != 0 {
		t.Fatal("deleted label still stored")
	}

	list, err := m.Labels(context.Background(), "x")
	if err != nil || len(list.Labels) != 1 || list.Labels[0].Type != "predefined" || list.SyncedAt == nil {
		t.Fatalf("Labels: %+v %v", list, err)
	}
}

func TestLabelChangesNeedTheSync(t *testing.T) {
	m, _, f, _ := labelManager(t)
	_, err := m.CreateLabel(context.Background(), "x", "VIP", 1)
	if err == nil {
		t.Fatal("created a label before the sync")
	}
	// The instance is not really connected in this test: the error is either one, never a write.
	if len(f.labels) != 0 {
		t.Fatal("stored a label")
	}
	for _, c := range []struct {
		name  string
		color int
	}{{"", 1}, {"VIP", -1}, {"VIP", 20}} {
		if _, err := m.CreateLabel(context.Background(), "x", c.name, c.color); err == nil {
			t.Errorf("CreateLabel(%q, %d) accepted", c.name, c.color)
		}
	}
}

func TestNextLabelID(t *testing.T) {
	if got := nextLabelID(nil); got != "1" {
		t.Errorf("empty: %s", got)
	}
	if got := nextLabelID([]store.Label{{ID: "3"}, {ID: "12"}, {ID: "abc"}}); got != "13" {
		t.Errorf("got %s", got)
	}
}

func TestEditActionKeepsWhatsAppFields(t *testing.T) {
	pre, ord, act := 2, 4, true
	a := editAction(store.Label{ID: "2", Name: "Pending payment", Color: 3, PredefinedID: &pre, OrderIndex: &ord,
		ListType: int(waSyncAction.LabelEditAction_PREDEFINED), Active: &act}, false)
	if a.GetPredefinedID() != 2 || a.GetOrderIndex() != 4 || a.GetType() != waSyncAction.LabelEditAction_PREDEFINED ||
		!a.GetIsActive() || a.GetDeleted() || a.GetName() != "Pending payment" || a.GetColor() != 3 {
		t.Fatalf("edit action: %v", a)
	}
	p := labelEditPatch("2", a)
	if p.Type != appstate.WAPatchRegular || p.Mutations[0].Index[0] != appstate.IndexLabelEdit || p.Mutations[0].Index[1] != "2" {
		t.Fatalf("patch: %+v", p)
	}
}

func TestLabelChatForms(t *testing.T) {
	got := labelChatForms(context.Background(), nil, types.NewJID("551188880001", types.DefaultUserServer))
	want := map[string]bool{"551188880001@s.whatsapp.net": true, "5511988880001@s.whatsapp.net": true}
	if len(got) != len(want) {
		t.Fatalf("forms: %v", got)
	}
	for _, g := range got {
		if !want[g] {
			t.Fatalf("forms: %v", got)
		}
	}
	if got := labelChatForms(context.Background(), nil, types.NewJID("120363000000000001", types.GroupServer)); len(got) != 1 {
		t.Fatalf("group forms: %v", got)
	}
}

func TestListTypeName(t *testing.T) {
	if listTypeName(0) != "" || listTypeName(5) != "custom" || listTypeName(999) != "999" {
		t.Fatal(listTypeName(0), listTypeName(5), listTypeName(999))
	}
}

func TestShownName(t *testing.T) {
	if got := shownName("\u200eNão lidas"); got != "Não lidas" {
		t.Fatalf("%q", got)
	}
	if got := shownName("VIP"); got != "VIP" {
		t.Fatalf("%q", got)
	}
}
