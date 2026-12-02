// Package simulator drives a fleet of fake riders along real roads.
//
// Each rider is a goroutine with its own gRPC stream to the gateway — the
// same as a real rider's phone. Riders drive Valhalla routes between random
// points and send their position every few seconds. The fleet doubles as
// the project's load generator.
package simulator

import (
	"math"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
)

// Path is a route prepared for "where am I after driving d metres?".
type Path struct {
	points []geo.LatLng
	cum    []float64 // cum[i] = metres from the start to points[i]
}

// NewPath prepares a path. It needs at least two points.
func NewPath(points []geo.LatLng) Path {
	cum := make([]float64, len(points))
	for i := 1; i < len(points); i++ {
		cum[i] = cum[i-1] + geo.DistanceMeters(points[i-1], points[i])
	}
	return Path{points: points, cum: cum}
}

// Length is the path length in metres.
func (p Path) Length() float64 {
	if len(p.cum) == 0 {
		return 0
	}
	return p.cum[len(p.cum)-1]
}

// End is the last point.
func (p Path) End() geo.LatLng { return p.points[len(p.points)-1] }

// At returns the position after travelling d metres from the start, and
// the heading there (degrees clockwise from north). d is clamped to the path.
func (p Path) At(d float64) (geo.LatLng, float64) {
	if d <= 0 {
		return p.points[0], heading(p.points[0], p.points[1])
	}
	if d >= p.Length() {
		n := len(p.points)
		return p.points[n-1], heading(p.points[n-2], p.points[n-1])
	}
	// Binary search for the segment containing d.
	lo, hi := 0, len(p.cum)-1
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if p.cum[mid] <= d {
			lo = mid
		} else {
			hi = mid
		}
	}
	a, b := p.points[lo], p.points[hi]
	seg := p.cum[hi] - p.cum[lo]
	f := 0.0
	if seg > 0 {
		f = (d - p.cum[lo]) / seg
	}
	pos := geo.LatLng{Lat: a.Lat + (b.Lat-a.Lat)*f, Lng: a.Lng + (b.Lng-a.Lng)*f}
	return pos, heading(a, b)
}

// heading is the compass bearing from a to b, 0–360°.
func heading(a, b geo.LatLng) float64 {
	lat1, lat2 := a.Lat*math.Pi/180, b.Lat*math.Pi/180
	dLng := (b.Lng - a.Lng) * math.Pi / 180
	y := math.Sin(dLng) * math.Cos(lat2)
	x := math.Cos(lat1)*math.Sin(lat2) - math.Sin(lat1)*math.Cos(lat2)*math.Cos(dLng)
	deg := math.Atan2(y, x) * 180 / math.Pi
	return math.Mod(deg+360, 360)
}
