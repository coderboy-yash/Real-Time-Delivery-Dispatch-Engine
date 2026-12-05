package jobs

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/events/v1"
	geov1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/geo/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/kafka"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Errors callers act on.
var (
	ErrNotFound  = errors.New("jobs: not found")
	ErrConflict  = errors.New("jobs: status changed concurrently") // conditional update matched nothing
	ErrRiderBusy = errors.New("jobs: rider already has an open offer or active job")
	ErrDuplicate = errors.New("jobs: event already processed")
	// ErrFenced: an owner-only write was refused because another instance
	// now owns the job's partition (the caller's epoch is stale).
	ErrFenced = errors.New("jobs: write refused: partition now owned by another instance (stale epoch)")
)

// Fence proves the caller owns a partition: the epoch it was given when the
// partition was assigned to it (see AcquirePartition and decision 0007).
type Fence struct {
	Partition int32
	Epoch     int64
}

// Job is one pickup -> drop task.
type Job struct {
	ID             string
	AppID          string
	Source         string
	Status         Status
	Pickup, Drop   geo.LatLng
	PickupName     string // the platform's details, carried with the job (the engine keeps no directory)
	PickupRef      string
	DropName       string
	DropRef        string
	RegionID       string
	Partition      int32
	RoutePolyline  string
	RouteDistanceM int
	RouteDurationS int
	RiderID        string
	OfferID        string
	Attempts       int
	PickupETAS     int
	CreatedAt      time.Time
	AssignedAt     *time.Time
	PickedUpAt     *time.Time
	FinishedAt     *time.Time
	UpdatedAt      time.Time
	SearchTimeoutS int // the platform's limit on finding a rider; 0: engine default
}

// Offer is an open or answered offer of a job to a rider.
type Offer struct {
	ID         string
	JobID      string
	RiderID    string
	Status     string
	PickupETAS int
	ExpiresAt  time.Time
}

// HistoryEntry is one line of a job's timeline.
type HistoryEntry struct {
	Status Status
	Detail string
	At     time.Time
}

// Store reads and writes jobs in PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore wraps a connection pool.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Pool exposes the pool (for the outbox publisher).
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

const jobColumns = `id, app_id, pickup_name, pickup_ref, drop_name, drop_ref, source, status, pickup_lat, pickup_lng, drop_lat, drop_lng, region_id, partition,
	coalesce(route_polyline, ''), coalesce(route_distance_m, 0), coalesce(route_duration_s, 0),
	coalesce(rider_id, ''), coalesce(offer_id::text, ''), attempts, coalesce(pickup_eta_s, 0),
	created_at, assigned_at, picked_up_at, finished_at, updated_at, coalesce(search_timeout_s, 0)`

func scanJob(row pgx.Row) (Job, error) {
	var j Job
	var status string
	err := row.Scan(&j.ID, &j.AppID, &j.PickupName, &j.PickupRef, &j.DropName, &j.DropRef, &j.Source, &status, &j.Pickup.Lat, &j.Pickup.Lng, &j.Drop.Lat, &j.Drop.Lng,
		&j.RegionID, &j.Partition, &j.RoutePolyline, &j.RouteDistanceM, &j.RouteDurationS, &j.RiderID, &j.OfferID,
		&j.Attempts, &j.PickupETAS, &j.CreatedAt, &j.AssignedAt, &j.PickedUpAt, &j.FinishedAt, &j.UpdatedAt, &j.SearchTimeoutS)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	j.Status = Status(status)
	return j, err
}

// NewJob is the input to CreateJob.
type NewJob struct {
	AppID          string // the app creating the job
	PickupName     string // optional details from the platform: names are shown to the
	PickupRef      string // customer when tracking; refs are the platform's own IDs
	DropName       string
	DropRef        string
	IdempotencyKey string // optional; a retry with the same key (same app) returns the original job
	Source         string
	Pickup, Drop   geo.LatLng
	RegionID       string
	Partition      int32 // job-events partition of RegionID (kafka.PartitionFor)
	RoutePolyline  string
	RouteDistanceM int
	RouteDurationS int
	SearchTimeoutS int // 0: engine default
}

