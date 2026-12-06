package repository

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
)

// Payments stores payments in Postgres.
type Payments struct {
	pool *pgxpool.Pool
}

// NewPayments returns a payment repository on top of pool.
func NewPayments(pool *pgxpool.Pool) *Payments {
	return &Payments{pool: pool}
}

// CreateBatch stores a payment batch in one transaction: all or nothing. It records the batch,
// debits the payer, credits the payees and inserts the payments.
//
// The payer is debited only if its current balance covers batch.TotalCents; otherwise it
// returns domain.ErrInsufficientFunds and changes nothing. The UPDATE locks the row, so the
// check and the debit are atomic even across app instances (ADR 0004). Balance changes are
// applied in firm id order, so concurrent batches lock rows in the same order and can't
// deadlock (A pays B while B pays A).
//
// Idempotency (ADR 0007): if the payer already stored a batch with batch.IdempotencyKey, nothing
// changes and it reports replayed = true when the stored request hash matches, or
// domain.ErrIdempotencyKeyReused when it doesn't. The batch row is inserted before any firm row
// is locked: a concurrent request with the same key waits on the unique index, holding no
// firm locks, until the first one commits (it becomes a replay) or rolls back (it runs).
func (r *Payments) CreateBatch(ctx context.Context, batch domain.PaymentBatch) (replayed bool, err error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin transaction: %w", err)
	}
	// Rollback after a successful Commit is a no-op, so this covers every early return.
	defer func() { _ = tx.Rollback(ctx) }()

	batchID, inserted, err := insertBatch(ctx, tx, batch)
	if err != nil {
		return false, err
	}
	if !inserted {
		return true, checkStoredRequestHash(ctx, tx, batch)
	}
	if err := applyBalanceChanges(ctx, tx, batch); err != nil {
		return false, err
	}
	if err := insertPayments(ctx, tx, batchID, batch); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	return false, nil
}

// insertBatch records the batch and returns its id. inserted is false if the payer has already
// stored a batch with the same idempotency key (only possible with a non-empty key).
func insertBatch(ctx context.Context, tx pgx.Tx, batch domain.PaymentBatch) (batchID int64, inserted bool, err error) {
	var key *string // NULL without a key: NULLs never conflict
	if batch.IdempotencyKey != "" {
		key = &batch.IdempotencyKey
	}
	err = tx.QueryRow(ctx, `INSERT INTO payment_batches (payer_firm_id, idempotency_key, request_hash)
		VALUES ($1, $2, $3)
		ON CONFLICT ON CONSTRAINT payment_batches_payer_key_unique DO NOTHING
		RETURNING id`,
		batch.Payer.ID, key, batch.RequestHash).Scan(&batchID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return 0, false, nil
	case err != nil:
		return 0, false, fmt.Errorf("insert payment batch: %w", err)
	}
	return batchID, true, nil
}

// checkStoredRequestHash compares the request hash stored with the payer's idempotency key with
// batch's. A new statement in READ COMMITTED sees the row the conflicting transaction committed.
func checkStoredRequestHash(ctx context.Context, tx pgx.Tx, batch domain.PaymentBatch) error {
	var storedHash []byte
	err := tx.QueryRow(ctx, `SELECT request_hash FROM payment_batches
		WHERE payer_firm_id = $1 AND idempotency_key = $2`,
		batch.Payer.ID, batch.IdempotencyKey).Scan(&storedHash)
	if err != nil {
		return fmt.Errorf("select stored payment batch: %w", err)
	}
	if !bytes.Equal(storedHash, batch.RequestHash) {
		return domain.ErrIdempotencyKeyReused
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
// Every change increments version (a change counter, not checked by anyone: ADR 0004).
func applyBalanceChanges(ctx context.Context, tx pgx.Tx, batch domain.PaymentBatch) error {
	changes := toBalanceChanges(batch)
	queue := &pgx.Batch{}
	for _, c := range changes {
		if c.firmID == batch.Payer.ID {
			queue.Queue(`UPDATE firms SET balance_cents = balance_cents - $2, version = version + 1
				WHERE id = $1 AND balance_cents >= $2`, c.firmID, batch.TotalCents)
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
			return fmt.Errorf("update balance of firm %d: %w", c.firmID, err)
		}
		if tag.RowsAffected() == 0 {
			// Firms are never deleted and the service has just read them, so a missing row
			// means the payer's balance condition failed.
			if c.firmID == batch.Payer.ID {
				return domain.ErrInsufficientFunds
			}
			return fmt.Errorf("update balance of firm %d: firm not found", c.firmID)
		}
	}
	return results.Close()
}

// insertPayments inserts all payments of the batch with one statement: arrays unnested into rows.
func insertPayments(ctx context.Context, tx pgx.Tx, batchID int64, batch domain.PaymentBatch) error {
	n := len(batch.Payments)
	payeeIDs, amounts, descriptions := make([]int64, n), make([]int64, n), make([]string, n)
	for i, p := range batch.Payments {
		payeeIDs[i], amounts[i], descriptions[i] = p.PayeeFirmID, p.AmountCents, p.Description
	}
	_, err := tx.Exec(ctx, `INSERT INTO payments (batch_id, payer_firm_id, payee_firm_id, amount_cents, description)
		SELECT $1, $2, payee_firm_id, amount_cents, description
		FROM unnest($3::bigint[], $4::bigint[], $5::text[]) AS t (payee_firm_id, amount_cents, description)`,
		batchID, batch.Payer.ID, payeeIDs, amounts, descriptions)
	if err != nil {
		return fmt.Errorf("insert payments: %w", err)
	}
	return nil
}
