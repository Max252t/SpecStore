package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Max252t/SpecStore/internal/domain"
	"github.com/Max252t/SpecStore/internal/openapi"
	"golang.org/x/mod/semver"
)

const (
	MaxFileBytes  = 5 << 20
	MaxVersion    = 128
	MaxChangelog  = 16 << 10
	maxTextLength = 4096
	maxOwnerTeam  = 128
)

var slug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type Store interface {
	CreateService(context.Context, domain.ServiceInput) (domain.Service, error)
	Services(context.Context, int, int) ([]domain.Service, error)
	Service(context.Context, string) (domain.Service, error)
	UpdateService(context.Context, string, domain.ServicePatch) (domain.Service, error)
	DeleteService(context.Context, string) error
	InsertSpec(context.Context, string, domain.Spec) (domain.Version, error)
	Versions(context.Context, int64) ([]domain.Version, error)
	SpecContent(context.Context, string, string, bool) ([]byte, error)
	CheckVersion(context.Context, string, string) error
	Documentation(context.Context) ([]domain.DocumentedService, error)
	ActiveKey(context.Context, string) (string, error)
	InsertKey(context.Context, string, string) error
}

type Registry struct {
	store Store
}

func NewRegistry(store Store) *Registry {
	return &Registry{store: store}
}

type InputError struct {
	Code    string
	Message string
	Details []string
}

func (e *InputError) Error() string { return e.Message }

func invalidInput(message string) *InputError {
	return &InputError{Code: "invalid_request", Message: message}
}

func (r *Registry) Create(ctx context.Context, input domain.ServiceInput) (domain.Service, error) {
	if len(input.Name) > 63 || !slug.MatchString(input.Name) {
		return domain.Service{}, invalidInput("name must be a lowercase slug of at most 63 characters")
	}
	if err := validateMetadata(&input.Description, &input.OwnerTeam); err != nil {
		return domain.Service{}, err
	}
	return r.store.CreateService(ctx, input)
}

func (r *Registry) List(ctx context.Context, limit, offset int) ([]domain.Service, error) {
	return r.store.Services(ctx, limit, offset)
}

func (r *Registry) Card(ctx context.Context, name string) (domain.ServiceCard, error) {
	record, err := r.store.Service(ctx, name)
	if err != nil {
		return domain.ServiceCard{}, err
	}
	versions, err := r.sortedVersions(ctx, record.ID)
	return domain.ServiceCard{Service: record, Versions: versions}, err
}

func (r *Registry) Update(ctx context.Context, name string, patch domain.ServicePatch) (domain.Service, error) {
	if patch.Description == nil && patch.OwnerTeam == nil {
		return domain.Service{}, invalidInput("provide description or owner_team")
	}
	if err := validateMetadata(patch.Description, patch.OwnerTeam); err != nil {
		return domain.Service{}, err
	}
	return r.store.UpdateService(ctx, name, patch)
}

func (r *Registry) Delete(ctx context.Context, name string) error {
	return r.store.DeleteService(ctx, name)
}

func validateMetadata(description, ownerTeam *string) error {
	if description != nil && !validText(*description, maxTextLength) {
		return invalidInput("description must be valid text up to 4096 bytes")
	}
	if ownerTeam != nil && !validText(*ownerTeam, maxOwnerTeam) {
		return invalidInput("owner_team must be valid text up to 128 bytes")
	}
	return nil
}

func validText(value string, maxBytes int) bool {
	return len(value) <= maxBytes && utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

func (r *Registry) Upload(ctx context.Context, name, version, changelog, actor string, raw []byte) (domain.Version, error) {
	if !validVersion(version) {
		return domain.Version{}, invalidInput("version must be a complete semantic version such as 1.2.0")
	}
	if !validText(changelog, MaxChangelog) {
		return domain.Version{}, invalidInput("changelog must be valid text up to 16384 bytes")
	}
	if len(raw) == 0 || len(raw) > MaxFileBytes {
		return domain.Version{}, invalidInput("specification file must contain 1 byte to 5 MiB")
	}
	normalized, details, err := openapi.Normalize(ctx, raw)
	if err != nil {
		return domain.Version{}, fmt.Errorf("normalize specification: %w", err)
	}
	if len(details) != 0 {
		return domain.Version{}, &InputError{Code: "invalid_spec", Message: "OpenAPI validation failed", Details: details}
	}
	return r.store.InsertSpec(ctx, name, domain.Spec{
		Metadata: domain.Version{
			Version: version, Changelog: changelog, CreatedBy: actor, ContentHash: hash(raw),
		},
		Raw: raw, Normalized: normalized,
	})
}

func (r *Registry) Versions(ctx context.Context, name string) ([]domain.Version, error) {
	record, err := r.store.Service(ctx, name)
	if err != nil {
		return nil, err
	}
	return r.sortedVersions(ctx, record.ID)
}

func (r *Registry) sortedVersions(ctx context.Context, id int64) ([]domain.Version, error) {
	versions, err := r.store.Versions(ctx, id)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(versions, func(a, b domain.Version) int {
		return compareVersions(b.Version, a.Version)
	})
	return versions, nil
}

func (r *Registry) SpecContent(ctx context.Context, name, version string, normalized bool) ([]byte, error) {
	return r.store.SpecContent(ctx, name, version, normalized)
}

func (r *Registry) CheckVersion(ctx context.Context, name, version string) error {
	return r.store.CheckVersion(ctx, name, version)
}

func (r *Registry) Documentation(ctx context.Context) ([]domain.DocumentedService, error) {
	services, err := r.store.Documentation(ctx)
	if err != nil {
		return nil, err
	}
	for i := range services {
		if len(services[i].Versions) != 0 {
			services[i].LatestVersion = slices.MaxFunc(services[i].Versions, compareVersions)
		}
	}
	return services, nil
}

func (r *Registry) Authenticate(ctx context.Context, key string) (string, error) {
	if key == "" || len(key) > 256 {
		return "", domain.ErrUnauthorized
	}
	return r.store.ActiveKey(ctx, hash([]byte(key)))
}

func (r *Registry) CreateKey(ctx context.Context, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || !validText(name, maxOwnerTeam) {
		return "", invalidInput("API key name must be valid text up to 128 bytes")
	}
	key := rand.Text()
	if err := r.store.InsertKey(ctx, name, hash([]byte(key))); err != nil {
		return "", err
	}
	return key, nil
}

func validVersion(version string) bool {
	if len(version) > MaxVersion {
		return false
	}
	prefixed := "v" + version
	return semver.IsValid(prefixed) && semver.Canonical(prefixed) == strings.TrimSuffix(prefixed, semver.Build(prefixed))
}

func compareVersions(a, b string) int {
	if order := semver.Compare("v"+a, "v"+b); order != 0 {
		return order
	}
	return strings.Compare(a, b)
}

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