// CreateJob saves a new job in SEARCHING and, in the same transaction, its
// JobCreated event in the outbox. Returns created=false if a job with the
// same idempotency key already existed (that job is returned).
func (s *Store) CreateJob(ctx context.Context, in NewJob) (job Job, created bool, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		id := uuid.Must(uuid.NewV7()).String()
		tag, err := tx.Exec(ctx, `
			INSERT INTO jobs (id, app_id, idempotency_key, source, status, pickup_lat, pickup_lng, drop_lat, drop_lng,
			                  region_id, partition, route_polyline, route_distance_m, route_duration_s,
			                  pickup_name, pickup_ref, drop_name, drop_ref, search_timeout_s)
			VALUES ($1, $2, nullif($3, ''), $4, 'SEARCHING', $5, $6, $7, $8, $9, $10, nullif($11, ''), nullif($12, 0), nullif($13, 0),
			        $14, $15, $16, $17, nullif($18, 0))
			ON CONFLICT (app_id, idempotency_key) DO NOTHING`,
			id, in.AppID, in.IdempotencyKey, in.Source, in.Pickup.Lat, in.Pickup.Lng, in.Drop.Lat, in.Drop.Lng,
			in.RegionID, in.Partition, in.RoutePolyline, in.RouteDistanceM, in.RouteDurationS,
			in.PickupName, in.PickupRef, in.DropName, in.DropRef, in.SearchTimeoutS)
		if err != nil {
			return fmt.Errorf("insert job: %w", err)
		}
		if tag.RowsAffected() == 0 { // same idempotency key: return the original
			job, err = scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM jobs WHERE app_id = $1 AND idempotency_key = $2`,
				in.AppID, in.IdempotencyKey))
			return err
		}
		created = true
		if err := addHistory(ctx, tx, id, Searching, "job created, looking for a rider"); err != nil {
			return err
		}
		job, err = scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM jobs WHERE id = $1`, id))
		if err != nil {
			return err
		}
		ev := &eventsv1.JobEvent{Event: &eventsv1.JobEvent_Created{Created: &eventsv1.JobCreated{
			EventId:   uuid.Must(uuid.NewV7()).String(),
			JobId:     id,
			RegionId:  in.RegionID,
			Pickup:    &geov1.LatLng{Lat: in.Pickup.Lat, Lng: in.Pickup.Lng},
			Drop:      &geov1.LatLng{Lat: in.Drop.Lat, Lng: in.Drop.Lng},
			CreatedAt: timestamppb.New(job.CreatedAt),
		}}}
		return addOutbox(ctx, tx, kafka.TopicJobEvents, in.RegionID, ev)
	})
	return job, created, err
}

// Get returns one job.
func (s *Store) Get(ctx context.Context, id string) (Job, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Job{}, ErrNotFound
	}
	return scanJob(s.pool.QueryRow(ctx, `SELECT `+jobColumns+` FROM jobs WHERE id = $1`, id))
}

