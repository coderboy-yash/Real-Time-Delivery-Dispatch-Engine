package dispatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sort"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	geov1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/geo/v1"
	riderv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/rider/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/conditions"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/matching"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/valhalla"
)

// Matrixer gives road travel times (Valhalla).
type Matrixer interface {
	Matrix(ctx context.Context, sources, targets []geo.LatLng, costing string) ([][]float64, error)
}

// Options tunes matching.
type Options struct {
	InstanceID  string        // this instance's name (fencing owner, console)
	OfferTTL    time.Duration // how long a rider has to answer (15s)
	Radii       []float64     // search radii in metres, widened in turn (3, 5, 8 km)
	Candidates  int           // riders ranked by road ETA per attempt (8)
	RetryEvery  time.Duration // when nobody was found (3s)
	GiveUpAfter time.Duration // job becomes UNASSIGNED (5 min of searching)
	// A rider on a job who goes silent this long is lost: before pickup the
	// job goes back to searching; after pickup it is flagged for support.
	RiderLostAfter time.Duration // 60s
	WatchEvery     time.Duration // how often active deliveries are checked (10s)
	// StallAfter: a rider who is online but still hasn't reached pickup this
	// long after their pickup ETA is replaced (app restarted and lost the
	// trip, stuck, or ignoring it). Default 15 min.
	StallAfter time.Duration
	// Conditions (rain, heavy traffic) stretch offered pickup ETAs and how
	// long an order may look for a rider. Optional: normal if nil.
	Conditions  *conditions.Reader
	FallbackMps float64 // straight-line speed if Valhalla is down (6 m/s)
	// Strategy: "batch" (default) collects jobs for BatchWindow and assigns
	// them together optimally (Hungarian); "greedy" offers each job to its
	// own fastest rider at once (Phase 2). See decision 0008.
	Strategy    string
	BatchWindow time.Duration // 2s
}

// Matching strategies.
const (
	StrategyBatch  = "batch"
	StrategyGreedy = "greedy"
)

func (o *Options) defaults() {
	if o.InstanceID == "" {
		o.InstanceID = "dispatch"
	}
	if o.OfferTTL == 0 {
		o.OfferTTL = 15 * time.Second
	}
	if len(o.Radii) == 0 {
		o.Radii = []float64{3_000, 5_000, 8_000}
	}
	if o.Candidates == 0 {
		o.Candidates = 8
	}
	if o.RetryEvery == 0 {
		o.RetryEvery = 3 * time.Second
	}
	if o.GiveUpAfter == 0 {
		o.GiveUpAfter = 5 * time.Minute
	}
	if o.RiderLostAfter == 0 {
		o.RiderLostAfter = 60 * time.Second
	}
	if o.StallAfter == 0 {
		o.StallAfter = 15 * time.Minute
	}
	if o.WatchEvery == 0 {
		o.WatchEvery = 10 * time.Second
	}
	if o.FallbackMps == 0 {
		o.FallbackMps = 6
	}
	if o.Strategy == "" {
		o.Strategy = StrategyBatch
	}
	if o.BatchWindow == 0 {
		o.BatchWindow = 2 * time.Second
	}
}

// Event is an input to the engine.
type Event interface{ isEvent() }

// PartitionsAssigned: Kafka gave this instance these job-events partitions.
type PartitionsAssigned struct{ Partitions []int32 }

// PartitionsRevoked: Kafka took these partitions away (Lost: without a
// clean handover, e.g. our session expired while we were paused).
type PartitionsRevoked struct {
	Partitions []int32
	Lost       bool
}

// JobCreated: a new job in one of our partitions.
type JobCreated struct {
	JobID     string
	Partition int32
}

// JobCancelled: a job was cancelled by the platform.
type JobCancelled struct{ JobID string }

// OfferResolved: a rider answered an offer for one of our jobs (the change
// was already applied by whichever instance processed the answer).
type OfferResolved struct {
	JobID, OfferID, RiderID string
	Outcome                 jobs.AnswerOutcome
}

type offerExpired struct{ offerID, jobID string }

type heartbeat struct{}

// watchNow checks active deliveries for lost riders at once (tests).
type watchNow struct{}

// tickNow runs the periodic retry/expiry sweep at once (tests).
type tickNow struct{}

func (PartitionsAssigned) isEvent() {}
func (PartitionsRevoked) isEvent()  {}
func (JobCreated) isEvent()         {}
func (JobCancelled) isEvent()       {}
func (OfferResolved) isEvent()      {}
func (offerExpired) isEvent()       {}
func (tickNow) isEvent()            {}
func (heartbeat) isEvent()          {}
func (watchNow) isEvent()           {}

// pending is a job this instance is still working on.
type pending struct {
	job      jobs.Job
	since    time.Time       // searching since (creation, or when its rider was lost)
	declined map[string]bool // riders who declined or let an offer expire
	radius   int             // index into Options.Radii
	nextTry  time.Time
	offer    *jobs.Offer // the open offer, if any
}

