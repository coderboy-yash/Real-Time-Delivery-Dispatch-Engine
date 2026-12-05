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
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"github.com/valkey-io/valkey-go"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/kafka"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

// fakeRouter returns road times from a table (rider position -> seconds),
// so tests control which rider is "fastest by road" independently of
// straight-line distance. Positions match within 5 m: Valkey stores
// coordinates as a geohash, so what comes back differs from what went in
// by a few millimetres.
type fakeRouter struct {
	times map[geo.LatLng]float64    // rider -> seconds to any pickup
	pairs map[[2]geo.LatLng]float64 // (rider, pickup) -> seconds, if set
}

func (f *fakeRouter) Matrix(_ context.Context, sources, targets []geo.LatLng, _ string) ([][]float64, error) {
	near := func(a, b geo.LatLng) bool { return geo.DistanceMeters(a, b) < 5 }
	out := make([][]float64, len(sources))
	for i, s := range sources {
		out[i] = make([]float64, len(targets))
		for j, tg := range targets {
			t := 600.0
			for p, secs := range f.times {
				if near(p, s) {
					t = secs
				}
			}
			for k, secs := range f.pairs {
				if near(k[0], s) && near(k[1], tg) {
					t = secs
				}
			}
			out[i][j] = t
		}
	}
	return out, nil
}

type env struct {
	engine *Engine
	answer *RiderEvents
	store  *jobs.Store
	riders *Riders
	loc    *location.Store
	pool   *pgxpool.Pool
	vk     valkey.Client
	ctx    context.Context
	router Matrixer
	opts   Options
}

var allPartitions = func() []int32 {
	ps := make([]int32, kafka.JobEventsPartitions)
	for i := range ps {
		ps[i] = int32(i)
	}
	return ps
}()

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
	e := &env{store: store, riders: riders, loc: location.NewStore(vk), pool: pool, vk: vk, ctx: ctx, router: router, opts: opts}
	e.engine = e.startEngine(t, "instance-a")
	e.answer = NewRiderEvents(store, riders, discard, prometheus.NewRegistry(), "test")
	if err := e.engine.Handle(ctx, PartitionsAssigned{Partitions: allPartitions}); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) startEngine(t *testing.T, id string) *Engine {
	t.Helper()
	opts := e.opts
	opts.InstanceID = id
	engine := New(e.store, e.riders, e.router, nil, discard, prometheus.NewRegistry(), opts)
	runCtx, stop := context.WithCancel(e.ctx)
	go func() { _ = engine.Run(runCtx) }()
	t.Cleanup(stop)
	return engine
}

// respond plays what happens in production when a rider answers: the
// stateless handler applies it, and the outbox -> Kafka hop tells the owner.
func (e *env) respond(t *testing.T, eventID string, offer jobs.Offer, accepted bool) {
	t.Helper()
	if err := e.answer.Handle(e.ctx, OfferAnswered{EventID: eventID, RiderID: offer.RiderID, OfferID: offer.ID, Accepted: accepted}); err != nil {
		t.Fatal(err)
	}
	outcome := jobs.AnswerDeclined
	if accepted {
		outcome = jobs.AnswerAssigned
	}
	if err := e.engine.Handle(e.ctx, OfferResolved{JobID: offer.JobID, OfferID: offer.ID, RiderID: offer.RiderID, Outcome: outcome}); err != nil {
		t.Fatal(err)
	}
}

// placeRider puts a rider on the map (what the location service does).
func (e *env) placeRider(t *testing.T, id string, p geo.LatLng) {
	t.Helper()
	e.placeRiderOf(t, "app_sandbox", id, p)
}

// placeRiderOf puts one app's rider on the map.
func (e *env) placeRiderOf(t *testing.T, appID, id string, p geo.LatLng) {
	t.Helper()
	region, _ := geo.RegionOf(p)
	now := time.Now()
	if _, err := e.loc.Apply(e.ctx, []location.Update{{AppID: appID, RiderID: id, Lat: p.Lat, Lng: p.Lng,
		Region: string(region), RecordedAt: now, ReceivedAt: now}}); err != nil {
		t.Fatal(err)
	}
}

func (e *env) newJob(t *testing.T, pickup geo.LatLng) jobs.Job {
	t.Helper()
	return e.newJobOf(t, "app_sandbox", pickup)
}

