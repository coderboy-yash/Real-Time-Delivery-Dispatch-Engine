package simulator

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

// Credential is how one simulated rider logs in: its agent ID and token.
// An empty Token means "connect anonymously by ID" (local tests only).
type Credential struct {
	ID    string
	Token string
}

// AgentSource provides the agents a fleet drives as.
type AgentSource interface {
	// Provision returns credentials for agents from..from+n-1 of the fleet,
	// creating them if needed.
	Provision(ctx context.Context, from, n int) ([]Credential, error)
}

// maxBulk is the Agents API's per-call limit.
const maxBulk = 500

// AgentsClient provisions agents through the public Agents API, exactly as a
// platform importing its rider list would (POST /v1/agents/bulk). Agents are
// matched by externalId "sim-00042", so restarting the simulator reuses them.
type AgentsClient struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

// NewAgentsClient returns a client for the API at baseURL acting as the app
// whose secret key is apiKey.
func NewAgentsClient(baseURL, apiKey string) *AgentsClient {
	return &AgentsClient{baseURL: strings.TrimRight(baseURL, "/"), apiKey: apiKey, http: &http.Client{Timeout: 15 * time.Second}}
}

// Provision implements AgentSource.
func (c *AgentsClient) Provision(ctx context.Context, from, n int) ([]Credential, error) {
	out := make([]Credential, 0, n)
	for start := from; start < from+n; start += maxBulk {
		size := min(maxBulk, from+n-start)
		list := make([]map[string]string, size)
		for i := range list {
			idx := start + i
			list[i] = map[string]string{
				"externalId": fmt.Sprintf("sim-%05d", idx),
				"name":       simName(idx),
				"vehicle":    simVehicle(idx),
			}
		}
		var resp struct {
			Agents []struct {
				ID    string `json:"id"`
				Token string `json:"token"`
			} `json:"agents"`
		}
		if err := c.post(ctx, "/v1/agents/bulk", map[string]any{"agents": list}, &resp); err != nil {
			return nil, err
		}
		if len(resp.Agents) != size {
			return nil, fmt.Errorf("agents API returned %d agents, want %d", len(resp.Agents), size)
		}
		for _, a := range resp.Agents {
			out = append(out, Credential{ID: a.ID, Token: a.Token})
		}
	}
	return out, nil
}

// App identifies the app a secret key belongs to.
func (c *AgentsClient) App(ctx context.Context) (id, name string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/app", nil)
	if err != nil {
		return "", "", err
	}
	var resp struct {
		App struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"app"`
	}
	if err := c.do(req, &resp); err != nil {
		return "", "", err
	}
	return resp.App.ID, resp.App.Name, nil
}

func (c *AgentsClient) post(ctx context.Context, path string, body, out any) error {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req, out)
}

func (c *AgentsClient) do(req *http.Request, out any) error {
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return &APIError{Status: resp.StatusCode, Message: string(bytes.TrimSpace(msg))}
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// APIError is a non-2xx answer from the platform API.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("API status %d: %s", e.Status, e.Message) }

// anonymous gives riders plain IDs and no tokens (gateway ALLOW_ANONYMOUS).
type anonymous struct{}

func (anonymous) Provision(_ context.Context, from, n int) ([]Credential, error) {
	out := make([]Credential, n)
	for i := range out {
		out[i] = Credential{ID: riderID(from + i)}
	}
	return out, nil
}

var (
	firstNames = []string{"Arjun", "Priya", "Ravi", "Asha", "Imran", "Kavya", "Suresh", "Meena", "Vikram", "Nisha",
		"Manoj", "Divya", "Farhan", "Lakshmi", "Rahul", "Sneha", "Kiran", "Pooja", "Naveen", "Ayesha"}
	initials = "ABCDGKMNPRSTV"
)

func simName(i int) string {
	return fmt.Sprintf("%s %c.", firstNames[i%len(firstNames)], initials[(i/len(firstNames))%len(initials)])
}

func simVehicle(i int) string {
	switch i % 10 {
	case 0:
		return "bicycle"
	case 1, 2, 3:
		return "scooter"
	default:
		return "bike"
	}
}
