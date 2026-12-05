// Package gateway is the entry point for riders: one long-lived gRPC stream
// per online rider (riderv1.RiderService/Connect).
//
// For each GPS update it checks the data, applies a per-rider rate limit and
// publishes a RiderLocationReported event to Kafka, keyed by rider ID
// (docs/decisions/0004). Offers to riders are added in Phase 2.
package gateway

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/time/rate"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/events/v1"
	geov1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/geo/v1"
	riderv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/rider/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
)

// Publisher sends location events onward (to Kafka in production).
type Publisher interface {
	PublishLocation(ctx context.Context, ev *eventsv1.RiderLocationReported) error
	// PublishRiderEvent sends an offer answer or trip progress, keyed by rider.
	PublishRiderEvent(ctx context.Context, riderID string, ev *eventsv1.RiderEvent) error
}

// AgentChecker says whether a driver is blocked, and remembers how to show
// a connected driver (name and vehicle from their token) while online.
type AgentChecker interface {
	IsInactive(ctx context.Context, riderID string) (bool, error)
	Remember(ctx context.Context, c agents.Claims) error
}

// Options tunes the server. Zero values get sensible defaults.
type Options struct {
	TokenSecret    []byte        // verifies agent tokens; required unless only anonymous riders are allowed
	Agents         AgentChecker  // blocked drivers + live display details (optional)
	Trips          TripFinder    // a reconnecting rider's job in progress, to resume (optional)
	AllowAnonymous bool          // accept Hello{rider_id} without a token, as the sandbox app (dev/tests only)
	HelloTimeout   time.Duration // how long a new stream has to say Hello (5s)
	MaxFuture      time.Duration // reject fixes dated further ahead (30s; clock skew)
	MaxAge         time.Duration // reject fixes older than this (60s; useless)
	RatePerSec     float64       // sustained updates per rider (2/s)
	Burst          int           // short bursts allowed (4)
	Area           geo.BBox      // service area (Bengaluru)
	Now            func() time.Time
}

func (o *Options) defaults() {
	if o.HelloTimeout == 0 {
		o.HelloTimeout = 5 * time.Second
	}
	if o.MaxFuture == 0 {
		o.MaxFuture = 30 * time.Second
	}
	if o.MaxAge == 0 {
		o.MaxAge = 60 * time.Second
	}
	if o.RatePerSec == 0 {
		o.RatePerSec = 2
	}
	if o.Burst == 0 {
		o.Burst = 4
	}
	if o.Area == (geo.BBox{}) {
		o.Area = geo.Bengaluru
	}
	if o.Now == nil {
		o.Now = time.Now
	}
}

// Server implements riderv1.RiderServiceServer.
type Server struct {
	riderv1.UnimplementedRiderServiceServer

	log      *slog.Logger
	pub      Publisher
	opts     Options
	shutdown context.Context // cancelled when the service is stopping
	inboxes  *Inboxes        // offers and results waiting for connected riders
	m        *serverMetrics
}

// New returns a Server. Streams end with codes.Unavailable when shutdown is
// cancelled, so riders reconnect (to another instance) instead of hanging.
func New(shutdown context.Context, log *slog.Logger, pub Publisher, reg prometheus.Registerer, opts Options) *Server {
	opts.defaults()
	return &Server{log: log, pub: pub, opts: opts, shutdown: shutdown, inboxes: NewInboxes(), m: newServerMetrics(reg)}
}

// Inboxes returns the registry used to deliver messages to this instance's
// connected riders.
func (s *Server) Inboxes() *Inboxes { return s.inboxes }

// Rejection reasons, used in logs and the rejected_total metric.
const (
	reasonOutsideArea = "outside_area"
	reasonFuture      = "future_timestamp"
	reasonTooOld      = "too_old"
	reasonBadMessage  = "bad_message"
	reasonRateLimited = "rate_limited"
)

// Connect handles one rider's stream.
func (s *Server) Connect(stream riderv1.RiderService_ConnectServer) error {
	ctx := stream.Context()

	appID, riderID, err := s.awaitHello(stream)
	if err != nil {
		return err
	}
	log := s.log.With("rider_id", riderID, "app_id", appID)
	s.m.connected.Inc()
	defer s.m.connected.Dec()
	inbox := s.inboxes.Register(riderID)
	defer s.inboxes.Unregister(riderID, inbox)
	log.Debug("rider connected")
	if err := s.resume(ctx, log, stream, riderID); err != nil {
		return err
	}

	// Recv blocks, so it runs in its own goroutine; the loop below can then
	// also react to shutdown. The goroutine ends when the stream ends.
	msgs := make(chan *riderv1.ConnectRequest)
	recvErr := make(chan error, 1)
	go func() {
		for {
			msg, err := stream.Recv()
			if err != nil {
				recvErr <- err
				return
			}
			select {
			case msgs <- msg:
			case <-ctx.Done():
				return
			}
		}
	}()

	limiter := rate.NewLimiter(rate.Limit(s.opts.RatePerSec), s.opts.Burst)
	for {
		select {
		case <-s.shutdown.Done():
			return status.Error(codes.Unavailable, "gateway shutting down; reconnect")
		case <-ctx.Done():
			return ctx.Err()
		case err := <-recvErr:
			if isStreamClosed(err) {
				log.Debug("rider disconnected")
				return nil
			}
			return err
		case msg := <-msgs:
			s.handle(ctx, log, appID, riderID, limiter, msg)
		case <-inbox.Kicked:
			return status.Error(codes.PermissionDenied, "agent blocked by its platform")
		case out := <-inbox.Messages:
			// Only this loop sends on the stream: gRPC streams are not safe
			// for concurrent Send.
			if err := stream.Send(out); err != nil {
				return err
			}
			s.m.delivered.Inc()
		}
	}
}

