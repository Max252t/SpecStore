package generator

import (
	"archive/zip"
	"bytes"
	"context"
	"embed"
	"fmt"
	"go/format"
	"maps"
	"mime"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"github.com/Max252t/SpecStore/internal/domain"
	"github.com/Max252t/SpecStore/internal/openapi"
	"github.com/getkin/kin-openapi/openapi3"
)

//go:embed templates/go/*.tmpl
var goFiles embed.FS

var goTemplates = template.Must(template.New("go").Funcs(template.FuncMap{
	"quote": strconv.Quote,
}).ParseFS(goFiles, "templates/go/*.tmpl"))

var placeholder = regexp.MustCompile(`\{([^{}]+)\}`)
var modulePart = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

const maxSourceBytes = 16 << 20

type model struct {
	Name string
	Type string
}

type parameter struct {
	Field, Type, Name, In, Style string
	Required, Explode, JSON      bool
}

type operation struct {
	Name, Input, Method, Path string
	Parameters                []parameter
	BodyType, BodyMedia       string
	BodyRequired, RawBody     bool
	ResultType                string
	JSONStatuses              []string
}

type goClient struct {
	BaseURL    string
	Models     []model
	Operations []operation
}

type sourceBuffer struct {
	buffer bytes.Buffer
}

func (b *sourceBuffer) Write(data []byte) (int, error) {
	if len(data) > maxSourceBytes-b.buffer.Len() {
		return 0, domain.ErrGenerationTooComplex
	}
	return b.buffer.Write(data)
}

// GoClient renders a dependency-free Go module and packs it in a reproducible ZIP.
func GoClient(ctx context.Context, service string, doc *openapi3.T) ([]byte, error) {
	if !modulePart.MatchString(service) {
		return nil, fmt.Errorf("invalid Go client module name")
	}
	data, err := buildClient(ctx, doc)
	if err != nil {
		return nil, err
	}
	var source sourceBuffer
	if err := goTemplates.ExecuteTemplate(&source, "client.go.tmpl", data); err != nil {
		return nil, fmt.Errorf("render Go client: %w", err)
	}
	code, err := format.Source(source.buffer.Bytes())
	if err != nil {
		return nil, fmt.Errorf("format Go client: %w", err)
	}

	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, file := range []struct {
		name string
		body []byte
	}{
		{"go.mod", []byte("module specstore.local/" + service + "/client\n\ngo 1.22\n")},
		{"client.go", code},
	} {
		entry, err := writer.Create(file.name)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(file.body); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return archive.Bytes(), nil
}

func buildClient(ctx context.Context, doc *openapi3.T) (goClient, error) {
	types := typeRenderer{
		ctx: ctx, names: make(map[string]string), inputNames: make(map[string]string),
		active: make(map[*openapi3.Schema]bool),
	}
	symbols := names{
		"Client": true, "NewClient": true, "Response": true, "APIError": true, "ClientOption": true,
		"ResponseTooLargeError": true, "WithMaxResponseBytes": true, "WithStreamingResponses": true,
	}
	methods := names{}
	result := goClient{BaseURL: defaultServer(doc.Servers)}
	if doc.Components != nil {
		schemas := doc.Components.Schemas
		keys := slices.Sorted(maps.Keys(schemas))
		for _, key := range keys {
			types.names[key] = symbols.claim(exportedName(key, "Model"))
		}
		projected, err := projectedSchemas(ctx, schemas)
		if err != nil {
			return goClient{}, err
		}
		for _, key := range keys {
			if projected[schemaValue(schemas[key])] {
				types.inputNames[key] = symbols.claim(types.names[key] + "Input")
			}
		}
		for _, key := range keys {
			if err := ctx.Err(); err != nil {
				return goClient{}, err
			}
			schema := schemaValue(schemas[key])
			result.Models = append(result.Models, model{types.names[key], types.expand(schema, responseModel)})
			if input := types.inputNames[key]; input != "" {
				result.Models = append(result.Models, model{input, types.expand(schema, requestModel)})
			}
		}
	}
	paths := doc.Paths.Map()
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		pathItem := paths[path]
		if pathItem == nil {
			continue
		}
		ops := pathItem.Operations()
		for _, method := range []string{"GET", "POST", "PUT", "DELETE"} {
			if err := ctx.Err(); err != nil {
				return goClient{}, err
			}
			op := ops[method]
			if op == nil {
				continue
			}
			name := methods.claim(exportedName(op.OperationID, operationName(method, path)))
			item := buildOperation(&types, op, pathItem.Parameters, name, method, path)
			if len(item.Parameters) != 0 || item.BodyType != "" {
				item.Input = symbols.claim(name + "Request")
			}
			result.Operations = append(result.Operations, item)
		}
	}
	return result, types.err
}

