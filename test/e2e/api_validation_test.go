//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"uuid"
)

// TestPayments_InvalidRequests sends malformed and invalid bulk requests. None may change a
// balance; each must get the documented status and error (docs/assumptions.md, README).
func TestPayments_InvalidRequests(t *testing.T) {
	t.Parallel()
	firms := createFirms(t, 100000, 0)
	payer, payee := firms[0], firms[1]
	unknown := uuid.New().String()

	// {payer}, {payee}, {unknown} are replaced in body; one valid payment for convenience.
	const item = `{"amount": "1", "payee_firm_uuid": "{payee}", "description": ""}`
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantBody   string // empty: only status and field are checked
		wantField  string
	}{
		// 400: not the expected JSON shape.
		{name: "empty body", body: ``, wantStatus: 400, wantBody: `{"error": "request body is empty"}`},
		{name: "truncated JSON", body: `{"payer_firm_uuid": "{payer}"`, wantStatus: 400, wantBody: `{"error": "malformed JSON: unexpected end of input"}`},
		{name: "array instead of object", body: `[]`, wantStatus: 400, wantBody: `{"error": "body must be a JSON object"}`},
		{name: "two JSON values", body: `{"payer_firm_uuid": "{payer}", "payments": [` + item + `]} {}`, wantStatus: 400, wantBody: `{"error": "body must contain a single JSON object"}`},
		{name: "unknown top-level field", body: `{"payer_firm_uuid": "{payer}", "payments": [` + item + `], "currency": "USD"}`, wantStatus: 400, wantBody: `{"error": "unknown field \"currency\""}`},
		{name: "unknown payment field", body: `{"payer_firm_uuid": "{payer}", "payments": [{"amount": "1", "payee_uuid": "{payee}"}]}`, wantStatus: 400, wantBody: `{"error": "unknown field \"payee_uuid\""}`},
		{name: "amount as number", body: `{"payer_firm_uuid": "{payer}", "payments": [{"amount": 1, "payee_firm_uuid": "{payee}"}]}`, wantStatus: 400, wantBody: `{"error": "must be a string", "field": "payments[0].amount"}`},
		{name: "payments as object", body: `{"payer_firm_uuid": "{payer}", "payments": {}}`, wantStatus: 400, wantBody: `{"error": "must be an array", "field": "payments"}`},

		// 422: well-formed, breaks a rule.
		{name: "missing payer", body: `{"payments": [` + item + `]}`, wantStatus: 422, wantBody: `{"error": "must be a valid uuid", "field": "payer_firm_uuid"}`},
		{name: "malformed payer uuid", body: `{"payer_firm_uuid": "pinecrest", "payments": [` + item + `]}`, wantStatus: 422, wantBody: `{"error": "must be a valid uuid", "field": "payer_firm_uuid"}`},
		{name: "unknown payer", body: `{"payer_firm_uuid": "{unknown}", "payments": [` + item + `]}`, wantStatus: 422, wantBody: `{"error": "unknown firm", "field": "payer_firm_uuid"}`},
		{name: "missing payments", body: `{"payer_firm_uuid": "{payer}"}`, wantStatus: 422, wantBody: `{"error": "must not be empty", "field": "payments"}`},
		{name: "empty payments", body: `{"payer_firm_uuid": "{payer}", "payments": []}`, wantStatus: 422, wantBody: `{"error": "must not be empty", "field": "payments"}`},
		{name: "1001 payments", body: `{"payer_firm_uuid": "{payer}", "payments": [` + strings.Repeat(item+",", 1000) + item + `]}`, wantStatus: 422, wantBody: `{"error": "must contain at most 1000 payments", "field": "payments"}`},
		{name: "malformed payee uuid", body: `{"payer_firm_uuid": "{payer}", "payments": [{"amount": "1", "payee_firm_uuid": "nair"}]}`, wantStatus: 422, wantBody: `{"error": "must be a valid uuid", "field": "payments[0].payee_firm_uuid"}`},
		{name: "unknown payee", body: `{"payer_firm_uuid": "{payer}", "payments": [` + item + `, {"amount": "1", "payee_firm_uuid": "{unknown}"}]}`, wantStatus: 422, wantBody: `{"error": "unknown firm", "field": "payments[1].payee_firm_uuid"}`},
		{name: "payer pays itself", body: `{"payer_firm_uuid": "{payer}", "payments": [{"amount": "1", "payee_firm_uuid": "{payer}"}]}`, wantStatus: 422, wantBody: `{"error": "must differ from payer_firm_uuid", "field": "payments[0].payee_firm_uuid"}`},
		{name: "description over 1000 characters", body: `{"payer_firm_uuid": "{payer}", "payments": [{"amount": "1", "payee_firm_uuid": "{payee}", "description": "` + strings.Repeat("ж", 1001) + `"}]}`, wantStatus: 422, wantBody: `{"error": "must be at most 1000 characters", "field": "payments[0].description"}`},
		{name: "total overflows", body: `{"payer_firm_uuid": "{payer}", "payments": [{"amount": "92233720368547758.07", "payee_firm_uuid": "{payee}"}, {"amount": "0.01", "payee_firm_uuid": "{payee}"}]}`, wantStatus: 422, wantBody: `{"error": "total amount is too large", "field": "payments"}`},
	}
	// Every rejected amount format: 422 on the amount field (messages are tested in internal/money).
	for _, amount := range []string{"", "0", "0.00", "-1", "+1", " 1", "1 ", "1e3", "1,000", "$1", "1.", ".5", "1.234", "01.50", "١", "92233720368547758.08"} {
		tests = append(tests, struct {
			name       string
			body       string
			wantStatus int
			wantBody   string
			wantField  string
		}{
			name:       fmt.Sprintf("amount %q", amount),
			body:       `{"payer_firm_uuid": "{payer}", "payments": [{"amount": "` + amount + `", "payee_firm_uuid": "{payee}"}]}`,
			wantStatus: 422,
			wantField:  "payments[0].amount",
		})
	}

	fill := strings.NewReplacer("{payer}", payer, "{payee}", payee, "{unknown}", unknown)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := send(t, http.MethodPost, "/payments", fill.Replace(tt.body))

			if resp.status != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", resp.status, tt.wantStatus, resp.body)
			}
			if resp.contentType != "application/json" {
				t.Errorf("content type = %q, want application/json", resp.contentType)
			}
			if tt.wantBody != "" {
				assertJSONBody(t, resp, fill.Replace(tt.wantBody))
			}
			if tt.wantField != "" && !strings.Contains(resp.body, `"field":"`+tt.wantField+`"`) {
				t.Errorf("body = %s, want field %q", resp.body, tt.wantField)
			}
		})
	}
	assertBalances(t, map[string]int64{payer: 100000, payee: 0})
}

