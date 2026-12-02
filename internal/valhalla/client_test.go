package valhalla

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
)

func TestDecodePolyline(t *testing.T) {
	// The example from Google's polyline documentation (precision 5).
	got, err := DecodePolyline("_p~iF~ps|U_ulLnnqC_mqNvxq`@", 5)
	if err != nil {
		t.Fatal(err)
	}
	want := []geo.LatLng{{Lat: 38.5, Lng: -120.2}, {Lat: 40.7, Lng: -120.95}, {Lat: 43.252, Lng: -126.453}}
	if len(got) != len(want) {
		t.Fatalf("got %d points, want %d", len(got), len(want))
	}
	for i := range want {
		if math.Abs(got[i].Lat-want[i].Lat) > 1e-9 || math.Abs(got[i].Lng-want[i].Lng) > 1e-9 {
			t.Errorf("point %d = %v, want %v", i, got[i], want[i])
		}
	}

	if _, err := DecodePolyline("_p~iF~ps|U_ulL", 5); err == nil {
		t.Error("truncated polyline: expected error")
	}
}

func TestRoute(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/route" {
			http.NotFound(w, r)
			return
		}
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req["costing"] != CostingMotorcycle {
			t.Errorf("costing = %v", req["costing"])
		}
		// Same shape as the Google example, but precision 6 => values / 10.
		_, _ = w.Write([]byte(`{"trip":{"legs":[{"shape":"_p~iF~ps|U_ulLnnqC_mqNvxq` + "`" + `@"}],
			"summary":{"length":7.5,"time":690}}}`))
	}))
	defer srv.Close()

	route, err := New(srv.URL, time.Second).Route(context.Background(),
		geo.LatLng{Lat: 12.97, Lng: 77.60}, geo.LatLng{Lat: 12.93, Lng: 77.62}, CostingMotorcycle)
	if err != nil {
		t.Fatal(err)
	}
	if len(route.Points) != 3 || route.LengthKm != 7.5 || route.DurationS != 690 {
		t.Fatalf("unexpected route: %+v", route)
	}
	if math.Abs(route.Points[0].Lat-3.85) > 1e-9 {
		t.Errorf("first point lat = %v, want 3.85 (precision 6)", route.Points[0].Lat)
	}
}

func TestRouteErrorIncludesValhallaMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"No suitable edges near location"}`))
	}))
	defer srv.Close()

	_, err := New(srv.URL, time.Second).Route(context.Background(), geo.LatLng{}, geo.LatLng{}, CostingMotorcycle)
	if err == nil {
		t.Fatal("expected error")
	}
	if want := "No suitable edges"; !strings.Contains(err.Error(), want) {
		t.Errorf("error %q does not include %q", err, want)
	}
}
