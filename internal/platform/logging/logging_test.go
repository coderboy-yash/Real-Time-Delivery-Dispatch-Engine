package logging

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
)

func TestNewTagsServiceAndWritesJSON(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, "dispatch", slog.LevelInfo)

	log.Debug("hidden") // below level: not written
	log.Info("order matched", "order_id", "o-1")

	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("output is not a single JSON line: %v\n%s", err, buf.String())
	}
	if line["service"] != "dispatch" {
		t.Errorf("service = %v, want dispatch", line["service"])
	}
	if line["msg"] != "order matched" || line["order_id"] != "o-1" {
		t.Errorf("unexpected line: %v", line)
	}
}

func TestParseLevel(t *testing.T) {
	cases := map[string]slog.Level{
		"debug": slog.LevelDebug,
		"INFO":  slog.LevelInfo,
		"warn":  slog.LevelWarn,
		"error": slog.LevelError,
	}
	for in, want := range cases {
		got, err := ParseLevel(in)
		if err != nil || got != want {
			t.Errorf("ParseLevel(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := ParseLevel("loud"); err == nil {
		t.Error("ParseLevel(loud): expected error")
	}
}