// History returns a job's timeline, oldest first.
func (s *Store) History(ctx context.Context, id string) ([]HistoryEntry, error) {
	rows, err := s.pool.Query(ctx, `SELECT status, detail, at FROM job_history WHERE job_id = $1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (HistoryEntry, error) {
		var h HistoryEntry
		var st string
		err := r.Scan(&st, &h.Detail, &h.At)
		h.Status = Status(st)
		return h, err
	})
}

// OpenJobs returns the jobs dispatch still has to work on (SEARCHING,
// OFFERED) in the given partitions: what an instance loads when it is
// given those partitions.
func (s *Store) OpenJobs(ctx context.Context, partitions []int32) ([]Job, error) {
	return s.listJobs(ctx, `SELECT `+jobColumns+` FROM jobs
		WHERE status IN ('SEARCHING', 'OFFERED') AND partition = ANY($1) ORDER BY created_at`, partitions)
}

// DeclinedRiders returns riders who already declined, ignored or lost an
// offer for this job: they are not asked again.
func (s *Store) DeclinedRiders(ctx context.Context, jobID string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT rider_id FROM offers
		WHERE job_id = $1 AND status IN ('REJECTED', 'EXPIRED', 'WITHDRAWN')`, jobID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// AcquirePartition records that owner now owns a partition and returns its
// new epoch (one higher than any before). Called when Kafka assigns the
// partition; the epoch is then presented on every owner-only write.
func (s *Store) AcquirePartition(ctx context.Context, partition int32, owner string) (int64, error) {
	var epoch int64
	err := s.pool.QueryRow(ctx, `INSERT INTO partition_epochs (partition, epoch, owner) VALUES ($1, 1, $2)
		ON CONFLICT (partition) DO UPDATE SET epoch = partition_epochs.epoch + 1, owner = EXCLUDED.owner, acquired_at = now()
		RETURNING epoch`, partition, owner).Scan(&epoch)
	return epoch, err
}

// checkFence refuses the transaction if the caller's epoch is stale.
// FOR SHARE makes it race-free: a new owner's epoch bump (an UPDATE) waits
// for this transaction to finish, and any later write sees the new epoch.
func checkFence(ctx context.Context, tx pgx.Tx, f Fence) error {
	var current int64
	err := tx.QueryRow(ctx, `SELECT epoch FROM partition_epochs WHERE partition = $1 FOR SHARE`, f.Partition).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && current != f.Epoch) {
		return ErrFenced
	}
	return err
}

// BackfillPartitions sets the partition of jobs created before partitions
// were stored (one-off, at service start).
func (s *Store) BackfillPartitions(ctx context.Context, partitionOf func(regionID string) int32) (int, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT region_id FROM jobs WHERE partition = -1`)
	if err != nil {
		return 0, err
	}
	regions, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range regions {
		tag, err := s.pool.Exec(ctx, `UPDATE jobs SET partition = $2 WHERE region_id = $1 AND partition = -1`, r, partitionOf(r))
		if err != nil {
			return n, err
		}
		n += int(tag.RowsAffected())
	}
	return n, nil
}

// RecentJobs returns open jobs plus jobs that finished after `since`, of
// one app (or of all apps when appID is "", for the operator's console).
func (s *Store) RecentJobs(ctx context.Context, appID string, since time.Time, limit int) ([]Job, error) {
	return s.listJobs(ctx, `SELECT `+jobColumns+` FROM jobs
		WHERE ($1 = '' OR app_id = $1)
		  AND (status IN ('SEARCHING', 'OFFERED', 'ASSIGNED', 'AT_PICKUP', 'PICKED_UP') OR updated_at > $2)
		ORDER BY created_at DESC LIMIT $3`, appID, since, limit)
}

func (s *Store) listJobs(ctx context.Context, sql string, args ...any) ([]Job, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Job, error) { return scanJob(r) })
}

// PendingOffers returns the open offers for jobs in the given partitions
// (to re-arm their timers when an instance takes the partitions over).
func (s *Store) PendingOffers(ctx context.Context, partitions []int32) ([]Offer, error) {
	rows, err := s.pool.Query(ctx, `SELECT o.id, o.job_id, o.rider_id, o.status, coalesce(o.pickup_eta_s, 0), o.expires_at
		FROM offers o JOIN jobs j ON j.id = o.job_id
		WHERE o.status = 'PENDING' AND j.partition = ANY($1)`, partitions)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Offer, error) {
		var o Offer
		return o, r.Scan(&o.ID, &o.JobID, &o.RiderID, &o.Status, &o.PickupETAS, &o.ExpiresAt)
	})
}

// OfferJob moves a SEARCHING job to OFFERED and opens an offer to riderID
// that expires after ttl. Owner-only: ErrFenced if fence is stale.
// ErrConflict if the job is no longer SEARCHING; ErrRiderBusy if the rider
// already holds an open offer.
func (s *Store) OfferJob(ctx context.Context, fence Fence, jobID, riderID string, etaS int, ttl time.Duration) (Offer, error) {
	offer := Offer{ID: uuid.Must(uuid.NewV7()).String(), JobID: jobID, RiderID: riderID, Status: "PENDING", PickupETAS: etaS}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := checkFence(ctx, tx, fence); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE jobs SET status = 'OFFERED', offer_id = $2, attempts = attempts + 1, updated_at = now()
			WHERE id = $1 AND status = 'SEARCHING'`, jobID, offer.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrConflict
		}
		err = tx.QueryRow(ctx, `INSERT INTO offers (id, job_id, rider_id, status, pickup_eta_s, expires_at)
			VALUES ($1, $2, $3, 'PENDING', $4, now() + $5::interval) RETURNING expires_at`,
			offer.ID, jobID, riderID, etaS, fmt.Sprintf("%d milliseconds", ttl.Milliseconds())).Scan(&offer.ExpiresAt)
		if isUniqueViolation(err, "offers_one_pending_per_rider") {
			return ErrRiderBusy
		}
		if err != nil {
			return err
		}
		return addHistory(ctx, tx, jobID, Offered, fmt.Sprintf("offered to %s · %s to pickup", riderID, minutes(etaS)))
	})
	return offer, err
}

