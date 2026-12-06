//go:build e2e

package e2e

import (
	"crypto/rand"
	"maps"
	"net/http"
	"testing"
)

// Idempotency-Key through nginx (ADR 0007): retries of one request land on different replicas,
// so only the database can recognise them.

// postPaymentsWithKey sends a bulk payment request body with an Idempotency-Key header.
func postPaymentsWithKey(t *testing.T, key, body string) response {
	t.Helper()
	return sendWithHeader(t, http.MethodPost, "/payments", body, http.Header{"Idempotency-Key": {key}})
}

// newIdempotencyKey returns a key unique to this run, so the suite works on a non-empty database.
func newIdempotencyKey() string {
	return "e2e-" + rand.Text()
}

func TestIdempotency_RetryIsChargedOnce(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 10000, 0)
	payer, payee := firms[0], firms[1]
	key := newIdempotencyKey()
	body := paymentsBody(t, payer, payment{Amount: "30", PayeeFirmUUID: payee})
	wantBody := `{"payer_firm_uuid":"` + payer + `","total_amount":"30.00","payments_count":1}`

	first := postPaymentsWithKey(t, key, body)
	if first.status != http.StatusCreated || first.header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("first: status %d, Idempotent-Replayed %q; want 201 and none", first.status, first.header.Get("Idempotent-Replayed"))
	}
	assertJSONBody(t, first, wantBody)

	for range 3 { // retries may land on any replica
		retry := postPaymentsWithKey(t, key, body)
		if retry.status != http.StatusCreated || retry.header.Get("Idempotent-Replayed") != "true" {
			t.Errorf("retry: status %d, Idempotent-Replayed %q; want 201 and true", retry.status, retry.header.Get("Idempotent-Replayed"))
		}
		assertJSONBody(t, retry, wantBody)
	}
	assertBalances(t, map[string]int64{payer: 7000, payee: 3000})
}

func TestIdempotency_ReplayAfterTheMoneyIsSpent(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 3000, 0)
	payer, payee := firms[0], firms[1]
	key := newIdempotencyKey()
	body := paymentsBody(t, payer, payment{Amount: "30", PayeeFirmUUID: payee}) // the whole balance

	if resp := postPaymentsWithKey(t, key, body); resp.status != http.StatusCreated {
		t.Fatalf("first: status %d, body %s", resp.status, resp.body)
	}
	// The balance is now 0, but this is the same request: a replay, not "insufficient funds".
	if resp := postPaymentsWithKey(t, key, body); resp.status != http.StatusCreated {
		t.Errorf("retry: status %d, body %s; want 201", resp.status, resp.body)
	}
	assertBalances(t, map[string]int64{payer: 0, payee: 3000})
}

func TestIdempotency_SameKeyDifferentRequest(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 10000, 0)
	payer, payee := firms[0], firms[1]
	key := newIdempotencyKey()

	if resp := postPaymentsWithKey(t, key, paymentsBody(t, payer, payment{Amount: "30", PayeeFirmUUID: payee})); resp.status != http.StatusCreated {
		t.Fatalf("first: status %d, body %s", resp.status, resp.body)
	}
	resp := postPaymentsWithKey(t, key, paymentsBody(t, payer, payment{Amount: "31", PayeeFirmUUID: payee}))
	if resp.status != http.StatusUnprocessableEntity {
		t.Errorf("status %d, want 422", resp.status)
	}
	assertJSONBody(t, resp, `{"error":"already used for a different request","field":"Idempotency-Key"}`)
	assertBalances(t, map[string]int64{payer: 7000, payee: 3000})
}

func TestIdempotency_SameAmountSpelledDifferentlyIsTheSameRequest(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 10000, 0)
	payer, payee := firms[0], firms[1]
	key := newIdempotencyKey()

	postPaymentsWithKey(t, key, paymentsBody(t, payer, payment{Amount: "30", PayeeFirmUUID: payee}))
	resp := postPaymentsWithKey(t, key, paymentsBody(t, payer, payment{Amount: "30.00", PayeeFirmUUID: payee}))
	if resp.status != http.StatusCreated || resp.header.Get("Idempotent-Replayed") != "true" {
		t.Errorf("status %d, Idempotent-Replayed %q; want 201 and true", resp.status, resp.header.Get("Idempotent-Replayed"))
	}
	assertBalances(t, map[string]int64{payer: 7000})
}

func TestIdempotency_ParallelRetriesAreChargedOnce(t *testing.T) {
	t.Parallel()
	// 20 copies of one request at once, spread across replicas; the payer could afford all.
	firms := createFirms(t, 100000, 0)
	payer, payee := firms[0], firms[1]
	key := newIdempotencyKey()
	body := paymentsBody(t, payer, payment{Amount: "10", PayeeFirmUUID: payee})

	replayed := make([]bool, 20)
	statuses := runConcurrently(len(replayed), func(i int) int {
		resp := postPaymentsWithKey(t, key, body)
		replayed[i] = resp.header.Get("Idempotent-Replayed") == "true"
		return resp.status
	})

	if got := countStatuses(statuses); !maps.Equal(got, map[int]int{http.StatusCreated: 20}) {
		t.Errorf("statuses = %v, want all 20 × 201", got)
	}
	var fresh int
	for _, r := range replayed {
		if !r {
			fresh++
		}
	}
	if fresh != 1 {
		t.Errorf("%d responses without Idempotent-Replayed, want exactly 1", fresh)
	}
	assertBalances(t, map[string]int64{payer: 99000, payee: 1000})
}

func TestIdempotency_KeyIsReusableAfterADeniedRequest(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 1000, 0)
	payer, payee := firms[0], firms[1]
	key := newIdempotencyKey()

	resp := postPaymentsWithKey(t, key, paymentsBody(t, payer, payment{Amount: "20", PayeeFirmUUID: payee}))
	if resp.status != http.StatusUnprocessableEntity {
		t.Fatalf("status %d, want 422 insufficient funds", resp.status)
	}
	// Nothing was stored, so the same key can carry a request that fits.
	resp = postPaymentsWithKey(t, key, paymentsBody(t, payer, payment{Amount: "10", PayeeFirmUUID: payee}))
	if resp.status != http.StatusCreated || resp.header.Get("Idempotent-Replayed") != "" {
		t.Errorf("status %d, Idempotent-Replayed %q; want 201 and none", resp.status, resp.header.Get("Idempotent-Replayed"))
	}
	assertBalances(t, map[string]int64{payer: 0, payee: 1000})
}

func TestIdempotency_InvalidKey(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 1000, 0)
	body := paymentsBody(t, firms[0], payment{Amount: "1", PayeeFirmUUID: firms[1]})

	resp := postPaymentsWithKey(t, "has space", body)
	if resp.status != http.StatusUnprocessableEntity {
		t.Errorf("status %d, want 422", resp.status)
	}
	assertJSONBody(t, resp, `{"error":"must be 1-255 printable ASCII characters","field":"Idempotency-Key"}`)
	assertBalances(t, map[string]int64{firms[0]: 1000})
}
