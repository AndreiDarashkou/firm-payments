package rest

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
	"github.com/AndreiDarashkou/firm-payments/internal/money"
	"github.com/AndreiDarashkou/firm-payments/internal/service"
)

// PaymentService is what the payment handlers need from the service layer.
type PaymentService interface {
	Create(ctx context.Context, in service.CreatePaymentsInput) (domain.PaymentBatch, error)
}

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
	svc    PaymentService
	logger *slog.Logger
}

// create handles POST /payments.
func (h *paymentHandlers) create(w http.ResponseWriter, r *http.Request) {
	var req createPaymentsRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	in := service.CreatePaymentsInput{PayerFirmUUID: req.PayerFirmUUID, Payments: make([]service.PaymentInput, len(req.Payments))}
	for i, p := range req.Payments {
		in.Payments[i] = service.PaymentInput{Amount: p.Amount, PayeeFirmUUID: p.PayeeFirmUUID, Description: p.Description}
	}

	batch, err := h.svc.Create(r.Context(), in)
	if err != nil {
		writeError(w, r, h.logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, createPaymentsResponse{
		PayerFirmUUID: batch.Payer.UUID,
		TotalAmount:   money.FormatCents(batch.TotalCents),
		PaymentsCount: len(batch.Payments),
	})
}
