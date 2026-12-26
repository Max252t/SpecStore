package openapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		name, doc, detail string
	}{
		{"JSON", `{"openapi":"3.0.3","info":{"title":"Example","version":"1"},"paths":{}}`, ""},
		{"YAML", "openapi: 3.0.3\ninfo: {title: Example, version: '1'}\npaths: {}\n", ""},
		{"malformed", "openapi: [\n", "yaml error"},
		{"unsupported version", `{"openapi":"3.1.0","info":{"title":"Example","version":"1"},"paths":{}}`, "only OpenAPI 3.0.x"},
		{"missing info", `{"openapi":"3.0.3","paths":{}}`, "info"},
		{"missing path parameter", `{"openapi":"3.0.3","info":{"title":"Example","version":"1"},"paths":{"/items/{id}":{"get":{"responses":{"200":{"description":"OK"}}}}}}`, "id"},
		{"remote reference", `{"openapi":"3.0.3","info":{"title":"Example","version":"1"},"paths":{"/items":{"$ref":"https://example.invalid/path.yaml"}}}`, "external references"},
		{"relative reference", `{"openapi":"3.0.3","info":{"title":"Example","version":"1"},"paths":{"/items":{"$ref":"path.yaml#/item"}}}`, "external references"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			normalized, details, err := Normalize(t.Context(), []byte(tt.doc))
			if err != nil {
				t.Fatal(err)
			}
			if tt.detail == "" {
				if len(details) != 0 || !json.Valid(normalized) {
					t.Fatalf("got invalid result: %q, %v", normalized, details)
				}
				return
			}
			if len(normalized) != 0 || len(details) == 0 || !strings.Contains(strings.Join(details, " "), tt.detail) {
				t.Fatalf("got %q and %v, want validation error containing %q", normalized, details, tt.detail)
			}
		})
	}
}

func TestNormalizeReportsIndependentErrors(t *testing.T) {
	raw := []byte(`{"openapi":"3.0.3"}`)
	_, details, err := Normalize(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(details) != 2 || !strings.Contains(details[0], "info") || !strings.Contains(details[1], "paths") {
		t.Fatalf("want independent errors for info and paths, got %v", details)
	}
}
