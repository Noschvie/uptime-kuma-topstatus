// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package pfsense

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
)

// InterfacesPath lists the interfaces with their addresses (model
// InterfaceStats of the REST API package: name "wan", descr "WAN", hwif
// "igb0", ipaddr, ...).
const InterfacesPath = "/api/v2/status/interfaces"

// InterfaceIPv4 returns the IPv4 address of an interface, read through the
// REST API (read-only). iface matches the internal name ("wan"), the
// description ("WAN") or the hardware interface ("igb0"), ignoring case.
// The error is the user-facing message of a failure; the API key never
// appears in it.
func (c *Collector) InterfaceIPv4(ctx context.Context, iface string) (string, error) {
	if !c.cfg.Enabled {
		return "", errors.New(disabledMessage)
	}
	if msg := c.configProblem(); msg != "" {
		return "", errors.New(msg)
	}
	body, details, err := c.get(ctx, InterfacesPath)
	if err != nil {
		msg := failureMessage(err)
		c.logger.Debug("pfSense interface request failed", "id", c.cfg.ID, "message", msg, "details", details)
		return "", errors.New(msg)
	}
	ip, err := interfaceIPv4(body, iface)
	if err != nil {
		return "", err
	}
	return ip, nil
}

func interfaceIPv4(body any, iface string) (string, error) {
	obj, ok := body.(map[string]any)
	if !ok {
		return "", errors.New("pfSense API returned an invalid response: Invalid pfSense API response")
	}
	list, ok := obj["data"].([]any)
	if !ok {
		return "", errors.New("pfSense API returned an invalid response: interface list missing")
	}
	want := strings.TrimSpace(iface)
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if !matchesInterface(entry, want) {
			continue
		}
		raw, _ := entry["ipaddr"].(string)
		ip := net.ParseIP(strings.TrimSpace(raw))
		if ip == nil || ip.To4() == nil {
			return "", fmt.Errorf("pfSense interface %q has no IPv4 address", want)
		}
		return ip.To4().String(), nil
	}
	return "", fmt.Errorf("pfSense interface %q not found", want)
}

func matchesInterface(entry map[string]any, want string) bool {
	for _, key := range []string{"name", "descr", "hwif"} {
		if v, ok := entry[key].(string); ok && v != "" && strings.EqualFold(v, want) {
			return true
		}
	}
	return false
}

// Collector returns the collector of an instance, or nil.
func (m *Monitor) Collector(id string) *Collector {
	for _, c := range m.collectors {
		if c.cfg.ID == id {
			return c
		}
	}
	return nil
}
