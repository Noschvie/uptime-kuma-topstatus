// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package loxone

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	messageCenterIDPattern = regexp.MustCompile(`^[A-Fa-f0-9-]{16,64}$`)
	// leadingNumberPattern is a number at the start of a value, before an
	// optional unit.
	leadingNumberPattern = regexp.MustCompile(`^[-+]?(\d+(\.\d*)?|\.\d+)([eE][-+]?\d+)?`)
	// heapPattern is "used/total" with an optional unit, e.g. "37336/65536kB".
	heapPattern = regexp.MustCompile(`^\s*(\d+(?:\.\d+)?)\s*(?:[kKmM]?[bB])?\s*/\s*(\d+(?:\.\d+)?)`)
)

type apiError struct {
	status int
	err    error
}

func (e *apiError) Error() string {
	if e.err != nil {
		return e.err.Error()
	}
	return fmt.Sprintf("HTTP %d", e.status)
}

func (e *apiError) Unwrap() error { return e.err }

func loxoneValue(body any) (any, error) {
	root, ok := body.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("invalid Loxone response")
	}
	ll, ok := root["LL"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("invalid Loxone response envelope")
	}
	// The Miniserver writes "Code"; accept "code" as well.
	for _, key := range []string{"Code", "code"} {
		if code, exists := ll[key]; exists && !successfulCode(code) {
			status, _ := integerValue(code)
			return nil, &apiError{status: status, err: fmt.Errorf("Loxone endpoint returned code %v", code)}
		}
	}
	value := ll["value"]
	if raw, ok := value.(string); ok {
		var decoded any
		if json.Unmarshal([]byte(raw), &decoded) == nil {
			return decoded, nil
		}
	}
	return value, nil
}

func integerValue(value any) (int, bool) {
	n := numberValue(value)
	if n == nil || *n != math.Trunc(*n) || *n < 0 || *n > math.MaxInt {
		return 0, false
	}
	return int(*n), true
}

func successfulCode(value any) bool {
	n, ok := integerValue(value)
	return ok && n == 200
}

func numberValue(value any) *float64 {
	var n float64
	switch v := value.(type) {
	case json.Number:
		var err error
		n, err = v.Float64()
		if err != nil {
			return nil
		}
	case float64:
		n = v
	case int:
		n = float64(v)
	case string:
		// The Miniserver may append a unit: "12%", "48.0°C", "37336kB".
		match := leadingNumberPattern.FindString(strings.TrimSpace(v))
		if match == "" {
			return nil
		}
		var err error
		n, err = strconv.ParseFloat(match, 64)
		if err != nil {
			return nil
		}
	default:
		return nil
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return nil
	}
	return &n
}

func objectValue(value any) map[string]any {
	if object, ok := value.(map[string]any); ok {
		return object
	}
	return nil
}

func firstNumber(object map[string]any, names ...string) *float64 {
	for _, name := range names {
		if value, ok := object[name]; ok {
			if n := numberValue(value); n != nil {
				return n
			}
		}
	}
	return nil
}

// normalizeHeap reads the heap value. The format is not documented: it is
// accepted as "used/total" (optionally with a unit), as an object with used
// and total, or as a single number (used only, no percentage).
func normalizeHeap(value any) (*float64, *float64) {
	if text, ok := value.(string); ok {
		if m := heapPattern.FindStringSubmatch(text); m != nil {
			used, err1 := strconv.ParseFloat(m[1], 64)
			total, err2 := strconv.ParseFloat(m[2], 64)
			if err1 == nil && err2 == nil {
				return &used, &total
			}
		}
		return numberValue(text), nil
	}
	object := objectValue(value)
	if object == nil {
		return numberValue(value), nil
	}
	used := firstNumber(object, "used", "usedKB", "heapUsed", "heapUsedKB")
	total := firstNumber(object, "total", "totalKB", "heapTotal", "heapTotalKB")
	return used, total
}

