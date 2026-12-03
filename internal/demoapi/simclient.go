package demoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// SimClient talks to the simulator's control API.
type SimClient struct {
	baseURL string
	http    *http.Client
}

// NewSimClient returns a client for the simulator at baseURL
// (e.g. http://127.0.0.1:8091).
func NewSimClient(baseURL string) *SimClient {
	return &SimClient{baseURL: strings.TrimRight(baseURL, "/"), http: &http.Client{Timeout: 2 * time.Second}}
}

// Status returns the fleet status, or an error if the simulator isn't running.
func (c *SimClient) Status(ctx context.Context) (*SimStatus, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/status", nil)
	if err != nil {
		return nil, err
	}
	return c.do(req)
}

// SetRiders sets the target number of riders (and optionally a new seed).
func (c *SimClient) SetRiders(ctx context.Context, count int, seed uint64) (*SimStatus, error) {
	body, _ := json.Marshal(map[string]any{"count": count, "seed": seed})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/riders", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req)
}

// SetJobsPerMinute sets the simulator's automatic job creation rate.
func (c *SimClient) SetJobsPerMinute(ctx context.Context, perMinute int) (*SimStatus, error) {
	body, _ := json.Marshal(map[string]any{"perMinute": perMinute})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/jobs-rate", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req)
}

// Fleet forwards a Partner Console fleet request (GET or POST /fleet) with
// the app's own key, returning the simulator's status code and body as-is.
func (c *SimClient) Fleet(ctx context.Context, method, authorization string, body io.Reader) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+"/fleet", body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", authorization)
	req.Header.Set("Content-Type", "application/json")
	client := *c.http
	client.Timeout = 20 * time.Second // provisioning agents is an API call
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("simulator: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, out, err
}

func (c *SimClient) do(req *http.Request) (*SimStatus, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("simulator: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return nil, fmt.Errorf("simulator: status %d: %s", resp.StatusCode, bytes.TrimSpace(msg))
	}
	var st SimStatus
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return nil, fmt.Errorf("simulator: decode: %w", err)
	}
	return &st, nil
}