func TestPayments_BodyOverOneMiBIsRejectedByTheApp(t *testing.T) {
	t.Parallel()
	body := `{"payer_firm_uuid": "` + strings.Repeat("x", 1<<20) + `"}`

	resp := send(t, http.MethodPost, "/payments", body)

	if resp.status != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", resp.status)
	}
	// A JSON error proves the app answered, not nginx (whose limit is higher, ADR 0005).
	assertJSONBody(t, resp, `{"error": "request body exceeds 1048576 bytes"}`)
}

// TestPayments_AcceptedAtTheLimits checks that every limit is inclusive.
func TestPayments_AcceptedAtTheLimits(t *testing.T) {
	t.Parallel()

	t.Run("1000 payments", func(t *testing.T) {
		firms := createFirms(t, 100000, 0)
		payments := make([]payment, 1000)
		for i := range payments {
			payments[i] = payment{Amount: "0.01", PayeeFirmUUID: firms[1]}
		}
		resp := postPayments(t, firms[0], payments...)
		if resp.status != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body %s", resp.status, resp.body)
		}
		assertBalances(t, map[string]int64{firms[0]: 99000, firms[1]: 1000})
	})

	t.Run("description of 1000 multibyte characters", func(t *testing.T) {
		firms := createFirms(t, 100, 0)
		resp := postPayments(t, firms[0], payment{Amount: "1", PayeeFirmUUID: firms[1], Description: strings.Repeat("ж", 1000)})
		if resp.status != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body %s", resp.status, resp.body)
		}
	})

	t.Run("maximum amount", func(t *testing.T) {
		firms := createFirms(t, 9223372036854775807, 0)
		resp := postPayments(t, firms[0], payment{Amount: "92233720368547758.07", PayeeFirmUUID: firms[1]})
		if resp.status != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body %s", resp.status, resp.body)
		}
		assertBalances(t, map[string]int64{firms[0]: 0, firms[1]: 9223372036854775807})
	})

	t.Run("uppercase uuids", func(t *testing.T) {
		firms := createFirms(t, 100, 0)
		resp := postPayments(t, strings.ToUpper(firms[0]), payment{Amount: "1", PayeeFirmUUID: strings.ToUpper(firms[1])})
		if resp.status != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body %s", resp.status, resp.body)
		}
		// The response carries the canonical lowercase uuid.
		assertJSONBody(t, resp, `{"payer_firm_uuid": "`+firms[0]+`", "total_amount": "1.00", "payments_count": 1}`)
	})

	t.Run("description omitted", func(t *testing.T) {
		firms := createFirms(t, 100, 0)
		body := `{"payer_firm_uuid": "` + firms[0] + `", "payments": [{"amount": "1", "payee_firm_uuid": "` + firms[1] + `"}]}`
		if resp := send(t, http.MethodPost, "/payments", body); resp.status != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body %s", resp.status, resp.body)
		}
	})
}

