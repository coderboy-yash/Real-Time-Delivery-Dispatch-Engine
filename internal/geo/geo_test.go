package geo

import (
	"math"
	"testing"
)

var (
	mgRoad      = LatLng{Lat: 12.9756, Lng: 77.6050}
	nearMGRoad  = LatLng{Lat: 12.9760, Lng: 77.6055} // ~70 m away
	koramangala = LatLng{Lat: 12.9352, Lng: 77.6245}
	whitefield  = LatLng{Lat: 12.9698, Lng: 77.7500}
)

func TestRegionOf(t *testing.T) {
	a, err := RegionOf(mgRoad)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 15 {
		t.Errorf("region id %q: want a 15-character H3 index", a)
	}

	b, _ := RegionOf(nearMGRoad)
	if a != b {
		t.Errorf("points 70 m apart in different regions: %s vs %s", a, b)
	}

	c, _ := RegionOf(whitefield)
	if a == c {
		t.Errorf("MG Road and Whitefield (16 km apart) in the same region %s", a)
	}
}

func TestNeighborsIsRegionPlusRing(t *testing.T) {
	r, _ := RegionOf(mgRoad)
	ns, err := Neighbors(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(ns) != 7 {
		t.Fatalf("got %d regions, want 7 (itself + 6 around it)", len(ns))
	}
	found := false
	for _, n := range ns {
		if n == r {
			found = true
		}
	}
	if !found {
		t.Error("neighbours do not include the region itself")
	}

	if _, err := Neighbors("not-a-region"); err == nil {
		t.Error("expected error for invalid region")
	}
}

func TestBengaluruHasAboutSixtyRegions(t *testing.T) {
	regions, err := RegionsIn(Bengaluru)
	if err != nil {
		t.Fatal(err)
	}
	// ~2,100 km² / ~36 km² per region. The exact count depends on how the
	// hexagons line up with the box edges.
	if n := len(regions); n < 45 || n > 80 {
		t.Errorf("got %d regions, expected roughly 60", n)
	}
	for _, p := range []LatLng{mgRoad, koramangala, whitefield} {
		r, _ := RegionOf(p)
		if !contains(regions, r) {
			t.Errorf("region %s of %v not in the city's region list", r, p)
		}
	}
}

func TestRegionBoundaryIsHexagon(t *testing.T) {
	r, _ := RegionOf(mgRoad)
	corners, err := RegionBoundary(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(corners) != 6 {
		t.Errorf("got %d corners, want 6", len(corners))
	}
}

func TestContains(t *testing.T) {
	if !Bengaluru.Contains(mgRoad) {
		t.Error("MG Road should be inside the service area")
	}
	if Bengaluru.Contains(LatLng{Lat: 19.0760, Lng: 72.8777}) { // Mumbai
		t.Error("Mumbai should be outside the service area")
	}
}

func TestDistanceMeters(t *testing.T) {
	// MG Road -> Koramangala is ~5 km in a straight line (7.5 km by road).
	d := DistanceMeters(mgRoad, koramangala)
	if d < 4_800 || d > 5_200 {
		t.Errorf("distance = %.0f m, want ~5,000 m", d)
	}
	if d := DistanceMeters(mgRoad, mgRoad); d != 0 {
		t.Errorf("distance to itself = %v, want 0", d)
	}
	if math.Abs(DistanceMeters(mgRoad, whitefield)-DistanceMeters(whitefield, mgRoad)) > 1e-6 {
		t.Error("distance should be symmetric")
	}
}

func contains(rs []RegionID, r RegionID) bool {
	for _, x := range rs {
		if x == r {
			return true
		}
	}
	return false
}
