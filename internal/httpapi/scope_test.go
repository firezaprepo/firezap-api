package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/firezaprepo/firezap-api/internal/webhook"
)

func TestChatKey(t *testing.T) {
	cases := map[string]string{
		"5511900000001":                   "5511900000001",
		"+55 (11) 90000-0001":             "5511900000001",
		"5511900000001@s.whatsapp.net":    "5511900000001",
		"5511900000001:12@s.whatsapp.net": "5511900000001",
		"120363000000000001@g.us":         "120363000000000001@g.us",
		"123456789012345:3@lid":           "123456789012345@lid",
		"  ":                              "",
		// WhatsApp reads what follows a dot as an agent: this is the user 551198765432.
		"551198765432.1@s.whatsapp.net": "551198765432",
		"5511.900000001":                "",
		"abc@s.whatsapp.net":            "",
	}
	for in, want := range cases {
		if got := chatKey(in); got != want {
			t.Errorf("chatKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSameChat(t *testing.T) {
	same := [][2]string{
		{"5511900000001", "5511900000001@s.whatsapp.net"},
		{"5511988880001", "551188880001"},                // ninth digit
		{"551188880001@s.whatsapp.net", "5511988880001"}, // ninth digit, the other way
		{"120363000000000001@g.us", "120363000000000001@G.US"},
	}
	for _, p := range same {
		if !sameChat(p[0], p[1]) {
			t.Errorf("sameChat(%q, %q) = false, want true", p[0], p[1])
		}
	}
	different := [][2]string{
		{"5511900000001", "5511900000002"},
		{"551132220001", "5511932220001"}, // a landline has no ninth digit
		{"120363000000000001@g.us", "120363000000000002@g.us"},
		{"120363000000000001", "120363000000000001@g.us"},
		{"", ""},
	}
	for _, p := range different {
		if sameChat(p[0], p[1]) {
			t.Errorf("sameChat(%q, %q) = true, want false", p[0], p[1])
		}
	}
}

func TestCallerCan(t *testing.T) {
	read := caller{access: "read"}
	send := caller{access: "send"}
	full := caller{full: true}
	checks := []struct {
		c    caller
		need string
		want bool
	}{
		{read, "read", true}, {read, "send", false}, {read, "manage", false},
		{send, "read", true}, {send, "send", true}, {send, "manage", false},
		{full, "manage", true},
	}
	for _, c := range checks {
		if got := c.c.can(c.need); got != c.want {
			t.Errorf("%+v can(%s) = %v, want %v", c.c, c.need, got, c.want)
		}
	}
}

// scopeServer runs routes behind authorize with a fixed caller, answering 200 when they pass.
func scopeServer(t *testing.T, c caller) *httptest.Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := webhook.NewDispatcher(time.Second, log, webhook.AddressPolicy{})
	s := New(testAdminKey, nil, nil, d.Policy(), 1<<20, log)
	mux := http.NewServeMux()
	ok := func(w http.ResponseWriter, r *http.Request) {
		r, pass := s.authorize(w, r, c)
		if !pass {
			return
		}
		body, _ := io.ReadAll(r.Body) // the body must still be there
		w.Write(body)
	}
	for _, p := range []string{
		"GET /instances/{id}",
		"GET /instances/{id}/groups/{jid}",
		"GET /instances/{id}/newsletters",
		"POST /instances/{id}/contacts/check",
		"POST /instances/{id}/messages/text",
		"POST /instances/{id}/messages/edit",
		"GET /instances/{id}/profile",
		"POST /instances/{id}/messages/poll",
		"POST /instances/{id}/messages/location",
		"POST /instances/{id}/status",
		"PUT /instances/{id}/profile",
		"GET /instances/{id}/chats/{jid}",
		"PATCH /instances/{id}/chats/{jid}",
		"DELETE /instances/{id}/chats/{jid}",
		"GET /instances/{id}/blocklist",
		"PUT /instances/{id}/blocklist/{jid}",
		"GET /instances/{id}/privacy",
		"PUT /instances/{id}/privacy",
		"POST /instances/{id}/logout",
		"PUT /instances/{id}/webhook",
	} {
		mux.HandleFunc(p, ok)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestAuthorize(t *testing.T) {
	read := scopeServer(t, caller{keyID: "k1", access: "read"})
	send := scopeServer(t, caller{keyID: "k2", access: "send"})
	some := scopeServer(t, caller{keyID: "k3", access: "send", chats: []string{"5511988880001", "120363000000000001@g.us"}})

	cases := []struct {
		name         string
		srv          *httptest.Server
		method, path string
		body         string
		want         int
	}{
		{"read: get instance", read, "GET", "/instances/a", "", 200},
		{"read: send refused", read, "POST", "/instances/a/messages/text", `{"to":"5511900000001","text":"hi"}`, 403},
		{"read: logout refused", read, "POST", "/instances/a/logout", "", 403},
		{"send: send", send, "POST", "/instances/a/messages/text", `{"to":"5511900000001","text":"hi"}`, 200},
		{"send: webhook refused", send, "PUT", "/instances/a/webhook", `{}`, 403},
		{"send: newsletters", send, "GET", "/instances/a/newsletters", "", 200},
		{"chats: allowed number, other form", some, "POST", "/instances/a/messages/text", `{"to":"551188880001@s.whatsapp.net","text":"hi"}`, 200},
		{"chats: allowed group by chat", some, "POST", "/instances/a/messages/edit", `{"chat":"120363000000000001@g.us","messageId":"X","text":"hi"}`, 200},
		{"chats: other number", some, "POST", "/instances/a/messages/text", `{"to":"5511900000001","text":"hi"}`, 403},
		{"chats: no chat named", some, "POST", "/instances/a/messages/text", `{"text":"hi"}`, 403},
		{"chats: allowed group path", some, "GET", "/instances/a/groups/120363000000000001@g.us", "", 200},
		{"chats: other group path", some, "GET", "/instances/a/groups/120363000000000002@g.us", "", 403},
		{"chats: newsletters refused", some, "GET", "/instances/a/newsletters", "", 403},
		{"chats: check allowed", some, "POST", "/instances/a/contacts/check", `{"numbers":["5511988880001"]}`, 200},
		{"chats: check another", some, "POST", "/instances/a/contacts/check", `{"numbers":["5511988880001","5511900000001"]}`, 403},
		{"read: profile", read, "GET", "/instances/a/profile", "", 200},
		{"read: poll refused", read, "POST", "/instances/a/messages/poll", `{"to":"5511900000001","name":"q","options":["a","b"]}`, 403},
		{"send: location", send, "POST", "/instances/a/messages/location", `{"to":"5511900000001","latitude":1,"longitude":2}`, 200},
		{"send: status refused", send, "POST", "/instances/a/status", `{"text":"hi"}`, 403},
		{"send: profile change refused", send, "PUT", "/instances/a/profile", `{"name":"x"}`, 403},
		{"read: chat state", read, "GET", "/instances/a/chats/5511900000001", "", 200},
		{"read: archive refused", read, "PATCH", "/instances/a/chats/5511900000001", `{"archived":true}`, 403},
		{"send: archive", send, "PATCH", "/instances/a/chats/5511900000001", `{"archived":true}`, 200},
		{"send: delete chat refused", send, "DELETE", "/instances/a/chats/5511900000001", "", 403},
		{"read: blocklist", read, "GET", "/instances/a/blocklist", "", 200},
		{"send: block refused", send, "PUT", "/instances/a/blocklist/5511900000001", "", 403},
		{"read: privacy", read, "GET", "/instances/a/privacy", "", 200},
		{"send: privacy change refused", send, "PUT", "/instances/a/privacy", `{"lastSeen":"none"}`, 403},
		{"chats: pin allowed chat", some, "PATCH", "/instances/a/chats/551188880001", `{"pinned":true}`, 200},
		{"chats: pin another chat", some, "PATCH", "/instances/a/chats/5511900000001", `{"pinned":true}`, 403},
		{"chats: dotted JID naming a prefix", some, "POST", "/instances/a/messages/text", `{"to":"551198888000.1@s.whatsapp.net","text":"hi"}`, 403},
		{"chats: dotted JID in the path", some, "PATCH", "/instances/a/chats/551198888000.1@s.whatsapp.net", `{"pinned":true}`, 403},
		{"chats: dotted number to check", some, "POST", "/instances/a/contacts/check", `{"numbers":["551198888000.1@s.whatsapp.net"]}`, 403},
		{"chats: poll to another group", some, "POST", "/instances/a/messages/poll", `{"to":"120363000000000002@g.us","name":"q","options":["a","b"]}`, 403},
	}
	for _, c := range cases {
		resp := do(t, c.method, c.srv.URL+c.path, "", c.body)
		got, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != c.want {
			t.Errorf("%s: status %d, want %d (%s)", c.name, resp.StatusCode, c.want, got)
			continue
		}
		if c.want == 200 && string(got) != c.body {
			t.Errorf("%s: handler got body %q, want %q", c.name, got, c.body)
		}
	}
}

func TestEventVisibility(t *testing.T) {
	c := caller{keyID: "k", access: "read", chats: []string{"5511988880001", "120363000000000001@g.us"}}
	cases := []struct {
		body string
		want bool
	}{
		{`{"event":"connection.update","data":{"status":"connected"}}`, true},
		{`{"event":"message.received","data":{"chat":"551188880001@s.whatsapp.net"}}`, true},
		{`{"event":"message.received","data":{"chat":"123@lid","chatPn":"5511988880001@s.whatsapp.net"}}`, true},
		{`{"event":"message.received","data":{"chat":"5511900000001@s.whatsapp.net"}}`, false},
		{`{"event":"group.update","data":{"chat":"120363000000000001@g.us"}}`, true},
		{`{"event":"message.received","data":{"chat":"120363000000000002@g.us","sender":"5511988880001@s.whatsapp.net"}}`, false},
		{`{"event":"call.update","data":{"from":"5511900000001@s.whatsapp.net"}}`, false},
		{`{"event":"call.update","data":{"from":"9@lid","callerPn":"5511988880001@s.whatsapp.net"}}`, true},
		{`{"event":"call.update","data":{"from":"5511988880001@s.whatsapp.net","group":"120363000000000002@g.us"}}`, false},
		{`not json`, false},
	}
	for _, tc := range cases {
		if got := visible(c, []byte(tc.body)); got != tc.want {
			t.Errorf("visible(%s) = %v, want %v", tc.body, got, tc.want)
		}
	}
	if !visible(caller{full: true}, []byte(`not json`)) {
		t.Error("a full caller sees everything")
	}
}

func TestMCPToolsForScopedKeys(t *testing.T) {
	names := func(c caller) string {
		var out []string
		for _, tool := range toolList(false, c) {
			out = append(out, tool["name"].(string))
		}
		return strings.Join(out, ",")
	}
	read := names(caller{access: "read"})
	if strings.Contains(read, "send_text") || !strings.Contains(read, "get_instance") || !strings.Contains(read, "list_groups") {
		t.Errorf("read key tools: %s", read)
	}
	send := names(caller{access: "send"})
	if !strings.Contains(send, "send_text") || !strings.Contains(send, "mark_read") {
		t.Errorf("send key tools: %s", send)
	}
	for _, tool := range mcpTools {
		if tool.AdminOnly {
			continue
		}
		if _, ok := routeAccess[toolPattern(tool)]; !ok {
			t.Errorf("tool %s: route %q is not in routeAccess (closed to every scoped key)", tool.Name, toolPattern(tool))
		}
	}
}
