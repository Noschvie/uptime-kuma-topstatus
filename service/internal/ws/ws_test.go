// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package ws

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

func newHub(initial func() []Message) *Hub {
	return NewHub(Options{Logger: logging.New(&bytes.Buffer{}, "info"), Initial: initial})
}

func dial(t *testing.T, url string, header http.Header) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http")+"/ws", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func waitClients(t *testing.T, h *Hub, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for h.Clients() != n {
		if time.Now().After(deadline) {
			t.Fatalf("%d clients, want %d", h.Clients(), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func read(t *testing.T, c *websocket.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	typ, b, err := c.Read(ctx)
	if err != nil || typ != websocket.MessageText {
		t.Fatalf("read: %v %v", typ, err)
	}
	return string(b)
}

func TestInitialStateThenBroadcast(t *testing.T) {
	h := newHub(func() []Message {
		return []Message{
			{TypeMQTTStatus, map[string]any{"connected": true, "status": "connected"}},
			{TypeMetricsHistory, map[string]any{"history": []int{}}},
		}
	})
	srv := httptest.NewServer(h)
	defer srv.Close()

	a := dial(t, srv.URL, nil)
	if m := read(t, a); m != `{"type":"mqtt_status","data":{"connected":true,"status":"connected"}}` {
		t.Fatalf("first message %s", m)
	}
	if m := read(t, a); m != `{"type":"metrics_history","data":{"history":[]}}` {
		t.Fatalf("second message %s", m)
	}
	b := dial(t, srv.URL, nil)
	read(t, b)
	read(t, b)
	waitClients(t, h, 2)

	h.Broadcast(TypeMetricsUpdate, map[string]int{"UP": 3})
	for _, c := range []*websocket.Conn{a, b} {
		if m := read(t, c); m != `{"type":"metrics_update","data":{"UP":3}}` {
			t.Errorf("broadcast %s", m)
		}
	}

	// Client messages are ignored (Socket.IO's request_mqtt_status)
	if err := a.Write(context.Background(), websocket.MessageText, []byte(`{"type":"request_mqtt_status"}`)); err != nil {
		t.Fatal(err)
	}
	h.Broadcast(TypePfsenseDevicesUpdate, map[string]any{"devices": []any{}})
	if m := read(t, a); !strings.Contains(m, `"pfsense_devices_update"`) {
		t.Fatalf("after client message %s", m)
	}

	_ = a.Close(websocket.StatusNormalClosure, "")
	waitClients(t, h, 1)
	go func() { // answers the close handshake of Close
		for {
			if _, _, err := b.Read(context.Background()); err != nil {
				return
			}
		}
	}()
	h.Close()
	waitClients(t, h, 0)

	// After Close new clients are rejected
	c := dial(t, srv.URL, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Fatalf("after Close: %v", err)
	}
}

func TestSlowClientIsDropped(t *testing.T) {
	old := queue
	queue = 2
	defer func() { queue = old }()
	h := newHub(nil)
	srv := httptest.NewServer(h)
	defer srv.Close()
	slow := dial(t, srv.URL, nil) // never reads
	waitClients(t, h, 1)

	big := strings.Repeat("x", 256<<10)
	deadline := time.Now().Add(10 * time.Second)
	for h.Clients() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("slow client not dropped")
		}
		h.Broadcast(TypeMetricsUpdate, big)
	}
	_ = slow.CloseNow()
	h.Close()
}

func TestCrossOriginRejected(t *testing.T) {
	h := newHub(nil)
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws",
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://evil.example"}}})
	if err == nil {
		t.Fatal("a page of another origin must not connect")
	}
	// Same origin is accepted
	same := dial(t, srv.URL, http.Header{"Origin": {srv.URL}})
	waitClients(t, h, 1)
	_ = same.CloseNow()
	h.Close()
}

func TestMessageJSON(t *testing.T) {
	b, _ := json.Marshal(Message{Type: TypeMetricsUpdate, Data: nil})
	if string(b) != `{"type":"metrics_update","data":null}` {
		t.Fatal(string(b))
	}
}
