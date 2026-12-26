package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/Max252t/SpecStore/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Postgres struct {
	db *pgxpool.Pool
}

func NewPostgres(db *pgxpool.Pool) *Postgres {
	return &Postgres{db: db}
}

const serviceColumns = "id, name, coalesce(description, ''), coalesce(owner_team, ''), created_at"
const versionColumns = "version, content_hash, coalesce(changelog, ''), coalesce(created_by, ''), created_at"

func (p *Postgres) CreateService(ctx context.Context, input domain.ServiceInput) (domain.Service, error) {
	record, err := scanService(p.db.QueryRow(ctx, `
		INSERT INTO services (name, description, owner_team)
		VALUES ($1, $2, $3)
		RETURNING `+serviceColumns, input.Name, input.Description, input.OwnerTeam))
	return record, databaseError("create service", err)
}

func (p *Postgres) Services(ctx context.Context, limit, offset int) ([]domain.Service, error) {
	rows, err := p.db.Query(ctx, `
		SELECT `+serviceColumns+` FROM services
		WHERE deleted_at IS NULL
		ORDER BY name LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, databaseError("list services", err)
	}
	records, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Service, error) {
		return scanService(row)
	})
	return records, databaseError("read services", err)
}

func (p *Postgres) Service(ctx context.Context, name string) (domain.Service, error) {
	record, err := scanService(p.db.QueryRow(ctx, "SELECT "+serviceColumns+`
		FROM services WHERE name = $1 AND deleted_at IS NULL`, name))
	return record, databaseError("read service", err)
}

func (p *Postgres) UpdateService(ctx context.Context, name string, patch domain.ServicePatch) (domain.Service, error) {
	record, err := scanService(p.db.QueryRow(ctx, `
		UPDATE services SET description = coalesce($2, description), owner_team = coalesce($3, owner_team)
		WHERE name = $1 AND deleted_at IS NULL
		RETURNING `+serviceColumns, name, patch.Description, patch.OwnerTeam))
	return record, databaseError("update service", err)
}

func (p *Postgres) DeleteService(ctx context.Context, name string) error {
	tag, err := p.db.Exec(ctx, "UPDATE services SET deleted_at = now() WHERE name = $1 AND deleted_at IS NULL", name)
	if err != nil {
		return databaseError("delete service", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (p *Postgres) InsertSpec(ctx context.Context, name string, spec domain.Spec) (domain.Version, error) {
	// Lock the active service until the insert commits so its soft deletion cannot race the upload.
	record, err := scanVersion(p.db.QueryRow(ctx, `
		WITH active_service AS (
			SELECT id FROM services WHERE name = $1 AND deleted_at IS NULL FOR SHARE
		)
		INSERT INTO spec_versions (service_id, version, raw_content, normalized, content_hash, changelog, created_by)
		SELECT id, $2, $3, $4, $5, $6, $7 FROM active_service
		RETURNING `+versionColumns, name, spec.Metadata.Version, spec.Raw, spec.Normalized,
		spec.Metadata.ContentHash, spec.Metadata.Changelog, spec.Metadata.CreatedBy))
	return record, databaseError("store specification", err)
}

const versionOrder = `specstore_semver_key(version) COLLATE "C" DESC, version COLLATE "C" DESC`

func (p *Postgres) Versions(ctx context.Context, serviceID int64, limit, offset int) ([]domain.Version, error) {
	rows, err := p.db.Query(ctx, "SELECT "+versionColumns+` FROM spec_versions
		WHERE service_id = $1 ORDER BY `+versionOrder+` LIMIT NULLIF($2::bigint, 0) OFFSET $3`, serviceID, limit, offset)
	if err != nil {
		return nil, databaseError("list specification versions", err)
	}
	records, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Version, error) {
		return scanVersion(row)
	})
	return records, databaseError("read specification versions", err)
}

const activeVersion = `
	FROM spec_versions v JOIN services s ON s.id = v.service_id
	WHERE s.name = $1 AND s.deleted_at IS NULL AND v.version = $2`

func (p *Postgres) SpecContent(ctx context.Context, serviceName, version string, normalized bool) ([]byte, error) {
	column := "v.raw_content"
	if normalized {
		column = "v.normalized"
	}
	var data []byte
	err := p.db.QueryRow(ctx, "SELECT "+column+activeVersion, serviceName, version).Scan(&data)
	return data, databaseError("read specification", err)
}

func (p *Postgres) CheckVersion(ctx context.Context, serviceName, version string) error {
	var exists int
	err := p.db.QueryRow(ctx, "SELECT 1"+activeVersion, serviceName, version).Scan(&exists)
	return databaseError("check specification version", err)
}

func (p *Postgres) Documentation(ctx context.Context) ([]domain.DocumentedService, error) {
	rows, err := p.db.Query(ctx, `
		SELECT s.name, coalesce(s.description, ''), coalesce((
			SELECT version FROM spec_versions WHERE service_id = s.id ORDER BY `+versionOrder+` LIMIT 1
		), '')
		FROM services s WHERE s.deleted_at IS NULL ORDER BY s.name`)
	if err != nil {
		return nil, databaseError("list documented services", err)
	}
	records, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.DocumentedService, error) {
		var record domain.DocumentedService
		err := row.Scan(&record.Name, &record.Description, &record.LatestVersion)
		return record, err
	})
	return records, databaseError("read documented services", err)
}

func (p *Postgres) ActiveKey(ctx context.Context, hash string) (string, error) {
	var actor string
	err := p.db.QueryRow(ctx, "SELECT id::text FROM api_keys WHERE key_hash = $1 AND is_active", hash).Scan(&actor)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrUnauthorized
	}
	return actor, databaseError("authenticate API key", err)
}

func (p *Postgres) InsertKey(ctx context.Context, name, hash string) error {
	_, err := p.db.Exec(ctx, "INSERT INTO api_keys (name, key_hash) VALUES ($1, $2)", name, hash)
	return databaseError("create API key", err)
}

func scanService(row pgx.Row) (domain.Service, error) {
	var record domain.Service
	err := row.Scan(&record.ID, &record.Name, &record.Description, &record.OwnerTeam, &record.CreatedAt)
	return record, err
}

func scanVersion(row pgx.Row) (domain.Version, error) {
	var record domain.Version
	err := row.Scan(&record.Version, &record.ContentHash, &record.Changelog, &record.CreatedBy, &record.CreatedAt)
	return record, err
}

func databaseError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return domain.ErrConflict
	}
	return fmt.Errorf("%s: %w", operation, err)
}
