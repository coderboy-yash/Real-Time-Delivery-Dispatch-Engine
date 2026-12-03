// Command location consumes rider GPS events from Kafka and keeps every
// online rider's latest position in Valkey, indexed by region.
//
// Run several copies: Kafka spreads the topic's partitions across them
// (consumer group "location").
//
// Settings (environment variables):
//
//	KAFKA_BROKERS     comma-separated (default localhost:19092)
//	VALKEY_ADDR       default localhost:16379
//	METRICS_ADDR      /metrics and /healthz (default 127.0.0.1:9102)
//	OFFLINE_AFTER     silence before a rider counts as offline (default 30s)
//	SWEEP_EVERY       how often to check for offline riders (default 5s)
//	BATCH_SIZE        max records per batch (default 5000)
//	STORE_SHARDS      parallel Valkey pipelines per batch (default 8)
//	LOG_LEVEL         debug | info | warn | error (default info)
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/valkey-io/valkey-go"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/config"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/kafka"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/logging"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/metrics"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/run"
)

func main() {
	if err := mainErr(); err != nil {
		fmt.Fprintln(os.Stderr, "location:", err)
		os.Exit(1)
	}
}

func mainErr() error {
	env := config.FromOS()
	brokers := kafka.Brokers(env.String("KAFKA_BROKERS", "localhost:19092"))
	valkeyAddr := env.String("VALKEY_ADDR", "localhost:16379")
	metricsAddr := env.String("METRICS_ADDR", "127.0.0.1:9102")
	offlineAfter := env.Duration("OFFLINE_AFTER", 30*time.Second)
	sweepEvery := env.Duration("SWEEP_EVERY", 5*time.Second)
	batchSize := env.Int("BATCH_SIZE", 5_000)
	shards := env.Int("STORE_SHARDS", 8)
	levelName := env.String("LOG_LEVEL", "info")
	if err := env.Err(); err != nil {
		return err
	}
	level, err := logging.ParseLevel(levelName)
	if err != nil {
		return err
	}
	log := logging.New(os.Stdout, "location", level)

	ctx, stop := run.SignalContext(context.Background())
	defer stop()

	vk, err := valkey.NewClient(valkey.ClientOption{
		InitAddress:  []string{valkeyAddr},
		DisableCache: true, // we write far more than we read; no client-side cache
	})
	if err != nil {
		return fmt.Errorf("valkey: %w", err)
	}
	defer vk.Close()

	consumerClient, err := kafka.NewConsumer(brokers, "location", []string{kafka.TopicRiderLocations},
		// Pause rebalances while a batch is in progress, so a batch is
		// always committed by the instance that processed it.
		kgo.BlockRebalanceOnPoll(),
		// A dead instance's partitions move after 10 s instead of Kafka's
		// default 45 s (found when a stuck member blocked the group).
		kgo.SessionTimeout(10*time.Second),
		kgo.HeartbeatInterval(time.Second),
		// A clean shutdown must wait for any in-progress rebalance before it
		// can leave the group (so final offsets commit safely). Bounding
		// rebalances to 10 s (default 60 s) keeps shutdown and failover fast.
		kgo.RebalanceTimeout(10*time.Second),
	)
	if err != nil {
		return err
	}
	defer consumerClient.Close()
	if err := kafka.Ping(ctx, consumerClient); err != nil {
		return err
	}

	reg := metrics.NewRegistry()
	store := location.NewStore(vk)
	consumer := location.NewConsumer(consumerClient, store, log, reg, location.ConsumerOptions{
		MaxBatch: batchSize,
		Shards:   shards,
	})
	sweeper := location.NewSweeper(store, log, reg, offlineAfter, sweepEvery)

	metricsLn, err := net.Listen("tcp", metricsAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", metricsAddr, err)
	}
	metricsServer := &http.Server{Handler: metrics.Handler(reg), ReadHeaderTimeout: 5 * time.Second}
	log.Info("location service started", "metrics", metricsLn.Addr().String(), "offline_after", offlineAfter.String())

	return run.Run(ctx, log,
		consumer.Run,
		sweeper.Run,
		run.HTTPServer(metricsServer, metricsLn, 10*time.Second),
	)
}
