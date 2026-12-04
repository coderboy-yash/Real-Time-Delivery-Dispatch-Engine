package jobsapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
)

// The engine keeps no driver directory: the platform describes its driver
// when asking for a token, and the engine knows the driver while online.
func TestAgents(t *testing.T) {
	srv, _, vk := newServerWithValkey(t)
	skA, _ := register(t, srv, "ForkFleet")
	skB, _ := register(t, srv, "Another App")
	_, me := call(t, srv, "GET", "/v1/app", skA, nil)
	appA := me["app"].(map[string]any)["id"].(string)
	live := agents.NewLive(vk)

	t.Run("a token carries the platform's own driver details", func(t *testing.T) {
		code, body := call(t, srv, "POST", "/v1/agents/rider-17/token", skA, map[string]any{"name": "Ravi Kumar", "vehicle": "scooter"})
		if code != http.StatusOK {
			t.Fatalf("token: %d %v", code, body)
		}
		c, err := agents.Verify(testTokenSecret, body["token"].(string), time.Now())
		if err != nil || c.AppID != appA || c.AgentID != "rider-17" || c.Name != "Ravi Kumar" || c.Vehicle != "scooter" {
			t.Fatalf("claims %+v, %v", c, err)
		}
		if exp, _ := time.Parse(time.RFC3339, body["expiresAt"].(string)); time.Until(exp) > 25*time.Hour {
			t.Errorf("default token should last about a day, expires %v", exp)
		}
	})

	t.Run("validation", func(t *testing.T) {
		cases := map[string]struct {
			path string
			body map[string]any
		}{
			"no name":     {"/v1/agents/rider-1/token", map[string]any{}},
			"bad vehicle": {"/v1/agents/rider-1/token", map[string]any{"name": "A", "vehicle": "truck"}},
			"bad id":      {"/v1/agents/has%20space/token", map[string]any{"name": "A"}},
		}
		for name, c := range cases {
			if code, _ := call(t, srv, "POST", c.path, skA, c.body); code != http.StatusUnprocessableEntity {
				t.Errorf("%s: %d, want 422", name, code)
			}
		}
	})

	t.Run("tokens for a whole shift at once", func(t *testing.T) {
		code, body := call(t, srv, "POST", "/v1/agents/tokens", skA, map[string]any{"agents": []map[string]any{
			{"id": "rider-18", "name": "Asha", "vehicle": "bicycle"},
			{"id": "rider-19", "name": "Imran"},
		}})
		if code != http.StatusOK || len(body["tokens"].([]any)) != 2 {
			t.Fatalf("bulk: %d %v", code, body)
		}
	})

	t.Run("live list shows online drivers of this platform only", func(t *testing.T) {
		rider := agents.RiderID(appA, "rider-17")
		p := geo.LatLng{Lat: 12.9716, Lng: 77.6412}
		region, _ := geo.RegionOf(p)
		now := time.Now()
		if _, err := location.NewStore(vk).Apply(context.Background(), []location.Update{{AppID: appA, RiderID: rider,
			Lat: p.Lat, Lng: p.Lng, Region: string(region), RecordedAt: now, ReceivedAt: now}}); err != nil {
			t.Fatal(err)
		}
		// What the gateway does when the driver connects with their token.
		if err := live.Remember(context.Background(), agents.Claims{AppID: appA, AgentID: "rider-17", Name: "Ravi Kumar", Vehicle: "scooter"}); err != nil {
			t.Fatal(err)
		}
		_, list := call(t, srv, "GET", "/v1/agents", skA, nil)
		got := list["agents"].([]any)
		if len(got) != 1 || got[0].(map[string]any)["id"] != "rider-17" || got[0].(map[string]any)["name"] != "Ravi Kumar" ||
			got[0].(map[string]any)["status"] != AgentAvailable {
			t.Fatalf("live list %v", got)
		}
		_, other := call(t, srv, "GET", "/v1/agents", skB, nil)
		if n := len(other["agents"].([]any)); n != 0 {
			t.Errorf("another platform sees %d drivers, want 0", n)
		}
		// Another platform's "rider-17" is a different driver: offline.
		if _, b := call(t, srv, "GET", "/v1/agents/rider-17", skB, nil); b["status"] != AgentOffline || b["name"] != nil {
			t.Errorf("other platform's rider-17: %v", b)
		}
	})

	t.Run("block is immediate and scoped to the platform", func(t *testing.T) {
		code, b := call(t, srv, "POST", "/v1/agents/rider-17/block", skA, map[string]any{})
		if code != http.StatusOK || b["status"] != AgentBlocked {
			t.Fatalf("block: %d %v", code, b)
		}
		if blocked, _ := live.IsInactive(context.Background(), agents.RiderID(appA, "rider-17")); !blocked {
			t.Error("gateway and dispatch would not see the block")
		}
		_, me := call(t, srv, "GET", "/v1/app", skB, nil)
		appB := me["app"].(map[string]any)["id"].(string)
		if blocked, _ := live.IsInactive(context.Background(), agents.RiderID(appB, "rider-17")); blocked {
			t.Error("blocking ForkFleet's rider-17 blocked another platform's rider-17")
		}
		if _, got := call(t, srv, "GET", "/v1/agents/rider-17", skA, nil); got["status"] != AgentBlocked {
			t.Errorf("status after block: %v", got["status"])
		}
		if code, _ := call(t, srv, "POST", "/v1/agents/rider-17/unblock", skA, map[string]any{}); code != http.StatusOK {
			t.Fatalf("unblock: %d", code)
		}
		if blocked, _ := live.IsInactive(context.Background(), agents.RiderID(appA, "rider-17")); blocked {
			t.Error("still blocked after unblock")
		}
	})
}
