package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestSchemaConstraints(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()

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
