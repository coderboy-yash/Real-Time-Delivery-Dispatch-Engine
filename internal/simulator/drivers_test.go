package simulator

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"google.golang.org/grpc"
)

// Updating the driver list is a diff: drivers who stay keep riding.
func TestDriverFleetAppliesDiff(t *testing.T) {
	ended, cancel := context.WithCancel(context.Background())
	cancel() // riders exit at once: no gateway here, bookkeeping only
	d := newDriverFleet(ended, Options{Conns: []*grpc.ClientConn{nil}}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	d.Set([]Credential{{ID: "d1", Token: "t"}, {ID: "d2", Token: "t"}})
	d.Set([]Credential{{ID: "d1", Token: "t"}, {ID: "d3", Token: "t"}})

	if _, ok := d.running["d2"]; ok {
		t.Error("d2 went off shift but is still riding")
	}
	if _, ok := d.running["d3"]; !ok {
		t.Error("d3 came on shift but is not riding")
	}
	if d.started != 3 {
		t.Errorf("%d sessions started, want 3: d1 must keep its session (a delivery may be in progress)", d.started)
	}
	if d.Status().Running != 2 {
		t.Errorf("running %d, want 2", d.Status().Running)
	}
}
