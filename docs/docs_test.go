package docs

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"

	"gopkg.in/yaml.v3"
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
		"/api/sessions/{id}/cache-rule",
		"/api/cache-rule",
		"/api/events",
		"/api/turns/{id}/diff",
		"/api/turns/{id}/prompt-diff",
		"/api/turns/{id}/optimized-diff",
		"/api/turns/{id}/optimizer-preview",
		"/api/turns/{id}/repair-plan",
	}
	for _, path := range requiredPaths {
		if _, ok := spec.Paths[path]; !ok {
			t.Errorf("swagger.json is missing path %s", path)
		}
	}
	if len(spec.Definitions) == 0 {
		t.Fatal("swagger.json has no definitions")
	}
	for _, name := range []string{"cacherule.Rule", "reverse.Inference", "repair.Plan", "repair.Action"} {
		if _, ok := spec.Definitions[name]; !ok {
			t.Errorf("swagger.json is missing definition %s", name)
		}
	}
}

// TestSwaggerRefsResolve checks every $ref points at a definition that exists,
// so a renamed struct cannot leave the published spec dangling.
func TestSwaggerRefsResolve(t *testing.T) {
	var raw struct {
		Definitions map[string]json.RawMessage `json:"definitions"`
	}
	if err := json.Unmarshal(SwaggerJSON, &raw); err != nil {
		t.Fatalf("swagger.json is not valid JSON: %v", err)
	}
	ref := regexp.MustCompile(`"\$ref"\s*:\s*"#/definitions/([^"]+)"`)
	for _, match := range ref.FindAllStringSubmatch(string(SwaggerJSON), -1) {
		if _, ok := raw.Definitions[match[1]]; !ok {
			t.Errorf("dangling $ref to definition %s", match[1])
		}
	}
}

// TestSwaggerYAMLMirrorsJSON keeps the human-readable copy honest: swagger.json
// is the source served at runtime, swagger.yaml is what people read, and a path
// added to one must exist in the other.
func TestSwaggerYAMLMirrorsJSON(t *testing.T) {
	data, err := os.ReadFile("swagger.yaml")
	if err != nil {
		t.Fatalf("read swagger.yaml: %v", err)
	}
	var spec struct {
		Paths       map[string]interface{} `yaml:"paths"`
		Definitions map[string]interface{} `yaml:"definitions"`
	}
	if err := yaml.Unmarshal(data, &spec); err != nil {
		t.Fatalf("swagger.yaml is not valid YAML: %v", err)
	}
	var fromJSON struct {
		Paths       map[string]json.RawMessage `json:"paths"`
		Definitions map[string]json.RawMessage `json:"definitions"`
	}
	if err := json.Unmarshal(SwaggerJSON, &fromJSON); err != nil {
		t.Fatalf("swagger.json is not valid JSON: %v", err)
	}
	for path := range fromJSON.Paths {
		if _, ok := spec.Paths[path]; !ok {
			t.Errorf("swagger.yaml is missing path %s", path)
		}
	}
	for path := range spec.Paths {
		if _, ok := fromJSON.Paths[path]; !ok {
			t.Errorf("swagger.yaml documents path %s that the server does not publish", path)
		}
	}
	for name := range fromJSON.Definitions {
		if _, ok := spec.Definitions[name]; !ok {
			t.Errorf("swagger.yaml is missing definition %s", name)
		}
	}
}
