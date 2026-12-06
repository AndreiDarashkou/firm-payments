package repository

import (
	"context"
	"flag"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

// One Postgres container serves the whole package; set up in TestMain.
var (
	testDBURL string
	testPool  *pgxpool.Pool
)

func TestMain(m *testing.M) {
	flag.Parse() // testing.Short() needs parsed flags
	if testing.Short() {
		os.Exit(m.Run()) // DB tests skip themselves via openTestDB
	}

	cleanup, err := setupPostgres()
	if err != nil {
		fmt.Fprintln(os.Stderr, "setup postgres:", err)
		cleanup()
		os.Exit(1)
	}
	code := m.Run()
	cleanup()
	os.Exit(code)
}

func setupPostgres() (cleanup func(), err error) {
	ctx := context.Background()
	ctr, err := postgres.Run(ctx, "postgres:18-alpine",
		postgres.WithDatabase("payments"),
		postgres.WithUsername("payments"),
		postgres.WithPassword("payments"),
		postgres.BasicWaitStrategies(),
	)
	cleanup = func() {
		if testPool != nil {
			testPool.Close()
		}
		_ = testcontainers.TerminateContainer(ctr)
	}
	if err != nil {
		return cleanup, err
	}

	if testDBURL, err = ctr.ConnectionString(ctx, "sslmode=disable"); err != nil {
		return cleanup, err
	}
	if err = MigrateSchema(testDBURL); err != nil {
		return cleanup, err
	}
	testPool, err = NewPool(ctx, testDBURL)
	return cleanup, err
}

// openTestDB returns the shared pool with all tables emptied and ids restarted.
// Tests using it must not run in parallel (no t.Parallel).
// It skips the test in -short mode (no Docker).
func openTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("needs Docker: skipped in -short mode")
	}
	if _, err := testPool.Exec(context.Background(), `TRUNCATE payments, payment_batches, firms RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return testPool
}

func mustExec(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}