type request struct {
	ev   Event
	done chan error
}

// Engine owns some partitions of job-events — and therefore some zones of
// the city — and matches their jobs. It runs in a single goroutine: every
// input is handled one at a time, so there are no locks.
//
// Every owner-only database write carries the partition's epoch (a fencing
// token). If another instance has since taken the partition over, the
// write is refused and this instance drops the partition's work.
// See docs/decisions/0007.
type Engine struct {
	store     *jobs.Store
	riders    *Riders
	router    Matrixer
	log       *slog.Logger
	opts      Options
	registry  *Registry // optional: console view of instances and events
	lastWatch time.Time
	lostSince map[string]time.Time // job -> when its rider was first seen missing
	alerted   map[string]bool      // jobs already flagged "rider lost after pickup"
	now       func() time.Time

	inbox   chan request
	stopped chan struct{}
	owned   map[int32]int64 // partition -> epoch
	pending map[string]*pending
	m       *engineMetrics
}

// New returns an engine. Run it, then feed it events with Handle.
func New(store *jobs.Store, riders *Riders, router Matrixer, registry *Registry, log *slog.Logger, reg prometheus.Registerer, opts Options) *Engine {
	opts.defaults()
	return &Engine{
		store: store, riders: riders, router: router, registry: registry, opts: opts, now: time.Now,
		log:   log.With("instance", opts.InstanceID),
		inbox: make(chan request), stopped: make(chan struct{}),
		owned: make(map[int32]int64), pending: make(map[string]*pending), m: newEngineMetrics(reg),
	}
}

// Handle submits an event and waits until the engine has fully processed
// it. Kafka consumers commit offsets only after Handle returns nil.
func (e *Engine) Handle(ctx context.Context, ev Event) error {
	req := request{ev: ev, done: make(chan error, 1)}
	select {
	case e.inbox <- req:
	case <-ctx.Done():
		return ctx.Err()
	case <-e.stopped:
		return errors.New("dispatch engine stopped")
	}
	select {
	case err := <-req.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Run processes events until ctx is cancelled.
func (e *Engine) Run(ctx context.Context) error {
	defer close(e.stopped)
	e.event(ctx, "started", fmt.Sprintf("instance started (%s matching), waiting for partitions", e.opts.Strategy))
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	batch := time.NewTicker(e.opts.BatchWindow)
	defer batch.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case req := <-e.inbox:
			req.done <- e.handle(ctx, req.ev)
		case <-tick.C:
			e.retryDue(ctx)
			e.heartbeat(ctx)
			if e.now().Sub(e.lastWatch) >= e.opts.WatchEvery {
				e.watchActive(ctx)
			}
		case <-batch.C:
			if e.opts.Strategy == StrategyBatch {
				e.matchBatch(ctx)
			}
		}
	}
}

func (e *Engine) handle(ctx context.Context, ev Event) error {
	switch ev := ev.(type) {
	case PartitionsAssigned:
		return e.onAssigned(ctx, ev)
	case PartitionsRevoked:
		e.onRevoked(ctx, ev)
		return nil
	case JobCreated:
		return e.onJobCreated(ctx, ev)
	case JobCancelled:
		return e.onJobCancelled(ctx, ev)
	case OfferResolved:
		return e.onResolved(ctx, ev)
	case offerExpired:
		return e.onExpired(ctx, ev)
	case heartbeat:
		e.heartbeat(ctx)
		return nil
	case watchNow:
		e.watchActive(ctx)
		return nil
	case tickNow:
		e.retryDue(ctx)
		return nil
	}
	return fmt.Errorf("dispatch: unknown event %T", ev)
}

// ---- Ownership --------------------------------------------------------------

func (e *Engine) onAssigned(ctx context.Context, ev PartitionsAssigned) error {
	if len(ev.Partitions) == 0 {
		return nil
	}
	epochs := map[int32]int64{}
	for _, p := range ev.Partitions {
		epoch, err := e.store.AcquirePartition(ctx, p, e.opts.InstanceID)
		if err != nil {
			return fmt.Errorf("dispatch: acquire partition %d: %w", p, err)
		}
		e.owned[p] = epoch
		epochs[p] = epoch
	}

	// Load the work that now belongs to us: open jobs and open offers.
	open, err := e.store.OpenJobs(ctx, ev.Partitions)
	if err != nil {
		return err
	}
	for _, j := range open {
		if _, ok := e.pending[j.ID]; ok {
			continue
		}
		declined, err := e.store.DeclinedRiders(ctx, j.ID)
		if err != nil {
			return err
		}
		p := &pending{job: j, since: j.CreatedAt, declined: map[string]bool{}}
		for _, r := range declined {
			p.declined[r] = true
		}
		e.pending[j.ID] = p
	}
	offers, err := e.store.PendingOffers(ctx, ev.Partitions)
	if err != nil {
		return err
	}
	for _, o := range offers {
		if p, ok := e.pending[o.JobID]; ok {
			o := o
			p.offer = &o
		}
		e.scheduleExpiry(o)
	}

	e.m.rebalances.WithLabelValues("assigned").Inc()
	e.updateOwnedGauge()
	e.event(ctx, "assigned", fmt.Sprintf("took partitions %v (epochs %v) · %d open jobs, %d open offers",
		sorted(ev.Partitions), epochs, len(open), len(offers)))
	e.heartbeat(ctx)
	return nil
}

