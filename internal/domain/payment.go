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
	// Payer as read before the balance check. The store debits it only if Payer.Version is
	// still current, otherwise it fails with ErrConcurrentUpdate and changes nothing.
	Payer      Firm
	TotalCents int64
	Payments   []Payment
}
