package docs

import (
	"encoding/json"
	"testing"
)

func TestSwaggerJSONValid(t *testing.T) {
	var spec struct {
		Swagger     string                     `json:"swagger"`
		Paths       map[string]json.RawMessage `json:"paths"`
		Definitions map[string]json.RawMessage `json:"definitions"`
	}
	if err := json.Unmarshal(SwaggerJSON, &spec); err != nil {
		t.Fatalf("swagger.json is not valid JSON: %v", err)
	}
	if spec.Swagger != "2.0" {
		t.Fatalf("expected OpenAPI 2.0, got %q", spec.Swagger)
	}
	requiredPaths := []string{
		"/api/sessions",
		"/api/sessions/{id}",
		"/api/sessions/{id}/calibration",
		"/api/sessions/{id}/causes",
		"/api/sessions/{id}/cost",
		"/api/events",
		"/api/turns/{id}/diff",
		"/api/turns/{id}/prompt-diff",
		"/api/turns/{id}/optimized-diff",
		"/api/turns/{id}/optimizer-preview",
	}
	for _, path := range requiredPaths {
		if _, ok := spec.Paths[path]; !ok {
			t.Errorf("swagger.json is missing path %s", path)
		}
	}
	if len(spec.Definitions) == 0 {
		t.Fatal("swagger.json has no definitions")
	}
}
