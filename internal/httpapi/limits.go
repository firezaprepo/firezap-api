package httpapi

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/semaphore"
)

// Limits that keep one caller from taking the whole server: memory for large bodies, open event
// streams, and guessing keys.

// ── Memory for large bodies ─────────────────────────────────────────────────

// heavyRoutes read a file into memory (sent as base64 or downloaded). Each request holds a share
// of MEDIA_MEMORY_MB while it runs: twice its body (the body and the decoded file), or the
// largest attachment for a download. A small image barely counts; many files of the largest size
// at once wait for each other.
var heavyRoutes = map[string]bool{
	"POST /instances/{id}/messages/media":    true,
	"POST /instances/{id}/status":            true,
	"PUT /instances/{id}/profile/photo":      true,
	"PUT /instances/{id}/groups/{jid}/photo": true,
	"POST /instances/{id}/media/download":    true,
}

// heavyWait is how long a large request waits for memory before giving up with 503.
const heavyWait = time.Minute

// defaultMediaMemory is MEDIA_MEMORY_MB's default.
const defaultMediaMemory = 512 << 20

// WithMediaMemory sets how many bytes large requests may hold at once (MEDIA_MEMORY_MB).
func (s *Server) WithMediaMemory(bytes int64) *Server {
	if bytes > 0 {
		s.memBudget, s.memory = bytes, semaphore.NewWeighted(bytes)
	}
	return s
}

// heavyWeight is the share of memory a request holds.
func (s *Server) heavyWeight(r *http.Request) int64 {
	var w int64
	switch {
	case r.Pattern == "POST /instances/{id}/media/download":
		w = s.mediaMax
	case r.ContentLength >= 0:
		w = 2 * r.ContentLength
	default: // length not given: assume the largest body
		w = 2 * (s.mediaMax*4/3 + 64<<10)
	}
	if w < 64<<10 {
		w = 64 << 10
	}
	if w > s.memBudget {
		w = s.memBudget // one request of the largest size always fits
	}
	return w
}

// holdMemory takes the request's share of memory. It returns false after answering 503.
func (s *Server) holdMemory(w http.ResponseWriter, r *http.Request) (func(), bool) {
	if s.memory == nil || !heavyRoutes[r.Pattern] {
		return func() {}, true
	}
	n := s.heavyWeight(r)
	ctx, cancel := context.WithTimeout(r.Context(), heavyWait)
	defer cancel()
	if err := s.memory.Acquire(ctx, n); err != nil {
		w.Header().Set("Retry-After", "30")
		writeError(w, http.StatusServiceUnavailable, "the server is busy with large files: try again in a moment")
		return nil, false
	}
	return func() { s.memory.Release(n) }, true
}

// ── Open event streams ──────────────────────────────────────────────────────

const (
	maxStreamsPerKey = 10
	maxStreams       = 200
)

// streamSlots counts open event streams, per key and in all.
type streamSlots struct {
	mu    sync.Mutex
	byKey map[string]int
	total int
}

// take reserves a stream for a key (its hash). It returns false when the key or the server has
// as many as allowed, and a release function otherwise.
func (t *streamSlots) take(key string) (func(), bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.byKey == nil {
		t.byKey = map[string]int{}
	}
	if t.total >= maxStreams || t.byKey[key] >= maxStreamsPerKey {
		return nil, false
	}
	t.byKey[key]++
	t.total++
	var once sync.Once
	return func() {
		once.Do(func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.total--
			if t.byKey[key]--; t.byKey[key] <= 0 {
				delete(t.byKey, key)
			}
		})
	}, true
}

// ── Guessing keys ───────────────────────────────────────────────────────────

const (
	authFailLimit  = 10               // wrong keys from one address within authFailWindow…
	authFailWindow = 10 * time.Minute // …block it for authBlockFor
	authBlockFor   = 15 * time.Minute
	authTrustedFor = 24 * time.Hour // an address that used a right key this recently is never blocked
	authMaxTracked = 10000
)

// authGuard blocks an address that keeps sending wrong keys. Instance keys are long random
// values that cannot be guessed; the admin key is chosen by a person and may be short.
//
// An address that used a right key in the last day is never blocked: the server of an
// integration keeps working even while a forgotten script beside it sends an old key.
type authGuard struct {
	mu  sync.Mutex
	m   map[string]*authRecord
	now func() time.Time

	// So that a flood of wrong keys does not flood the log too: blocks are logged one by one
	// up to blockLogPerMinute a minute, the rest as a total; a full table is reported hourly.
	logStart            time.Time
	logShown, logHidden int
	fullWarned          time.Time
}

// blockLogPerMinute is how many blocked addresses are logged one by one in a minute.
const blockLogPerMinute = 20

// failOutcome is what a wrong key changed, and what of it to log.
type failOutcome struct {
	blocked bool // this wrong key blocked the address
	log     bool // log this block on its own line
	hidden  int  // blocks of the previous minute not logged one by one: log them as a total
	full    bool // the table is full and the address is not tracked (reported once an hour)
}

