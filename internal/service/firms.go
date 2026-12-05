// Package service holds the business rules. It depends on storage only through
// small interfaces declared here, so it can be tested without a database.
package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
)

// MaxFirmNameLength limits firm names, in characters.
const MaxFirmNameLength = 200

// FirmStore is the persistence the firm service needs.
type FirmStore interface {
	Create(ctx context.Context, f domain.Firm) (domain.Firm, error)
	GetByUUID(ctx context.Context, uuid string) (domain.Firm, error)
}

// CreateFirmInput is the input for Firms.Create.
type CreateFirmInput struct {
	Name         string
	BalanceCents int64
}

// Firms implements firm use cases.
type Firms struct {
	store   FirmStore
	newUUID func() string
}

// NewFirms returns a firm service backed by store.
func NewFirms(store FirmStore) *Firms {
	return &Firms{store: store, newUUID: func() string { return uuid.New().String() }}
}

// Create validates the input and stores a new firm with a generated uuid.
func (s *Firms) Create(ctx context.Context, in CreateFirmInput) (domain.Firm, error) {
	name := strings.TrimSpace(in.Name)
	switch {
	case name == "":
		return domain.Firm{}, &domain.ValidationError{Field: "name", Reason: "must not be empty"}
	case utf8.RuneCountInString(name) > MaxFirmNameLength:
		return domain.Firm{}, &domain.ValidationError{Field: "name", Reason: fmt.Sprintf("must be at most %d characters", MaxFirmNameLength)}
	case in.BalanceCents < 0:
		return domain.Firm{}, &domain.ValidationError{Field: "balance_cents", Reason: "must not be negative"}
	}

	f, err := s.store.Create(ctx, domain.Firm{UUID: s.newUUID(), Name: name, BalanceCents: in.BalanceCents})
	if err != nil {
		return domain.Firm{}, fmt.Errorf("create firm: %w", err)
	}
	return f, nil
}

// Get returns the firm with the given public uuid. A malformed uuid can't match
// any firm, so it is reported as domain.ErrNotFound.
func (s *Firms) Get(ctx context.Context, firmUUID string) (domain.Firm, error) {
	canonical, ok := CanonicalizeUUID(firmUUID)
	if !ok {
		return domain.Firm{}, domain.ErrNotFound
	}
	f, err := s.store.GetByUUID(ctx, canonical)
	if err != nil {
		return domain.Firm{}, fmt.Errorf("get firm %s: %w", canonical, err)
	}
	return f, nil
}

// CanonicalizeUUID parses s and returns it in canonical lowercase form, so that
// "3F1C9A2E-..." and "3f1c9a2e-..." find the same firm.
func CanonicalizeUUID(s string) (string, bool) {
	u, err := uuid.Parse(s)
	if err != nil {
		return "", false
	}
	return u.String(), true
}
