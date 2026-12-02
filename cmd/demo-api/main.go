// Command demo-api serves the demo UI's live data stream.
//
//	DEMO_MODE=true go run ./cmd/demo-api
//
// Settings (environment variables):
//
//	DEMO_MODE         must be "true" or the service refuses to start
//	DEMO_API_ADDR     listen address, loopback only (default 127.0.0.1:8090)
//	LOG_LEVEL         debug | info | warn | error (default info)
//	SHUTDOWN_TIMEOUT  how long to wait for in-flight requests (default 10s)
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/demoapi"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/config"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/logging"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/run"
)

// version is set at build time: go build -ldflags "-X main.version=..."
var version = "dev"

func main() {
	if err := mainErr(); err != nil {
		fmt.Fprintln(os.Stderr, "demo-api:", err)
		os.Exit(1)
	}
}

func mainErr() error {
	env := config.FromOS()
	demoMode := env.Bool("DEMO_MODE", false)
	addr := env.String("DEMO_API_ADDR", "127.0.0.1:8090")
	levelName := env.String("LOG_LEVEL", "info")
	shutdownTimeout := env.Duration("SHUTDOWN_TIMEOUT", 10*time.Second)
	if err := env.Err(); err != nil {
		return err
	}
	level, err := logging.ParseLevel(levelName)
	if err != nil {
		return err
	}
	log := logging.New(os.Stdout, "demo-api", level)

	if err := demoapi.CheckSafeToRun(demoMode, addr); err != nil {
		return err
	}

	ctx, stop := run.SignalContext(context.Background())
	defer stop()

	// Cancelled when the HTTP server begins shutting down, so open
	// WebSocket streams close instead of holding the process open.
	wsShutdown, closeStreams := context.WithCancel(context.Background())
	defer closeStreams()

	api := demoapi.New(wsShutdown, log, demoapi.Options{Version: version})
	srv := &http.Server{
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	srv.RegisterOnShutdown(closeStreams)

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	log.Info("demo-api listening", "addr", ln.Addr().String(), "version", version)

	return run.Run(ctx, log, run.HTTPServer(srv, ln, shutdownTimeout))
}