func TestFirms_API(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
		wantBody   string // empty: not checked
	}{
		{name: "create: empty name", method: "POST", path: "/firms", body: `{"name": "  ", "balance_cents": 0}`, wantStatus: 422, wantBody: `{"error": "must not be empty", "field": "name"}`},
		{name: "create: name over 200 characters", method: "POST", path: "/firms", body: `{"name": "` + strings.Repeat("a", 201) + `", "balance_cents": 0}`, wantStatus: 422, wantBody: `{"error": "must be at most 200 characters", "field": "name"}`},
		{name: "create: negative balance", method: "POST", path: "/firms", body: `{"name": "x", "balance_cents": -1}`, wantStatus: 422, wantBody: `{"error": "must not be negative", "field": "balance_cents"}`},
		{name: "create: balance as string", method: "POST", path: "/firms", body: `{"name": "x", "balance_cents": "1"}`, wantStatus: 400, wantBody: `{"error": "must be an integer", "field": "balance_cents"}`},
		{name: "create: unknown field", method: "POST", path: "/firms", body: `{"name": "x", "uuid": "y"}`, wantStatus: 400, wantBody: `{"error": "unknown field \"uuid\""}`},
		{name: "get: unknown firm", method: "GET", path: "/firms/" + uuid.New().String(), wantStatus: 404, wantBody: `{"error": "not found"}`},
		{name: "get: malformed uuid", method: "GET", path: "/firms/pinecrest", wantStatus: 404, wantBody: `{"error": "not found"}`},
		{name: "wrong method", method: "GET", path: "/payments", wantStatus: 405},
		{name: "unknown path", method: "GET", path: "/transfers", wantStatus: 404},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := send(t, tt.method, tt.path, tt.body)
			if resp.status != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", resp.status, tt.wantStatus, resp.body)
			}
			if tt.wantBody != "" {
				assertJSONBody(t, resp, tt.wantBody)
			}
		})
	}

	t.Run("create trims the name and reads back by uuid in any case", func(t *testing.T) {
		resp := send(t, "POST", "/firms", `{"name": "  Nair Tax Services ", "balance_cents": 200000}`)
		if resp.status != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body %s", resp.status, resp.body)
		}
		var created struct {
			UUID string `json:"uuid"`
		}
		if err := json.Unmarshal([]byte(resp.body), &created); err != nil || created.UUID == "" {
			t.Fatalf("body %s: %v", resp.body, err)
		}
		got := send(t, "GET", "/firms/"+strings.ToUpper(created.UUID), "")
		assertJSONBody(t, got, `{"uuid": "`+created.UUID+`", "name": "Nair Tax Services", "balance_cents": 200000}`)
	})
}
