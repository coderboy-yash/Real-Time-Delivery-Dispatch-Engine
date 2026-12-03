package simulator

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
)

// DenseArea is where simulated riders drive: the busy core of Bengaluru,
// so the demo map looks like a real city rather than empty outskirts.
var DenseArea = geo.BBox{MinLat: 12.86, MinLng: 77.50, MaxLat: 13.08, MaxLng: 77.74}

// Status is the fleet's state, as shown in the demo UI.
type Status struct {
	Running       int     `json:"running"` // riders currently started
	Target        int     `json:"target"`  // riders requested
	Seed          uint64  `json:"seed"`
	Sent          int64   `json:"sent"` // positions sent since start
	Reconns       int64   `json:"reconnects"`
	Speed         float64 `json:"speed"`         // simulation speed (1 = real time)
	JobsPerMinute int     `json:"jobsPerMinute"` // automatic job creation rate
	JobsCreated   int64   `json:"jobsCreated"`
	Agents        int     `json:"agents"`          // agents provisioned so far
	Error         string  `json:"error,omitempty"` // last provisioning problem
}

// Options configures a Fleet.
type Options struct {
	Router        Router
	Conns         []*grpc.ClientConn // riders are spread across these
	Log           *slog.Logger
	Area          geo.BBox // default DenseArea
	RampPerSecond int      // riders started per second (default 50)
	MaxRouteCalls int      // concurrent Valhalla calls (default 4)
	Speed         float64  // simulation speed (default 3: a delivery is watchable in minutes)
	Jobs          JobCreator
	Agents        AgentSource // who the riders log in as (default: anonymous IDs, tests only)
}

// Fleet starts and stops riders to match a target count.
type Fleet struct {
	cfg      riderConfig
	rampRate int

	mu        sync.Mutex
	ctx       context.Context // fleet lifetime
	seed      uint64
	target    int
	cancels   []context.CancelFunc // one per running rider, index = rider index
	creds     []Credential         // provisioned agents; rider i logs in as creds[i]
	wake      chan struct{}
	agents    AgentSource
	provErr   string    // last provisioning error, for the UI
	provRetry time.Time // after an error, don't call the API again before this

	sent    atomic.Int64
	reconns atomic.Int64

	jobs        JobCreator
	log         *slog.Logger
	jobsPerMin  atomic.Int64
	jobsCreated atomic.Int64
}

// NewFleet returns an empty fleet. Call Run, then SetTarget.
func NewFleet(opts Options) *Fleet {
	if opts.Area == (geo.BBox{}) {
		opts.Area = DenseArea
	}
	if opts.RampPerSecond == 0 {
		opts.RampPerSecond = 50
	}
	if opts.MaxRouteCalls == 0 {
		opts.MaxRouteCalls = 4
	}
	if opts.Speed <= 0 {
		opts.Speed = 3
	}
	if opts.Agents == nil {
		opts.Agents = anonymous{}
	}
	f := &Fleet{rampRate: opts.RampPerSecond, wake: make(chan struct{}, 1), seed: 1, jobs: opts.Jobs, log: opts.Log, agents: opts.Agents}
	f.cfg = riderConfig{
		router:    opts.Router,
		routeSem:  make(chan struct{}, opts.MaxRouteCalls),
		conn:      func(i int) *grpc.ClientConn { return opts.Conns[i%len(opts.Conns)] },
		area:      opts.Area,
		speedup:   opts.Speed,
		log:       opts.Log,
		onSent:    func() { f.sent.Add(1) },
		onFailure: func() { f.reconns.Add(1) },
	}
	return f
}

// SetTarget sets how many riders should be running. If seed changes,
// all riders restart so the run is reproducible from the new seed.
func (f *Fleet) SetTarget(target int, seed uint64) {
	f.mu.Lock()
	if seed != 0 && seed != f.seed {
		f.stopFrom(0)
		f.seed = seed
	}
	f.target = max(0, target)
	f.mu.Unlock()

	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// Status reports the fleet's state.
func (f *Fleet) Status() Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return Status{
		Running:       len(f.cancels),
		Target:        f.target,
		Seed:          f.seed,
		Sent:          f.sent.Load(),
		Reconns:       f.reconns.Load(),
		Speed:         f.cfg.speedup,
		JobsPerMinute: int(f.jobsPerMin.Load()),
		JobsCreated:   f.jobsCreated.Load(),
		Agents:        len(f.creds),
		Error:         f.provErr,
	}
}

