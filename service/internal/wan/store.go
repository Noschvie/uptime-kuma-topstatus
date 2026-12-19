// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package wan

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// stateVersion is the format version of the state file.
const stateVersion = 1

// persisted is the content of the state file: the last valid values and
// the history. It survives container restarts in the data volume.
type persisted struct {
	Version   int          `json:"version"`
	Hostname  string       `json:"hostname"`
	NextID    int64        `json:"nextId"`
	Pfsense   Source       `json:"pfsenseWan"`
	Public    Source       `json:"publicIp"`
	DNS       Source       `json:"dns"`
	Sync      string       `json:"sync"`
	SyncSince *string      `json:"syncSince"`
	Records   []SyncRecord `json:"syncRecords"`
	Events    []Event      `json:"events"`
}

// loadState reads the state file. A missing file is no error (first
// start); an unreadable one is renamed to *.corrupt and reported, so the
// service starts with an empty history instead of not at all.
func loadState(path string) (*persisted, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading WAN state file: %w", err)
	}
	var p persisted
	if err := json.Unmarshal(data, &p); err != nil || p.Version != stateVersion {
		bad := path + ".corrupt"
		os.Rename(path, bad)
		if err == nil {
			err = fmt.Errorf("unsupported version %d", p.Version)
		}
		return nil, fmt.Errorf("WAN state file %s is invalid (moved to %s): %w", path, bad, err)
	}
	return &p, nil
}

// saveState writes the state file atomically: a temporary file in the same
// directory, then rename, so a crash leaves the old or the new file.
func saveState(path string, p *persisted) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating data directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".wan-state-*")
	if err != nil {
		return fmt.Errorf("writing WAN state file: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("writing WAN state file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("writing WAN state file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("writing WAN state file: %w", err)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return fmt.Errorf("writing WAN state file: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("writing WAN state file: %w", err)
	}
	return nil
}