// resume tells a rider who already has a job about it (the app restarted
// mid-delivery and lost its state). A failed lookup is only logged: the
// rider stays connected, and the dispatch watchdog catches a stalled trip.
func (s *Server) resume(ctx context.Context, log *slog.Logger, stream riderv1.RiderService_ConnectServer, riderID string) error {
	if s.opts.Trips == nil {
		return nil
	}
	lookup, cancel := context.WithTimeout(ctx, 2*time.Second)
	trip, err := s.opts.Trips.ActiveTrip(lookup, riderID)
	cancel()
	if err != nil {
		log.Warn("could not look up active trip", "error", err)
		return nil
	}
	if trip == nil {
		return nil
	}
	log.Info("rider reconnected mid-trip; resuming", "job_id", trip.GetJobId(), "stage", trip.GetStage().String())
	s.m.delivered.Inc()
	return stream.Send(&riderv1.ConnectResponse{Payload: &riderv1.ConnectResponse_ActiveTrip{ActiveTrip: trip}})
}

// awaitHello waits for the first message and authenticates the rider:
// a signed agent token (normal), or a bare rider ID when anonymous riders
// are allowed (sandbox app; local development and tests only).
func (s *Server) awaitHello(stream riderv1.RiderService_ConnectServer) (appID, riderID string, err error) {
	type result struct {
		msg *riderv1.ConnectRequest
		err error
	}
	first := make(chan result, 1)
	go func() {
		msg, err := stream.Recv()
		first <- result{msg, err}
	}()

	select {
	case r := <-first:
		if r.err != nil {
			return "", "", r.err
		}
		hello := r.msg.GetHello()
		switch {
		case hello == nil:
			return "", "", status.Error(codes.InvalidArgument, "first message must be Hello")
		case hello.GetAgentToken() != "":
			return s.authenticate(stream.Context(), hello.GetAgentToken())
		case hello.GetRiderId() != "" && s.opts.AllowAnonymous:
			return "app_sandbox", agents.RiderID("app_sandbox", hello.GetRiderId()), nil
		default:
			return "", "", status.Error(codes.Unauthenticated, "Hello needs an agent_token")
		}
	case <-time.After(s.opts.HelloTimeout):
		return "", "", status.Error(codes.DeadlineExceeded, "no Hello received in time")
	case <-s.shutdown.Done():
		return "", "", status.Error(codes.Unavailable, "gateway shutting down; reconnect")
	}
}

func (s *Server) authenticate(ctx context.Context, token string) (appID, riderID string, err error) {
	claims, err := agents.Verify(s.opts.TokenSecret, token, s.opts.Now())
	if errors.Is(err, agents.ErrTokenExpired) {
		return "", "", status.Error(codes.Unauthenticated, "agent token expired; ask the platform for a new one")
	}
	if err != nil {
		return "", "", status.Error(codes.Unauthenticated, "invalid agent token")
	}
	rider := claims.RiderID()
	if s.opts.Agents != nil {
		blocked, err := s.opts.Agents.IsInactive(ctx, rider)
		if err != nil {
			return "", "", status.Error(codes.Unavailable, "could not check agent; retry")
		}
		if blocked {
			return "", "", status.Error(codes.PermissionDenied, "agent blocked by its platform")
		}
		if err := s.opts.Agents.Remember(ctx, claims); err != nil {
			s.log.Warn("could not store agent display details", "error", err)
		}
	}
	return claims.AppID, rider, nil
}

