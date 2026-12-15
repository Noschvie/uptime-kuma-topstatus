// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package wan

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

// Limits of the MQTT notifier.
const (
	mqttPublishTimeout = 10 * time.Second
	// maxQueuedEvents are kept while the broker is unreachable; older
	// events are dropped.
	maxQueuedEvents = 100
)

// Publisher is the part of the MQTT client the notifier uses.
type Publisher interface {
	Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error
	Connected() bool
}

// EventMessage is the payload of <topic>/event.
type EventMessage struct {
	Hostname string `json:"hostname"`
	Event
}

// StatusMessage is the retained payload of <topic>/status.
type StatusMessage struct {
	Hostname        string   `json:"hostname"`
	Sync            string   `json:"sync"`
	SyncMessage     string   `json:"syncMessage"`
	SyncSince       *string  `json:"syncSince"`
	CheckedAt       *string  `json:"checkedAt"`
	PublicIP        *string  `json:"publicIp"`
	DNSIP           *string  `json:"dnsIp"`
	PfsenseWANIP    *string  `json:"pfsenseWanIp"`
	LastChange      *string  `json:"lastChange"`
	LastSync        *string  `json:"lastSync"`
	DurationSeconds *float64 `json:"lastSyncDurationSeconds"`
}

// Notifier publishes the WAN events to MQTT (non-retained, QoS 1) and the
// current status (retained), so Home Assistant or another automation can
// notify. Each event is published once; events raised while the broker is
// unreachable are queued and sent after the reconnect.
type Notifier struct {
	MQTT   Publisher
	Topic  string // base topic: <Topic>/event and <Topic>/status
	Logger *logging.Logger

	mu    sync.Mutex
	queue []EventMessage
}

// Event queues an event and publishes the queue.
func (n *Notifier) Event(hostname string, e Event) {
	n.mu.Lock()
	n.queue = append(n.queue, EventMessage{Hostname: hostname, Event: e})
	if len(n.queue) > maxQueuedEvents {
		n.Logger.Warn("MQTT not connected, oldest WAN events dropped", "dropped", len(n.queue)-maxQueuedEvents)
		n.queue = append([]EventMessage(nil), n.queue[len(n.queue)-maxQueuedEvents:]...)
	}
	n.mu.Unlock()
	n.flush()
}

// Status publishes the status (retained) and any queued events.
func (n *Notifier) Status(s Status) {
	n.flush()
	if !n.MQTT.Connected() {
		return
	}
	m := StatusMessage{
		Hostname: s.Hostname, Sync: s.Sync, SyncMessage: s.SyncMessage, SyncSince: s.SyncSince, CheckedAt: s.CheckedAt,
		PublicIP: s.PublicIP.IP, DNSIP: s.DNS.IP, PfsenseWANIP: s.PfsenseWAN.IP,
	}
	if s.LastChange != nil {
		m.LastChange = &s.LastChange.DetectedAt
	}
	if s.LastSync != nil {
		m.LastSync, m.DurationSeconds = s.LastSync.SyncedAt, s.LastSync.DurationSeconds
	}
	n.publish(n.Topic+"/status", m, true)
}

// Flush publishes the queued events; main calls it after every MQTT
// connect.
func (n *Notifier) Flush() { n.flush() }

// flush publishes the queued events in order while connected.
func (n *Notifier) flush() {
	n.mu.Lock()
	defer n.mu.Unlock()
	for len(n.queue) > 0 && n.MQTT.Connected() {
		if !n.publish(n.Topic+"/event", n.queue[0], false) {
			return
		}
		n.queue = n.queue[1:]
	}
}

func (n *Notifier) publish(topic string, v any, retain bool) bool {
	payload, err := json.Marshal(v)
	if err != nil {
		n.Logger.Warn("encoding a WAN MQTT message failed", "error", err)
		return true // would never succeed
	}
	ctx, cancel := context.WithTimeout(context.Background(), mqttPublishTimeout)
	defer cancel()
	if err := n.MQTT.Publish(ctx, topic, payload, 1, retain); err != nil {
		n.Logger.Warn("publishing a WAN MQTT message failed", "topic", topic, "error", err)
		return false
	}
	n.Logger.Debug("published WAN MQTT message", "topic", topic)
	return true
}