func (e *Engine) onRevoked(ctx context.Context, ev PartitionsRevoked) {
	for _, p := range ev.Partitions {
		delete(e.owned, p)
	}
	dropped := e.dropPartitions(ev.Partitions)
	kind := "revoked"
	if ev.Lost {
		kind = "lost"
	}
	e.m.rebalances.WithLabelValues(kind).Inc()
	e.updateOwnedGauge()
	e.event(ctx, kind, fmt.Sprintf("gave up partitions %v · dropped %d jobs (new owner takes over)", sorted(ev.Partitions), dropped))
	e.heartbeat(ctx)
}

// dropPartitions forgets jobs in the given partitions (their open offers'
// timers become no-ops: the new owner re-arms its own).
func (e *Engine) dropPartitions(ps []int32) int {
	n := 0
	for id, p := range e.pending {
		if slices.Contains(ps, p.job.Partition) {
			delete(e.pending, id)
			n++
		}
	}
	return n
}

// fence returns the fencing token for a partition we own.
func (e *Engine) fence(p int32) (jobs.Fence, bool) {
	epoch, ok := e.owned[p]
	return jobs.Fence{Partition: p, Epoch: epoch}, ok
}

// fenced handles a write refused for a stale epoch: another instance owns
// the partition now (we were probably paused). Stop acting on it at once;
// Kafka will tell us formally when we next poll.
func (e *Engine) fenced(ctx context.Context, partition int32, what string) {
	epoch := e.owned[partition]
	delete(e.owned, partition)
	dropped := e.dropPartitions([]int32{partition})
	e.m.fencedWrites.Inc()
	e.updateOwnedGauge()
	e.log.Warn("write refused: partition now owned by another instance", "partition", partition, "stale_epoch", epoch, "write", what)
	e.event(ctx, "fenced", fmt.Sprintf("STALE WRITE REFUSED — %s on partition %d with old epoch %d; dropped %d jobs",
		what, partition, epoch, dropped))
}

// ---- Jobs -------------------------------------------------------------------

func (e *Engine) onJobCreated(ctx context.Context, ev JobCreated) error {
	if _, ok := e.owned[ev.Partition]; !ok {
		return nil // not ours (any more)
	}
	if _, ok := e.pending[ev.JobID]; ok {
		return nil // duplicate delivery, or already loaded on takeover
	}
	job, err := e.store.Get(ctx, ev.JobID)
	if errors.Is(err, jobs.ErrNotFound) {
		e.log.Warn("job event for unknown job", "job_id", ev.JobID)
		return nil
	}
	if err != nil {
		return err
	}
	if job.Status != jobs.Searching {
		return nil // already handled (redelivered after a restart)
	}
	p := &pending{job: job, since: job.CreatedAt, declined: map[string]bool{}}
	e.pending[job.ID] = p
	e.m.jobsReceived.Inc()
	return e.matchOrQueue(ctx, p)
}

// matchOrQueue matches now (greedy) or leaves the job for the next batch.
func (e *Engine) matchOrQueue(ctx context.Context, p *pending) error {
	if e.opts.Strategy == StrategyBatch {
		p.nextTry = time.Time{} // due in the next batch
		return nil
	}
	return e.match(ctx, p)
}

func (e *Engine) onJobCancelled(ctx context.Context, ev JobCancelled) error {
	// Who to free: the rider holding an open offer for this job (only the
	// owner knows — the offer is not on the job row), or the rider already
	// assigned to it.
	var riders []string
	if p, ok := e.pending[ev.JobID]; ok && p.offer != nil {
		riders = append(riders, p.offer.RiderID)
	}
	delete(e.pending, ev.JobID)

	job, err := e.store.Get(ctx, ev.JobID)
	if err != nil {
		return ignoreNotFound(err)
	}
	if job.RiderID != "" {
		riders = append(riders, job.RiderID)
	}
	for _, r := range riders {
		if err := e.riders.SetAvailable(ctx, r); err != nil {
			return err
		}
		_ = e.riders.ReleaseLease(ctx, r, job.ID)
		sendResult(ctx, e.riders, e.log, r, "", riderv1.OfferResult_OUTCOME_CANCELLED)
	}
	return nil
}

func (e *Engine) onResolved(ctx context.Context, ev OfferResolved) error {
	p, ok := e.pending[ev.JobID]
	if !ok {
		return nil
	}
	switch ev.Outcome {
	case jobs.AnswerAssigned:
		delete(e.pending, ev.JobID)
		e.event(ctx, "assigned_job", fmt.Sprintf("job …%s assigned to %s", short(ev.JobID), ev.RiderID))
	case jobs.AnswerDeclined:
		p.offer = nil
		p.declined[ev.RiderID] = true
		p.job.Status = jobs.Searching
		return e.matchOrQueue(ctx, p) // on to the next rider
	case jobs.AnswerTooLate:
	}
	return nil
}

