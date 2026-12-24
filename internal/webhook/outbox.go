package webhook

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Item is an event waiting in the outbox, with where it goes now.
type Item struct {
	ID       int64
	Instance string
	Event    string
	Body     []byte
	Attempts int
	Global   bool // a copy for the global webhook
	Target   Target

	claimedAt time.Time // when the dispatcher took it (it is hidden from other claims for the lease)
}

// Counts is how many events of an instance wait for delivery and how many gave up.
type Counts struct {
	Pending int `json:"pending"`
	Failed  int `json:"failed"`
}

// Failure is an event that ran out of attempts. Its body stays on the server.
type Failure struct {
	ID        int64      `json:"id"`
	Instance  string     `json:"instance"` // the instance the event came from
	EventID   string     `json:"eventId"`
	Event     string     `json:"event"`
	Attempts  int        `json:"attempts"`
	LastError string     `json:"lastError"`
	CreatedAt time.Time  `json:"createdAt"`
	FailedAt  *time.Time `json:"failedAt"`
}

// Queue keeps events until their webhook accepts them (store.Outbox in production).
type Queue interface {
	Enqueue(ctx context.Context, instanceID, eventID, event string, global bool, body []byte) error
	Claim(ctx context.Context, req ClaimRequest) ([]Item, error)
	Delivered(ctx context.Context, id int64) error
	Retry(ctx context.Context, id int64, attempts int, at time.Time, lastErr string) error
	Fail(ctx context.Context, id int64, attempts int, lastErr string, keep bool) error
	Purge(ctx context.Context, retention time.Duration) (int64, error)
	// Expire gives up the pending events of one webhook (instanceID, or "" for the global
	// one) written more than age ago.
	Expire(ctx context.Context, instanceID string, age time.Duration, lastErr string, keep bool) (int64, error)
}

// ClaimRequest says which due events to take, oldest first.
type ClaimRequest struct {
	Limit int           // most events in all
	Lease time.Duration // how long the claimed events stay hidden from other claims
	// PerInstance and PerGlobal cap the events of one instance's webhook, and of the global
	// webhook, in one claim: a webhook with a long backlog cannot fill the claim alone.
	PerInstance, PerGlobal int
	Skip                   []string // instances whose webhook takes nothing now (busy or paused)
	SkipGlobal             bool     // the global webhook takes nothing now
}

// Retries are the waits before each new attempt after a failed one: about 1 h 40 min in all,
// enough for a receiver to come back from a deploy or a short outage.
var Retries = []time.Duration{
	5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute, 30 * time.Minute, time.Hour,
}

const (
	// maxHeld is how many events may be in memory at once, being sent or waiting for their
	// webhook's turn.
	maxHeld = 512
	// perInstance and perGlobal are the most deliveries at once to one webhook. Each webhook
	// has its own lane: a receiver that hangs or is down holds only its own lane, never the
	// events of the other instances.
	perInstance = 4
	perGlobal   = 16
	// A lane holds up to depth times its deliveries at once (sending or waiting), so one claim
	// feeds a fast receiver for a while instead of a few events per database round trip.
	depth = 8
	// maxPause is the longest a receiver that keeps failing goes without a new attempt.
	maxPause    = 5 * time.Minute
	pollEvery   = 2 * time.Second
	purgeEvery  = time.Hour
	expireEvery = time.Minute
)

