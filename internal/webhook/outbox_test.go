package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// memQueue is an in-memory Queue that behaves like store.Outbox.
type memQueue struct {
	mu         sync.Mutex
	next       int64
	items      map[int64]*memItem
	targets    map[string]Target
	enqueueErr error
}

type memItem struct {
	Item
	due     time.Time
	created time.Time
	failed  bool
	errMsg  string
}

// globalKey is the key of the global webhook in memQueue.targets.
const globalKey = "*global*"

func newMemQueue(targets map[string]Target) *memQueue {
	return &memQueue{items: map[int64]*memItem{}, targets: targets}
}

func (q *memQueue) Enqueue(_ context.Context, inst, _, event string, global bool, body []byte) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.enqueueErr != nil {
		return q.enqueueErr
	}
	q.next++
	q.items[q.next] = &memItem{Item: Item{ID: q.next, Instance: inst, Event: event, Global: global, Body: body}, due: time.Now(), created: time.Now()}
	return nil
}

func (q *memQueue) Claim(_ context.Context, req ClaimRequest) ([]Item, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	skip := map[string]bool{}
	for _, id := range req.Skip {
		skip[id] = true
	}
	per := map[string]int{}
	var out []Item
	for id := int64(1); id <= q.next && len(out) < req.Limit; id++ {
		it, ok := q.items[id]
		if !ok || it.failed || it.due.After(time.Now()) {
			continue
		}
		key, max := it.Instance, req.PerInstance
		if it.Global {
			key, max = "", req.PerGlobal
		}
		if (it.Global && req.SkipGlobal) || (!it.Global && skip[it.Instance]) || (max > 0 && per[key] >= max) {
			continue
		}
		per[key]++
		it.due = time.Now().Add(req.Lease)
		c := it.Item
		c.Target = q.targets[it.Instance]
		if it.Global {
			c.Target = q.targets[globalKey]
		}
		out = append(out, c)
	}
	return out, nil
}

func (q *memQueue) Delivered(_ context.Context, id int64) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.items, id)
	return nil
}

func (q *memQueue) Retry(_ context.Context, id int64, attempts int, at time.Time, lastErr string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	it := q.items[id]
	it.Attempts, it.due, it.errMsg = attempts, at, lastErr
	return nil
}

func (q *memQueue) Fail(_ context.Context, id int64, attempts int, lastErr string, keep bool) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !keep {
		delete(q.items, id)
		return nil
	}
	it := q.items[id]
	it.Attempts, it.failed, it.errMsg = attempts, true, lastErr
	return nil
}

func (q *memQueue) Purge(context.Context, time.Duration) (int64, error) { return 0, nil }

func (q *memQueue) Expire(_ context.Context, inst string, age time.Duration, lastErr string, keep bool) (int64, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var n int64
	for id, it := range q.items {
		if it.failed || it.Global != (inst == "") || (inst != "" && it.Instance != inst) || time.Since(it.created) < age {
			continue
		}
		n++
		if !keep {
			delete(q.items, id)
			continue
		}
		it.failed, it.errMsg = true, lastErr
	}
	return n, nil
}

func (q *memQueue) snapshot() []memItem {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []memItem
	for _, it := range q.items {
		out = append(out, *it)
	}
	return out
}

func testDispatcher(q *memQueue, retention time.Duration) *Dispatcher {
	d := NewDispatcher(2*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)), AddressPolicy{AllowPrivate: true}).
		WithQueue(q, retention)
	d.outboxRetries = []time.Duration{20 * time.Millisecond, 20 * time.Millisecond}
	return d
}

// waitFor polls cond for up to 5 seconds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestOutboxDeliversAndForgets(t *testing.T) {
	var got atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.Store(b)
	}))
	defer srv.Close()
	q := newMemQueue(map[string]Target{"a": {URL: srv.URL}})
	d := testDispatcher(q, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.Run(ctx)

	d.Send(Target{URL: srv.URL}, Event{Event: "message.received", Instance: "a", Data: "hi"})
	waitFor(t, "delivery", func() bool { return got.Load() != nil && len(q.snapshot()) == 0 })

	var evt Event
	if err := json.Unmarshal(got.Load().([]byte), &evt); err != nil || evt.ID == "" || evt.Event != "message.received" {
		t.Fatalf("delivered event must carry an id: %s (%v)", got.Load(), err)
	}
}

