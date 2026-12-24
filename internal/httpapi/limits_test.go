package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/firezaprepo/firezap-api/internal/webhook"
)

func TestAuthGuardBlocksAfterTooManyWrongKeys(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	g := &authGuard{now: func() time.Time { return now }}
	const addr = "203.0.113.7"
	for i := 1; i < authFailLimit; i++ {
		if g.failed(addr) {
			t.Fatalf("blocked after %d wrong keys", i)
		}
		if _, b := g.blocked(addr); b {
			t.Fatalf("blocked after %d wrong keys", i)
		}
	}
	if !g.failed(addr) {
		t.Fatalf("not blocked after %d wrong keys", authFailLimit)
	}
	if wait, b := g.blocked(addr); !b || wait != authBlockFor {
		t.Fatalf("blocked = %v, wait %v; want %v", b, wait, authBlockFor)
	}
	if _, b := g.blocked("203.0.113.8"); b {
		t.Fatal("another address is blocked too")
	}
	now = now.Add(authBlockFor)
	if _, b := g.blocked(addr); b {
		t.Fatal("still blocked after the block ended")
	}
}

func TestAuthGuardWindowForgetsOldFailures(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	g := &authGuard{now: func() time.Time { return now }}
	for i := 0; i < authFailLimit-1; i++ {
		g.failed("203.0.113.7")
	}
	now = now.Add(authFailWindow + time.Second)
	if g.failed("203.0.113.7") {
		t.Fatal("failures from an old window still count")
	}
}

func TestAuthGuardTrustsAnAddressThatUsedARightKey(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	g := &authGuard{now: func() time.Time { return now }}
	const addr = "198.51.100.20"
	g.ok(addr)
	for i := 0; i < 5*authFailLimit; i++ {
		if g.failed(addr) {
			t.Fatal("an address that used a right key was blocked")
		}
	}
	if _, b := g.blocked(addr); b {
		t.Fatal("an address that used a right key is blocked")
	}
	// A day later it is a stranger again.
	now = now.Add(authTrustedFor + time.Minute)
	for i := 0; i < authFailLimit; i++ {
		g.failed(addr)
	}
	if _, b := g.blocked(addr); !b {
		t.Fatal("trust did not expire")
	}
	// And a right key ends the block at once.
	g.ok(addr)
	if _, b := g.blocked(addr); b {
		t.Fatal("still blocked after a right key")
	}
}

func TestAuthGuardIgnoresCallsFromInside(t *testing.T) {
	g := &authGuard{}
	for i := 0; i < 3*authFailLimit; i++ {
		if g.failed("") {
			t.Fatal("an empty address was blocked")
		}
	}
	if _, b := g.blocked(""); b {
		t.Fatal("an empty address is blocked")
	}
	if len(g.m) != 0 {
		t.Fatal("an empty address was tracked")
	}
}

func TestAuthGuardStaysBounded(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	g := &authGuard{now: func() time.Time { return now }}
	for i := 0; i < authMaxTracked+50; i++ {
		g.failed("10.0." + strconv.Itoa(i/256) + "." + strconv.Itoa(i%256))
	}
	if len(g.m) > authMaxTracked {
		t.Fatalf("tracking %d addresses, max %d", len(g.m), authMaxTracked)
	}
	// Once the old records are stale, room is made for new ones.
	now = now.Add(authTrustedFor + authFailWindow + time.Hour)
	g.failed("203.0.113.99")
	if g.m["203.0.113.99"] == nil {
		t.Fatal("stale records were not dropped")
	}
}

// A flood of wrong keys from many addresses logs a few blocks one by one, then a total; a full
// table is reported once an hour, not on every request.
func TestAuthGuardKeepsTheLogShortDuringAFlood(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	g := &authGuard{now: func() time.Time { return now }}
	shown, blocked := 0, 0
	for i := 0; i < 100; i++ {
		addr := "198.51.100." + strconv.Itoa(i)
		for j := 0; j < authFailLimit; j++ {
			o := g.fail(addr)
			if o.blocked {
				blocked++
			}
			if o.log {
				shown++
			}
		}
	}
	if blocked != 100 || shown != blockLogPerMinute {
		t.Fatalf("blocked %d, logged %d one by one; want 100 and %d", blocked, shown, blockLogPerMinute)
	}
	now = now.Add(time.Minute)
	for j := 0; j < authFailLimit; j++ {
		if o := g.fail("198.51.100.200"); o.blocked && (o.hidden != 100-blockLogPerMinute || !o.log) {
			t.Fatalf("the next minute must log the total of the previous one and this block: %+v", o)
		}
	}

	full := &authGuard{now: func() time.Time { return now }}
	warned := 0
	for i := 0; i < authMaxTracked+500; i++ {
		if full.fail("10.1." + strconv.Itoa(i/256) + "." + strconv.Itoa(i%256)).full {
			warned++
		}
	}
	if warned != 1 {
		t.Fatalf("a full table was reported %d times; want once", warned)
	}
}

