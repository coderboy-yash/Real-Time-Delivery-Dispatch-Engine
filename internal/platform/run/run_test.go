package run

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestCancelStopsAllTasksCleanly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	stopped := make(chan struct{}, 2)
	waitForCancel := func(ctx context.Context) error {
		<-ctx.Done()
		stopped <- struct{}{}
		return nil
	}

	done := make(chan error, 1)
	go func() { done <- Run(ctx, discard, waitForCancel, waitForCancel) }()

	cancel()
	if err := waitFor(t, done); err != nil {
		t.Fatalf("Run returned %v, want nil", err)
	}
	if len(stopped) != 2 {
		t.Fatalf("%d tasks stopped, want 2", len(stopped))
	}
}

func TestOneFailingTaskStopsTheOthers(t *testing.T) {
	boom := errors.New("kafka unreachable")

	failing := func(context.Context) error { return boom }
	otherSawCancel := make(chan struct{}, 1)
	other := func(ctx context.Context) error {
		<-ctx.Done() // must be cancelled because the sibling failed
		otherSawCancel <- struct{}{}
		return nil
	}

	done := make(chan error, 1)
	go func() { done <- Run(context.Background(), discard, failing, other) }()

	if err := waitFor(t, done); !errors.Is(err, boom) {
		t.Fatalf("Run returned %v, want %v", err, boom)
	}
	if len(otherSawCancel) != 1 {
		t.Fatal("the healthy task was not stopped")
	}
}

func TestHTTPServerServesThenShutsDown(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- HTTPServer(srv, ln, time.Second)(ctx) }()

	resp, err := http.Get("http://" + ln.Addr().String())
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d, want 200", resp.StatusCode)
	}

	cancel()
	if err := waitFor(t, done); err != nil {
		t.Fatalf("shutdown returned %v, want nil", err)
	}
	if resp, err := http.Get("http://" + ln.Addr().String()); err == nil {
		_ = resp.Body.Close()
		t.Fatal("server still accepting requests after shutdown")
	}
}

func waitFor(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for shutdown")
		return nil
	}
}
