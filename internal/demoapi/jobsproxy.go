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

// JobsProxy forwards console actions to the public Jobs API, exactly as a
// platform backend would call it.
type JobsProxy struct {
	baseURL string
	apiKey  string // the sandbox app's secret key
	http    *http.Client
}

// NewJobsProxy returns a proxy to the Jobs API at baseURL, calling it as the
// app whose secret key is apiKey.
func NewJobsProxy(baseURL, apiKey string) *JobsProxy {
	return &JobsProxy{baseURL: strings.TrimRight(baseURL, "/"), apiKey: apiKey, http: &http.Client{Timeout: 5 * time.Second}}
}

// Do calls the Jobs API and returns its status and body unchanged.
func (p *JobsProxy) Do(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, p.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	resp, err := p.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("jobs API: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, out, err
}

// consoleJob rewrites a create request so the job is tagged as created from
// the console (the UI highlights those).
func consoleJob(body []byte) ([]byte, error) {
	var req struct {
		Pickup json.RawMessage `json:"pickup"`
		Drop   json.RawMessage `json:"drop"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"pickup": req.Pickup, "drop": req.Drop, "source": "console"})
}
