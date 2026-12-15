// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package viewer

import (
	"math"
	"strconv"

	"github.com/noschvie/uptime-kuma-topstatus/internal/uptimekuma"
)

// layoutData is what every page needs.
type layoutData struct {
	Version string
	Active  string // tab: "uptime", "pfsense", "tasmota", "wan"
	MQTT    mqttView
	asset   func(name string) string
}

// mqttView is the MQTT badge in the header.
type mqttView struct {
	Connected bool
	Status    string
}

// uptimeView is the Uptime Kuma tab.
type uptimeView struct {
	HasData    bool
	Metrics    uptimekuma.Metrics
	LastUpdate string // local time of the last successful poll
	LastError  string // error of the last poll, if it failed
}

// statusCard is one of the four cards UP, DOWN, MAINTENANCE, PENDING.
type statusCard struct {
	Kind  string // up, down, maintenance, pending: CSS class and icon
	Label string
	Value int
	Total int
}

func (v uptimeView) Total() int {
	m := v.Metrics
	return m.UP + m.DOWN + m.MAINTENANCE + m.PENDING
}

// UptimePercent is the share of UP monitors, as the React dashboard showed
// it: one decimal, without a trailing ".0" (100, 87.5).
func (v uptimeView) UptimePercent() string {
	return trimmedPercent(v.Metrics.UP, v.Total())
}

func (v uptimeView) Cards() []statusCard {
	m, total := v.Metrics, v.Total()
	return []statusCard{
		{Kind: "up", Label: "Services UP", Value: m.UP, Total: total},
		{Kind: "down", Label: "Services DOWN", Value: m.DOWN, Total: total},
		{Kind: "maintenance", Label: "Maintenance", Value: m.MAINTENANCE, Total: total},
		{Kind: "pending", Label: "Pending", Value: m.PENDING, Total: total},
	}
}

// Percent is the card's share with one decimal (12.5, 0.0), as in React.
func (c statusCard) Percent() string {
	if c.Total == 0 {
		return "0"
	}
	return strconv.FormatFloat(round1(c.Value, c.Total), 'f', 1, 64)
}

func trimmedPercent(n, total int) string {
	if total == 0 {
		return "0"
	}
	return strconv.FormatFloat(round1(n, total), 'f', -1, 64)
}

func round1(n, total int) float64 {
	return math.Round(float64(n)*1000/float64(total)) / 10
}
