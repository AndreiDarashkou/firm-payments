//go:build e2e

package e2e

import (
	"maps"
	"net/http"
	"testing"
)

// Race scenarios through nginx: parallel requests land on different replicas, so only the
// database can keep them consistent (ADR 0004). Each scenario checks the exact outcome, that no
// 5xx occurred, and that the firms involved still hold the same total.

func TestRace_OnePayerManyParallelRequests(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 100000, 0, 0) // payer has 1000.00
	payer, payee1, payee2 := firms[0], firms[1], firms[2]

	// 50 requests of 100.00: exactly 10 fit.
	statuses := runConcurrently(50, func(i int) int {
		return pay(t, payer, []string{payee1, payee2}[i%2], "100")
	})

	want := map[int]int{http.StatusCreated: 10, http.StatusUnprocessableEntity: 40}
	if got := countStatuses(statuses); !maps.Equal(got, want) {
		t.Errorf("statuses = %v, want %v", got, want)
	}
	assertBalances(t, map[string]int64{payer: 0})
	assertMoneyConserved(t, 100000, payer, payee1, payee2)
}

func TestRace_OppositeDirectionsDoNotDeadlock(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 100000, 100000)
	a, b := firms[0], firms[1]

	// 30 × (A → B 30.00) and 30 × (B → A 10.00), interleaved; both sides can afford all of them.
	statuses := runConcurrently(60, func(i int) int {
		if i%2 == 0 {
			return pay(t, a, b, "30")
		}
		return pay(t, b, a, "10")
	})

	if got := countStatuses(statuses); !maps.Equal(got, map[int]int{http.StatusCreated: 60}) {
		t.Errorf("statuses = %v, want all 60 × 201", got)
	}
	assertBalances(t, map[string]int64{a: 100000 - 30*3000 + 30*1000, b: 100000 + 30*3000 - 30*1000})
}

func TestRace_FirmPaysWhileBeingPaid(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 10000, 10000, 10000, 10000, 10000, 0)
	hot, sink := firms[0], firms[5]
	payers := firms[1:5]

	// 40 incoming payments of 1.00 to the hot firm while it sends 10 bulk payments of 5.00.
	// Incoming money must never make its own payments fail.
	statuses := runConcurrently(50, func(i int) int {
		if i%5 == 4 {
			return postPayments(t, hot,
				payment{Amount: "2", PayeeFirmUUID: sink},
				payment{Amount: "3", PayeeFirmUUID: sink},
			).status
		}
		return pay(t, payers[i%4], hot, "1")
	})

	if got := countStatuses(statuses); !maps.Equal(got, map[int]int{http.StatusCreated: 50}) {
		t.Errorf("statuses = %v, want all 50 × 201", got)
	}
	assertBalances(t, map[string]int64{hot: 10000 + 40*100 - 10*500, sink: 10 * 500})
	assertMoneyConserved(t, 50000, firms...)
}

func TestRace_DoubleSubmitIsChargedOnlyIfFundsAllow(t *testing.T) {
	t.Parallel()
	// The same request sent twice at once (a client retry, a double click) with money for one:
	// exactly one succeeds. Repeated on fresh firms to give the race many chances.
	for range 10 {
		firms := createFirms(t, 2500, 0, 0)
		payer, payee1, payee2 := firms[0], firms[1], firms[2]
		body := paymentsBody(t, payer, payment{Amount: "15", PayeeFirmUUID: payee1}, payment{Amount: "10", PayeeFirmUUID: payee2})

		statuses := runConcurrently(2, func(int) int { return send(t, http.MethodPost, "/payments", body).status })

		want := map[int]int{http.StatusCreated: 1, http.StatusUnprocessableEntity: 1}
		if got := countStatuses(statuses); !maps.Equal(got, want) {
			t.Errorf("statuses = %v, want %v", got, want)
		}
		assertBalances(t, map[string]int64{payer: 0, payee1: 1500, payee2: 1000})
	}
}
