// Package e2e holds end-to-end tests: real gRPC, real Kafka, real Valkey,
// started in throwaway Docker containers. Skipped with `go test -short`.
package e2e

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/valkey-io/valkey-go"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/timestamppb"

	geov1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/geo/v1"
	riderv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/rider/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/gateway"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/kafka"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

// TestRiderLocationsEndToEnd: a rider streams GPS through the gateway, Kafka
// and the location service, and ends up in the right region in Valkey —
// including after crossing into a new region and receiving a late update.
func TestRiderLocationsEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker; skipped with -short")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	brokers := startKafka(t, ctx)
	vk := startValkey(t, ctx)
	createTopic(t, ctx, brokers)

	// --- the real services, in-process ---
	svcCtx, stopServices := context.WithCancel(ctx)
	var services errgroup.Group
	t.Cleanup(func() { stopServices(); _ = services.Wait() })

	producer, err := kafka.NewProducer(brokers)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(producer.Close)
	pub := gateway.NewKafkaPublisher(producer, discard, prometheus.NewRegistry())
	gw := gateway.New(svcCtx, discard, pub, prometheus.NewRegistry(), gateway.Options{AllowAnonymous: true})
	grpcServer := grpc.NewServer()
	riderv1.RegisterRiderServiceServer(grpcServer, gw)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	services.Go(func() error { return grpcServer.Serve(ln) })
	t.Cleanup(grpcServer.Stop)

	consumerClient, err := kafka.NewConsumer(brokers, "location-e2e", []string{kafka.TopicRiderLocations},
		kgo.BlockRebalanceOnPoll())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(consumerClient.Close)
	store := location.NewStore(vk)
	consumer := location.NewConsumer(consumerClient, store, discard, prometheus.NewRegistry(), location.ConsumerOptions{})
	services.Go(func() error { return consumer.Run(svcCtx) })

	// --- a rider drives from MG Road to Whitefield ---
	conn, err := grpc.NewClient(ln.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	stream, err := riderv1.NewRiderServiceClient(conn).Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}

	riderID := "e2e-" + uuid.NewString()
	mgRoad := geo.LatLng{Lat: 12.9756, Lng: 77.6050}
	whitefield := geo.LatLng{Lat: 12.9698, Lng: 77.7500}
	mgRegion, _ := geo.RegionOf(mgRoad)
	wfRegion, _ := geo.RegionOf(whitefield)
	start := time.Now().Add(-10 * time.Second)

	send := func(p geo.LatLng, at time.Time) {
		t.Helper()
		err := stream.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Location{
			Location: &riderv1.LocationUpdate{
				Position:   &geov1.LatLng{Lat: p.Lat, Lng: p.Lng},
				RecordedAt: timestamppb.New(at),
			},
		}})
		if err != nil {
			t.Fatalf("send: %v", err)
		}
	}
	if err := stream.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Hello{
		Hello: &riderv1.Hello{RiderId: riderID},
	}}); err != nil {
		t.Fatal(err)
	}

	send(mgRoad, start)
	waitFor(t, "rider at MG Road", func() bool { return inRegion(ctx, store, mgRegion, riderID) })

	send(whitefield, start.Add(5*time.Second))
	waitFor(t, "rider moved to Whitefield", func() bool {
		return inRegion(ctx, store, wfRegion, riderID) && !inRegion(ctx, store, mgRegion, riderID)
	})

	// A late, older update (e.g. delayed on a bad network) must not move
	// the rider back.
	send(mgRoad, start.Add(2*time.Second))
	send(whitefield, start.Add(6*time.Second)) // marker: when this lands, the late one was processed
	time.Sleep(2 * time.Second)
	if inRegion(ctx, store, mgRegion, riderID) || !inRegion(ctx, store, wfRegion, riderID) {
		t.Fatal("late update moved the rider back to MG Road")
	}

	// Regression (found while load testing): an update the gateway accepted
	// must still reach Kafka even if the rider disconnects right after.
	quickCtx, disconnect := context.WithCancel(ctx)
	quick, err := riderv1.NewRiderServiceClient(conn).Connect(quickCtx)
	if err != nil {
		t.Fatal(err)
	}
	quickID := "e2e-" + uuid.NewString()
	_ = quick.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Hello{Hello: &riderv1.Hello{RiderId: quickID}}})
	_ = quick.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Location{Location: &riderv1.LocationUpdate{
		Position:   &geov1.LatLng{Lat: mgRoad.Lat, Lng: mgRoad.Lng},
		RecordedAt: timestamppb.Now(),
	}}})
	time.Sleep(50 * time.Millisecond) // let the gateway accept it
	disconnect()
	waitFor(t, "update from a rider who disconnected right away", func() bool {
		return inRegion(ctx, store, mgRegion, quickID)
	})
}

