package rest

import (
	"context"
	"net/http"

	"github.com/AndreiDarashkou/firm-payments/internal/money"
	"github.com/AndreiDarashkou/firm-payments/internal/service"
)

// PaymentService is what the payment handlers need from the service layer.
type PaymentService interface {
	Create(ctx context.Context, in service.CreatePaymentsInput) (service.CreatePaymentsResult, error)
}

// Idempotency headers (ADR 0007).
const (
	idempotencyKeyHeader     = "Idempotency-Key"
	idempotentReplayedHeader = "Idempotent-Replayed"
)

// createPaymentsRequest is the bulk payment request from the assignment.
type createPaymentsRequest struct {
	PayerFirmUUID string               `json:"payer_firm_uuid"`
	Payments      []paymentRequestItem `json:"payments"`
}

type paymentRequestItem struct {
	Amount        string `json:"amount"` // dollars as a string, e.g. "1200.75"
	PayeeFirmUUID string `json:"payee_firm_uuid"`
	Description   string `json:"description"`
}

// createPaymentsResponse confirms a stored batch. Payments have no public id, so the
// response summarises the batch instead of echoing it.
type createPaymentsResponse struct {
	PayerFirmUUID string `json:"payer_firm_uuid"`
	TotalAmount   string `json:"total_amount"`
	PaymentsCount int    `json:"payments_count"`
}

type paymentHandlers struct {
	svc PaymentService
}

// create handles POST /payments.
func (h *paymentHandlers) create(w http.ResponseWriter, r *http.Request) error {
	var req createPaymentsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}

	in := service.CreatePaymentsInput{
		PayerFirmUUID:  req.PayerFirmUUID,
		Payments:       make([]service.PaymentInput, len(req.Payments)),
		IdempotencyKey: r.Header.Get(idempotencyKeyHeader),
	}
	for i, p := range req.Payments {
		in.Payments[i] = service.PaymentInput{Amount: p.Amount, PayeeFirmUUID: p.PayeeFirmUUID, Description: p.Description}
	}

	result, err := h.svc.Create(r.Context(), in)
	if err != nil {
		return err
	}
	if result.Replayed {
		w.Header().Set(idempotentReplayedHeader, "true")
	}
	batch := result.Batch
	writeJSON(w, http.StatusCreated, createPaymentsResponse{
		PayerFirmUUID: batch.Payer.UUID,
		TotalAmount:   money.FormatCents(batch.TotalCents),
		PaymentsCount: len(batch.Payments),
	})
	return nil
}
