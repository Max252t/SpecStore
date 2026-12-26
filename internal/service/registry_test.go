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

func TestVersionOrder(t *testing.T) {
	registry := NewRegistry(versionStore{})
	versions, err := registry.Versions(t.Context(), "test")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"1.10.0+new", "1.10.0", "1.10.0-beta.2", "1.9.0"}
	if len(versions) != len(want) {
		t.Fatalf("got %d versions, want %d", len(versions), len(want))
	}
	for i, version := range versions {
		if version.Version != want[i] {
			t.Fatalf("at %d: got %q, want %q", i, version.Version, want[i])
		}
	}
	docs, err := registry.Documentation(t.Context())
	if err != nil || len(docs) != 1 || docs[0].LatestVersion != want[0] {
		t.Fatalf("documentation = %+v, %v", docs, err)
	}
}

type versionStore struct{ Store }

func (versionStore) Service(context.Context, string) (domain.Service, error) {
	return domain.Service{ID: 1}, nil
}

func (versionStore) Versions(context.Context, int64) ([]domain.Version, error) {
	return []domain.Version{{Version: "1.9.0"}, {Version: "1.10.0-beta.2"}, {Version: "1.10.0"}, {Version: "1.10.0+new"}}, nil
}

func (versionStore) Documentation(context.Context) ([]domain.DocumentedService, error) {
	return []domain.DocumentedService{{Versions: []string{"1.9.0", "1.10.0+new", "1.10.0"}}}, nil
}
