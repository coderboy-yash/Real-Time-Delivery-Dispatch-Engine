package dispatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	geov1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/geo/v1"
	riderv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/rider/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/valhalla"
)

// Matrixer gives road travel times (Valhalla).
type Matrixer interface {
	Matrix(ctx context.Context, sources, targets []geo.LatLng, costing string) ([][]float64, error)
}

// Options tunes matching.
type Options struct {
	OfferTTL     time.Duration // how long a rider has to answer (15s)
	Radii        []float64     // search radii in metres, widened in turn (3, 5, 8 km)
	Candidates   int           // riders ranked by road ETA per attempt (8)
	RetryEvery   time.Duration // when nobody was found (3s)
	GiveUpAfter  time.Duration // job becomes UNASSIGNED (5 min)
	FallbackMps  float64       // straight-line speed if Valhalla is down (6 m/s)
	ConsumerName string        // for processed_events ("dispatch")
}

func (o *Options) defaults() {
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
	if o.FallbackMps == 0 {
		o.FallbackMps = 6
	}
	if o.ConsumerName == "" {
		o.ConsumerName = "dispatch"
	}
}

// Event is an input to the engine.
type Event interface{ isEvent() }

// JobCreated: a new job to match.
type JobCreated struct{ JobID string }

// JobCancelled: a job was cancelled by the platform.
type JobCancelled struct{ JobID string }

// OfferAnswered: a rider accepted or declined.
type OfferAnswered struct {
	EventID, RiderID, OfferID string
	Accepted                  bool
}

// TripProgressed: the assigned rider reached a stage.
type TripProgressed struct {
	EventID, RiderID, JobID string
	Stage                   jobs.TripStage
}

type offerExpired struct{ offerID, jobID string }

func (JobCreated) isEvent()     {}
func (JobCancelled) isEvent()   {}
func (OfferAnswered) isEvent()  {}
func (TripProgressed) isEvent() {}
func (offerExpired) isEvent()   {}

// pending is a job dispatch is still working on.
type pending struct {
	job      jobs.Job
	declined map[string]bool // riders who declined or let the offer expire
	radius   int             // index into Options.Radii
	nextTry  time.Time
	offer    *jobs.Offer // the open offer, if any
}

type request struct {
	ev   Event
	done chan error
}

// Engine runs matching in a single goroutine: every input — a new job, a
// rider's answer, trip progress, an offer timing out, a retry tick — is
// handled one at a time. No locks, and no two goroutines ever decide about
// the same job at once. (Phase 3 runs one engine per zone.)
type Engine struct {
	store  *jobs.Store
	riders *Riders
	router Matrixer
	log    *slog.Logger
	opts   Options
	now    func() time.Time

	inbox   chan request
	pending map[string]*pending
	m       *engineMetrics
}

// New returns an engine. Call Recover, then Run.
func New(store *jobs.Store, riders *Riders, router Matrixer, log *slog.Logger, reg prometheus.Registerer, opts Options) *Engine {
	opts.defaults()
	return &Engine{
		store: store, riders: riders, router: router, log: log, opts: opts, now: time.Now,
		inbox: make(chan request), pending: make(map[string]*pending), m: newEngineMetrics(reg),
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
	}
	select {
	case err := <-req.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Recover reloads unfinished work after a (re)start: every SEARCHING or
// OFFERED job, and a timer for every open offer. Must run before Run.
func (e *Engine) Recover(ctx context.Context) error {
	open, err := e.store.OpenJobs(ctx)
	if err != nil {
		return fmt.Errorf("dispatch: recover jobs: %w", err)
	}
	for _, j := range open {
		e.pending[j.ID] = &pending{job: j, declined: map[string]bool{}}
	}
	offers, err := e.store.PendingOffers(ctx)
	if err != nil {
		return fmt.Errorf("dispatch: recover offers: %w", err)
	}
	for _, o := range offers {
		if p, ok := e.pending[o.JobID]; ok {
			o := o
			p.offer = &o
		}
		e.scheduleExpiry(o)
	}
	e.log.Info("dispatch recovered", "open_jobs", len(open), "open_offers", len(offers))
	return nil
}

// Run processes events until ctx is cancelled.
func (e *Engine) Run(ctx context.Context) error {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case req := <-e.inbox:
			req.done <- e.handle(ctx, req.ev)
		case <-tick.C:
			e.retryDue(ctx)
		}
	}
}

func (e *Engine) handle(ctx context.Context, ev Event) error {
	switch ev := ev.(type) {
	case JobCreated:
		return e.onJobCreated(ctx, ev)
	case JobCancelled:
		return e.onJobCancelled(ctx, ev)
	case OfferAnswered:
		return e.onAnswer(ctx, ev)
	case TripProgressed:
		return e.onTrip(ctx, ev)
	case offerExpired:
		return e.onExpired(ctx, ev)
	}
	return fmt.Errorf("dispatch: unknown event %T", ev)
}

