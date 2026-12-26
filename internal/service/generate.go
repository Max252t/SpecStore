package service

import (
	"context"
	"fmt"

	"github.com/Max252t/SpecStore/internal/generator"
	"github.com/Max252t/SpecStore/internal/openapi"
)

func (r *Registry) GenerateClient(ctx context.Context, name, version, language string) ([]byte, error) {
	if language != "go" {
		return nil, &InputError{Code: "unsupported_language", Message: "language must be go"}
	}
	if !validVersion(version) {
		return nil, invalidInput("version must be a complete semantic version")
	}
	normalized, err := r.store.SpecContent(ctx, name, version, true)
	if err != nil {
		return nil, err
	}
	doc, err := openapi.Load(ctx, normalized)
	if err != nil {
		return nil, fmt.Errorf("load specification for Go client generation: %w", err)
	}
	return generator.GoClient(ctx, name, doc)
}
