// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package uptimekuma

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

type fakeMQTT struct {
	mu        sync.Mutex
	connected bool
	fail      error
	messages  []string
	topics    []string
}

func (f *fakeMQTT) Connected() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.connected
}

func (f *fakeMQTT) Publish(_ context.Context, topic string, payload []byte, qos byte, retain bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	if qos != 0 || retain {
		panic("unexpected qos or retain")
	}
	f.topics = append(f.topics, topic)
	f.messages = append(f.messages, string(payload))
	return nil
}

func (f *fakeMQTT) published() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.messages...)
}

// kuma serves sample with basic auth user:secret; body overrides it.
func kuma(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "user" || pass != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newPoller(t *testing.T, url string, mqtt Publisher, onUpdate func(Metrics)) *Poller {
	t.Helper()
	logger, err := logging.NewLogger()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 15, 10, 11, 12, 0, time.UTC)
	return New(Options{
		Config:   config.UptimeKumaConfig{URL: url, Username: "user", Password: "secret", PollInterval: 10 * time.Millisecond},
		Topic:    "neunzehn/UptimeKumaTopstatus/metrics",
		MQTT:     mqtt,
		Logger:   logger,
		OnUpdate: onUpdate,
		Now:      func() time.Time { return now },
	})
}

func TestPollPublishes(t *testing.T) {
	srv := kuma(t, http.StatusOK, sample)
	mqtt := &fakeMQTT{connected: true}
	var updates []Metrics
	p := newPoller(t, srv.URL, mqtt, func(m Metrics) { updates = append(updates, m) })

	if _, ok := p.Latest(); ok {
		t.Fatal("no result before the first poll")
	}
	if err := p.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}

	want := `{"Timestamp":"10:11:12","UP":2,"DOWN":1,"MAINTENANCE":1,"PENDING":1}`
	if got := mqtt.published(); len(got) != 1 || got[0] != want || mqtt.topics[0] != "neunzehn/UptimeKumaTopstatus/metrics" {
		t.Fatalf("published %v to %v", got, mqtt.topics)
	}
	latest, ok := p.Latest()
	if !ok || latest != (Metrics{Timestamp: "10:11:12", UP: 2, DOWN: 1, MAINTENANCE: 1, PENDING: 1}) {
		t.Fatalf("latest %+v", latest)
	}
	if len(updates) != 1 || updates[0] != latest {
		t.Fatalf("updates %+v", updates)
	}
	history := p.History()
	if len(history) != 1 || history[0].Metrics != latest || history[0].FullTimestamp != "2026-12-15T10:11:12Z" {
		t.Fatalf("history %+v", history)
	}
	if last, errText := p.State(); last.IsZero() || errText != "" {
		t.Fatalf("state %v %q", last, errText)
	}
}

func TestPollWithoutMQTTKeepsResult(t *testing.T) {
	srv := kuma(t, http.StatusOK, sample)
	mqtt := &fakeMQTT{connected: false}
	p := newPoller(t, srv.URL, mqtt, nil)
	if err := p.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(mqtt.published()) != 0 {
		t.Fatal("nothing must be published without connection")
	}
	if _, ok := p.Latest(); !ok {
		t.Fatal("the result must be kept for the dashboard")
	}

	mqtt.mu.Lock()
	mqtt.connected, mqtt.fail = true, errors.New("broker gone")
	mqtt.mu.Unlock()
	if err := p.Poll(context.Background()); err == nil {
		t.Fatal("a failed publish must be reported")
	}
	if len(p.History()) != 2 {
		t.Fatal("the result must be kept also when publishing fails")
	}
}

func TestPollErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		url    string
	}{
		{"wrong credentials", 0, "", ""},
		{"server error", http.StatusInternalServerError, sample, ""},
		{"login page", http.StatusOK, "<html>Login</html>", ""},
		{"unreachable", 0, "", "http://127.0.0.1:1/metrics"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url := tt.url
			var p *Poller
			mqtt := &fakeMQTT{connected: true}
			if url == "" {
				srv := kuma(t, tt.status, tt.body)
				url = srv.URL
			}
			p = newPoller(t, url, mqtt, nil)
			if tt.status == 0 && tt.url == "" {
				p.o.Config.Password = "wrong"
			}
			if err := p.Poll(context.Background()); err == nil {
				t.Fatal("expected an error")
			}
			if _, ok := p.Latest(); ok || len(mqtt.published()) != 0 {
				t.Fatal("a failed poll must not change the result or publish")
			}
			if _, errText := p.State(); errText == "" {
				t.Fatal("the error must be kept")
			}
		})
	}
}

func TestHistoryIsLimited(t *testing.T) {
	srv := kuma(t, http.StatusOK, sample)
	p := newPoller(t, srv.URL, &fakeMQTT{connected: true}, nil)
	for i := 0; i < MaxHistory+5; i++ {
		if err := p.Poll(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(p.History()); n != MaxHistory {
		t.Fatalf("history has %d entries", n)
	}
}

func TestRunPollsUntilCancelled(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Write([]byte(sample))
	}))
	defer srv.Close()
	p := newPoller(t, srv.URL, &fakeMQTT{connected: true}, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()

	deadline := time.Now().Add(5 * time.Second)
	for requests.Load() < 3 {
		if time.Now().After(deadline) {
			t.Fatal("Run did not poll repeatedly")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}
