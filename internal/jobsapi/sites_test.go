package jobsapi

import (
	"net/http"
	"strings"
	"testing"
)

var italianDarbaar = map[string]any{
	"name": "Italian Darbaar", "address": "12th Main, Indiranagar", "externalId": "rest-1",
	"location": map[string]float64{"lat": 12.9719, "lng": 77.6412},
}

var customer = map[string]float64{"lat": 12.9352, "lng": 77.6245}

func TestSites(t *testing.T) {
	srv, _, _ := newServerWithValkey(t)
	skA, _ := register(t, srv, "ForkFleet")
	skB, _ := register(t, srv, "Another App")

	var siteID string
	t.Run("create and list a site", func(t *testing.T) {
		code, body := call(t, srv, "POST", "/v1/sites", skA, italianDarbaar)
		if code != http.StatusCreated {
			t.Fatalf("create: %d %v", code, body)
		}
		siteID = body["id"].(string)
		if !strings.HasPrefix(siteID, "site_") || body["regionId"] == "" || body["active"] != true {
			t.Fatalf("site %v", body)
		}
		_, list := call(t, srv, "GET", "/v1/sites", skA, nil)
		if n := len(list["sites"].([]any)); n != 1 {
			t.Fatalf("%d sites, want 1", n)
		}
	})

	t.Run("validation", func(t *testing.T) {
		mumbai := map[string]any{"name": "Far away", "location": map[string]float64{"lat": 19.07, "lng": 72.87}}
		if code, _ := call(t, srv, "POST", "/v1/sites", skA, mumbai); code != http.StatusUnprocessableEntity {
			t.Errorf("outside the service area: %d, want 422", code)
		}
		if code, _ := call(t, srv, "POST", "/v1/sites", skA, map[string]any{"name": "No location"}); code != http.StatusUnprocessableEntity {
			t.Errorf("no location: %d, want 422", code)
		}
		if code, _ := call(t, srv, "POST", "/v1/sites", skA, italianDarbaar); code != http.StatusConflict {
			t.Errorf("duplicate externalId: %d, want 409", code)
		}
	})

	t.Run("a job from a site picks up at the site", func(t *testing.T) {
		code, job := call(t, srv, "POST", "/v1/jobs", skA, map[string]any{"siteId": siteID, "drop": customer})
		if code != http.StatusCreated {
			t.Fatalf("create job: %d %v", code, job)
		}
		pickup := job["pickup"].(map[string]any)
		if job["siteId"] != siteID || pickup["lat"] != 12.9719 || pickup["lng"] != 77.6412 {
			t.Fatalf("job %v", job)
		}
		_, list := call(t, srv, "GET", "/v1/sites", skA, nil)
		stats := list["sites"].([]any)[0].(map[string]any)["stats"].(map[string]any)
		if stats["jobsToday"] != 1.0 || stats["openJobs"] != 1.0 {
			t.Errorf("site stats %v, want 1 job today, 1 open", stats)
		}
	})

	t.Run("pickup must be exactly one of siteId or coordinates", func(t *testing.T) {
		both := map[string]any{"siteId": siteID, "pickup": map[string]float64{"lat": 12.97, "lng": 77.64}, "drop": customer}
		if code, _ := call(t, srv, "POST", "/v1/jobs", skA, both); code != http.StatusUnprocessableEntity {
			t.Errorf("both: %d, want 422", code)
		}
		if code, _ := call(t, srv, "POST", "/v1/jobs", skA, map[string]any{"drop": customer}); code != http.StatusUnprocessableEntity {
			t.Errorf("neither: %d, want 422", code)
		}
	})

	t.Run("another app can't see or use the site", func(t *testing.T) {
		if code, _ := call(t, srv, "GET", "/v1/sites/"+siteID, skB, nil); code != http.StatusNotFound {
			t.Errorf("other app reading the site: %d, want 404", code)
		}
		if code, _ := call(t, srv, "PATCH", "/v1/sites/"+siteID, skB, map[string]any{"active": false}); code != http.StatusNotFound {
			t.Errorf("other app archiving the site: %d, want 404", code)
		}
		if code, _ := call(t, srv, "POST", "/v1/jobs", skB, map[string]any{"siteId": siteID, "drop": customer}); code != http.StatusUnprocessableEntity {
			t.Errorf("other app ordering from the site: %d, want 422", code)
		}
		// Another app may reuse the same externalId.
		if code, _ := call(t, srv, "POST", "/v1/sites", skB, italianDarbaar); code != http.StatusCreated {
			t.Errorf("same externalId in another app: %d, want 201", code)
		}
	})

	t.Run("rename, move and archive", func(t *testing.T) {
		code, s := call(t, srv, "PATCH", "/v1/sites/"+siteID, skA, map[string]any{
			"name": "Italian Darbaar — Indiranagar", "location": map[string]float64{"lat": 12.9725, "lng": 77.6400}})
		if code != http.StatusOK || s["name"] != "Italian Darbaar — Indiranagar" || s["location"].(map[string]any)["lat"] != 12.9725 {
			t.Fatalf("patch: %d %v", code, s)
		}
		if code, _ := call(t, srv, "PATCH", "/v1/sites/"+siteID, skA, map[string]any{"active": false}); code != http.StatusOK {
			t.Fatalf("archive: %d", code)
		}
		if code, _ := call(t, srv, "POST", "/v1/jobs", skA, map[string]any{"siteId": siteID, "drop": customer}); code != http.StatusUnprocessableEntity {
			t.Errorf("job from an archived site: %d, want 422", code)
		}
		_, list := call(t, srv, "GET", "/v1/sites", skA, nil)
		if n := len(list["sites"].([]any)); n != 0 {
			t.Errorf("archived site still listed by default (%d)", n)
		}
		_, all := call(t, srv, "GET", "/v1/sites?includeArchived=true", skA, nil)
		if n := len(all["sites"].([]any)); n != 1 {
			t.Errorf("includeArchived: %d sites, want 1", n)
		}
	})
}
