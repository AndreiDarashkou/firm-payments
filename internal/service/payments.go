package service

import (
	"context"
	"fmt"
	"math"
	"unicode/utf8"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
	"github.com/AndreiDarashkou/firm-payments/internal/money"
)

// Limits of one bulk payment request.
const (
	MaxPaymentsPerRequest = 1000
	MaxDescriptionLength  = 1000 // characters
)

// FirmFinder looks firms up by their public uuids.
type FirmFinder interface {
	// FindByUUIDs returns the firms that exist among uuids, in any order; unknown uuids are skipped.
	FindByUUIDs(ctx context.Context, uuids []string) ([]domain.Firm, error)
}

// PaymentBatchCreator stores a payment batch atomically.
type PaymentBatchCreator interface {
	// CreateBatch inserts the payments, debits the payer and credits the payees in one
	// transaction. It returns domain.ErrConcurrentUpdate if the payer changed since it was read.
	CreateBatch(ctx context.Context, batch domain.PaymentBatch) error
}

// CreatePaymentsInput is the input for Payments.Create: one bulk request from one payer.
type CreatePaymentsInput struct {
	PayerFirmUUID string
	Payments      []PaymentInput
}

// PaymentInput is one payment of a bulk request, as received from the client.
type PaymentInput struct {
	Amount        string // dollars, e.g. "1200.75"
	PayeeFirmUUID string
	Description   string
}

// Payments implements the bulk payment use case.
type Payments struct {
	firms    FirmFinder
	payments PaymentBatchCreator
}

// NewPayments returns a payment service.
func NewPayments(firms FirmFinder, payments PaymentBatchCreator) *Payments {
	return &Payments{firms: firms, payments: payments}
}

// Create validates a bulk payment request and stores it atomically if the payer can afford it.
//
// Errors: *domain.ValidationError for invalid input or unknown firms, domain.ErrInsufficientFunds
// if the payer's balance is below the total, domain.ErrConcurrentUpdate (wrapped) if the payer's
// balance changed between the check and the write.
func (s *Payments) Create(ctx context.Context, in CreatePaymentsInput) (domain.PaymentBatch, error) {
	req, err := validatePaymentsInput(in)
	if err != nil {
		return domain.PaymentBatch{}, err
	}

	firmsByUUID, err := s.findFirms(ctx, req.firmUUIDs())
	if err != nil {
		return domain.PaymentBatch{}, err
	}
	payer, ok := firmsByUUID[req.payerUUID]
	if !ok {
		return domain.PaymentBatch{}, &domain.ValidationError{Field: "payer_firm_uuid", Reason: "unknown firm"}
	}

	batch := domain.PaymentBatch{Payer: payer, TotalCents: req.totalCents, Payments: make([]domain.Payment, len(req.payments))}
	for i, p := range req.payments {
		payee, ok := firmsByUUID[p.payeeUUID]
		if !ok {
			return domain.PaymentBatch{}, &domain.ValidationError{Field: paymentField(i, "payee_firm_uuid"), Reason: "unknown firm"}
		}
		batch.Payments[i] = domain.Payment{
			PayerFirmID: payer.ID,
			PayeeFirmID: payee.ID,
			AmountCents: p.amountCents,
			Description: p.description,
		}
	}

	// A first check on the balance as read; the store re-checks it atomically via Payer.Version.
	if payer.BalanceCents < req.totalCents {
		return domain.PaymentBatch{}, domain.ErrInsufficientFunds
	}

	if err := s.payments.CreateBatch(ctx, batch); err != nil {
		return domain.PaymentBatch{}, fmt.Errorf("create payment batch: %w", err)
	}
	return batch, nil
}

// paymentsRequest is a syntactically valid bulk request: uuids canonical, amounts in cents.
type paymentsRequest struct {
	payerUUID  string
	totalCents int64
	payments   []paymentRequest
}

type paymentRequest struct {
	payeeUUID   string
	amountCents int64
	description string
}

// firmUUIDs lists every firm the request refers to once: the payer first, then the payees.
func (r paymentsRequest) firmUUIDs() []string {
	uuids := []string{r.payerUUID}
	seen := map[string]bool{r.payerUUID: true}
	for _, p := range r.payments {
		if !seen[p.payeeUUID] {
			seen[p.payeeUUID] = true
			uuids = append(uuids, p.payeeUUID)
		}
	}
	return uuids
}

// validatePaymentsInput checks everything that doesn't need the database.
func validatePaymentsInput(in CreatePaymentsInput) (paymentsRequest, error) {
	payerUUID, ok := CanonicalizeUUID(in.PayerFirmUUID)
	if !ok {
		return paymentsRequest{}, &domain.ValidationError{Field: "payer_firm_uuid", Reason: "must be a valid uuid"}
	}
	switch {
	case len(in.Payments) == 0:
		return paymentsRequest{}, &domain.ValidationError{Field: "payments", Reason: "must not be empty"}
	case len(in.Payments) > MaxPaymentsPerRequest:
		return paymentsRequest{}, &domain.ValidationError{Field: "payments", Reason: fmt.Sprintf("must contain at most %d payments", MaxPaymentsPerRequest)}
	}

	req := paymentsRequest{payerUUID: payerUUID, payments: make([]paymentRequest, len(in.Payments))}
	for i, p := range in.Payments {
		amountCents, err := money.ParseAmount(p.Amount)
		if err != nil {
			return paymentsRequest{}, &domain.ValidationError{Field: paymentField(i, "amount"), Reason: err.Error()}
		}
		payeeUUID, ok := CanonicalizeUUID(p.PayeeFirmUUID)
		switch {
		case !ok:
			return paymentsRequest{}, &domain.ValidationError{Field: paymentField(i, "payee_firm_uuid"), Reason: "must be a valid uuid"}
		case payeeUUID == payerUUID:
			return paymentsRequest{}, &domain.ValidationError{Field: paymentField(i, "payee_firm_uuid"), Reason: "must differ from payer_firm_uuid"}
		case utf8.RuneCountInString(p.Description) > MaxDescriptionLength:
			return paymentsRequest{}, &domain.ValidationError{Field: paymentField(i, "description"), Reason: fmt.Sprintf("must be at most %d characters", MaxDescriptionLength)}
		case req.totalCents > math.MaxInt64-amountCents:
			return paymentsRequest{}, &domain.ValidationError{Field: "payments", Reason: "total amount is too large"}
		}
		req.totalCents += amountCents
		req.payments[i] = paymentRequest{payeeUUID: payeeUUID, amountCents: amountCents, description: p.Description}
	}
	return req, nil
}

// findFirms loads the given firms in one query and indexes them by uuid.
func (s *Payments) findFirms(ctx context.Context, uuids []string) (map[string]domain.Firm, error) {
	firms, err := s.firms.FindByUUIDs(ctx, uuids)
	if err != nil {
		return nil, fmt.Errorf("find firms: %w", err)
	}
	byUUID := make(map[string]domain.Firm, len(firms))
	for _, f := range firms {
		byUUID[f.UUID] = f
	}
	return byUUID, nil
}

func paymentField(index int, name string) string {
	return fmt.Sprintf("payments[%d].%s", index, name)
}