// AnswerOutcome is what happened when a rider answered an offer.
type AnswerOutcome int

// Possible outcomes.
const (
	AnswerAssigned AnswerOutcome = iota // accepted: job is the rider's
	AnswerDeclined                      // rejected: job is searching again
	AnswerTooLate                       // the offer had expired or was withdrawn
)

// AnswerOffer applies a rider's answer, exactly once per eventID.
func (s *Store) AnswerOffer(ctx context.Context, consumer, eventID, offerID, riderID string, accepted bool) (AnswerOutcome, Offer, error) {
	var outcome AnswerOutcome
	var offer Offer
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := markProcessed(ctx, tx, consumer, eventID); err != nil {
			return err
		}
		newStatus := "REJECTED"
		if accepted {
			newStatus = "ACCEPTED"
		}
		err := tx.QueryRow(ctx, `UPDATE offers SET status = $3, answered_at = now()
			WHERE id = $1 AND rider_id = $2 AND status = 'PENDING' AND expires_at > now()
			RETURNING id, job_id, rider_id, status, coalesce(pickup_eta_s, 0), expires_at`,
			offerID, riderID, newStatus).Scan(&offer.ID, &offer.JobID, &offer.RiderID, &offer.Status, &offer.PickupETAS, &offer.ExpiresAt)
		if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
			outcome = AnswerTooLate
			return nil
		}
		if err != nil {
			return err
		}

		if !accepted {
			outcome = AnswerDeclined
			if err := backToSearching(ctx, tx, offer, offer.RiderID+" declined"); err != nil {
				return err
			}
			return notifyOwner(ctx, tx, offer, eventsv1.JobOfferAnswered_OUTCOME_DECLINED)
		}

		// Accept. A savepoint lets us survive the (should-never-happen)
		// case where the database refuses because the rider already has an
		// active job: the unique index is the last line of defence.
		err = pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
			tag, err := sp.Exec(ctx, `UPDATE jobs SET status = 'ASSIGNED', rider_id = $3, pickup_eta_s = $4,
				assigned_at = now(), offer_id = NULL, updated_at = now()
				WHERE id = $1 AND status = 'OFFERED' AND offer_id = $2`,
				offer.JobID, offer.ID, offer.RiderID, offer.PickupETAS)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrConflict
			}
			return nil
		})
		switch {
		case err == nil:
			outcome = AnswerAssigned
			if err := addHistory(ctx, tx, offer.JobID, Assigned, fmt.Sprintf("%s accepted · %s to pickup", offer.RiderID, minutes(offer.PickupETAS))); err != nil {
				return err
			}
			return notifyOwner(ctx, tx, offer, eventsv1.JobOfferAnswered_OUTCOME_ASSIGNED)
		case errors.Is(err, ErrConflict): // job was cancelled meanwhile
			outcome = AnswerTooLate
			_, err = tx.Exec(ctx, `UPDATE offers SET status = 'WITHDRAWN' WHERE id = $1`, offer.ID)
			return err
		case isUniqueViolation(err, "jobs_one_active_job_per_rider"):
			outcome = AnswerTooLate
			if _, err := tx.Exec(ctx, `UPDATE offers SET status = 'WITHDRAWN' WHERE id = $1`, offer.ID); err != nil {
				return err
			}
			if err := backToSearching(ctx, tx, offer, offer.RiderID+" already has an active job (refused by database)"); err != nil {
				return err
			}
			return notifyOwner(ctx, tx, offer, eventsv1.JobOfferAnswered_OUTCOME_DECLINED)
		default:
			return err
		}
	})
	return outcome, offer, err
}

