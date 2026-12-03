package ratelimit

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"github.com/valkey-io/valkey-go"
)

func newClient(t *testing.T) valkey.Client {
	t.Helper()
	if testing.Short() {
		t.Skip("needs Docker; skipped with -short")
	}
	ctx := context.Background()
	ctr, err := testcontainers.Run(ctx, "valkey/valkey:8.1-alpine",
		testcontainers.WithExposedPorts("6379/tcp"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("6379/tcp")))
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatal(err)
	}
	addr, _ := ctr.PortEndpoint(ctx, "6379/tcp", "")
	c, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{addr}, DisableCache: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestTokenBucket(t *testing.T) {
	client := newClient(t)
	ctx := context.Background()
	clock := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	l := New(client, 2, 3) // 2/s, bursts of 3
	l.now = func() time.Time { return clock }

	t.Run("burst then refuse with retry-after", func(t *testing.T) {
		for i := 0; i < 3; i++ {
			if ok, _, err := l.Allow(ctx, "k1"); err != nil || !ok {
				t.Fatalf("request %d refused (%v)", i+1, err)
			}
		}
		ok, retry, _ := l.Allow(ctx, "k1")
		if ok {
			t.Fatal("4th request in the same instant should be refused")
		}
		if retry != 500*time.Millisecond {
			t.Errorf("retry after %v, want 500ms (1 token at 2/s)", retry)
		}
	})

	t.Run("refills over time", func(t *testing.T) {
		clock = clock.Add(500 * time.Millisecond) // one token back
		if ok, _, _ := l.Allow(ctx, "k1"); !ok {
			t.Fatal("should be allowed after refill")
		}
		if ok, _, _ := l.Allow(ctx, "k1"); ok {
			t.Fatal("only one token should have refilled")
		}
	})

	t.Run("keys are independent", func(t *testing.T) {
		if ok, _, _ := l.Allow(ctx, "k2"); !ok {
			t.Fatal("a different key has its own bucket")
		}
	})
}

// The point of a distributed limiter: many concurrent callers (standing in
// for several API instances) share one limit.
func TestLimitHoldsUnderConcurrency(t *testing.T) {
	client := newClient(t)
	frozen := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ { // 8 "instances"
		l := New(client, 1, 10)
		l.now = func() time.Time { return frozen }
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				if ok, _, err := l.Allow(context.Background(), "shared"); err == nil && ok {
					allowed.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != 10 {
		t.Fatalf("%d of 200 requests allowed, want exactly the burst of 10", got)
	}
}
