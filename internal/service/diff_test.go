package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Max252t/SpecStore/internal/domain"
)

const (
	baseline = `{"openapi":"3.0.3","info":{"title":"Pets","version":"1"},"paths":{"/pets":{"get":{}},"/old":{"get":{}}}}`
	target   = `{"openapi":"3.0.3","info":{"title":"Pets","version":"2"},"paths":{"/pets":{"get":{"deprecated":true}},"/new":{"get":{}}}}`
)

func TestDiffUsesNormalizedSpecsAndCountsChanges(t *testing.T) {
	store := &diffStore{versions: map[string]string{"1.0.0": baseline, "2.0.0": target}}
	result, err := NewRegistry(store).Diff(t.Context(), "pets", "1.0.0", "2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if result.Service != "pets" || result.From != "1.0.0" || result.To != "2.0.0" ||
		result.Summary != (domain.DiffSummary{Breaking: 1, NonBreaking: 1, Deprecated: 1}) || len(result.Changes) != 3 {
		t.Fatalf("unexpected diff result: %+v", result)
	}
	if !slices.Equal(store.reads, []string{"1.0.0", "2.0.0"}) {
		t.Fatalf("unexpected reads: %v", store.reads)
	}
}

func TestDiffIdenticalVersions(t *testing.T) {
	for _, to := range []string{"1.0.0", "1.0.1"} {
		t.Run(to, func(t *testing.T) {
			store := &diffStore{versions: map[string]string{"1.0.0": baseline, "1.0.1": baseline}}
			result, err := NewRegistry(store).Diff(t.Context(), "pets", "1.0.0", to)
			if err != nil || result.Changes == nil || len(result.Changes) != 0 || result.Summary != (domain.DiffSummary{}) {
				t.Fatalf("want an empty result, got %+v, %v", result, err)
			}
			wantReads := []string{"1.0.0"}
			if to != "1.0.0" {
				wantReads = append(wantReads, to)
			}
			if !slices.Equal(store.reads, wantReads) {
				t.Errorf("got reads %v, want %v", store.reads, wantReads)
			}
		})
	}
}

func TestDiffErrors(t *testing.T) {
	store := &diffStore{versions: map[string]string{"1.0.0": baseline, "2.0.0": "openapi: ["}}
	registry := NewRegistry(store)
	var invalid *InputError
	if _, err := registry.Diff(t.Context(), "pets", "1.0", "2.0.0"); !errors.As(err, &invalid) || len(store.reads) != 0 {
		t.Fatalf("invalid versions should fail before touching storage, got reads %v and error %v", store.reads, err)
	}
	for _, pair := range [][2]string{{"0.9.0", "1.0.0"}, {"1.0.0", "0.9.0"}, {"0.9.0", "0.9.0"}} {
		if _, err := registry.Diff(t.Context(), "pets", pair[0], pair[1]); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("diff for %v should report a missing version, got %v", pair, err)
		}
	}
	if _, err := registry.Diff(t.Context(), "pets", "1.0.0", "2.0.0"); err == nil || !strings.Contains(err.Error(), "load target specification") {
		t.Errorf("want stored specification error, got %v", err)
	}
}

type diffStore struct {
	Store
	versions map[string]string
	reads    []string
}

func (s *diffStore) SpecContent(_ context.Context, name, version string, normalized bool) ([]byte, error) {
	if !normalized || name != "pets" {
		return nil, errors.New("diff requested unexpected specification content")
	}
	s.reads = append(s.reads, version)
	value, ok := s.versions[version]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return []byte(value), nil
}
