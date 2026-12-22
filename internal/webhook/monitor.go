package webhook

import (
	"sort"
	"sync"
)

// The event monitor: every event an instance emits is also published here, whether or not a
// webhook is set, so the dashboard and GET /events can show them live. The last few events of
// each instance stay in memory (never on disk) to be shown to whoever opens the monitor now.

const (
	// monitorKeep is how many recent events of each instance are kept for a new viewer.
	monitorKeep = 50
	// monitorKeepAll caps the recent events replayed to a viewer of every instance.
	monitorKeepAll = 200
	// monitorBuffer is how many events may wait for a slow viewer before it is dropped.
	monitorBuffer = 256
)

// MonitorEvent is one event as sent to webhooks: Body is the encoded envelope.
type MonitorEvent struct {
	Seq      uint64
	Instance string
	Event    string
	Body     []byte
}

type subscriber struct {
	instance string // "" = every instance
	ch       chan MonitorEvent
}

// Monitor keeps recent events and fans new ones out to live viewers.
type Monitor struct {
	mu     sync.Mutex
	seq    uint64
	recent map[string][]MonitorEvent
	subs   map[*subscriber]struct{}
	counts map[string]uint64 // events published since start, by name (for /metrics)
}

// NewMonitor creates an empty monitor.
func NewMonitor() *Monitor {
	return &Monitor{recent: map[string][]MonitorEvent{}, subs: map[*subscriber]struct{}{}, counts: map[string]uint64{}}
}

// Publish records an event and hands it to every viewer that follows its instance. A viewer
// that does not keep up is disconnected instead of slowing message handling down; it can
// connect again.
func (m *Monitor) Publish(instance, event string, body []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	m.counts[event]++
	ev := MonitorEvent{Seq: m.seq, Instance: instance, Event: event, Body: body}
	r := append(m.recent[instance], ev)
	if len(r) > monitorKeep {
		r = append([]MonitorEvent(nil), r[len(r)-monitorKeep:]...)
	}
	m.recent[instance] = r
	for s := range m.subs {
		if s.instance != "" && s.instance != instance {
			continue
		}
		select {
		case s.ch <- ev:
		default:
			delete(m.subs, s)
			close(s.ch)
		}
	}
}

// Subscribe follows one instance ("" = all). It returns the recent events (when history is
// true), the channel of new ones, and a function that stops following. The channel is closed
// when the viewer falls too far behind or the instance is forgotten.
func (m *Monitor) Subscribe(instance string, history bool) ([]MonitorEvent, <-chan MonitorEvent, func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var past []MonitorEvent
	if history {
		if instance != "" {
			past = append(past, m.recent[instance]...)
		} else {
			for _, r := range m.recent {
				past = append(past, r...)
			}
			sort.Slice(past, func(i, j int) bool { return past[i].Seq < past[j].Seq })
			if len(past) > monitorKeepAll {
				past = past[len(past)-monitorKeepAll:]
			}
		}
	}
	s := &subscriber{instance: instance, ch: make(chan MonitorEvent, monitorBuffer)}
	m.subs[s] = struct{}{}
	var once sync.Once
	stop := func() {
		once.Do(func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if _, ok := m.subs[s]; ok {
				delete(m.subs, s)
				close(s.ch)
			}
		})
	}
	return past, s.ch, stop
}

// Stats returns how many events of each name were published since the server started, and how
// many viewers are connected now.
func (m *Monitor) Stats() (map[string]uint64, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]uint64, len(m.counts))
	for k, v := range m.counts {
		out[k] = v
	}
	return out, len(m.subs)
}

// Forget drops the recent events of a deleted instance and disconnects its viewers.
func (m *Monitor) Forget(instance string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.recent, instance)
	for s := range m.subs {
		if s.instance == instance {
			delete(m.subs, s)
			close(s.ch)
		}
	}
}