// newJobOf creates a job for one app and tells the engine about it.
func (e *env) newJobOf(t *testing.T, appID string, pickup geo.LatLng) jobs.Job {
	t.Helper()
	region, _ := geo.RegionOf(pickup)
	part := kafka.PartitionFor(kafka.TopicJobEvents, string(region), kafka.JobEventsPartitions)
	job, _, err := e.store.CreateJob(e.ctx, jobs.NewJob{AppID: appID, Source: "test", Pickup: pickup,
		Drop: geo.LatLng{Lat: pickup.Lat - 0.02, Lng: pickup.Lng}, RegionID: string(region), Partition: part})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.engine.Handle(e.ctx, JobCreated{JobID: job.ID, Partition: part}); err != nil {
		t.Fatal(err)
	}
	return job
}

// openOffer returns the job's current open offer.
func (e *env) openOffer(t *testing.T, jobID string) jobs.Offer {
	t.Helper()
	offers, err := e.store.PendingOffers(e.ctx, allPartitions)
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
	// These cases check one job at a time, so offers must go out at once.
	e := setup(t, router, Options{OfferTTL: 400 * time.Millisecond, Strategy: StrategyGreedy})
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
		e.respond(t, eventID(), offer, true)
		got, _ := e.store.Get(e.ctx, job.ID)
		if got.Status != jobs.Assigned || got.RiderID != "far" || e.state(t, "far") != StateOnJob {
			t.Fatalf("after accept: status %s rider %s state %q", got.Status, got.RiderID, e.state(t, "far"))
		}

		// Trip to delivery frees the rider again.
		for _, st := range []jobs.TripStage{jobs.ArrivedAtPickup, jobs.PickedUpStage, jobs.DeliveredStage} {
			if err := e.answer.Handle(e.ctx, TripProgressed{EventID: eventID(), RiderID: "far", JobID: job.ID, Stage: st}); err != nil {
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
		e.respond(t, eventID(), first, false)
		second := e.openOffer(t, job.ID)
		if second.RiderID == first.RiderID {
			t.Fatalf("offered again to %s, who declined", first.RiderID)
		}
		if e.state(t, first.RiderID) != "" {
			t.Error("rider who declined should be available again")
		}
		// Clean up: the second rider accepts.
		e.respond(t, eventID(), second, true)
	})

	t.Run("an unanswered offer expires and moves on", func(t *testing.T) {
		e.placeRider(t, "r1", geo.LatLng{Lat: 12.9720, Lng: 77.6415})
		e.placeRider(t, "r2", geo.LatLng{Lat: 12.9725, Lng: 77.6418})
		job := e.newJob(t, pickup)
		first := e.openOffer(t, job.ID)

		deadline := time.Now().Add(5 * time.Second)
		for {
			offers, _ := e.store.PendingOffers(e.ctx, allPartitions)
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
			if err := e.answer.Handle(e.ctx, OfferAnswered{EventID: id, RiderID: offer.RiderID, OfferID: offer.ID, Accepted: true}); err != nil {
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

	t.Run("zombie: a paused owner's stale writes are refused after takeover", func(t *testing.T) {
		e.placeRider(t, "r5", geo.LatLng{Lat: 12.9717, Lng: 77.6414})
		job := e.newJob(t, pickup) // instance A offers it
		offer := e.openOffer(t, job.ID)

		// A's own loop may hit the fence first (its 1 s tick); either way at
		// least one stale write must be refused, so count from before B.
		before := testutil.ToFloat64(e.engine.m.fencedWrites)

		// A "freezes". Kafka gives its partitions to B (epochs go up).
		b := e.startEngine(t, "instance-b")
		if err := b.Handle(e.ctx, PartitionsAssigned{Partitions: allPartitions}); err != nil {
			t.Fatal(err)
		}

		// A wakes up: its offer timer fires and it tries to expire the offer
		// with its old epoch. The database must refuse it.
		if err := e.engine.Handle(e.ctx, offerExpired{offerID: offer.ID, jobID: job.ID}); err != nil {
			t.Fatal(err)
		}
		if got := testutil.ToFloat64(e.engine.m.fencedWrites); got < before+1 {
			t.Fatalf("fenced writes = %v, want at least %v", got, before+1)
		}
		if _, still := e.engine.pending[job.ID]; still {
			t.Error("zombie A should have dropped the job")
		}
		// A refused write proves only that THIS partition moved; A stops
		// acting on it at once. (Its other partitions are fenced the same
		// way on their next write, and Kafka revokes them formally when A
		// polls again.)
		if _, owns := e.engine.owned[job.Partition]; owns {
			t.Errorf("zombie A still believes it owns partition %d", job.Partition)
		}
		// The offer is untouched — B (the real owner) handles it.
		if o := e.openOffer(t, job.ID); o.ID != offer.ID {
			t.Fatal("stale owner changed the open offer")
		}
		// B loaded the job and the open offer when it took over.
		if err := b.Handle(e.ctx, offerExpired{offerID: offer.ID, jobID: job.ID}); err != nil {
			t.Fatal(err)
		}
		if _, ok := b.pending[job.ID]; !ok {
			t.Error("new owner B should be working on the job")
		}
	})
}

// Two jobs at once where "each job takes its own fastest rider" is wrong:
//
//	           pickup A   pickup B
//	rider R1      60 s      100 s
//	rider R2     120 s      900 s
//
// Greedy (A first): A takes R1, B is left with R2 -> 60 + 900 = 960 s.
// Optimal: A gets R2, B gets R1 -> 120 + 100 = 220 s. Batch must find it.
func TestBatchMatchingBeatsGreedy(t *testing.T) {
	pickupA := geo.LatLng{Lat: 12.9716, Lng: 77.6412}
	pickupB := geo.LatLng{Lat: 12.9760, Lng: 77.6450}
	r1 := geo.LatLng{Lat: 12.9730, Lng: 77.6425}
	r2 := geo.LatLng{Lat: 12.9705, Lng: 77.6400}
	router := &fakeRouter{pairs: map[[2]geo.LatLng]float64{
		{r1, pickupA}: 60, {r1, pickupB}: 100,
		{r2, pickupA}: 120, {r2, pickupB}: 900,
	}}
	e := setup(t, router, Options{OfferTTL: time.Minute, Strategy: StrategyBatch, BatchWindow: time.Second}) // both jobs land in one batch, even on a busy machine
	e.placeRider(t, "R1", r1)
	e.placeRider(t, "R2", r2)

	jobA := e.newJob(t, pickupA) // A arrives first: greedy would give it R1
	jobB := e.newJob(t, pickupB)

	deadline := time.Now().Add(5 * time.Second)
	var offers []jobs.Offer
	for len(offers) < 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		offers, _ = e.store.PendingOffers(e.ctx, allPartitions)
	}
	got := map[string]string{}
	for _, o := range offers {
		got[o.JobID] = o.RiderID
	}
	if got[jobA.ID] != "R2" || got[jobB.ID] != "R1" {
		t.Fatalf("batch gave A->%s, B->%s; want A->R2, B->R1 (220 s total instead of greedy's 960 s)",
			got[jobA.ID], got[jobB.ID])
	}
}

// Real life, rush hour: more orders than riders. An order that has waited
// 4 minutes must not keep losing its rider to a newer order that happens to
// be closer — or it times out while newer ones are served.
func TestBatchServesLongestWaitingFirst(t *testing.T) {
	far := geo.LatLng{Lat: 12.9600, Lng: 77.6300}
	near := geo.LatLng{Lat: 12.9719, Lng: 77.6412}
	rider := geo.LatLng{Lat: 12.9730, Lng: 77.6425}
	router := &fakeRouter{pairs: map[[2]geo.LatLng]float64{{rider, far}: 400, {rider, near}: 40}}
	e := setup(t, router, Options{OfferTTL: time.Minute, Strategy: StrategyBatch, BatchWindow: 300 * time.Millisecond})

	region, _ := geo.RegionOf(far)
	part := kafka.PartitionFor(kafka.TopicJobEvents, string(region), kafka.JobEventsPartitions)
	old, _, err := e.store.CreateJob(e.ctx, jobs.NewJob{AppID: "app_sandbox", Source: "test", Pickup: far,
		Drop: geo.LatLng{Lat: far.Lat - 0.02, Lng: far.Lng}, RegionID: string(region), Partition: part})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `UPDATE jobs SET created_at = now() - interval '4 minutes' WHERE id = $1`, old.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.engine.Handle(e.ctx, JobCreated{JobID: old.ID, Partition: part}); err != nil {
		t.Fatal(err)
	}
	fresh := e.newJob(t, near)
	e.placeRider(t, "only", rider) // the one rider frees up: who gets them?

	deadline := time.Now().Add(5 * time.Second)
	var offers []jobs.Offer
	for len(offers) == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		offers, _ = e.store.PendingOffers(e.ctx, allPartitions)
	}
	if len(offers) != 1 || offers[0].JobID != old.ID {
		t.Fatalf("offers %+v: want the 4-minute-old order (%s) served before the new one (%s)", offers, old.ID, fresh.ID)
	}
	if offers[0].PickupETAS != 400 {
		t.Errorf("offer ETA %d s, want the real pickup time 400 s (not the weighted cost)", offers[0].PickupETAS)
	}
}
