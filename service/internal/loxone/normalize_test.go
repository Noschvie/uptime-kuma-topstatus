// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package loxone

import (
	"strings"
	"testing"
)

func TestLoxoneValueChecksCapitalCode(t *testing.T) {
	if _, err := loxoneValue(map[string]any{"LL": map[string]any{"Code": "404", "value": "x"}}); !unsupportedEndpoint(err) {
		t.Fatalf("Code 404 not reported as unsupported endpoint: %v", err)
	}
	value, err := loxoneValue(map[string]any{"LL": map[string]any{"Code": "200", "value": "15.3.2"}})
	if err != nil || value != "15.3.2" {
		t.Fatalf("value = %v, %v", value, err)
	}
}

func TestNumberValueWithUnit(t *testing.T) {
	for in, want := range map[string]float64{"12%": 12, "48.5°C": 48.5, " 37336kB": 37336, "7": 7} {
		got := numberValue(in)
		if got == nil || *got != want {
			t.Errorf("numberValue(%q) = %v, want %v", in, got, want)
		}
	}
	if numberValue("n/a") != nil {
		t.Error("numberValue(n/a) should be nil")
	}
}

func TestNormalizeHeapFormats(t *testing.T) {
	used, total := normalizeHeap("37336/65536kB")
	if used == nil || total == nil || *used != 37336 || *total != 65536 {
		t.Fatalf("used/total: %v %v", used, total)
	}
	used, total = normalizeHeap("37336kB")
	if used == nil || *used != 37336 || total != nil {
		t.Fatalf("single value: %v %v", used, total)
	}
}

func TestDecodeStructureTopLevelMessageCenterAndRooms(t *testing.T) {
	const id = "1a2b3c4d-0123-4567-ffff504f94000000"
	info, err := decodeStructure(strings.NewReader(`{
		"lastModified": "2026-12-12 10:20:30",
		"msInfo": {"msName": "Werkstatt", "serialNr": "504F94000000", "miniserverType": 2, "location": "Wien", "projectName": "Werkstatt"},
		"rooms": {"0f00-room": {"name": "Bad", "uuid": "0f00-room"}},
		"messageCenter": {"` + id + `": {"name": "Systemstatus", "uuidAction": "` + id + `", "states": {"changed": "x"}}},
		"controls": {}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if info.MessageCenterID != id || info.Rooms["0f00-room"] != "Bad" ||
		info.Identity.Model == nil || *info.Identity.Model != "Miniserver Gen 2" ||
		info.Identity.Location == nil || *info.Identity.Location != "Wien" {
		t.Fatalf("unexpected structure info: %+v", info)
	}
}

func TestNormalizeMessagesSkipsHistoricAndResolvesRoom(t *testing.T) {
	messages, err := normalizeMessages(map[string]any{"entries": []any{
		map[string]any{"entryUuid": "1", "severity": 2.0, "title": "Batterie schwach", "affectedName": "Fensterkontakt",
			"roomUuid": "0f00-room", "timestamps": []any{1765786200.0}, "isHistoric": false},
		map[string]any{"entryUuid": "2", "severity": 3.0, "title": "Behoben", "isHistoric": true},
		map[string]any{"entryUuid": "3", "severity": 1.0},
	}}, map[string]string{"0f00-room": "Bad"})
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0].Severity != 2 || messages[0].Device == nil || *messages[0].Device != "Fensterkontakt" ||
		messages[0].Room == nil || *messages[0].Room != "Bad" || messages[0].Since == nil || *messages[0].Since != "2025-12-15T08:10:00Z" {
		t.Fatalf("unexpected messages: %+v", messages)
	}
}
