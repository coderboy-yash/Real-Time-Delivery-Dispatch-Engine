// Command dispatch matches jobs to riders and follows each trip to delivery.
//
// Settings (environment variables):
//
//	POSTGRES_DSN    default postgres://dispatch:dispatch@localhost:15432/dispatch?sslmode=disable
//	KAFKA_BROKERS   default localhost:19092
//	VALKEY_ADDR     default localhost:16379
//	VALHALLA_URL    default http://localhost:8012
//	METRICS_ADDR    /metrics and /healthz (default 127.0.0.1:9104)
//	OFFER_TTL       how long a rider has to answer (default 15s)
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
	dsn := env.String("POSTGRES_DSN", "postgres://dispatch:dispatch@localhost:15432/dispatch?sslmode=disable")
	brokers := kafka.Brokers(env.String("KAFKA_BROKERS", "localhost:19092"))
	valkeyAddr := env.String("VALKEY_ADDR", "localhost:16379")
	valhallaURL := env.String("VALHALLA_URL", "http://localhost:8012")
	metricsAddr := env.String("METRICS_ADDR", "127.0.0.1:9104")
	offerTTL := env.Duration("OFFER_TTL", 15*time.Second)
	levelName := env.String("LOG_LEVEL", "info")
	if err := env.Err(); err != nil {
		return err
	}
	level, err := logging.ParseLevel(levelName)
	if err != nil {
		return err
	}
	log := logging.New(os.Stdout, "dispatch", level)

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
	consumerClient, err := kafka.NewConsumer(brokers, "dispatch",
		[]string{kafka.TopicJobEvents, kafka.TopicRiderEvents}, kgo.BlockRebalanceOnPoll())
	if err != nil {
		return err
	}
	defer consumerClient.Close()
	if err := kafka.Ping(ctx, consumerClient); err != nil {
		return err
	}

	reg := metrics.NewRegistry()
	engine := dispatch.New(jobs.NewStore(pool), dispatch.NewRiders(vk), valhalla.New(valhallaURL, 3*time.Second),
		log, reg, dispatch.Options{OfferTTL: offerTTL})
	if err := engine.Recover(ctx); err != nil {
		return err
	}
	consumer := dispatch.NewConsumer(consumerClient, engine, log)

	metricsLn, err := net.Listen("tcp", metricsAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", metricsAddr, err)
	}
	metricsServer := &http.Server{Handler: metrics.Handler(reg), ReadHeaderTimeout: 5 * time.Second}
	log.Info("dispatch started", "metrics", metricsLn.Addr().String(), "offer_ttl", offerTTL.String())

	return run.Run(ctx, log, engine.Run, consumer.Run, run.HTTPServer(metricsServer, metricsLn, 5*time.Second))
}
