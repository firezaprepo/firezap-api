package httpapi

import (
	"bufio"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/firezaprepo/firezap-api/internal/webhook"
)

const testAdminKey = "test-admin-key-0123456789abcdef"

// testServer runs the API without a database or WhatsApp: enough for the routes that the
// admin key reaches without touching either.
func testServer(t *testing.T) (*httptest.Server, *webhook.Dispatcher) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := webhook.NewDispatcher(time.Second, log, webhook.AddressPolicy{})
	api := New(testAdminKey, nil, nil, d.Policy(), 1<<20, log).WithEvents(d)
	srv := httptest.NewServer(api.Handler())
	t.Cleanup(func() { api.StopStreams(); srv.Close() })
	return srv, d
}

func do(t *testing.T, method, url, key, body string, header ...string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestEventStream(t *testing.T) {
	srv, d := testServer(t)
	if resp := do(t, "GET", srv.URL+"/events", "", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("without a key: %d", resp.StatusCode)
	}

	d.Send(webhook.Target{}, webhook.Event{Event: "connection.update", Instance: "a", Data: map[string]string{"status": "connected"}})

	resp := do(t, "GET", srv.URL+"/events", testAdminKey, "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	lines := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	next := func(prefix string) string {
		t.Helper()
		timeout := time.After(3 * time.Second)
		for {
			select {
			case l, ok := <-lines:
				if !ok {
					t.Fatalf("stream ended before %q", prefix)
				}
				if strings.HasPrefix(l, prefix) {
					return strings.TrimPrefix(l, prefix)
				}
			case <-timeout:
				t.Fatalf("no %q line", prefix)
			}
		}
	}

	// The event published before connecting comes first (history), then a live one.
	if ev := next("event: "); ev != "connection.update" {
		t.Fatalf("history event = %q", ev)
	}
	var env webhook.Event
	if err := json.Unmarshal([]byte(next("data: ")), &env); err != nil || env.Instance != "a" || env.ID == "" {
		t.Fatalf("history data: %+v %v", env, err)
	}
	next(": connected")
	d.Send(webhook.Target{}, webhook.Event{Event: "message.received", Instance: "b"})
	if ev := next("event: "); ev != "message.received" {
		t.Fatalf("live event = %q", ev)
	}
}

func rpc(t *testing.T, srv *httptest.Server, key, body string) map[string]any {
	t.Helper()
	resp := do(t, "POST", srv.URL+"/mcp", key, body, "Content-Type", "application/json")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mcp %s: status %d", body, resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMCP(t *testing.T) {
	srv, _ := testServer(t)

	if resp := do(t, "POST", srv.URL+"/mcp", "", `{}`); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("without a key: %d", resp.StatusCode)
	}
	if resp := do(t, "POST", srv.URL+"/mcp", testAdminKey, `{"jsonrpc":"2.0","id":1,"method":"ping"}`,
		"Origin", "https://evil.example"); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin: %d", resp.StatusCode)
	}
	if resp := do(t, "GET", srv.URL+"/mcp", testAdminKey, ""); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET /mcp: %d", resp.StatusCode)
	}
	if resp := do(t, "POST", srv.URL+"/mcp", testAdminKey, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("notification: %d", resp.StatusCode)
	}

	init := rpc(t, srv, testAdminKey, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	res := init["result"].(map[string]any)
	if res["protocolVersion"] != "2025-03-26" || res["serverInfo"].(map[string]any)["name"] != "firezap-api" {
		t.Fatalf("initialize: %v", init)
	}
	unknown := rpc(t, srv, testAdminKey, `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`)
	if unknown["result"].(map[string]any)["protocolVersion"] != mcpLatestVersion {
		t.Fatal("an unknown version must get the latest one")
	}

	list := rpc(t, srv, testAdminKey, `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`)
	tools := list["result"].(map[string]any)["tools"].([]any)
	if len(tools) != len(mcpTools) {
		t.Fatalf("admin sees %d tools, want %d", len(tools), len(mcpTools))
	}
	for _, raw := range tools {
		tool := raw.(map[string]any)
		schema := tool["inputSchema"].(map[string]any)
		props := schema["properties"].(map[string]any)
		if tool["name"] != "list_instances" {
			if _, ok := props["instance"]; !ok {
				t.Fatalf("%s: admin tools need the instance argument", tool["name"])
			}
		}
	}

	call := rpc(t, srv, testAdminKey, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"send_text","arguments":{"to":"5511900000001","text":"hi"}}}`)
	if r := call["result"].(map[string]any); r["isError"] != true || !strings.Contains(toolText(r), "instance argument is required") {
		t.Fatalf("admin call without instance: %v", call)
	}
	bad := rpc(t, srv, testAdminKey, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"send_text","arguments":{"instance":"x","to":"1","text":"hi","extra":1}}}`)
	if r := bad["result"].(map[string]any); r["isError"] != true || !strings.Contains(toolText(r), "unknown argument") {
		t.Fatalf("unknown argument: %v", bad)
	}
	nope := rpc(t, srv, testAdminKey, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"drop_database"}}`)
	if nope["error"] == nil {
		t.Fatalf("unknown tool must be a JSON-RPC error: %v", nope)
	}
	missing := rpc(t, srv, testAdminKey, `{"jsonrpc":"2.0","id":7,"method":"resources/list"}`)
	if e, _ := missing["error"].(map[string]any); e == nil || e["code"].(float64) != -32601 {
		t.Fatalf("unknown method: %v", missing)
	}
	batch := rpc(t, srv, testAdminKey, `[{"jsonrpc":"2.0","id":8,"method":"ping"}]`)
	if batch["error"] == nil {
		t.Fatal("batches must be refused")
	}
}

func TestMCPToolListForAnInstanceKey(t *testing.T) {
	for _, tool := range toolList(false, caller{full: true}) {
		if tool["name"] == "list_instances" {
			t.Fatal("list_instances is for the admin key only")
		}
		if _, ok := tool["inputSchema"].(map[string]any)["properties"].(map[string]any)["instance"]; ok {
			t.Fatalf("%s: an instance key needs no instance argument", tool["name"])
		}
	}
}

func toolText(result map[string]any) string {
	c := result["content"].([]any)
	return c[0].(map[string]any)["text"].(string)
}
