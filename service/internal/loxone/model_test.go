// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package loxone

import "testing"

func TestBuildSitesAggregatesStatusAndOldestFirmware(t *testing.T) {
	location := "Wien"
	firmwareA, firmwareB, firmwareC := "15.3.2", "14.10.0", "14.7.9"
	contactA, contactB := "2026-12-17T09:00:00Z", "2026-12-17T10:00:00Z"
	sites := buildSites([]siteConfig{{ID: "home", Name: "Wohnhaus"}, {ID: "empty"}}, []Snapshot{
		{ID: "a", SiteID: "home", Name: "One", Status: StatusOnline, Severity: SeverityWarning,
			Identity: Identity{Location: &location, Firmware: &firmwareA}, LastSuccess: &contactA,
			Messages: []Message{{Title: "warning"}}},
		{ID: "b", SiteID: "home", Name: "Two", Status: StatusOnline, Severity: SeverityOK,
			Identity: Identity{Firmware: &firmwareB}, LastSuccess: &contactB},
		{ID: "c", SiteID: "home", Name: "Three", Status: StatusOnline, Severity: SeverityOK,
			Identity: Identity{Firmware: &firmwareC}},
	})
	if len(sites) != 2 || sites[0].ID != "home" || sites[0].Severity != SeverityWarning ||
		sites[0].OnlineCount != 3 || sites[0].MiniserverCount != 3 || sites[0].MessageCount != 1 ||
		sites[0].Location == nil || *sites[0].Location != location ||
		sites[0].Firmware == nil || *sites[0].Firmware != firmwareC ||
		sites[0].LastContact == nil || *sites[0].LastContact != contactB {
		t.Fatalf("unexpected site aggregate: %+v", sites)
	}
	if sites[1].Name != "empty" || sites[1].Severity != SeverityOK {
		t.Fatalf("unexpected empty site: %+v", sites[1])
	}
}

func TestIncompleteSiteIsWarningUntilMiniserverIsInError(t *testing.T) {
	sites := buildSites([]siteConfig{{ID: "home"}}, []Snapshot{
		{ID: "a", SiteID: "home", Status: StatusOnline, Severity: SeverityOK},
		{ID: "b", SiteID: "home", Status: StatusUnreachable, Severity: SeverityOK},
	})
	if len(sites) != 1 || sites[0].Severity != SeverityWarning || sites[0].OnlineCount != 1 || sites[0].MiniserverCount != 2 {
		t.Fatalf("site with an unreachable Miniserver should warn: %+v", sites)
	}
}

func TestDisabledMiniserverDoesNotChangeSite(t *testing.T) {
	sites := buildSites([]siteConfig{{ID: "home"}}, []Snapshot{
		{ID: "a", SiteID: "home", Status: StatusOnline, Severity: SeverityOK},
		{ID: "b", SiteID: "home", Status: StatusDisabled, Severity: SeverityInfo},
	})
	if len(sites) != 1 || sites[0].Severity != SeverityOK || sites[0].OnlineCount != 1 || sites[0].MiniserverCount != 1 {
		t.Fatalf("disabled Miniserver changed the site: %+v", sites)
	}
}
