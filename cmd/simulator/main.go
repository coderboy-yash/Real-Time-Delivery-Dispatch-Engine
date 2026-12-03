// Command simulator runs a fleet of fake riders driving real Bengaluru roads.
//
// Settings (environment variables):
//
//	GATEWAY_ADDR       gateway gRPC address (default 127.0.0.1:9090)
//	VALHALLA_URL       default http://localhost:8012
//	SIM_CONTROL_ADDR   control API, loopback only (default 127.0.0.1:8091)
//	SIM_RIDERS         sandbox riders to start with (default 0; all fleets max 1000)
//	SIM_SEED           random seed (default 1)
//	SIM_RAMP_PER_SEC   riders started per second (default 50)
//	SIM_CONNS          gRPC connections to spread riders over (default 8)
//	SIM_SPEED          simulation speed, 1 = real time (default 3)
//	SIM_JOBS_PER_MIN   automatic jobs per minute (default 0; set from the UI)
//	JOBS_URL           public API: agents and jobs are created through it
//	                   (default http://127.0.0.1:8080)
//	LOG_LEVEL          debug | info | warn | error (default info)
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/config"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/logging"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/run"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/simulator"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/valhalla"
)

func main() {
	if err := mainErr(); err != nil {
		fmt.Fprintln(os.Stderr, "simulator:", err)
		os.Exit(1)
	}
}

func mainErr() error {
	env := config.FromOS()
	gatewayAddr := env.String("GATEWAY_ADDR", "127.0.0.1:9090")
	valhallaURL := env.String("VALHALLA_URL", "http://localhost:8012")
	controlAddr := env.String("SIM_CONTROL_ADDR", "127.0.0.1:8091")
	riders := env.Int("SIM_RIDERS", 0)
	seed := env.Int("SIM_SEED", 1)
	ramp := env.Int("SIM_RAMP_PER_SEC", 50)
	nConns := env.Int("SIM_CONNS", 8)
	speed := env.Int("SIM_SPEED", 3)
	jobsPerMin := env.Int("SIM_JOBS_PER_MIN", 0)
	jobsURL := env.String("JOBS_URL", "http://127.0.0.1:8080")
	jobsKey := env.String("DISPATCH_SANDBOX_KEY", "sk_test_sandbox_local_development_only")
	levelName := env.String("LOG_LEVEL", "info")
	if err := env.Err(); err != nil {
		return err
	}
	level, err := logging.ParseLevel(levelName)
	if err != nil {
		return err
	}
	log := logging.New(os.Stdout, "simulator", level)

	ctx, stop := run.SignalContext(context.Background())
	defer stop()

	// Several connections: each HTTP/2 connection multiplexes many rider
	// streams; spreading them avoids one connection becoming a bottleneck.
	conns := make([]*grpc.ClientConn, max(1, nConns))
	for i := range conns {
		conn, err := grpc.NewClient(gatewayAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			return fmt.Errorf("grpc client: %w", err)
		}
		defer func() { _ = conn.Close() }()
		conns[i] = conn
	}

	// Riders log in as real agents of their app, created through the public
	// Agents API — the same path a platform's own rider app takes.
	manager := simulator.NewManager(simulator.Options{
		Router:        valhalla.New(valhallaURL, 10*time.Second),
		Conns:         conns,
		Log:           log,
		RampPerSecond: ramp,
		Speed:         float64(speed),
	}, jobsURL, jobsKey)
	manager.Sandbox().SetJobsPerMinute(jobsPerMin)
	if err := manager.SetSandbox(min(riders, simulator.MaxRiders), uint64(seed)); err != nil {
		return err
	}

	ln, err := net.Listen("tcp", controlAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", controlAddr, err)
	}
	log.Info("simulator started", "control", ln.Addr().String(), "gateway", gatewayAddr, "riders", riders)

	srv := &http.Server{Handler: manager.Handler(), ReadHeaderTimeout: 5 * time.Second}
	return run.Run(ctx, log, manager.Run, run.HTTPServer(srv, ln, 5*time.Second))
}
