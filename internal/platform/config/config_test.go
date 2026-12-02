package config

import (
	"strings"
	"testing"
	"time"
)

func TestDefaultsWhenUnsetOrEmpty(t *testing.T) {
	env := FromMap(map[string]string{"EMPTY": ""})

	if got := env.String("MISSING", "fallback"); got != "fallback" {
		t.Errorf("String: got %q, want %q", got, "fallback")
	}
	if got := env.Int("EMPTY", 7); got != 7 {
		t.Errorf("Int: got %d, want 7", got)
	}
	if got := env.Duration("MISSING", time.Second); got != time.Second {
		t.Errorf("Duration: got %v, want 1s", got)
	}
	if err := env.Err(); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestParsesValues(t *testing.T) {
	env := FromMap(map[string]string{
		"ADDR":    "127.0.0.1:9000",
		"WORKERS": "8",
		"DEMO":    "true",
		"TIMEOUT": "250ms",
	})

	if got := env.String("ADDR", ""); got != "127.0.0.1:9000" {
		t.Errorf("String: got %q", got)
	}
	if got := env.Int("WORKERS", 1); got != 8 {
		t.Errorf("Int: got %d", got)
	}
	if got := env.Bool("DEMO", false); !got {
		t.Errorf("Bool: got false")
	}
	if got := env.Duration("TIMEOUT", 0); got != 250*time.Millisecond {
		t.Errorf("Duration: got %v", got)
	}
	if err := env.Err(); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestCollectsAllErrors(t *testing.T) {
	env := FromMap(map[string]string{
		"WORKERS": "eight",
		"TIMEOUT": "soon",
	})

	// Bad values fall back to defaults...
	if got := env.Int("WORKERS", 4); got != 4 {
		t.Errorf("Int: got %d, want default 4", got)
	}
	_ = env.Duration("TIMEOUT", time.Second)

	// ...and every bad variable is reported, not just the first.
	err := env.Err()
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, key := range []string{"WORKERS", "TIMEOUT"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("error %q does not mention %s", err, key)
		}
	}
}
