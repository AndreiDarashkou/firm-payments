package rest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
	"github.com/AndreiDarashkou/firm-payments/internal/service"
)

// fakePaymentService returns canned results and records the last input.
type fakePaymentService struct {
	result service.CreatePaymentsResult
	err    error
	gotIn  service.CreatePaymentsInput
}

func (f *fakePaymentService) Create(_ context.Context, in service.CreatePaymentsInput) (service.CreatePaymentsResult, error) {
	f.gotIn = in
	return f.result, f.err
}

const payeeUUID = "8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10"

func TestCreatePayments(t *testing.T) {
	validBody := `{"payer_firm_uuid":"` + testUUID + `","payments":[
		{"amount":"6250","payee_firm_uuid":"` + payeeUUID + `","description":"Q3"},
		{"amount":"1200.75","payee_firm_uuid":"` + payeeUUID + `","description":"Q4"}]}`
	created := domain.PaymentBatch{
		Payer:      domain.Firm{ID: 1, UUID: testUUID},
		TotalCents: 745075,
		Payments:   make([]domain.Payment, 2),
	}

	tests := []struct {
		name       string
		body       string
		svcErr     error
		wantStatus int
		wantBody   string // compared as JSON
	}{
		{
			name:       "created",
			body:       validBody,
			wantStatus: http.StatusCreated,
			wantBody:   `{"payer_firm_uuid":"` + testUUID + `","total_amount":"7450.75","payments_count":2}`,
		},
		{name: "malformed json", body: `{"payer_firm_uuid":`, wantStatus: http.StatusBadRequest},
		{
			name:       "amount as number",
			body:       `{"payer_firm_uuid":"x","payments":[{"amount":12.5}]}`,
			wantStatus: http.StatusBadRequest,
			wantBody:   `{"error":"must be a string","field":"payments[0].amount"}`,
		},
		{name: "unknown field", body: `{"payer_firm_uuid":"x","payments":[],"currency":"USD"}`, wantStatus: http.StatusBadRequest},
		{
			name:       "validation error",
			body:       validBody,
			svcErr:     &domain.ValidationError{Field: "payments[1].amount", Reason: "invalid amount: more than 2 decimal places"},
			wantStatus: http.StatusUnprocessableEntity,
			wantBody:   `{"error":"invalid amount: more than 2 decimal places","field":"payments[1].amount"}`,
		},
		{
			name:       "insufficient funds",
			body:       validBody,
			svcErr:     domain.ErrInsufficientFunds,
			wantStatus: http.StatusUnprocessableEntity,
			wantBody:   `{"error":"insufficient funds"}`,
		},
		{
			name:       "idempotency key reused",
			body:       validBody,
			svcErr:     fmt.Errorf("create payment batch: %w", domain.ErrIdempotencyKeyReused),
			wantStatus: http.StatusUnprocessableEntity,
			wantBody:   `{"error":"already used for a different request","field":"Idempotency-Key"}`,
		},
		{
			name:       "unexpected error is hidden",
			body:       validBody,
			svcErr:     errors.New("dial tcp 10.0.0.5:5432: connection refused"),
			wantStatus: http.StatusInternalServerError,
			wantBody:   `{"error":"internal error"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &fakePaymentService{result: service.CreatePaymentsResult{Batch: created}, err: tt.svcErr}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/payments", strings.NewReader(tt.body))

			NewRouter(slog.New(slog.DiscardHandler), time.Minute, &fakeFirmService{}, svc).ServeHTTP(rec, req)

			assertResponse(t, rec, tt.wantStatus, tt.wantBody)
			if got := rec.Header().Get("Idempotent-Replayed"); got != "" {
				t.Errorf("Idempotent-Replayed = %q, want none", got)
			}
		})
	}
}

func TestCreatePayments_Replay(t *testing.T) {
	svc := &fakePaymentService{result: service.CreatePaymentsResult{
		Batch:    domain.PaymentBatch{Payer: domain.Firm{UUID: testUUID}, TotalCents: 120075, Payments: make([]domain.Payment, 1)},
		Replayed: true,
	}}
	body := `{"payer_firm_uuid":"` + testUUID + `","payments":[{"amount":"1200.75","payee_firm_uuid":"` + payeeUUID + `"}]}`
	req := httptest.NewRequest(http.MethodPost, "/payments", strings.NewReader(body))
	req.Header.Set("Idempotency-Key", "order-42")
	rec := httptest.NewRecorder()

	NewRouter(slog.New(slog.DiscardHandler), time.Minute, &fakeFirmService{}, svc).ServeHTTP(rec, req)

	assertResponse(t, rec, http.StatusCreated, `{"payer_firm_uuid":"`+testUUID+`","total_amount":"1200.75","payments_count":1}`)
	if got := rec.Header().Get("Idempotent-Replayed"); got != "true" {
		t.Errorf("Idempotent-Replayed = %q, want true", got)
	}
	if svc.gotIn.IdempotencyKey != "order-42" {
		t.Errorf("service got key %q, want order-42", svc.gotIn.IdempotencyKey)
	}
}

func TestCreatePayments_PassesRequestToService(t *testing.T) {
	svc := &fakePaymentService{}
	body := `{"payer_firm_uuid":"` + testUUID + `","payments":[{"amount":"1200.75","payee_firm_uuid":"` + payeeUUID + `","description":"Q4"}]}`
	req := httptest.NewRequest(http.MethodPost, "/payments", strings.NewReader(body))

	NewRouter(slog.New(slog.DiscardHandler), time.Minute, &fakeFirmService{}, svc).ServeHTTP(httptest.NewRecorder(), req)

	want := service.CreatePaymentsInput{
		PayerFirmUUID: testUUID,
		Payments:      []service.PaymentInput{{Amount: "1200.75", PayeeFirmUUID: payeeUUID, Description: "Q4"}},
	}
	if !reflect.DeepEqual(svc.gotIn, want) {
		t.Errorf("service got %+v, want %+v", svc.gotIn, want)
	}
}
