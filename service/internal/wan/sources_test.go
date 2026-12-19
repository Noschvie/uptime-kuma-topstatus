// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package wan

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestPublicIPFetcher(t *testing.T) {
	body := "203.0.113.10\n"
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	defer srv.Close()
	f := NewPublicIPFetcher(srv.URL)

	if ip, err := f.PublicIPv4(context.Background()); err != nil || ip != "203.0.113.10" {
		t.Fatalf("got %q, %v", ip, err)
	}
	body = "2001:db8::1"
	if _, err := f.PublicIPv4(context.Background()); err == nil || !strings.Contains(err.Error(), "no IPv4") {
		t.Fatalf("expected an error for IPv6, got %v", err)
	}
	status = http.StatusServiceUnavailable
	if _, err := f.PublicIPv4(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("expected HTTP 503, got %v", err)
	}
}

// dnsServer answers A queries over UDP with the given records; an unknown
// name gets NXDOMAIN.
func dnsServer(t *testing.T, records map[string][]string) (string, *atomic.Int32) {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	var queries atomic.Int32
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			var p dnsmessage.Parser
			hdr, err := p.Start(buf[:n])
			if err != nil {
				continue
			}
			q, err := p.Question()
			if err != nil {
				continue
			}
			queries.Add(1)
			name := strings.TrimSuffix(q.Name.String(), ".")
			ips, ok := records[name]
			rcode := dnsmessage.RCodeSuccess
			if !ok {
				rcode = dnsmessage.RCodeNameError
			}
			b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: hdr.ID, Response: true, Authoritative: true, RCode: rcode})
			b.EnableCompression()
			b.StartQuestions()
			b.Question(q)
			b.StartAnswers()
			if q.Type == dnsmessage.TypeA {
				for _, ip := range ips {
					var a [4]byte
					copy(a[:], net.ParseIP(ip).To4())
					b.AResource(dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET, TTL: 60}, dnsmessage.AResource{A: a})
				}
			}
			msg, _ := b.Finish()
			conn.WriteTo(msg, addr)
		}
	}()
	return conn.LocalAddr().String(), &queries
}

func TestDNSLookupConfiguredServer(t *testing.T) {
	addr, _ := dnsServer(t, map[string][]string{"home.duckdns.org": {"198.51.100.7", "203.0.113.10"}})
	d := NewDNSLookup("home.duckdns.org", addr)
	res, err := d.LookupIPv4(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Addresses, ",") != "198.51.100.7,203.0.113.10" || res.Server != addr {
		t.Fatalf("unexpected result: %+v", res)
	}

	d = NewDNSLookup("missing.duckdns.org", addr)
	if _, err := d.LookupIPv4(context.Background()); err == nil || !strings.Contains(err.Error(), "no such host") {
		t.Fatalf("expected no such host, got %v", err)
	}
}

func TestDNSLookupAuthoritative(t *testing.T) {
	addr, queries := dnsServer(t, map[string][]string{"home.duckdns.org": {"198.51.100.7"}})
	host, _, _ := net.SplitHostPort(addr)
	var asked []string
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	d := &DNSLookup{
		Hostname: "home.duckdns.org",
		LookupNS: func(_ context.Context, zone string) ([]*net.NS, error) {
			asked = append(asked, zone)
			if zone == "duckdns.org" {
				return []*net.NS{{Host: host + "."}}, nil
			}
			return nil, &net.DNSError{Err: "no such host", Name: zone, IsNotFound: true}
		},
		Now: func() time.Time { return now },
	}
	// Discovery walks up to the zone with NS records and adds port 53.
	servers, err := d.servers(context.Background())
	if err != nil || len(servers) != 1 || servers[0] != net.JoinHostPort(host, "53") {
		t.Fatalf("servers: %v, %v", servers, err)
	}
	if strings.Join(asked, ",") != "home.duckdns.org,duckdns.org" {
		t.Fatalf("zones asked: %v", asked)
	}
	// Cached within the TTL.
	d.servers(context.Background())
	if len(asked) != 2 {
		t.Fatalf("NS lookup not cached: %v", asked)
	}
	// After the TTL a failing discovery keeps the old list.
	now = now.Add(2 * time.Hour)
	d.LookupNS = func(context.Context, string) ([]*net.NS, error) { return nil, errors.New("down") }
	if servers, err := d.servers(context.Background()); err != nil || len(servers) != 1 {
		t.Fatalf("expected the old list: %v %v", servers, err)
	}

	// The lookup asks the listed server (the fake one is not on port 53).
	d.ns = []string{addr}
	d.nsExpires = now.Add(time.Hour)
	res, err := d.LookupIPv4(context.Background())
	if err != nil || res.Addresses[0] != "198.51.100.7" || queries.Load() == 0 {
		t.Fatalf("lookup: %+v %v", res, err)
	}

	empty := &DNSLookup{Hostname: "home.duckdns.org", Now: time.Now,
		LookupNS: func(context.Context, string) ([]*net.NS, error) { return nil, errors.New("down") }}
	if _, err := empty.LookupIPv4(context.Background()); err == nil || !strings.Contains(err.Error(), "no authoritative") {
		t.Fatalf("expected no authoritative server, got %v", err)
	}
}

func TestWithPort(t *testing.T) {
	for in, want := range map[string]string{
		"ns1.duckdns.org": "ns1.duckdns.org:53", "1.1.1.1:5353": "1.1.1.1:5353", "2001:db8::1": "[2001:db8::1]:53",
	} {
		if got := withPort(in); got != want {
			t.Errorf("withPort(%q) = %q, want %q", in, got, want)
		}
	}
}
