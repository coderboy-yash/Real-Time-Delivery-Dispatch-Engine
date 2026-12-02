package demoapi

import (
	"context"
	"log/slog"
	"math"
	"sync"
	"time"
)

// RidersSnapshot is every online rider's position, in compact form:
// coords = [lng0, lat0, lng1, lat1, ...], rounded to ~1 m.
type RidersSnapshot struct {
	At     int64     `json:"t"` // unix ms
	IDs    []string  `json:"ids"`
	Coords []float64 `json:"coords"`
}

// Stats is the metrics strip.
type Stats struct {
	RidersOnline  int64       `json:"ridersOnline"`
	Regions       int         `json:"regions"`
	UpdatesPerSec *float64    `json:"updatesPerSec"` // null until two samples
	ConsumerLag   *int64      `json:"consumerLag"`   // null if unknown
	Simulator     *SimStatus  `json:"simulator"`     // null if not running
	Components    []Component `json:"components"`    // health of each dependency
}

// Component is the live health of one part of the system.
type Component struct {
	Name    string `json:"name"`
	Role    string `json:"role"`
	OK      bool   `json:"ok"`
	Latency int64  `json:"latencyMs"` // how long the check took
	Error   string `json:"error,omitempty"`
}

// HealthCheck checks one component.
type HealthCheck struct {
	Name  string
	Role  string
	Check func(ctx context.Context) error
}

// SimStatus mirrors the simulator's /status.
type SimStatus struct {
	Running    int    `json:"running"`
	Target     int    `json:"target"`
	Seed       uint64 `json:"seed"`
	Sent       int64  `json:"sent"`
	Reconnects int64  `json:"reconnects"`
}

// RiderPos is one rider's position.
type RiderPos struct {
	ID       string
	Lat, Lng float64
}

// Sources are where the collector reads live state from. Each is a func so
// tests can fake them easily.
type Sources struct {
	Riders      func(ctx context.Context) ([]RiderPos, error)
	Online      func(ctx context.Context) (int64, error)
	Regions     func(ctx context.Context) (int, error)   // regions that have riders
	EndOffsets  func(ctx context.Context) (int64, error) // total messages ever written to rider-locations
	ConsumerLag func(ctx context.Context) (int64, error) // location service's unprocessed messages
	Simulator   func(ctx context.Context) (*SimStatus, error)
	Health      []HealthCheck
}

// Collector builds a snapshot every interval and publishes it to the hub.
type Collector struct {
	src   Sources
	hub   *Hub
	log   *slog.Logger
	every time.Duration

	lastOffsets int64
	lastAt      time.Time
}

// NewCollector returns a collector.
func NewCollector(src Sources, hub *Hub, log *slog.Logger, every time.Duration) *Collector {
	return &Collector{src: src, hub: hub, log: log, every: every}
}

// Run collects until ctx is cancelled. Skips work while no browser is
// connected. A failing source never stops the loop: its field is just empty.
func (c *Collector) Run(ctx context.Context) error {
	ticker := time.NewTicker(c.every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		if c.hub.Subscribers() == 0 {
			continue
		}
		c.collect(ctx)
	}
}

func (c *Collector) collect(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, c.every)
	defer cancel()
	now := time.Now()

	riders, err := c.src.Riders(ctx)
	if err != nil {
		c.log.Warn("riders snapshot failed", "error", err)
	} else {
		c.hub.Publish(Message{Type: "riders", Data: compact(riders, now)})
	}

	var stats Stats
	if n, err := c.src.Online(ctx); err == nil {
		stats.RidersOnline = n
	}
	if n, err := c.src.Regions(ctx); err == nil {
		stats.Regions = n
	}

	if total, err := c.src.EndOffsets(ctx); err == nil {
		if !c.lastAt.IsZero() && total >= c.lastOffsets {
			rate := float64(total-c.lastOffsets) / now.Sub(c.lastAt).Seconds()
			rate = math.Round(rate*10) / 10
			stats.UpdatesPerSec = &rate
		}
		c.lastOffsets, c.lastAt = total, now
	}
	if lag, err := c.src.ConsumerLag(ctx); err == nil {
		stats.ConsumerLag = &lag
	}
	if sim, err := c.src.Simulator(ctx); err == nil {
		stats.Simulator = sim
	}
	stats.Components = c.checkHealth(ctx)
	c.hub.Publish(Message{Type: "stats", Data: stats})
}

func compact(riders []RiderPos, now time.Time) RidersSnapshot {
	s := RidersSnapshot{At: now.UnixMilli(), IDs: make([]string, len(riders)), Coords: make([]float64, 0, 2*len(riders))}
	for i, r := range riders {
		s.IDs[i] = r.ID
		s.Coords = append(s.Coords, round5(r.Lng), round5(r.Lat))
	}
	return s
}

// round5 keeps 5 decimals (~1.1 m): enough for a map, ~40% smaller JSON.
func round5(v float64) float64 { return math.Round(v*1e5) / 1e5 }

// checkHealth runs all health checks in parallel, each with a short timeout.
func (c *Collector) checkHealth(ctx context.Context) []Component {
	out := make([]Component, len(c.src.Health))
	var wg sync.WaitGroup
	for i, h := range c.src.Health {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
			defer cancel()
			start := time.Now()
			err := h.Check(ctx)
			out[i] = Component{Name: h.Name, Role: h.Role, OK: err == nil, Latency: time.Since(start).Milliseconds()}
			if err != nil {
				out[i].Error = err.Error()
			}
		}()
	}
	wg.Wait()
	return out
}
