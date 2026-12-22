package webhook

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestMonitorKeepsRecentEventsPerInstance(t *testing.T) {
	m := NewMonitor()
	for i := 0; i < monitorKeep+10; i++ {
		m.Publish("a", "message.received", []byte(strconv.Itoa(i)))
	}
	m.Publish("b", "connection.update", []byte("b0"))

	past, _, stop := m.Subscribe("a", true)
	defer stop()
	if len(past) != monitorKeep || string(past[0].Body) != "10" || string(past[len(past)-1].Body) != strconv.Itoa(monitorKeep+9) {
		t.Fatalf("want the last %d events of a, got %d (first %s)", monitorKeep, len(past), past[0].Body)
	}

	all, _, stopAll := m.Subscribe("", true)
	defer stopAll()
	if len(all) != monitorKeep+1 || string(all[len(all)-1].Body) != "b0" {
		t.Fatalf("every instance, in order: got %d, last %s", len(all), all[len(all)-1].Body)
	}
	for i := 1; i < len(all); i++ {
		if all[i].Seq <= all[i-1].Seq {
			t.Fatal("history of every instance must be in publishing order")
		}
	}

	none, _, stopNone := m.Subscribe("a", false)
	defer stopNone()
	if len(none) != 0 {
		t.Fatal("history=false must replay nothing")
	}
}

func TestMonitorDeliversOnlyTheFollowedInstance(t *testing.T) {
	m := NewMonitor()
	_, chA, stopA := m.Subscribe("a", false)
	defer stopA()
	_, chAll, stopAll := m.Subscribe("", false)
	defer stopAll()

	m.Publish("b", "x", []byte("from b"))
	m.Publish("a", "y", []byte("from a"))

	if ev := <-chA; string(ev.Body) != "from a" || ev.Event != "y" {
		t.Fatalf("viewer of a got %s", ev.Body)
	}
	if ev := <-chAll; string(ev.Body) != "from b" {
		t.Fatalf("viewer of all got %s first", ev.Body)
	}
	if ev := <-chAll; string(ev.Body) != "from a" {
		t.Fatalf("viewer of all got %s second", ev.Body)
	}
}

func TestMonitorDropsASlowViewerAndForgets(t *testing.T) {
	m := NewMonitor()
	_, ch, stop := m.Subscribe("a", false)
	for i := 0; i <= monitorBuffer; i++ { // one more than the buffer holds
		m.Publish("a", "x", nil)
	}
	n := 0
	for range ch { // closed after the buffered events
		n++
	}
	if n != monitorBuffer {
		t.Fatalf("slow viewer: want %d buffered events then close, got %d", monitorBuffer, n)
	}
	stop() // after being dropped, stop must not panic

	_, ch2, stop2 := m.Subscribe("a", true)
	defer stop2()
	m.Forget("a")
	if _, ok := <-ch2; ok {
		t.Fatal("Forget must close the viewers of the instance")
	}
	past, _, stop3 := m.Subscribe("a", true)
	defer stop3()
	if len(past) != 0 {
		t.Fatal("Forget must drop the recent events")
	}
}

func TestMonitorStopIsSafeConcurrently(t *testing.T) {
	m := NewMonitor()
	_, _, stop := m.Subscribe("a", false)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); stop(); m.Publish("a", "x", nil) }()
	}
	wg.Wait()
}

// The global webhook receives every instance's events, signed with its own secret, alongside
// the instance's webhook; the monitor sees events even when no webhook is set.
func TestGlobalWebhookAndMonitor(t *testing.T) {
	type hit struct {
		sig  string
		body []byte
	}
	var mu sync.Mutex
	hits := map[string][]hit{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		hits[r.URL.Path] = append(hits[r.URL.Path], hit{r.Header.Get(SignatureHeader), b})
		mu.Unlock()
	}))
	defer srv.Close()

	instanceHook := Target{URL: srv.URL + "/instance", Secret: "instance-secret"}
	globalHook := Target{URL: srv.URL + "/global", Secret: "global-secret"}
	q := newMemQueue(map[string]Target{"a": instanceHook, "b": {}, globalKey: globalHook})
	d := testDispatcher(q, time.Hour)
	d.SetGlobal(globalHook)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.Run(ctx)
	_, live, stop := d.Monitor().Subscribe("", false)
	defer stop()

	d.Send(instanceHook, Event{Event: "message.received", Instance: "a"})
	d.Send(Target{}, Event{Event: "connection.update", Instance: "b"}) // b has no webhook of its own

	count := func(path string) int { mu.Lock(); defer mu.Unlock(); return len(hits[path]) }
	waitFor(t, "deliveries", func() bool { return count("/instance") == 1 && count("/global") == 2 })

	mu.Lock()
	inst, glob := hits["/instance"][0], hits["/global"]
	mu.Unlock()
	if !Verify("instance-secret", inst.body, inst.sig) {
		t.Fatal("instance copy must be signed with the instance secret")
	}
	var ids []string
	for _, h := range glob {
		if !Verify("global-secret", h.body, h.sig) {
			t.Fatal("global copy must be signed with the global secret")
		}
		var e Event
		_ = json.Unmarshal(h.body, &e)
		ids = append(ids, e.Instance+":"+e.ID)
	}
	var ie Event
	_ = json.Unmarshal(inst.body, &ie)
	if !contains(ids, "a:"+ie.ID) {
		t.Fatalf("both copies of an event must carry the same id: %v vs %s", ids, ie.ID)
	}

	for _, want := range []string{"a", "b"} {
		select {
		case ev := <-live:
			if ev.Instance != want {
				t.Fatalf("monitor order: want %s, got %s", want, ev.Instance)
			}
		case <-time.After(time.Second):
			t.Fatalf("monitor did not get the event of %s", want)
		}
	}

	// Turning the global webhook off: new events no longer go there.
	d.SetGlobal(Target{})
	d.Send(instanceHook, Event{Event: "message.received", Instance: "a"})
	waitFor(t, "instance delivery", func() bool { return count("/instance") == 2 })
	time.Sleep(50 * time.Millisecond)
	if count("/global") != 2 {
		t.Fatal("global webhook turned off must receive nothing more")
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
