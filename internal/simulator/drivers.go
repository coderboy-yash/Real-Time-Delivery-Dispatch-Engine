package simulator

import (
	"context"
	"hash/fnv"
	"log/slog"
	"sync"
	"sync/atomic"

	"google.golang.org/grpc"
)

// DriverFleet drives an exact set of a platform's drivers — the ones the
// platform has put on shift, each with the login token the platform's
// backend issued (what a real driver's phone would hold). Changes are
// applied as a diff: drivers already riding keep their session, so a
// delivery in progress is never interrupted.
type DriverFleet struct {
	cfg riderConfig

	mu      sync.Mutex
	ctx     context.Context
	running map[string]context.CancelFunc // driver ID -> stop
	started int                           // sessions started (tests: no needless restarts)

	sent, reconns atomic.Int64
}

func newDriverFleet(ctx context.Context, base Options, log *slog.Logger) *DriverFleet {
	if base.Speed <= 0 {
		base.Speed = 3
	}
	if base.MaxRouteCalls == 0 {
		base.MaxRouteCalls = 4
	}
	if base.Area.MaxLat == 0 {
		base.Area = DenseArea
	}
	d := &DriverFleet{ctx: ctx, running: map[string]context.CancelFunc{}}
	conns := base.Conns
	d.cfg = riderConfig{
		router:    base.Router,
		routeSem:  make(chan struct{}, base.MaxRouteCalls),
		conn:      func(i int) *grpc.ClientConn { return conns[i%len(conns)] },
		area:      base.Area,
		speedup:   base.Speed,
		log:       log,
		onSent:    func() { d.sent.Add(1) },
		onFailure: func() { d.reconns.Add(1) },
	}
	return d
}

// Set makes exactly these drivers ride: new ones start, missing ones stop.
// A driver whose token changed restarts with the new one.
func (d *DriverFleet) Set(creds []Credential) {
	d.mu.Lock()
	defer d.mu.Unlock()
	want := make(map[string]Credential, len(creds))
	for _, c := range creds {
		want[c.ID] = c
	}
	for id, stop := range d.running {
		if _, ok := want[id]; !ok {
			stop()
			delete(d.running, id)
		}
	}
	for id, c := range want {
		if _, ok := d.running[id]; ok {
			continue
		}
		ctx, stop := context.WithCancel(d.ctx)
		d.running[id] = stop
		d.started++
		idx := indexOf(id)
		go newRider(idx, uint64(idx)+1, c, &d.cfg).run(ctx)
	}
}

// Status reports the driver fleet.
func (d *DriverFleet) Status() Status {
	d.mu.Lock()
	defer d.mu.Unlock()
	return Status{Running: len(d.running), Target: len(d.running), Agents: len(d.running),
		Sent: d.sent.Load(), Reconns: d.reconns.Load(), Speed: d.cfg.speedup}
}

// indexOf gives a driver a stable number (connection choice, random seed).
func indexOf(id string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	return int(h.Sum32() & 0x7fffffff)
}