func inRegion(ctx context.Context, store *location.Store, region geo.RegionID, riderID string) bool {
	riders, err := store.RidersInRegion(ctx, "app_sandbox", string(region))
	if err != nil {
		return false
	}
	for _, r := range riders {
		if r.ID == "app_sandbox/"+riderID { // anonymous riders belong to the sandbox app
			return true
		}
	}
	return false
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for: %s", what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// startKafka runs the official apache/kafka image (same as compose.yaml) in
// KRaft mode. Kafka must advertise an address clients can reach, so we pick
// a free host port first and advertise localhost:<port>.
func startKafka(t *testing.T, ctx context.Context) []string {
	t.Helper()
	port := freePort(t)
	ctr, err := testcontainers.Run(ctx, "apache/kafka:4.1.2",
		testcontainers.WithExposedPorts("9092/tcp"),
		// Bind container port 9092 to the pre-picked host port, so the
		// address Kafka advertises (localhost:<port>) is the one we reach.
		testcontainers.WithHostConfigModifier(func(hc *container.HostConfig) {
			hc.PortBindings = network.PortMap{
				network.MustParsePort("9092/tcp"): {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: strconv.Itoa(port)}},
			}
		}),
		testcontainers.WithEnv(map[string]string{
			"KAFKA_NODE_ID":                                  "1",
			"KAFKA_PROCESS_ROLES":                            "broker,controller",
			"KAFKA_CONTROLLER_QUORUM_VOTERS":                 "1@localhost:9093",
			"KAFKA_LISTENERS":                                "PLAINTEXT://:9092,CONTROLLER://:9093",
			"KAFKA_ADVERTISED_LISTENERS":                     fmt.Sprintf("PLAINTEXT://localhost:%d", port),
			"KAFKA_LISTENER_SECURITY_PROTOCOL_MAP":           "PLAINTEXT:PLAINTEXT,CONTROLLER:PLAINTEXT",
			"KAFKA_CONTROLLER_LISTENER_NAMES":                "CONTROLLER",
			"KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR":         "1",
			"KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR": "1",
			"KAFKA_TRANSACTION_STATE_LOG_MIN_ISR":            "1",
			"KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS":         "0",
			"KAFKA_HEAP_OPTS":                                "-Xms256m -Xmx512m",
		}),
		testcontainers.WithWaitStrategy(wait.ForLog("Kafka Server started").WithStartupTimeout(2*time.Minute)),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start kafka: %v", err)
	}
	return []string{fmt.Sprintf("localhost:%d", port)}
}

func startValkey(t *testing.T, ctx context.Context) valkey.Client {
	t.Helper()
	ctr, err := testcontainers.Run(ctx, "valkey/valkey:8.1-alpine",
		testcontainers.WithExposedPorts("6379/tcp"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("6379/tcp")),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start valkey: %v", err)
	}
	addr, err := ctr.PortEndpoint(ctx, "6379/tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	client, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{addr}, DisableCache: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client
}

func createTopic(t *testing.T, ctx context.Context, brokers []string) {
	t.Helper()
	client, err := kgo.NewClient(kgo.SeedBrokers(brokers...))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	resp, err := kadm.NewClient(client).CreateTopic(ctx, 3, 1, nil, kafka.TopicRiderLocations)
	if err != nil || resp.Err != nil {
		t.Fatalf("create topic: %v %v", err, resp.Err)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().(*net.TCPAddr).Port
}