func (e *Engine) onExpired(ctx context.Context, ev offerExpired) error {
	p, ok := e.pending[ev.jobID]
	if !ok {
		return nil // not ours any more, or already resolved
	}
	fence, ok := e.fence(p.job.Partition)
	if !ok {
		return nil
	}
	offer, expired, err := e.store.ExpireOffer(ctx, fence, ev.offerID)
	if errors.Is(err, jobs.ErrFenced) {
		e.fenced(ctx, p.job.Partition, "expire offer")
		return nil
	}
	if err != nil || !expired {
		return err // already answered or closed
	}
	e.m.offers.WithLabelValues("expired").Inc()
	_ = e.riders.SetAvailable(ctx, offer.RiderID)
	_ = e.riders.ReleaseLease(ctx, offer.RiderID, offer.JobID)
	sendResult(ctx, e.riders, e.log, offer.RiderID, offer.ID, riderv1.OfferResult_OUTCOME_EXPIRED)
	p.offer = nil
	p.declined[offer.RiderID] = true
	p.job.Status = jobs.Searching
	return e.matchOrQueue(ctx, p)
}

// searchLimit is how long a job may look for a rider: the platform's
// choice for this job, else the engine default.
// In bad conditions (rain) riders free up more slowly, so the limit is
// stretched by the same factor as every estimate.
func (e *Engine) searchLimit(ctx context.Context, j jobs.Job) time.Duration {
	limit := e.opts.GiveUpAfter
	if j.SearchTimeoutS > 0 {
		limit = time.Duration(j.SearchTimeoutS) * time.Second
	}
	return time.Duration(float64(limit) * e.opts.Conditions.Factor(ctx)).Round(time.Second)
}

// Waiting time in batch matching: each second an order has waited counts
// as waitWeight seconds of pickup time saved, up to waitCredit. When riders
// are short, orders that have waited long are served before newer ones
// that happen to be closer (which would otherwise starve them into timing
// out). A customer who has already waited feels extra minutes more, hence
// a weight above 1.
const (
	waitCredit = 10 * time.Minute
	waitWeight = 2.0
)

// retryDue retries jobs whose wait has passed, and gives up on old ones.
func (e *Engine) retryDue(ctx context.Context) {
	now := e.now()
	for id, p := range e.pending {
		if p.offer != nil {
			// Safety net: the expiry timer's event can be lost (engine busy
			// for 30 s, e.g. a saturated router). Never leave an offer open.
			if now.After(p.offer.ExpiresAt.Add(offerSweepGrace)) {
				if err := e.onExpired(ctx, offerExpired{offerID: p.offer.ID, jobID: id}); err != nil {
					e.log.Warn("sweep: expire offer failed", "job_id", id, "error", err)
				}
			}
			continue
		}
		if now.Before(p.nextTry) {
			continue
		}
		if limit := e.searchLimit(ctx, p.job); now.Sub(p.since) > limit {
			fence, ok := e.fence(p.job.Partition)
			if !ok {
				continue
			}
			err := e.store.MarkUnassigned(ctx, fence, id, "no rider free within "+limit.String()+": all delivery partners nearby were busy")
			switch {
			case errors.Is(err, jobs.ErrFenced):
				e.fenced(ctx, p.job.Partition, "give up on job")
				continue
			case err == nil:
				e.m.unassigned.Inc()
			}
			delete(e.pending, id)
			continue
		}
		if e.opts.Strategy == StrategyBatch {
			continue // picked up by the next batch
		}
		if err := e.match(ctx, p); err != nil {
			e.log.Warn("match failed, will retry", "job_id", id, "error", err)
			p.nextTry = now.Add(e.opts.RetryEvery)
		}
	}
}

