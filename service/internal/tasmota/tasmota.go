// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package tasmota lists the Tasmota devices that report via MQTT, as the
// Tasmota monitor of the Node.js implementation did.
//
// Devices announce themselves with the retained discovery message
// tasmota/discovery/<MAC>/config (topic, host name, IP address, device name,
// version). For every device the monitor subscribes to its telemetry topic
// tele/<topic>/STATE; a device is listed while its last STATE message is
// not older than the teleperiod (TASMOTA_TELEPERIOD).
package tasmota

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
	"github.com/noschvie/uptime-kuma-topstatus/internal/mqtt"
)

// DiscoveryFilter is the topic filter of the Tasmota discovery messages.
const DiscoveryFilter = "tasmota/discovery/+/config"

// Device is a Tasmota device, with the JSON keys of the Node.js
// implementation.
type Device struct {
	Hostname   string `json:"hostname"`
	IPAddress  string `json:"ipaddress"`
	DeviceName string `json:"devicename"`
	Version    string `json:"version"`
	Uptime     string `json:"uptime"`    // Tasmota format, e.g. 8T15:20:15
	UptimeSec  int64  `json:"uptimeSec"` // seconds
	LastSeen   int64  `json:"lastSeen"`  // Unix time of the last STATE message
	Topic      string `json:"topic"`
}

// Subscriber is the part of the MQTT client the monitor uses.
type Subscriber interface {
	Subscribe(ctx context.Context, filter string, qos byte, handler mqtt.Handler) error
}

// Options of the monitor.
type Options struct {
	Config config.TasmotaConfig
	MQTT   Subscriber
	Logger *logging.Logger
	// OnUpdate receives the device list after changes, at most once per
	// Config.BroadcastThrottle; the last change is always delivered.
	OnUpdate func([]Device)
	// Now is the clock; default time.Now.
	Now func() time.Time
}

// discovery is the part of a discovery message the monitor keeps.
type discovery struct {
	topic      string
	hostname   string
	ipAddress  string
	deviceName string
	version    string
}

// Monitor collects the devices. Use New, then Start.
type Monitor struct {
	o   Options
	ctx context.Context

	mu         sync.Mutex
	byState    map[string]discovery // STATE topic -> device
	stateOf    map[string]string    // discovery topic -> STATE topic
	devices    map[string]*Device   // by host name
	subscribed map[string]bool      // STATE topics subscribed to
	lastUpdate time.Time
	lastSent   time.Time
	timer      *time.Timer
	closed     bool
}

// New returns a monitor that is not subscribed yet.
func New(o Options) *Monitor {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Monitor{
		o:          o,
		ctx:        context.Background(),
		byState:    map[string]discovery{},
		stateOf:    map[string]string{},
		devices:    map[string]*Device{},
		subscribed: map[string]bool{},
	}
}

// Start subscribes to the discovery messages. Without a broker connection
// the subscription is sent with the next connect.
func (m *Monitor) Start(ctx context.Context) error {
	m.ctx = ctx
	return m.o.MQTT.Subscribe(ctx, DiscoveryFilter, 0, m.handleDiscovery)
}

// Close stops pending updates.
func (m *Monitor) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	if m.timer != nil {
		m.timer.Stop()
	}
}

// Devices returns the devices seen within the teleperiod, sorted by host
// name.
func (m *Monitor) Devices() []Device {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.devicesLocked()
}

func (m *Monitor) devicesLocked() []Device {
	since := m.o.Now().Unix() - int64(m.o.Config.Teleperiod)
	out := []Device{}
	for _, d := range m.devices {
		if d.LastSeen > since {
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Hostname), strings.ToLower(out[j].Hostname)
		if a != b {
			return a < b
		}
		return out[i].Hostname < out[j].Hostname
	})
	return out
}

// Device returns the device with the host name, if it is listed.
func (m *Monitor) Device(hostname string) (Device, bool) {
	for _, d := range m.Devices() {
		if d.Hostname == hostname {
			return d, true
		}
	}
	return Device{}, false
}

// LastUpdate is the time of the last STATE message; zero before the first.
func (m *Monitor) LastUpdate() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastUpdate
}

// discoveryMessage holds the fields of tasmota/discovery/<MAC>/config.
type discoveryMessage struct {
	Topic      string   `json:"t"`
	Hostname   string   `json:"hn"`
	IPAddress  string   `json:"ip"`
	DeviceName string   `json:"dn"`
	Version    string   `json:"sw"`
	FullTopic  string   `json:"ft"` // e.g. %prefix%/%topic%/
	Prefixes   []string `json:"tp"` // cmnd, stat, tele
}

