// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/natefinch/lumberjack.v2"
)

// Logger wraps slog.Logger
type Logger struct {
	*slog.Logger
	file *lumberjack.Logger // optional service log file (SERVICE_LOG_FILE)
}

// Defaults of the service log file rotation
const (
	defaultServiceLogMaxSize    = 10 // MB
	defaultServiceLogMaxBackups = 5
	defaultServiceLogMaxAge     = 30 // days
)

// Any is a helper to create an attribute for structured logging
func Any(key string, value any) slog.Attr {
	return slog.Any(key, value)
}

// NewLogger creates a new logger based on LOG_FORMAT and LOG_LEVEL
func NewLogger() (*Logger, error) {
	// Get format from environment (main loads .env first)
	logFormat := os.Getenv("LOG_FORMAT")
	if logFormat == "" {
		logFormat = "json"
	}

	// Get level from environment
	logLevel := os.Getenv("LOG_LEVEL")
	if logLevel == "" {
		logLevel = "info"
	}

	// Parse log level
	var level slog.Level
	// trace and fatal map to the nearest slog level, so .env files written
	// for other services keep working
	switch strings.ToLower(logLevel) {
	case "trace", "debug":
		level = slog.LevelDebug
	case "info":
		level = slog.LevelInfo
	case "warn":
		level = slog.LevelWarn
	case "error", "fatal":
		level = slog.LevelError
	default:
		return nil, fmt.Errorf("invalid LOG_LEVEL: %s", logLevel)
	}

	file, err := serviceLogFile()
	if err != nil {
		return nil, err
	}
	var out io.Writer = os.Stdout
	if file != nil {
		out = &teeWriter{stdout: os.Stdout, file: file, stderr: os.Stderr}
	}

	var handler slog.Handler

	// Create appropriate handler based on format
	opts := &slog.HandlerOptions{
		Level: level,
		// ReplaceAttr is used to format levels as text instead of numeric
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.LevelKey {
				level := a.Value.Any().(slog.Level)
				a.Value = slog.StringValue(level.String())
			}
			return a
		},
	}

	switch logFormat {
	case "json":
		handler = slog.NewJSONHandler(out, opts)
	case "text":
		handler = slog.NewTextHandler(out, opts)
	default:
		return nil, fmt.Errorf("invalid LOG_FORMAT: %s (must be 'json' or 'text')", logFormat)
	}

	logger := slog.New(handler)
	return &Logger{Logger: logger, file: file}, nil
}

// New returns a JSON logger writing to w at the given level ("debug",
// "info", "warn", "error"; anything else means info), e.g. for tests.
func New(w io.Writer, level string) *Logger {
	var l slog.Level
	switch strings.ToLower(level) {
	case "debug":
		l = slog.LevelDebug
	case "warn":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	return &Logger{Logger: slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: l}))}
}

// serviceLogFile returns the rotating service log file from SERVICE_LOG_FILE,
// or nil when it is not set. Rotated files are compressed (.gz).
func serviceLogFile() (*lumberjack.Logger, error) {
	path := os.Getenv("SERVICE_LOG_FILE")
	if path == "" {
		return nil, nil
	}
	maxSize, err := envInt("SERVICE_LOG_MAX_SIZE", defaultServiceLogMaxSize, 1)
	if err != nil {
		return nil, err
	}
	maxBackups, err := envInt("SERVICE_LOG_MAX_BACKUPS", defaultServiceLogMaxBackups, 0)
	if err != nil {
		return nil, err
	}
	maxAge, err := envInt("SERVICE_LOG_MAX_AGE", defaultServiceLogMaxAge, 0)
	if err != nil {
		return nil, err
	}
	return &lumberjack.Logger{
		Filename:   path,
		MaxSize:    maxSize,
		MaxBackups: maxBackups,
		MaxAge:     maxAge,
		LocalTime:  true,
		Compress:   true,
	}, nil
}

// envInt reads an integer variable; empty means def.
func envInt(key string, def, min int) (int, error) {
	value := os.Getenv(key)
	if value == "" {
		return def, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < min {
		return 0, fmt.Errorf("invalid %s: %s (must be an integer >= %d)", key, value, min)
	}
	return n, nil
}

// teeWriter writes every log record to stdout and the service log file. A
// failing file never fails the record: the error is reported once on stderr
// and again only after the file worked in between.
type teeWriter struct {
	stdout io.Writer
	file   io.Writer
	stderr io.Writer

	mu      sync.Mutex
	failing bool
}

func (t *teeWriter) Write(p []byte) (int, error) {
	n, err := t.stdout.Write(p)
	if _, ferr := t.file.Write(p); ferr != nil {
		t.mu.Lock()
		if !t.failing {
			t.failing = true
			fmt.Fprintf(t.stderr, "service log file not writable, logging to stdout only: %v\n", ferr)
		}
		t.mu.Unlock()
	} else {
		t.mu.Lock()
		t.failing = false
		t.mu.Unlock()
	}
	return n, err
}

// With returns a new logger with the given attributes added
func (l *Logger) With(args ...any) *Logger {
	return &Logger{Logger: l.Logger.With(args...), file: l.file}
}

// WithGroup returns a new logger with the given group
func (l *Logger) WithGroup(name string) *Logger {
	return &Logger{Logger: l.Logger.WithGroup(name), file: l.file}
}

// Close closes the service log file, if any. Records logged afterwards
// reopen it.
func (l *Logger) Close() error {
	if l.file == nil {
		return nil
	}
	return l.file.Close()
}
