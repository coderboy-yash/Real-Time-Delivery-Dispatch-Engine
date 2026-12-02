// Package config reads service settings from environment variables.
//
// Usage:
//
//	env := config.FromOS()
//	addr := env.String("HTTP_ADDR", "127.0.0.1:8090")
//	timeout := env.Duration("SHUTDOWN_TIMEOUT", 10*time.Second)
//	if err := env.Err(); err != nil { ... }
//
// Every getter takes a default, so a service runs with zero configuration
// locally. Parse errors are collected instead of returned one by one, so a
// misconfigured service reports every bad variable in a single message.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

// Env reads typed values from a set of environment variables.
type Env struct {
	lookup func(key string) (string, bool)
	errs   []error
}

// FromOS reads from the process environment.
func FromOS() *Env {
	return &Env{lookup: os.LookupEnv}
}

// FromMap reads from a fixed map. Useful in tests.
func FromMap(m map[string]string) *Env {
	return &Env{lookup: func(key string) (string, bool) {
		v, ok := m[key]
		return v, ok
	}}
}

// String returns the variable's value, or def if it is unset or empty.
func (e *Env) String(key, def string) string {
	return get(e, key, def, func(s string) (string, error) { return s, nil })
}

// Int returns the variable parsed as an integer, or def if unset.
func (e *Env) Int(key string, def int) int {
	return get(e, key, def, strconv.Atoi)
}

// Bool returns the variable parsed as a boolean ("true", "1", "false", ...),
// or def if unset.
func (e *Env) Bool(key string, def bool) bool {
	return get(e, key, def, strconv.ParseBool)
}

// Duration returns the variable parsed as a Go duration ("500ms", "10s"),
// or def if unset.
func (e *Env) Duration(key string, def time.Duration) time.Duration {
	return get(e, key, def, time.ParseDuration)
}

// Err returns all parse errors seen so far, joined, or nil.
func (e *Env) Err() error {
	return errors.Join(e.errs...)
}

// get is the one generic implementation behind every typed getter: look the
// key up, fall back to the default, otherwise parse and record any error.
func get[T any](e *Env, key string, def T, parse func(string) (T, error)) T {
	raw, ok := e.lookup(key)
	if !ok || raw == "" {
		return def
	}
	v, err := parse(raw)
	if err != nil {
		e.errs = append(e.errs, fmt.Errorf("config: %s=%q: %w", key, raw, err))
		return def
	}
	return v
}
