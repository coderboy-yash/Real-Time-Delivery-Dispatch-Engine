package dispatch

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"github.com/valkey-io/valkey-go"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

// fakeRouter returns road times from a table (rider position -> seconds),
// so tests control which rider is "fastest by road" independently of
// straight-line distance. Positions match within 5 m: Valkey stores
// coordinates as a geohash, so what comes back differs from what went in
// by a few millimetres.
type fakeRouter struct{ times map[geo.LatLng]float64 }

func (f *fakeRouter) Matrix(_ context.Context, sources, _ []geo.LatLng, _ string) ([][]float64, error) {
	out := make([][]float64, len(sources))
	for i, s := range sources {
		t := 600.0
		for p, secs := range f.times {
			if geo.DistanceMeters(p, s) < 5 {
				t = secs
			}
		}
		out[i] = []float64{t}
	}
	return out, nil
}

type env struct {
	engine *Engine
	store  *jobs.Store
	riders *Riders
	loc    *location.Store
	ctx    context.Context
}

func setup(t *testing.T, router Matrixer, opts Options) *env {
	t.Helper()
	if testing.Short() {
		t.Skip("needs Docker; skipped with -short")
	}
	ctx := context.Background()

	pg, err := testcontainers.Run(ctx, "postgres:17-alpine",
		testcontainers.WithEnv(map[string]string{"POSTGRES_PASSWORD": "test", "POSTGRES_DB": "test"}),
		testcontainers.WithExposedPorts("5432/tcp"),
		testcontainers.WithWaitStrategy(wait.ForLog("database system is ready to accept connections").WithOccurrence(2)))
	testcontainers.CleanupContainer(t, pg)
	if err != nil {
		t.Fatal(err)
	}
	pgAddr, _ := pg.PortEndpoint(ctx, "5432/tcp", "")
	dsn := fmt.Sprintf("postgres://postgres:test@%s/test?sslmode=disable", pgAddr)
	if err := jobs.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	vkC, err := testcontainers.Run(ctx, "valkey/valkey:8.1-alpine",
		testcontainers.WithExposedPorts("6379/tcp"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("6379/tcp")))
	testcontainers.CleanupContainer(t, vkC)
	if err != nil {
		t.Fatal(err)
	}
	vkAddr, _ := vkC.PortEndpoint(ctx, "6379/tcp", "")
	vk, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{vkAddr}, DisableCache: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vk.Close)

	store := jobs.NewStore(pool)
	riders := NewRiders(vk)
	engine := New(store, riders, router, discard, prometheus.NewRegistry(), opts)
	runCtx, stop := context.WithCancel(ctx)
	go func() { _ = engine.Run(runCtx) }()
	t.Cleanup(stop)
	return &env{engine: engine, store: store, riders: riders, loc: location.NewStore(vk), ctx: ctx}
}

// placeRider puts a rider on the map (what the location service does).
func (e *env) placeRider(t *testing.T, id string, p geo.LatLng) {
	t.Helper()
	region, _ := geo.RegionOf(p)
	now := time.Now()
	if _, err := e.loc.Apply(e.ctx, []location.Update{{RiderID: id, Lat: p.Lat, Lng: p.Lng,
		Region: string(region), RecordedAt: now, ReceivedAt: now}}); err != nil {
		t.Fatal(err)
	}
}

func (e *env) newJob(t *testing.T, pickup geo.LatLng) jobs.Job {
	t.Helper()
	region, _ := geo.RegionOf(pickup)
	job, _, err := e.store.CreateJob(e.ctx, jobs.NewJob{Source: "test", Pickup: pickup,
		Drop: geo.LatLng{Lat: pickup.Lat - 0.02, Lng: pickup.Lng}, RegionID: string(region)})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.engine.Handle(e.ctx, JobCreated{JobID: job.ID}); err != nil {
		t.Fatal(err)
	}
	return job
}

