package diff

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/Max252t/SpecStore/internal/domain"
	"github.com/Max252t/SpecStore/internal/openapi"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestCompare(t *testing.T) {
	const op = "/paths/~1pets/get"
	const body = op + "/requestBody/content/application~1json/schema"
	const reply = op + "/responses/200/content/application~1json/schema"
	const query = op + "/parameters/query/limit"
	str := openapi3.NewStringSchema()
	integer := openapi3.NewIntegerSchema()
	empty := openapi3.NewObjectSchema()
	name := object("name", str, false)
	nameRequired := object("name", str, true)
	get := &openapi3.Operation{}
	requiredQuery := openapi3.NewQueryParameter("limit").WithSchema(integer)
	requiredQuery.Required = true
	optionalQuery := openapi3.NewQueryParameter("limit").WithSchema(integer)
	deprecatedQuery := openapi3.NewQueryParameter("limit").WithSchema(integer)
	deprecatedQuery.Deprecated = true

	tests := []struct {
		name        string
		from, to    *openapi3.T
		kind        string
		class       domain.Classification
		location    string
		beforeAfter [2]string
	}{
		{name: "path removed", from: document(get, nil), to: document(nil, nil), kind: "path_removed", class: domain.Breaking, location: "/paths/~1pets"},
		{name: "path added", from: document(nil, nil), to: document(get, nil), kind: "path_added", class: domain.NonBreaking, location: "/paths/~1pets"},
		{name: "method removed", from: document(get, get), to: document(nil, get), kind: "method_removed", class: domain.Breaking, location: op},
		{name: "method added", from: document(nil, get), to: document(get, get), kind: "method_added", class: domain.NonBreaking, location: op},
		{name: "method deprecated", from: document(get, nil), to: document(&openapi3.Operation{Deprecated: true}, nil), kind: "method_deprecated", class: domain.Deprecated, location: op, beforeAfter: [2]string{"false", "true"}},
		{name: "method restored", from: document(&openapi3.Operation{Deprecated: true}, nil), to: document(get, nil), kind: "method_undeprecated", class: domain.NonBreaking, location: op, beforeAfter: [2]string{"true", "false"}},
		{name: "required parameter added", from: document(get, nil), to: document(parameter(requiredQuery), nil), kind: "parameter_added", class: domain.Breaking, location: query},
		{name: "optional parameter added", from: document(get, nil), to: document(parameter(optionalQuery), nil), kind: "parameter_added", class: domain.NonBreaking, location: query},
		{name: "parameter removed", from: document(parameter(optionalQuery), nil), to: document(get, nil), kind: "parameter_removed", class: domain.Breaking, location: query},
		{name: "parameter required changed", from: document(parameter(optionalQuery), nil), to: document(parameter(requiredQuery), nil), kind: "parameter_required_changed", class: domain.Breaking, location: query, beforeAfter: [2]string{"false", "true"}},
		{name: "parameter deprecated", from: document(parameter(optionalQuery), nil), to: document(parameter(deprecatedQuery), nil), kind: "parameter_deprecated", class: domain.Deprecated, location: query, beforeAfter: [2]string{"false", "true"}},
		{name: "request field added", from: document(withBody(empty, false), nil), to: document(withBody(nameRequired, false), nil), kind: "field_added", class: domain.Breaking, location: body + "/properties/name"},
		{name: "request field required changed", from: document(withBody(name, false), nil), to: document(withBody(nameRequired, false), nil), kind: "field_required_changed", class: domain.Breaking, location: body + "/properties/name", beforeAfter: [2]string{"false", "true"}},
		{name: "request field made optional", from: document(withBody(nameRequired, false), nil), to: document(withBody(name, false), nil), kind: "field_required_changed", class: domain.NonBreaking, location: body + "/properties/name", beforeAfter: [2]string{"true", "false"}},
		{name: "required request body added", from: document(get, nil), to: document(withBody(name, true), nil), kind: "request_body_added", class: domain.Breaking, location: op + "/requestBody"},
		{name: "request body removed", from: document(withBody(name, false), nil), to: document(get, nil), kind: "request_body_removed", class: domain.Breaking, location: op + "/requestBody"},
		{name: "response field removed", from: document(withResponse(name), nil), to: document(withResponse(empty), nil), kind: "field_removed", class: domain.Breaking, location: reply + "/properties/name"},
		{name: "required response field added", from: document(withResponse(empty), nil), to: document(withResponse(nameRequired), nil), kind: "field_added", class: domain.NonBreaking, location: reply + "/properties/name"},
		{name: "response field made optional", from: document(withResponse(nameRequired), nil), to: document(withResponse(name), nil), kind: "field_required_changed", class: domain.Breaking, location: reply + "/properties/name", beforeAfter: [2]string{"true", "false"}},
		{name: "field type changed", from: document(withResponse(name), nil), to: document(withResponse(object("name", integer, false)), nil), kind: "type_changed", class: domain.Breaking, location: reply + "/properties/name", beforeAfter: [2]string{"string", "integer"}},
		{name: "array item field type changed", from: document(withResponse(array(name)), nil), to: document(withResponse(array(object("name", integer, false))), nil), kind: "type_changed", class: domain.Breaking, location: reply + "/items/properties/name", beforeAfter: [2]string{"string", "integer"}},
		{name: "response removed", from: document(withResponse(name), nil), to: document(get, nil), kind: "response_removed", class: domain.Breaking, location: op + "/responses/200"},
		{name: "response added", from: document(get, nil), to: document(withResponse(name), nil), kind: "response_added", class: domain.NonBreaking, location: op + "/responses/200"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Compare(t.Context(), tt.from, tt.to)
			if err != nil {
				t.Fatal(err)
			}
			want := []domain.Change{{Kind: tt.kind, Classification: tt.class,
				Location: tt.location, Before: tt.beforeAfter[0], After: tt.beforeAfter[1]}}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestInheritedParameterOverride(t *testing.T) {
	optional := openapi3.NewQueryParameter("limit").WithSchema(openapi3.NewIntegerSchema())
	required := openapi3.NewQueryParameter("limit").WithSchema(openapi3.NewIntegerSchema())
	required.Required = true

	from, to := document(parameter(optional), nil), document(parameter(optional), nil)
	from.Paths.Value("/pets").Parameters = openapi3.Parameters{{Value: optional}}
	to.Paths.Value("/pets").Parameters = openapi3.Parameters{{Value: required}}
	changes, err := Compare(t.Context(), from, to)
	if err != nil || len(changes) != 0 {
		t.Fatalf("the method overrides its path default, got %+v, %v", changes, err)
	}
}

func TestReferencedAndRecursiveSchemas(t *testing.T) {
	const raw = `{
		"openapi":"3.0.3","info":{"title":"Pets","version":"1"},
		"paths":{"/pets":{"get":{"responses":{"200":{"description":"OK","content":{
			"application/json":{"schema":{"$ref":"#/components/schemas/Pet"}}
		}}}}}},
		"components":{"schemas":{
			"Pet":{"type":"object","allOf":[{"$ref":"#/components/schemas/Base"}],
				"properties":{"parent":{"$ref":"#/components/schemas/Pet"}}},
			"Base":{"type":"object","properties":{"name":{"type":"%s"}}}
		}}
	}`
	from, err := openapi.Load(t.Context(), []byte(fmt.Sprintf(raw, "string")))
	if err != nil {
		t.Fatal(err)
	}
	to, err := openapi.Load(t.Context(), []byte(fmt.Sprintf(raw, "integer")))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Compare(t.Context(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Location != "/paths/~1pets/get/responses/200/content/application~1json/schema/properties/name" ||
		got[1].Location != "/components/schemas/Base/properties/name" {
		t.Fatalf("unexpected referenced-schema changes: %+v", got)
	}
	for _, change := range got {
		if change.Kind != "type_changed" || change.Classification != domain.Breaking {
			t.Fatalf("unexpected change: %+v", change)
		}
	}
}

func TestUsageVisibility(t *testing.T) {
	readonly := openapi3.NewStringSchema()
	readonly.ReadOnly = true
	writeonly := openapi3.NewStringSchema()
	writeonly.WriteOnly = true
	before := document(withBody(openapi3.NewObjectSchema(), false), withResponse(object("token", writeonly, true)))
	after := document(withBody(object("id", readonly, true), false), withResponse(openapi3.NewObjectSchema()))
	changes, err := Compare(t.Context(), before, after)
	if err != nil || len(changes) != 0 {
		t.Fatalf("changes to fields invisible in this direction: %+v, %v", changes, err)
	}
}

func TestStableOrdering(t *testing.T) {
	from, to := document(nil, nil), document(&openapi3.Operation{}, &openapi3.Operation{})
	to.Paths.Set("/animals", &openapi3.PathItem{Get: &openapi3.Operation{}})
	want := []domain.Change{
		{Kind: "path_added", Classification: domain.NonBreaking, Location: "/paths/~1animals"},
		{Kind: "path_added", Classification: domain.NonBreaking, Location: "/paths/~1pets"},
	}
	for range 10 {
		got, err := Compare(t.Context(), from, to)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("expected stable order, got %+v, %v", got, err)
		}
	}
}

func TestCompareLimits(t *testing.T) {
	from, to := document(nil, nil), document(nil, nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Compare(ctx, from, to); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context cancellation, got %v", err)
	}

	for i := range maxChanges + 1 {
		to.Paths.Set(fmt.Sprintf("/pets/%d", i), &openapi3.PathItem{})
	}
	if changes, err := Compare(t.Context(), from, to); !errors.Is(err, domain.ErrDiffTooComplex) || changes != nil {
		t.Fatalf("expected an explicit limit error without a partial result, got %d changes, %v", len(changes), err)
	}
}

func document(get, post *openapi3.Operation) *openapi3.T {
	paths := openapi3.NewPaths()
	if get != nil || post != nil {
		paths.Set("/pets", &openapi3.PathItem{Get: get, Post: post})
	}
	return &openapi3.T{Paths: paths}
}

func parameter(p *openapi3.Parameter) *openapi3.Operation {
	return &openapi3.Operation{Parameters: openapi3.Parameters{{Value: p}}}
}

func withBody(schema *openapi3.Schema, required bool) *openapi3.Operation {
	return &openapi3.Operation{RequestBody: &openapi3.RequestBodyRef{Value: &openapi3.RequestBody{
		Required: required, Content: openapi3.NewContentWithJSONSchema(schema),
	}}}
}

func withResponse(schema *openapi3.Schema) *openapi3.Operation {
	responses := openapi3.NewResponses()
	responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Content: openapi3.NewContentWithJSONSchema(schema)}})
	return &openapi3.Operation{Responses: responses}
}

func object(name string, property *openapi3.Schema, required bool) *openapi3.Schema {
	schema := openapi3.NewObjectSchema().WithProperty(name, property)
	if required {
		schema.Required = []string{name}
	}
	return schema
}

func array(item *openapi3.Schema) *openapi3.Schema {
	schema := openapi3.NewArraySchema()
	schema.Items = &openapi3.SchemaRef{Value: item}
	return schema
}
