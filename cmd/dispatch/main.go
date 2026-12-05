// Command dispatch matches jobs to riders and follows each trip to delivery.
// Run several: each owns some zones of the city (Kafka partitions of
// job-events); if one dies, the others take its zones over.
//
// Settings (environment variables):
//
//	DISPATCH_ID     this instance's name (default dispatch-<pid>)
//	POSTGRES_DSN    default postgres://dispatch:dispatch@localhost:15432/dispatch?sslmode=disable
//	KAFKA_BROKERS   default localhost:19092
//	VALKEY_ADDR     default localhost:16379
//	VALHALLA_URL    default http://localhost:8012
//	METRICS_ADDR    /metrics and /healthz (default 127.0.0.1:9104)
//	OFFER_TTL       how long a rider has to answer (default 15s)
//	MATCHING        batch (default: optimal over a short window) | greedy
//	BATCH_WINDOW    how long batch matching collects jobs (default 2s)
//	LOG_LEVEL       debug | info | warn | error (default info)
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/valkey-io/valkey-go"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/conditions"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/dispatch"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/config"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/kafka"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/logging"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/metrics"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/run"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/valhalla"
)

func main() {
	if err := mainErr(); err != nil {
		fmt.Fprintln(os.Stderr, "dispatch:", err)
		os.Exit(1)
	}
}

func mainErr() error {
	env := config.FromOS()
	id := env.String("DISPATCH_ID", fmt.Sprintf("dispatch-%d", os.Getpid()))
	dsn := env.String("POSTGRES_DSN", "postgres://dispatch:dispatch@localhost:15432/dispatch?sslmode=disable")
	brokers := kafka.Brokers(env.String("KAFKA_BROKERS", "localhost:19092"))
	valkeyAddr := env.String("VALKEY_ADDR", "localhost:16379")
	valhallaURL := env.String("VALHALLA_URL", "http://localhost:8012")
	metricsAddr := env.String("METRICS_ADDR", "127.0.0.1:9104")
	offerTTL := env.Duration("OFFER_TTL", 15*time.Second)
	strategy := env.String("MATCHING", dispatch.StrategyBatch)
	batchWindow := env.Duration("BATCH_WINDOW", 2*time.Second)
	levelName := env.String("LOG_LEVEL", "info")
	if err := env.Err(); err != nil {
		return err
	}
	if strategy != dispatch.StrategyBatch && strategy != dispatch.StrategyGreedy {
		return fmt.Errorf("MATCHING must be %q or %q, got %q", dispatch.StrategyBatch, dispatch.StrategyGreedy, strategy)
	}
	level, err := logging.ParseLevel(levelName)
	if err != nil {
		return err
	}
	log := logging.New(os.Stdout, "dispatch", level).With("instance", id)

	ctx, stop := run.SignalContext(context.Background())
	defer stop()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("postgres: %w", err)
	}
	defer pool.Close()
	vk, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{valkeyAddr}, DisableCache: true})
	if err != nil {
		return fmt.Errorf("valkey: %w", err)
	}
	defer vk.Close()

	reg := metrics.NewRegistry()
	store := jobs.NewStore(pool)
	riders := dispatch.NewRiders(vk)
	engine := dispatch.New(store, riders, valhalla.New(valhallaURL, 3*time.Second), dispatch.NewRegistry(vk, id),
		log, reg, dispatch.Options{InstanceID: id, OfferTTL: offerTTL, Strategy: strategy, BatchWindow: batchWindow,
			Conditions: conditions.NewReader(vk)})
	riderEvents := dispatch.NewRiderEvents(store, riders, log, reg, "dispatch")

	// Two consumer groups (decision 0007):
	//   dispatch        job-events, partitions = zones this instance owns
	//   dispatch-riders rider-events, stateless, shared by all instances
	ownerClient, err := kafka.NewConsumer(brokers, "dispatch", []string{kafka.TopicJobEvents}, dispatch.OwnerOptions(engine)...)
	if err != nil {
		return err
	}
	defer ownerClient.Close()
	riderClient, err := kafka.NewConsumer(brokers, "dispatch-riders", []string{kafka.TopicRiderEvents}, kgo.BlockRebalanceOnPoll())
	if err != nil {
		return err
	}
	defer riderClient.Close()
	if err := kafka.Ping(ctx, ownerClient); err != nil {
		return err
	}

	metricsLn, err := net.Listen("tcp", metricsAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", metricsAddr, err)
	}
	metricsServer := &http.Server{Handler: metrics.Handler(reg), ReadHeaderTimeout: 5 * time.Second}
	log.Info("dispatch started", "metrics", metricsLn.Addr().String(), "offer_ttl", offerTTL.String(),
		"matching", strategy, "batch_window", batchWindow.String())

	return run.Run(ctx, log,
		engine.Run,
		dispatch.NewJobEventsConsumer(ownerClient, engine, log).Run,
		dispatch.NewRiderEventsConsumer(riderClient, riderEvents, log).Run,
		run.HTTPServer(metricsServer, metricsLn, 5*time.Second),
	)
}
