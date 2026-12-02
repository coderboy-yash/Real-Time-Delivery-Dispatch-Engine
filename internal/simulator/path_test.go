package simulator

import (
	"math"
	"testing"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
)

func TestPathAt(t *testing.T) {
	// Due east along the equator-ish line near Bengaluru, then due north.
	a := geo.LatLng{Lat: 12.97, Lng: 77.60}
	b := geo.LatLng{Lat: 12.97, Lng: 77.61}
	c := geo.LatLng{Lat: 12.98, Lng: 77.61}
	p := NewPath([]geo.LatLng{a, b, c})

	ab := geo.DistanceMeters(a, b)
	bc := geo.DistanceMeters(b, c)
	if math.Abs(p.Length()-(ab+bc)) > 1e-6 {
		t.Fatalf("length = %v, want %v", p.Length(), ab+bc)
	}

	mid, h := p.At(ab / 2)
	if math.Abs(mid.Lng-77.605) > 1e-6 || math.Abs(mid.Lat-12.97) > 1e-6 {
		t.Errorf("halfway along first segment = %v, want (12.97, 77.605)", mid)
	}
	if math.Abs(h-90) > 0.1 {
		t.Errorf("heading on eastbound segment = %.2f, want 90", h)
	}

	_, h = p.At(ab + bc/2)
	if h > 0.1 && h < 359.9 {
		t.Errorf("heading on northbound segment = %.2f, want 0", h)
	}

	if start, _ := p.At(-5); start != a {
		t.Errorf("before start = %v, want %v", start, a)
	}
	if end, _ := p.At(p.Length() + 100); end != c {
		t.Errorf("past end = %v, want %v", end, c)
	}
}
