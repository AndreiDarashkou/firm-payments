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
)

// ValidationError reports input that is well-formed but violates a business rule.
type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Reason)
}
