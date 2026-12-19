// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package mqtt

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

const lwtTopic = "test/UptimeKumaTopstatus/status"

func TestMatch(t *testing.T) {
	tests := []struct {
		filter, topic string
		want          bool
	}{
		{"a/b", "a/b", true},
		{"a/b", "a/c", false},
		{"a/+", "a/b", true},
		{"a/+", "a/b/c", false},
		{"+/+", "a/b", true},
		{"tasmota/discovery/+/config", "tasmota/discovery/AABBCC/config", true},
		{"tasmota/discovery/+/config", "tasmota/discovery/AABBCC/sensors", false},
		{"a/#", "a", true},
		{"a/#", "a/b/c", true},
		{"#", "a/b", true},
		{"#", "$SYS/broker", false},
		{"+/broker", "$SYS/broker", false},
		{"$SYS/#", "$SYS/broker", true},
		{"a/b/c", "a/b", false},
		{"a/+/c", "a//c", true},
	}
	for _, tt := range tests {
		if got := Match(tt.filter, tt.topic); got != tt.want {
			t.Errorf("Match(%q, %q) = %v, want %v", tt.filter, tt.topic, got, tt.want)
		}
	}
}

func TestValidFilter(t *testing.T) {
	for _, f := range []string{"a", "a/+/c", "a/#", "#", "+"} {
		if err := validFilter(f); err != nil {
			t.Errorf("%q: %v", f, err)
		}
	}
	for _, f := range []string{"", "a/#/c", "a/b#", "a+/b"} {
		if err := validFilter(f); err == nil {
			t.Errorf("%q must be rejected", f)
		}
	}
}

func TestBrokerURL(t *testing.T) {
	tests := []struct {
		broker string
		port   int
		want   string
	}{
		{"broker.example.com", 1883, "mqtt://broker.example.com:1883"},
		{"10.0.0.5", 1884, "mqtt://10.0.0.5:1884"},
		{"::1", 1883, "mqtt://[::1]:1883"},
		{"mqtt://broker.example.com", 1884, "mqtt://broker.example.com:1884"},
		{"mqtt://broker.example.com:1999", 1883, "mqtt://broker.example.com:1999"},
		{"mqtts://broker.example.com:8883", 1883, "mqtts://broker.example.com:8883"},
		{"ws://broker.example.com/mqtt", 1883, "ws://broker.example.com/mqtt"},
	}
	for _, tt := range tests {
		u, err := brokerURL(tt.broker, tt.port)
		if err != nil {
			t.Errorf("%q: %v", tt.broker, err)
			continue
		}
		if u.String() != tt.want {
			t.Errorf("%q: got %s, want %s", tt.broker, u, tt.want)
		}
	}
	for _, broker := range []string{"", "http://broker", "mqtt://"} {
		if _, err := brokerURL(broker, 1883); err == nil {
			t.Errorf("%q must be rejected", broker)
		}
	}
}