func TestOutboxRetriesWithTheSameIDThenKeepsTheFailure(t *testing.T) {
	var mu sync.Mutex
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, b)
		mu.Unlock()
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	q := newMemQueue(map[string]Target{"a": {URL: srv.URL}})
	d := testDispatcher(q, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.Run(ctx)

	d.Send(Target{URL: srv.URL}, Event{Event: "message.status", Instance: "a"})
	waitFor(t, "the event to give up", func() bool {
		s := q.snapshot()
		return len(s) == 1 && s[0].failed
	})
	s := q.snapshot()[0]
	if s.Attempts != 3 || s.errMsg == "" {
		t.Fatalf("want 3 attempts (1 + 2 retries) and the last error, got %d %q", s.Attempts, s.errMsg)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 3 || string(bodies[0]) != string(bodies[2]) {
		t.Fatalf("every attempt must send the same body (same event id), got %d bodies", len(bodies))
	}
}

func TestOutboxWithoutRetentionDropsTheFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	q := newMemQueue(map[string]Target{"a": {URL: srv.URL}})
	d := testDispatcher(q, 0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.Run(ctx)
	d.Send(Target{URL: srv.URL}, Event{Event: "x", Instance: "a"})
	time.Sleep(50 * time.Millisecond) // let it be enqueued and tried at least once
	waitFor(t, "the failed event to be dropped", func() bool { return len(q.snapshot()) == 0 })
}

func TestOutboxDropsEventsWhoseWebhookWasRemoved(t *testing.T) {
	q := newMemQueue(map[string]Target{"a": {URL: ""}}) // webhook removed after the event was written
	d := testDispatcher(q, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.Run(ctx)
	d.Send(Target{URL: "https://example.invalid/hook"}, Event{Event: "x", Instance: "a"})
	waitFor(t, "the event to be dropped", func() bool { return len(q.snapshot()) == 0 })
}

func TestOutboxDownFallsBackToMemory(t *testing.T) {
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(done) }))
	defer srv.Close()
	q := newMemQueue(nil)
	q.enqueueErr = errors.New("database is down")
	d := testDispatcher(q, time.Hour)
	d.Send(Target{URL: srv.URL}, Event{Event: "x", Instance: "a"})
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("with the outbox down the event must still be delivered from memory")
	}
}

