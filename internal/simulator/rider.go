package simulator

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	geov1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/geo/v1"
	riderv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/rider/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/valhalla"
)

// Router finds road routes (Valhalla in production).
type Router interface {
	Route(ctx context.Context, from, to geo.LatLng, costing string) (valhalla.Route, error)
}

// Behaviour: how simulated riders answer offers.
const (
	acceptProbability = 0.85 // accept the offer
	rejectProbability = 0.10 // decline it (the rest: ignore it and let it expire)
)

// riderConfig is shared by all riders of a fleet.
type riderConfig struct {
	router    Router
	routeSem  chan struct{} // caps concurrent Valhalla calls
	conn      func(i int) *grpc.ClientConn
	area      geo.BBox // where destinations are picked
	speedup   float64  // simulation speed (1 = real time)
	log       *slog.Logger
	onSent    func()
	onFailure func()
}

// rider is one simulated rider: a goroutine with its own stream, behaving
// like a rider's phone app.
type rider struct {
	id       string
	token    string
	index    int
	rng      *rand.Rand // used only by the rider's own goroutine
	interval time.Duration
	cfg      *riderConfig

	pos     geo.LatLng
	heading float64
	home    *geo.LatLng // idle cruising stays around here, if set
}

func newRider(index int, seed uint64, cred Credential, cfg *riderConfig) *rider {
	rng := rand.New(rand.NewPCG(seed, uint64(index)))
	r := &rider{
		id:       cred.ID,
		token:    cred.Token,
		index:    index,
		rng:      rng,
		interval: time.Duration(2000+rng.IntN(3000)) * time.Millisecond, // 2–5 s
		cfg:      cfg,
	}
	r.pos = randomPoint(rng, cfg.area)
	if cred.Home != nil {
		r.home = cred.Home
		r.pos = randomPointNear(rng, *cred.Home, 100, 1_200, geo.Bengaluru)
	}
	return r
}

