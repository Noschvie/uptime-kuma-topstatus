// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package uptimekuma

import (
	"bufio"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
)

// Monitor states of the monitor_status metric of Uptime Kuma.
const (
	StatusDown        = 0
	StatusUp          = 1
	StatusPending     = 2
	StatusMaintenance = 3
)

const statusMetric = "monitor_status"

// ErrNoMonitors is returned when a response has no monitor_status sample,
// e.g. a login page instead of the metrics.
var ErrNoMonitors = errors.New("no monitor_status samples in the Uptime Kuma response")

// Counts are the number of monitors per state.
type Counts struct {
	Up, Down, Maintenance, Pending int
	// Unknown counts samples with another value (not published).
	Unknown int
}

// ParseCounts counts the monitor_status samples of a Prometheus text
// exposition. Each sample is parsed (name, labels with quoted values,
// value, optional timestamp); the Node.js implementation only looked at the
// last character of the line.
func ParseCounts(r io.Reader) (Counts, error) {
	var c Counts
	samples := 0
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		name, value, ok := parseSample(scanner.Text())
		if !ok || name != statusMetric {
			continue
		}
		samples++
		switch value {
		case StatusDown:
			c.Down++
		case StatusUp:
			c.Up++
		case StatusPending:
			c.Pending++
		case StatusMaintenance:
			c.Maintenance++
		default:
			c.Unknown++
		}
	}
	if err := scanner.Err(); err != nil {
		return Counts{}, err
	}
	if samples == 0 {
		return Counts{}, ErrNoMonitors
	}
	return c, nil
}

// parseSample parses one line "name{label="value",...} value [timestamp]".
// Comments, empty and malformed lines return ok == false. A value that is
// not a whole number returns -1.
func parseSample(line string) (name string, value int, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' {
		return "", 0, false
	}

	i := 0
	for i < len(line) && line[i] != '{' && line[i] != ' ' && line[i] != '\t' {
		i++
	}
	name = line[:i]
	if name == "" {
		return "", 0, false
	}
	rest := line[i:]

	if strings.HasPrefix(rest, "{") {
		end, ok := labelsEnd(rest)
		if !ok {
			return "", 0, false
		}
		rest = rest[end+1:]
	}

	fields := strings.Fields(rest)
	if len(fields) < 1 || len(fields) > 2 {
		return "", 0, false
	}
	f, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return "", 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
		return name, -1, true
	}
	return name, int(f), true
}

// labelsEnd returns the index of the "}" closing the label set that starts
// at s[0] == '{', honouring quoted values with escapes.
func labelsEnd(s string) (int, bool) {
	inQuotes := false
	for i := 1; i < len(s); i++ {
		switch c := s[i]; {
		case inQuotes && c == '\\':
			i++ // skip the escaped character
		case c == '"':
			inQuotes = !inQuotes
		case !inQuotes && c == '}':
			return i, true
		}
	}
	return 0, false
}
