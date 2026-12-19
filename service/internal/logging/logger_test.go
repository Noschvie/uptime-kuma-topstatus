// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package logging

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogLevels(t *testing.T) {
	for _, level := range []string{"trace", "debug", "info", "warn", "error", "fatal", "INFO", ""} {
		t.Setenv("LOG_LEVEL", level)
		if _, err := NewLogger(); err != nil {
			t.Errorf("LOG_LEVEL=%q: %v", level, err)
		}
	}
	t.Setenv("LOG_LEVEL", "verbose")
	if _, err := NewLogger(); err == nil {
		t.Error("LOG_LEVEL=verbose must be rejected")
	}
}

func TestServiceLogFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "service.log")
	t.Setenv("SERVICE_LOG_FILE", path)
	t.Setenv("LOG_FORMAT", "json")
	t.Setenv("LOG_LEVEL", "info")

	logger, err := NewLogger()
	if err != nil {
		t.Fatal(err)
	}
	if logger.file == nil || logger.file.MaxSize != 10 || logger.file.MaxBackups != 5 ||
		logger.file.MaxAge != 30 || !logger.file.Compress {
		t.Fatalf("unexpected file settings %+v", logger.file)
	}
	logger.With("component", "test").Info("hello file")
	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"msg":"hello file"`) || !strings.Contains(string(data), `"component":"test"`) {
		t.Fatalf("service log file content %q", data)
	}
}

func TestServiceLogFileSettings(t *testing.T) {
	t.Setenv("SERVICE_LOG_FILE", filepath.Join(t.TempDir(), "service.log"))
	t.Setenv("SERVICE_LOG_MAX_SIZE", "2")
	t.Setenv("SERVICE_LOG_MAX_BACKUPS", "0")
	t.Setenv("SERVICE_LOG_MAX_AGE", "0")
	logger, err := NewLogger()
	if err != nil {
		t.Fatal(err)
	}
	if f := logger.file; f.MaxSize != 2 || f.MaxBackups != 0 || f.MaxAge != 0 {
		t.Fatalf("unexpected file settings %+v", f)
	}

	for key, value := range map[string]string{
		"SERVICE_LOG_MAX_SIZE":    "0",
		"SERVICE_LOG_MAX_BACKUPS": "-1",
		"SERVICE_LOG_MAX_AGE":     "ten",
	} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			if _, err := NewLogger(); err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("%s=%s: err=%v, want an error naming the variable", key, value, err)
			}
		})
	}
}

func TestNoServiceLogFileByDefault(t *testing.T) {
	t.Setenv("SERVICE_LOG_FILE", "")
	logger, err := NewLogger()
	if err != nil {
		t.Fatal(err)
	}
	if logger.file != nil {
		t.Fatal("no file without SERVICE_LOG_FILE")
	}
	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
}

type failingWriter struct{ fail bool }

func (f *failingWriter) Write(p []byte) (int, error) {
	if f.fail {
		return 0, errors.New("disk full")
	}
	return len(p), nil
}

func TestTeeWriterKeepsStdoutWhenFileFails(t *testing.T) {
	var stdout, stderr bytes.Buffer
	file := &failingWriter{fail: true}
	w := &teeWriter{stdout: &stdout, file: file, stderr: &stderr}

	for _, line := range []string{"one\n", "two\n"} {
		if n, err := w.Write([]byte(line)); err != nil || n != len(line) {
			t.Fatalf("Write(%q) = %d, %v", line, n, err)
		}
	}
	file.fail = false
	w.Write([]byte("three\n"))
	file.fail = true
	w.Write([]byte("four\n"))

	if stdout.String() != "one\ntwo\nthree\nfour\n" {
		t.Fatalf("stdout %q", stdout.String())
	}
	// Reported once per failure streak
	if got := strings.Count(stderr.String(), "service log file not writable"); got != 2 {
		t.Fatalf("stderr reports %d, want 2: %q", got, stderr.String())
	}
}