// run keeps the rider online until ctx is cancelled, reconnecting on failure.
func (r *rider) run(ctx context.Context) {
	backoff := 500 * time.Millisecond
	for ctx.Err() == nil {
		err := r.session(ctx)
		if ctx.Err() != nil {
			return
		}
		r.cfg.onFailure()
		r.cfg.log.Debug("rider stream ended, reconnecting", "rider_id", r.id, "error", err)
		wait := backoff + time.Duration(r.rng.IntN(500))*time.Millisecond
		switch status.Code(err) {
		case codes.PermissionDenied, codes.Unauthenticated:
			// Deactivated by the app, or a bad token: like a real rider app,
			// don't hammer the server; check back occasionally.
			wait = 30 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		backoff = min(backoff*2, 10*time.Second)
	}
}

// hello identifies the rider: by its agent token, or by bare ID when the
// fleet runs anonymously (local tests).
func (r *rider) hello() *riderv1.Hello {
	if r.token != "" {
		return &riderv1.Hello{AgentToken: r.token}
	}
	return &riderv1.Hello{RiderId: r.id}
}

// trip is a planned route and the real-world speed to drive it at (m/s).
type trip struct {
	path  Path
	speed float64
}

type plannedTrip struct {
	gen  int // which planning request this answers; stale answers are ignored
	trip trip
}

type answer struct {
	offerID  string
	accepted bool
}

// What the rider is doing.
type mode int

const (
	cruising mode = iota // no job: driving around
	toPickup             // assigned: driving to the pickup
	atPickup             // waiting for the order at the pickup
	toDrop               // driving to the drop
)

type activeJob struct {
	jobID        string
	pickup, drop geo.LatLng
}

// session is one connected period. Like a real rider's phone it:
//   - sends its position every interval, moving or not;
//   - answers job offers after a moment's thought (accept / decline / ignore);
//   - once assigned, drives to the pickup, waits, picks up, drives to the
//     drop, and reports each stage;
//   - otherwise cruises between random points.
//
// Routes are planned in background goroutines (a Valhalla call can take a
// moment) so position reports never stop.
func (r *rider) session(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	var background sync.WaitGroup
	defer func() { cancel(); background.Wait() }()

	stream, err := riderv1.NewRiderServiceClient(r.cfg.conn(r.index)).Connect(ctx)
	if err != nil {
		return err
	}
	if err := stream.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Hello{
		Hello: r.hello(),
	}}); err != nil {
		return err
	}

	inbox := make(chan *riderv1.ConnectResponse, 8)
	streamErr := make(chan error, 1)
	go func() {
		for {
			msg, err := stream.Recv()
			if err != nil {
				streamErr <- err
				return
			}
			select {
			case inbox <- msg:
			case <-ctx.Done():
				return
			}
		}
	}()

	plans := make(chan plannedTrip, 1)
	gen := 0
	plan := func(dest *geo.LatLng) {
		gen++
		g, from, seed := gen, r.pos, r.rng.Uint64() // read on this goroutine
		background.Add(1)
		go func() {
			defer background.Done()
			t, err := r.planTrip(ctx, rand.New(rand.NewPCG(seed, uint64(r.index))), from, dest)
			if err != nil {
				return
			}
			select {
			case plans <- plannedTrip{gen: g, trip: t}:
			case <-ctx.Done():
			}
		}()
	}

	answers := make(chan answer, 4)
	offers := map[string]*riderv1.Offer{} // open offers by ID
	var job *activeJob
	state := cruising
	var current *trip
	var started, waitUntil time.Time

	plan(nil)
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	for {
		// 1. Move along the current route and react to arriving.
		speed := 0.0
		if current != nil {
			travelled := time.Since(started).Seconds() * current.speed * r.cfg.speedup
			r.pos, r.heading = current.path.At(travelled)
			speed = current.speed
			if travelled >= current.path.Length() {
				current, speed = nil, 0
				switch state {
				case cruising:
					plan(nil)
				case toPickup:
					if err := r.sendTrip(stream, job.jobID, riderv1.TripUpdate_STAGE_ARRIVED_AT_PICKUP); err != nil {
						return err
					}
					state = atPickup
					waitUntil = time.Now().Add(r.scaled(30+r.rng.IntN(30), time.Second)) // order handover
				case toDrop:
					if err := r.sendTrip(stream, job.jobID, riderv1.TripUpdate_STAGE_DELIVERED); err != nil {
						return err
					}
					state, job = cruising, nil
					plan(nil)
				case atPickup:
				}
			}
		}
		if state == atPickup && time.Now().After(waitUntil) {
			if err := r.sendTrip(stream, job.jobID, riderv1.TripUpdate_STAGE_PICKED_UP); err != nil {
				return err
			}
			state = toDrop
			plan(&job.drop)
		}

		// 2. Report position, like the phone app does every few seconds.
		if err := r.sendLocation(stream, speed); err != nil {
			return err
		}

		// 3. Until the next report: take planned routes, offers, results.
	wait:
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case err := <-streamErr:
				if err == nil {
					err = errors.New("stream closed")
				}
				return err

			case p := <-plans:
				if p.gen == gen { // ignore routes planned for a previous goal
					current, started = &p.trip, time.Now()
				}

			case a := <-answers:
				if err := stream.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_OfferAnswer{
					OfferAnswer: &riderv1.OfferAnswer{OfferId: a.offerID, Accepted: a.accepted},
				}}); err != nil {
					return err
				}

			case msg := <-inbox:
				if err := r.onMessage(ctx, msg, offers, &job, &state, &current, &waitUntil, plan, answers, &background); err != nil {
					return err
				}

			case <-ticker.C:
				break wait
			}
		}
	}
}

