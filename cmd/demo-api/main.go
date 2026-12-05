// Command demo-api serves the demo UI's live data stream and demo controls.
//
//	DEMO_MODE=true go run ./cmd/demo-api
//
// Settings (environment variables):
//
//	DEMO_MODE         must be "true" or the service refuses to start
//	DEMO_API_ADDR     listen address, loopback only (default 127.0.0.1:8090)
//	VALKEY_ADDR       default localhost:16379
//	KAFKA_BROKERS     default localhost:19092
//	SIMULATOR_URL     simulator control API (default http://127.0.0.1:8091)
//	JOBS_URL          Jobs API (default http://127.0.0.1:8080)
//	POSTGRES_DSN      read-only view of jobs for the live map
//	SNAPSHOT_EVERY    how often the UI gets a new snapshot (default 1s)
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

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/valkey-io/valkey-go"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/apps"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/conditions"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/demoapi"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/dispatch"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobsapi"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/config"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/kafka"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/logging"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/run"
)

// maxHealthyLag: more unprocessed location events than this (~10 s of
// traffic at 1,000 riders) marks the location service unhealthy.
const maxHealthyLag = 3_000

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
	valkeyAddr := env.String("VALKEY_ADDR", "localhost:16379")
	brokers := kafka.Brokers(env.String("KAFKA_BROKERS", "localhost:19092"))
	simURL := env.String("SIMULATOR_URL", "http://127.0.0.1:8091")
	valhallaURL := env.String("VALHALLA_URL", "http://localhost:8012")
	jobsURL := env.String("JOBS_URL", "http://127.0.0.1:8080")
	sandboxKey := env.String("DISPATCH_SANDBOX_KEY", apps.DevSandboxKey)
	dsn := env.String("POSTGRES_DSN", "postgres://dispatch:dispatch@localhost:15432/dispatch?sslmode=disable")
	gatewayAddr := env.String("GATEWAY_GRPC_ADDR", "127.0.0.1:9090")
	locationMetrics := env.String("LOCATION_METRICS_URL", "http://127.0.0.1:9102/healthz")
	snapshotEvery := env.Duration("SNAPSHOT_EVERY", time.Second)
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

	vk, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{valkeyAddr}, DisableCache: true})
	if err != nil {
		return fmt.Errorf("valkey: %w", err)
	}
	defer vk.Close()
	store := location.NewStore(vk)
	riderStates := dispatch.NewRiders(vk)

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("postgres: %w", err)
	}
	defer pool.Close()
	jobStore := jobs.NewStore(pool)

	kc, err := kgo.NewClient(kgo.SeedBrokers(brokers...))
	if err != nil {
		return fmt.Errorf("kafka: %w", err)
	}
	defer kc.Close()
	admin := kadm.NewClient(kc)
	sim := demoapi.NewSimClient(simURL)

	cluster, err := demoapi.NewCluster(vk)
	if err != nil {
		return fmt.Errorf("cluster view: %w", err)
	}

	hub := demoapi.NewHub()
	collector := demoapi.NewCollector(demoapi.Sources{
		Riders: func(ctx context.Context) ([]demoapi.RiderPos, error) {
			riders, err := store.AllRiders(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]demoapi.RiderPos, len(riders))
			for i, r := range riders {
				out[i] = demoapi.RiderPos{ID: r.ID, AppID: r.AppID, Lat: r.Lat, Lng: r.Lng}
			}
			return out, nil
		},
		Online:  store.OnlineCount,
		Regions: store.ActiveRegions,
		EndOffsets: func(ctx context.Context) (int64, error) {
			offsets, err := admin.ListEndOffsets(ctx, kafka.TopicRiderLocations)
			if err != nil {
				return 0, err
			}
			var total int64
			offsets.Each(func(o kadm.ListedOffset) { total += o.Offset })
			return total, offsets.Error()
		},
		ConsumerLag: func(ctx context.Context) (int64, error) {
			lags, err := admin.Lag(ctx, "location")
			if err != nil {
				return 0, err
			}
			l, ok := lags["location"]
			if !ok || l.Error() != nil {
				return 0, fmt.Errorf("lag unavailable")
			}
			return l.Lag.Total(), nil
		},
		Simulator:   sim.Status,
		RiderStates: riderStates.States,
		Cluster:     func(ctx context.Context) (any, error) { return cluster.View(ctx) },
		Jobs: func(ctx context.Context) (any, error) {
			list, err := jobStore.RecentJobs(ctx, "", time.Now().Add(-3*time.Minute), 150) // operator view: all apps
			if err != nil {
				return nil, err
			}
			views := make([]jobsapi.JobView, len(list))
			for i, j := range list {
				views[i] = jobsapi.View(j)
			}
			return map[string]any{"jobs": views}, nil
		},
		JobStats: func(ctx context.Context) (*demoapi.JobStats, error) {
			st, err := jobStore.Stats(ctx)
			if err != nil {
				return nil, err
			}
			return &demoapi.JobStats{
				CreatedLastMin: st.CreatedLastMin, Open: st.Open, AvgAssignSeconds: st.AvgAssignSeconds,
				AcceptanceRate: st.AcceptanceRate, AvgPickupETAS: st.AvgPickupETAS, DeliveredLast10m: st.DeliveredLast10m,
			}, nil
		},
		Health: []demoapi.HealthCheck{
			{Name: "Jobs API", Role: "Public REST API, outbox publisher", Check: demoapi.HTTPCheck(jobsURL + "/healthz")},
			{Name: "Dispatch ×3", Role: "Matching, offers, trip tracking (zones split across instances)", Check: func(ctx context.Context) error {
				view, err := cluster.View(ctx)
				if err != nil {
					return err
				}
				running := 0
				for _, in := range view.Instances {
					if in.Status == "running" {
						running++
					}
				}
				if running == 0 {
					return fmt.Errorf("no dispatch instance running")
				}
				return nil
			}},
			{Name: "Gateway", Role: "Rider Stream API (gRPC)", Check: demoapi.TCPCheck(gatewayAddr)},
			{Name: "Location service", Role: "Kafka -> live rider index", Check: func(ctx context.Context) error {
				if err := demoapi.HTTPCheck(locationMetrics)(ctx); err != nil {
					return err
				}
				// "Process is up" isn't enough: a consumer can be alive but
				// stuck (seen when Kafka's group coordinator failed). A
				// growing backlog is the real symptom.
				lags, err := admin.Lag(ctx, "location")
				if err != nil {
					return err
				}
				if l, ok := lags["location"]; ok && l.Lag.Total() > maxHealthyLag {
					return fmt.Errorf("falling behind: %d events not yet processed", l.Lag.Total())
				}
				return nil
			}},
			{Name: "Kafka", Role: "Event backbone", Check: func(ctx context.Context) error { return kc.Ping(ctx) }},
			{Name: "Valkey", Role: "Live positions, geo index", Check: func(ctx context.Context) error {
				return vk.Do(ctx, vk.B().Ping().Build()).Error()
			}},
			{Name: "Valhalla", Role: "Road travel times", Check: demoapi.HTTPCheck(valhallaURL + "/status")},
			{Name: "PostgreSQL", Role: "Jobs, offers, outbox (source of truth)", Check: func(ctx context.Context) error { return pool.Ping(ctx) }},
			{Name: "Simulator", Role: "Sandbox rider fleet", Check: func(ctx context.Context) error {
				_, err := sim.Status(ctx)
				return err
			}},
		},
	}, hub, log, snapshotEvery)

	// Cancelled when the HTTP server begins shutting down, so open
	// WebSocket streams close instead of holding the process open.
	wsShutdown, closeStreams := context.WithCancel(context.Background())
	defer closeStreams()

	api := demoapi.New(wsShutdown, log, demoapi.Options{
		Version: version, Hub: hub, Simulator: sim, Jobs: demoapi.NewJobsProxy(jobsURL, sandboxKey), Cluster: cluster,
		Conditions: &demoapi.Conditions{Client: vk, Reader: conditions.NewReader(vk)},
		Clients:    &demoapi.Clients{Pool: pool, Apps: apps.NewStore(pool), Jobs: jobStore, Locations: store, Riders: riderStates, Agents: agents.NewLive(vk)},
	})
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

	return run.Run(ctx, log, collector.Run, run.HTTPServer(srv, ln, shutdownTimeout))
}
