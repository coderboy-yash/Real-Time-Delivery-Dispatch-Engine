package jobsapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
)

func TestTracking(t *testing.T) {
	srv, _, _ := newServerWithValkey(t)
	skA, _ := register(t, srv, "ForkFleet")
	skB, _ := register(t, srv, "Another App")
	_, job := call(t, srv, "POST", "/v1/jobs", skA, map[string]any{
		"pickup": map[string]any{"lat": 12.9719, "lng": 77.6412, "name": "Italian Darbaar", "ref": "rest-1"},
		"drop":   map[string]any{"lat": 12.9352, "lng": 77.6245, "name": "Home"},
	})
	if job["pickup"].(map[string]any)["ref"] != "rest-1" {
		t.Fatalf("job should carry the platform's pickup details: %v", job["pickup"])
	}
	jobID := job["id"].(string)

	var token string
	t.Run("the platform gets a link for its customer", func(t *testing.T) {
		code, body := call(t, srv, "POST", "/v1/jobs/"+jobID+"/tracking", skA, map[string]any{})
		if code != http.StatusOK {
			t.Fatalf("issue: %d %v", code, body)
		}
		token = body["token"].(string)
		if !strings.HasPrefix(token, "tt_") || !strings.HasSuffix(body["url"].(string), "#"+token) {
			t.Fatalf("link %v", body)
		}
		if code, _ := call(t, srv, "POST", "/v1/jobs/"+jobID+"/tracking", skB, map[string]any{}); code != http.StatusNotFound {
			t.Errorf("another app asking for a link: %d, want 404", code)
		}
	})

	t.Run("the customer reads it with no API key", func(t *testing.T) {
		code, v := call(t, srv, "GET", "/v1/tracking/"+token, "", nil)
		if code != http.StatusOK {
			t.Fatalf("track: %d %v", code, v)
		}
		if v["stage"] != StageSearching || v["pickup"].(map[string]any)["name"] != "Italian Darbaar" {
			t.Fatalf("view %v", v)
		}
		for _, leak := range []string{"riderId", "id", "appId", "history"} {
			if _, ok := v[leak]; ok {
				t.Errorf("tracking view exposes %q", leak)
			}
		}
	})

	t.Run("tampered links are not found", func(t *testing.T) {
		bad := token[:len(token)-3] + "abc"
		if code, _ := call(t, srv, "GET", "/v1/tracking/"+bad, "", nil); code != http.StatusNotFound {
			t.Errorf("tampered: %d, want 404", code)
		}
	})
}

func TestMilestonesHideOffersAndRetries(t *testing.T) {
	at := time.Now()
	hist := []jobs.HistoryEntry{
		{Status: jobs.Searching, At: at},
		{Status: jobs.Offered, At: at.Add(time.Second)},
		{Status: jobs.Searching, At: at.Add(16 * time.Second)}, // declined: back to searching
		{Status: jobs.Offered, At: at.Add(17 * time.Second)},
		{Status: jobs.Assigned, At: at.Add(20 * time.Second)},
		{Status: jobs.PickedUp, At: at.Add(9 * time.Minute)},
	}
	got := milestones(hist)
	want := []string{StageSearching, StageToPickup, StageToDrop}
	if len(got) != len(want) {
		t.Fatalf("milestones %v, want %v", got, want)
	}
	for i := range want {
		if got[i].Stage != want[i] {
			t.Errorf("step %d = %s, want %s", i, got[i].Stage, want[i])
		}
	}
	if !got[0].At.Equal(at) {
		t.Error("searching should be timed at its first occurrence")
	}
}
