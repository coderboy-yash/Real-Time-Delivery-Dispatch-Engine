package jobsapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
)

// A platform's staff open the live ops map from their admin: it shows that
// platform's live orders, never another's, and needs no API key in the browser.
func TestOps(t *testing.T) {
	srv, _, _ := newServerWithValkey(t)
	skA, _ := register(t, srv, "BiteRush")
	skB, _ := register(t, srv, "OrderNow")
	for _, c := range []struct{ key, name string }{{skA, "Italian Darbaar"}, {skB, "Dark store 1"}} {
		if code, body := call(t, srv, "POST", "/v1/jobs", c.key, map[string]any{
			"pickup": map[string]any{"lat": 12.9719, "lng": 77.6412, "name": c.name},
			"drop":   map[string]any{"lat": 12.9352, "lng": 77.6245, "name": "Home", "ref": "order-1"},
		}); code != http.StatusCreated {
			t.Fatalf("create: %d %v", code, body)
		}
	}

	code, link := call(t, srv, "POST", "/v1/ops/link", skA, map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("link: %d %v", code, link)
	}
	token := link["token"].(string)
	if !strings.HasPrefix(token, "ot_") || !strings.HasSuffix(link["url"].(string), "ops.html#"+token) {
		t.Fatalf("link %v", link)
	}
	if code, _ := call(t, srv, "POST", "/v1/ops/link", "", map[string]any{}); code != http.StatusUnauthorized {
		t.Errorf("link without a key: %d, want 401", code)
	}

	code, v := call(t, srv, "GET", "/v1/ops/"+token, "", nil)
	if code != http.StatusOK {
		t.Fatalf("ops: %d %v", code, v)
	}
	orders := v["orders"].([]any)
	if len(orders) != 1 {
		t.Fatalf("want only BiteRush's order, got %d: %v", len(orders), orders)
	}
	o := orders[0].(map[string]any)
	if o["pickup"].(map[string]any)["name"] != "Italian Darbaar" || o["ref"] != "order-1" || o["stage"] != StageSearching {
		t.Errorf("order %v", o)
	}
	if v["counts"].(map[string]any)["findingRider"] != 1.0 {
		t.Errorf("counts %v", v["counts"])
	}

	bad := token[:len(token)-3] + "abc"
	if code, _ := call(t, srv, "GET", "/v1/ops/"+bad, "", nil); code != http.StatusNotFound {
		t.Errorf("tampered: %d, want 404", code)
	}
}

// Which live orders need a person, judged against the engine's own estimates.
func TestOpsAlert(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) *time.Time { t := now.Add(-d); return &t }
	cases := []struct {
		name  string
		job   jobs.Job
		stage string
		want  string
	}{
		{"just ordered", jobs.Job{CreatedAt: now.Add(-30 * time.Second)}, StageSearching, ""},
		{"no rider for 3 min", jobs.Job{CreatedAt: now.Add(-3 * time.Minute)}, StageSearching, AlertNoRider},
		{"to pickup, within ETA", jobs.Job{AssignedAt: ago(4 * time.Minute), PickupETAS: 300}, StageToPickup, ""},
		{"to pickup, 6 min over ETA", jobs.Job{AssignedAt: ago(11 * time.Minute), PickupETAS: 300}, StageToPickup, AlertLatePickup},
		{"at pickup 5 min", jobs.Job{UpdatedAt: now.Add(-5 * time.Minute)}, StageAtPickup, ""},
		{"at pickup 12 min", jobs.Job{UpdatedAt: now.Add(-12 * time.Minute)}, StageAtPickup, AlertLongWait},
		{"to customer on time", jobs.Job{PickedUpAt: ago(10 * time.Minute), RouteDurationS: 600}, StageToDrop, ""},
		{"to customer 7 min late", jobs.Job{PickedUpAt: ago(17 * time.Minute), RouteDurationS: 600}, StageToDrop, AlertLateToDrop},
		{"no route known: 15 min allowance", jobs.Job{PickedUpAt: ago(16 * time.Minute)}, StageToDrop, ""},
	}
	for _, c := range cases {
		got, over := opsAlert(c.job, c.stage, now, 1)
		if got != c.want {
			t.Errorf("%s: alert %q, want %q", c.name, got, c.want)
		}
		if got != "" && over <= 0 {
			t.Errorf("%s: over %d s, want > 0", c.name, over)
		}
	}
	if _, over := opsAlert(jobs.Job{AssignedAt: ago(11 * time.Minute), PickupETAS: 300}, StageToPickup, now, 1); over < 355 || over > 365 {
		t.Errorf("late to pickup by about 6 min, got %d s", over)
	}
}
