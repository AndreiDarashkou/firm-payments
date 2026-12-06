package domain

// Payment moves AmountCents from the payer firm to the payee firm.
type Payment struct {
	PayerFirmID int64
	PayeeFirmID int64
	AmountCents int64
	Description string
}

// PaymentBatch is one bulk payment request, validated and ready to be stored atomically:
// all payments are inserted, the payer is debited the total and every payee is credited.
type PaymentBatch struct {
	// Payer as read before the balance check. The store re-checks the balance atomically when
	// it debits, so a stale Payer.BalanceCents can't cause an overdraft.
	Payer      Firm
	TotalCents int64
	Payments   []Payment
	// IdempotencyKey is the client's Idempotency-Key, unique per payer; empty if none was sent.
	IdempotencyKey string
	// RequestHash identifies the request's content, to tell a replay of the same request from a
	// reused key (ADR 0007).
	RequestHash []byte
}
