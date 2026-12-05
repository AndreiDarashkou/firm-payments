package rest

import (
	"net/http"
	"net/http/httptest"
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