// match finds the best available rider for a job and offers it to them.
func (e *Engine) match(ctx context.Context, p *pending) error {
	fence, ok := e.fence(p.job.Partition)
	if !ok {
		delete(e.pending, p.job.ID)
		return nil
	}
	start := e.now()
	defer func() { e.m.matchSeconds.Observe(time.Since(start).Seconds()) }()

	var candidates []Candidate
	for {
		var err error
		candidates, err = e.riders.Nearby(ctx, p.job.AppID, p.job.Pickup, e.opts.Radii[p.radius], e.opts.Candidates, p.declined)
		if err != nil {
			return err
		}
		if len(candidates) > 0 || p.radius == len(e.opts.Radii)-1 {
			break
		}
		p.radius++ // nobody close: widen the search
	}
	if len(candidates) == 0 {
		p.nextTry = e.now().Add(e.opts.RetryEvery)
		return nil
	}

	e.rank(ctx, p.job.Pickup, candidates)

	for _, c := range candidates {
		ok, err := e.riders.TryLease(ctx, c.ID, p.job.ID, e.opts.OfferTTL+5*time.Second)
		if err != nil {
			return err
		}
		if !ok {
			continue // another job is offering this rider something
		}
		offer, err := e.store.OfferJob(ctx, fence, p.job.ID, c.ID, int(c.ETAS*e.opts.Conditions.Factor(ctx)), e.opts.OfferTTL)
		switch {
		case errors.Is(err, jobs.ErrFenced):
			_ = e.riders.ReleaseLease(ctx, c.ID, p.job.ID)
			e.fenced(ctx, p.job.Partition, "offer job")
			return nil
		case errors.Is(err, jobs.ErrRiderBusy):
			_ = e.riders.ReleaseLease(ctx, c.ID, p.job.ID)
			continue
		case errors.Is(err, jobs.ErrConflict):
			// Job is no longer SEARCHING (cancelled meanwhile).
			_ = e.riders.ReleaseLease(ctx, c.ID, p.job.ID)
			delete(e.pending, p.job.ID)
			return nil
		case err != nil:
			_ = e.riders.ReleaseLease(ctx, c.ID, p.job.ID)
			return err
		}

		p.offer = &offer
		p.job.Status = jobs.Offered
		e.m.offers.WithLabelValues("sent").Inc()
		_ = e.riders.SetState(ctx, c.ID, StateOffered)
		e.sendOffer(ctx, offer, p.job)
		e.scheduleExpiry(offer)
		e.log.Info("job offered", "job_id", p.job.ID, "rider_id", c.ID, "pickup_eta_s", int(c.ETAS),
			"straight_m", int(c.StraightM), "candidates", len(candidates), "partition", fence.Partition, "epoch", fence.Epoch)
		return nil
	}
	p.nextTry = e.now().Add(e.opts.RetryEvery) // everyone was taken; try again soon
	return nil
}

// matchBatch assigns every waiting job in one go: gather each job's
// candidate riders, get ALL their road times to ALL pickups in one matrix
// call, and solve for the lowest total pickup time (Hungarian algorithm).
// A rider can be a candidate for several jobs; the solver gives each rider
// to at most one.
func (e *Engine) matchBatch(ctx context.Context) {
	now := e.now()
	var due []*pending
	// Every waiting job, in every batch: the batch IS the retry. (A retry
	// delay here would let a newer order take a rider who just freed up
	// while an older one sits out its delay.)
	for _, p := range e.pending {
		if _, owned := e.owned[p.job.Partition]; owned && p.offer == nil {
			due = append(due, p)
		}
	}
	if len(due) == 0 {
		return
	}
	sort.Slice(due, func(i, j int) bool { return due[i].job.CreatedAt.Before(due[j].job.CreatedAt) })
	start := time.Now()

	// 1. Candidates per job (widening the radius for jobs with nobody close).
	var riders []Candidate
	index := map[string]int{}
	allowed := make([]map[int]bool, len(due))
	for i, p := range due {
		cs, err := e.nearby(ctx, p)
		if err != nil {
			e.log.Warn("batch: candidate search failed", "job_id", p.job.ID, "error", err)
		}
		allowed[i] = map[int]bool{}
		for _, c := range cs {
			k, ok := index[c.ID]
			if !ok {
				k = len(riders)
				index[c.ID] = k
				riders = append(riders, c)
			}
			allowed[i][k] = true
		}
		if len(cs) == 0 {
			p.nextTry = now.Add(e.opts.RetryEvery)
		}
	}
	if len(riders) == 0 {
		return
	}

	// 2. One matrix: every candidate rider -> every pickup.
	sources := make([]geo.LatLng, len(riders))
	for k, r := range riders {
		sources[k] = r.Pos
	}
	pickups := make([]geo.LatLng, len(due))
	for i, p := range due {
		pickups[i] = p.job.Pickup
	}
	mctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	times, err := e.router.Matrix(mctx, sources, pickups, valhalla.CostingMotorcycle)
	cancel()
	if err != nil {
		e.m.degraded.Inc()
		e.log.Warn("valhalla matrix failed; batch uses straight-line estimates", "error", err)
	}
	eta := make([][]float64, len(due))  // pickup time, rider k -> job i
	cost := make([][]float64, len(due)) // what the matcher minimises
	for i := range due {
		eta[i] = make([]float64, len(riders))
		cost[i] = make([]float64, len(riders))
		// Longer-waiting orders are cheaper to serve: when there are more
		// orders than riders, they win (see waitCredit).
		credit := waitWeight * min(now.Sub(due[i].since), waitCredit).Seconds()
		for k := range riders {
			switch {
			case !allowed[i][k]:
				eta[i][k] = matching.Forbidden
			case err != nil:
				eta[i][k] = geo.DistanceMeters(riders[k].Pos, pickups[i]) / e.opts.FallbackMps
			case times[k][i] == valhalla.Unreachable:
				eta[i][k] = matching.Forbidden
			default:
				eta[i][k] = times[k][i]
			}
			cost[i][k] = eta[i][k]
			if eta[i][k] != matching.Forbidden {
				cost[i][k] += waitWeight*waitCredit.Seconds() - credit // stays >= the pickup time
			}
		}
	}

	// 3. Solve, then offer.
	assign := matching.Optimal(cost)
	total, matched := matching.Total(eta, assign)
	e.m.batchJobs.Observe(float64(len(due)))
	e.m.matchSeconds.Observe(time.Since(start).Seconds())
	for i, k := range assign {
		p := due[i]
		if k == matching.Unassigned {
			if p.nextTry.Before(now) {
				p.nextTry = now.Add(e.opts.RetryEvery)
			}
			continue
		}
		c := riders[k]
		c.ETAS = eta[i][k]
		if err := e.offerTo(ctx, p, c, len(allowed[i])); err != nil {
			e.log.Warn("batch: offer failed", "job_id", p.job.ID, "error", err)
		}
	}
	if len(due) > 1 {
		e.log.Info("batch matched", "jobs", len(due), "riders", len(riders), "matched", matched,
			"avg_pickup_eta_s", int(total/float64(max(1, matched))), "took_ms", time.Since(start).Milliseconds())
	}
}