func (s *Server) handle(ctx context.Context, log *slog.Logger, appID, riderID string, limiter *rate.Limiter, msg *riderv1.ConnectRequest) {
	switch p := msg.GetPayload().(type) {
	case *riderv1.ConnectRequest_Location:
		if !limiter.Allow() {
			s.m.rejected.WithLabelValues(reasonRateLimited).Inc()
			return
		}
		ev, reason := s.toEvent(appID, riderID, p.Location)
		if reason != "" {
			s.m.rejected.WithLabelValues(reason).Inc()
			log.Debug("location rejected", "reason", reason)
			return
		}
		if err := s.pub.PublishLocation(ctx, ev); err != nil {
			s.m.publishErrors.Inc()
			log.Warn("publish failed", "error", err)
			return
		}
		s.m.accepted.Inc()

	case *riderv1.ConnectRequest_OfferAnswer:
		a := p.OfferAnswer
		if a.GetOfferId() == "" {
			s.m.rejected.WithLabelValues(reasonBadMessage).Inc()
			return
		}
		s.publishRiderEvent(ctx, log, riderID, &eventsv1.RiderEvent{Event: &eventsv1.RiderEvent_OfferAnswered{
			OfferAnswered: &eventsv1.RiderOfferAnswered{
				EventId:    uuid.Must(uuid.NewV7()).String(),
				RiderId:    riderID,
				OfferId:    a.GetOfferId(),
				Accepted:   a.GetAccepted(),
				AnsweredAt: timestamppb.New(s.opts.Now()),
			},
		}})

	case *riderv1.ConnectRequest_TripUpdate:
		u := p.TripUpdate
		if u.GetJobId() == "" || u.GetStage() == riderv1.TripUpdate_STAGE_UNSPECIFIED {
			s.m.rejected.WithLabelValues(reasonBadMessage).Inc()
			return
		}
		s.publishRiderEvent(ctx, log, riderID, &eventsv1.RiderEvent{Event: &eventsv1.RiderEvent_TripProgressed{
			TripProgressed: &eventsv1.RiderTripProgressed{
				EventId: uuid.Must(uuid.NewV7()).String(),
				RiderId: riderID,
				JobId:   u.GetJobId(),
				Stage:   u.GetStage(),
				At:      timestamppb.New(s.opts.Now()),
			},
		}})

	default:
		s.m.rejected.WithLabelValues(reasonBadMessage).Inc()
	}
}

func (s *Server) publishRiderEvent(ctx context.Context, log *slog.Logger, riderID string, ev *eventsv1.RiderEvent) {
	if err := s.pub.PublishRiderEvent(ctx, riderID, ev); err != nil {
		s.m.publishErrors.Inc()
		log.Warn("publish rider event failed", "error", err)
	}
}

// toEvent validates an update and turns it into an event. It returns a
// non-empty reason when the update must be dropped.
func (s *Server) toEvent(appID, riderID string, u *riderv1.LocationUpdate) (*eventsv1.RiderLocationReported, string) {
	pos := u.GetPosition()
	if pos == nil || u.GetRecordedAt() == nil {
		return nil, reasonBadMessage
	}
	p := geo.LatLng{Lat: pos.GetLat(), Lng: pos.GetLng()}
	if !s.opts.Area.Contains(p) {
		return nil, reasonOutsideArea
	}

	now := s.opts.Now()
	recorded := u.GetRecordedAt().AsTime()
	switch {
	case recorded.After(now.Add(s.opts.MaxFuture)):
		return nil, reasonFuture
	case recorded.Before(now.Add(-s.opts.MaxAge)):
		return nil, reasonTooOld
	}

	region, err := geo.RegionOf(p)
	if err != nil {
		return nil, reasonBadMessage
	}

	return &eventsv1.RiderLocationReported{
		EventId:        uuid.Must(uuid.NewV7()).String(),
		AppId:          appID,
		RiderId:        riderID,
		RegionId:       string(region),
		Position:       &geov1.LatLng{Lat: p.Lat, Lng: p.Lng},
		HeadingDegrees: u.GetHeadingDegrees(),
		SpeedMps:       u.GetSpeedMps(),
		RecordedAt:     u.GetRecordedAt(),
		ReceivedAt:     timestamppb.New(now),
	}, ""
}

func isStreamClosed(err error) bool {
	// io.EOF: the rider closed its side cleanly. Canceled: the rider went
	// away (network drop, app killed).
	return errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) ||
		status.Code(err) == codes.Canceled
}

type serverMetrics struct {
	delivered     prometheus.Counter
	connected     prometheus.Gauge
	accepted      prometheus.Counter
	rejected      *prometheus.CounterVec
	publishErrors prometheus.Counter
}

func newServerMetrics(reg prometheus.Registerer) *serverMetrics {
	m := &serverMetrics{
		delivered: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "gateway_messages_delivered_total", Help: "Offers and results sent to riders.",
		}),
		connected: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gateway_riders_connected", Help: "Riders with an open stream.",
		}),
		accepted: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "gateway_locations_accepted_total", Help: "Location updates published.",
		}),
		rejected: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gateway_locations_rejected_total", Help: "Location updates dropped, by reason.",
		}, []string{"reason"}),
		publishErrors: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "gateway_publish_errors_total", Help: "Location updates that failed to publish.",
		}),
	}
	reg.MustRegister(m.delivered, m.connected, m.accepted, m.rejected, m.publishErrors)
	return m
}