// A receiver that hangs holds only its own lane: the other instances' events keep flowing.
// Before lanes, 4 workers waited for the timeout of every hanging event in turn.
func TestOutboxHangingReceiverDoesNotHoldTheOthers(t *testing.T) {
	stop := make(chan struct{})
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-stop:
		case <-r.Context().Done():
		}
	}))
	defer hang.Close()
	defer close(stop)
	var fast atomic.Int64
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fast.Add(1) }))
	defer ok.Close()

	q := newMemQueue(map[string]Target{"dead": {URL: hang.URL}, "live": {URL: ok.URL}})
	d := testDispatcher(q, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for i := 0; i < 50; i++ {
		d.Send(Target{URL: hang.URL}, Event{Event: "message.received", Instance: "dead"})
	}
	for i := 0; i < 20; i++ {
		d.Send(Target{URL: ok.URL}, Event{Event: "message.received", Instance: "live"})
	}
	go d.Run(ctx)

	deadline := time.Now().Add(time.Second) // well under one 2 s timeout of the hanging receiver
	for fast.Load() < 20 {
		if time.Now().After(deadline) {
			t.Fatalf("the live receiver got %d of 20 events while another receiver hung", fast.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A receiver that is down gets one round of requests, then a pause: the rest of its events
// wait in the outbox instead of each paying for a failed request.
func TestOutboxPausesAReceiverThatIsDown(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	q := newMemQueue(map[string]Target{"a": {URL: srv.URL}})
	d := testDispatcher(q, time.Hour)
	d.outboxRetries = []time.Duration{time.Hour, time.Hour} // the pause is then maxPause
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for i := 0; i < 30; i++ {
		d.Send(Target{URL: srv.URL}, Event{Event: "message.received", Instance: "a"})
	}
	go d.Run(ctx)

	waitFor(t, "the first round", func() bool { return hits.Load() >= 1 })
	time.Sleep(300 * time.Millisecond)
	if n := hits.Load(); n > perInstance {
		t.Fatalf("a receiver answering 503 got %d requests; want at most %d before the pause", n, perInstance)
	}
	if left := len(q.snapshot()); left != 30 {
		t.Fatalf("every event must stay in the outbox for later: %d of 30", left)
	}
}

// An answer about one event (400) does not pause the receiver: the next events go out at once.
func TestOutboxRejectedEventDoesNotPauseTheReceiver(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	q := newMemQueue(map[string]Target{"a": {URL: srv.URL}})
	d := testDispatcher(q, time.Hour)
	d.outboxRetries = []time.Duration{time.Hour, time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for i := 0; i < 30; i++ {
		d.Send(Target{URL: srv.URL}, Event{Event: "message.received", Instance: "a"})
	}
	go d.Run(ctx)
	waitFor(t, "a try of every event", func() bool { return hits.Load() >= 30 })
}

func TestReceiverDown(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{nil, false},
		{statusError{400}, false},
		{statusError{404}, false},
		{statusError{408}, true},
		{statusError{429}, true},
		{statusError{500}, true},
		{statusError{503}, true},
		{errors.New("dial tcp: connection refused"), true},
		{context.DeadlineExceeded, true},
	} {
		if got := receiverDown(c.err); got != c.want {
			t.Errorf("receiverDown(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}

// The events of a receiver that stays down fail once they are older than all the retries, as
// before lanes, even though a paused receiver's events are not tried. A healthy receiver's
// events are left alone, however old.
func TestOutboxExpiresTheEventsOfAReceiverThatStaysDown(t *testing.T) {
	q := newMemQueue(map[string]Target{})
	d := testDispatcher(q, time.Hour) // retries: 2 × 20 ms
	for _, inst := range []string{"down", "down", "up"} {
		d.Send(Target{URL: "http://receiver.example/"}, Event{Event: "message.received", Instance: inst})
	}
	q.mu.Lock()
	for _, it := range q.items {
		it.created = time.Now().Add(-time.Second)
	}
	q.mu.Unlock()
	d.lanes.m["down"] = &lane{fails: 3, lastErr: "unexpected status 503"}

	d.expire(context.Background())
	for _, it := range q.snapshot() {
		if want := it.Instance == "down"; it.failed != want {
			t.Fatalf("event of %q: failed = %v, want %v (%s)", it.Instance, it.failed, want, it.errMsg)
		}
		if it.failed && !strings.Contains(it.errMsg, "503") {
			t.Fatalf("the failure must keep the receiver's last error: %q", it.errMsg)
		}
	}
}

// An event that waited in its lane for most of its lease is not sent: it becomes due again
// when the lease ends, and sending it now could deliver it twice.
func TestOutboxDropsEventsThatWaitedTooLong(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	q := newMemQueue(map[string]Target{})
	d := testDispatcher(q, time.Hour)
	old := Item{ID: 1, Instance: "a", Target: Target{URL: srv.URL}, claimedAt: time.Now().Add(-d.lease())}
	fresh := Item{ID: 2, Instance: "a", Target: Target{URL: srv.URL}, claimedAt: time.Now()}
	d.lanes.m["a"] = &lane{wait: []Item{old, fresh}}
	d.lanes.held = 2

	d.pump(context.Background(), "a")
	waitFor(t, "the fresh event", func() bool { return hits.Load() == 1 })
	time.Sleep(50 * time.Millisecond)
	d.lanes.mu.Lock()
	held := d.lanes.held
	d.lanes.mu.Unlock()
	if hits.Load() != 1 || held != 0 {
		t.Fatalf("hits = %d, held = %d; want only the fresh event sent and nothing held", hits.Load(), held)
	}
}
