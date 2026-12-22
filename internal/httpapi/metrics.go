package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/firezaprepo/firezap-api/internal/instance"
)

// GET /metrics (admin key): the server's state in the Prometheus text format, for monitoring
// and alerts (an instance that dropped, a webhook that stopped accepting events). No message
// content and no phone numbers: instances appear by their id only.

var allStatuses = []instance.Status{instance.StatusConnected, instance.StatusQR, instance.StatusConnecting,
	instance.StatusDisconnected, instance.StatusLoggedOut}

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	metric := func(name, help, kind string) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
	}

	metric("firezap_build_info", "Version of the running server.", "gauge")
	fmt.Fprintf(&b, "firezap_build_info{version=%q} 1\n", Version)

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	up := 1
	if err := s.store.Ping(ctx); err != nil {
		up = 0
	}
	metric("firezap_database_up", "1 when the database answers.", "gauge")
	fmt.Fprintf(&b, "firezap_database_up %d\n", up)

	list := s.manager.List()
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	byStatus := map[instance.Status]int{}
	for _, in := range list {
		byStatus[in.Status]++
	}
	metric("firezap_instances", "Instances by connection status.", "gauge")
	for _, st := range allStatuses {
		fmt.Fprintf(&b, "firezap_instances{status=%q} %d\n", st, byStatus[st])
	}
	metric("firezap_instance_connected", "1 when the instance is linked and online.", "gauge")
	for _, in := range list {
		fmt.Fprintf(&b, "firezap_instance_connected{instance=%q} %d\n", in.ID, boolInt(in.Status == instance.StatusConnected))
	}
	metric("firezap_instance_sent_last_hour", "Messages sent by the instance in the last 60 minutes.", "gauge")
	for _, in := range list {
		fmt.Fprintf(&b, "firezap_instance_sent_last_hour{instance=%q} %d\n", in.ID, in.Sending.LastHour)
	}
	metric("firezap_instance_sent_today", "Messages sent by the instance today.", "gauge")
	for _, in := range list {
		fmt.Fprintf(&b, "firezap_instance_sent_today{instance=%q} %d\n", in.ID, in.Sending.Today.Sent)
	}
	metric("firezap_instance_send_queue", "Send requests waiting for their turn.", "gauge")
	for _, in := range list {
		fmt.Fprintf(&b, "firezap_instance_send_queue{instance=%q} %d\n", in.ID, in.Sending.Queued)
	}
	metric("firezap_instance_sending_paused", "1 while sending is paused after failed sends in a row.", "gauge")
	for _, in := range list {
		paused := in.Sending.Today.PausedUntil != nil && in.Sending.Today.PausedUntil.After(time.Now())
		fmt.Fprintf(&b, "firezap_instance_sending_paused{instance=%q} %d\n", in.ID, boolInt(paused))
	}

	if counts, err := s.store.Outbox().Counts(ctx); err == nil {
		metric("firezap_webhook_events", "Webhook events waiting for delivery (pending) or given up (failed), by instance.", "gauge")
		for _, in := range list {
			c := counts[in.ID]
			fmt.Fprintf(&b, "firezap_webhook_events{instance=%q,state=\"pending\"} %d\n", in.ID, c.Pending)
			fmt.Fprintf(&b, "firezap_webhook_events{instance=%q,state=\"failed\"} %d\n", in.ID, c.Failed)
		}
	}
	if s.hooks != nil {
		if g, err := s.store.Outbox().GlobalCounts(ctx); err == nil {
			metric("firezap_global_webhook_events", "Global webhook events waiting for delivery or given up.", "gauge")
			fmt.Fprintf(&b, "firezap_global_webhook_events{state=\"pending\"} %d\n", g.Pending)
			fmt.Fprintf(&b, "firezap_global_webhook_events{state=\"failed\"} %d\n", g.Failed)
		}
		events, viewers := s.hooks.Monitor().Stats()
		names := make([]string, 0, len(events))
		for n := range events {
			names = append(names, n)
		}
		sort.Strings(names)
		metric("firezap_events_total", "Events emitted since the server started, by name.", "counter")
		for _, n := range names {
			fmt.Fprintf(&b, "firezap_events_total{event=%q} %d\n", n, events[n])
		}
		metric("firezap_event_stream_viewers", "Open live event streams.", "gauge")
		fmt.Fprintf(&b, "firezap_event_stream_viewers %d\n", viewers)
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, b.String())
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
