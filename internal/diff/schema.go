package diff

import (
	"strconv"
	"strings"

	"github.com/Max252t/SpecStore/internal/domain"
	"github.com/getkin/kin-openapi/openapi3"
)

type schemaScope uint8

const (
	request schemaScope = iota
	response
	component
)

type schemaPair struct {
	from, to *openapi3.Schema
}

func value(ref *openapi3.SchemaRef) *openapi3.Schema {
	if ref == nil {
		return nil
	}
	return ref.Value
}

func (c *comparison) schema(location string, from, to *openapi3.Schema, scope schemaScope) {
	if !c.step() || (from == nil && to == nil) {
		return
	}
	if from == nil {
		c.change("schema_added", breaksIf(scope == request), location, "", "")
		return
	}
	if to == nil {
		c.change("schema_removed", breaksIf(scope != request), location, "", "")
		return
	}
	pair := schemaPair{from, to}
	if c.active[pair] {
		return
	}
	if len(c.active) == maxSchemaDepth {
		c.err = domain.ErrDiffTooComplex
		return
	}
	c.active[pair] = true
	defer delete(c.active, pair)
	c.compared[pair] = true

	oldType, newType := schemaType(from), schemaType(to)
	if oldType != newType {
		c.change("type_changed", domain.Breaking, location, oldType, newType)
	}
	if from.Format != to.Format {
		c.change("format_changed", domain.Breaking, location, from.Format, to.Format)
	}
	oldNullable, newNullable := from.Nullable && len(from.Type.Slice()) != 0, to.Nullable && len(to.Type.Slice()) != 0
	if oldNullable != newNullable {
		breaking := scope == component || (scope == request && !newNullable) || (scope == response && newNullable)
		c.change("nullable_changed", breaksIf(breaking), location, strconv.FormatBool(oldNullable), strconv.FormatBool(newNullable))
	}
	c.deprecation("schema", location, from.Deprecated, to.Deprecated)

	a, b := c.fields(from, scope), c.fields(to, scope)
	for _, name := range sortedKeys(a, b) {
		if !c.step() {
			return
		}
		at := child(location+"/properties", name)
		old, hadOld := a[name]
		new, hasNew := b[name]
		switch {
		case !hadOld:
			c.change("field_added", breaksIf(scope != response && new.required), at, "", "")
		case !hasNew:
			c.change("field_removed", domain.Breaking, at, "", "")
		default:
			c.requirement("field", at, old.required, new.required, scope)
			c.schema(at, old.schema, new.schema, scope)
		}
	}
	if from.Items != nil || to.Items != nil {
		c.schema(location+"/items", value(from.Items), value(to.Items), scope)
	}
	if from.AdditionalProperties.Schema != nil || to.AdditionalProperties.Schema != nil {
		c.schema(location+"/additionalProperties", value(from.AdditionalProperties.Schema), value(to.AdditionalProperties.Schema), scope)
	}
}

func schemaType(schema *openapi3.Schema) string {
	types := schema.Type.Slice()
	if len(types) == 0 {
		return "unspecified"
	}
	return strings.Join(types, "|")
}

type field struct {
	schema   *openapi3.Schema
	required bool
}

func (c *comparison) fields(root *openapi3.Schema, scope schemaScope) map[string]field {
	fields := make(map[string]field)
	if len(root.AllOf) == 0 && len(root.Properties) == 0 && len(root.Required) == 0 {
		return fields
	}
	seen := make(map[*openapi3.Schema]bool)
	pending := []*openapi3.Schema{root}
	for len(pending) != 0 {
		if !c.step() {
			return nil
		}
		schema := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if schema == nil || seen[schema] {
			continue
		}
		seen[schema] = true
		for name, ref := range schema.Properties {
			f := fields[name]
			if f.schema == nil {
				f.schema = value(ref)
			}
			fields[name] = f
		}
		for _, name := range schema.Required {
			f := fields[name]
			f.required = true
			fields[name] = f
		}
		for i := len(schema.AllOf) - 1; i >= 0; i-- {
			pending = append(pending, value(schema.AllOf[i]))
		}
	}
	for name, f := range fields {
		if f.schema != nil && ((scope == request && f.schema.ReadOnly) || (scope == response && f.schema.WriteOnly)) {
			delete(fields, name)
		}
	}
	return fields
}

func componentSchemas(doc *openapi3.T) openapi3.Schemas {
	if doc.Components == nil {
		return nil
	}
	return doc.Components.Schemas
}

func (c *comparison) components(from, to openapi3.Schemas) {
	for _, name := range sortedKeys(from, to) {
		if !c.step() {
			return
		}
		at := child("/components/schemas", name)
		a, b := value(from[name]), value(to[name])
		switch {
		case a == nil:
			c.change("component_added", domain.NonBreaking, at, "", "")
		case b == nil:
			c.change("component_removed", domain.Breaking, at, "", "")
		case !c.compared[schemaPair{a, b}]:
			c.schema(at, a, b, component)
		}
	}
}
