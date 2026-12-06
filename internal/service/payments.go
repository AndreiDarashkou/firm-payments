package service

import (
	"context"
	"crypto/sha256"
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
	MaxIdempotencyKeySize = 255  // printable ASCII characters
)

// FirmFinder looks firms up by their public uuids.
type FirmFinder interface {
	// FindByUUIDs returns the firms that exist among uuids, in any order; unknown uuids are skipped.
	FindByUUIDs(ctx context.Context, uuids []string) ([]domain.Firm, error)
}

// PaymentBatchCreator stores a payment batch atomically.
type PaymentBatchCreator interface {
	// CreateBatch inserts the payments, debits the payer and credits the payees in one
	// transaction. It returns domain.ErrInsufficientFunds if the payer's current balance (not
	// the one read earlier) doesn't cover the total. If the payer already stored a batch with
	// the same idempotency key, it changes nothing and returns replayed = true for the same
	// request hash, domain.ErrIdempotencyKeyReused for a different one.
	CreateBatch(ctx context.Context, batch domain.PaymentBatch) (replayed bool, err error)
}

// CreatePaymentsInput is the input for Payments.Create: one bulk request from one payer.
type CreatePaymentsInput struct {
	PayerFirmUUID  string
	Payments       []PaymentInput
	IdempotencyKey string // the Idempotency-Key header; empty if not sent
}

// CreatePaymentsResult is the outcome of Payments.Create.
type CreatePaymentsResult struct {
	Batch domain.PaymentBatch
	// Replayed is true if an earlier request with the same idempotency key stored the batch;
	// nothing was charged this time.
	Replayed bool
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
// (possibly wrapped) if the payer's balance is below the total, at the check or at the write,
// domain.ErrIdempotencyKeyReused (wrapped) if the key was used for a different request.
func (s *Payments) Create(ctx context.Context, in CreatePaymentsInput) (CreatePaymentsResult, error) {
	req, err := validatePaymentsInput(in)
	if err != nil {
		return CreatePaymentsResult{}, err
	}

	firmsByUUID, err := s.findFirms(ctx, req.firmUUIDs())
	if err != nil {
		return CreatePaymentsResult{}, err
	}
	payer, ok := firmsByUUID[req.payerUUID]
	if !ok {
		return CreatePaymentsResult{}, &domain.ValidationError{Field: "payer_firm_uuid", Reason: "unknown firm"}
	}

	batch := domain.PaymentBatch{
		Payer:          payer,
		TotalCents:     req.totalCents,
		Payments:       make([]domain.Payment, len(req.payments)),
		IdempotencyKey: in.IdempotencyKey,
		RequestHash:    req.computeHash(),
	}
	for i, p := range req.payments {
		payee, ok := firmsByUUID[p.payeeUUID]
		if !ok {
			return CreatePaymentsResult{}, &domain.ValidationError{Field: paymentField(i, "payee_firm_uuid"), Reason: "unknown firm"}
		}
		batch.Payments[i] = domain.Payment{
			PayerFirmID: payer.ID,
			PayeeFirmID: payee.ID,
			AmountCents: p.amountCents,
			Description: p.description,
		}
	}

	// A fast check on the balance as read; the store re-checks it atomically while debiting.
	// Skipped with an idempotency key: the request may be a replay of a batch that has already
	// spent the money, and only the store knows that (ADR 0007).
	if in.IdempotencyKey == "" && payer.BalanceCents < req.totalCents {
		return CreatePaymentsResult{}, domain.ErrInsufficientFunds
	}

	replayed, err := s.payments.CreateBatch(ctx, batch)
	if err != nil {
		return CreatePaymentsResult{}, fmt.Errorf("create payment batch: %w", err)
	}
	return CreatePaymentsResult{Batch: batch, Replayed: replayed}, nil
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

// computeHash returns the SHA-256 of the request's content in a fixed, unambiguous encoding:
// the same payments give the same hash however the amounts or uuids were spelled ("6250" and
// "6250.00"). Changing the encoding invalidates stored idempotency keys (ADR 0007).
func (r paymentsRequest) computeHash() []byte {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n", r.payerUUID)
	for _, p := range r.payments {
		fmt.Fprintf(h, "%s %d %q\n", p.payeeUUID, p.amountCents, p.description)
	}
	return h.Sum(nil)
}

// validatePaymentsInput checks everything that doesn't need the database.
func validatePaymentsInput(in CreatePaymentsInput) (paymentsRequest, error) {
	if in.IdempotencyKey != "" && !isValidIdempotencyKey(in.IdempotencyKey) {
		return paymentsRequest{}, &domain.ValidationError{
			Field:  "Idempotency-Key",
			Reason: fmt.Sprintf("must be 1-%d printable ASCII characters", MaxIdempotencyKeySize),
		}
	}
	payerUUID, ok := canonicalizeUUID(in.PayerFirmUUID)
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
		payeeUUID, ok := canonicalizeUUID(p.PayeeFirmUUID)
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

// isValidIdempotencyKey reports whether key is 1–MaxIdempotencyKeySize printable ASCII
// characters without spaces.
func isValidIdempotencyKey(key string) bool {
	if len(key) == 0 || len(key) > MaxIdempotencyKeySize {
		return false
	}
	for i := range len(key) {
		if key[i] < '!' || key[i] > '~' {
			return false
		}
	}
	return true
}

func paymentField(index int, name string) string {
	return fmt.Sprintf("payments[%d].%s", index, name)
}