func buildOperation(types *typeRenderer, op *openapi3.Operation, inherited openapi3.Parameters, name, method, path string) operation {
	result := operation{Name: name, Method: method, Path: path, ResultType: "any"}
	fields := names{"Body": true, "ContentType": true}
	params := make(map[string]*openapi3.Parameter)
	for _, list := range []openapi3.Parameters{inherited, op.Parameters} {
		for _, ref := range list {
			if ref == nil || ref.Value == nil {
				continue
			}
			p := ref.Value
			key := p.Name
			if p.In == "header" {
				key = strings.ToLower(key)
			}
			params[p.In+"/"+key] = p
		}
	}
	for _, key := range slices.Sorted(maps.Keys(params)) {
		p := params[key]
		style, explode := openapi.ParameterEncoding(p)
		ref := p.Schema
		content := jsonMedia(p.Content)
		if content != "" {
			ref = p.Content[content].Schema
		}
		required := p.Required || p.In == "path"
		paramType := types.render(ref, requestModel)
		if !required {
			paramType = pointerType(paramType)
		}
		result.Parameters = append(result.Parameters, parameter{
			Field: fields.claim(exportedName(p.Name, "Parameter")), Type: paramType,
			Name: p.Name, In: p.In, Style: style, Required: required, Explode: explode, JSON: content != "",
		})
	}
	if op.RequestBody != nil && op.RequestBody.Value != nil {
		body := op.RequestBody.Value
		result.BodyRequired = body.Required
		if media := jsonMedia(body.Content); media != "" {
			result.BodyMedia, result.BodyType = media, types.render(body.Content[media].Schema, requestModel)
			if !body.Required {
				result.BodyType = pointerType(result.BodyType)
			}
		} else if keys := slices.Sorted(maps.Keys(body.Content)); len(keys) != 0 {
			result.BodyMedia, result.BodyType, result.RawBody = keys[0], "io.Reader", true
		}
	}
	result.ResultType, result.JSONStatuses = responseType(types, op.Responses.Map())
	return result
}

func responseType(types *typeRenderer, responses map[string]*openapi3.ResponseRef) (string, []string) {
	var result string
	var statuses []string
	for _, status := range slices.Sorted(maps.Keys(responses)) {
		if len(status) != 3 || status[0] != '2' {
			continue
		}
		ref := responses[status]
		if ref == nil || ref.Value == nil {
			continue
		}
		for _, media := range slices.Sorted(maps.Keys(ref.Value.Content)) {
			content := ref.Value.Content[media]
			if !isJSON(media) || content == nil || content.Schema == nil {
				continue
			}
			current := types.render(content.Schema, responseModel)
			if result != "" && result != current {
				return "any", nil
			}
			result = current
			if len(statuses) == 0 || statuses[len(statuses)-1] != status {
				statuses = append(statuses, status)
			}
		}
	}
	if result == "" {
		return "any", nil
	}
	return result, statuses
}

func jsonMedia(content openapi3.Content) string {
	if content["application/json"] != nil {
		return "application/json"
	}
	for _, key := range slices.Sorted(maps.Keys(content)) {
		if content[key] != nil && isJSON(key) {
			return key
		}
	}
	return ""
}

func isJSON(key string) bool {
	media, _, err := mime.ParseMediaType(key)
	return err == nil && (media == "application/json" || strings.HasSuffix(media, "+json"))
}

func defaultServer(servers openapi3.Servers) string {
	if len(servers) == 0 || servers[0] == nil {
		return ""
	}
	server := servers[0]
	return placeholder.ReplaceAllStringFunc(server.URL, func(token string) string {
		if variable := server.Variables[token[1:len(token)-1]]; variable != nil {
			return variable.Default
		}
		return token
	})
}
