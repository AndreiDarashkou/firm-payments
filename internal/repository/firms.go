package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
)

// SQLSTATE codes we map to domain errors.
const pgUniqueViolation = "23505"

// firmColumns is the column list every firm query selects; scanFirm reads it back.
const firmColumns = `id, uuid, name, balance_cents`

// Firms stores firms in Postgres.
type Firms struct {
	pool *pgxpool.Pool
}

// NewFirms returns a firm repository on top of pool.
func NewFirms(pool *pgxpool.Pool) *Firms {
	return &Firms{pool: pool}
}

// Create inserts f (its ID is ignored) and returns it with the assigned ID.
func (r *Firms) Create(ctx context.Context, f domain.Firm) (domain.Firm, error) {
	err := r.pool.QueryRow(ctx,
		`INSERT INTO firms (name, balance_cents, uuid) VALUES ($1, $2, $3) RETURNING id`,
		f.Name, f.BalanceCents, f.UUID,
	).Scan(&f.ID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation && pgErr.ConstraintName == "firms_uuid_key" {
			return domain.Firm{}, domain.ErrAlreadyExists
		}
		return domain.Firm{}, fmt.Errorf("insert firm: %w", err)
	}
	return f, nil
}

// GetByUUID returns the firm with the given uuid or domain.ErrNotFound.
func (r *Firms) GetByUUID(ctx context.Context, uuid string) (domain.Firm, error) {
	f, err := scanFirm(r.pool.QueryRow(ctx, `SELECT `+firmColumns+` FROM firms WHERE uuid = $1`, uuid))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Firm{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Firm{}, fmt.Errorf("select firm: %w", err)
	}
	return f, nil
}

// FindByUUIDs returns the firms that exist among uuids, in any order; unknown uuids are skipped.
func (r *Firms) FindByUUIDs(ctx context.Context, uuids []string) ([]domain.Firm, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+firmColumns+` FROM firms WHERE uuid = ANY($1)`, uuids)
	if err != nil {
		return nil, fmt.Errorf("select firms: %w", err)
	}
	firms, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Firm, error) {
		return scanFirm(row)
	})
	if err != nil {
		return nil, fmt.Errorf("scan firms: %w", err)
	}
	return firms, nil
}

// scanFirm reads one row selected with firmColumns.
func scanFirm(row pgx.Row) (domain.Firm, error) {
	var f domain.Firm
	err := row.Scan(&f.ID, &f.UUID, &f.Name, &f.BalanceCents)
	return f, err
}
