package repository

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // registers the "pgx5://" driver
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/AndreiDarashkou/firm-payments/migrations"
)

// MigrateSchema applies all pending up-migrations embedded in the binary.
// golang-migrate holds a Postgres advisory lock while migrating, so several
// instances starting at once is safe: one migrates, the others wait and find nothing to do.
func MigrateSchema(databaseURL string) error {
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("open migrations: %w", err)
	}

	m, err := migrate.NewWithSourceInstance("iofs", src, toMigrateURL(databaseURL))
	if err != nil {
		return fmt.Errorf("init migrate: %w", err)
	}
	defer m.Close()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}

// toMigrateURL turns the app's DATABASE_URL into one the migrate driver accepts: the pgx5://
// scheme, and without pgxpool's pool_* settings, which a plain pgx connection would send to
// Postgres as unknown runtime parameters (FATAL: unrecognized configuration parameter).
func toMigrateURL(databaseURL string) string {
	for _, scheme := range []string{"postgres://", "postgresql://"} {
		if rest, ok := strings.CutPrefix(databaseURL, scheme); ok {
			databaseURL = "pgx5://" + rest
			break
		}
	}
	base, query, hasQuery := strings.Cut(databaseURL, "?")
	if !hasQuery {
		return databaseURL
	}
	params := slices.DeleteFunc(strings.Split(query, "&"), func(param string) bool {
		return strings.HasPrefix(param, "pool_")
	})
	if len(params) == 0 {
		return base
	}
	return base + "?" + strings.Join(params, "&")
}