// ExpireOffer closes an offer nobody answered in time and puts its job back
// to SEARCHING. Owner-only: ErrFenced if fence is stale. ok=false if the
// offer was already answered or closed.
func (s *Store) ExpireOffer(ctx context.Context, fence Fence, offerID string) (offer Offer, ok bool, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := checkFence(ctx, tx, fence); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `UPDATE offers SET status = 'EXPIRED' WHERE id = $1 AND status = 'PENDING'
			RETURNING id, job_id, rider_id, status, coalesce(pickup_eta_s, 0), expires_at`, offerID).
			Scan(&offer.ID, &offer.JobID, &offer.RiderID, &offer.Status, &offer.PickupETAS, &offer.ExpiresAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		ok = true
		return backToSearching(ctx, tx, offer, offer.RiderID+" did not answer in time")
	})
	return offer, ok, err
}

// notifyOwner tells the dispatch instance that owns the job's zone what
// happened to its offer, via the outbox (in the caller's transaction).
func notifyOwner(ctx context.Context, tx pgx.Tx, offer Offer, outcome eventsv1.JobOfferAnswered_Outcome) error {
	var region string
	if err := tx.QueryRow(ctx, `SELECT region_id FROM jobs WHERE id = $1`, offer.JobID).Scan(&region); err != nil {
		return err
	}
	ev := &eventsv1.JobEvent{Event: &eventsv1.JobEvent_OfferAnswered{OfferAnswered: &eventsv1.JobOfferAnswered{
		EventId: uuid.Must(uuid.NewV7()).String(), JobId: offer.JobID, RegionId: region,
		OfferId: offer.ID, RiderId: offer.RiderID, Outcome: outcome,
	}}}
	return addOutbox(ctx, tx, kafka.TopicJobEvents, region, ev)
}

func backToSearching(ctx context.Context, tx pgx.Tx, offer Offer, why string) error {
	tag, err := tx.Exec(ctx, `UPDATE jobs SET status = 'SEARCHING', offer_id = NULL, updated_at = now()
		WHERE id = $1 AND status = 'OFFERED' AND offer_id = $2`, offer.JobID, offer.ID)
	if err != nil || tag.RowsAffected() == 0 {
		return err // job already moved on (e.g. cancelled): nothing to do
	}
	return addHistory(ctx, tx, offer.JobID, Searching, why+", looking for another rider")
}

// TripStage is progress reported by the assigned rider.
type TripStage int

// Trip stages.
const (
	ArrivedAtPickup TripStage = iota + 1
	PickedUpStage
	DeliveredStage
)

// RecordTrip applies the assigned rider's progress, exactly once per
// eventID. ErrConflict if the job isn't in the expected status for this
// stage or belongs to another rider.
func (s *Store) RecordTrip(ctx context.Context, consumer, eventID, jobID, riderID string, stage TripStage) (Job, error) {
	var from, to Status
	var extra, detail string
	switch stage {
	case ArrivedAtPickup:
		from, to, detail = Assigned, AtPickup, "rider arrived at pickup"
	case PickedUpStage:
		from, to, extra, detail = AtPickup, PickedUp, ", picked_up_at = now()", "picked up, heading to drop"
	case DeliveredStage:
		from, to, extra, detail = PickedUp, Delivered, ", finished_at = now()", "delivered"
	default:
		return Job{}, fmt.Errorf("jobs: unknown trip stage %d", stage)
	}

	var job Job
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := markProcessed(ctx, tx, consumer, eventID); err != nil {
			return err
		}
		var err error
		job, err = scanJob(tx.QueryRow(ctx, `UPDATE jobs SET status = $4, updated_at = now()`+extra+`
			WHERE id = $1 AND rider_id = $2 AND status = $3 RETURNING `+jobColumns,
			jobID, riderID, string(from), string(to)))
		if errors.Is(err, ErrNotFound) || isInvalidUUID(err) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		return addHistory(ctx, tx, jobID, to, detail)
	})
	return job, err
}

