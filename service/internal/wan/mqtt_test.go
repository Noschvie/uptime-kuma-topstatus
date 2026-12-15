// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package wan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

type message struct {
	topic   string
	payload map[string]any
	retain  bool
	qos     byte
}

type fakePublisher struct {
	connected bool
	fail      bool
	sent      []message
}

func (f *fakePublisher) Connected() bool { return f.connected }
func (f *fakePublisher) Publish(_ context.Context, topic string, payload []byte, qos byte, retain bool) error {
	if f.fail {
		return errors.New("broker gone")
	}
	var m map[string]any
	json.Unmarshal(payload, &m)
	f.sent = append(f.sent, message{topic, m, retain, qos})
	return nil
}

func TestNotifier(t *testing.T) {
	pub := &fakePublisher{}
	n := &Notifier{MQTT: pub, Topic: "home/wan", Logger: logging.New(&bytes.Buffer{}, "debug")}
	ip := "198.51.100.7"

	// Disconnected: queued.
	n.Event("home.duckdns.org", Event{ID: 1, Type: EventPublicIPChanged, NewIP: &ip, Message: "changed"})
	n.Status(Status{Hostname: "home.duckdns.org", Sync: SyncPending})
	if len(pub.sent) != 0 {
		t.Fatalf("published while disconnected: %+v", pub.sent)
	}

	// Connected: queued event first, then the new one, then the status.
	pub.connected = true
	n.Event("home.duckdns.org", Event{ID: 2, Type: EventSyncCompleted, Message: "done"})
	d := 180.0
	synced := SyncRecord{DetectedAt: "t0", SyncedAt: &ip, DurationSeconds: &d}
	n.Status(Status{Hostname: "home.duckdns.org", Sync: SyncSynchronized, PublicIP: Source{IP: &ip}, LastSync: &synced, LastChange: &synced})
	if len(pub.sent) != 3 {
		t.Fatalf("sent: %+v", pub.sent)
	}
	e1, e2, st := pub.sent[0], pub.sent[1], pub.sent[2]
	if e1.topic != "home/wan/event" || e1.retain || e1.qos != 1 || e1.payload["type"] != EventPublicIPChanged ||
		e1.payload["hostname"] != "home.duckdns.org" || e1.payload["newIp"] != ip || e2.payload["id"] != float64(2) {
		t.Fatalf("events: %+v %+v", e1, e2)
	}
	if st.topic != "home/wan/status" || !st.retain || st.payload["sync"] != SyncSynchronized ||
		st.payload["publicIp"] != ip || st.payload["lastSyncDurationSeconds"] != 180.0 || st.payload["lastChange"] != "t0" {
		t.Fatalf("status: %+v", st)
	}

	// A failed publish keeps the event for the next try.
	pub.fail = true
	n.Event("home.duckdns.org", Event{ID: 3, Type: EventSyncDelayed})
	pub.fail = false
	n.Flush()
	if got := pub.sent[3]; got.payload["id"] != float64(3) {
		t.Fatalf("event not retried: %+v", got)
	}

	// The queue is bounded.
	pub.connected = false
	for i := range maxQueuedEvents + 5 {
		n.Event("h", Event{ID: int64(10 + i)})
	}
	if len(n.queue) != maxQueuedEvents || n.queue[0].ID != 15 {
		t.Fatalf("queue: %d, first %d", len(n.queue), n.queue[0].ID)
	}
}
