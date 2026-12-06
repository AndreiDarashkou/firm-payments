package domain

// Payment moves AmountCents from the payer firm to the payee firm.
type Payment struct {
	ID          int64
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
}
