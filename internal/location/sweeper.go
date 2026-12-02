package location

import (
	"context"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Sweeper periodically removes riders who stopped sending updates (app
// closed, phone off, lost signal), so they are never offered orders.
//
// "Not heard from" uses server receive time, not the device's clock, so a
// rider with a wrong phone clock is not wrongly marked offline.
type Sweeper struct {
	store        *Store
	log          *slog.Logger
	offlineAfter time.Duration
	every        time.Duration
	now          func() time.Time
	offlined     prometheus.Counter
}

// NewSweeper returns a Sweeper that marks riders offline after
// offlineAfter of silence, checking every interval.
func NewSweeper(store *Store, log *slog.Logger, reg prometheus.Registerer, offlineAfter, every time.Duration) *Sweeper {
	offlined := prometheus.NewCounter(prometheus.CounterOpts{
		Name: "location_riders_offlined_total",
		Help: "Riders removed after going silent.",
	})
	reg.MustRegister(offlined)
	return &Sweeper{store: store, log: log, offlineAfter: offlineAfter, every: every, now: time.Now, offlined: offlined}
}

// Run sweeps until ctx is cancelled. A failed sweep is logged and retried
// next tick: missing one sweep only delays offline detection a little.
func (s *Sweeper) Run(ctx context.Context) error {
	ticker := time.NewTicker(s.every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			s.sweepOnce(ctx)
		}
	}
}

func (s *Sweeper) sweepOnce(ctx context.Context) {
	const limit = 1_000
	cutoff := s.now().Add(-s.offlineAfter)
	for {
		n, err := s.store.SweepOffline(ctx, cutoff, limit)
		if err != nil {
			if ctx.Err() == nil {
				s.log.Warn("offline sweep failed", "error", err)
			}
			return
		}
		s.offlined.Add(float64(n))
		if n < limit { // nothing more to remove
			return
		}
	}
}