func (e *Engine) onJobCreated(ctx context.Context, ev JobCreated) error {
	if _, ok := e.pending[ev.JobID]; ok {
		return nil // duplicate delivery: already working on it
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
		return nil // already handled (e.g. event redelivered after restart)
	}
	p := &pending{job: job, declined: map[string]bool{}}
	e.pending[job.ID] = p
	e.m.jobsReceived.Inc()
	return e.match(ctx, p)
}

func (e *Engine) onJobCancelled(ctx context.Context, ev JobCancelled) error {
	// Who to free: the rider holding an open offer for this job (only the
	// engine knows — the offer is not on the job row), or the rider
	// already assigned to it.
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
		e.sendResult(ctx, r, "", riderv1.OfferResult_OUTCOME_CANCELLED)
	}
	return nil
}

func (e *Engine) onAnswer(ctx context.Context, ev OfferAnswered) error {
	outcome, offer, err := e.store.AnswerOffer(ctx, e.opts.ConsumerName, ev.EventID, ev.OfferID, ev.RiderID, ev.Accepted)
	if errors.Is(err, jobs.ErrDuplicate) {
		return nil
	}
	if err != nil {
		return err
	}
	switch outcome {
	case jobs.AnswerAssigned:
		e.m.offers.WithLabelValues("accepted").Inc()
		delete(e.pending, offer.JobID)
		_ = e.riders.SetState(ctx, ev.RiderID, StateOnJob)
		_ = e.riders.ReleaseLease(ctx, ev.RiderID, offer.JobID)
		e.sendResult(ctx, ev.RiderID, ev.OfferID, riderv1.OfferResult_OUTCOME_ASSIGNED)
		e.log.Info("job assigned", "job_id", offer.JobID, "rider_id", ev.RiderID, "pickup_eta_s", offer.PickupETAS)

	case jobs.AnswerDeclined:
		e.m.offers.WithLabelValues("declined").Inc()
		_ = e.riders.SetAvailable(ctx, ev.RiderID)
		_ = e.riders.ReleaseLease(ctx, ev.RiderID, offer.JobID)
		if p, ok := e.pending[offer.JobID]; ok {
			p.offer = nil
			p.declined[ev.RiderID] = true
			p.job.Status = jobs.Searching
			return e.match(ctx, p) // straight to the next rider
		}

	case jobs.AnswerTooLate:
		e.m.offers.WithLabelValues("too_late").Inc()
		e.sendResult(ctx, ev.RiderID, ev.OfferID, riderv1.OfferResult_OUTCOME_EXPIRED)
	}
	return nil
}

func (e *Engine) onTrip(ctx context.Context, ev TripProgressed) error {
	job, err := e.store.RecordTrip(ctx, e.opts.ConsumerName, ev.EventID, ev.JobID, ev.RiderID, ev.Stage)
	switch {
	case errors.Is(err, jobs.ErrDuplicate):
		return nil
	case errors.Is(err, jobs.ErrConflict):
		e.log.Warn("trip update refused (wrong status or rider)", "job_id", ev.JobID, "rider_id", ev.RiderID, "stage", ev.Stage)
		return nil
	case err != nil:
		return err
	}
	if job.Status == jobs.Delivered {
		e.m.delivered.Inc()
		return e.riders.SetAvailable(ctx, ev.RiderID)
	}
	return nil
}

func (e *Engine) onExpired(ctx context.Context, ev offerExpired) error {
	offer, ok, err := e.store.ExpireOffer(ctx, ev.offerID)
	if err != nil || !ok {
		return err // already answered or closed: nothing to do
	}
	e.m.offers.WithLabelValues("expired").Inc()
	_ = e.riders.SetAvailable(ctx, offer.RiderID)
	_ = e.riders.ReleaseLease(ctx, offer.RiderID, offer.JobID)
	e.sendResult(ctx, offer.RiderID, offer.ID, riderv1.OfferResult_OUTCOME_EXPIRED)
	if p, ok := e.pending[offer.JobID]; ok {
		p.offer = nil
		p.declined[offer.RiderID] = true
		p.job.Status = jobs.Searching
		return e.match(ctx, p)
	}
	return nil
}

