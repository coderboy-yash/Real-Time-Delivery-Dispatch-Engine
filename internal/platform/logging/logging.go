// Package logging builds the structured JSON logger every service uses.
//
// One JSON object per line, always tagged with the service name, so logs from
// all services can be mixed in one stream and still filtered and searched.
package logging

import (
	"fmt"
	"io"
	"log/slog"
)

// New returns a JSON logger that tags every line with service=<name>.
func New(w io.Writer, service string, level slog.Level) *slog.Logger {
	handler := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})
	return slog.New(handler).With(slog.String("service", service))
}

// ParseLevel turns "debug", "info", "warn" or "error" into a slog.Level.
func ParseLevel(s string) (slog.Level, error) {
	var level slog.Level
	if err := level.UnmarshalText([]byte(s)); err != nil {
		return slog.LevelInfo, fmt.Errorf("logging: invalid level %q: %w", s, err)
	}
	return level, nil
}
