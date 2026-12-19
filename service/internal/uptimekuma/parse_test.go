// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package uptimekuma

import (
	"errors"
	"strings"
	"testing"
)

// sample is shaped like the /metrics output of Uptime Kuma 2.
const sample = `# HELP monitor_cert_days_remaining The number of days remaining until the certificate expires
# TYPE monitor_cert_days_remaining gauge
monitor_cert_days_remaining{monitor_id="1",monitor_name="Web",monitor_type="http",monitor_url="https://example.com",monitor_hostname="null",monitor_port="null"} 81
# HELP monitor_status Monitor Status (1 = UP, 0= DOWN, 2= PENDING, 3= MAINTENANCE)
# TYPE monitor_status gauge
monitor_status{monitor_id="1",monitor_name="Web",monitor_type="http",monitor_url="https://example.com",monitor_hostname="null",monitor_port="null"} 1
monitor_status{monitor_id="2",monitor_name="Braces } and \"quotes\"",monitor_type="port",monitor_url="https://",monitor_hostname="10.0.0.1",monitor_port="22"} 1
monitor_status{monitor_id="3",monitor_name="NAS",monitor_type="ping",monitor_url="https://",monitor_hostname="nas",monitor_port="null"} 0
monitor_status{monitor_id="4",monitor_name="Backup",monitor_type="push",monitor_url="https://",monitor_hostname="null",monitor_port="null"} 2
monitor_status{monitor_id="5",monitor_name="Printer",monitor_type="ping",monitor_url="https://",monitor_hostname="printer",monitor_port="null"} 3 1765790000000
monitor_status{monitor_id="6",monitor_name="Odd",monitor_type="ping",monitor_url="https://",monitor_hostname="odd",monitor_port="null"} 7
monitor_status_total{monitor_id="1"} 0
monitor_response_time{monitor_id="1",monitor_name="Web"} 120
# monitor_status{monitor_id="9"} 0
`

func TestParseCounts(t *testing.T) {
	c, err := ParseCounts(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	want := Counts{Up: 2, Down: 1, Pending: 1, Maintenance: 1, Unknown: 1}
	if c != want {
		t.Fatalf("got %+v, want %+v", c, want)
	}
}

func TestParseCountsWithoutMonitors(t *testing.T) {
	for _, body := range []string{"", "<html><body>Login</body></html>", "# only comments\n", "monitor_response_time{} 5\n"} {
		if _, err := ParseCounts(strings.NewReader(body)); !errors.Is(err, ErrNoMonitors) {
			t.Errorf("%q: expected ErrNoMonitors, got %v", body, err)
		}
	}
}

func TestParseSample(t *testing.T) {
	tests := []struct {
		line  string
		name  string
		value int
		ok    bool
	}{
		{`monitor_status{a="b"} 1`, "monitor_status", 1, true},
		{`  monitor_status{a="b"}   0  `, "monitor_status", 0, true},
		{`monitor_status 3`, "monitor_status", 3, true},
		{`monitor_status{} 2 1700000000000`, "monitor_status", 2, true},
		{`monitor_status{a="x}y"} 1`, "monitor_status", 1, true},
		{`monitor_status{a="x\"}"} 0`, "monitor_status", 0, true},
		{`monitor_status{a="b"} 1.0`, "monitor_status", 1, true},
		{`monitor_status{a="b"} 1.5`, "monitor_status", -1, true},
		{`monitor_status{a="b"} NaN`, "monitor_status", -1, true},
		{`monitor_status{a="b"} +Inf`, "monitor_status", -1, true},
		{`monitor_status{a="b"}`, "", 0, false},
		{`monitor_status{a="b" 1`, "", 0, false},
		{`monitor_status{a="b"} x`, "", 0, false},
		{`monitor_status{a="b"} 1 2 3`, "", 0, false},
		{`# HELP monitor_status x`, "", 0, false},
		{``, "", 0, false},
	}
	for _, tt := range tests {
		name, value, ok := parseSample(tt.line)
		if ok != tt.ok || (ok && (name != tt.name || value != tt.value)) {
			t.Errorf("parseSample(%q) = %q, %d, %v; want %q, %d, %v", tt.line, name, value, ok, tt.name, tt.value, tt.ok)
		}
	}
}
