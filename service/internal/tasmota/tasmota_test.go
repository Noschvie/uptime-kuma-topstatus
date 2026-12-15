// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package tasmota

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
	"github.com/noschvie/uptime-kuma-topstatus/internal/mqtt"
)

// fakeMQTT records the subscriptions and delivers messages to them.
type fakeMQTT struct {
	mu   sync.Mutex
	subs map[string]mqtt.Handler
	n    int
}

func (f *fakeMQTT) Subscribe(_ context.Context, filter string, _ byte, h mqtt.Handler) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.subs == nil {
		f.subs = map[string]mqtt.Handler{}
	}
	f.subs[filter] = h
	f.n++
	return nil
}

func (f *fakeMQTT) publish(topic, payload string) {
	f.mu.Lock()
	var hs []mqtt.Handler
	for filter, h := range f.subs {
		if mqtt.Match(filter, topic) {
			hs = append(hs, h)
		}
	}
	f.mu.Unlock()
	for _, h := range hs {
		h(topic, []byte(payload))
	}
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newMonitor(t *testing.T, onUpdate func([]Device)) (*Monitor, *fakeMQTT, *clock) {
	t.Helper()
	f := &fakeMQTT{}
	c := &clock{t: time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)}
	m := New(Options{
		Config:   config.TasmotaConfig{Teleperiod: 600},
		MQTT:     f,
		Logger:   logging.New(io.Discard, "debug"),
		OnUpdate: onUpdate,
		Now:      c.now,
	})
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m, f, c
}

const discoveryDryer = `{"ip":"192.168.1.92","dn":"Wäschetrockner","fn":["Wäschetrockner",null],"hn":"tasmota-02C2E4-0740","mac":"A4CF1202C2E4","md":"Gosund SP111","sw":"16.0.0.7","t":"tasmota_02C2E4","ft":"%prefix%/%topic%/","tp":["cmnd","stat","tele"]}`

func TestDiscoveryAndState(t *testing.T) {
	m, f, c := newMonitor(t, nil)
	if _, ok := f.subs[DiscoveryFilter]; !ok {
		t.Fatalf("not subscribed to %s", DiscoveryFilter)
	}

	f.publish("tasmota/discovery/A4CF1202C2E4/config", discoveryDryer)
	if _, ok := f.subs["tele/tasmota_02C2E4/STATE"]; !ok {
		t.Fatalf("STATE topic not subscribed: %v", f.subs)
	}
	if got := m.Devices(); len(got) != 0 {
		t.Fatalf("listed before the first STATE: %+v", got)
	}

	f.publish("tele/tasmota_02C2E4/STATE", `{"Time":"2026-12-15T14:00:00","Uptime":"8T15:20:15","UptimeSec":746415,"Heap":25}`)
	want := Device{
		Hostname: "tasmota-02C2E4-0740", IPAddress: "192.168.1.92", DeviceName: "Wäschetrockner",
		Version: "16.0.0.7", Uptime: "8T15:20:15", UptimeSec: 746415, LastSeen: c.now().Unix(),
		Topic: "tasmota_02C2E4",
	}
	got := m.Devices()
	if len(got) != 1 || got[0] != want {
		t.Fatalf("devices = %+v, want %+v", got, want)
	}
	if d, ok := m.Device("tasmota-02C2E4-0740"); !ok || d != want {
		t.Fatalf("Device = %+v, %v", d, ok)
	}
	if !m.LastUpdate().Equal(c.now()) {
		t.Fatalf("LastUpdate = %v", m.LastUpdate())
	}

	// The retained discovery message comes again after every reconnect:
	// no second subscription.
	n := f.n
	f.publish("tasmota/discovery/A4CF1202C2E4/config", discoveryDryer)
	if f.n != n {
		t.Fatal("STATE topic subscribed twice")
	}

	// Not listed once the last STATE is older than the teleperiod.
	c.add(599 * time.Second)
	if len(m.Devices()) != 1 {
		t.Fatal("dropped within the teleperiod")
	}
	c.add(time.Second)
	if len(m.Devices()) != 0 {
		t.Fatal("listed after the teleperiod")
	}

	// An empty retained discovery message removes the device.
	c.add(-time.Minute)
	f.publish("tasmota/discovery/A4CF1202C2E4/config", "")
	if len(m.Devices()) != 0 {
		t.Fatal("listed after its discovery message was deleted")
	}
	f.publish("tele/tasmota_02C2E4/STATE", `{"Uptime":"0T00:01:00"}`)
	if len(m.Devices()) != 0 {
		t.Fatal("STATE of a removed device listed")
	}
}

