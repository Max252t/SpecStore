package generator

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Max252t/SpecStore/internal/domain"
	"github.com/getkin/kin-openapi/openapi3"
)

type names map[string]bool

func (used names) claim(base string) string {
	name := base
	for i := 2; used[name]; i++ {
		name = base + strconv.Itoa(i)
	}
	used[name] = true
	return name
}

func exportedName(raw, fallback string) string {
	var out strings.Builder
	for _, word := range strings.FieldsFunc(raw, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	}) {
		if out.Len() == 0 && word[0] >= '0' && word[0] <= '9' {
			out.WriteString("N")
		}
		switch strings.ToLower(word) {
		case "id", "url", "uri", "http", "https", "api", "json", "ip", "uuid":
			out.WriteString(strings.ToUpper(word))
		default:
			out.WriteString(strings.ToUpper(word[:1]))
			out.WriteString(word[1:])
		}
	}
	if out.Len() == 0 {
		return fallback
	}
	return out.String()
}

func operationName(method, path string) string {
	path = placeholder.ReplaceAllStringFunc(path, func(token string) string {
		return " By " + token[1:len(token)-1]
	})
	return exportedName(strings.ToLower(method)+" "+path, "Call")
}

type typeRenderer struct {
	ctx        context.Context
	names      map[string]string
	inputNames map[string]string
	active     map[*openapi3.Schema]bool
	work       int
	err        error
}

func (t *typeRenderer) render(ref *openapi3.SchemaRef, scope modelScope) string {
	result := t.renderValue(ref, scope)
	if schema := schemaValue(ref); schema != nil && schema.Nullable && len(schema.Type.Slice()) != 0 {
		return pointerType(result)
	}
	return result
}

func pointerType(goType string) string {
	if strings.HasPrefix(goType, "*") {
		return goType
	}
	return "*" + goType
}

func (t *typeRenderer) renderValue(ref *openapi3.SchemaRef, scope modelScope) string {
	if ref == nil {
		return "any"
	}
	if key, ok := strings.CutPrefix(ref.Ref, "#/components/schemas/"); ok {
		if decoded, err := url.PathUnescape(key); err == nil {
			key = strings.ReplaceAll(strings.ReplaceAll(decoded, "~1", "/"), "~0", "~")
			if scope == requestModel && t.inputNames[key] != "" {
				return t.inputNames[key]
			}
			if name := t.names[key]; name != "" {
				return name
			}
		}
	}
	return t.expand(ref.Value, scope)
}

func (t *typeRenderer) expand(schema *openapi3.Schema, scope modelScope) string {
	if schema == nil || t.active[schema] || t.err != nil {
		return "any"
	}
	if err := t.ctx.Err(); err != nil {
		t.err = err
		return "any"
	}
	t.work++
	if len(t.active) == 128 || t.work > 50_000 {
		t.err = domain.ErrGenerationTooComplex
		return "any"
	}
	t.active[schema] = true
	defer delete(t.active, schema)

	switch {
	case len(schema.OneOf) != 0 || len(schema.AnyOf) != 0 || len(schema.AllOf) != 0:
		return "any"
	case schema.Type.Is("array"):
		return "[]" + t.render(schema.Items, scope)
	case schema.Type.Is("object") || len(schema.Properties) != 0 || schema.AdditionalProperties.Schema != nil:
		return t.object(schema, scope)
	case schema.Type.Is("integer"):
		if schema.Format == "int32" {
			return "int32"
		}
		return "int64"
	case schema.Type.Is("number"):
		if schema.Format == "float" {
			return "float32"
		}
		return "float64"
	case schema.Type.Is("boolean"):
		return "bool"
	case schema.Type.Is("string"):
		return "string"
	default:
		return "any"
	}
}

func (t *typeRenderer) object(schema *openapi3.Schema, scope modelScope) string {
	additional := schema.AdditionalProperties
	if len(schema.Properties) == 0 {
		return "map[string]" + t.render(additional.Schema, scope)
	}
	if additional.Schema != nil || additional.Has != nil && *additional.Has {
		return "map[string]any"
	}
	keys := slices.Sorted(maps.Keys(schema.Properties))
	for _, name := range keys {
		if !hiddenProperty(schemaValue(schema.Properties[name]), scope) && !jsonTagName(name) {
			return "map[string]any"
		}
	}
	used := names{}
	var out strings.Builder
	out.WriteString("struct {\n")
	for _, name := range keys {
		ref := schema.Properties[name]
		if hiddenProperty(schemaValue(ref), scope) {
			continue
		}
		required := slices.Contains(schema.Required, name)
		goType := t.render(ref, scope)
		tag := name
		if !required {
			tag += ",omitempty"
		}
		// A referenced object can point back to this type. A pointer keeps the struct finite.
		if !required || (ref != nil && ref.Ref != "") {
			goType = pointerType(goType)
		}
		out.WriteString(used.claim(exportedName(name, "Field")) + " " + goType + " ")
		out.WriteString(strconv.Quote("json:" + strconv.Quote(tag)))
		out.WriteByte('\n')
		if out.Len() > maxSourceBytes {
			t.err = domain.ErrGenerationTooComplex
			return "any"
		}
	}
	out.WriteString("}")
	return out.String()
}

func schemaValue(ref *openapi3.SchemaRef) *openapi3.Schema {
	if ref == nil {
		return nil
	}
	return ref.Value
}

func jsonTagName(name string) bool {
	if name == "" || name == "-" {
		return false
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) &&
			!strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", r) {
			return false
		}
	}
	return true
}
