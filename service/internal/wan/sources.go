// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package wan

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Limits of the lookups.
const (
	requestTimeout = 10 * time.Second
	maxBodyBytes   = 1 << 10
	// nsCacheTTL is how long the discovered authoritative name servers are
	// reused.
	nsCacheTTL = time.Hour
)

// PublicIPFetcher asks an external service (api.ipify.org) for the public
// IPv4 address, independent of the pfSense WAN address. It only uses IPv4,
// so a dual-stack host cannot answer with its IPv6 address.
type PublicIPFetcher struct {
	URL    string
	Client *http.Client
}

// NewPublicIPFetcher returns a fetcher for url.
func NewPublicIPFetcher(url string) *PublicIPFetcher {
	dialer := &net.Dialer{Timeout: requestTimeout}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		return dialer.DialContext(ctx, "tcp4", addr)
	}
	return &PublicIPFetcher{URL: url, Client: &http.Client{Transport: transport, Timeout: requestTimeout}}
}

// PublicIPv4 returns the address the service sees.
func (f *PublicIPFetcher) PublicIPv4(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return "", fmt.Errorf("public IP request: %w", err)
	}
	req.Header.Set("User-Agent", "uptime-kuma-topstatus")
	resp, err := f.Client.Do(req)
	if err != nil {
		return "", fmt.Errorf("public IP request failed: %s", errorText(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return "", fmt.Errorf("public IP request failed: %s", errorText(err))
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("public IP service returned HTTP %d", resp.StatusCode)
	}
	ip := net.ParseIP(strings.TrimSpace(string(body)))
	if ip == nil || ip.To4() == nil {
		return "", errors.New("public IP service returned no IPv4 address")
	}
	return ip.To4().String(), nil
}

// DNSLookup resolves the A record of the Dynamic DNS hostname. Without a
// configured server it asks the authoritative name servers of the
// hostname's zone directly (for DuckDNS ns*.duckdns.org), so the measured
// synchronization time is that of the provider and not of a resolver
// cache.
type DNSLookup struct {
	Hostname string
	// Server is host or host:port; empty means authoritative.
	Server string
	// LookupNS finds the name servers of a zone (system resolver).
	LookupNS func(ctx context.Context, name string) ([]*net.NS, error)
	Now      func() time.Time

	mu        sync.Mutex
	ns        []string
	nsExpires time.Time
}

// NewDNSLookup returns the lookup of hostname.
func NewDNSLookup(hostname, server string) *DNSLookup {
	return &DNSLookup{
		Hostname: hostname,
		Server:   server,
		LookupNS: net.DefaultResolver.LookupNS,
		Now:      time.Now,
	}
}

// DNSResult is the answer of a lookup.
type DNSResult struct {
	Addresses []string // sorted IPv4 addresses of the A record
	Server    string   // the name server that answered
}

// LookupIPv4 returns the IPv4 addresses of the hostname.
func (d *DNSLookup) LookupIPv4(ctx context.Context) (DNSResult, error) {
	servers, err := d.servers(ctx)
	if err != nil {
		return DNSResult{}, err
	}
	var lastErr error
	for _, server := range servers {
		addrs, err := lookupAt(ctx, server, d.Hostname)
		if err == nil {
			return DNSResult{Addresses: addrs, Server: server}, nil
		}
		lastErr = err
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			// An authoritative "no such host" is an answer: do not ask
			// the next server.
			break
		}
		if ctx.Err() != nil {
			break
		}
	}
	return DNSResult{}, fmt.Errorf("DNS lookup of %s failed: %s", d.Hostname, errorText(lastErr))
}

// servers returns the name servers to ask, as host:port.
func (d *DNSLookup) servers(ctx context.Context) ([]string, error) {
	if d.Server != "" {
		return []string{withPort(d.Server)}, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.ns) > 0 && d.Now().Before(d.nsExpires) {
		return d.ns, nil
	}
	labels := strings.Split(strings.TrimSuffix(d.Hostname, "."), ".")
	for i := 0; i < len(labels)-1; i++ {
		zone := strings.Join(labels[i:], ".")
		records, err := d.LookupNS(ctx, zone)
		if err != nil || len(records) == 0 {
			continue
		}
		ns := make([]string, 0, len(records))
		for _, r := range records {
			ns = append(ns, withPort(strings.TrimSuffix(r.Host, ".")))
		}
		sort.Strings(ns)
		d.ns, d.nsExpires = ns, d.Now().Add(nsCacheTTL)
		return ns, nil
	}
	if len(d.ns) > 0 {
		// Keep the expired list rather than fail while the system resolver
		// is down.
		return d.ns, nil
	}
	return nil, fmt.Errorf("no authoritative name server found for %s", d.Hostname)
}

func withPort(server string) string {
	if _, _, err := net.SplitHostPort(server); err == nil {
		return server
	}
	return net.JoinHostPort(strings.Trim(server, "[]"), "53")
}

// lookupAt asks one name server for the A record of host.
func lookupAt(ctx context.Context, server, host string) ([]string, error) {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, server)
		},
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	// The trailing dot keeps the search domains of resolv.conf out.
	ips, err := r.LookupIP(ctx, "ip4", strings.TrimSuffix(host, ".")+".")
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var out []string
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil && !seen[v4.String()] {
			seen[v4.String()] = true
			out = append(out, v4.String())
		}
	}
	if len(out) == 0 {
		return nil, &net.DNSError{Err: "no A record", Name: host, IsNotFound: true}
	}
	sort.Strings(out)
	return out, nil
}

// errorText shortens an error for the dashboard: timeouts and DNS errors
// get a fixed wording, others their message.
func errorText(err error) string {
	if err == nil {
		return "unknown error"
	}
	var netErr net.Error
	var dnsErr *net.DNSError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.As(err, &dnsErr) && dnsErr.IsNotFound:
		return "no such host"
	case errors.As(err, &dnsErr):
		return dnsErr.Err
	}
	return err.Error()
}
