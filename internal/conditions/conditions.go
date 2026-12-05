// Package conditions holds the city's delivery conditions — normal, rain,
// heavy rain — set by the engine's operator. The road times we compute come
// from OpenStreetMap speeds, which know nothing about weather or jams, so
// in bad conditions every estimate is stretched by a factor: offers' pickup
// ETAs, quotes, the customer's ETA, lateness alerts and how long an order
// may look for a rider.
package conditions

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/valkey-io/valkey-go"
)

// Modes and their factors.
const (
	Normal    = "normal"
	Rain      = "rain"
	HeavyRain = "heavy_rain"
)

var factors = map[string]float64{Normal: 1.0, Rain: 1.3, HeavyRain: 1.6}

// ErrUnknownMode is returned for a mode not in the list.
var ErrUnknownMode = errors.New("conditions: mode must be normal, rain or heavy_rain")

const key = "engine:conditions"

// Conditions are the current delivery conditions.
type Conditions struct {
	Mode   string    `json:"mode"`
	Factor float64   `json:"factor"`
	SetAt  time.Time `json:"setAt,omitzero"`
}

// Bad reports whether conditions are anything but normal.
func (c Conditions) Bad() bool { return c.Mode != Normal }

// Reader reads the conditions, cached for a few seconds: it is consulted on
// hot paths (every offer, quote and tracking poll).
type Reader struct {
	client valkey.Client
	mu     sync.Mutex
	cached Conditions
	until  time.Time
}

// NewReader returns a Reader. A nil client always reads normal conditions.
func NewReader(client valkey.Client) *Reader { return &Reader{client: client} }

const cacheFor = 5 * time.Second

// Get returns the current conditions; normal if unset or unreadable (a
// missing weather setting must never stop deliveries).
func (r *Reader) Get(ctx context.Context) Conditions {
	if r == nil || r.client == nil {
		return Conditions{Mode: Normal, Factor: 1}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Now().Before(r.until) {
		return r.cached
	}
	c := Conditions{Mode: Normal, Factor: 1}
	if raw, err := r.client.Do(ctx, r.client.B().Get().Key(key).Build()).ToString(); err == nil {
		var got Conditions
		if json.Unmarshal([]byte(raw), &got) == nil && factors[got.Mode] > 0 {
			c = got
			c.Factor = factors[got.Mode]
		}
	}
	r.cached, r.until = c, time.Now().Add(cacheFor)
	return c
}

// Factor is shorthand for Get(ctx).Factor.
func (r *Reader) Factor(ctx context.Context) float64 { return r.Get(ctx).Factor }

// Set changes the conditions (operator action). Services see it within a
// few seconds.
func Set(ctx context.Context, client valkey.Client, mode string, now time.Time) (Conditions, error) {
	f, ok := factors[mode]
	if !ok {
		return Conditions{}, ErrUnknownMode
	}
	c := Conditions{Mode: mode, Factor: f, SetAt: now.UTC()}
	raw, _ := json.Marshal(c)
	return c, client.Do(ctx, client.B().Set().Key(key).Value(string(raw)).Build()).Error()
}
