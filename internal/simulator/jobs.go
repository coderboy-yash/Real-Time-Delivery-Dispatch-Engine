package simulator

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
)

// JobCreator creates jobs through the public Jobs API.
type JobCreator interface {
	CreateJob(ctx context.Context, pickup, drop geo.LatLng) error
}

// JobsClient calls the Jobs API (POST /v1/jobs) like a platform backend would.
type JobsClient struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

// NewJobsClient returns a client for the Jobs API at baseURL, calling it as
// the app whose secret key is apiKey.
func NewJobsClient(baseURL, apiKey string) *JobsClient {
	return &JobsClient{baseURL: strings.TrimRight(baseURL, "/"), apiKey: apiKey, http: &http.Client{Timeout: 5 * time.Second}}
}

// CreateJob creates one job, marked as coming from the simulator.
func (c *JobsClient) CreateJob(ctx context.Context, pickup, drop geo.LatLng) error {
	return c.createJob(ctx, map[string]any{
		"pickup": map[string]float64{"lat": pickup.Lat, "lng": pickup.Lng},
		"drop":   map[string]float64{"lat": drop.Lat, "lng": drop.Lng},
		"source": "simulator",
	})
}

// CreateJobAtSite creates a job picking up at one of the app's sites.
func (c *JobsClient) CreateJobAtSite(ctx context.Context, siteID string, drop geo.LatLng) error {
	return c.createJob(ctx, map[string]any{
		"siteId": siteID,
		"drop":   map[string]float64{"lat": drop.Lat, "lng": drop.Lng},
		"source": "simulator",
	})
}

// Site is a pickup site, as the simulator needs it.
type Site struct {
	ID       string
	Location geo.LatLng
}

// Sites lists the app's active sites.
func (c *JobsClient) Sites(ctx context.Context) ([]Site, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/sites", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sites API: status %d", resp.StatusCode)
	}
	var body struct {
		Sites []struct {
			ID       string             `json:"id"`
			Location map[string]float64 `json:"location"`
		} `json:"sites"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	out := make([]Site, len(body.Sites))
	for i, s := range body.Sites {
		out[i] = Site{ID: s.ID, Location: geo.LatLng{Lat: s.Location["lat"], Lng: s.Location["lng"]}}
	}
	return out, nil
}

func (c *JobsClient) createJob(ctx context.Context, payload map[string]any) error {
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/jobs", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("jobs API: status %d: %s", resp.StatusCode, bytes.TrimSpace(msg))
	}
	return nil
}

// MaxJobsPerMinute caps automatic job creation.
const MaxJobsPerMinute = 60

// SetJobsPerMinute sets the automatic job creation rate (0 = off).
func (f *Fleet) SetJobsPerMinute(n int) {
	f.jobsPerMin.Store(int64(max(0, min(n, MaxJobsPerMinute))))
}

// siteJobs is a JobCreator that also knows the app's sites.
type siteJobs interface {
	Sites(ctx context.Context) ([]Site, error)
	CreateJobAtSite(ctx context.Context, siteID string, drop geo.LatLng) error
}

// RunJobs creates jobs at the configured rate until ctx is cancelled. If the
// app has sites (restaurants, stores), orders come from them; otherwise
// pickups are random points in the busy part of the city. Drops are
// 1.5–6 km away — typical food-delivery distances.
func (f *Fleet) RunJobs(ctx context.Context) error {
	if f.jobs == nil {
		return nil
	}
	rng := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 7))
	withSites, _ := f.jobs.(siteJobs)
	var sites []Site
	var sitesAt time.Time
	for {
		wait := time.Second
		if rate := f.jobsPerMin.Load(); rate > 0 {
			// Random gaps around the average (a Poisson-like arrival pattern).
			mean := time.Minute / time.Duration(rate)
			wait = time.Duration(rng.ExpFloat64() * float64(mean))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		if f.jobsPerMin.Load() == 0 {
			continue
		}
		if withSites != nil && time.Since(sitesAt) > 30*time.Second {
			if list, err := withSites.Sites(ctx); err == nil {
				sites, sitesAt = list, time.Now()
			}
		}
		var err error
		if len(sites) > 0 {
			site := sites[rng.IntN(len(sites))]
			err = withSites.CreateJobAtSite(ctx, site.ID, randomPointNear(rng, site.Location, 1_500, 6_000, f.cfg.area))
		} else {
			pickup := randomPoint(rng, f.cfg.area)
			err = f.jobs.CreateJob(ctx, pickup, randomPointNear(rng, pickup, 1_500, 6_000, f.cfg.area))
		}
		if err != nil {
			if ctx.Err() == nil {
				f.log.Warn("could not create job", "error", err)
			}
			continue
		}
		f.jobsCreated.Add(1)
	}
}
