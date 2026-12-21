package instance

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	wastore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/firezaprepo/firezap-api/internal/store"
	"github.com/firezaprepo/firezap-api/internal/webhook"
)

func TestAutoRejectOnOffer(t *testing.T) {
	got := make(chan map[string]any, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var e struct{ Data map[string]any }
		_ = json.Unmarshal(b, &e)
		got <- e.Data
	}))
	defer srv.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := &Manager{log: log, hooks: webhook.NewDispatcher(5*time.Second, log, webhook.AddressPolicy{AllowPrivate: true}), instances: map[string]*runtime{}}
	rt := m.newRuntime(store.Instance{ID: "x", WebhookURL: srv.URL, Settings: store.Settings{RejectCalls: true}}, StatusConnected)
	rt.client = whatsmeow.NewClient(&wastore.Device{}, nil)
	lid := types.NewJID("1", types.HiddenUserServer)
	m.handle(rt, rt.client, &events.CallOffer{BasicCallMeta: types.BasicCallMeta{From: lid, CallCreator: lid, CallID: "C"}, Data: &waBinary.Node{Tag: "offer"}})
	select {
	case d := <-got:
		t.Logf("event: %v", d)
		if d["autoRejected"] != true {
			t.Fatal("not auto rejected")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no event")
	}
}
