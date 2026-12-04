package gateway

import (
	"context"
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/events/v1"
	geov1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/geo/v1"
	riderv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/rider/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
)

var (
	discard = slog.New(slog.NewTextHandler(io.Discard, nil))
	now     = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	mgRoad  = &geov1.LatLng{Lat: 12.9756, Lng: 77.6050}
)

// fakePublisher records events instead of sending them to Kafka.
type fakePublisher struct {
	mu          sync.Mutex
	events      []*eventsv1.RiderLocationReported
	riderEvents []*eventsv1.RiderEvent
	got         chan struct{}
}

func newFakePublisher() *fakePublisher { return &fakePublisher{got: make(chan struct{}, 100)} }

func (f *fakePublisher) PublishLocation(_ context.Context, ev *eventsv1.RiderLocationReported) error {
	f.mu.Lock()
	f.events = append(f.events, ev)
	f.mu.Unlock()
	f.got <- struct{}{}
	return nil
}

func (f *fakePublisher) PublishRiderEvent(_ context.Context, _ string, ev *eventsv1.RiderEvent) error {
	f.mu.Lock()
	f.riderEvents = append(f.riderEvents, ev)
	f.mu.Unlock()
	f.got <- struct{}{}
	return nil
}

func (f *fakePublisher) allRiderEvents() []*eventsv1.RiderEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*eventsv1.RiderEvent(nil), f.riderEvents...)
}

func (f *fakePublisher) all() []*eventsv1.RiderLocationReported {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*eventsv1.RiderLocationReported(nil), f.events...)
}

type harness struct {
	server   *Server
	client   riderv1.RiderServiceClient
	pub      *fakePublisher
	reg      *prometheus.Registry
	shutdown context.CancelFunc
}

// start runs a real gRPC server over an in-memory connection.
func start(t *testing.T, opts Options) *harness {
	t.Helper()
	opts.Now = func() time.Time { return now }
	if opts.TokenSecret == nil {
		opts.AllowAnonymous = true // most tests connect by rider ID; token tests set a secret
	}
	if opts.HelloTimeout == 0 {
		opts.HelloTimeout = time.Second
	}

	shutdownCtx, shutdown := context.WithCancel(context.Background())
	pub := newFakePublisher()
	reg := prometheus.NewRegistry()
	srv := New(shutdownCtx, discard, pub, reg, opts)

	lis := bufconn.Listen(1 << 20)
	gs := grpc.NewServer()
	riderv1.RegisterRiderServiceServer(gs, srv)
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(func() { shutdown(); gs.Stop() })

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return &harness{server: srv, client: riderv1.NewRiderServiceClient(conn), pub: pub, reg: reg, shutdown: shutdown}
}

func (h *harness) connect(t *testing.T, riderID string) riderv1.RiderService_ConnectClient {
	t.Helper()
	stream, err := h.client.Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if riderID != "" {
		send(t, stream, &riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Hello{
			Hello: &riderv1.Hello{RiderId: riderID},
		}})
	}
	return stream
}

func send(t *testing.T, stream riderv1.RiderService_ConnectClient, msg *riderv1.ConnectRequest) {
	t.Helper()
	if err := stream.Send(msg); err != nil {
		t.Fatalf("send: %v", err)
	}
}

func location(pos *geov1.LatLng, recordedAt time.Time) *riderv1.ConnectRequest {
	return &riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Location{Location: &riderv1.LocationUpdate{
		Position:       pos,
		HeadingDegrees: 90,
		SpeedMps:       8,
		RecordedAt:     timestamppb.New(recordedAt),
	}}}
}

func (h *harness) waitForEvents(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-h.pub.got:
		case <-time.After(2 * time.Second):
			t.Fatalf("got %d events, want %d", i, n)
		}
	}
}

func (h *harness) rejected(reason string) float64 {
	return testutil.ToFloat64(h.server.m.rejected.WithLabelValues(reason))
}

