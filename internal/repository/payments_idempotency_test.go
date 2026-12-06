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

// Idempotency of CreateBatch on real Postgres (ADR 0007).

func sampleBatchWithKey(key string) domain.PaymentBatch {
	b := sampleBatch()
	b.IdempotencyKey = key
	return b
}

// countRows returns the number of rows in table.
func countRows(t *testing.T, pool *pgxpool.Pool, table string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPayments_CreateBatch_LinksPaymentsToTheirBatch(t *testing.T) {
	pool := openTestDB(t)
	seedSampleFirms(t, pool)
	repo := NewPayments(pool)

	for range 2 {
		if _, err := repo.CreateBatch(context.Background(), sampleBatch()); err != nil {
			t.Fatalf("CreateBatch: %v", err)
		}
	}

	// Two batches without a key (NULLs don't conflict), three payments each.
	rows, err := pool.Query(context.Background(), `SELECT b.idempotency_key IS NULL, COUNT(p.id)
		FROM payment_batches b JOIN payments p ON p.batch_id = b.id GROUP BY b.id ORDER BY b.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var batches int
	for rows.Next() {
		var keyIsNull bool
		var payments int
		if err := rows.Scan(&keyIsNull, &payments); err != nil {
			t.Fatal(err)
		}
		if !keyIsNull || payments != 3 {
			t.Errorf("batch %d: key is null %v, %d payments; want true and 3", batches+1, keyIsNull, payments)
		}
		batches++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if batches != 2 {
		t.Errorf("stored %d batches, want 2", batches)
	}
}

func TestPayments_CreateBatch_SameKeySameRequestIsReplayed(t *testing.T) {
	pool := openTestDB(t)
	seedSampleFirms(t, pool)
	repo := NewPayments(pool)

	replayed, err := repo.CreateBatch(context.Background(), sampleBatchWithKey("order-42"))
	if err != nil || replayed {
		t.Fatalf("first CreateBatch: replayed %v, err %v; want false, nil", replayed, err)
	}
	afterFirst := readFirmStates(t, pool)

	replayed, err = repo.CreateBatch(context.Background(), sampleBatchWithKey("order-42"))
	if err != nil || !replayed {
		t.Fatalf("second CreateBatch: replayed %v, err %v; want true, nil", replayed, err)
	}
	if got := readFirmStates(t, pool); !maps.Equal(got, afterFirst) {
		t.Errorf("firms changed on replay: before %+v, after %+v", afterFirst, got)
	}
	if n := len(readPayments(t, pool)); n != 3 {
		t.Errorf("stored %d payments, want 3 (one batch)", n)
	}
}

func TestPayments_CreateBatch_SameKeyDifferentRequestIsRejected(t *testing.T) {
	pool := openTestDB(t)
	seedSampleFirms(t, pool)
	repo := NewPayments(pool)

	if _, err := repo.CreateBatch(context.Background(), sampleBatchWithKey("order-42")); err != nil {
		t.Fatalf("first CreateBatch: %v", err)
	}
	afterFirst := readFirmStates(t, pool)

	other := sampleBatchWithKey("order-42")
	other.RequestHash = []byte("another request")
	if _, err := repo.CreateBatch(context.Background(), other); !errors.Is(err, domain.ErrIdempotencyKeyReused) {
		t.Fatalf("err = %v, want ErrIdempotencyKeyReused", err)
	}
	if got := readFirmStates(t, pool); !maps.Equal(got, afterFirst) {
		t.Errorf("firms changed: before %+v, after %+v", afterFirst, got)
	}
	if n := countRows(t, pool, "payment_batches"); n != 1 {
		t.Errorf("stored %d batches, want 1", n)
	}
}

func TestPayments_CreateBatch_KeysAreScopedToThePayer(t *testing.T) {
	pool := openTestDB(t)
	seedSampleFirms(t, pool)
	repo := NewPayments(pool)

	fromPinecrest := sampleBatchWithKey("order-42")
	fromNair := domain.PaymentBatch{
		Payer:          domain.Firm{ID: 3},
		TotalCents:     100,
		Payments:       []domain.Payment{{PayerFirmID: 3, PayeeFirmID: 2, AmountCents: 100}},
		IdempotencyKey: "order-42",
		RequestHash:    []byte("from nair"),
	}
	for _, b := range []domain.PaymentBatch{fromPinecrest, fromNair} {
		if replayed, err := repo.CreateBatch(context.Background(), b); err != nil || replayed {
			t.Fatalf("CreateBatch for payer %d: replayed %v, err %v; want false, nil", b.Payer.ID, replayed, err)
		}
	}
	if n := countRows(t, pool, "payment_batches"); n != 2 {
		t.Errorf("stored %d batches, want 2", n)
	}
}

func TestPayments_CreateBatch_KeyIsFreeAfterInsufficientFunds(t *testing.T) {
	pool := openTestDB(t)
	seedSampleFirms(t, pool)
	mustExec(t, pool, `UPDATE firms SET balance_cents = 0 WHERE id = 1`)
	repo := NewPayments(pool)

	if _, err := repo.CreateBatch(context.Background(), sampleBatchWithKey("order-42")); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	if n := countRows(t, pool, "payment_batches"); n != 0 {
		t.Fatalf("stored %d batches after a denied request, want 0", n)
	}

	// The payer got money; the client retries with the same key and the batch now goes through.
	mustExec(t, pool, `UPDATE firms SET balance_cents = 5000000 WHERE id = 1`)
	if replayed, err := repo.CreateBatch(context.Background(), sampleBatchWithKey("order-42")); err != nil || replayed {
		t.Fatalf("retry: replayed %v, err %v; want false, nil", replayed, err)
	}
}

func TestPayments_CreateBatch_ConcurrentSameKeyChargesOnce(t *testing.T) {
	pool := openTestDB(t)
	seedSampleFirms(t, pool) // the payer could afford three batches: only one may be charged

	batches := make([]domain.PaymentBatch, 20)
	for i := range batches {
		batches[i] = sampleBatchWithKey("order-42")
	}
	repo := NewPayments(pool)
	replays := make([]bool, len(batches))
	errs := make([]error, len(batches))
	runConcurrently(len(batches), func(i int) {
		replays[i], errs[i] = repo.CreateBatch(context.Background(), batches[i])
	})

	var stored int
	for i, err := range errs {
		if err != nil {
			t.Errorf("batch %d: %v", i, err)
		}
		if !replays[i] {
			stored++
		}
	}
	if stored != 1 {
		t.Errorf("%d requests stored the batch, want exactly 1 (the rest replays)", stored)
	}
	if got := readFirmStates(t, pool)[1].balanceCents; got != 5000000-1325125 {
		t.Errorf("payer balance = %d, want charged once: %d", got, 5000000-1325125)
	}
	if n := len(readPayments(t, pool)); n != 3 {
		t.Errorf("stored %d payments, want 3", n)
	}
}

func TestPayments_CreateBatch_WaitsForTheTransactionHoldingTheKey(t *testing.T) {
	tests := []struct {
		name         string
		commit       bool // whether the first transaction commits or rolls back
		wantReplayed bool
	}{
		{"first commits: replay", true, true},
		{"first rolls back: stored", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool := openTestDB(t)
			seedSampleFirms(t, pool)
			ctx := context.Background()

			// An unfinished transaction has claimed the key, as a concurrent request would.
			first, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = first.Rollback(ctx) }()
			if _, err := first.Exec(ctx, `INSERT INTO payment_batches (payer_firm_id, idempotency_key, request_hash)
				VALUES (1, 'order-42', $1)`, sampleBatch().RequestHash); err != nil {
				t.Fatal(err)
			}

			type outcome struct {
				replayed bool
				err      error
			}
			done := make(chan outcome, 1)
			go func() {
				replayed, err := NewPayments(pool).CreateBatch(ctx, sampleBatchWithKey("order-42"))
				done <- outcome{replayed, err}
			}()
			waitForLockWait(t, pool)

			if tt.commit {
				err = first.Commit(ctx)
			} else {
				err = first.Rollback(ctx)
			}
			if err != nil {
				t.Fatal(err)
			}
			got := <-done
			if got.err != nil || got.replayed != tt.wantReplayed {
				t.Errorf("replayed %v, err %v; want %v, nil", got.replayed, got.err, tt.wantReplayed)
			}
		})
	}
}

// waitForLockWait waits until some session is blocked on a lock, so the test knows the
// concurrent request has reached the unique index; it fails after 5 seconds.
func waitForLockWait(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var waiting int
		err := pool.QueryRow(context.Background(),
			`SELECT COUNT(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock'`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no session started waiting for a lock")
}
