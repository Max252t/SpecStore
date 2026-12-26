package diff

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/Max252t/SpecStore/internal/domain"
	"github.com/Max252t/SpecStore/internal/openapi"
	"github.com/getkin/kin-openapi/openapi3"
)

const (
	maxWork        = 50_000
	maxChanges     = 5_000
	maxChangeBytes = 4 << 20
	maxSchemaDepth = 128
)

type comparison struct {
	ctx         context.Context
	changes     []domain.Change
	changeBytes int
	work        int
	err         error
	active      map[schemaPair]bool
	compared    map[schemaPair]bool
}

// Compare reports changes in the direction from the old contract to the new contract.
func Compare(ctx context.Context, from, to *openapi3.T) ([]domain.Change, error) {
	c := comparison{
		ctx: ctx, changes: make([]domain.Change, 0),
		active: make(map[schemaPair]bool), compared: make(map[schemaPair]bool),
	}
	c.paths(from.Paths.Map(), to.Paths.Map())
	c.components(componentSchemas(from), componentSchemas(to))
	if c.err != nil {
		return nil, c.err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.changes, nil
}

func (c *comparison) step() bool {
	if c.err != nil {
		return false
	}
	if err := c.ctx.Err(); err != nil {
		c.err = err
		return false
	}
	c.work++
	if c.work > maxWork {
		c.err = domain.ErrDiffTooComplex
		return false
	}
	return true
}

func (c *comparison) change(kind string, class domain.Classification, location, before, after string) {
	if c.err != nil {
		return
	}
	c.changeBytes += len(location) + len(before) + len(after)
	if len(c.changes) == maxChanges || c.changeBytes > maxChangeBytes {
		c.err = domain.ErrDiffTooComplex
		return
	}
	c.changes = append(c.changes, domain.Change{
		Kind: kind, Classification: class, Location: location, Before: before, After: after,
	})
}

func (c *comparison) paths(from, to map[string]*openapi3.PathItem) {
	for _, path := range sortedKeys(from, to) {
		if !c.step() {
			return
		}
		location := child("/paths", path)
		a, b := from[path], to[path]
		switch {
		case a == nil:
			c.change("path_added", domain.NonBreaking, location, "", "")
		case b == nil:
			c.change("path_removed", domain.Breaking, location, "", "")
		default:
			c.operations(location, a, b)
		}
	}
}

func (c *comparison) operations(location string, from, to *openapi3.PathItem) {
	a, b := from.Operations(), to.Operations()
	for _, method := range sortedKeys(a, b) {
		if !c.step() {
			return
		}
		at := child(location, strings.ToLower(method))
		old, new := a[method], b[method]
		switch {
		case old == nil:
			c.change("method_added", domain.NonBreaking, at, "", "")
		case new == nil:
			c.change("method_removed", domain.Breaking, at, "", "")
		default:
			c.deprecation("method", at, old.Deprecated, new.Deprecated)
			c.parameters(at+"/parameters", effectiveParameters(from.Parameters, old.Parameters), effectiveParameters(to.Parameters, new.Parameters))
			c.requestBody(at+"/requestBody", old.RequestBody, new.RequestBody)
			c.responses(at+"/responses", old.Responses.Map(), new.Responses.Map())
		}
	}
}

func effectiveParameters(path, operation openapi3.Parameters) map[string]*openapi3.Parameter {
	parameters := make(map[string]*openapi3.Parameter, len(path)+len(operation))
	for _, refs := range []openapi3.Parameters{path, operation} {
		for _, ref := range refs {
			if ref == nil || ref.Value == nil {
				continue
			}
			param := ref.Value
			name := param.Name
			if param.In == "header" {
				name = strings.ToLower(name)
			}
			parameters[param.In+"/"+name] = param
		}
	}
	return parameters
}

func (c *comparison) parameters(location string, from, to map[string]*openapi3.Parameter) {
	for _, key := range sortedKeys(from, to) {
		if !c.step() {
			return
		}
		in, name, _ := strings.Cut(key, "/")
		at := child(child(location, in), name)
		a, b := from[key], to[key]
		switch {
		case a == nil:
			c.change("parameter_added", breaksIf(b.Required), at, "", "")
		case b == nil:
			c.change("parameter_removed", domain.Breaking, at, "", "")
		default:
			c.deprecation("parameter", at, a.Deprecated, b.Deprecated)
			c.requirement("parameter", at, a.Required, b.Required, request)
			c.parameterEncoding(at, a, b)
			c.schema(at+"/schema", value(a.Schema), value(b.Schema), request)
			c.content(at+"/content", a.Content, b.Content, request)
		}
	}
}

func (c *comparison) parameterEncoding(location string, from, to *openapi3.Parameter) {
	if len(from.Content) != 0 || len(to.Content) != 0 {
		return
	}
	oldStyle, oldExplode := openapi.ParameterEncoding(from)
	newStyle, newExplode := openapi.ParameterEncoding(to)
	if oldStyle != newStyle {
		c.change("parameter_style_changed", domain.Breaking, location, oldStyle, newStyle)
	}
	if oldExplode != newExplode && (canExplode(from.Schema) || canExplode(to.Schema)) {
		c.change("parameter_explode_changed", domain.Breaking, location, strconv.FormatBool(oldExplode), strconv.FormatBool(newExplode))
	}
}

func canExplode(ref *openapi3.SchemaRef) bool {
	schema := value(ref)
	return schema == nil || len(schema.Type.Slice()) == 0 || schema.Type.Is("array") || schema.Type.Is("object")
}

func (c *comparison) requestBody(location string, from, to *openapi3.RequestBodyRef) {
	switch {
	case from == nil && to != nil:
		c.change("request_body_added", breaksIf(to.Value.Required), location, "", "")
	case from != nil && to == nil:
		c.change("request_body_removed", domain.Breaking, location, "", "")
	case from != nil && to != nil:
		c.requirement("request_body", location, from.Value.Required, to.Value.Required, request)
		c.content(location+"/content", from.Value.Content, to.Value.Content, request)
	}
}

func (c *comparison) responses(location string, from, to map[string]*openapi3.ResponseRef) {
	for _, status := range sortedKeys(from, to) {
		if !c.step() {
			return
		}
		at := child(location, status)
		a, b := from[status], to[status]
		switch {
		case a == nil:
			c.change("response_added", domain.NonBreaking, at, "", "")
		case b == nil:
			c.change("response_removed", domain.Breaking, at, "", "")
		default:
			c.content(at+"/content", a.Value.Content, b.Value.Content, response)
		}
	}
}

func (c *comparison) content(location string, from, to openapi3.Content, scope schemaScope) {
	for _, media := range sortedKeys(from, to) {
		if !c.step() {
			return
		}
		at := child(location, media)
		a, b := from[media], to[media]
		switch {
		case a == nil:
			c.change("media_type_added", domain.NonBreaking, at, "", "")
		case b == nil:
			c.change("media_type_removed", domain.Breaking, at, "", "")
		default:
			c.schema(at+"/schema", value(a.Schema), value(b.Schema), scope)
		}
	}
}

func (c *comparison) deprecation(kind, location string, from, to bool) {
	if from != to {
		if to {
			c.change(kind+"_deprecated", domain.Deprecated, location, "false", "true")
		} else {
			c.change(kind+"_undeprecated", domain.NonBreaking, location, "true", "false")
		}
	}
}

func (c *comparison) requirement(kind, location string, from, to bool, scope schemaScope) {
	if from == to {
		return
	}
	breaking := (scope != response && to) || (scope == response && !to)
	c.change(kind+"_required_changed", breaksIf(breaking), location, strconv.FormatBool(from), strconv.FormatBool(to))
}

func breaksIf(breaking bool) domain.Classification {
	if breaking {
		return domain.Breaking
	}
	return domain.NonBreaking
}

var escapeSegment = strings.NewReplacer("~", "~0", "/", "~1")

func child(location, name string) string {
	return location + "/" + escapeSegment.Replace(name)
}

func sortedKeys[T any](from, to map[string]T) []string {
	keys := make([]string, 0, len(from)+len(to))
	for key := range from {
		keys = append(keys, key)
	}
	for key := range to {
		if _, exists := from[key]; !exists {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}