// waitRejected waits until the rejected counter for reason reaches want.
func (h *harness) waitRejected(t *testing.T, reason string, want float64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for h.rejected(reason) < want {
		if time.Now().After(deadline) {
			t.Fatalf("rejected{%s} = %v, want %v", reason, h.rejected(reason), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestValidUpdateBecomesEvent(t *testing.T) {
	h := start(t, Options{})
	stream := h.connect(t, "rider-1")

	send(t, stream, location(mgRoad, now.Add(-time.Second)))
	h.waitForEvents(t, 1)

	ev := h.pub.all()[0]
	wantRegion, _ := geo.RegionOf(geo.LatLng{Lat: mgRoad.Lat, Lng: mgRoad.Lng})
	switch {
	case ev.GetRiderId() != "app_sandbox/rider-1": // anonymous riders belong to the sandbox app
		t.Errorf("rider_id = %q", ev.GetRiderId())
	case ev.GetRegionId() != string(wantRegion):
		t.Errorf("region_id = %q, want %q", ev.GetRegionId(), wantRegion)
	case ev.GetEventId() == "":
		t.Error("event_id is empty: consumers need it to detect duplicates")
	case !ev.GetReceivedAt().AsTime().Equal(now):
		t.Errorf("received_at = %v, want server time %v", ev.GetReceivedAt().AsTime(), now)
	}
}

func TestFirstMessageMustBeHello(t *testing.T) {
	h := start(t, Options{})
	stream := h.connect(t, "") // no Hello
	send(t, stream, location(mgRoad, now))

	if _, err := stream.Recv(); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("got %v, want InvalidArgument", err)
	}
}

func TestNoHelloInTime(t *testing.T) {
	h := start(t, Options{HelloTimeout: 50 * time.Millisecond})
	stream := h.connect(t, "")

	if _, err := stream.Recv(); status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("got %v, want DeadlineExceeded", err)
	}
}

func TestInvalidUpdatesAreDropped(t *testing.T) {
	cases := []struct {
		name   string
		msg    *riderv1.ConnectRequest
		reason string
	}{
		{"outside Bengaluru", location(&geov1.LatLng{Lat: 19.07, Lng: 72.87}, now), reasonOutsideArea},
		{"from the future", location(mgRoad, now.Add(time.Minute)), reasonFuture},
		{"too old", location(mgRoad, now.Add(-2*time.Minute)), reasonTooOld},
		{"no position", &riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Location{
			Location: &riderv1.LocationUpdate{RecordedAt: timestamppb.New(now)},
		}}, reasonBadMessage},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := start(t, Options{})
			stream := h.connect(t, "rider-1")
			send(t, stream, c.msg)
			h.waitRejected(t, c.reason, 1)
			if n := len(h.pub.all()); n != 0 {
				t.Errorf("%d events published, want 0", n)
			}
		})
	}
}

func TestRateLimitDropsExtraUpdates(t *testing.T) {
	// Burst of 3, practically no refill during the test.
	h := start(t, Options{RatePerSec: 0.001, Burst: 3})
	stream := h.connect(t, "rider-1")

	for i := 0; i < 5; i++ {
		send(t, stream, location(mgRoad, now))
	}
	h.waitForEvents(t, 3)
	h.waitRejected(t, reasonRateLimited, 2)
}

func TestShutdownEndsStreamsWithUnavailable(t *testing.T) {
	h := start(t, Options{})
	stream := h.connect(t, "rider-1")
	send(t, stream, location(mgRoad, now))
	h.waitForEvents(t, 1)

	h.shutdown()

	// Unavailable tells the rider's app: reconnect (to another instance).
	if _, err := stream.Recv(); status.Code(err) != codes.Unavailable {
		t.Fatalf("got %v, want Unavailable", err)
	}
}

func TestOfferIsDeliveredToTheConnectedRider(t *testing.T) {
	h := start(t, Options{})
	stream := h.connect(t, "rider-7")

	offer := &riderv1.ConnectResponse{Payload: &riderv1.ConnectResponse_Offer{Offer: &riderv1.Offer{
		OfferId: "offer-1", JobId: "job-1", PickupEtaSeconds: 240,
	}}}
	// The stream registers its inbox right after Hello; retry until it has.
	deadline := time.Now().Add(2 * time.Second)
	for !h.server.Inboxes().Deliver("app_sandbox/rider-7", offer) {
		if time.Now().After(deadline) {
			t.Fatal("rider never registered an inbox")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if h.server.Inboxes().Deliver("someone-else", offer) {
		t.Error("delivered to a rider who is not connected here")
	}

	got, err := stream.Recv()
	if err != nil {
		t.Fatal(err)
	}
	if got.GetOffer().GetOfferId() != "offer-1" || got.GetOffer().GetJobId() != "job-1" {
		t.Fatalf("got %v, want the offer", got)
	}
}

func TestAnswersAndTripUpdatesBecomeRiderEvents(t *testing.T) {
	h := start(t, Options{})
	stream := h.connect(t, "rider-8")

	send(t, stream, &riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_OfferAnswer{
		OfferAnswer: &riderv1.OfferAnswer{OfferId: "offer-9", Accepted: true},
	}})
	send(t, stream, &riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_TripUpdate{
		TripUpdate: &riderv1.TripUpdate{JobId: "job-9", Stage: riderv1.TripUpdate_STAGE_PICKED_UP},
	}})
	// Malformed: no offer ID, and a trip update without a stage.
	send(t, stream, &riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_OfferAnswer{OfferAnswer: &riderv1.OfferAnswer{}}})
	send(t, stream, &riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_TripUpdate{TripUpdate: &riderv1.TripUpdate{JobId: "job-9"}}})
	h.waitForEvents(t, 2)
	h.waitRejected(t, reasonBadMessage, 2)

	evs := h.pub.allRiderEvents()
	if len(evs) != 2 {
		t.Fatalf("%d rider events, want 2", len(evs))
	}
	a := evs[0].GetOfferAnswered()
	if a.GetRiderId() != "app_sandbox/rider-8" || a.GetOfferId() != "offer-9" || !a.GetAccepted() || a.GetEventId() == "" {
		t.Errorf("offer answer event = %v", a)
	}
	tr := evs[1].GetTripProgressed()
	if tr.GetRiderId() != "app_sandbox/rider-8" || tr.GetJobId() != "job-9" || tr.GetStage() != riderv1.TripUpdate_STAGE_PICKED_UP {
		t.Errorf("trip event = %v", tr)
	}
}