// retryDue retries jobs whose wait has passed, and gives up on old ones.
func (e *Engine) retryDue(ctx context.Context) {
	now := e.now()
	for id, p := range e.pending {
		if p.offer != nil || now.Before(p.nextTry) {
			continue
		}
		if now.Sub(p.job.CreatedAt) > e.opts.GiveUpAfter {
			if err := e.store.MarkUnassigned(ctx, id, "no rider found within "+e.opts.GiveUpAfter.String()); err == nil {
				e.m.unassigned.Inc()
			}
			delete(e.pending, id)
			continue
		}
		if err := e.match(ctx, p); err != nil {
			e.log.Warn("match failed, will retry", "job_id", id, "error", err)
			p.nextTry = now.Add(e.opts.RetryEvery)
		}
	}
}

// match finds the best available rider for a job and offers it to them.
func (e *Engine) match(ctx context.Context, p *pending) error {
	start := e.now()
	defer func() { e.m.matchSeconds.Observe(time.Since(start).Seconds()) }()

	var candidates []Candidate
	for {
		var err error
		candidates, err = e.riders.Nearby(ctx, p.job.Pickup, e.opts.Radii[p.radius], e.opts.Candidates, p.declined)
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
			continue // someone else is offering this rider something
		}
		offer, err := e.store.OfferJob(ctx, p.job.ID, c.ID, int(c.ETAS), e.opts.OfferTTL)
		switch {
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
			"straight_m", int(c.StraightM), "candidates", len(candidates))
		return nil
	}
	p.nextTry = e.now().Add(e.opts.RetryEvery) // everyone was taken; try again soon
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

func (e *Engine) scheduleExpiry(o jobs.Offer) {
	wait := time.Until(o.ExpiresAt) + 200*time.Millisecond
	time.AfterFunc(max(wait, 0), func() {
		// Best effort: if the engine is shutting down this is dropped, and
		// Recover re-arms it on the next start.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = e.Handle(ctx, offerExpired{offerID: o.ID, jobID: o.JobID})
	})
}

func (e *Engine) sendOffer(ctx context.Context, o jobs.Offer, job jobs.Job) {
	msg := &riderv1.ConnectResponse{Payload: &riderv1.ConnectResponse_Offer{Offer: &riderv1.Offer{
		OfferId:          o.ID,
		JobId:            job.ID,
		Pickup:           &geov1.LatLng{Lat: job.Pickup.Lat, Lng: job.Pickup.Lng},
		Drop:             &geov1.LatLng{Lat: job.Drop.Lat, Lng: job.Drop.Lng},
		PickupEtaSeconds: int32(o.PickupETAS),
		ExpiresAt:        timestamppb.New(o.ExpiresAt),
	}}}
	e.send(ctx, o.RiderID, msg)
}

func (e *Engine) sendResult(ctx context.Context, riderID, offerID string, outcome riderv1.OfferResult_Outcome) {
	e.send(ctx, riderID, &riderv1.ConnectResponse{Payload: &riderv1.ConnectResponse_OfferResult{
		OfferResult: &riderv1.OfferResult{OfferId: offerID, Outcome: outcome},
	}})
}

func (e *Engine) send(ctx context.Context, riderID string, msg *riderv1.ConnectResponse) {
	payload, err := proto.Marshal(msg)
	if err == nil {
		err = e.riders.Send(ctx, riderID, payload)
	}
	if err != nil {
		e.log.Warn("could not reach rider inbox", "rider_id", riderID, "error", err)
	}
}

func ignoreNotFound(err error) error {
	if errors.Is(err, jobs.ErrNotFound) {
		return nil
	}
	return err
}

type engineMetrics struct {
	jobsReceived, delivered, unassigned, degraded prometheus.Counter
	offers                                        *prometheus.CounterVec
	matchSeconds                                  prometheus.Histogram
}

func newEngineMetrics(reg prometheus.Registerer) *engineMetrics {
	m := &engineMetrics{
		jobsReceived: prometheus.NewCounter(prometheus.CounterOpts{Name: "dispatch_jobs_received_total", Help: "Jobs dispatch started matching."}),
		delivered:    prometheus.NewCounter(prometheus.CounterOpts{Name: "dispatch_jobs_delivered_total", Help: "Jobs delivered."}),
		unassigned:   prometheus.NewCounter(prometheus.CounterOpts{Name: "dispatch_jobs_unassigned_total", Help: "Jobs given up on."}),
		degraded:     prometheus.NewCounter(prometheus.CounterOpts{Name: "dispatch_degraded_rankings_total", Help: "Rankings done without Valhalla."}),
		offers: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "dispatch_offers_total", Help: "Offers by outcome."},
			[]string{"outcome"}),
		matchSeconds: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "dispatch_match_seconds",
			Help: "Time to find, rank and offer a rider.", Buckets: prometheus.ExponentialBuckets(0.002, 2, 12)}),
	}
	reg.MustRegister(m.jobsReceived, m.delivered, m.unassigned, m.degraded, m.offers, m.matchSeconds)
	return m
}
