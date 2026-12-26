package generator

import (
	"context"

	"github.com/getkin/kin-openapi/openapi3"
)

type modelScope uint8

const (
	requestModel modelScope = iota
	responseModel
)

func hiddenProperty(schema *openapi3.Schema, scope modelScope) bool {
	return schema != nil && ((scope == requestModel && schema.ReadOnly) ||
		(scope == responseModel && schema.WriteOnly))
}

// projectedSchemas finds schema nodes whose request and response types differ.
// Propagating through reverse edges also handles recursive component references.
func projectedSchemas(ctx context.Context, schemas openapi3.Schemas) (map[*openapi3.Schema]bool, error) {
	parents := make(map[*openapi3.Schema][]*openapi3.Schema)
	seen := make(map[*openapi3.Schema]bool)
	projected := make(map[*openapi3.Schema]bool)
	var pending, changed []*openapi3.Schema
	for _, ref := range schemas {
		pending = append(pending, schemaValue(ref))
	}
	for len(pending) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		last := len(pending) - 1
		schema := pending[last]
		pending = pending[:last]
		if schema == nil || seen[schema] {
			continue
		}
		seen[schema] = true
		for _, ref := range schema.Properties {
			child := schemaValue(ref)
			if child == nil {
				continue
			}
			if (child.ReadOnly || child.WriteOnly) && !projected[schema] {
				projected[schema] = true
				changed = append(changed, schema)
			}
			parents[child] = append(parents[child], schema)
			pending = append(pending, child)
		}
		for _, ref := range []*openapi3.SchemaRef{schema.Items, schema.AdditionalProperties.Schema} {
			if child := schemaValue(ref); child != nil {
				parents[child] = append(parents[child], schema)
				pending = append(pending, child)
			}
		}
	}
	for len(changed) > 0 {
		last := len(changed) - 1
		child := changed[last]
		changed = changed[:last]
		for _, parent := range parents[child] {
			if !projected[parent] {
				projected[parent] = true
				changed = append(changed, parent)
			}
		}
	}
	return projected, nil
}
