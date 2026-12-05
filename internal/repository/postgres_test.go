package repository

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

// startPostgres runs a throwaway Postgres in Docker and returns its URL.
// DB-backed tests are skipped with `go test -short` (see `make test-unit`).
func startPostgres(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("needs Docker: skipped in -short mode")
	}

	ctx := context.Background()
	ctr, err := postgres.Run(ctx, "postgres:18-alpine",
		postgres.WithDatabase("payments"),
		postgres.WithUsername("payments"),
		postgres.WithPassword("payments"),
		postgres.BasicWaitStrategies(),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}

	url, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	return url
}

func TestMigrateAndSeed(t *testing.T) {
	url := startPostgres(t)
	ctx := context.Background()

	// Second run must be a no-op (ErrNoChange is swallowed).
	for range 2 {
		if err := Migrate(url); err != nil {
			t.Fatalf("Migrate: %v", err)
		}
	}

	pool, err := NewPool(ctx, url)
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(pool.Close)

	seed, err := os.ReadFile("../../deploy/seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Seeding twice must not fail or duplicate rows.
	for range 2 {
		if _, err := pool.Exec(ctx, string(seed)); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	var count, total int64
	if err := pool.QueryRow(ctx, `SELECT count(*), sum(balance_cents) FROM firms`).Scan(&count, &total); err != nil {
		t.Fatal(err)
	}
	if count != 3 || total != 5000000+50000+200000 {
		t.Fatalf("firms: count=%d total=%d, want 3 and 5250000", count, total)
	}

	// The identity sequence must have moved past the seeded ids.
	var newID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO firms (name, uuid) VALUES ('New Firm', 'new-uuid') RETURNING id`).Scan(&newID); err != nil {
		t.Fatalf("insert firm without id: %v", err)
	}
	if newID != 4 {
		t.Errorf("new firm id = %d, want 4", newID)
	}
}

func TestSchemaConstraints(t *testing.T) {
	url := startPostgres(t)
	ctx := context.Background()
	if err := Migrate(url); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	pool, err := NewPool(ctx, url)
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(pool.Close)

	mustExec(t, pool, `INSERT INTO firms (id, name, balance_cents, uuid) VALUES (1, 'A', 100, 'a'), (2, 'B', 0, 'b')`)

	tests := []struct {
		name       string
		sql        string
		constraint string
	}{
		{"negative balance", `UPDATE firms SET balance_cents = -1 WHERE id = 1`, "firms_balance_non_negative"},
		{"duplicate uuid", `INSERT INTO firms (id, name, uuid) VALUES (3, 'C', 'a')`, "firms_uuid_key"},
		{"zero amount", `INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 2, 0, 'x')`, "payments_amount_positive"},
		{"payer is payee", `INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 1, 10, 'x')`, "payments_payer_not_payee"},
		{"unknown payee", `INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 99, 10, 'x')`, "payments_payee_firm_id_fkey"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, tt.sql)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) {
				t.Fatalf("err = %v, want a Postgres error", err)
			}
			if pgErr.ConstraintName != tt.constraint {
				t.Errorf("violated constraint = %q, want %q", pgErr.ConstraintName, tt.constraint)
			}
		})
	}

	mustExec(t, pool, `INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 2, 10, 'ok')`)
}

func TestMigrateURL(t *testing.T) {
	tests := map[string]string{
		"postgres://u:p@h:5432/db?sslmode=disable": "pgx5://u:p@h:5432/db?sslmode=disable",
		"postgresql://u@h/db":                      "pgx5://u@h/db",
		"pgx5://u@h/db":                            "pgx5://u@h/db",
	}
	for in, want := range tests {
		if got := migrateURL(in); got != want {
			t.Errorf("migrateURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func mustExec(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}
