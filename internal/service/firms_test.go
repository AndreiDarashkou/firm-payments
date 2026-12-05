package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
)

// fakeFirmStore is an in-memory FirmStore.
type fakeFirmStore struct {
	byUUID    map[string]domain.Firm
	createErr error
	getCalls  int
}

func newFakeFirmStore(firms ...domain.Firm) *fakeFirmStore {
	s := &fakeFirmStore{byUUID: map[string]domain.Firm{}}
	for _, f := range firms {
		s.byUUID[f.UUID] = f
	}
	return s
}

func (s *fakeFirmStore) Create(_ context.Context, f domain.Firm) (domain.Firm, error) {
	if s.createErr != nil {
		return domain.Firm{}, s.createErr
	}
	f.ID = int64(len(s.byUUID) + 1)
	s.byUUID[f.UUID] = f
	return f, nil
}

func (s *fakeFirmStore) GetByUUID(_ context.Context, uuid string) (domain.Firm, error) {
	s.getCalls++
	f, ok := s.byUUID[uuid]
	if !ok {
		return domain.Firm{}, domain.ErrNotFound
	}
	return f, nil
}

const testUUID = "3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41"

func TestFirms_Create(t *testing.T) {
	tests := []struct {
		name      string
		in        CreateFirmInput
		want      domain.Firm
		wantField string // non-empty: expect a ValidationError for this field
	}{
		{
			name: "valid, name trimmed",
			in:   CreateFirmInput{Name: "  Pinecrest CPA Group ", BalanceCents: 5000000},
			want: domain.Firm{ID: 1, UUID: testUUID, Name: "Pinecrest CPA Group", BalanceCents: 5000000},
		},
		{
			name: "zero balance is allowed",
			in:   CreateFirmInput{Name: "New Firm"},
			want: domain.Firm{ID: 1, UUID: testUUID, Name: "New Firm"},
		},
		{
			name: "max length counted in characters, not bytes",
			in:   CreateFirmInput{Name: strings.Repeat("ж", MaxFirmNameLength)},
			want: domain.Firm{ID: 1, UUID: testUUID, Name: strings.Repeat("ж", MaxFirmNameLength)},
		},
		{name: "empty name", in: CreateFirmInput{Name: ""}, wantField: "name"},
		{name: "blank name", in: CreateFirmInput{Name: " \t\n"}, wantField: "name"},
		{name: "name too long", in: CreateFirmInput{Name: strings.Repeat("a", MaxFirmNameLength+1)}, wantField: "name"},
		{name: "negative balance", in: CreateFirmInput{Name: "A", BalanceCents: -1}, wantField: "balance_cents"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewFirms(newFakeFirmStore())
			svc.newUUID = func() string { return testUUID }

			got, err := svc.Create(context.Background(), tt.in)

			if tt.wantField != "" {
				var verr *domain.ValidationError
				if !errors.As(err, &verr) || verr.Field != tt.wantField {
					t.Fatalf("err = %v, want ValidationError on %q", err, tt.wantField)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestFirms_Create_GeneratesUUID(t *testing.T) {
	svc := NewFirms(newFakeFirmStore())

	a, err := svc.Create(context.Background(), CreateFirmInput{Name: "A"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.Create(context.Background(), CreateFirmInput{Name: "B"})
	if err != nil {
		t.Fatal(err)
	}

	if c, ok := CanonicalizeUUID(a.UUID); !ok || c != a.UUID {
		t.Errorf("uuid %q is not in canonical form", a.UUID)
	}
	if a.UUID == b.UUID {
		t.Errorf("two firms got the same uuid %q", a.UUID)
	}
}

func TestFirms_Create_StoreErrorIsWrapped(t *testing.T) {
	store := newFakeFirmStore()
	store.createErr = domain.ErrAlreadyExists

	_, err := NewFirms(store).Create(context.Background(), CreateFirmInput{Name: "A"})
	if !errors.Is(err, domain.ErrAlreadyExists) {
		t.Fatalf("err = %v, want it to wrap ErrAlreadyExists", err)
	}
}

func TestFirms_Get(t *testing.T) {
	firm := domain.Firm{ID: 1, UUID: testUUID, Name: "Pinecrest", BalanceCents: 100}

	tests := []struct {
		name         string
		uuid         string
		want         domain.Firm
		wantErr      error
		wantGetCalls int
	}{
		{name: "found", uuid: testUUID, want: firm, wantGetCalls: 1},
		{name: "upper case is canonicalised", uuid: strings.ToUpper(testUUID), want: firm, wantGetCalls: 1},
		{name: "unknown uuid", uuid: "8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10", wantErr: domain.ErrNotFound, wantGetCalls: 1},
		{name: "malformed uuid never reaches the store", uuid: "not-a-uuid", wantErr: domain.ErrNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeFirmStore(firm)
			got, err := NewFirms(store).Get(context.Background(), tt.uuid)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
			if store.getCalls != tt.wantGetCalls {
				t.Errorf("store calls = %d, want %d", store.getCalls, tt.wantGetCalls)
			}
		})
	}
}
