package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
)

func TestFirms_CreateAndGet(t *testing.T) {
	repo := NewFirms(openTestDB(t))
	ctx := context.Background()

	in := domain.Firm{ID: 999, UUID: "3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41", Name: "Pinecrest", BalanceCents: 5000000}
	created, err := repo.Create(ctx, in)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID != 1 {
		t.Errorf("ID = %d, want 1 (assigned by the database, input ID ignored)", created.ID)
	}

	got, err := repo.GetByUUID(ctx, in.UUID)
	if err != nil {
		t.Fatalf("GetByUUID: %v", err)
	}
	if got != created {
		t.Errorf("GetByUUID = %+v, want %+v", got, created)
	}
}

func TestFirms_Create_DuplicateUUID(t *testing.T) {
	repo := NewFirms(openTestDB(t))
	ctx := context.Background()

	f := domain.Firm{UUID: "3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41", Name: "A"}
	if _, err := repo.Create(ctx, f); err != nil {
		t.Fatal(err)
	}
	f.Name = "B"
	if _, err := repo.Create(ctx, f); !errors.Is(err, domain.ErrAlreadyExists) {
		t.Fatalf("err = %v, want ErrAlreadyExists", err)
	}
}

func TestFirms_Create_NegativeBalanceRejectedByDB(t *testing.T) {
	repo := NewFirms(openTestDB(t))

	_, err := repo.Create(context.Background(), domain.Firm{UUID: "u", Name: "A", BalanceCents: -1})
	if err == nil || errors.Is(err, domain.ErrAlreadyExists) {
		t.Fatalf("err = %v, want a check constraint violation", err)
	}
}

func TestFirms_GetByUUID_NotFound(t *testing.T) {
	repo := NewFirms(openTestDB(t))

	if _, err := repo.GetByUUID(context.Background(), "8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}
