package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Max252t/SpecStore/internal/domain"
)

func TestValidVersion(t *testing.T) {
	for _, tc := range []struct {
		version string
		valid   bool
	}{
		{"1.0.0", true}, {"2.0.0-rc.1+build.2", true}, {"1.0.0+build", true},
		{"", false}, {"1", false}, {"1.0", false}, {"v1.0.0", false},
		{"01.0.0", false}, {"1.0.0-01", false}, {"1.0.0 ", false},
	} {
		if got := validVersion(tc.version); got != tc.valid {
			t.Errorf("validVersion(%q) = %t, want %t", tc.version, got, tc.valid)
		}
	}
}

func TestInvalidRegistryInputs(t *testing.T) {
	// No store is needed for inputs that must fail before persistence.
	registry := NewRegistry(nil)
	ctx := t.Context()
	invalidText := "team\x00"
	calls := []func() error{
		func() error { _, err := registry.Create(ctx, domain.ServiceInput{Name: "Bad slug"}); return err },
		func() error {
			_, err := registry.Create(ctx, domain.ServiceInput{Name: "good-slug", Description: invalidText})
			return err
		},
		func() error { _, err := registry.Update(ctx, "known", domain.ServicePatch{}); return err },
		func() error {
			_, err := registry.Update(ctx, "known", domain.ServicePatch{OwnerTeam: &invalidText})
			return err
		},
		func() error { _, err := registry.Upload(ctx, "known", "1.0.0", "", "1", nil); return err },
		func() error { _, err := registry.Upload(ctx, "known", "1.0", "", "1", []byte("spec")); return err },
		func() error {
			_, err := registry.Upload(ctx, "known", "1.0.0", invalidText, "1", []byte("spec"))
			return err
		},
		func() error { _, err := registry.Upload(ctx, "known", "1.0.0", "", "1", []byte("spec")); return err },
		func() error { _, err := registry.CreateKey(ctx, " "); return err },
	}
	for i, call := range calls {
		var input *InputError
		if err := call(); !errors.As(err, &input) {
			t.Errorf("case %d: wanted input error, got %v", i, err)
		}
	}
	if _, err := registry.Authenticate(ctx, ""); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("empty key should be rejected, got %v", err)
	}
}

func TestVersionPages(t *testing.T) {
	store := &versionStore{}
	registry := NewRegistry(store)
	versions, err := registry.Versions(t.Context(), "test", 2, 4)
	if err != nil || len(versions) != 1 || store.page != [2]int{2, 4} {
		t.Fatalf("list page = %v, %v, storage arguments %v", versions, err, store.page)
	}
	card, err := registry.Card(t.Context(), "test", 3, 5)
	if err != nil || len(card.Versions) != 1 || store.page != [2]int{3, 5} {
		t.Fatalf("card page = %v, %v, storage arguments %v", card, err, store.page)
	}
	docs, err := registry.Documentation(t.Context())
	if err != nil || len(docs) != 1 || docs[0].LatestVersion != "1.10.0" {
		t.Fatalf("documentation = %+v, %v", docs, err)
	}
}

type versionStore struct {
	Store
	page [2]int
}

func (versionStore) Service(context.Context, string) (domain.Service, error) {
	return domain.Service{ID: 1}, nil
}

func (s *versionStore) Versions(_ context.Context, _ int64, limit, offset int) ([]domain.Version, error) {
	s.page = [2]int{limit, offset}
	return []domain.Version{{Version: "1.10.0"}}, nil
}

func (versionStore) Documentation(context.Context) ([]domain.DocumentedService, error) {
	return []domain.DocumentedService{{LatestVersion: "1.10.0"}}, nil
}