type authRecord struct {
	fails        int
	windowStart  time.Time
	blockedUntil time.Time
	lastOK       time.Time
}

func (g *authGuard) clock() time.Time {
	if g.now != nil {
		return g.now()
	}
	return time.Now()
}

// blocked reports how long an address still has to wait. An empty address (a call from inside
// the server, such as an MCP tool) is never blocked.
func (g *authGuard) blocked(addr string) (time.Duration, bool) {
	if addr == "" {
		return 0, false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	rec := g.m[addr]
	if rec == nil {
		return 0, false
	}
	now := g.clock()
	if now.Sub(rec.lastOK) < authTrustedFor || !now.Before(rec.blockedUntil) {
		return 0, false
	}
	return rec.blockedUntil.Sub(now), true
}

// failed records a wrong key. It reports whether this one blocked the address.
func (g *authGuard) failed(addr string) bool { return g.fail(addr).blocked }

// fail records a wrong key and says what changed.
func (g *authGuard) fail(addr string) (o failOutcome) {
	if addr == "" {
		return o
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.clock()
	rec := g.record(addr, now)
	if rec == nil {
		if now.Sub(g.fullWarned) >= time.Hour {
			g.fullWarned, o.full = now, true
		}
		return o
	}
	if now.Sub(rec.lastOK) < authTrustedFor {
		return o
	}
	if now.Sub(rec.windowStart) > authFailWindow {
		rec.fails, rec.windowStart = 0, now
	}
	rec.fails++
	if rec.fails < authFailLimit {
		return o
	}
	rec.fails, rec.windowStart = 0, now
	rec.blockedUntil = now.Add(authBlockFor)
	o.blocked = true
	if now.Sub(g.logStart) >= time.Minute {
		o.hidden = g.logHidden
		g.logStart, g.logShown, g.logHidden = now, 0, 0
	}
	if g.logShown < blockLogPerMinute {
		g.logShown++
		o.log = true
	} else {
		g.logHidden++
	}
	return o
}

// ok records a right key.
func (g *authGuard) ok(addr string) {
	if addr == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.clock()
	if rec := g.record(addr, now); rec != nil {
		rec.lastOK, rec.fails, rec.blockedUntil = now, 0, time.Time{}
	}
}

// record finds or adds an address. With the table full, old records are dropped first; if it is
// still full the address is not tracked (nil): failing open beats growing without end.
func (g *authGuard) record(addr string, now time.Time) *authRecord {
	if g.m == nil {
		g.m = map[string]*authRecord{}
	}
	if rec := g.m[addr]; rec != nil {
		return rec
	}
	if len(g.m) >= authMaxTracked {
		for a, rec := range g.m {
			if now.Sub(rec.lastOK) > authTrustedFor && now.After(rec.blockedUntil) && now.Sub(rec.windowStart) > authFailWindow {
				delete(g.m, a)
			}
		}
		if len(g.m) >= authMaxTracked {
			return nil
		}
	}
	rec := &authRecord{windowStart: now}
	g.m[addr] = rec
	return rec
}

// clientAddr is the address a request comes from, as the guard counts it. Behind the proxy of
// the installer (Caddy, or nginx with $proxy_add_x_forwarded_for) the connection comes from a
// private address and the proxy appends the real client to X-Forwarded-For: the last entry is
// the one the proxy saw. Entries before it are whatever the client sent and are ignored. IPv6
// addresses count by their /64, the block one machine usually gets.
func clientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return ""
	}
	if ip.IsLoopback() || ip.IsPrivate() {
		if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
			parts := strings.Split(xff[len(xff)-1], ",")
			if fwd := net.ParseIP(strings.TrimSpace(parts[len(parts)-1])); fwd != nil {
				ip = fwd
			}
		}
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

// refuseBlocked answers 429 to an address that is blocked. It returns true after answering.
func (s *Server) refuseBlocked(w http.ResponseWriter, r *http.Request) bool {
	wait, blocked := s.guard.blocked(clientAddr(r))
	if !blocked {
		return false
	}
	minutes := int(wait.Minutes()) + 1
	w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
	writeCode(w, http.StatusTooManyRequests, codeTooManyWrongKeys, fmt.Sprintf("too many wrong API keys from this address: try again in %d minutes", minutes))
	return true
}

// authFailed records a wrong key and logs when it blocks the address.
func (s *Server) authFailed(r *http.Request) {
	addr := clientAddr(r)
	o := s.guard.fail(addr)
	if o.hidden > 0 {
		s.log.Warn("more addresses blocked after wrong API keys in the previous minute", "count", o.hidden)
	}
	if o.log {
		s.log.Warn("address blocked after wrong API keys", "address", addr, "minutes", int(authBlockFor.Minutes()))
	}
	if o.full {
		s.log.Warn("too many addresses sending wrong API keys: new ones are not blocked until old records expire",
			"tracked", authMaxTracked)
	}
}