func (m *Monitor) handleDiscovery(topic string, payload []byte) {
	if len(payload) == 0 {
		// The retained discovery message was deleted: the device is gone.
		m.mu.Lock()
		if state, ok := m.stateOf[topic]; ok {
			delete(m.devices, m.byState[state].hostname)
			delete(m.byState, state)
			delete(m.stateOf, topic)
			m.scheduleLocked()
		}
		m.mu.Unlock()
		return
	}
	var msg discoveryMessage
	if err := json.Unmarshal(payload, &msg); err != nil {
		m.o.Logger.Warn("Invalid Tasmota discovery message", "topic", topic, "error", err.Error())
		return
	}
	if msg.Topic == "" || msg.Hostname == "" {
		m.o.Logger.Warn("Tasmota discovery message without topic or host name", "topic", topic)
		return
	}
	state, err := stateTopic(msg)
	if err != nil {
		m.o.Logger.Warn("Tasmota discovery message with unsupported full topic", "topic", topic, "error", err.Error())
		return
	}
	d := discovery{
		topic:      msg.Topic,
		hostname:   msg.Hostname,
		ipAddress:  msg.IPAddress,
		deviceName: msg.DeviceName,
		version:    msg.Version,
	}
	if d.ipAddress == "" {
		d.ipAddress = "unknown"
	}

	m.mu.Lock()
	if old, ok := m.stateOf[topic]; ok && old != state {
		delete(m.byState, old)
	}
	if prev, ok := m.byState[state]; ok && prev.hostname != d.hostname {
		delete(m.devices, prev.hostname) // renamed
	}
	m.stateOf[topic] = state
	m.byState[state] = d
	if dev, ok := m.devices[d.hostname]; ok {
		dev.IPAddress, dev.DeviceName, dev.Version, dev.Topic = d.ipAddress, d.deviceName, d.version, d.topic
		m.scheduleLocked()
	}
	subscribe := !m.subscribed[state]
	m.subscribed[state] = true
	m.mu.Unlock()

	if subscribe {
		m.o.Logger.Info("Tasmota device discovered", "hostname", d.hostname, "ipaddress", d.ipAddress, "devicename", d.deviceName)
		if err := m.o.MQTT.Subscribe(m.ctx, state, 0, m.handleState); err != nil {
			m.o.Logger.Warn("Tasmota STATE subscription failed", "topic", state, "error", err.Error())
		}
	}
}

// stateTopic is the telemetry topic of a device: the full topic with
// %prefix% = tele and %topic% = t, plus STATE.
func stateTopic(msg discoveryMessage) (string, error) {
	prefix := "tele"
	if len(msg.Prefixes) > 2 && msg.Prefixes[2] != "" {
		prefix = msg.Prefixes[2]
	}
	ft := msg.FullTopic
	if ft == "" {
		ft = "%prefix%/%topic%/"
	}
	t := strings.NewReplacer("%prefix%", prefix, "%topic%", msg.Topic).Replace(ft)
	if strings.Contains(t, "%") || strings.ContainsAny(t, "+#") {
		return "", fmt.Errorf("full topic %q", msg.FullTopic)
	}
	if !strings.HasSuffix(t, "/") {
		t += "/"
	}
	return t + "STATE", nil
}

// stateMessage holds the fields of tele/<topic>/STATE.
type stateMessage struct {
	Uptime    string `json:"Uptime"`
	UptimeSec *int64 `json:"UptimeSec"`
}

func (m *Monitor) handleState(topic string, payload []byte) {
	var msg stateMessage
	if err := json.Unmarshal(payload, &msg); err != nil {
		m.o.Logger.Debug("Invalid Tasmota STATE message", "topic", topic, "error", err.Error())
		return
	}
	if msg.Uptime == "" {
		return
	}
	uptimeSec, ok := int64(0), false
	if msg.UptimeSec != nil {
		uptimeSec, ok = *msg.UptimeSec, true
	} else {
		uptimeSec, ok = ParseUptime(msg.Uptime)
	}
	if !ok {
		m.o.Logger.Debug("Invalid Tasmota uptime", "topic", topic, "uptime", msg.Uptime)
	}

	now := m.o.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	d, known := m.byState[topic]
	if !known {
		return
	}
	m.devices[d.hostname] = &Device{
		Hostname:   d.hostname,
		IPAddress:  d.ipAddress,
		DeviceName: d.deviceName,
		Version:    d.version,
		Uptime:     msg.Uptime,
		UptimeSec:  uptimeSec,
		LastSeen:   now.Unix(),
		Topic:      d.topic,
	}
	m.lastUpdate = now
	m.scheduleLocked()
}

// scheduleLocked sends the device list now, or after the rest of the
// throttle interval when the last list was sent shortly before.
func (m *Monitor) scheduleLocked() {
	if m.o.OnUpdate == nil || m.closed || m.timer != nil {
		return
	}
	wait := m.o.Config.BroadcastThrottle - m.o.Now().Sub(m.lastSent)
	if wait < 0 {
		wait = 0
	}
	m.timer = time.AfterFunc(wait, func() {
		m.mu.Lock()
		m.timer = nil
		if m.closed {
			m.mu.Unlock()
			return
		}
		m.lastSent = m.o.Now()
		devices := m.devicesLocked()
		m.mu.Unlock()
		m.o.OnUpdate(devices)
	})
}

// ParseUptime converts the Tasmota uptime "<days>T<hh>:<mm>:<ss>" to
// seconds.
func ParseUptime(s string) (int64, bool) {
	days, clock, ok := strings.Cut(s, "T")
	if !ok {
		return 0, false
	}
	parts := strings.Split(clock, ":")
	if len(parts) != 3 {
		return 0, false
	}
	values := make([]int64, 0, 4)
	for _, p := range append([]string{days}, parts...) {
		v, err := strconv.ParseInt(p, 10, 64)
		if err != nil || v < 0 {
			return 0, false
		}
		values = append(values, v)
	}
	return values[0]*86400 + values[1]*3600 + values[2]*60 + values[3], true
}
