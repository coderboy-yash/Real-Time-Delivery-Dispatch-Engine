package jobsapi

import (
	"testing"

	"go.yaml.in/yaml/v3"
)

// The spec must parse, and must document exactly the routes the API serves,
// so the contract published to platforms can't drift from the code.
func TestOpenAPISpecMatchesRoutes(t *testing.T) {
	var spec struct {
		OpenAPI string                    `yaml:"openapi"`
		Paths   map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(OpenAPISpec, &spec); err != nil {
		t.Fatalf("openapi.yaml does not parse: %v", err)
	}
	if spec.OpenAPI != "3.1.0" {
		t.Errorf("openapi version %q", spec.OpenAPI)
	}

	want := map[string][]string{ // path -> methods served in Handler()
		"/v1/apps":                {"post"},
		"/v1/app":                 {"get"},
		"/v1/keys/{id}/revoke":    {"post"},
		"/v1/jobs":                {"post", "get"},
		"/v1/jobs/{id}":           {"get"},
		"/v1/jobs/{id}/cancel":    {"post"},
		"/v1/agents/{id}/token":   {"post"},
		"/v1/agents/tokens":       {"post"},
		"/v1/agents":              {"get"},
		"/v1/agents/{id}":         {"get"},
		"/v1/agents/{id}/block":   {"post"},
		"/v1/agents/{id}/unblock": {"post"},
		"/v1/jobs/{id}/tracking":  {"post"},
		"/v1/quotes":              {"post"},
		"/v1/ops/link":            {"post"},
		"/v1/ops/{token}":         {"get"},
		"/v1/tracking/{token}":    {"get"},
	}
	for path, methods := range want {
		ops, ok := spec.Paths[path]
		if !ok {
			t.Errorf("spec is missing %s", path)
			continue
		}
		for _, m := range methods {
			if _, ok := ops[m]; !ok {
				t.Errorf("spec is missing %s %s", m, path)
			}
		}
	}
	for path := range spec.Paths {
		if _, ok := want[path]; !ok {
			t.Errorf("spec documents %s, which the API does not serve", path)
		}
	}
}
