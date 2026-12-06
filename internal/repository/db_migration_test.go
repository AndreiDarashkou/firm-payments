package repository

import (
	"context"
	"os"
	"testing"
)

func TestMigrateAndSeed(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()

	// TestMain already migrated: running again must be a no-op (ErrNoChange is swallowed).
	// The pool setting is in the URL as in docker-compose: migrate must not pass it to Postgres.
	if err := MigrateSchema(testDBURL + "&pool_max_conns=10"); err != nil {
		t.Fatalf("MigrateSchema: %v", err)
	}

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

func TestToMigrateURL(t *testing.T) {
	tests := map[string]string{
		"postgres://u:p@h:5432/db?sslmode=disable": "pgx5://u:p@h:5432/db?sslmode=disable",
		"postgresql://u@h/db":                      "pgx5://u@h/db",
		"pgx5://u@h/db":                            "pgx5://u@h/db",
		// pool_* settings are for pgxpool only; other parameters keep their order.
		"postgres://u@h/db?pool_max_conns=10":                                      "pgx5://u@h/db",
		"postgres://u@h/db?sslmode=disable&pool_max_conns=10&application_name=app": "pgx5://u@h/db?sslmode=disable&application_name=app",
	}
	for in, want := range tests {
		if got := toMigrateURL(in); got != want {
			t.Errorf("toMigrateURL(%q) = %q, want %q", in, got, want)
		}
	}
}
