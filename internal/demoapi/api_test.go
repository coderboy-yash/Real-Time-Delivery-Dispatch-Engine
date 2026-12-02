package demoapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeSim struct{ count int }

func (f *fakeSim) SetJobsPerMinute(context.Context, int) (*SimStatus, error) {
	return &SimStatus{}, nil
}

func (f *fakeSim) SetRiders(_ context.Context, count int, _ uint64) (*SimStatus, error) {
	f.count = count
	return &SimStatus{Target: count}, nil
}

func TestSetSimulatorRejectsCrossSiteRequests(t *testing.T) {
	sim := &fakeSim{}
	h := New(context.Background(), discard, Options{Simulator: sim}).Handler()

	cases := []struct {
		name        string
		origin      string
		contentType string
		want        int
	}{
		{"demo UI", "http://localhost:5173", "application/json", http.StatusOK},
		{"no origin (curl)", "", "application/json", http.StatusOK},
		{"another website", "https://evil.example", "application/json", http.StatusForbidden},
		{"form post (no preflight)", "", "text/plain", http.StatusForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/simulator", strings.NewReader(`{"count":50}`))
			if c.origin != "" {
				req.Header.Set("Origin", c.origin)
			}
			req.Header.Set("Content-Type", c.contentType)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != c.want {
				t.Fatalf("status %d, want %d (%s)", rec.Code, c.want, rec.Body)
			}
		})
	}
	if sim.count != 50 {
		t.Errorf("simulator count = %d, want 50", sim.count)
	}
}

func TestCollectorPublishesSnapshotEvenIfASourceFails(t *testing.T) {
	hub := NewHub()
	sub, leave := hub.Subscribe()
	defer leave()

	offsets := int64(1000)
	c := NewCollector(Sources{
		Riders: func(context.Context) ([]RiderPos, error) {
			return []RiderPos{{ID: "rider-1", Lat: 12.975612345, Lng: 77.605012345}}, nil
		},
		Online:      func(context.Context) (int64, error) { return 1, nil },
		Regions:     func(context.Context) (int, error) { return 1, nil },
		EndOffsets:  func(context.Context) (int64, error) { offsets += 500; return offsets, nil },
		ConsumerLag: func(context.Context) (int64, error) { return 0, errors.New("kafka down") },
		Simulator:   func(context.Context) (*SimStatus, error) { return nil, errors.New("not running") },
	}, hub, discard, time.Second)

	c.collect(context.Background())
	c.lastAt = c.lastAt.Add(-time.Second) // pretend a second passed
	c.collect(context.Background())

	got := map[string]any{}
	for _, m := range sub.take() {
		got[m.Type] = m.Data
	}
	riders, ok := got["riders"].(RidersSnapshot)
	if !ok || len(riders.IDs) != 1 || riders.Coords[0] != 77.60501 || riders.Coords[1] != 12.97561 {
		t.Fatalf("riders snapshot = %#v", got["riders"])
	}
	stats, ok := got["stats"].(Stats)
	if !ok {
		t.Fatalf("no stats published")
	}
	if stats.RidersOnline != 1 || stats.UpdatesPerSec == nil || *stats.UpdatesPerSec < 400 {
		t.Errorf("stats = %+v (updates/sec %v)", stats, stats.UpdatesPerSec)
	}
	if stats.ConsumerLag != nil || stats.Simulator != nil {
		t.Errorf("failed sources should be empty, got lag=%v sim=%v", stats.ConsumerLag, stats.Simulator)
	}
}
