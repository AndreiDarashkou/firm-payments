//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// response is what the tests look at: status, body, content type and the other headers.
type response struct {
	status      int
	body        string
	contentType string
	header      http.Header
}

// send performs one request and returns the response; a transport error fails the test.
// Safe to call from several goroutines (it uses t.Errorf, not t.Fatalf).
func send(t *testing.T, method, path, body string) response {
	t.Helper()
	return sendWithHeader(t, method, path, body, nil)
}

// sendWithHeader is send with extra request headers.
func sendWithHeader(t *testing.T, method, path, body string, header http.Header) response {
	t.Helper()
	req, err := http.NewRequest(method, baseURL+path, strings.NewReader(body))
	if err != nil {
		t.Errorf("new request: %v", err)
		return response{}
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, values := range header {
		req.Header[name] = values
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Errorf("%s %s: %v", method, path, err)
		return response{}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Errorf("%s %s: read body: %v", method, path, err)
	}
	return response{status: resp.StatusCode, body: string(data), contentType: resp.Header.Get("Content-Type"), header: resp.Header}
}

// payment is one item of a bulk payment request, in the API's JSON shape.
type payment struct {
	Amount        string `json:"amount"`
	PayeeFirmUUID string `json:"payee_firm_uuid"`
	Description   string `json:"description"`
}

// paymentsBody renders a bulk payment request.
func paymentsBody(t *testing.T, payerUUID string, payments ...payment) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"payer_firm_uuid": payerUUID, "payments": payments})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// postPayments sends a bulk payment request.
func postPayments(t *testing.T, payerUUID string, payments ...payment) response {
	t.Helper()
	return send(t, http.MethodPost, "/payments", paymentsBody(t, payerUUID, payments...))
}

// pay sends a single payment and returns the status code.
func pay(t *testing.T, payerUUID, payeeUUID, amount string) int {
	t.Helper()
	return postPayments(t, payerUUID, payment{Amount: amount, PayeeFirmUUID: payeeUUID, Description: "e2e"}).status
}

// createFirm creates a firm with the given balance through the API and returns its uuid.
func createFirm(t *testing.T, balanceCents int64) string {
	t.Helper()
	body := fmt.Sprintf(`{"name": %q, "balance_cents": %d}`, "e2e "+t.Name(), balanceCents)
	resp := send(t, http.MethodPost, "/firms", body)
	if resp.status != http.StatusCreated {
		t.Fatalf("create firm: status %d, body %s", resp.status, resp.body)
	}
	var firm struct {
		UUID string `json:"uuid"`
	}
	if err := json.Unmarshal([]byte(resp.body), &firm); err != nil || firm.UUID == "" {
		t.Fatalf("create firm: body %s: %v", resp.body, err)
	}
	return firm.UUID
}

// createFirms creates one firm per balance and returns their uuids in the same order.
func createFirms(t *testing.T, balancesCents ...int64) []string {
	t.Helper()
	uuids := make([]string, len(balancesCents))
	for i, b := range balancesCents {
		uuids[i] = createFirm(t, b)
	}
	return uuids
}

// balanceOf reads a firm's balance in cents through the API.
func balanceOf(t *testing.T, uuid string) int64 {
	t.Helper()
	resp := send(t, http.MethodGet, "/firms/"+uuid, "")
	if resp.status != http.StatusOK {
		t.Fatalf("get firm %s: status %d, body %s", uuid, resp.status, resp.body)
	}
	var firm struct {
		BalanceCents int64 `json:"balance_cents"`
	}
	if err := json.Unmarshal([]byte(resp.body), &firm); err != nil {
		t.Fatalf("get firm %s: body %s: %v", uuid, resp.body, err)
	}
	return firm.BalanceCents
}

// assertBalances checks the balance of each firm, in cents.
func assertBalances(t *testing.T, want map[string]int64) {
	t.Helper()
	for uuid, wantCents := range want {
		if got := balanceOf(t, uuid); got != wantCents {
			t.Errorf("balance of %s = %d, want %d", uuid, got, wantCents)
		}
	}
}

// assertMoneyConserved checks that the firms together hold wantTotal cents and none is negative.
func assertMoneyConserved(t *testing.T, wantTotal int64, uuids ...string) {
	t.Helper()
	var total int64
	for _, uuid := range uuids {
		b := balanceOf(t, uuid)
		if b < 0 {
			t.Errorf("balance of %s is negative: %d", uuid, b)
		}
		total += b
	}
	if total != wantTotal {
		t.Errorf("sum of balances = %d, want %d", total, wantTotal)
	}
}

// assertJSONBody compares a response body with want as JSON (key order and spacing ignored).
func assertJSONBody(t *testing.T, resp response, want string) {
	t.Helper()
	var got, wantValue any
	if err := json.Unmarshal([]byte(resp.body), &got); err != nil {
		t.Errorf("body is not JSON: %q", resp.body)
		return
	}
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatalf("bad expectation %q: %v", want, err)
	}
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(wantValue)
	if !bytes.Equal(gotJSON, wantJSON) {
		t.Errorf("body = %s, want %s", gotJSON, wantJSON)
	}
}

// runConcurrently calls request(i) for i in [0, n) from n goroutines released at the same
// moment, and returns the status codes in order.
func runConcurrently(n int, request func(i int) int) []int {
	statuses := make([]int, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-start
			statuses[i] = request(i)
		})
	}
	close(start)
	wg.Wait()
	return statuses
}

// countStatuses returns how many times each status code occurs.
func countStatuses(statuses []int) map[int]int {
	counts := map[int]int{}
	for _, s := range statuses {
		counts[s]++
	}
	return counts
}
