// Package geo holds the project's geography: the service area, how the city
// is split into regions, and distance helpers.
//
// Regions are H3 hexagons at resolution 6 (~36 km² each, ~60 across
// Greater Bengaluru). See docs/decisions/0004.
package geo

import (
	"fmt"
	"math"

	"github.com/uber/h3-go/v4"
)

// RegionResolution is the H3 resolution used for regions.
const RegionResolution = 6

// LatLng is a WGS84 point in degrees.
type LatLng struct {
	Lat float64
	Lng float64
}

// BBox is a latitude/longitude rectangle.
type BBox struct {
	MinLat, MinLng, MaxLat, MaxLng float64
}

// Bengaluru is the service area. Must match scripts/area.env and the UI.
var Bengaluru = BBox{MinLat: 12.80, MinLng: 77.40, MaxLat: 13.20, MaxLng: 77.85}

// Contains reports whether p lies inside the box (edges included).
func (b BBox) Contains(p LatLng) bool {
	return p.Lat >= b.MinLat && p.Lat <= b.MaxLat && p.Lng >= b.MinLng && p.Lng <= b.MaxLng
}

// Center returns the middle of the box.
func (b BBox) Center() LatLng {
	return LatLng{Lat: (b.MinLat + b.MaxLat) / 2, Lng: (b.MinLng + b.MaxLng) / 2}
}

// RegionID identifies a region: the H3 cell index as a hex string,
// e.g. "8661892a7ffffff". Used as a Valkey key part and Kafka key.
type RegionID string

// RegionOf returns the region containing p.
func RegionOf(p LatLng) (RegionID, error) {
	cell, err := h3.LatLngToCell(h3.NewLatLng(p.Lat, p.Lng), RegionResolution)
	if err != nil {
		return "", fmt.Errorf("geo: region of %v: %w", p, err)
	}
	return RegionID(cell.String()), nil
}

// Neighbors returns the region and the ring of regions around it (7 in
// total). A rider search near a region's edge must look at its neighbours.
func Neighbors(r RegionID) ([]RegionID, error) {
	cell := h3.CellFromString(string(r))
	if !cell.IsValid() {
		return nil, fmt.Errorf("geo: invalid region %q", r)
	}
	disk, err := cell.GridDisk(1)
	if err != nil {
		return nil, fmt.Errorf("geo: neighbors of %q: %w", r, err)
	}
	out := make([]RegionID, len(disk))
	for i, c := range disk {
		out[i] = RegionID(c.String())
	}
	return out, nil
}

// RegionsIn returns every region whose centre lies inside the box.
func RegionsIn(b BBox) ([]RegionID, error) {
	poly := h3.GeoPolygon{GeoLoop: h3.GeoLoop{
		h3.NewLatLng(b.MinLat, b.MinLng),
		h3.NewLatLng(b.MinLat, b.MaxLng),
		h3.NewLatLng(b.MaxLat, b.MaxLng),
		h3.NewLatLng(b.MaxLat, b.MinLng),
	}}
	cells, err := h3.PolygonToCells(poly, RegionResolution)
	if err != nil {
		return nil, fmt.Errorf("geo: regions in %v: %w", b, err)
	}
	out := make([]RegionID, len(cells))
	for i, c := range cells {
		out[i] = RegionID(c.String())
	}
	return out, nil
}

// RegionBoundary returns the corners of a region's hexagon, for drawing.
func RegionBoundary(r RegionID) ([]LatLng, error) {
	cell := h3.CellFromString(string(r))
	if !cell.IsValid() {
		return nil, fmt.Errorf("geo: invalid region %q", r)
	}
	boundary, err := cell.Boundary()
	if err != nil {
		return nil, fmt.Errorf("geo: boundary of %q: %w", r, err)
	}
	out := make([]LatLng, len(boundary))
	for i, v := range boundary {
		out[i] = LatLng{Lat: v.Lat, Lng: v.Lng}
	}
	return out, nil
}

const earthRadiusMeters = 6_371_000

// DistanceMeters is the straight-line ("as the crow flies") distance between
// two points, using the haversine formula.
func DistanceMeters(a, b LatLng) float64 {
	lat1, lat2 := radians(a.Lat), radians(b.Lat)
	dLat := lat2 - lat1
	dLng := radians(b.Lng - a.Lng)
	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * earthRadiusMeters * math.Asin(math.Sqrt(h))
}

func radians(deg float64) float64 { return deg * math.Pi / 180 }
