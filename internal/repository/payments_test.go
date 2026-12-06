package repository

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
)

// seedSampleFirms inserts the firms from the assignment: Pinecrest (1), Lopez (2), Nair (3).
func seedSampleFirms(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	mustExec(t, pool, `INSERT INTO firms (id, name, balance_cents, uuid) VALUES
		(1, 'Pinecrest CPA Group', 5000000, 'pinecrest'),
		(2, 'Lopez Bookkeeping', 50000, 'lopez'),
		(3, 'Nair Tax Services', 200000, 'nair')`)
}

// sampleBatch is the request from the assignment, with the payer as stored after seeding.
func sampleBatch() domain.PaymentBatch {
	return domain.PaymentBatch{
		Payer:      domain.Firm{ID: 1, UUID: "pinecrest", Name: "Pinecrest CPA Group", BalanceCents: 5000000},
		TotalCents: 1325125,
		Payments: []domain.Payment{
			{PayerFirmID: 1, PayeeFirmID: 3, AmountCents: 625000, Description: "Q3 advisory"},
			{PayerFirmID: 1, PayeeFirmID: 3, AmountCents: 580050, Description: "Q4 advisory"},
			{PayerFirmID: 1, PayeeFirmID: 2, AmountCents: 120075, Description: "Bookkeeping"},
		},
		RequestHash: []byte("sample"),
	}
}

type firmState struct {
	balanceCents int64
	version      int64
}

// readFirmStates returns balance and version of every firm by id.
func readFirmStates(t *testing.T, pool *pgxpool.Pool) map[int64]firmState {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT id, balance_cents, version FROM firms`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	states := map[int64]firmState{}
	for rows.Next() {
		var id int64
		var s firmState
		if err := rows.Scan(&id, &s.balanceCents, &s.version); err != nil {
			t.Fatal(err)
		}
		states[id] = s
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return states
}

func readPayments(t *testing.T, pool *pgxpool.Pool) []domain.Payment {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT payer_firm_id, payee_firm_id, amount_cents, description FROM payments ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var payments []domain.Payment
	for rows.Next() {
		var p domain.Payment
		if err := rows.Scan(&p.PayerFirmID, &p.PayeeFirmID, &p.AmountCents, &p.Description); err != nil {
			t.Fatal(err)
		}
		payments = append(payments, p)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return payments
}

func TestPayments_CreateBatch_Sample(t *testing.T) {
	pool := openTestDB(t)
	seedSampleFirms(t, pool)

	if _, err := NewPayments(pool).CreateBatch(context.Background(), sampleBatch()); err != nil {
		t.Fatalf("CreateBatch: %v", err)
	}

	// Expected balances from the assignment: 36748.75 / 1700.75 / 14050.50.
	wantStates := map[int64]firmState{
		1: {balanceCents: 3674875, version: 1},
		2: {balanceCents: 170075, version: 1},
		3: {balanceCents: 1405050, version: 1}, // two payments to Nair: one balance change
	}
	if got := readFirmStates(t, pool); !maps.Equal(got, wantStates) {
		t.Errorf("firms = %+v, want %+v", got, wantStates)
	}

	got := readPayments(t, pool)
	want := sampleBatch().Payments
	if len(got) != len(want) {
		t.Fatalf("stored %d payments, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("payment %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestPayments_CreateBatch_ChecksCurrentBalanceNotTheOneRead(t *testing.T) {
	pool := openTestDB(t)
	seedSampleFirms(t, pool)
	// Another request spent most of the payer's money after the service read 50000.00.
	mustExec(t, pool, `UPDATE firms SET balance_cents = 1325124, version = version + 1 WHERE id = 1`)
	before := readFirmStates(t, pool)

	_, err := NewPayments(pool).CreateBatch(context.Background(), sampleBatch()) // total 1325125
	if !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	assertNothingChanged(t, pool, before)
}

func TestPayments_CreateBatch_ExactBalanceIsEnough(t *testing.T) {
	pool := openTestDB(t)
	seedSampleFirms(t, pool)
	mustExec(t, pool, `UPDATE firms SET balance_cents = 1325125 WHERE id = 1`)

	if _, err := NewPayments(pool).CreateBatch(context.Background(), sampleBatch()); err != nil {
		t.Fatalf("CreateBatch: %v", err)
	}
	if got := readFirmStates(t, pool)[1].balanceCents; got != 0 {
		t.Errorf("payer balance = %d, want 0", got)
	}
}

func TestPayments_CreateBatch_RepeatedBatchUsesUpdatedBalance(t *testing.T) {
	pool := openTestDB(t)
	seedSampleFirms(t, pool)
	repo := NewPayments(pool)

	// The same payer snapshot (balance 50000.00) used three times: without the check in the
	// UPDATE the third batch would overdraw (3 × 13251.25 = 39753.75 fits, the 4th doesn't).
	for i := range 3 {
		if _, err := repo.CreateBatch(context.Background(), sampleBatch()); err != nil {
			t.Fatalf("CreateBatch #%d: %v", i+1, err)
		}
	}
	if _, err := repo.CreateBatch(context.Background(), sampleBatch()); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Fatalf("CreateBatch #4 err = %v, want ErrInsufficientFunds", err)
	}
	wantStates := map[int64]firmState{
		1: {balanceCents: 5000000 - 3*1325125, version: 3},
		2: {balanceCents: 50000 + 3*120075, version: 3},
		3: {balanceCents: 200000 + 3*1205050, version: 3},
	}
	if got := readFirmStates(t, pool); !maps.Equal(got, wantStates) {
		t.Errorf("firms = %+v, want %+v", got, wantStates)
	}
	if n := len(readPayments(t, pool)); n != 9 {
		t.Errorf("stored %d payments, want 9 (three batches)", n)
	}
}

func assertNothingChanged(t *testing.T, pool *pgxpool.Pool, before map[int64]firmState) {
	t.Helper()
	if after := readFirmStates(t, pool); !maps.Equal(after, before) {
		t.Errorf("firms changed: before %+v, after %+v", before, after)
	}
	if n := len(readPayments(t, pool)); n != 0 {
		t.Errorf("stored %d payments, want 0", n)
	}
}

func TestPayments_CreateBatch_GivesUpWhenContextExpiresWhileWaitingForLock(t *testing.T) {
	pool := openTestDB(t)
	seedSampleFirms(t, pool)
	before := readFirmStates(t, pool)

	// Another transaction holds the payer's row lock and never lets go within the deadline.
	locker, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = locker.Rollback(context.Background()) }()
	if _, err := locker.Exec(context.Background(), `SELECT 1 FROM firms WHERE id = 1 FOR UPDATE`); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err = NewPayments(pool).CreateBatch(ctx, sampleBatch())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}

	if err := locker.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	assertNothingChanged(t, pool, before)
}
