package migrations

import (
	"embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

//go:embed *.sql
var files embed.FS

func Up(databaseURL string) (err error) {
	source, err := iofs.New(files, ".")
	if err != nil {
		return fmt.Errorf("load embedded migrations: %w", err)
	}

	// golang-migrate uses a separate URL scheme for its pgx v5 adapter.
	scheme, address, _ := strings.Cut(databaseURL, "://")
	if scheme != "postgres" && scheme != "postgresql" {
		return errors.New("DATABASE_URL must start with postgres:// or postgresql://")
	}
	migrator, err := migrate.NewWithSourceInstance("iofs", source, "pgx5://"+address)
	if err != nil {
		return fmt.Errorf("open migration database: %w", err)
	}
	defer func() {
		sourceErr, dbErr := migrator.Close()
		err = errors.Join(err, sourceErr, dbErr)
	}()
	migrator.LockTimeout = 10 * time.Second
	if err := migrator.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}
