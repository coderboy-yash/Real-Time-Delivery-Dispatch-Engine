// Command gateway accepts rider connections (gRPC streams) and publishes
// their GPS updates to Kafka.
//
// Settings (environment variables):
//
//	GATEWAY_GRPC_ADDR     gRPC listen address (default 127.0.0.1:9090)
//	METRICS_ADDR          /metrics and /healthz (default 127.0.0.1:9101)
//	KAFKA_BROKERS         comma-separated (default localhost:19092)
//	VALKEY_ADDR           for rider inboxes (default localhost:16379)
//	POSTGRES_DSN          read-only lookup of a reconnecting rider's active trip
//	                      (default the local dev database)
//	AGENT_TOKEN_SECRET    verifies agent tokens (default: a dev-only secret)
//	ALLOW_ANONYMOUS       accept Hello{rider_id} without a token, as the sandbox
//	                      app (default false; local tests only)
//	RIDER_RATE_PER_SEC    sustained updates per rider (default 2)
//	RIDER_BURST           burst size per rider (default 4)
//	LOG_LEVEL             debug | info | warn | error (default info)
//	SHUTDOWN_TIMEOUT      default 10s
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/valkey-io/valkey-go"
	"google.golang.org/grpc"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/reflection"

	riderv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/rider/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/gateway"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/config"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/kafka"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/logging"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/metrics"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/run"
)

func main() {
	if err := mainErr(); err != nil {
		fmt.Fprintln(os.Stderr, "gateway:", err)
		os.Exit(1)
	}
}

func mainErr() error {
	env := config.FromOS()
	grpcAddr := env.String("GATEWAY_GRPC_ADDR", "127.0.0.1:9090")
	metricsAddr := env.String("METRICS_ADDR", "127.0.0.1:9101")
	brokers := kafka.Brokers(env.String("KAFKA_BROKERS", "localhost:19092"))
	valkeyAddr := env.String("VALKEY_ADDR", "localhost:16379")
	dsn := env.String("POSTGRES_DSN", "postgres://dispatch:dispatch@localhost:15432/dispatch?sslmode=disable")
	ratePerSec := env.Int("RIDER_RATE_PER_SEC", 2)
	burst := env.Int("RIDER_BURST", 4)
	tokenSecret := env.String("AGENT_TOKEN_SECRET", agents.DevTokenSecret)
	allowAnonymous := env.Bool("ALLOW_ANONYMOUS", false)
	levelName := env.String("LOG_LEVEL", "info")
	shutdownTimeout := env.Duration("SHUTDOWN_TIMEOUT", 10*time.Second)
	if err := env.Err(); err != nil {
		return err
	}
	level, err := logging.ParseLevel(levelName)
	if err != nil {
		return err
	}
	log := logging.New(os.Stdout, "gateway", level)

	ctx, stop := run.SignalContext(context.Background())
	defer stop()

	producer, err := kafka.NewProducer(brokers)
	if err != nil {
		return err
	}
	defer producer.Close()
	if err := kafka.Ping(ctx, producer); err != nil {
		return err
	}

	vk, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{valkeyAddr}, DisableCache: true})
	if err != nil {
		return fmt.Errorf("valkey: %w", err)
	}
	defer vk.Close()

	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		return fmt.Errorf("postgres: %w", err)
	}
	defer pool.Close()

	reg := metrics.NewRegistry()
	pub := gateway.NewKafkaPublisher(producer, log, reg)

	// Cancelled first on shutdown: open rider streams end with
	// "Unavailable" so riders reconnect, letting GracefulStop finish.
	streamsCtx, endStreams := context.WithCancel(context.Background())
	defer endStreams()
	srv := gateway.New(streamsCtx, log, pub, reg, gateway.Options{
		RatePerSec:     float64(ratePerSec),
		Burst:          burst,
		TokenSecret:    []byte(tokenSecret),
		Agents:         agents.NewLive(vk),
		Trips:          gateway.StoreTrips(jobs.NewStore(pool)),
		AllowAnonymous: allowAnonymous,
	})
	if tokenSecret == agents.DevTokenSecret {
		log.Warn("using the development agent-token secret; set AGENT_TOKEN_SECRET outside local development")
	}

	grpcServer := grpc.NewServer(
		// Detect dead rider connections (phone lost signal) within ~30s.
		grpc.KeepaliveParams(keepalive.ServerParameters{
			Time:    20 * time.Second,
			Timeout: 10 * time.Second,
		}),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             10 * time.Second,
			PermitWithoutStream: true,
		}),
	)
	riderv1.RegisterRiderServiceServer(grpcServer, srv)
	// Reflection lets developers explore the API with standard tools
	// (grpcurl, Postman, Kreya) without needing our .proto files.
	reflection.Register(grpcServer)

	grpcLn, err := net.Listen("tcp", grpcAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", grpcAddr, err)
	}
	metricsLn, err := net.Listen("tcp", metricsAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", metricsAddr, err)
	}
	log.Info("gateway listening", "grpc", grpcLn.Addr().String(), "metrics", metricsLn.Addr().String())

	serveGRPC := func(ctx context.Context) error {
		errc := make(chan error, 1)
		go func() { errc <- grpcServer.Serve(grpcLn) }()
		select {
		case err := <-errc:
			return fmt.Errorf("grpc server: %w", err)
		case <-ctx.Done():
		}

		endStreams()
		stopped := make(chan struct{})
		go func() { grpcServer.GracefulStop(); close(stopped) }()
		select {
		case <-stopped:
		case <-time.After(shutdownTimeout):
			grpcServer.Stop()
		}

		// Deliver anything still buffered before exiting.
		flushCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := pub.Flush(flushCtx); err != nil && !errors.Is(err, context.Canceled) {
			return fmt.Errorf("flush kafka: %w", err)
		}
		return nil
	}

	metricsServer := &http.Server{Handler: metrics.Handler(reg), ReadHeaderTimeout: 5 * time.Second}
	subscribeInboxes := func(ctx context.Context) error { return srv.Inboxes().Subscribe(ctx, vk, log) }
	return run.Run(ctx, log, serveGRPC, subscribeInboxes, run.HTTPServer(metricsServer, metricsLn, shutdownTimeout))
}
