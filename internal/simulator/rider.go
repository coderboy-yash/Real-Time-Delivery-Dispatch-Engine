package simulator

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"google.golang.org/grpc"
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

// riderConfig is shared by all riders of a fleet.
type riderConfig struct {
	router    Router
	routeSem  chan struct{} // caps concurrent Valhalla calls
	conn      func(i int) *grpc.ClientConn
	area      geo.BBox // where destinations are picked
	log       *slog.Logger
	onSent    func()
	onFailure func()
}

// rider is one simulated rider: a goroutine with its own stream.
type rider struct {
	id       string
	index    int
	rng      *rand.Rand
	interval time.Duration // how often this rider's phone sends GPS
	cfg      *riderConfig

	pos     geo.LatLng
	heading float64
}

func newRider(index int, seed uint64, cfg *riderConfig) *rider {
	rng := rand.New(rand.NewPCG(seed, uint64(index)))
	r := &rider{
		id:       riderID(index),
		index:    index,
		rng:      rng,
		interval: time.Duration(2000+rng.IntN(3000)) * time.Millisecond, // 2–5 s
		cfg:      cfg,
	}
	r.pos = randomPoint(rng, cfg.area)
	return r
}

// run drives and reports until ctx is cancelled, reconnecting on failure.
func (r *rider) run(ctx context.Context) {
	backoff := 500 * time.Millisecond
	for ctx.Err() == nil {
		err := r.session(ctx)
		if ctx.Err() != nil {
			return
		}
		r.cfg.onFailure()
		r.cfg.log.Debug("rider stream ended, reconnecting", "rider_id", r.id, "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff + time.Duration(r.rng.IntN(500))*time.Millisecond):
		}
		backoff = min(backoff*2, 10*time.Second)
	}
}

// trip is a planned route and the speed to drive it at (m/s).
type trip struct {
	path  Path
	speed float64
}

// session is one connected period: open a stream, say hello, then send the
// rider's position every interval until the stream breaks or ctx ends.
//
// Like a real rider's phone, it keeps sending while standing still: the
// next trip is planned in the background (a Valhalla call can take a
// moment when thousands of riders need routes), and the rider reports its
// stationary position meanwhile.
func (r *rider) session(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	var planning sync.WaitGroup
	// Stop the planner and wait for it, so it never outlives the session
	// (it uses this rider's random generator).
	defer func() { cancel(); planning.Wait() }()

	client := riderv1.NewRiderServiceClient(r.cfg.conn(r.index))
	stream, err := client.Connect(ctx)
	if err != nil {
		return err
	}
	if err := stream.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Hello{
		Hello: &riderv1.Hello{RiderId: r.id},
	}}); err != nil {
		return err
	}

	// Drain server messages (offers arrive in Phase 2); a receive error
	// means the stream is gone.
	streamErr := make(chan error, 1)
	go func() {
		for {
			if _, err := stream.Recv(); err != nil {
				streamErr <- err
				return
			}
		}
	}()

	plans := make(chan trip, 1)
	plan := func(from geo.LatLng) {
		planning.Add(1)
		go func() {
			defer planning.Done()
			if t, err := r.planTrip(ctx, from); err == nil {
				plans <- t
			}
		}()
	}
	plan(r.pos)

	var current *trip
	var started time.Time
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	for {
		speed := 0.0
		if current != nil {
			travelled := time.Since(started).Seconds() * current.speed
			r.pos, r.heading = current.path.At(travelled)
			speed = current.speed
			if travelled >= current.path.Length() {
				current = nil // arrived: wait here while the next trip is planned
				speed = 0
				plan(r.pos)
			}
		}
		if err := r.send(stream, speed); err != nil {
			return err
		}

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
			case t := <-plans:
				current, started = &t, time.Now()
			case <-ticker.C:
				break wait
			}
		}
	}
}

func (r *rider) send(stream riderv1.RiderService_ConnectClient, speed float64) error {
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

// planTrip asks Valhalla for a route from `from` to a random destination
// 2–8 km away. If `from` seems unroutable (a lake, a closed campus), it
// starts from a fresh random point instead; the trip's path then begins
// there.
func (r *rider) planTrip(ctx context.Context, from geo.LatLng) (trip, error) {
	for attempt := 1; ; attempt++ {
		if attempt > 5 {
			from = randomPoint(r.rng, r.cfg.area)
			attempt = 1
		}
		dest := randomPointNear(r.rng, from, 2_000, 8_000, r.cfg.area)

		select {
		case r.cfg.routeSem <- struct{}{}:
		case <-ctx.Done():
			return trip{}, ctx.Err()
		}
		route, err := r.cfg.router.Route(ctx, from, dest, valhalla.CostingMotorcycle)
		<-r.cfg.routeSem

		if ctx.Err() != nil {
			return trip{}, ctx.Err()
		}
		if err == nil && route.DurationS > 0 {
			path := NewPath(route.Points)
			if path.Length() > 100 {
				return trip{path: path, speed: path.Length() / route.DurationS}, nil
			}
		}
	}
}
