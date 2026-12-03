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
	Shape     string       // the road shape as Valhalla's encoded polyline (precision 6)
	Points    []geo.LatLng // the same shape, decoded, start to end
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
	shape := ""
	if len(resp.Trip.Legs) == 1 {
		shape = resp.Trip.Legs[0].Shape
	}
	return Route{Shape: shape, Points: points, LengthKm: resp.Trip.Summary.Length, DurationS: resp.Trip.Summary.Time}, nil
}

// Unreachable marks a matrix cell with no road route.
const Unreachable = -1

// MaxMatrixPairs is Valhalla's limit on sources x targets per request
// (service_limits.<costing>.max_matrix_location_pairs).
const MaxMatrixPairs = 2500

// Matrix returns road travel times in seconds from every source to every
// target: result[i][j] = sources[i] -> targets[j], or Unreachable. One call
// answers "how long would each of these riders take to reach each pickup?".
// Large requests are split by sources to stay under MaxMatrixPairs.
func (c *Client) Matrix(ctx context.Context, sources, targets []geo.LatLng, costing string) ([][]float64, error) {
	if len(targets) == 0 {
		return make([][]float64, len(sources)), nil
	}
	chunk := max(1, MaxMatrixPairs/len(targets))
	if len(sources) <= chunk {
		return c.matrix(ctx, sources, targets, costing)
	}
	out := make([][]float64, 0, len(sources))
	for start := 0; start < len(sources); start += chunk {
		part, err := c.matrix(ctx, sources[start:min(start+chunk, len(sources))], targets, costing)
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
	}
	return out, nil
}

func (c *Client) matrix(ctx context.Context, sources, targets []geo.LatLng, costing string) ([][]float64, error) {
	toLocs := func(ps []geo.LatLng) []location {
		out := make([]location, len(ps))
		for i, p := range ps {
			out[i] = location{p.Lat, p.Lng}
		}
		return out
	}
	req := map[string]any{"sources": toLocs(sources), "targets": toLocs(targets), "costing": costing}
	var resp struct {
		Cells [][]struct {
			Time *float64 `json:"time"`
		} `json:"sources_to_targets"`
	}
	if err := c.post(ctx, "/sources_to_targets", req, &resp); err != nil {
		return nil, err
	}
	if len(resp.Cells) != len(sources) {
		return nil, fmt.Errorf("valhalla: matrix has %d rows, want %d", len(resp.Cells), len(sources))
	}
	out := make([][]float64, len(sources))
	for i, row := range resp.Cells {
		out[i] = make([]float64, len(row))
		for j, cell := range row {
			if cell.Time == nil {
				out[i][j] = Unreachable
			} else {
				out[i][j] = *cell.Time
			}
		}
	}
	return out, nil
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