// newEventID returns a random id for an event, so receivers can drop a repeated delivery.
// Delivery is at least once: an event whose answer was lost in a crash is sent again.
func newEventID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Run delivers the outbox until ctx ends. Without a queue it returns at once (events then go
// straight out, as before the outbox).
func (d *Dispatcher) Run(ctx context.Context) {
	if d.queue == nil {
		return
	}
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	lastPurge, lastExpire := time.Time{}, time.Now()
	for {
		if time.Since(lastExpire) >= expireEvery {
			lastExpire = time.Now()
			d.expire(ctx)
		}
		if time.Since(lastPurge) >= purgeEvery {
			lastPurge = time.Now()
			if d.retention > 0 {
				if n, err := d.queue.Purge(ctx, d.retention); err != nil {
					d.log.Error("webhook: purge failed events", "error", err)
				} else if n > 0 {
					d.log.Info("webhook: dropped old failed events", "count", n)
				}
			}
		}
		d.drain(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-d.wake:
		case <-d.lanes.freed:
		}
	}
}

// drain claims due events while there is room and hands each to its webhook's lane. It does
// not wait for the deliveries: a finished one signals lanes.freed, and Run claims again.
func (d *Dispatcher) drain(ctx context.Context) {
	for ctx.Err() == nil {
		req := d.lanes.request(time.Now())
		if req.Limit == 0 {
			return
		}
		req.Lease, req.PerInstance, req.PerGlobal = d.lease(), perInstance*depth, perGlobal*depth
		items, err := d.queue.Claim(ctx, req)
		if err != nil {
			d.log.Error("webhook: read the outbox", "error", err)
			return
		}
		for _, it := range items {
			d.route(ctx, it)
		}
		if len(items) < req.Limit {
			return
		}
	}
}

// A lane is the state of one webhook: deliveries in flight, events waiting for a free slot,
// and whether the receiver is paused after failing.
type lane struct {
	busy    int
	wait    []Item
	fails   int       // deliveries in a row that failed because of the receiver
	until   time.Time // paused until then
	lastErr string
}

// lanes holds one lane per webhook. The global webhook's key is "": instance ids are never
// empty.
type lanes struct {
	mu    sync.Mutex
	m     map[string]*lane
	held  int           // events claimed and not finished
	freed chan struct{} // a delivery finished: there may be room to claim more
}

func newLanes() *lanes { return &lanes{m: map[string]*lane{}, freed: make(chan struct{}, 1)} }

func laneKey(it Item) string {
	if it.Global {
		return ""
	}
	return it.Instance
}

// limit is how many deliveries the lane may run at once: one while the receiver is failing
// (a probe), so a dead receiver costs one request at a time.
func (l *lane) limit(key string) int {
	switch {
	case l.fails > 0:
		return 1
	case key == "":
		return perGlobal
	default:
		return perInstance
	}
}

// request says how much to claim now and which webhooks to leave out: the paused ones and
// those with a full lane. Idle healthy lanes are forgotten here.
func (ls *lanes) request(now time.Time) ClaimRequest {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	req := ClaimRequest{Limit: maxHeld - ls.held, Skip: []string{}}
	for key, l := range ls.m {
		if l.busy == 0 && len(l.wait) == 0 && l.fails == 0 {
			delete(ls.m, key)
			continue
		}
		if now.Before(l.until) || l.busy+len(l.wait) >= l.limit(key)*depth {
			if key == "" {
				req.SkipGlobal = true
			} else {
				req.Skip = append(req.Skip, key)
			}
		}
	}
	if req.Limit < 0 {
		req.Limit = 0
	}
	return req
}

func (ls *lanes) get(key string) *lane {
	l := ls.m[key]
	if l == nil {
		l = &lane{}
		ls.m[key] = l
	}
	return l
}

// route queues a claimed event in its lane and starts what the lane has room for.
func (d *Dispatcher) route(ctx context.Context, it Item) {
	key := laneKey(it)
	ls := d.lanes
	ls.mu.Lock()
	ls.held++
	l := ls.get(key)
	if time.Now().Before(l.until) {
		// The receiver failed after this claim was made.
		ls.held--
		lastErr := l.lastErr
		ls.mu.Unlock()
		d.failed(ctx, it, errors.New(lastErr))
		return
	}
	it.claimedAt = time.Now()
	l.wait = append(l.wait, it)
	ls.mu.Unlock()
	d.pump(ctx, key)
}

// pump starts the lane's waiting events while it has free slots. An event that waited so long
// that its lease could end before its delivery does is dropped from memory instead: it becomes
// due again when the lease ends, and sending it now could deliver it twice.
func (d *Dispatcher) pump(ctx context.Context, key string) {
	ls := d.lanes
	ls.mu.Lock()
	defer ls.mu.Unlock()
	l := ls.m[key]
	if l == nil {
		return
	}
	stale := d.lease() - d.client.Timeout - 5*time.Second
	for l.busy < l.limit(key) && len(l.wait) > 0 {
		it := l.wait[0]
		l.wait = l.wait[1:]
		if time.Since(it.claimedAt) > stale {
			ls.held--
			continue
		}
		l.busy++
		go func() {
			err := d.attempt(ctx, it)
			d.finish(ctx, key, err)
		}()
	}
}

// finish records a delivery's outcome in its lane. A failure of the receiver pauses the lane
// (for as long as the next retry wait, up to maxPause) and sends its waiting events back to the
// outbox as failed attempts, without a request each: they would only wait for the timeout too.
func (d *Dispatcher) finish(ctx context.Context, key string, err error) {
	ls := d.lanes
	ls.mu.Lock()
	ls.held--
	l := ls.get(key)
	l.busy--
	var back []Item
	if receiverDown(err) {
		l.fails++
		l.lastErr = err.Error()
		l.until = time.Now().Add(d.pause(l.fails))
		back, l.wait = l.wait, nil
		ls.held -= len(back)
	} else {
		l.fails, l.until, l.lastErr = 0, time.Time{}, ""
	}
	ls.mu.Unlock()
	for _, it := range back {
		d.failed(ctx, it, err)
	}
	d.pump(ctx, key)
	select {
	case ls.freed <- struct{}{}:
	default:
	}
}

// expire gives up the old events of the webhooks that are still failing. A paused webhook's
// events are not tried, so they would wait forever; this makes them fail once they are older
// than all the retry waits together, as each event of a receiver that is down always did.
func (d *Dispatcher) expire(ctx context.Context) {
	ls := d.lanes
	ls.mu.Lock()
	down := map[string]string{}
	for key, l := range ls.m {
		if l.fails > 0 {
			down[key] = l.lastErr
		}
	}
	ls.mu.Unlock()
	var span time.Duration
	for _, r := range d.retries() {
		span += r
	}
	for key, lastErr := range down {
		n, err := d.queue.Expire(ctx, key, span, "receiver down for longer than all the retries: "+lastErr, d.retention > 0)
		if err != nil {
			d.log.Error("webhook: expire events of a receiver that is down", "instance", key, "error", err)
		} else if n > 0 {
			d.log.Warn("webhook: receiver still down, gave up its old events", "instance", key, "global", key == "", "count", n)
		}
	}
}

// pause is how long a receiver that failed fails times in a row gets no new attempt.
func (d *Dispatcher) pause(fails int) time.Duration {
	r := d.retries()
	p := r[min(fails, len(r))-1]
	return min(p, maxPause)
}

// retries returns the outbox retry waits (tests shorten them).
func (d *Dispatcher) retries() []time.Duration {
	if d.outboxRetries != nil {
		return d.outboxRetries
	}
	return Retries
}

// lease is how long a claimed event stays hidden: longer than one delivery can take.
func (d *Dispatcher) lease() time.Duration { return 2*d.client.Timeout + 30*time.Second }

// attempt delivers one event and records the outcome. It returns the delivery error, so the
// lane can tell a receiver that is down.
func (d *Dispatcher) attempt(ctx context.Context, it Item) error {
	// The webhook was removed after the event was written: there is nowhere to send it.
	if it.Target.URL == "" {
		if err := d.queue.Delivered(ctx, it.ID); err != nil {
			d.log.Error("webhook: drop event without webhook", "id", it.ID, "error", err)
		}
		return nil
	}
	err := d.post(it.Target, it.Body)
	if err == nil {
		if err := d.queue.Delivered(ctx, it.ID); err != nil {
			// It will be sent again when the lease ends; receivers dedupe by event id.
			d.log.Error("webhook: delivered but not removed from the outbox", "id", it.ID, "error", err)
		}
		return nil
	}
	d.failed(ctx, it, err)
	return err
}

// failed counts a failed attempt: the event waits for its next retry, or gives up when it has
// none left.
func (d *Dispatcher) failed(ctx context.Context, it Item, err error) {
	attempts := it.Attempts + 1
	retries := d.retries()
	if attempts > len(retries) {
		d.log.Warn("webhook: delivery failed, giving up", "instance", it.Instance, "event", it.Event,
			"global", it.Global, "attempts", attempts, "error", err)
		if ferr := d.queue.Fail(ctx, it.ID, attempts, err.Error(), d.retention > 0); ferr != nil {
			d.log.Error("webhook: mark event as failed", "id", it.ID, "error", ferr)
		}
		return
	}
	if rerr := d.queue.Retry(ctx, it.ID, attempts, time.Now().Add(retries[attempts-1]), err.Error()); rerr != nil {
		d.log.Error("webhook: schedule retry", "id", it.ID, "error", rerr)
	}
}

// statusError is a receiver's answer other than 2xx.
type statusError struct{ code int }

func (e statusError) Error() string { return fmt.Sprintf("unexpected status %d", e.code) }

// receiverDown tells a failure of the receiver (unreachable, too slow, overloaded: 5xx, 429,
// 408) from an answer about this one event (another 4xx), which says nothing about the next.
func receiverDown(err error) bool {
	if err == nil {
		return false
	}
	var se statusError
	if errors.As(err, &se) {
		return se.code >= 500 || se.code == http.StatusTooManyRequests || se.code == http.StatusRequestTimeout
	}
	return true
}