func TestClientAddr(t *testing.T) {
	cases := []struct {
		name, remote string
		xff          []string
		want         string
	}{
		{"direct", "203.0.113.7:51000", nil, "203.0.113.7"},
		{"direct ignores a forwarded header", "203.0.113.7:51000", []string{"198.51.100.1"}, "203.0.113.7"},
		{"behind the proxy", "172.18.0.3:40000", []string{"198.51.100.9"}, "198.51.100.9"},
		{"loopback proxy", "127.0.0.1:40000", []string{"198.51.100.9"}, "198.51.100.9"},
		{"spoofed entries before the proxy's are ignored", "172.18.0.3:40000", []string{"1.2.3.4, 198.51.100.9"}, "198.51.100.9"},
		{"last header wins", "172.18.0.3:40000", []string{"1.2.3.4", "198.51.100.9"}, "198.51.100.9"},
		{"proxy without header", "172.18.0.3:40000", nil, "172.18.0.3"},
		{"garbage header", "172.18.0.3:40000", []string{"nonsense"}, "172.18.0.3"},
		{"ipv6 by /64", "[2001:db8:1:2:aaaa:bbbb:cccc:dddd]:443", nil, "2001:db8:1:2::/64"},
		{"no address (internal call)", "", nil, ""},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = c.remote
		for _, v := range c.xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		if got := clientAddr(r); got != c.want {
			t.Errorf("%s: clientAddr = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestStreamSlots(t *testing.T) {
	var s streamSlots
	var releases []func()
	for i := 0; i < maxStreamsPerKey; i++ {
		rel, ok := s.take("a")
		if !ok {
			t.Fatalf("stream %d refused", i+1)
		}
		releases = append(releases, rel)
	}
	if _, ok := s.take("a"); ok {
		t.Fatal("one stream too many for a key")
	}
	if rel, ok := s.take("b"); !ok {
		t.Fatal("another key was refused")
	} else {
		rel()
	}
	releases[0]()
	releases[0]() // twice is harmless
	if _, ok := s.take("a"); !ok {
		t.Fatal("a released stream was not freed")
	}
	if s.byKey["a"] != maxStreamsPerKey {
		t.Fatalf("count for a = %d, want %d", s.byKey["a"], maxStreamsPerKey)
	}

	var all streamSlots
	for i := 0; i < maxStreams; i++ {
		if _, ok := all.take(strconv.Itoa(i)); !ok {
			t.Fatalf("stream %d refused", i+1)
		}
	}
	if _, ok := all.take("one more"); ok {
		t.Fatal("one stream too many on the server")
	}
}

func TestHeavyWeight(t *testing.T) {
	s := New("admin", nil, nil, webhook.AddressPolicy{}, 16<<20, nil).WithMediaMemory(512 << 20)
	req := func(pattern string, length int64) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.Pattern, r.ContentLength = pattern, length
		return r
	}
	if w := s.heavyWeight(req("POST /instances/{id}/messages/media", 200<<10)); w != 400<<10 {
		t.Errorf("small image weighs %d, want %d", w, 400<<10)
	}
	if w := s.heavyWeight(req("POST /instances/{id}/messages/media", 10)); w != 64<<10 {
		t.Errorf("tiny body weighs %d, want the floor %d", w, 64<<10)
	}
	if w := s.heavyWeight(req("POST /instances/{id}/messages/media", -1)); w != 2*(16<<20*4/3+64<<10) {
		t.Errorf("unknown length weighs %d", w)
	}
	if w := s.heavyWeight(req("POST /instances/{id}/media/download", 100)); w != 16<<20 {
		t.Errorf("download weighs %d, want the largest attachment", w)
	}
	small := New("admin", nil, nil, webhook.AddressPolicy{}, 100<<20, nil).WithMediaMemory(64 << 20)
	if w := small.heavyWeight(req("POST /instances/{id}/messages/media", 130<<20)); w != 64<<20 {
		t.Errorf("a body larger than the budget weighs %d, want the budget", w)
	}
}

func TestHoldMemoryWaitsAndGivesUp(t *testing.T) {
	s := New("admin", nil, nil, webhook.AddressPolicy{}, 1<<20, nil).WithMediaMemory(1 << 20)
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Pattern, r.ContentLength = "POST /instances/{id}/messages/media", 1<<20
	release, ok := s.holdMemory(httptest.NewRecorder(), r)
	if !ok {
		t.Fatal("first request refused")
	}
	// A second one cannot fit; with its request already over, it gives up at once.
	r2 := httptest.NewRequest(http.MethodPost, "/", nil)
	r2.Pattern, r2.ContentLength = r.Pattern, 1<<20
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r2 = r2.WithContext(ctx)
	rec := httptest.NewRecorder()
	if _, ok := s.holdMemory(rec, r2); ok || rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("second request: ok %v, status %d; want 503", ok, rec.Code)
	}
	release()
	if rel, ok := s.holdMemory(httptest.NewRecorder(), r2.WithContext(t.Context())); !ok {
		t.Fatal("memory was not released")
	} else {
		rel()
	}
	// Routes that carry no file never wait.
	plain := httptest.NewRequest(http.MethodPost, "/", nil)
	plain.Pattern = "POST /instances/{id}/messages/text"
	if _, ok := s.holdMemory(httptest.NewRecorder(), plain); !ok {
		t.Fatal("a text message waited for memory")
	}
}
