package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/firezaprepo/firezap-api/internal/cloud"
	"github.com/firezaprepo/firezap-api/internal/instance"
	"github.com/firezaprepo/firezap-api/internal/webhook"
)

func TestCloudFail(t *testing.T) {
	s := &Server{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	cases := []struct {
		err    *cloud.Error
		status int
	}{
		{&cloud.Error{Status: 401, Code: 190, Message: "expired"}, http.StatusBadGateway},
		{&cloud.Error{Status: 400, Code: 131047, Message: "Re-engagement message"}, http.StatusUnprocessableEntity},
		{&cloud.Error{Status: 400, Code: 130429, Message: "rate limit"}, http.StatusTooManyRequests},
		{&cloud.Error{Status: 400, Code: 132001, Message: "template does not exist"}, http.StatusBadRequest},
		{&cloud.Error{Status: 400, Code: 131026, Message: "undeliverable"}, http.StatusUnprocessableEntity},
		{&cloud.Error{Status: 500, Code: 131000, Message: "something went wrong"}, http.StatusBadGateway},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		if !s.cloudFail(w, c.err) {
			t.Fatalf("%d not handled", c.err.Code)
		}
		if w.Code != c.status {
			t.Errorf("code %d: status %d, want %d", c.err.Code, w.Code, c.status)
		}
		var body map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if body["metaCode"] != float64(c.err.Code) {
			t.Errorf("code %d: metaCode missing in %v", c.err.Code, body)
		}
		if c.status == http.StatusTooManyRequests && w.Header().Get("Retry-After") == "" {
			t.Error("a rate limit needs Retry-After")
		}
	}
	if s.cloudFail(httptest.NewRecorder(), io.EOF) {
		t.Error("other errors are not the Cloud API's")
	}
}

func TestCloudWebhookRoutes(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := webhook.NewDispatcher(time.Second, log, webhook.AddressPolicy{})
	m := instance.NewManager(nil, nil, d, log, nil, instance.SendLimits{}, instance.DailyLimits{})
	api := New(testAdminKey, m, nil, d.Policy(), 1<<20, log)
	srv := httptest.NewServer(api.Handler())
	t.Cleanup(srv.Close)

	// No API key is asked (Meta has none), but an unknown instance never verifies.
	resp := do(t, "GET", srv.URL+"/cloud/nobody/webhook?hub.mode=subscribe&hub.verify_token=x&hub.challenge=123", "", "")
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("verify: %d", resp.StatusCode)
	}
	resp = do(t, "POST", srv.URL+"/cloud/nobody/webhook", "", `{"object":"whatsapp_business_account"}`, "X-Hub-Signature-256", "sha256=00")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("webhook: %d", resp.StatusCode)
	}
	// The instance routes still need a key.
	resp = do(t, "GET", srv.URL+"/instances/nobody/cloud", "", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("GET cloud without a key: %d", resp.StatusCode)
	}
}

func TestTemplateIsASendForScopedKeys(t *testing.T) {
	if routeAccess["POST /instances/{id}/messages/template"] != "send" {
		t.Error("a template is a send")
	}
	for _, r := range []string{"GET /instances/{id}/cloud", "PUT /instances/{id}/cloud", "DELETE /instances/{id}/cloud"} {
		if _, ok := routeAccess[r]; ok {
			t.Errorf("%s shows or changes secrets: only the instance key and the admin key may use it", r)
		}
	}
}