func TestDiscoveryUpdatesListedDevice(t *testing.T) {
	m, f, _ := newMonitor(t, nil)
	f.publish("tasmota/discovery/A/config", `{"t":"plug","hn":"plug-1","ip":"10.0.0.5","dn":"Plug","sw":"15.0"}`)
	f.publish("tele/plug/STATE", `{"Uptime":"0T00:10:00"}`)
	f.publish("tasmota/discovery/A/config", `{"t":"plug","hn":"plug-1","ip":"10.0.0.6","dn":"Plug","sw":"16.0"}`)
	got := m.Devices()
	if len(got) != 1 || got[0].IPAddress != "10.0.0.6" || got[0].Version != "16.0" || got[0].UptimeSec != 600 {
		t.Fatalf("devices = %+v", got)
	}

	// renamed host: the old entry goes away with the next STATE
	f.publish("tasmota/discovery/A/config", `{"t":"plug","hn":"plug-renamed","ip":"10.0.0.6"}`)
	f.publish("tele/plug/STATE", `{"Uptime":"0T00:11:00"}`)
	got = m.Devices()
	if len(got) != 1 || got[0].Hostname != "plug-renamed" || got[0].IPAddress != "10.0.0.6" {
		t.Fatalf("after rename: %+v", got)
	}
}

func TestSortedAndCustomTopics(t *testing.T) {
	m, f, _ := newMonitor(t, nil)
	f.publish("tasmota/discovery/1/config", `{"t":"b","hn":"Zeta","ip":"10.0.0.1"}`)
	f.publish("tasmota/discovery/2/config", `{"t":"a","hn":"alpha","ip":"10.0.0.2","ft":"%topic%/%prefix%/","tp":["cmd","st","sensors"]}`)
	f.publish("tasmota/discovery/3/config", `{"t":"c","hn":"beta"}`)
	f.publish("tasmota/discovery/4/config", `{"t":"d","hn":"bad","ft":"%prefix%/%hostname%/"}`)
	f.publish("tasmota/discovery/5/config", `not json`)
	f.publish("tasmota/discovery/6/config", `{"hn":"no-topic"}`)

	f.publish("tele/b/STATE", `{"Uptime":"1T00:00:00"}`)
	f.publish("a/sensors/STATE", `{"Uptime":"0T00:00:30"}`)
	f.publish("tele/c/STATE", `{"Uptime":"0T00:00:01"}`)
	f.publish("tele/c/STATE", `{"Time":"no uptime"}`) // ignored
	f.publish("tele/b/STATE", `{broken`)              // ignored

	got := m.Devices()
	var hosts []string
	for _, d := range got {
		hosts = append(hosts, d.Hostname)
	}
	if len(hosts) != 3 || hosts[0] != "alpha" || hosts[1] != "beta" || hosts[2] != "Zeta" {
		t.Fatalf("hosts = %v", hosts)
	}
	if got[1].IPAddress != "unknown" || got[2].UptimeSec != 86400 {
		t.Fatalf("devices = %+v", got)
	}
	if _, ok := f.subs["tele/d/STATE"]; ok {
		t.Error("unsupported full topic subscribed")
	}
}

func TestThrottledUpdates(t *testing.T) {
	var mu sync.Mutex
	var calls [][]Device
	updated := make(chan struct{}, 10)
	m, f, _ := newMonitor(t, func(d []Device) {
		mu.Lock()
		calls = append(calls, d)
		mu.Unlock()
		updated <- struct{}{}
	})
	m.o.Config.BroadcastThrottle = 200 * time.Millisecond
	m.o.Now = time.Now // real time for the throttle

	f.publish("tasmota/discovery/1/config", `{"t":"a","hn":"a"}`)
	f.publish("tasmota/discovery/2/config", `{"t":"b","hn":"b"}`)
	f.publish("tele/a/STATE", `{"Uptime":"0T00:00:01"}`)
	<-updated // first update right away
	f.publish("tele/b/STATE", `{"Uptime":"0T00:00:01"}`)
	f.publish("tele/a/STATE", `{"Uptime":"0T00:00:02"}`)

	select {
	case <-updated:
	case <-time.After(2 * time.Second):
		t.Fatal("last change not delivered")
	}
	select {
	case <-updated:
		t.Fatal("more than one update within the throttle interval")
	case <-time.After(300 * time.Millisecond):
	}
	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 2 || len(calls[1]) != 2 || calls[1][0].Uptime != "0T00:00:02" {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestParseUptime(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want int64
		ok   bool
	}{
		{"0T00:00:00", 0, true},
		{"8T15:20:15", 8*86400 + 15*3600 + 20*60 + 15, true},
		{"123T01:02:03", 123*86400 + 3723, true},
		{"15:20:15", 0, false},
		{"1T2:3", 0, false},
		{"xT00:00:00", 0, false},
		{"1T-1:00:00", 0, false},
	} {
		got, ok := ParseUptime(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParseUptime(%q) = %d, %v", tc.in, got, ok)
		}
	}
}
