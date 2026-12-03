package jobsapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
)

func TestAgents(t *testing.T) {
	srv, _, vk := newServerWithValkey(t)
	skA, _ := register(t, srv, "ForkFleet")
	skB, _ := register(t, srv, "Another App")
	_, me := call(t, srv, "GET", "/v1/app", skA, nil)
	appA := me["app"].(map[string]any)["id"].(string)

	var agentID, token string
	t.Run("add an agent and get a login token", func(t *testing.T) {
		code, body := call(t, srv, "POST", "/v1/agents", skA, map[string]any{
			"name": "Ravi Kumar", "phone": "+91 90000 00001", "vehicle": "scooter", "externalId": "rider-17"})
		if code != http.StatusCreated {
			t.Fatalf("create: %d %v", code, body)
		}
		agentID, token = body["id"].(string), body["token"].(string)
		if !strings.HasPrefix(agentID, "agt_") || body["status"] != AgentOffline {
			t.Fatalf("agent %v", body)
		}
		claims, err := agents.Verify(testTokenSecret, token, time.Now())
		if err != nil || claims.AppID != appA || claims.AgentID != agentID {
			t.Fatalf("token claims %+v, %v; want app %s agent %s", claims, err, appA, agentID)
		}
	})

	t.Run("validation and duplicates", func(t *testing.T) {
		if code, _ := call(t, srv, "POST", "/v1/agents", skA, map[string]any{"name": "X", "vehicle": "truck"}); code != http.StatusUnprocessableEntity {
			t.Errorf("bad vehicle: %d, want 422", code)
		}
		if code, _ := call(t, srv, "POST", "/v1/agents", skA, map[string]any{"name": "Y", "externalId": "rider-17"}); code != http.StatusConflict {
			t.Errorf("duplicate externalId: %d, want 409", code)
		}
		// Another app may use the same externalId: IDs are per app.
		if code, _ := call(t, srv, "POST", "/v1/agents", skB, map[string]any{"name": "Z", "externalId": "rider-17"}); code != http.StatusCreated {
			t.Errorf("same externalId in another app: %d, want 201", code)
		}
	})

	t.Run("an app sees only its own agents", func(t *testing.T) {
		if code, _ := call(t, srv, "GET", "/v1/agents/"+agentID, skB, nil); code != http.StatusNotFound {
			t.Errorf("other app reading the agent: %d, want 404", code)
		}
		if code, _ := call(t, srv, "POST", "/v1/agents/"+agentID+"/deactivate", skB, map[string]any{}); code != http.StatusNotFound {
			t.Errorf("other app deactivating the agent: %d, want 404", code)
		}
		_, list := call(t, srv, "GET", "/v1/agents", skB, nil)
		if n := len(list["agents"].([]any)); n != 1 {
			t.Errorf("other app lists %d agents, want only its own 1", n)
		}
	})

	t.Run("bulk upsert by externalId", func(t *testing.T) {
		code, body := call(t, srv, "POST", "/v1/agents/bulk", skA, map[string]any{"agents": []map[string]any{
			{"externalId": "rider-17", "name": "Ravi K."}, // existing: renamed, same ID
			{"externalId": "rider-18", "name": "Asha", "vehicle": "bicycle"},
		}})
		if code != http.StatusOK {
			t.Fatalf("bulk: %d %v", code, body)
		}
		list := body["agents"].([]any)
		first := list[0].(map[string]any)
		if len(list) != 2 || first["id"] != agentID || first["name"] != "Ravi K." || first["token"] == "" {
			t.Fatalf("bulk result %v", list)
		}
		if code, _ := call(t, srv, "POST", "/v1/agents/bulk", skA, map[string]any{"agents": []map[string]any{{"name": "no external id"}}}); code != http.StatusUnprocessableEntity {
			t.Errorf("bulk without externalId: %d, want 422", code)
		}
	})

	t.Run("live status follows the location store", func(t *testing.T) {
		p := geo.LatLng{Lat: 12.9716, Lng: 77.6412}
		region, _ := geo.RegionOf(p)
		now := time.Now()
		if _, err := location.NewStore(vk).Apply(context.Background(), []location.Update{{AppID: appA, RiderID: agentID,
			Lat: p.Lat, Lng: p.Lng, Region: string(region), RecordedAt: now, ReceivedAt: now}}); err != nil {
			t.Fatal(err)
		}
		_, got := call(t, srv, "GET", "/v1/agents/"+agentID, skA, nil)
		if got["status"] != AgentAvailable || got["position"] == nil {
			t.Fatalf("online agent: %v", got)
		}
		_, list := call(t, srv, "GET", "/v1/agents", skA, nil)
		if c := list["counts"].(map[string]any); c[AgentAvailable] != 1.0 || c[AgentOffline] != 1.0 {
			t.Errorf("counts %v", c)
		}
	})

	t.Run("deactivate blocks at once; activate restores", func(t *testing.T) {
		code, got := call(t, srv, "POST", "/v1/agents/"+agentID+"/deactivate", skA, map[string]any{})
		if code != http.StatusOK || got["status"] != AgentDeactivated {
			t.Fatalf("deactivate: %d %v", code, got)
		}
		blocked, _ := agents.NewDenyList(vk).IsInactive(context.Background(), agentID)
		if !blocked {
			t.Error("deactivated agent is not on the deny-list the gateway and dispatch check")
		}
		if code, _ := call(t, srv, "POST", "/v1/agents/"+agentID+"/token", skA, map[string]any{}); code != http.StatusConflict {
			t.Errorf("token for a deactivated agent: %d, want 409", code)
		}
		if code, _ := call(t, srv, "POST", "/v1/agents/"+agentID+"/activate", skA, map[string]any{}); code != http.StatusOK {
			t.Fatalf("activate: %d", code)
		}
		if blocked, _ := agents.NewDenyList(vk).IsInactive(context.Background(), agentID); blocked {
			t.Error("activated agent is still on the deny-list")
		}
		if code, body := call(t, srv, "POST", "/v1/agents/"+agentID+"/token", skA, map[string]any{}); code != http.StatusOK || body["token"] == "" {
			t.Errorf("new token: %d %v", code, body)
		}
	})
}