// CancelJob cancels a job that hasn't been picked up yet. Returns the job as
// it was before cancelling (so the caller can free its rider).
func (s *Store) CancelJob(ctx context.Context, jobID string) (before Job, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		before, err = scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM jobs WHERE id = $1 FOR UPDATE`, jobID))
		if err != nil {
			return err
		}
		if !CanTransition(before.Status, Cancelled) {
			return ErrConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE jobs SET status = 'CANCELLED', offer_id = NULL, finished_at = now(), updated_at = now() WHERE id = $1`, jobID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE offers SET status = 'WITHDRAWN' WHERE job_id = $1 AND status = 'PENDING'`, jobID); err != nil {
			return err
		}
		if err := addHistory(ctx, tx, jobID, Cancelled, "cancelled by the platform"); err != nil {
			return err
		}
		ev := &eventsv1.JobEvent{Event: &eventsv1.JobEvent_Cancelled{Cancelled: &eventsv1.JobCancelled{
			EventId: uuid.Must(uuid.NewV7()).String(), JobId: jobID, RegionId: before.RegionID,
			CancelledAt: timestamppb.Now(),
		}}}
		return addOutbox(ctx, tx, kafka.TopicJobEvents, before.RegionID, ev)
	})
	return before, err
}

// MarkUnassigned gives up on a job no rider could be found for.
// Owner-only: ErrFenced if fence is stale.
func (s *Store) MarkUnassigned(ctx context.Context, fence Fence, jobID, why string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := checkFence(ctx, tx, fence); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE jobs SET status = 'UNASSIGNED', finished_at = now(), updated_at = now()
			WHERE id = $1 AND status = 'SEARCHING'`, jobID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrConflict
		}
		return addHistory(ctx, tx, jobID, Unassigned, why)
	})
}

// Stats are the console's job KPIs.
type Stats struct {
	CreatedLastMin   int
	Open             int
	AvgAssignSeconds *float64 // created -> assigned, last 10 min
	AcceptanceRate   *float64 // accepted / answered-or-expired offers, last 10 min
	AvgPickupETAS    *float64 // assigned riders' ETA to pickup, last 10 min
	DeliveredLast10m int
}

// Stats computes job KPIs.
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	err := s.pool.QueryRow(ctx, `
		SELECT
		  (SELECT count(*) FROM jobs WHERE created_at > now() - interval '1 minute'),
		  (SELECT count(*) FROM jobs WHERE status IN ('SEARCHING','OFFERED','ASSIGNED','AT_PICKUP','PICKED_UP')),
		  (SELECT avg(extract(epoch FROM assigned_at - created_at)) FROM jobs WHERE assigned_at > now() - interval '10 minutes'),
		  (SELECT avg(CASE WHEN status = 'ACCEPTED' THEN 1.0 ELSE 0.0 END) FROM offers
		     WHERE status IN ('ACCEPTED','REJECTED','EXPIRED') AND created_at > now() - interval '10 minutes'),
		  (SELECT avg(pickup_eta_s) FROM jobs WHERE assigned_at > now() - interval '10 minutes'),
		  (SELECT count(*) FROM jobs WHERE status = 'DELIVERED' AND finished_at > now() - interval '10 minutes')`).
		Scan(&st.CreatedLastMin, &st.Open, &st.AvgAssignSeconds, &st.AcceptanceRate, &st.AvgPickupETAS, &st.DeliveredLast10m)
	return st, err
}

func addHistory(ctx context.Context, tx pgx.Tx, jobID string, status Status, detail string) error {
	_, err := tx.Exec(ctx, `INSERT INTO job_history (job_id, status, detail) VALUES ($1, $2, $3)`, jobID, string(status), detail)
	return err
}

func addOutbox(ctx context.Context, tx pgx.Tx, topic, key string, msg proto.Message) error {
	payload, err := proto.Marshal(msg)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO outbox (topic, key, payload) VALUES ($1, $2, $3)`, topic, key, payload)
	return err
}

// markProcessed records an event ID for a consumer, in the caller's
// transaction. ErrDuplicate if it was already recorded.
func markProcessed(ctx context.Context, tx pgx.Tx, consumer, eventID string) error {
	tag, err := tx.Exec(ctx, `INSERT INTO processed_events (consumer, event_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, consumer, eventID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrDuplicate
	}
	return nil
}

func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}

func isInvalidUUID(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}

func minutes(seconds int) string {
	if seconds <= 0 {
		return "ETA unknown"
	}
	return fmt.Sprintf("%.1f min", float64(seconds)/60)
}

