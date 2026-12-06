package rest

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
	"github.com/AndreiDarashkou/firm-payments/internal/service"
)

const testUUID = "3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41"

// fakeFirmService returns canned results and records the last input.
type fakeFirmService struct {
	firm    domain.Firm
	err     error
	gotIn   service.CreateFirmInput
	gotUUID string
}

func (f *fakeFirmService) Create(_ context.Context, in service.CreateFirmInput) (domain.Firm, error) {
	f.gotIn = in
	return f.firm, f.err
}

func (f *fakeFirmService) Get(_ context.Context, uuid string) (domain.Firm, error) {
	f.gotUUID = uuid
	return f.firm, f.err
}

func newTestRouter(svc FirmService) http.Handler {
	return NewRouter(slog.New(slog.DiscardHandler), time.Minute, svc, &fakePaymentService{})
}

func TestCreateFirm(t *testing.T) {
	created := domain.Firm{ID: 7, UUID: testUUID, Name: "Pinecrest", BalanceCents: 5000000}

	tests := []struct {
		name       string
		body       string
		svcErr     error
		wantStatus int
		wantBody   string // compared as JSON
	}{
		{
			name:       "created",
			body:       `{"name":"Pinecrest","balance_cents":5000000}`,
			wantStatus: http.StatusCreated,
			wantBody:   `{"uuid":"` + testUUID + `","name":"Pinecrest","balance_cents":5000000}`,
		},
		{name: "malformed json", body: `{"name":`, wantStatus: http.StatusBadRequest},
		{name: "wrong type", body: `{"name":"A","balance_cents":"100"}`, wantStatus: http.StatusBadRequest},
		{name: "unknown field", body: `{"name":"A","id":1}`, wantStatus: http.StatusBadRequest},
		{name: "two objects", body: `{"name":"A"}{"name":"B"}`, wantStatus: http.StatusBadRequest},
		{name: "empty body", body: ``, wantStatus: http.StatusBadRequest},
		{
			name:       "too large",
			body:       `{"name":"` + strings.Repeat("a", maxBodyBytes) + `"}`,
			wantStatus: http.StatusRequestEntityTooLarge,
		},
		{
			name:       "validation error",
			body:       `{"name":""}`,
			svcErr:     &domain.ValidationError{Field: "name", Reason: "must not be empty"},
			wantStatus: http.StatusUnprocessableEntity,
			wantBody:   `{"error":"must not be empty","field":"name"}`,
		},
		{
			name:       "uuid conflict",
			body:       `{"name":"A"}`,
			svcErr:     domain.ErrAlreadyExists,
			wantStatus: http.StatusConflict,
		},
		{
			name:       "unexpected error is hidden",
			body:       `{"name":"A"}`,
			svcErr:     errors.New("connection refused to 10.0.0.5"),
			wantStatus: http.StatusInternalServerError,
			wantBody:   `{"error":"internal error"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &fakeFirmService{firm: created, err: tt.svcErr}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/firms", strings.NewReader(tt.body))

			newTestRouter(svc).ServeHTTP(rec, req)

			assertResponse(t, rec, tt.wantStatus, tt.wantBody)
			if tt.wantStatus == http.StatusCreated {
				if loc := rec.Header().Get("Location"); loc != "/firms/"+testUUID {
					t.Errorf("Location = %q", loc)
				}
				if want := (service.CreateFirmInput{Name: "Pinecrest", BalanceCents: 5000000}); svc.gotIn != want {
					t.Errorf("service got %+v, want %+v", svc.gotIn, want)
				}
			}
		})
	}
}

func TestGetFirm(t *testing.T) {
	firm := domain.Firm{ID: 7, UUID: testUUID, Name: "Pinecrest", BalanceCents: 100}

	tests := []struct {
		name       string
		svcErr     error
		wantStatus int
		wantBody   string
	}{
		{
			name:       "found",
			wantStatus: http.StatusOK,
			wantBody:   `{"uuid":"` + testUUID + `","name":"Pinecrest","balance_cents":100}`,
		},
		{name: "not found", svcErr: domain.ErrNotFound, wantStatus: http.StatusNotFound, wantBody: `{"error":"not found"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &fakeFirmService{firm: firm, err: tt.svcErr}
			rec := httptest.NewRecorder()

			newTestRouter(svc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/firms/"+testUUID, nil))

			assertResponse(t, rec, tt.wantStatus, tt.wantBody)
			if svc.gotUUID != testUUID {
				t.Errorf("service got uuid %q, want %q", svc.gotUUID, testUUID)
			}
		})
	}
}

// assertResponse checks status, JSON content type and (if wantBody is set) the JSON body.
func assertResponse(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantBody string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d; body %s", rec.Code, wantStatus, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if wantBody == "" {
		return
	}
	var got, want any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("response is not JSON: %v; body %s", err, rec.Body)
	}
	if err := json.Unmarshal([]byte(wantBody), &want); err != nil {
		t.Fatalf("bad wantBody: %v", err)
	}
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Errorf("body = %s, want %s", gotJSON, wantJSON)
	}
}