// Run adjusts the fleet toward the target until ctx is cancelled: it starts
// riders gradually (RampPerSecond) and stops extra riders immediately.
func (f *Fleet) Run(ctx context.Context) error {
	f.mu.Lock()
	f.ctx = ctx
	f.mu.Unlock()

	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	perTick := max(1, int(math.Round(float64(f.rampRate)/10)))

	for {
		select {
		case <-ctx.Done():
			f.mu.Lock()
			f.stopFrom(0)
			f.mu.Unlock()
			return nil
		case <-tick.C:
		case <-f.wake:
		}

		f.mu.Lock()
		running, target, have := len(f.cancels), f.target, len(f.creds)
		f.mu.Unlock()
		if running < target && have < target && time.Now().After(f.provRetry) {
			// Make sure every rider to start has an agent to log in as.
			// Done outside the lock: it is an API call.
			f.provision(ctx, have, target-have)
		}

		f.mu.Lock()
		running = len(f.cancels)
		switch {
		case running < f.target:
			for i := running; i < min(f.target, running+perTick, len(f.creds)); i++ {
				f.start(i)
			}
		case running > f.target:
			f.stopFrom(f.target)
		}
		f.mu.Unlock()
	}
}

// provision fetches credentials for n more agents. Only Run calls it.
func (f *Fleet) provision(ctx context.Context, from, n int) {
	creds, err := f.agents.Provision(ctx, from, n)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err != nil {
		if ctx.Err() == nil && f.provErr != err.Error() {
			f.log.Warn("could not provision agents", "error", err)
		}
		f.provErr = err.Error()
		f.provRetry = time.Now().Add(3 * time.Second)
		return
	}
	f.provErr = ""
	if len(f.creds) == from { // not reset meanwhile
		f.creds = append(f.creds, creds...)
	}
}

// start launches rider i. Caller holds f.mu.
func (f *Fleet) start(i int) {
	ctx, cancel := context.WithCancel(f.ctx)
	f.cancels = append(f.cancels, cancel)
	r := newRider(i, f.seed, f.creds[i], &f.cfg)
	go r.run(ctx)
}

// stopFrom stops riders with index >= n. Caller holds f.mu.
func (f *Fleet) stopFrom(n int) {
	for i := n; i < len(f.cancels); i++ {
		f.cancels[i]()
	}
	f.cancels = f.cancels[:n]
}

func riderID(i int) string { return fmt.Sprintf("rider-%05d", i) }

// randomPoint returns a uniformly random point inside b.
func randomPoint(rng *rand.Rand, b geo.BBox) geo.LatLng {
	return geo.LatLng{
		Lat: b.MinLat + rng.Float64()*(b.MaxLat-b.MinLat),
		Lng: b.MinLng + rng.Float64()*(b.MaxLng-b.MinLng),
	}
}

// randomPointNear returns a random point between minM and maxM metres from
// p, kept inside b.
func randomPointNear(rng *rand.Rand, p geo.LatLng, minM, maxM float64, b geo.BBox) geo.LatLng {
	const metresPerDegLat = 111_320.0
	for i := 0; i < 20; i++ {
		dist := minM + rng.Float64()*(maxM-minM)
		angle := rng.Float64() * 2 * math.Pi
		q := geo.LatLng{
			Lat: p.Lat + dist*math.Cos(angle)/metresPerDegLat,
			Lng: p.Lng + dist*math.Sin(angle)/(metresPerDegLat*math.Cos(p.Lat*math.Pi/180)),
		}
		if b.Contains(q) {
			return q
		}
	}
	return randomPoint(rng, b)
}