// onMessage handles an offer, an offer result, or a trip to resume.
func (r *rider) onMessage(ctx context.Context, msg *riderv1.ConnectResponse, offers map[string]*riderv1.Offer,
	job **activeJob, state *mode, current **trip, waitUntil *time.Time, plan func(*geo.LatLng), answers chan<- answer, background *sync.WaitGroup,
) error {
	switch m := msg.GetPayload().(type) {
	case *riderv1.ConnectResponse_ActiveTrip:
		// Reconnected mid-delivery (the session's state was lost): carry on.
		t := m.ActiveTrip
		*job = &activeJob{
			jobID:  t.GetJobId(),
			pickup: geo.LatLng{Lat: t.GetPickup().GetLat(), Lng: t.GetPickup().GetLng()},
			drop:   geo.LatLng{Lat: t.GetDrop().GetLat(), Lng: t.GetDrop().GetLng()},
		}
		*current = nil
		switch t.GetStage() {
		case riderv1.TripUpdate_STAGE_PICKED_UP:
			*state = toDrop
			plan(&(*job).drop)
		case riderv1.TripUpdate_STAGE_ARRIVED_AT_PICKUP:
			*state, *waitUntil = atPickup, time.Now().Add(r.scaled(10, time.Second))
		default:
			*state = toPickup
			plan(&(*job).pickup)
		}

	case *riderv1.ConnectResponse_Offer:
		offer := m.Offer
		offers[offer.GetOfferId()] = offer
		decline := *job != nil // already busy (should not happen: dispatch only offers free riders)
		roll := r.rng.Float64()
		if !decline && roll >= acceptProbability+rejectProbability {
			return nil // ignore it: the offer will expire and go to someone else
		}
		a := answer{offerID: offer.GetOfferId(), accepted: !decline && roll < acceptProbability}
		think := time.Duration(1000+r.rng.IntN(3000)) * time.Millisecond
		background.Add(1)
		go func() {
			defer background.Done()
			select {
			case <-time.After(think):
				select {
				case answers <- a:
				case <-ctx.Done():
				}
			case <-ctx.Done():
			}
		}()

	case *riderv1.ConnectResponse_OfferResult:
		res := m.OfferResult
		offer := offers[res.GetOfferId()]
		delete(offers, res.GetOfferId())
		switch res.GetOutcome() {
		case riderv1.OfferResult_OUTCOME_ASSIGNED:
			if offer != nil && *job == nil {
				*job = &activeJob{
					jobID:  offer.GetJobId(),
					pickup: geo.LatLng{Lat: offer.GetPickup().GetLat(), Lng: offer.GetPickup().GetLng()},
					drop:   geo.LatLng{Lat: offer.GetDrop().GetLat(), Lng: offer.GetDrop().GetLng()},
				}
				*state, *current = toPickup, nil
				plan(&(*job).pickup)
			}
		case riderv1.OfferResult_OUTCOME_CANCELLED:
			if *job != nil {
				*state, *job, *current = cruising, nil, nil
				plan(nil)
			}
		case riderv1.OfferResult_OUTCOME_EXPIRED, riderv1.OfferResult_OUTCOME_UNSPECIFIED:
		}
	}
	return nil
}

func (r *rider) sendLocation(stream riderv1.RiderService_ConnectClient, speed float64) error {
	err := stream.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Location{
		Location: &riderv1.LocationUpdate{
			Position:       &geov1.LatLng{Lat: r.pos.Lat, Lng: r.pos.Lng},
			HeadingDegrees: float32(r.heading),
			SpeedMps:       float32(speed),
			RecordedAt:     timestamppb.Now(),
		},
	}})
	if err == nil {
		r.cfg.onSent()
	}
	return err
}

func (r *rider) sendTrip(stream riderv1.RiderService_ConnectClient, jobID string, stage riderv1.TripUpdate_Stage) error {
	return stream.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_TripUpdate{
		TripUpdate: &riderv1.TripUpdate{JobId: jobID, Stage: stage, At: timestamppb.Now()},
	}})
}

// scaled converts a real-world duration to simulation time.
func (r *rider) scaled(n int, unit time.Duration) time.Duration {
	return time.Duration(float64(n) * float64(unit) / r.cfg.speedup)
}

// planTrip asks Valhalla for a route from `from` to dest, or to a random
// point 2–8 km away when dest is nil. A random start that turns out to be
// unroutable (a lake, a closed campus) is replaced; for a fixed dest, a
// straight line is used as a last resort.
func (r *rider) planTrip(ctx context.Context, rng *rand.Rand, from geo.LatLng, dest *geo.LatLng) (trip, error) {
	for attempt := 1; ; attempt++ {
		var to geo.LatLng
		switch {
		case dest != nil:
			to = *dest
		default:
			if attempt > 5 {
				from = randomPoint(rng, r.cfg.area)
				attempt = 1
			}
			to = randomPointNear(rng, from, 2_000, 8_000, r.cfg.area)
			if r.home != nil {
				// A real driver waits for orders around their usual zone.
				to = randomPointNear(rng, *r.home, 300, 2_500, geo.Bengaluru)
			}
		}

		select {
		case r.cfg.routeSem <- struct{}{}:
		case <-ctx.Done():
			return trip{}, ctx.Err()
		}
		route, err := r.cfg.router.Route(ctx, from, to, valhalla.CostingMotorcycle)
		<-r.cfg.routeSem

		if ctx.Err() != nil {
			return trip{}, ctx.Err()
		}
		if err == nil && route.DurationS > 0 {
			path := NewPath(route.Points)
			if path.Length() > 50 {
				return trip{path: path, speed: path.Length() / route.DurationS}, nil
			}
		}
		if dest != nil && attempt >= 3 {
			// Can't route to a job location: drive straight there.
			return trip{path: NewPath([]geo.LatLng{from, *dest}), speed: 6}, nil
		}
	}
}