// nearby finds a job's candidates, widening the radius if nobody is close.
func (e *Engine) nearby(ctx context.Context, p *pending) ([]Candidate, error) {
	for {
		cs, err := e.riders.Nearby(ctx, p.job.AppID, p.job.Pickup, e.opts.Radii[p.radius], e.opts.Candidates, p.declined)
		if err != nil || len(cs) > 0 || p.radius == len(e.opts.Radii)-1 {
			return cs, err
		}
		p.radius++
	}
}

// offerTo reserves the rider and opens the offer (owner-only, fenced). If
// the rider was taken meanwhile, the job simply waits for the next round.
func (e *Engine) offerTo(ctx context.Context, p *pending, c Candidate, candidates int) error {
	fence, ok := e.fence(p.job.Partition)
	if !ok {
		delete(e.pending, p.job.ID)
		return nil
	}
	ok, err := e.riders.TryLease(ctx, c.ID, p.job.ID, e.opts.OfferTTL+5*time.Second)
	if err != nil || !ok {
		return err // someone else is offering this rider something
	}
	offer, err := e.store.OfferJob(ctx, fence, p.job.ID, c.ID, int(c.ETAS*e.opts.Conditions.Factor(ctx)), e.opts.OfferTTL)
	switch {
	case errors.Is(err, jobs.ErrFenced):
		_ = e.riders.ReleaseLease(ctx, c.ID, p.job.ID)
		e.fenced(ctx, p.job.Partition, "offer job")
		return nil
	case errors.Is(err, jobs.ErrRiderBusy):
		_ = e.riders.ReleaseLease(ctx, c.ID, p.job.ID)
		return nil
	case errors.Is(err, jobs.ErrConflict):
		_ = e.riders.ReleaseLease(ctx, c.ID, p.job.ID)
		delete(e.pending, p.job.ID)
		return nil
	case err != nil:
		_ = e.riders.ReleaseLease(ctx, c.ID, p.job.ID)
		return err
	}
	p.offer = &offer
	p.job.Status = jobs.Offered
	e.m.offers.WithLabelValues("sent").Inc()
	_ = e.riders.SetState(ctx, c.ID, StateOffered)
	e.sendOffer(ctx, offer, p.job)
	e.scheduleExpiry(offer)
	e.log.Info("job offered", "job_id", p.job.ID, "rider_id", c.ID, "pickup_eta_s", int(c.ETAS),
		"straight_m", int(c.StraightM), "candidates", candidates, "partition", fence.Partition,
		"epoch", fence.Epoch, "strategy", e.opts.Strategy)
	return nil
}

// rank sorts candidates by real road travel time to the pickup. If Valhalla
// fails, it falls back to straight-line distance at a typical city speed
// (degraded, but dispatch keeps working).
func (e *Engine) rank(ctx context.Context, pickup geo.LatLng, cs []Candidate) {
	sources := make([]geo.LatLng, len(cs))
	for i, c := range cs {
		sources[i] = c.Pos
	}
	mctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	times, err := e.router.Matrix(mctx, sources, []geo.LatLng{pickup}, valhalla.CostingMotorcycle)
	cancel()
	for i := range cs {
		switch {
		case err == nil && times[i][0] != valhalla.Unreachable:
			cs[i].ETAS = times[i][0]
		case err == nil:
			cs[i].ETAS = 1e9 // no road route: last resort only
		default:
			cs[i].ETAS = cs[i].StraightM / e.opts.FallbackMps
		}
	}
	if err != nil {
		e.m.degraded.Inc()
		e.log.Warn("valhalla matrix failed; ranking by straight-line distance", "error", err)
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].ETAS < cs[j].ETAS })
}

// offerSweepGrace is how long past expiry an offer may stay open before the
// periodic sweep expires it (normally its timer does it at once).
const offerSweepGrace = 5 * time.Second