// broker is an in-process MQTT broker for the tests.
type broker struct {
	*mochi.Server
	addr string
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

func startBroker(t *testing.T, addr string) *broker {
	t.Helper()
	server := mochi.New(&mochi.Options{InlineClient: true})
	if err := server.AddHook(new(auth.AllowHook), nil); err != nil {
		t.Fatal(err)
	}
	if err := server.AddListener(listeners.NewTCP(listeners.Config{ID: "tcp", Address: addr})); err != nil {
		t.Fatal(err)
	}
	if err := server.Serve(); err != nil {
		t.Fatal(err)
	}
	return &broker{Server: server, addr: addr}
}

// collect subscribes the broker's inline client to filter and returns the
// received payloads.
func (b *broker) collect(t *testing.T, filter string, id int) <-chan string {
	t.Helper()
	ch := make(chan string, 16)
	err := b.Subscribe(filter, id, func(_ *mochi.Client, _ packets.Subscription, pk packets.Packet) {
		ch <- string(pk.Payload)
	})
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

func newClient(t *testing.T, addr string, onStatus func(Status)) *Client {
	t.Helper()
	logger, err := logging.NewLogger()
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(Options{
		Config: config.MQTTConfig{
			Broker: "mqtt://" + addr, Port: 1883, Username: "user", Password: "secret",
			Keepalive: 60, Topic: "test/metrics", LWTTopic: lwtTopic, ClientID: fmt.Sprintf("test-%d", time.Now().UnixNano()),
		},
		Logger:   logger,
		OnStatus: onStatus,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func receive(t *testing.T, ch <-chan string, want string) {
	t.Helper()
	select {
	case got := <-ch:
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("timeout waiting for %q", want)
	}
}

func TestClientWithBroker(t *testing.T) {
	b := startBroker(t, freeAddr(t))
	defer b.Close()
	status := b.collect(t, lwtTopic, 1)
	published := b.collect(t, "test/metrics", 2)

	var mu sync.Mutex
	var states []string
	c := newClient(t, b.addr, func(s Status) {
		mu.Lock()
		states = append(states, s.Status)
		mu.Unlock()
	})
	ctx := context.Background()

	if err := c.Publish(ctx, "test/metrics", []byte("x"), 0, false); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("publish before connect: %v", err)
	}

	// Registered before the connect, sent with it
	discovery := make(chan string, 16)
	if err := c.Subscribe(ctx, "tasmota/discovery/+/config", 0, func(topic string, payload []byte) {
		discovery <- topic + " " + string(payload)
	}); err != nil {
		t.Fatal(err)
	}

	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	wctx, wcancel := context.WithTimeout(ctx, 15*time.Second)
	defer wcancel()
	if !c.WaitConnected(wctx) {
		t.Fatal("WaitConnected: not connected")
	}
	receive(t, status, PayloadOnline)
	if s := c.Status(); s != (Status{Connected: true, Status: StateConnected}) {
		t.Fatalf("status %+v", s)
	}

	// Sent at once when connected
	state := make(chan string, 16)
	if err := c.Subscribe(ctx, "tasmota/tele/+/STATE", 0, func(topic string, payload []byte) {
		state <- topic + " " + string(payload)
	}); err != nil {
		t.Fatal(err)
	}

	if err := b.Publish("tasmota/discovery/AABBCC/config", []byte(`{"hn":"plug"}`), false, 0); err != nil {
		t.Fatal(err)
	}
	receive(t, discovery, `tasmota/discovery/AABBCC/config {"hn":"plug"}`)
	if err := b.Publish("tasmota/tele/plug/STATE", []byte(`{"Uptime":"1T00:00:00"}`), false, 0); err != nil {
		t.Fatal(err)
	}
	receive(t, state, `tasmota/tele/plug/STATE {"Uptime":"1T00:00:00"}`)
	select {
	case m := <-discovery:
		t.Fatalf("unexpected message for the discovery filter: %s", m)
	default:
	}

	if err := c.Publish(ctx, "test/metrics", []byte(`{"UP":3}`), 0, false); err != nil {
		t.Fatal(err)
	}
	receive(t, published, `{"UP":3}`)
	if err := c.Publish(ctx, "test/metrics", []byte(`{"UP":4}`), 1, false); err != nil {
		t.Fatal(err)
	}
	receive(t, published, `{"UP":4}`)

	c.Close(ctx)
	receive(t, status, PayloadOffline)
	if s := c.Status(); s != (Status{Status: StateDisconnected}) {
		t.Fatalf("status after close %+v", s)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(states) < 2 || states[0] != StateConnected || states[len(states)-1] != StateDisconnected {
		t.Fatalf("unexpected status changes %v", states)
	}
}

func TestReconnectRenewsSubscriptions(t *testing.T) {
	old := connectRetryDelay
	connectRetryDelay = 100 * time.Millisecond
	defer func() { connectRetryDelay = old }()

	addr := freeAddr(t)
	b := startBroker(t, addr)

	c := newClient(t, addr, nil)
	defer c.Close(context.Background())
	got := make(chan string, 16)
	if err := c.Subscribe(context.Background(), "a/+", 0, func(_ string, p []byte) { got <- string(p) }); err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "connect", c.Connected)

	b.Close()
	waitFor(t, "connection loss", func() bool { return !c.Connected() })
	if s := c.Status().Status; s != StateReconnecting && s != StateError {
		t.Fatalf("status after loss %q", s)
	}

	// A new broker on the same address has no session of the client
	b = startBroker(t, addr)
	defer b.Close()
	status := b.collect(t, lwtTopic, 1)
	waitFor(t, "reconnect", c.Connected)
	receive(t, status, PayloadOnline)

	if err := b.Publish("a/b", []byte("after reconnect"), false, 0); err != nil {
		t.Fatal(err)
	}
	receive(t, got, "after reconnect")
}

func TestStartWithoutBroker(t *testing.T) {
	old := connectRetryDelay
	connectRetryDelay = 100 * time.Millisecond
	defer func() { connectRetryDelay = old }()

	c := newClient(t, freeAddr(t), nil)
	if err := c.Start(); err != nil {
		t.Fatalf("Start must not wait for the broker: %v", err)
	}
	waitFor(t, "connect error", func() bool { return c.Status().Status == StateError })
	wctx, wcancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer wcancel()
	if c.WaitConnected(wctx) {
		t.Fatal("WaitConnected must time out without broker")
	}
	if s := c.Status(); s.Connected || s.Error == "" {
		t.Fatalf("status %+v", s)
	}
	if err := c.Start(); err == nil {
		t.Fatal("a second Start must fail")
	}
	c.Close(context.Background())
	if s := c.Status(); s != (Status{Status: StateDisconnected}) {
		t.Fatalf("status after close %+v", s)
	}
}

func TestHandlerPanicDoesNotStopDelivery(t *testing.T) {
	b := startBroker(t, freeAddr(t))
	defer b.Close()
	c := newClient(t, b.addr, nil)
	defer c.Close(context.Background())

	got := make(chan string, 4)
	_ = c.Subscribe(context.Background(), "p/#", 0, func(topic string, _ []byte) {
		if topic == "p/panic" {
			panic("boom")
		}
		got <- topic
	})
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "connect", c.Connected)
	_ = b.Publish("p/panic", nil, false, 0)
	_ = b.Publish("p/ok", nil, false, 0)
	receive(t, got, "p/ok")
}

// A handler of a retained message may subscribe while the client is still
// connecting (the Tasmota monitor does so on discovery messages). That
// subscription must reach the broker too.
func TestSubscribeFromRetainedHandlerWhileConnecting(t *testing.T) {
	b := startBroker(t, freeAddr(t))
	defer b.Close()
	if err := b.Publish("disc/x", []byte("state/x"), true, 0); err != nil {
		t.Fatal(err)
	}

	c := newClient(t, b.addr, nil)
	defer c.Close(context.Background())
	got := make(chan string, 16)
	subscribed := make(chan struct{})
	if err := c.Subscribe(context.Background(), "disc/+", 0, func(_ string, p []byte) {
		if err := c.Subscribe(context.Background(), string(p), 0, func(_ string, p []byte) { got <- string(p) }); err != nil {
			t.Error(err)
		}
		close(subscribed)
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "connect", c.Connected)
	<-subscribed
	// The broker needs a moment for a subscription sent after the connect.
	waitFor(t, "subscription", func() bool {
		_ = b.Publish("state/x", []byte("hello"), false, 0)
		select {
		case p := <-got:
			return p == "hello"
		case <-time.After(100 * time.Millisecond):
			return false
		}
	})
}
