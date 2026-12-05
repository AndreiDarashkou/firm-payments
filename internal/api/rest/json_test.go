package rest

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteJSON(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		body     any
		wantBody string
	}{
		{name: "empty object", status: http.StatusOK, body: struct{}{}, wantBody: "{}\n"},
		{
			name:   "struct with json tags",
			status: http.StatusCreated,
			body: struct {
				PayerFirmUUID string `json:"payer_firm_uuid"`
			}{"abc"},
			wantBody: `{"payer_firm_uuid":"abc"}` + "\n",
		},
		{name: "unprocessable", status: http.StatusUnprocessableEntity, body: map[string]string{"error": "x"}, wantBody: `{"error":"x"}` + "\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeJSON(rec, tt.status, tt.body)

			if rec.Code != tt.status {
				t.Errorf("status = %d, want %d", rec.Code, tt.status)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}
			if got := rec.Body.String(); got != tt.wantBody {
				t.Errorf("body = %q, want %q", got, tt.wantBody)
			}
		})
	}
}

func TestDecodeJSON(t *testing.T) {
	type item struct {
		Amount string `json:"amount"`
		Count  int64  `json:"count"`
	}
	type request struct {
		Name     string `json:"name"`
		Active   bool   `json:"active"`
		Payments []item `json:"payments"`
	}

	tests := []struct {
		name        string
		body        string
		wantStatus  int // 0: decoding succeeds
		wantMessage string
		wantField   string
	}{
		{name: "valid", body: `{"name":"A","payments":[{"amount":"1.50","count":2}]}`},
		{name: "number instead of string", body: `{"payments":[{"amount":10.5}]}`, wantStatus: 400, wantMessage: "must be a string", wantField: "payments[0].amount"},
		{name: "string instead of integer", body: `{"payments":[{},{"count":"2"}]}`, wantStatus: 400, wantMessage: "must be an integer", wantField: "payments[1].count"},
		{name: "fraction instead of integer", body: `{"payments":[{"count":1.5}]}`, wantStatus: 400, wantMessage: "must be an integer", wantField: "payments[0].count"},
		{name: "object instead of array", body: `{"payments":{}}`, wantStatus: 400, wantMessage: "must be an array", wantField: "payments"},
		{name: "string instead of boolean", body: `{"active":"yes"}`, wantStatus: 400, wantMessage: "must be a boolean", wantField: "active"},
		{name: "array instead of object", body: `[]`, wantStatus: 400, wantMessage: "body must be a JSON object"},
		{name: "unknown field", body: `{"name":"A","currency":"USD"}`, wantStatus: 400, wantMessage: `unknown field "currency"`},
		{name: "empty body", body: ``, wantStatus: 400, wantMessage: "request body is empty"},
		{name: "truncated", body: `{"name":`, wantStatus: 400, wantMessage: "malformed JSON: unexpected end of input"},
		{name: "syntax error", body: `{"name" "A"}`, wantStatus: 400, wantMessage: "malformed JSON: invalid character '\"' after object key (offset 9)"},
		{name: "two objects", body: `{"name":"A"}{"name":"B"}`, wantStatus: 400, wantMessage: "body must contain a single JSON object"},
		{name: "too large", body: `{"name":"` + strings.Repeat("a", maxBodyBytes) + `"}`, wantStatus: 413, wantMessage: "request body exceeds 1048576 bytes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var dst request
			err := decodeJSON(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body)), &dst)

			if tt.wantStatus == 0 {
				if err != nil {
					t.Fatalf("decodeJSON error = %v, want nil", err)
				}
				return
			}
			var reqErr *requestError
			if !errors.As(err, &reqErr) {
				t.Fatalf("decodeJSON error = %v (%T), want *requestError", err, err)
			}
			if reqErr.status != tt.wantStatus || reqErr.message != tt.wantMessage || reqErr.field != tt.wantField {
				t.Errorf("decodeJSON = {%d %q %q}, want {%d %q %q}",
					reqErr.status, reqErr.message, reqErr.field, tt.wantStatus, tt.wantMessage, tt.wantField)
			}
			if strings.Contains(reqErr.message, "Go") || strings.Contains(reqErr.message, "request.") {
				t.Errorf("message leaks Go internals: %q", reqErr.message)
			}
		})
	}
}
