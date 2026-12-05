package jobsapi

import (
	"context"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/conditions"
)

// The platform chooses how long an order may look for a rider.
func TestSearchTimeout(t *testing.T) {
	srv, _, _ := newServerWithValkey(t)
	sk, _ := register(t, srv, "BiteRush")
	job := func(timeout int) (int, map[string]any) {
		body := map[string]any{
			"pickup": map[string]any{"lat": 12.9719, "lng": 77.6412},
			"drop":   map[string]any{"lat": 12.9352, "lng": 77.6245},
		}
		if timeout != 0 {
			body["searchTimeoutS"] = timeout
		}
		return call(t, srv, "POST", "/v1/jobs", sk, body)
	}
	if code, b := job(0); code != http.StatusCreated || b["searchTimeoutS"] != 300.0 {
		t.Errorf("default: %d %v", code, b["searchTimeoutS"])
	}
	if code, b := job(480); code != http.StatusCreated || b["searchTimeoutS"] != 480.0 {
		t.Errorf("8 min for food: %d %v", code, b["searchTimeoutS"])
	}
	for _, bad := range []int{30, 3600} {
		if code, _ := job(bad); code != http.StatusUnprocessableEntity {
			t.Errorf("searchTimeoutS %d: %d, want 422", bad, code)
		}
	}

	// The customer's tracking page knows how long it has looked, and the limit.
	_, j := job(180)
	_, link := call(t, srv, "POST", "/v1/jobs/"+j["id"].(string)+"/tracking", sk, map[string]any{})
	_, v := call(t, srv, "GET", "/v1/tracking/"+link["token"].(string), "", nil)
	if v["stage"] != StageSearching || v["searchTimeoutS"] != 180.0 {
		t.Errorf("tracking while searching: %v", v)
	}
}

// In rain the operator stretches every estimate: quotes come back slower,
// and the board says so.
func TestRainStretchesEstimates(t *testing.T) {
	srv, _, vk := newServerWithValkey(t)
	sk, _ := register(t, srv, "OrderNow")
	req := map[string]any{"drop": map[string]any{"lat": 12.93, "lng": 77.63}, "pickups": []any{map[string]any{"lat": 12.9352, "lng": 77.6245}}}
	trip := func() float64 {
		_, b := call(t, srv, "POST", "/v1/quotes", sk, req)
		return b["quotes"].([]any)[0].(map[string]any)["tripS"].(float64)
	}
	dry := trip()
	if _, err := conditions.Set(context.Background(), vk, conditions.Rain, time.Now()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5100 * time.Millisecond) // the reader caches for 5 s
	_, b := call(t, srv, "POST", "/v1/quotes", sk, req)
	wet := b["quotes"].([]any)[0].(map[string]any)["tripS"].(float64)
	if b["conditions"] != conditions.Rain || math.Abs(wet-dry*1.3) > 1 {
		t.Errorf("rain: trip %v s (dry %v s, want ×1.3), conditions %v", wet, dry, b["conditions"])
	}
}
