// Package run starts a service's long-running parts (tasks) and stops them
// cleanly.
//
// A service is a handful of tasks — an HTTP server, a Kafka consumer, a
// background sweeper — that must live and die together:
//
//   - On SIGINT/SIGTERM the shared context is cancelled; every task finishes
//     its current work and returns. Run then returns nil.
//   - If any task fails, the context is cancelled for all the others, so the
//     service never keeps running half-broken. Run returns the first error.
//
// Exiting on failure is deliberate: Docker (or any orchestrator) restarts the
// process into a clean state, which is safer than limping on.
package run

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"
)

// Task runs until ctx is cancelled (return nil) or it fails (return error).
type Task func(ctx context.Context) error

// SignalContext returns a context cancelled on Ctrl+C (SIGINT) or SIGTERM,
// which is what `docker stop` sends.
func SignalContext(parent context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
}

// Run starts all tasks and waits for them. See the package comment for the
// stop rules.
func Run(ctx context.Context, log *slog.Logger, tasks ...Task) error {
	g, ctx := errgroup.WithContext(ctx)
	for _, task := range tasks {
		g.Go(func() error { return task(ctx) })
	}

	err := g.Wait()
	if err != nil {
		log.Error("service stopped with error", "error", err)
		return err
	}
	log.Info("service stopped cleanly")
	return nil
}

// HTTPServer serves srv on ln until ctx is cancelled, then shuts down
// gracefully: it stops accepting new connections and gives in-flight
// requests up to shutdownTimeout to finish.
//
// Taking a listener (instead of an address) lets tests use port 0 and learn
// the real port, and makes the server ready to accept before Run starts.
func HTTPServer(srv *http.Server, ln net.Listener, shutdownTimeout time.Duration) Task {
	return func(ctx context.Context) error {
		serveErr := make(chan error, 1)
		go func() { serveErr <- srv.Serve(ln) }()

		select {
		case err := <-serveErr:
			// Serve only returns on its own if something went wrong.
			return fmt.Errorf("http server: %w", err)

		case <-ctx.Done():
			// The parent context is already cancelled, so shutdown needs a
			// fresh one with its own deadline.
			shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
			defer cancel()
			if err := srv.Shutdown(shutdownCtx); err != nil {
				return fmt.Errorf("http server shutdown: %w", err)
			}
			if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
				return fmt.Errorf("http server: %w", err)
			}
			return nil
		}
	}
}