func (e *Engine) scheduleExpiry(o jobs.Offer) {
	wait := time.Until(o.ExpiresAt) + 200*time.Millisecond
	time.AfterFunc(max(wait, 0), func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = e.Handle(ctx, offerExpired{offerID: o.ID, jobID: o.JobID})
	})
}

func (e *Engine) sendOffer(ctx context.Context, o jobs.Offer, job jobs.Job) {
	sendToRider(ctx, e.riders, e.log, o.RiderID, &riderv1.ConnectResponse{Payload: &riderv1.ConnectResponse_Offer{Offer: &riderv1.Offer{
		OfferId:          o.ID,
		JobId:            job.ID,
		Pickup:           &geov1.LatLng{Lat: job.Pickup.Lat, Lng: job.Pickup.Lng},
		Drop:             &geov1.LatLng{Lat: job.Drop.Lat, Lng: job.Drop.Lng},
		PickupEtaSeconds: int32(o.PickupETAS),
		ExpiresAt:        timestamppb.New(o.ExpiresAt),
	}}})
}

// ---- Console ----------------------------------------------------------------

func (e *Engine) heartbeat(ctx context.Context) {
	if e.registry != nil {
		e.registry.Heartbeat(ctx, maps.Clone(e.owned), len(e.pending))
	}
}

func (e *Engine) event(ctx context.Context, kind, msg string) {
	if e.registry != nil {
		e.registry.Event(ctx, kind, msg)
	}
}

func (e *Engine) updateOwnedGauge() { e.m.partitionsOwned.Set(float64(len(e.owned))) }

// ---- Helpers shared with the rider-event handler ----------------------------

func sendToRider(ctx context.Context, riders *Riders, log *slog.Logger, riderID string, msg *riderv1.ConnectResponse) {
	payload, err := proto.Marshal(msg)
	if err == nil {
		err = riders.Send(ctx, riderID, payload)
	}
	if err != nil {
		log.Warn("could not reach rider inbox", "rider_id", riderID, "error", err)
	}
}

func sendResult(ctx context.Context, riders *Riders, log *slog.Logger, riderID, offerID string, outcome riderv1.OfferResult_Outcome) {
	sendToRider(ctx, riders, log, riderID, &riderv1.ConnectResponse{Payload: &riderv1.ConnectResponse_OfferResult{
		OfferResult: &riderv1.OfferResult{OfferId: offerID, Outcome: outcome},
	}})
}

func ignoreNotFound(err error) error {
	if errors.Is(err, jobs.ErrNotFound) {
		return nil
	}
	return err
}

func sorted(ps []int32) []int32 {
	out := slices.Clone(ps)
	slices.Sort(out)
	return out
}

func short(id string) string {
	if len(id) > 6 {
		return id[len(id)-6:]
	}
	return id
}

type engineMetrics struct {
	jobsReceived, unassigned, degraded, fencedWrites prometheus.Counter
	offers, rebalances, ridersLost                   *prometheus.CounterVec
	matchSeconds, batchJobs                          prometheus.Histogram
	partitionsOwned                                  prometheus.Gauge
}

func newEngineMetrics(reg prometheus.Registerer) *engineMetrics {
	m := &engineMetrics{
		jobsReceived: prometheus.NewCounter(prometheus.CounterOpts{Name: "dispatch_jobs_received_total", Help: "Jobs this instance started matching."}),
		unassigned:   prometheus.NewCounter(prometheus.CounterOpts{Name: "dispatch_jobs_unassigned_total", Help: "Jobs given up on."}),
		degraded:     prometheus.NewCounter(prometheus.CounterOpts{Name: "dispatch_degraded_rankings_total", Help: "Rankings done without Valhalla."}),
		fencedWrites: prometheus.NewCounter(prometheus.CounterOpts{Name: "dispatch_fenced_writes_total", Help: "Owner writes refused because the epoch was stale."}),
		offers: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "dispatch_offers_total", Help: "Offers by outcome."},
			[]string{"outcome"}),
		rebalances: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "dispatch_rebalances_total", Help: "Partition changes by kind."},
			[]string{"kind"}),
		matchSeconds: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "dispatch_match_seconds",
			Help: "Time to find, rank and offer a rider.", Buckets: prometheus.ExponentialBuckets(0.002, 2, 12)}),
		ridersLost: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "dispatch_riders_lost_total", Help: "Riders taken off a job (silent before or after pickup, or stalled before pickup)."},
			[]string{"when"}),
		partitionsOwned: prometheus.NewGauge(prometheus.GaugeOpts{Name: "dispatch_partitions_owned", Help: "job-events partitions this instance owns."}),
		batchJobs: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "dispatch_batch_jobs",
			Help: "Jobs solved together per batch.", Buckets: []float64{1, 2, 3, 5, 8, 13, 21, 34, 55}}),
	}
	reg.MustRegister(m.jobsReceived, m.unassigned, m.degraded, m.fencedWrites, m.offers, m.rebalances, m.matchSeconds, m.partitionsOwned, m.batchJobs, m.ridersLost)
	return m
}

