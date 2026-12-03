package simulator

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"

	"google.golang.org/grpc"
)

// fakeApp is an app's API seen by the manager, without HTTP.
type fakeApp struct {
	id string
	mu sync.Mutex
	n  int // agents provisioned
}

func (f *fakeApp) App(context.Context) (string, string, error) {
	if f.id == "" {
		return "", "", &APIError{Status: 401, Message: "invalid or revoked API key"}
	}
	return f.id, "App " + f.id, nil
}

func (f *fakeApp) Provision(_ context.Context, from, n int) ([]Credential, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n = max(f.n, from+n)
	out := make([]Credential, n)
	for i := range out {
		out[i] = Credential{ID: f.id + "-agent", Token: "at_x"}
	}
	return out, nil
}

func TestManagerCapsAllFleetsTogether(t *testing.T) {
	m := NewManager(Options{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Conns: []*grpc.ClientConn{nil}}, "http://unused", "sk_sandbox")
	apps := map[string]*fakeApp{"sk_a": {id: "app_a"}, "sk_b": {id: "app_b"}, "sk_bad": {}}
	m.newApp = func(key string) appClient { return apps[key] }
	ctx := context.Background()
	// Fleets get an already-ended lifetime, so no rider ever starts (there
	// is no gateway here): this test checks the bookkeeping only.
	ended, cancel := context.WithCancel(ctx)
	cancel()
	m.mu.Lock()
	m.ctx = ended
	m.mu.Unlock()

	if err := m.SetSandbox(600, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetAppFleet(ctx, "sk_a", 300, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetAppFleet(ctx, "sk_b", 200, 0); !errors.Is(err, ErrOverCapacity) {
		t.Fatalf("600 + 300 + 200 riders: got %v, want ErrOverCapacity", err)
	}
	if _, err := m.SetAppFleet(ctx, "sk_b", 100, 0); err != nil {
		t.Fatalf("exactly at the cap should be allowed: %v", err)
	}
	// Resizing a fleet counts its new size, not old + new.
	if _, err := m.SetAppFleet(ctx, "sk_a", 250, 0); err != nil {
		t.Fatal(err)
	}
	var apiErr *APIError
	if _, err := m.SetAppFleet(ctx, "sk_bad", 10, 0); !errors.As(err, &apiErr) || apiErr.Status != 401 {
		t.Fatalf("unknown key: got %v, want the API's 401", err)
	}
	st := m.Status()
	if len(st.Fleets) != 3 {
		t.Errorf("%d fleets, want sandbox + 2 apps", len(st.Fleets))
	}
}
