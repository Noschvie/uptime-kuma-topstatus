// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package health

import "testing"

func TestStartingUntilReady(t *testing.T) {
	c := NewChecker("test")
	if r := c.Report(); r.Status != StatusStarting || r.Healthy() {
		t.Fatalf("expected starting, got %+v", r)
	}
	c.SetReady()
	if r := c.Report(); r.Status != StatusOK || !r.Healthy() || r.Version != "test" {
		t.Fatalf("expected ok, got %+v", r)
	}
}

func TestChecks(t *testing.T) {
	c := NewChecker("test")
	c.SetReady()
	mqttReady := false
	c.Register("mqtt", func() (bool, map[string]any) {
		return mqttReady, map[string]any{"mqttConnected": mqttReady}
	})
	c.Register("tasmota", func() (bool, map[string]any) { return true, nil })

	r := c.Report()
	if r.Healthy() || r.Services["mqtt"] != ServiceNotReady || r.Services["tasmota"] != ServiceReady ||
		r.Services["mqttConnected"] != false {
		t.Fatalf("unexpected report %+v", r)
	}

	mqttReady = true
	if r := c.Report(); !r.Healthy() || r.Services["mqtt"] != ServiceReady {
		t.Fatalf("unexpected report %+v", r)
	}

	// Registering again replaces the check
	c.Register("tasmota", func() (bool, map[string]any) { return false, nil })
	if r := c.Report(); r.Healthy() || len(c.checks) != 2 {
		t.Fatalf("unexpected report %+v", r)
	}
}
