package jobs

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
)

const consumer = "test"

func newTestStore(t *testing.T) *Store {
	t.Helper()
	if testing.Short() {
		t.Skip("needs Docker; skipped with -short")
	}
	ctx := context.Background()
	ctr, err := testcontainers.Run(ctx, "postgres:17-alpine",
		testcontainers.WithEnv(map[string]string{"POSTGRES_PASSWORD": "test", "POSTGRES_DB": "test"}),
		testcontainers.WithExposedPorts("5432/tcp"),
		testcontainers.WithWaitStrategy(wait.ForLog("database system is ready to accept connections").WithOccurrence(2)),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	addr, err := ctr.PortEndpoint(ctx, "5432/tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	dsn := fmt.Sprintf("postgres://postgres:test@%s/test?sslmode=disable", addr)
	if err := Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return NewStore(pool)
}

func newJob(t *testing.T, s *Store, key string) Job {
	t.Helper()
	pickup := geo.LatLng{Lat: 12.9756, Lng: 77.6050}
	region, _ := geo.RegionOf(pickup)
	job, _, err := s.CreateJob(context.Background(), NewJob{
		AppID: "app_sandbox", IdempotencyKey: key, Source: "test", Pickup: pickup,
		Drop: geo.LatLng{Lat: 12.9352, Lng: 77.6245}, RegionID: string(region),
	})
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func status(t *testing.T, s *Store, id string) Status {
	t.Helper()
	j, err := s.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return j.Status
}

var eventSeq atomic.Int64

func eventID() string { return fmt.Sprintf("ev-%d", eventSeq.Add(1)) }

func TestStore(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	// Test jobs live in partition 0; this test acts as its owner.
	epoch, err := s.AcquirePartition(ctx, 0, "test-owner")
	if err != nil {
		t.Fatal(err)
	}
	fence := Fence{Partition: 0, Epoch: epoch}

	t.Run("create is idempotent and writes one outbox event", func(t *testing.T) {
		a := newJob(t, s, "key-1")
		b, created, err := s.CreateJob(ctx, NewJob{AppID: "app_sandbox", IdempotencyKey: "key-1", Source: "test", RegionID: "x"})
		if err != nil || created || b.ID != a.ID {
			t.Fatalf("retry: created=%v id=%s err=%v, want original %s", created, b.ID, err, a.ID)
		}
		var n int
		_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM outbox WHERE key = $1`, a.RegionID).Scan(&n)
		if n != 1 {
			t.Errorf("%d outbox events, want 1", n)
		}
	})

	t.Run("offer, accept, then the full trip", func(t *testing.T) {
		j := newJob(t, s, "")
		offer, err := s.OfferJob(ctx, fence, j.ID, "rider-a", 240, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		outcome, _, err := s.AnswerOffer(ctx, consumer, eventID(), offer.ID, "rider-a", true)
		if err != nil || outcome != AnswerAssigned {
			t.Fatalf("accept: %v %v", outcome, err)
		}
		for _, stage := range []TripStage{ArrivedAtPickup, PickedUpStage, DeliveredStage} {
			if _, err := s.RecordTrip(ctx, consumer, eventID(), j.ID, "rider-a", stage); err != nil {
				t.Fatalf("stage %d: %v", stage, err)
			}
		}
		if st := status(t, s, j.ID); st != Delivered {
			t.Fatalf("status %s, want DELIVERED", st)
		}
		hist, _ := s.History(ctx, j.ID)
		if len(hist) != 6 { // created, offered, assigned, at pickup, picked up, delivered
			t.Errorf("history has %d entries, want 6: %+v", len(hist), hist)
		}
	})

	t.Run("trip stages out of order are refused", func(t *testing.T) {
		j := newJob(t, s, "")
		offer, _ := s.OfferJob(ctx, fence, j.ID, "rider-b", 100, time.Minute)
		_, _, _ = s.AnswerOffer(ctx, consumer, eventID(), offer.ID, "rider-b", true)
		if _, err := s.RecordTrip(ctx, consumer, eventID(), j.ID, "rider-b", DeliveredStage); !errors.Is(err, ErrConflict) {
			t.Errorf("delivered before pickup: %v, want ErrConflict", err)
		}
		if _, err := s.RecordTrip(ctx, consumer, eventID(), j.ID, "someone-else", ArrivedAtPickup); !errors.Is(err, ErrConflict) {
			t.Errorf("another rider's update: %v, want ErrConflict", err)
		}
	})

	t.Run("duplicate event is applied once", func(t *testing.T) {
		j := newJob(t, s, "")
		offer, _ := s.OfferJob(ctx, fence, j.ID, "rider-c", 100, time.Minute)
		id := eventID()
		if _, _, err := s.AnswerOffer(ctx, consumer, id, offer.ID, "rider-c", true); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.AnswerOffer(ctx, consumer, id, offer.ID, "rider-c", true); !errors.Is(err, ErrDuplicate) {
			t.Fatalf("redelivered event: %v, want ErrDuplicate", err)
		}
	})

	t.Run("decline sends the job back to searching", func(t *testing.T) {
		j := newJob(t, s, "")
		offer, _ := s.OfferJob(ctx, fence, j.ID, "rider-d", 100, time.Minute)
		outcome, _, err := s.AnswerOffer(ctx, consumer, eventID(), offer.ID, "rider-d", false)
		if err != nil || outcome != AnswerDeclined || status(t, s, j.ID) != Searching {
			t.Fatalf("decline: %v %v %s", outcome, err, status(t, s, j.ID))
		}
	})

	t.Run("accept after the offer expired is too late", func(t *testing.T) {
		j := newJob(t, s, "")
		offer, _ := s.OfferJob(ctx, fence, j.ID, "rider-e", 100, 50*time.Millisecond)
		time.Sleep(100 * time.Millisecond)
		outcome, _, err := s.AnswerOffer(ctx, consumer, eventID(), offer.ID, "rider-e", true)
		if err != nil || outcome != AnswerTooLate {
			t.Fatalf("late accept: %v %v", outcome, err)
		}
		if _, ok, _ := s.ExpireOffer(ctx, fence, offer.ID); !ok || status(t, s, j.ID) != Searching {
			t.Fatal("expiring the offer should put the job back to SEARCHING")
		}
	})

	t.Run("a rider cannot hold two open offers", func(t *testing.T) {
		j1, j2 := newJob(t, s, ""), newJob(t, s, "")
		if _, err := s.OfferJob(ctx, fence, j1.ID, "rider-f", 100, time.Minute); err != nil {
			t.Fatal(err)
		}
		if _, err := s.OfferJob(ctx, fence, j2.ID, "rider-f", 100, time.Minute); !errors.Is(err, ErrRiderBusy) {
			t.Fatalf("second offer: %v, want ErrRiderBusy", err)
		}
		if status(t, s, j2.ID) != Searching {
			t.Error("refused offer must leave the job SEARCHING")
		}
	})

	t.Run("database refuses a second active job for a rider", func(t *testing.T) {
		// Simulate a dispatch bug: offer a job to a rider who is already busy.
		busy := newJob(t, s, "")
		o1, _ := s.OfferJob(ctx, fence, busy.ID, "rider-g", 100, time.Minute)
		_, _, _ = s.AnswerOffer(ctx, consumer, eventID(), o1.ID, "rider-g", true)

		second := newJob(t, s, "")
		o2, err := s.OfferJob(ctx, fence, second.ID, "rider-g", 100, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		outcome, _, err := s.AnswerOffer(ctx, consumer, eventID(), o2.ID, "rider-g", true)
		if err != nil || outcome != AnswerTooLate {
			t.Fatalf("accept of second job: %v %v, want refused", outcome, err)
		}
		if st := status(t, s, second.ID); st != Searching {
			t.Errorf("second job is %s, want SEARCHING again", st)
		}
	})

	t.Run("cancel withdraws the open offer", func(t *testing.T) {
		j := newJob(t, s, "")
		offer, _ := s.OfferJob(ctx, fence, j.ID, "rider-h", 100, time.Minute)
		if _, err := s.CancelJob(ctx, j.ID); err != nil {
			t.Fatal(err)
		}
		outcome, _, _ := s.AnswerOffer(ctx, consumer, eventID(), offer.ID, "rider-h", true)
		if outcome != AnswerTooLate || status(t, s, j.ID) != Cancelled {
			t.Fatalf("accept after cancel: %v, status %s", outcome, status(t, s, j.ID))
		}
	})

	t.Run("race: many dispatchers offer one job, exactly one wins", func(t *testing.T) {
		for round := 0; round < 20; round++ {
			j := newJob(t, s, "")
			var wins atomic.Int32
			var wg sync.WaitGroup
			for i := 0; i < 10; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if _, err := s.OfferJob(ctx, fence, j.ID, fmt.Sprintf("race-%d-%d", round, i), 100, time.Minute); err == nil {
						wins.Add(1)
					}
				}()
			}
			wg.Wait()
			if w := wins.Load(); w != 1 {
				t.Fatalf("round %d: %d offers succeeded, want exactly 1", round, w)
			}
		}
	})

	t.Run("fencing: a stale owner's writes are refused", func(t *testing.T) {
		j := newJob(t, s, "")
		// Instance A owns partition 0 (fence). Instance B takes it over:
		newEpoch, err := s.AcquirePartition(ctx, 0, "instance-b")
		if err != nil || newEpoch != fence.Epoch+1 {
			t.Fatalf("epoch after takeover = %d, %v; want %d", newEpoch, err, fence.Epoch+1)
		}
		stale, current := fence, Fence{Partition: 0, Epoch: newEpoch}

		if _, err := s.OfferJob(ctx, stale, j.ID, "zombie-pick", 100, time.Minute); !errors.Is(err, ErrFenced) {
			t.Fatalf("offer with stale epoch: %v, want ErrFenced", err)
		}
		if err := s.MarkUnassigned(ctx, stale, j.ID, "zombie gives up"); !errors.Is(err, ErrFenced) {
			t.Fatalf("give-up with stale epoch: %v, want ErrFenced", err)
		}
		if st := status(t, s, j.ID); st != Searching {
			t.Fatalf("job changed to %s by a stale owner", st)
		}

		offer, err := s.OfferJob(ctx, current, j.ID, "rider-new-owner", 100, time.Minute)
		if err != nil {
			t.Fatalf("offer by the current owner: %v", err)
		}
		if _, _, err := s.ExpireOffer(ctx, stale, offer.ID); !errors.Is(err, ErrFenced) {
			t.Fatalf("expire with stale epoch: %v, want ErrFenced", err)
		}
		fence = current // later subtests act as the new owner
	})

	t.Run("answers notify the zone owner through the outbox", func(t *testing.T) {
		j := newJob(t, s, "")
		offer, _ := s.OfferJob(ctx, fence, j.ID, "rider-notify", 100, time.Minute)
		if _, _, err := s.AnswerOffer(ctx, consumer, eventID(), offer.ID, "rider-notify", false); err != nil {
			t.Fatal(err)
		}
		var after int
		_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM outbox WHERE key = $1`, j.RegionID).Scan(&after)
		if after == 0 {
			t.Fatal("decline did not write an event for the zone's owner")
		}
		declined, _ := s.DeclinedRiders(ctx, j.ID)
		if len(declined) != 1 || declined[0] != "rider-notify" {
			t.Errorf("declined riders = %v", declined)
		}
	})
}
