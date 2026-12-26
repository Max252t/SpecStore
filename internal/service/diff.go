package service

import (
	"bytes"
	"context"
	"fmt"

	"github.com/Max252t/SpecStore/internal/diff"
	"github.com/Max252t/SpecStore/internal/domain"
	"github.com/Max252t/SpecStore/internal/openapi"
)

func (r *Registry) Diff(ctx context.Context, name, from, to string) (domain.DiffResult, error) {
	if !validVersion(from) || !validVersion(to) {
		return domain.DiffResult{}, invalidInput("from and to must be complete semantic versions")
	}
	result := domain.DiffResult{
		Service: name, From: from, To: to, Changes: make([]domain.Change, 0),
	}
	before, err := r.store.SpecContent(ctx, name, from, true)
	if err != nil {
		return domain.DiffResult{}, err
	}
	if from == to {
		return result, nil
	}
	after, err := r.store.SpecContent(ctx, name, to, true)
	if err != nil {
		return domain.DiffResult{}, err
	}
	if bytes.Equal(before, after) {
		return result, nil
	}

	oldDoc, err := openapi.Load(ctx, before)
	if err != nil {
		return domain.DiffResult{}, fmt.Errorf("load baseline specification: %w", err)
	}
	newDoc, err := openapi.Load(ctx, after)
	if err != nil {
		return domain.DiffResult{}, fmt.Errorf("load target specification: %w", err)
	}
	result.Changes, err = diff.Compare(ctx, oldDoc, newDoc)
	if err != nil {
		return domain.DiffResult{}, err
	}
	for _, change := range result.Changes {
		switch change.Classification {
		case domain.Breaking:
			result.Summary.Breaking++
		case domain.NonBreaking:
			result.Summary.NonBreaking++
		case domain.Deprecated:
			result.Summary.Deprecated++
		}
	}
	return result, nil
}
