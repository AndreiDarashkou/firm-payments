package repository

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
)

// Concurrency tests of CreateBatch on real Postgres (ADR 0004). Every goroutine waits on a
// shared start signal so the transactions really overlap. Run them repeatedly with
// go test ./internal/repository -run Concurrent -count=20.

// seedFirms inserts firms with ids 1..len(balances) and the given balances in cents.
func seedFirms(t *testing.T, pool *pgxpool.Pool, balances ...int64) {
	t.Helper()
	for i, balance := range balances {
		id := i + 1
		mustExec(t, pool, fmt.Sprintf(`INSERT INTO firms (id, name, balance_cents, uuid) VALUES (%d, 'Firm %d', %d, 'uuid-%d')`,
			id, id, balance, id))
	}
}

// transfer is a one-payment batch; the payer snapshot carries no balance, as the store must
// not rely on it.
func transfer(payerID, payeeID, amountCents int64) domain.PaymentBatch {
	return domain.PaymentBatch{
		Payer:       domain.Firm{ID: payerID},
		TotalCents:  amountCents,
		Payments:    []domain.Payment{{PayerFirmID: payerID, PayeeFirmID: payeeID, AmountCents: amountCents}},
		RequestHash: []byte("transfer"),
	}
}

// createConcurrently runs CreateBatch for all batches at once and returns their errors in order.
func createConcurrently(pool *pgxpool.Pool, batches []domain.PaymentBatch) []error {
	repo := NewPayments(pool)
	errs := make([]error, len(batches))
	runConcurrently(len(batches), func(i int) {
		_, errs[i] = repo.CreateBatch(context.Background(), batches[i])
	})
	return errs
}

// runConcurrently calls f(i) for i in [0, n) from n goroutines released at the same moment
// and waits for all of them.
func runConcurrently(n int, f func(i int)) {
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-start
			f(i)
		})
	}
	close(start)
	wg.Wait()
}

// countOutcomes splits errors into successes and insufficient funds; any other error fails the test.
func countOutcomes(t *testing.T, errs []error) (created, insufficient int) {
	t.Helper()
	for i, err := range errs {
		switch {
		case err == nil:
			created++
		case errors.Is(err, domain.ErrInsufficientFunds):
			insufficient++
		default:
			t.Errorf("batch %d: unexpected error %v", i, err)
		}
	}
	return created, insufficient
}

// assertMoneyConserved checks that the sum of all balances equals want and no balance is negative.
func assertMoneyConserved(t *testing.T, pool *pgxpool.Pool, want int64) {
	t.Helper()
	var total, negative int64
	err := pool.QueryRow(context.Background(),
		`SELECT COALESCE(SUM(balance_cents), 0), COUNT(*) FILTER (WHERE balance_cents < 0) FROM firms`).Scan(&total, &negative)
	if err != nil {
		t.Fatal(err)
	}
	if total != want {
		t.Errorf("sum of balances = %d, want %d", total, want)
	}
	if negative != 0 {
		t.Errorf("%d firms have a negative balance", negative)
	}
}

func TestPayments_CreateBatch_ConcurrentFromOnePayerNeverOverdraws(t *testing.T) {
	pool := openTestDB(t)
	seedFirms(t, pool, 100000, 0, 0) // payer has 1000.00

	// 20 requests of 200.00, alternating between two payees: exactly 5 fit.
	batches := make([]domain.PaymentBatch, 20)
	for i := range batches {
		batches[i] = transfer(1, int64(2+i%2), 20000)
	}
	created, insufficient := countOutcomes(t, createConcurrently(pool, batches))

	if created != 5 || insufficient != 15 {
		t.Errorf("created %d, insufficient funds %d; want 5 and 15", created, insufficient)
	}
	if got := readFirmStates(t, pool)[1].balanceCents; got != 0 {
		t.Errorf("payer balance = %d, want 0", got)
	}
	if n := len(readPayments(t, pool)); n != 5 {
		t.Errorf("stored %d payments, want 5", n)
	}
	assertMoneyConserved(t, pool, 100000)
}

func TestPayments_CreateBatch_ConcurrentOppositeDirectionsDoNotDeadlock(t *testing.T) {
	pool := openTestDB(t)
	seedFirms(t, pool, 100000, 100000)

	// A→B and B→A interleaved. Without a global lock order these deadlock; each side can
	// afford all of its own payments, so every batch must succeed.
	const perDirection = 25
	var batches []domain.PaymentBatch
	for range perDirection {
		batches = append(batches, transfer(1, 2, 300), transfer(2, 1, 100))
	}
	created, _ := countOutcomes(t, createConcurrently(pool, batches))

	if created != 2*perDirection {
		t.Errorf("created %d batches, want %d", created, 2*perDirection)
	}
	states := readFirmStates(t, pool)
	if want := int64(100000 - perDirection*300 + perDirection*100); states[1].balanceCents != want {
		t.Errorf("firm 1 balance = %d, want %d", states[1].balanceCents, want)
	}
	assertMoneyConserved(t, pool, 200000)
}

func TestPayments_CreateBatch_ConcurrentHotPayeeCanStillPay(t *testing.T) {
	pool := openTestDB(t)
	seedFirms(t, pool, 10000, 10000, 10000, 10000, 10000, 0) // firm 1 is the hot payee

	// Firms 2..5 pay firm 1 many times while firm 1 pays out to firm 6 in multi-payee batches.
	// Incoming money must not make firm 1's own payments fail (it did with the optimistic lock).
	var batches []domain.PaymentBatch
	for i := range 40 {
		batches = append(batches, transfer(int64(2+i%4), 1, 100))
	}
	for range 10 {
		batches = append(batches, domain.PaymentBatch{
			Payer:       domain.Firm{ID: 1},
			TotalCents:  500,
			RequestHash: []byte("hot payee"),
			Payments: []domain.Payment{
				{PayerFirmID: 1, PayeeFirmID: 6, AmountCents: 200},
				{PayerFirmID: 1, PayeeFirmID: 6, AmountCents: 300},
			},
		})
	}
	created, _ := countOutcomes(t, createConcurrently(pool, batches))

	if created != len(batches) {
		t.Errorf("created %d batches, want all %d", created, len(batches))
	}
	states := readFirmStates(t, pool)
	if want := int64(10000 + 40*100 - 10*500); states[1].balanceCents != want {
		t.Errorf("hot payee balance = %d, want %d", states[1].balanceCents, want)
	}
	if want := int64(10 * 500); states[6].balanceCents != want {
		t.Errorf("firm 6 balance = %d, want %d", states[6].balanceCents, want)
	}
	if n := len(readPayments(t, pool)); n != 40+20 {
		t.Errorf("stored %d payments, want 60", n)
	}
	assertMoneyConserved(t, pool, 50000)
}