// openOffer returns the job's current open offer.
func (e *env) openOffer(t *testing.T, jobID string) jobs.Offer {
	t.Helper()
	offers, err := e.store.PendingOffers(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range offers {
		if o.JobID == jobID {
			return o
		}
	}
	t.Fatalf("job %s has no open offer", jobID)
	return jobs.Offer{}
}

func (e *env) state(t *testing.T, rider string) string {
	t.Helper()
	states, err := e.riders.States(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return states[rider]
}

var (
	pickup = geo.LatLng{Lat: 12.9716, Lng: 77.6412} // Indiranagar
	// near is closer in a straight line, far is faster by road.
	near = geo.LatLng{Lat: 12.9730, Lng: 77.6420}
	far  = geo.LatLng{Lat: 12.9800, Lng: 77.6500}
)

func TestEngine(t *testing.T) {
	router := &fakeRouter{times: map[geo.LatLng]float64{near: 900, far: 120}}
	e := setup(t, router, Options{OfferTTL: 400 * time.Millisecond})
	ev := 0
	eventID := func() string { ev++; return fmt.Sprintf("ev-%d", ev) }

	t.Run("offers the fastest rider by road, not the nearest", func(t *testing.T) {
		e.placeRider(t, "near", near)
		e.placeRider(t, "far", far)
		job := e.newJob(t, pickup)

		offer := e.openOffer(t, job.ID)
		if offer.RiderID != "far" {
			t.Fatalf("offered to %s, want far (2 min by road vs 15 min)", offer.RiderID)
		}
		if e.state(t, "far") != StateOffered {
			t.Error("offered rider should be marked offered")
		}

		// Accept.
		if err := e.engine.Handle(e.ctx, OfferAnswered{EventID: eventID(), RiderID: "far", OfferID: offer.ID, Accepted: true}); err != nil {
			t.Fatal(err)
		}
		got, _ := e.store.Get(e.ctx, job.ID)
		if got.Status != jobs.Assigned || got.RiderID != "far" || e.state(t, "far") != StateOnJob {
			t.Fatalf("after accept: status %s rider %s state %q", got.Status, got.RiderID, e.state(t, "far"))
		}

		// Trip to delivery frees the rider again.
		for _, st := range []jobs.TripStage{jobs.ArrivedAtPickup, jobs.PickedUpStage, jobs.DeliveredStage} {
			if err := e.engine.Handle(e.ctx, TripProgressed{EventID: eventID(), RiderID: "far", JobID: job.ID, Stage: st}); err != nil {
				t.Fatal(err)
			}
		}
		got, _ = e.store.Get(e.ctx, job.ID)
		if got.Status != jobs.Delivered || e.state(t, "far") != "" {
			t.Fatalf("after delivery: status %s, rider state %q (want available)", got.Status, e.state(t, "far"))
		}
	})

	t.Run("a decline goes straight to the next rider", func(t *testing.T) {
		job := e.newJob(t, pickup)
		first := e.openOffer(t, job.ID) // "far" again (fastest)
		if err := e.engine.Handle(e.ctx, OfferAnswered{EventID: eventID(), RiderID: first.RiderID, OfferID: first.ID, Accepted: false}); err != nil {
			t.Fatal(err)
		}
		second := e.openOffer(t, job.ID)
		if second.RiderID == first.RiderID {
			t.Fatalf("offered again to %s, who declined", first.RiderID)
		}
		if e.state(t, first.RiderID) != "" {
			t.Error("rider who declined should be available again")
		}
		// Clean up: the second rider accepts.
		_ = e.engine.Handle(e.ctx, OfferAnswered{EventID: eventID(), RiderID: second.RiderID, OfferID: second.ID, Accepted: true})
	})

	t.Run("an unanswered offer expires and moves on", func(t *testing.T) {
		e.placeRider(t, "r1", geo.LatLng{Lat: 12.9720, Lng: 77.6415})
		e.placeRider(t, "r2", geo.LatLng{Lat: 12.9725, Lng: 77.6418})
		job := e.newJob(t, pickup)
		first := e.openOffer(t, job.ID)

		deadline := time.Now().Add(5 * time.Second)
		for {
			offers, _ := e.store.PendingOffers(e.ctx)
			moved := false
			for _, o := range offers {
				if o.JobID == job.ID && o.RiderID != first.RiderID {
					moved = true
				}
			}
			if moved {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("offer did not move to another rider after expiring")
			}
			time.Sleep(50 * time.Millisecond)
		}
		if e.state(t, first.RiderID) != "" {
			t.Error("rider whose offer expired should be available again")
		}
	})

	t.Run("cancelling frees the offered rider", func(t *testing.T) {
		e.placeRider(t, "r3", geo.LatLng{Lat: 12.9718, Lng: 77.6413})
		job := e.newJob(t, pickup)
		offer := e.openOffer(t, job.ID)
		if _, err := e.store.CancelJob(e.ctx, job.ID); err != nil {
			t.Fatal(err)
		}
		if err := e.engine.Handle(e.ctx, JobCancelled{JobID: job.ID}); err != nil {
			t.Fatal(err)
		}
		if s := e.state(t, offer.RiderID); s != "" {
			t.Fatalf("offered rider still %q after cancel; want available", s)
		}
	})

	t.Run("duplicate answer is ignored", func(t *testing.T) {
		e.placeRider(t, "r4", geo.LatLng{Lat: 12.9719, Lng: 77.6411})
		job := e.newJob(t, pickup)
		offer := e.openOffer(t, job.ID)
		id := eventID()
		for i := 0; i < 2; i++ { // Kafka redelivery
			if err := e.engine.Handle(e.ctx, OfferAnswered{EventID: id, RiderID: offer.RiderID, OfferID: offer.ID, Accepted: true}); err != nil {
				t.Fatal(err)
			}
		}
		hist, _ := e.store.History(e.ctx, job.ID)
		assigned := 0
		for _, h := range hist {
			if h.Status == jobs.Assigned {
				assigned++
			}
		}
		if assigned != 1 {
			t.Fatalf("job assigned %d times in history, want 1", assigned)
		}
	})
}
