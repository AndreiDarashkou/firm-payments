package domain

import (
	"errors"
	"fmt"
)

var (
	// ErrNotFound means the requested entity does not exist.
	ErrNotFound = errors.New("not found")
	// ErrAlreadyExists means a unique attribute (e.g. a firm uuid) is already taken.
	ErrAlreadyExists = errors.New("already exists")
	// ErrInsufficientFunds means the payer's balance does not cover the total of a payment batch.
	ErrInsufficientFunds = errors.New("insufficient funds")
	// ErrIdempotencyKeyReused means the payer already used the idempotency key for a different request.
	ErrIdempotencyKeyReused = errors.New("idempotency key reused for a different request")
)

// ValidationError reports input that is well-formed but violates a business rule.
type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Reason)
}
