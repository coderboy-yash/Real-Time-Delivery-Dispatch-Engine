package jobsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"github.com/valkey-io/valkey-go"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/apps"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/conditions"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/dispatch"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/valhalla"
)

type noRoute struct{}

func (noRoute) Route(context.Context, geo.LatLng, geo.LatLng, string) (valhalla.Route, error) {
	return valhalla.Route{}, fmt.Errorf("no routing in tests")
}

func newServer(t *testing.T) (*httptest.Server, *apps.Store) {
	t.Helper()
	srv, appStore, _ := newServerWithValkey(t)
	return srv, appStore
}

var testTokenSecret = []byte("jobsapi-test-secret")

func newServerWithValkey(t *testing.T) (*httptest.Server, *apps.Store, valkey.Client) {
	t.Helper()
	if testing.Short() {
		t.Skip("needs Docker; skipped with -short")
	}
	ctx := context.Background()
	ctr, err := testcontainers.Run(ctx, "postgres:17-alpine",
		testcontainers.WithEnv(map[string]string{"POSTGRES_PASSWORD": "test", "POSTGRES_DB": "test"}),
		testcontainers.WithExposedPorts("5432/tcp"),
		testcontainers.WithWaitStrategy(wait.ForLog("database system is ready to accept connections").WithOccurrence(2)))
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatal(err)
	}
	addr, _ := ctr.PortEndpoint(ctx, "5432/tcp", "")
	dsn := fmt.Sprintf("postgres://postgres:test@%s/test?sslmode=disable", addr)
	if err := jobs.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	vkC, err := testcontainers.Run(ctx, "valkey/valkey:8.1-alpine",
		testcontainers.WithExposedPorts("6379/tcp"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("6379/tcp")))
	testcontainers.CleanupContainer(t, vkC)
	if err != nil {
		t.Fatal(err)
	}
	vkAddr, _ := vkC.PortEndpoint(ctx, "6379/tcp", "")
	vk, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{vkAddr}, DisableCache: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vk.Close)

	appStore := apps.NewStore(pool)
	live := agents.NewLive(vk)
	api := New(jobs.NewStore(pool), noRoute{}, slog.New(slog.NewTextHandler(io.Discard, nil)), Options{
		Apps: appStore, AllowSignup: true,
		Agents:      &live,
		AgentSecret: testTokenSecret,
		Locations:   location.NewStore(vk),
		Riders:      dispatch.NewRiders(vk),
		Conditions:  conditions.NewReader(vk),
	})
	srv := httptest.NewServer(api.Handler())
	t.Cleanup(srv.Close)
	return srv, appStore, vk
}

func call(t *testing.T, srv *httptest.Server, method, path, key string, body any, headers ...string) (int, map[string]any) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, srv.URL+path, r)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

var order = map[string]any{
	"pickup": map[string]float64{"lat": 12.9716, "lng": 77.6412},
	"drop":   map[string]float64{"lat": 12.9352, "lng": 77.6245},
}

func register(t *testing.T, srv *httptest.Server, name string) (secret, publishable string) {
	t.Helper()
	code, body := call(t, srv, "POST", "/v1/apps", "", map[string]string{"name": name})
	if code != http.StatusCreated {
		t.Fatalf("register %s: %d %v", name, code, body)
	}
	keys := body["keys"].(map[string]any)
	return keys["secretKey"].(string), keys["publishableKey"].(string)
}

func TestAuthAndIsolation(t *testing.T) {
	srv, store := newServer(t)
	skA, pkA := register(t, srv, "BiteRush")
	skB, _ := register(t, srv, "Another App")

	t.Run("no key, bad key, publishable key are refused", func(t *testing.T) {
		if code, _ := call(t, srv, "POST", "/v1/jobs", "", order); code != http.StatusUnauthorized {
			t.Errorf("no key: %d, want 401", code)
		}
		if code, _ := call(t, srv, "POST", "/v1/jobs", "sk_test_not_a_real_key", order); code != http.StatusUnauthorized {
			t.Errorf("unknown key: %d, want 401", code)
		}
		if code, _ := call(t, srv, "POST", "/v1/jobs", pkA, order); code != http.StatusForbidden {
			t.Errorf("publishable key on a server endpoint: %d, want 403", code)
		}
	})

	var jobA string
	t.Run("an app sees only its own jobs", func(t *testing.T) {
		code, body := call(t, srv, "POST", "/v1/jobs", skA, order)
		if code != http.StatusCreated {
			t.Fatalf("create: %d %v", code, body)
		}
		jobA = body["id"].(string)
		if code, _ := call(t, srv, "GET", "/v1/jobs/"+jobA, skA, nil); code != http.StatusOK {
			t.Errorf("owner reading its job: %d, want 200", code)
		}
		// Another app gets 404, not 403: it can't even learn the job exists.
		if code, _ := call(t, srv, "GET", "/v1/jobs/"+jobA, skB, nil); code != http.StatusNotFound {
			t.Errorf("other app reading the job: %d, want 404", code)
		}
		if code, _ := call(t, srv, "POST", "/v1/jobs/"+jobA+"/cancel", skB, map[string]any{}); code != http.StatusNotFound {
			t.Errorf("other app cancelling the job: %d, want 404", code)
		}
		_, list := call(t, srv, "GET", "/v1/jobs", skB, nil)
		if n := len(list["jobs"].([]any)); n != 0 {
			t.Errorf("other app's job list has %d jobs, want 0", n)
		}
	})

	t.Run("idempotency keys are per app", func(t *testing.T) {
		_, a1 := call(t, srv, "POST", "/v1/jobs", skA, order, "Idempotency-Key", "order-1042")
		codeRetry, a2 := call(t, srv, "POST", "/v1/jobs", skA, order, "Idempotency-Key", "order-1042")
		_, b1 := call(t, srv, "POST", "/v1/jobs", skB, order, "Idempotency-Key", "order-1042")
		if codeRetry != http.StatusOK || a1["id"] != a2["id"] {
			t.Errorf("retry by the same app should return the same job (200), got %d", codeRetry)
		}
		if b1["id"] == a1["id"] {
			t.Error("another app using the same key must get its own job")
		}
		other := map[string]any{"pickup": map[string]float64{"lat": 12.9784, "lng": 77.6408}, "drop": order["drop"]}
		if code, _ := call(t, srv, "POST", "/v1/jobs", skA, other, "Idempotency-Key", "order-1042"); code != http.StatusUnprocessableEntity {
			t.Errorf("same key, different pickup: %d, want 422 (not the other order's job)", code)
		}
	})

	t.Run("revoked key stops working", func(t *testing.T) {
		_, me := call(t, srv, "GET", "/v1/app", skA, nil)
		var pkID string
		for _, k := range me["keys"].([]any) {
			if k.(map[string]any)["kind"] == apps.Publishable {
				pkID = k.(map[string]any)["id"].(string)
			}
		}
		if code, _ := call(t, srv, "POST", "/v1/keys/"+pkID+"/revoke", skA, map[string]any{}); code != http.StatusOK {
			t.Fatalf("revoke: %d", code)
		}
		if _, err := store.Authenticate(context.Background(), pkA); err == nil {
			t.Error("revoked key still authenticates")
		}
	})
}
