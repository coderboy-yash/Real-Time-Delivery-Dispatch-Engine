// Package valhalla is a small client for our Valhalla routing engine.
//
// Phase 1 needs routes (for the simulator). Phase 2 adds the travel-time
// matrix used by dispatch.
package valhalla

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
)

// Costing models in Valhalla. Delivery riders are on two-wheelers.
const CostingMotorcycle = "motorcycle"

// Client talks to Valhalla over HTTP.
type Client struct {
	baseURL string
	http    *http.Client
}

// New returns a client for baseURL (e.g. http://localhost:8012).
func New(baseURL string, timeout time.Duration) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: timeout},
	}
}

// Route is a road route.
type Route struct {
	Points    []geo.LatLng // the road shape, start to end
	LengthKm  float64
	DurationS float64 // Valhalla's estimated travel time
}

type location struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// Route returns the road route from one point to another.
func (c *Client) Route(ctx context.Context, from, to geo.LatLng, costing string) (Route, error) {
	req := map[string]any{
		"locations":       []location{{from.Lat, from.Lng}, {to.Lat, to.Lng}},
		"costing":         costing,
		"directions_type": "none", // we only need the shape, not turn-by-turn text
	}
	var resp struct {
		Trip struct {
			Legs []struct {
				Shape string `json:"shape"`
			} `json:"legs"`
			Summary struct {
				Length float64 `json:"length"` // km
				Time   float64 `json:"time"`   // seconds
			} `json:"summary"`
		} `json:"trip"`
	}
	if err := c.post(ctx, "/route", req, &resp); err != nil {
		return Route{}, err
	}

	var points []geo.LatLng
	for _, leg := range resp.Trip.Legs {
		pts, err := DecodePolyline(leg.Shape, 6)
		if err != nil {
			return Route{}, fmt.Errorf("valhalla: decode shape: %w", err)
		}
		points = append(points, pts...)
	}
	if len(points) < 2 {
		return Route{}, fmt.Errorf("valhalla: route has %d points", len(points))
	}
	return Route{Points: points, LengthKm: resp.Trip.Summary.Length, DurationS: resp.Trip.Summary.Time}, nil
}

func (c *Client) post(ctx context.Context, path string, body, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("valhalla: encode request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("valhalla: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("valhalla %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("valhalla %s: status %d: %s", path, resp.StatusCode, bytes.TrimSpace(msg))
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("valhalla %s: decode response: %w", path, err)
	}
	return nil
}

// DecodePolyline decodes an encoded polyline (Google's format). Valhalla
// uses precision 6 (coordinates × 1e6); Google Maps uses 5.
//
// Each coordinate is stored as the difference from the previous one, as a
// variable-length run of 5-bit chunks — that is what makes it compact.
func DecodePolyline(s string, precision int) ([]geo.LatLng, error) {
	factor := 1.0
	for i := 0; i < precision; i++ {
		factor *= 10
	}

	var points []geo.LatLng
	var lat, lng int64
	for i := 0; i < len(s); {
		dLat, next, err := decodeValue(s, i)
		if err != nil {
			return nil, err
		}
		dLng, next, err := decodeValue(s, next)
		if err != nil {
			return nil, err
		}
		i = next
		lat += dLat
		lng += dLng
		points = append(points, geo.LatLng{Lat: float64(lat) / factor, Lng: float64(lng) / factor})
	}
	return points, nil
}

func decodeValue(s string, i int) (int64, int, error) {
	var result int64
	var shift uint
	for {
		if i >= len(s) {
			return 0, i, fmt.Errorf("polyline: truncated at %d", i)
		}
		b := int64(s[i]) - 63
		i++
		result |= (b & 0x1f) << shift
		shift += 5
		if b < 0x20 {
			break
		}
	}
	if result&1 != 0 {
		return ^(result >> 1), i, nil
	}
	return result >> 1, i, nil
}