// normalizeMessages returns the open entries of the Message Center
// (getEntries/2): {"entries": [{"entryUuid", "severity", "title", "desc",
// "affectedName", "roomUuid", "timestamps", "isHistoric", ...}]}. Historic
// entries are resolved and left out; an entry without title or severity is
// skipped instead of failing the whole list. rooms maps room UUIDs of
// LoxAPP3.json to their names.
func normalizeMessages(value any, rooms map[string]string) ([]Message, error) {
	if value == nil {
		return []Message{}, nil
	}
	var entries []any
	switch v := value.(type) {
	case []any:
		entries = v
	case map[string]any:
		found := false
		for _, key := range []string{"entries", "messages", "value"} {
			if raw, exists := v[key]; exists {
				if raw == nil {
					found = true
					break
				}
				list, ok := raw.([]any)
				if !ok {
					return nil, fmt.Errorf("invalid Message Center entry list")
				}
				entries = list
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("Message Center entry list missing")
		}
	default:
		return nil, fmt.Errorf("invalid Message Center response")
	}
	messages := make([]Message, 0, len(entries))
	for _, entry := range entries {
		object := objectValue(entry)
		if object == nil {
			continue
		}
		if historic, ok := object["isHistoric"].(bool); ok && historic {
			continue
		}
		if closed, ok := object["open"].(bool); ok && !closed {
			continue
		}
		if acknowledged, ok := object["acknowledged"].(bool); ok && acknowledged {
			continue
		}
		severity := firstNumber(object, "severity", "priority", "level")
		title := firstString(object, "title", "text", "message", "description")
		if severity == nil || *severity != math.Trunc(*severity) || title == "" {
			continue
		}
		message := Message{Severity: int(*severity), Title: title}
		message.Device = firstStringPointer(object, "affectedName", "device", "deviceName")
		message.Room = firstStringPointer(object, "roomName", "room")
		if message.Room == nil {
			if id := firstString(object, "roomUuid", "roomUUID"); id != "" && rooms[id] != "" {
				name := rooms[id]
				message.Room = &name
			}
		}
		message.Since = messageSince(object)
		messages = append(messages, message)
	}
	return messages, nil
}

// messageSince is the first occurrence of an entry: the first of
// "timestamps" (Unix seconds), else a "since", "timestamp" or "time" field.
func messageSince(object map[string]any) *string {
	if list, ok := object["timestamps"].([]any); ok && len(list) > 0 {
		if n := numberValue(list[0]); n != nil && *n > 0 {
			value := time.Unix(int64(*n), 0).UTC().Format(time.RFC3339)
			return &value
		}
	}
	if n := firstNumber(object, "timestamp", "time"); n != nil && *n > 1e9 {
		value := time.Unix(int64(*n), 0).UTC().Format(time.RFC3339)
		return &value
	}
	return firstStringPointer(object, "since", "timestamp", "time")
}

func firstString(object map[string]any, names ...string) string {
	for _, name := range names {
		if value, ok := object[name].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func firstStringPointer(object map[string]any, names ...string) *string {
	if value := firstString(object, names...); value != "" {
		return &value
	}
	return nil
}

// structureInfo is what the collector keeps of LoxAPP3.json.
type structureInfo struct {
	Identity        Identity
	MessageCenterID string
	Rooms           map[string]string // room UUID -> name
}

// miniserverTypes names msInfo.miniserverType (structure file 17.0).
var miniserverTypes = map[int]string{
	0: "Miniserver Gen 1",
	1: "Miniserver Go Gen 1",
	2: "Miniserver Gen 2",
	3: "Miniserver Go Gen 2",
	4: "Miniserver Compact",
}

func decodeIdentity(reader io.Reader) (Identity, string, error) {
	info, err := decodeStructure(reader)
	return info.Identity, info.MessageCenterID, err
}

// decodeStructure reads msInfo, the Message Center and the room names from
// LoxAPP3.json and skips everything else without keeping it.
func decodeStructure(reader io.Reader) (structureInfo, error) {
	decoder := json.NewDecoder(reader)
	first, err := decoder.Token()
	if err != nil || first != json.Delim('{') {
		return structureInfo{}, fmt.Errorf("invalid LoxAPP3.json")
	}
	var info map[string]json.RawMessage
	var messageCenterID, controlsMessageCenterID string
	rooms := map[string]string{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return structureInfo{}, fmt.Errorf("invalid LoxAPP3.json")
		}
		key, ok := token.(string)
		if !ok {
			return structureInfo{}, fmt.Errorf("invalid LoxAPP3.json")
		}
		switch key {
		case "msInfo":
			if err := decoder.Decode(&info); err != nil {
				return structureInfo{}, fmt.Errorf("invalid LoxAPP3.json msInfo")
			}
		case "messageCenter":
			// Since Miniserver 10.0 a top-level object keyed by the UUID of
			// the Message Center.
			var centers map[string]json.RawMessage
			if err := decoder.Decode(&centers); err != nil {
				return structureInfo{}, fmt.Errorf("invalid LoxAPP3.json messageCenter")
			}
			messageCenterID = firstMessageCenterID(centers)
		case "rooms":
			var list map[string]json.RawMessage
			if err := decoder.Decode(&list); err != nil {
				return structureInfo{}, fmt.Errorf("invalid LoxAPP3.json rooms")
			}
			for id, raw := range list {
				var room map[string]json.RawMessage
				if json.Unmarshal(raw, &room) == nil {
					if name := rawStringValue(room, "name"); name != "" {
						rooms[id] = name
					}
				}
			}
		case "controls":
			controlsMessageCenterID, err = decodeControls(decoder)
			if err != nil {
				return structureInfo{}, err
			}
		default:
			if err := skipJSONValue(decoder); err != nil {
				return structureInfo{}, fmt.Errorf("invalid LoxAPP3.json")
			}
		}
	}
	if _, err := decoder.Token(); err != nil {
		return structureInfo{}, fmt.Errorf("invalid LoxAPP3.json")
	}
	if messageCenterID == "" {
		messageCenterID = controlsMessageCenterID
	}
	model := rawString(info, "msType", "type", "deviceType")
	var msType int
	if raw, ok := info["miniserverType"]; ok && json.Unmarshal(raw, &msType) == nil {
		if name, known := miniserverTypes[msType]; known {
			model = &name
		}
	}
	identity := Identity{
		MiniserverName: rawString(info, "msName", "name"),
		SerialNumber:   rawString(info, "serialNr", "serialNumber"),
		Model:          model,
		ProjectName:    rawString(info, "projectName", "name"),
		Location:       rawString(info, "projectLocation", "location"),
		ProjectVersion: rawString(info, "projectVersion", "version"),
	}
	return structureInfo{Identity: identity, MessageCenterID: messageCenterID, Rooms: rooms}, nil
}

// firstMessageCenterID returns the UUID of the Message Center: its
// uuidAction, else its key.
func firstMessageCenterID(centers map[string]json.RawMessage) string {
	keys := make([]string, 0, len(centers))
	for key := range centers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		var center map[string]json.RawMessage
		if json.Unmarshal(centers[key], &center) == nil {
			if id := rawStringValue(center, "uuidAction"); messageCenterIDPattern.MatchString(id) {
				return id
			}
		}
		if messageCenterIDPattern.MatchString(key) {
			return key
		}
	}
	return ""
}

func decodeControls(decoder *json.Decoder) (string, error) {
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return "", fmt.Errorf("invalid LoxAPP3.json controls")
	}
	messageCenterID := ""
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return "", fmt.Errorf("invalid LoxAPP3.json controls")
		}
		id, ok := keyToken.(string)
		if !ok {
			return "", fmt.Errorf("invalid LoxAPP3.json controls")
		}
		var control map[string]json.RawMessage
		if err := decoder.Decode(&control); err != nil {
			return "", fmt.Errorf("invalid LoxAPP3.json control")
		}
		name := strings.ToLower(rawStringValue(control, "name", "type", "details"))
		if messageCenterID == "" && messageCenterIDPattern.MatchString(id) &&
			(strings.Contains(name, "messagecenter") || strings.Contains(name, "message center")) {
			messageCenterID = id
		}
	}
	if _, err := decoder.Token(); err != nil {
		return "", fmt.Errorf("invalid LoxAPP3.json controls")
	}
	return messageCenterID, nil
}

func skipJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		for decoder.More() {
			if _, err := decoder.Token(); err != nil {
				return err
			}
			if err := skipJSONValue(decoder); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	case '[':
		for decoder.More() {
			if err := skipJSONValue(decoder); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	default:
		return fmt.Errorf("unexpected JSON delimiter")
	}
}

func rawString(info map[string]json.RawMessage, names ...string) *string {
	if value := rawStringValue(info, names...); value != "" {
		return &value
	}
	return nil
}

func rawStringValue(info map[string]json.RawMessage, names ...string) string {
	for _, name := range names {
		raw, ok := info[name]
		if !ok {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) == nil && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
