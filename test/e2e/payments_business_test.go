//go:build e2e

package e2e

import (
	"net/http"
	"testing"
)

func TestPayments_SampleRequestFromAssignment(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 5000000, 50000, 200000)
	pinecrest, lopez, nair := firms[0], firms[1], firms[2]

	resp := postPayments(t, pinecrest,
		payment{Amount: "6250", PayeeFirmUUID: nair, Description: "Overflow returns, August 2026"},
		payment{Amount: "5800.5", PayeeFirmUUID: nair, Description: "Amended returns, August 2026"},
		payment{Amount: "1200.75", PayeeFirmUUID: lopez, Description: "Bookkeeping cleanup, 3 clients"},
	)

	if resp.status != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body %s", resp.status, resp.body)
	}
	assertJSONBody(t, resp, `{"payer_firm_uuid": "`+pinecrest+`", "total_amount": "13251.25", "payments_count": 3}`)
	// $36,748.75 / $1,700.75 / $14,050.50 as in the assignment.
	assertBalances(t, map[string]int64{pinecrest: 3674875, lopez: 170075, nair: 1405050})
}

func TestPayments_InsufficientFundsDeniesWholeRequest(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 1000, 0, 0) // payer has 10.00
	payer, payee1, payee2 := firms[0], firms[1], firms[2]

	// Each payment alone fits, together they don't: nothing may be applied.
	resp := postPayments(t, payer,
		payment{Amount: "6", PayeeFirmUUID: payee1},
		payment{Amount: "4.01", PayeeFirmUUID: payee2},
	)

	if resp.status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body %s", resp.status, resp.body)
	}
	assertJSONBody(t, resp, `{"error": "insufficient funds"}`)
	assertBalances(t, map[string]int64{payer: 1000, payee1: 0, payee2: 0})
}

func TestPayments_ExactBalanceIsEnough(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 1001, 0)

	if status := pay(t, firms[0], firms[1], "10.01"); status != http.StatusCreated {
		t.Fatalf("status = %d, want 201", status)
	}
	assertBalances(t, map[string]int64{firms[0]: 0, firms[1]: 1001})
}

func TestPayments_SeveralPaymentsToOnePayeeAreSummed(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 10000, 500)
	payer, payee := firms[0], firms[1]

	resp := postPayments(t, payer,
		payment{Amount: "10", PayeeFirmUUID: payee, Description: "first"},
		payment{Amount: "0.5", PayeeFirmUUID: payee, Description: "second"},
		payment{Amount: "0.01", PayeeFirmUUID: payee, Description: "third"},
	)

	if resp.status != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body %s", resp.status, resp.body)
	}
	assertJSONBody(t, resp, `{"payer_firm_uuid": "`+payer+`", "total_amount": "10.51", "payments_count": 3}`)
	assertBalances(t, map[string]int64{payer: 10000 - 1051, payee: 500 + 1051})
}

func TestPayments_ReceivedMoneyCanBePaidOn(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 10000, 0, 0)
	a, b, c := firms[0], firms[1], firms[2]

	if status := pay(t, b, c, "1"); status != http.StatusUnprocessableEntity {
		t.Fatalf("B pays before receiving: status = %d, want 422", status)
	}
	if status := pay(t, a, b, "60"); status != http.StatusCreated {
		t.Fatalf("A → B: status = %d, want 201", status)
	}
	if status := pay(t, b, c, "60"); status != http.StatusCreated {
		t.Fatalf("B → C with received money: status = %d, want 201", status)
	}
	assertBalances(t, map[string]int64{a: 4000, b: 0, c: 6000})
}

func TestPayments_RepeatUntilFundsRunOut(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 30000, 0) // 300.00: three payments of 100.00 fit
	payer, payee := firms[0], firms[1]

	want := []int{http.StatusCreated, http.StatusCreated, http.StatusCreated, http.StatusUnprocessableEntity, http.StatusUnprocessableEntity}
	for i, wantStatus := range want {
		if status := pay(t, payer, payee, "100"); status != wantStatus {
			t.Fatalf("request %d: status = %d, want %d", i+1, status, wantStatus)
		}
	}
	assertBalances(t, map[string]int64{payer: 0, payee: 30000})
}
