package openapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

var supportedVersion = regexp.MustCompile(`^3\.0\.[0-9]+$`)

// Normalize validates a self-contained OpenAPI 3.0 document and returns its JSON representation.
func Normalize(ctx context.Context, raw []byte) ([]byte, []string, error) {
	doc, err := Load(ctx, raw)
	if err != nil {
		return nil, validationDetails(err), nil
	}
	if !supportedVersion.MatchString(doc.OpenAPI) {
		return nil, []string{"only OpenAPI 3.0.x is supported"}, nil
	}
	if err := doc.Validate(ctx, openapi3.EnableMultiError()); err != nil {
		return nil, validationDetails(err), nil
	}
	normalized, err := json.Marshal(doc)
	return normalized, nil, err
}

// Load parses a document and resolves its internal references.
func Load(ctx context.Context, raw []byte) (*openapi3.T, error) {
	loader := openapi3.NewLoader()
	loader.Context = ctx
	loader.ReadFromURIFunc = func(_ *openapi3.Loader, _ *url.URL) ([]byte, error) {
		return nil, errors.New("external references are not supported")
	}
	return loader.LoadFromData(raw)
}

func validationDetails(err error) []string {
	var multi openapi3.MultiError
	if errors.As(err, &multi) {
		var details []string
		for _, item := range multi {
			details = append(details, validationDetails(item)...)
		}
		return details
	}
	return []string{strings.ToValidUTF8(err.Error(), "�")}
}
