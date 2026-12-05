package repository

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
)

const pgCheckViolation = "23514"

// Payments stores payments in Postgres.
type Payments struct {
	pool *pgxpool.Pool
}

// NewPayments returns a payment repository on top of pool.
func NewPayments(pool *pgxpool.Pool) *Payments {
	return &Payments{pool: pool}
}

// CreateBatch inserts the payments, debits the payer and credits the payees in one transaction:
// all or nothing.
//
// The payer is debited only if its version is still batch.Payer.Version (optimistic lock);
// otherwise it returns domain.ErrConcurrentUpdate. Balance changes are applied in firm id order,
// so concurrent batches lock rows in the same order and can't deadlock (A pays B while B pays A).
// The firms_balance_non_negative constraint is the last line of defence: a violation is
// reported as domain.ErrInsufficientFunds.
func (r *Payments) CreateBatch(ctx context.Context, batch domain.PaymentBatch) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	// Rollback after a successful Commit is a no-op, so this covers every early return.
	defer func() { _ = tx.Rollback(ctx) }()

	if err := applyBalanceChanges(ctx, tx, batch); err != nil {
		return err
	}
	if err := insertPayments(ctx, tx, batch); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// balanceChange is the net change of one firm's balance within a batch.
type balanceChange struct {
	firmID     int64
	deltaCents int64
}

// toBalanceChanges nets the batch per firm (payer: -total, each payee: + sum of its payments)
// and sorts the result by firm id: the global lock order.
func toBalanceChanges(batch domain.PaymentBatch) []balanceChange {
	deltas := map[int64]int64{batch.Payer.ID: -batch.TotalCents}
	for _, p := range batch.Payments {
		deltas[p.PayeeFirmID] += p.AmountCents
	}
	changes := make([]balanceChange, 0, len(deltas))
	for id, delta := range deltas {
		changes = append(changes, balanceChange{firmID: id, deltaCents: delta})
	}
	slices.SortFunc(changes, func(a, b balanceChange) int { return cmp.Compare(a.firmID, b.firmID) })
	return changes
}

// applyBalanceChanges sends all balance updates in one round trip (pgx.Batch), in firm id order.
func applyBalanceChanges(ctx context.Context, tx pgx.Tx, batch domain.PaymentBatch) error {
	changes := toBalanceChanges(batch)
	queue := &pgx.Batch{}
	for _, c := range changes {
		if c.firmID == batch.Payer.ID {
			queue.Queue(`UPDATE firms SET balance_cents = balance_cents + $2, version = version + 1
				WHERE id = $1 AND version = $3`, c.firmID, c.deltaCents, batch.Payer.Version)
		} else {
			queue.Queue(`UPDATE firms SET balance_cents = balance_cents + $2, version = version + 1
				WHERE id = $1`, c.firmID, c.deltaCents)
		}
	}

	results := tx.SendBatch(ctx, queue)
	defer results.Close()
	for _, c := range changes {
		tag, err := results.Exec()
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == pgCheckViolation && pgErr.ConstraintName == "firms_balance_non_negative" {
				return domain.ErrInsufficientFunds
			}
			return fmt.Errorf("update balance of firm %d: %w", c.firmID, err)
		}
		if tag.RowsAffected() == 0 {
			if c.firmID == batch.Payer.ID {
				return domain.ErrConcurrentUpdate
			}
			return fmt.Errorf("update balance of firm %d: firm not found", c.firmID)
		}
	}
	return results.Close()
}

// insertPayments inserts all payments with one statement: arrays unnested into rows.
func insertPayments(ctx context.Context, tx pgx.Tx, batch domain.PaymentBatch) error {
	n := len(batch.Payments)
	payeeIDs, amounts, descriptions := make([]int64, n), make([]int64, n), make([]string, n)
	for i, p := range batch.Payments {
		payeeIDs[i], amounts[i], descriptions[i] = p.PayeeFirmID, p.AmountCents, p.Description
	}
	_, err := tx.Exec(ctx, `INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description)
		SELECT $1, payee_firm_id, amount_cents, description
		FROM unnest($2::bigint[], $3::bigint[], $4::text[]) AS t (payee_firm_id, amount_cents, description)`,
		batch.Payer.ID, payeeIDs, amounts, descriptions)
	if err != nil {
		return fmt.Errorf("insert payments: %w", err)
	}
	return nil
}
