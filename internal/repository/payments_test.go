package repository

import (
	"context"
	"errors"
	"maps"
	"testing"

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
		Payer:      domain.Firm{ID: 1, UUID: "pinecrest", Name: "Pinecrest CPA Group", BalanceCents: 5000000, Version: 0},
		TotalCents: 1325125,
		Payments: []domain.Payment{
			{PayerFirmID: 1, PayeeFirmID: 3, AmountCents: 625000, Description: "Q3 advisory"},
			{PayerFirmID: 1, PayeeFirmID: 3, AmountCents: 580050, Description: "Q4 advisory"},
			{PayerFirmID: 1, PayeeFirmID: 2, AmountCents: 120075, Description: "Bookkeeping"},
		},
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
		`SELECT id, payer_firm_id, payee_firm_id, amount_cents, description FROM payments ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var payments []domain.Payment
	for rows.Next() {
		var p domain.Payment
		if err := rows.Scan(&p.ID, &p.PayerFirmID, &p.PayeeFirmID, &p.AmountCents, &p.Description); err != nil {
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

	if err := NewPayments(pool).CreateBatch(context.Background(), sampleBatch()); err != nil {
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
		want[i].ID = int64(i + 1)
		if got[i] != want[i] {
			t.Errorf("payment %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestPayments_CreateBatch_StaleVersionChangesNothing(t *testing.T) {
	pool := openTestDB(t)
	seedSampleFirms(t, pool)
	// Another request debited the payer after our read: version moved on to 1.
	mustExec(t, pool, `UPDATE firms SET balance_cents = balance_cents - 100, version = version + 1 WHERE id = 1`)
	before := readFirmStates(t, pool)

	err := NewPayments(pool).CreateBatch(context.Background(), sampleBatch()) // read at version 0
	if !errors.Is(err, domain.ErrConcurrentUpdate) {
		t.Fatalf("err = %v, want ErrConcurrentUpdate", err)
	}
	assertNothingChanged(t, pool, before)
}

func TestPayments_CreateBatch_DatabaseRejectsOverdraft(t *testing.T) {
	pool := openTestDB(t)
	seedSampleFirms(t, pool)
	before := readFirmStates(t, pool)

	// The version matches but the total exceeds the balance (a bug in the caller's check):
	// the CHECK constraint must still stop it, and the whole transaction must roll back.
	batch := sampleBatch()
	batch.TotalCents = 5000001
	batch.Payments = []domain.Payment{{PayerFirmID: 1, PayeeFirmID: 2, AmountCents: 5000001, Description: "too much"}}

	err := NewPayments(pool).CreateBatch(context.Background(), batch)
	if !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	assertNothingChanged(t, pool, before)
}

func TestPayments_CreateBatch_SecondBatchWithSameReadFails(t *testing.T) {
	pool := openTestDB(t)
	seedSampleFirms(t, pool)
	repo := NewPayments(pool)

	if err := repo.CreateBatch(context.Background(), sampleBatch()); err != nil {
		t.Fatalf("first CreateBatch: %v", err)
	}
	// Same payer snapshot (version 0) again: a lost update unless the version check works.
	if err := repo.CreateBatch(context.Background(), sampleBatch()); !errors.Is(err, domain.ErrConcurrentUpdate) {
		t.Fatalf("second CreateBatch err = %v, want ErrConcurrentUpdate", err)
	}
	if n := len(readPayments(t, pool)); n != 3 {
		t.Errorf("stored %d payments, want 3 (first batch only)", n)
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
