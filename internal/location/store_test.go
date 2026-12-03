package location

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"github.com/valkey-io/valkey-go"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
)

// newTestStore starts a throwaway Valkey in Docker. Skipped with -short.
func newTestStore(t *testing.T) (*Store, valkey.Client) {
	t.Helper()
	if testing.Short() {
		t.Skip("needs Docker; skipped with -short")
	}
	ctx := context.Background()
	ctr, err := testcontainers.Run(ctx, "valkey/valkey:8.1-alpine",
		testcontainers.WithExposedPorts("6379/tcp"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("6379/tcp")),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start valkey: %v", err)
	}
	addr, err := ctr.PortEndpoint(ctx, "6379/tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	client, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{addr}, DisableCache: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return NewStore(client), client
}

var (
	t0          = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	mgRoad      = geo.LatLng{Lat: 12.9756, Lng: 77.6050}
	whitefield  = geo.LatLng{Lat: 12.9698, Lng: 77.7500}
	mgRegion, _ = geo.RegionOf(mgRoad)
	wfRegion, _ = geo.RegionOf(whitefield)
)

const testApp = "app_test"

func update(rider string, p geo.LatLng, recorded time.Time) Update {
	region, _ := geo.RegionOf(p)
	return Update{AppID: testApp, RiderID: rider, Lat: p.Lat, Lng: p.Lng, Region: string(region),
		RecordedAt: recorded, ReceivedAt: recorded}
}

func apply(t *testing.T, s *Store, u Update) Result {
	t.Helper()
	res, err := s.Apply(context.Background(), []Update{u})
	if err != nil {
		t.Fatal(err)
	}
	return res[0]
}

func ridersIn(t *testing.T, s *Store, region geo.RegionID) []string {
	t.Helper()
	riders, err := s.RidersInRegion(context.Background(), testApp, string(region))
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(riders))
	for i, r := range riders {
		ids[i] = r.ID
	}
	return ids
}

func TestStore(t *testing.T) {
	store, client := newTestStore(t)
	ctx := context.Background()

	t.Run("newer update wins, older and duplicate are ignored", func(t *testing.T) {
		if r := apply(t, store, update("r1", mgRoad, t0)); r != Applied {
			t.Fatalf("first update: %v, want Applied", r)
		}
		if r := apply(t, store, update("r1", mgRoad, t0)); r != Stale {
			t.Errorf("duplicate (Kafka redelivery): %v, want Stale", r)
		}
		if r := apply(t, store, update("r1", mgRoad, t0.Add(-time.Second))); r != Stale {
			t.Errorf("older update: %v, want Stale", r)
		}
		if r := apply(t, store, update("r1", mgRoad, t0.Add(time.Second))); r != Applied {
			t.Errorf("newer update: %v, want Applied", r)
		}
	})

	t.Run("moving region removes the rider from the old region", func(t *testing.T) {
		apply(t, store, update("r2", mgRoad, t0))
		if r := apply(t, store, update("r2", whitefield, t0.Add(time.Minute))); r != Moved {
			t.Fatalf("got %v, want Moved", r)
		}
		for _, id := range ridersIn(t, store, mgRegion) {
			if id == "r2" {
				t.Error("rider still listed in the old region")
			}
		}
		if got := ridersIn(t, store, wfRegion); len(got) != 1 || got[0] != "r2" {
			t.Errorf("new region riders = %v, want [r2]", got)
		}
	})

	t.Run("a late old update cannot move the rider back", func(t *testing.T) {
		// r2 is in Whitefield as of t0+1m. An update from t0+30s arrives late.
		if r := apply(t, store, update("r2", mgRoad, t0.Add(30*time.Second))); r != Stale {
			t.Fatalf("got %v, want Stale", r)
		}
		for _, id := range ridersIn(t, store, mgRegion) {
			if id == "r2" {
				t.Error("late update moved the rider back")
			}
		}
	})

	t.Run("sweep removes only riders silent since the cutoff", func(t *testing.T) {
		if err := client.Do(ctx, client.B().Flushall().Build()).Error(); err != nil {
			t.Fatal(err)
		}
		apply(t, store, update("silent", mgRoad, t0))
		apply(t, store, update("active", mgRoad, t0.Add(time.Minute)))

		n, err := store.SweepOffline(ctx, t0.Add(30*time.Second), 100)
		if err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("swept %d riders, want 1", n)
		}
		if got := ridersIn(t, store, mgRegion); len(got) != 1 || got[0] != "active" {
			t.Errorf("riders left = %v, want [active]", got)
		}
		if count, _ := store.OnlineCount(ctx); count != 1 {
			t.Errorf("online count = %d, want 1", count)
		}
	})

	t.Run("batch applies many riders in one call", func(t *testing.T) {
		batch := make([]Update, 500)
		for i := range batch {
			batch[i] = update(fmt.Sprintf("batch-%d", i), mgRoad, t0.Add(time.Hour))
		}
		results, err := store.Apply(ctx, batch)
		if err != nil {
			t.Fatal(err)
		}
		if len(results) != len(batch) {
			t.Fatalf("got %d results, want %d", len(results), len(batch))
		}
	})
}
