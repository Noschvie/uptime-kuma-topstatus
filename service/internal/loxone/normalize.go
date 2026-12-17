// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package loxone

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var messageCenterIDPattern = regexp.MustCompile(`^[A-Fa-f0-9-]{16,64}$`)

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
	if code, exists := ll["code"]; exists && !successfulCode(code) {
		status, _ := integerValue(code)
		return nil, &apiError{status: status, err: fmt.Errorf("Loxone endpoint returned code %v", code)}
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
		var err error
		n, err = strconv.ParseFloat(strings.TrimSpace(v), 64)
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

func normalizeHeap(value any) (*float64, *float64) {
	object := objectValue(value)
	if object == nil {
		return nil, nil
	}
	used := firstNumber(object, "used", "usedKB", "heapUsed", "heapUsedKB")
	total := firstNumber(object, "total", "totalKB", "heapTotal", "heapTotalKB")
	return used, total
}

func normalizeMessages(value any) ([]Message, error) {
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
			return nil, fmt.Errorf("invalid Message Center entry")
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
			return nil, fmt.Errorf("incomplete Message Center entry")
		}
		message := Message{Severity: int(*severity), Title: title}
		message.Device = firstStringPointer(object, "device", "deviceName")
		message.Room = firstStringPointer(object, "room", "roomName")
		message.Since = firstStringPointer(object, "since", "timestamp", "time")
		messages = append(messages, message)
	}
	return messages, nil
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

func decodeIdentity(reader io.Reader) (Identity, string, error) {
	decoder := json.NewDecoder(reader)
	first, err := decoder.Token()
	if err != nil || first != json.Delim('{') {
		return Identity{}, "", fmt.Errorf("invalid LoxAPP3.json")
	}
	var info map[string]json.RawMessage
	var messageCenterID string
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return Identity{}, "", fmt.Errorf("invalid LoxAPP3.json")
		}
		key, ok := token.(string)
		if !ok {
			return Identity{}, "", fmt.Errorf("invalid LoxAPP3.json")
		}
		switch key {
		case "msInfo":
			if err := decoder.Decode(&info); err != nil {
				return Identity{}, "", fmt.Errorf("invalid LoxAPP3.json msInfo")
			}
		case "controls":
			messageCenterID, err = decodeControls(decoder)
			if err != nil {
				return Identity{}, "", err
			}
		default:
			if err := skipJSONValue(decoder); err != nil {
				return Identity{}, "", fmt.Errorf("invalid LoxAPP3.json")
			}
		}
	}
	if _, err := decoder.Token(); err != nil {
		return Identity{}, "", fmt.Errorf("invalid LoxAPP3.json")
	}
	identity := Identity{
		MiniserverName: rawString(info, "msName", "name"),
		SerialNumber:   rawString(info, "serialNr", "serialNumber"),
		Model:          rawString(info, "msType", "type", "deviceType"),
		ProjectName:    rawString(info, "projectName", "name"),
		Location:       rawString(info, "projectLocation", "location"),
		ProjectVersion: rawString(info, "projectVersion", "version"),
	}
	return identity, messageCenterID, nil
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
