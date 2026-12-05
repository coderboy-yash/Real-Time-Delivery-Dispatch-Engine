// Command jobs serves the public Jobs API and publishes job events from the
// outbox to Kafka.
//
// Settings (environment variables):
//
//	JOBS_ADDR       HTTP listen address (default 127.0.0.1:8080)
//	METRICS_ADDR    /metrics and /healthz (default 127.0.0.1:9103)
//	POSTGRES_DSN    default postgres://dispatch:dispatch@localhost:15432/dispatch?sslmode=disable
//	DB_MAX_CONNS    Postgres connections (default 32; pgx's own default of 8 queues order bursts)
//	KAFKA_BROKERS   default localhost:19092
//	VALHALLA_URL    default http://localhost:8012
//	VALKEY_ADDR     per-key rate limits (default localhost:16379)
//	RATE_PER_SEC    requests per second per API key (default 100, bursts of 2x)
//	ALLOW_SIGNUP    open app sign-up via POST /v1/apps (default true: local sandbox)
//	DISPATCH_SANDBOX_KEY  secret key seeded for the local sandbox app
//	AGENT_TOKEN_SECRET  signs agent tokens; must match the gateway's (default: dev-only)
//	TRACKING_TOKEN_SECRET  signs customer tracking links (default: dev-only)
//	TRACKING_PAGE_URL   hosted tracking page (default http://localhost:5173/track.html)
//	JOB_RETENTION       delete finished jobs this long after they end (default 168h);
//	                    the platform keeps its own order history
//	LOG_LEVEL       debug | info | warn | error (default info)
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/valkey-io/valkey-go"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/apps"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/conditions"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/dispatch"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobsapi"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/outbox"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/config"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/kafka"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/logging"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/metrics"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/run"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/ratelimit"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/tracking"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/valhalla"
)

// DefaultDSN is the local PostgreSQL from compose.yaml.
const DefaultDSN = "postgres://dispatch:dispatch@localhost:15432/dispatch?sslmode=disable"

func main() {
	if err := mainErr(); err != nil {
		fmt.Fprintln(os.Stderr, "jobs:", err)
		os.Exit(1)
	}
}

func mainErr() error {
	env := config.FromOS()
	addr := env.String("JOBS_ADDR", "127.0.0.1:8080")
	metricsAddr := env.String("METRICS_ADDR", "127.0.0.1:9103")
	dsn := env.String("POSTGRES_DSN", DefaultDSN)
	maxConns := env.Int("DB_MAX_CONNS", 32)
	brokers := kafka.Brokers(env.String("KAFKA_BROKERS", "localhost:19092"))
	valhallaURL := env.String("VALHALLA_URL", "http://localhost:8012")
	valkeyAddr := env.String("VALKEY_ADDR", "localhost:16379")
	ratePerSec := env.Int("RATE_PER_SEC", 100) // a platform's backend sends every order through one key
	allowSignup := env.Bool("ALLOW_SIGNUP", true)
	sandboxKey := env.String("DISPATCH_SANDBOX_KEY", apps.DevSandboxKey)
	tokenSecret := env.String("AGENT_TOKEN_SECRET", agents.DevTokenSecret)
	retention := env.Duration("JOB_RETENTION", 7*24*time.Hour)
	trackingSecret := env.String("TRACKING_TOKEN_SECRET", tracking.DevSecret)
	trackingPage := env.String("TRACKING_PAGE_URL", "http://localhost:5173/track.html")
	levelName := env.String("LOG_LEVEL", "info")
	if err := env.Err(); err != nil {
		return err
	}
	level, err := logging.ParseLevel(levelName)
	if err != nil {
		return err
	}
	log := logging.New(os.Stdout, "jobs", level)

	ctx, stop := run.SignalContext(context.Background())
	defer stop()

	if err := jobs.Migrate(ctx, dsn); err != nil {
		return err
	}
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("postgres: %w", err)
	}
	poolCfg.MaxConns = int32(maxConns) //nolint:gosec // small configured number
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return fmt.Errorf("postgres: %w", err)
	}
	defer pool.Close()

	producer, err := kafka.NewProducer(brokers)
	if err != nil {
		return err
	}
	defer producer.Close()

	reg := metrics.NewRegistry()
	store := jobs.NewStore(pool)
	if n, err := store.BackfillPartitions(ctx, func(region string) int32 {
		return kafka.PartitionFor(kafka.TopicJobEvents, region, kafka.JobEventsPartitions)
	}); err != nil {
		return fmt.Errorf("backfill partitions: %w", err)
	} else if n > 0 {
		log.Info("backfilled job partitions", "jobs", n)
	}
	appStore := apps.NewStore(pool)
	if err := appStore.EnsureKey(ctx, apps.SandboxAppID, apps.Secret, sandboxKey); err != nil {
		return fmt.Errorf("seed sandbox key: %w", err)
	}
	vk, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{valkeyAddr}, DisableCache: true})
	if err != nil {
		return fmt.Errorf("valkey: %w", err)
	}
	defer vk.Close()
	live := agents.NewLive(vk)
	router := valhalla.New(valhallaURL, 3*time.Second)
	api := jobsapi.New(store, router, log, jobsapi.Options{
		Matrix:      router,
		Apps:        appStore,
		Limiter:     ratelimit.New(vk, float64(ratePerSec), 2*ratePerSec),
		AllowSignup: allowSignup,
		Agents:      &live,
		AgentSecret: []byte(tokenSecret),
		Locations:   location.NewStore(vk),
		Riders:      dispatch.NewRiders(vk),
		// Customer tracking links: signed per job, opened in the hosted page.
		TrackingSecret: []byte(trackingSecret),
		TrackingPage:   trackingPage,
		Conditions:     conditions.NewReader(vk), // rain/traffic, set by the operator
	})
	publisher := outbox.New(pool, producer, log, reg, 50*time.Millisecond)

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	metricsLn, err := net.Listen("tcp", metricsAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", metricsAddr, err)
	}
	log.Info("jobs service listening", "api", ln.Addr().String(), "metrics", metricsLn.Addr().String())

	apiServer := &http.Server{Handler: api.Handler(), ReadHeaderTimeout: 5 * time.Second}
	metricsServer := &http.Server{Handler: metrics.Handler(reg), ReadHeaderTimeout: 5 * time.Second}
	return run.Run(ctx, log,
		run.HTTPServer(apiServer, ln, 10*time.Second),
		run.HTTPServer(metricsServer, metricsLn, 5*time.Second),
		publisher.Run,
		func(ctx context.Context) error { return purgeLoop(ctx, store, retention, log) },
	)
}

// purgeLoop deletes finished jobs older than the retention window, hourly.
// Several jobs-service instances may run it at once: deletes are idempotent.
func purgeLoop(ctx context.Context, store *jobs.Store, retention time.Duration, log *slog.Logger) error {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		n, err := store.Purge(ctx, time.Now().Add(-retention), 1000)
		switch {
		case err != nil && ctx.Err() == nil:
			log.Warn("purge of old jobs failed", "error", err)
		case n > 0:
			log.Info("purged finished jobs", "jobs", n, "older_than", retention.String())
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}