// watchActive finds riders who vanished mid-job (phone died, app killed,
// blocked) and acts: before pickup the job goes back to searching so the
// customer still gets their order; after pickup the order is with the
// rider, so the job is flagged once for support.
func (e *Engine) watchActive(ctx context.Context) {
	e.lastWatch = e.now()
	parts := make([]int32, 0, len(e.owned))
	for p := range e.owned {
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return
	}
	active, err := e.store.ActiveDeliveries(ctx, parts)
	if err != nil {
		e.log.Warn("watch: list active deliveries failed", "error", err)
		return
	}
	ids := make([]string, 0, len(active))
	for _, j := range active {
		ids = append(ids, j.RiderID)
	}
	seen, err := e.riders.LastSeen(ctx, ids)
	if err != nil {
		e.log.Warn("watch: last seen failed", "error", err)
		return
	}
	if e.lostSince == nil {
		e.lostSince, e.alerted = map[string]time.Time{}, map[string]bool{}
	}
	now := e.now()
	live := map[string]bool{}
	for _, j := range active {
		live[j.ID] = true
		silent := time.Duration(0)
		if last, ok := seen[j.RiderID]; ok {
			silent = now.Sub(last)
			delete(e.lostSince, j.ID)
		} else {
			// Swept from the online set: silent for at least 30 s already.
			first, ok := e.lostSince[j.ID]
			if !ok {
				first = now
				e.lostSince[j.ID] = now
			}
			silent = now.Sub(first) + 30*time.Second
		}
		if silent < e.opts.RiderLostAfter {
			// Online, but not getting to the pickup at all?
			if j.Status == jobs.Assigned && j.AssignedAt != nil {
				late := now.Sub(*j.AssignedAt) - time.Duration(j.PickupETAS)*time.Second
				if late >= e.opts.StallAfter {
					e.releaseRider(ctx, j, "stalled", fmt.Sprintf("%s has not reached pickup %s after their ETA; finding another rider", j.RiderID, late.Round(time.Second)))
				}
			}
			continue
		}
		if j.Status == jobs.PickedUp {
			if !e.alerted[j.ID] {
				// Once per job, ever: the flag is kept in the timeline, so
				// a restarted instance doesn't raise it again.
				added, err := e.store.NoteOnce(ctx, j.ID, jobs.PickedUp, supportMarker,
					fmt.Sprintf("%s has been offline for %s with the order — %s", j.RiderID, silent.Round(time.Second), supportMarker))
				if err != nil {
					continue // retry on the next check
				}
				e.alerted[j.ID] = true
				if added {
					e.m.ridersLost.WithLabelValues("after_pickup").Inc()
					e.event(ctx, "rider_lost", fmt.Sprintf("rider %s offline with job …%s (picked up): flagged for support", j.RiderID, short(j.ID)))
				}
			}
			continue
		}
		e.releaseRider(ctx, j, "before_pickup", fmt.Sprintf("%s went offline for %s before pickup; finding another rider", j.RiderID, silent.Round(time.Second)))
	}
	for id := range e.lostSince {
		if !live[id] {
			delete(e.lostSince, id)
		}
	}
	for id := range e.alerted {
		if !live[id] {
			delete(e.alerted, id)
		}
	}
}

// supportMarker ends the timeline line that flags a job for support.
const supportMarker = "support should contact them"

// releaseRider takes a job back from a rider who will not do it (offline,
// stalled) and offers it to someone else. when labels the metric.
func (e *Engine) releaseRider(ctx context.Context, j jobs.Job, when, why string) {
	fence, ok := e.fence(j.Partition)
	if !ok {
		return
	}
	job, err := e.store.ReleaseRider(ctx, fence, j.ID, j.RiderID, why)
	switch {
	case errors.Is(err, jobs.ErrFenced):
		e.fenced(ctx, j.Partition, "release lost rider")
		return
	case errors.Is(err, jobs.ErrConflict):
		return // it moved on meanwhile (picked up, cancelled)
	case err != nil:
		e.log.Warn("watch: release lost rider failed", "job_id", j.ID, "error", err)
		return
	}
	delete(e.lostSince, j.ID)
	e.m.ridersLost.WithLabelValues(when).Inc()
	// Free the rider's state, so if their app comes back they start clean.
	_ = e.riders.SetAvailable(ctx, j.RiderID)
	_ = e.riders.ReleaseLease(ctx, j.RiderID, j.ID)
	sendResult(ctx, e.riders, e.log, j.RiderID, "", riderv1.OfferResult_OUTCOME_CANCELLED)
	e.event(ctx, "rider_lost", fmt.Sprintf("rider %s replaced (%s): job …%s back to searching", j.RiderID, when, short(j.ID)))
	p := &pending{job: job, since: e.now(), declined: map[string]bool{j.RiderID: true}}
	e.pending[job.ID] = p
	if err := e.matchOrQueue(ctx, p); err != nil {
		e.log.Warn("watch: rematch failed, will retry", "job_id", job.ID, "error", err)
	}
}