// Purge deletes finished jobs (delivered, cancelled, unassigned) that ended
// before cutoff — with their offers and timeline — plus published outbox
// rows and dedup records older than cutoff. The engine is not a system of
// record: the platform keeps its own order history. Deletes in batches so
// a large backlog never holds long locks. Returns jobs deleted.
func (s *Store) Purge(ctx context.Context, cutoff time.Time, batch int) (int64, error) {
	var total int64
	for {
		tag, err := s.pool.Exec(ctx, `DELETE FROM jobs WHERE id IN (
			SELECT id FROM jobs WHERE finished_at < $1
			  AND status IN ('DELIVERED', 'CANCELLED', 'UNASSIGNED') LIMIT $2)`, cutoff, batch)
		if err != nil {
			return total, fmt.Errorf("purge jobs: %w", err)
		}
		total += tag.RowsAffected()
		if tag.RowsAffected() < int64(batch) {
			break
		}
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM outbox WHERE published_at < $1`, cutoff); err != nil {
		return total, fmt.Errorf("purge outbox: %w", err)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM processed_events WHERE processed_at < $1`, cutoff); err != nil {
		return total, fmt.Errorf("purge processed events: %w", err)
	}
	return total, nil
}

// ActiveDeliveries returns jobs with a rider on them (assigned, at pickup,
// picked up) in these partitions — what the owner watches for lost riders.
func (s *Store) ActiveDeliveries(ctx context.Context, partitions []int32) ([]Job, error) {
	return s.listJobs(ctx, `SELECT `+jobColumns+` FROM jobs
		WHERE status IN ('ASSIGNED', 'AT_PICKUP', 'PICKED_UP') AND partition = ANY($1)`, partitions)
}

// ReleaseRider puts a job back to SEARCHING because its rider was lost
// before pickup (app gone silent, blocked). It is the one sanctioned way
// back from ASSIGNED/AT_PICKUP — never a normal transition — and always
// leaves the reason in the timeline. Owner-only: ErrFenced if fence is
// stale; ErrConflict if the job moved on or has another rider.
func (s *Store) ReleaseRider(ctx context.Context, fence Fence, jobID, riderID, why string) (Job, error) {
	var job Job
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := checkFence(ctx, tx, fence); err != nil {
			return err
		}
		var err error
		job, err = scanJob(tx.QueryRow(ctx, `UPDATE jobs
			SET status = 'SEARCHING', rider_id = NULL, offer_id = NULL, pickup_eta_s = NULL, assigned_at = NULL, updated_at = now()
			WHERE id = $1 AND rider_id = $2 AND status IN ('ASSIGNED', 'AT_PICKUP') RETURNING `+jobColumns, jobID, riderID))
		if errors.Is(err, ErrNotFound) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		return addHistory(ctx, tx, jobID, Searching, why)
	})
	return job, err
}

// Note adds a line to a job's timeline without changing it (e.g. an alert).
func (s *Store) Note(ctx context.Context, jobID string, status Status, detail string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return addHistory(ctx, tx, jobID, status, detail) })
}

// NoteOnce adds a timeline line unless the job already has one containing
// marker — so an alert survives restarts without being repeated. It reports
// whether the line was added.
func (s *Store) NoteOnce(ctx context.Context, jobID string, status Status, marker, detail string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `INSERT INTO job_history (job_id, status, detail)
		SELECT $1, $2, $3 WHERE NOT EXISTS (
			SELECT 1 FROM job_history WHERE job_id = $1 AND strpos(detail, $4) > 0)`, jobID, string(status), detail, marker)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// SetRoute fills in a job's road route if it has none yet.
func (s *Store) SetRoute(ctx context.Context, jobID, polyline string, distanceM, durationS int) error {
	_, err := s.pool.Exec(ctx, `UPDATE jobs SET route_polyline = $2, route_distance_m = $3, route_duration_s = $4
		WHERE id = $1 AND route_polyline IS NULL`, jobID, polyline, distanceM, durationS)
	return err
}

// ActiveFor returns the job a rider is on (assigned, at pickup or picked
// up), or ErrNotFound. Used when a rider app reconnects, so it can resume.
func (s *Store) ActiveFor(ctx context.Context, riderID string) (Job, error) {
	return scanJob(s.pool.QueryRow(ctx, `SELECT `+jobColumns+` FROM jobs
		WHERE rider_id = $1 AND status IN ('ASSIGNED', 'AT_PICKUP', 'PICKED_UP') LIMIT 1`, riderID))
}
