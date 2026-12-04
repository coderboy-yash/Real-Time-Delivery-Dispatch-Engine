package gateway

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	riderv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/rider/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
)

var tokenSecret = []byte("gateway-test-secret")

type denyList map[string]bool

func (d denyList) IsInactive(_ context.Context, id string) (bool, error) { return d[id], nil }
func (d denyList) Remember(context.Context, agents.Claims) error         { return nil }

func token(app, agent string, ttl time.Duration, at time.Time) string {
	return agents.Sign(tokenSecret, agents.Claims{AppID: app, AgentID: agent, Name: "Ravi Kumar", Vehicle: "bike"}, ttl, at)
}

func (h *harness) connectWithToken(t *testing.T, token string) riderv1.RiderService_ConnectClient {
	t.Helper()
	stream, err := h.client.Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	send(t, stream, &riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Hello{
		Hello: &riderv1.Hello{AgentToken: token},
	}})
	return stream
}

func TestAgentTokenIdentifiesAppAndRider(t *testing.T) {
	h := start(t, Options{TokenSecret: tokenSecret})
	stream := h.connectWithToken(t, token("app_fork", "agt_1", time.Hour, now))

	send(t, stream, location(mgRoad, now.Add(-time.Second)))
	h.waitForEvents(t, 1)
	ev := h.pub.all()[0]
	// The platform's driver ID is namespaced by app: two platforms may both have a "17".
	if ev.GetAppId() != "app_fork" || ev.GetRiderId() != "app_fork/agt_1" {
		t.Fatalf("event app=%q rider=%q, want app_fork and app_fork/agt_1 from the token", ev.GetAppId(), ev.GetRiderId())
	}
}

func TestRejectedHellos(t *testing.T) {
	cases := []struct {
		name  string
		hello *riderv1.Hello
		deny  denyList
		want  codes.Code
	}{
		{"tampered token", &riderv1.Hello{AgentToken: agents.Sign([]byte("other"), agents.Claims{AppID: "app_fork", AgentID: "agt_1"}, time.Hour, now)}, nil, codes.Unauthenticated},
		{"expired token", &riderv1.Hello{AgentToken: token("app_fork", "agt_1", time.Hour, now.Add(-2*time.Hour))}, nil, codes.Unauthenticated},
		{"rider ID without a token", &riderv1.Hello{RiderId: "rider-1"}, nil, codes.Unauthenticated},
		{"blocked agent", &riderv1.Hello{AgentToken: token("app_fork", "agt_off", time.Hour, now)}, denyList{"app_fork/agt_off": true}, codes.PermissionDenied},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			opts := Options{TokenSecret: tokenSecret}
			if c.deny != nil {
				opts.Agents = c.deny
			}
			h := start(t, opts)
			stream, err := h.client.Connect(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			send(t, stream, &riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Hello{Hello: c.hello}})
			if _, err := stream.Recv(); status.Code(err) != c.want {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
}

func TestKickDisconnectsAgent(t *testing.T) {
	h := start(t, Options{TokenSecret: tokenSecret})
	stream := h.connectWithToken(t, token("app_fork", "agt_1", time.Hour, now))
	send(t, stream, location(mgRoad, now))
	h.waitForEvents(t, 1) // connected and registered

	deadline := time.Now().Add(2 * time.Second)
	for !h.server.Inboxes().Kick("app_fork/agt_1") {
		if time.Now().After(deadline) {
			t.Fatal("agent never registered an inbox")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := stream.Recv(); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("got %v, want PermissionDenied", err)
	}
}
