package service

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
)

// Sample firms from the assignment.
var (
	pinecrest = domain.Firm{ID: 1, UUID: "3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41", Name: "Pinecrest CPA Group", BalanceCents: 5000000}
	lopez     = domain.Firm{ID: 2, UUID: "8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10", Name: "Lopez Bookkeeping", BalanceCents: 50000}
	nair      = domain.Firm{ID: 3, UUID: "e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25", Name: "Nair Tax Services", BalanceCents: 200000}
)

// fakeFirmFinder serves firms from memory and records the uuids it was asked for.
type fakeFirmFinder struct {
	firms   []domain.Firm
	err     error
	gotUUID []string
}

func (f *fakeFirmFinder) FindByUUIDs(_ context.Context, uuids []string) ([]domain.Firm, error) {
	f.gotUUID = uuids
	if f.err != nil {
		return nil, f.err
	}
	var found []domain.Firm
	for _, firm := range f.firms {
		for _, u := range uuids {
			if firm.UUID == u {
				found = append(found, firm)
				break
			}
		}
	}
	return found, nil
}

// fakeBatchCreator records the batches it was given and returns replayed and err.
type fakeBatchCreator struct {
	replayed bool
	err      error
	batches  []domain.PaymentBatch
}

func (c *fakeBatchCreator) CreateBatch(_ context.Context, batch domain.PaymentBatch) (bool, error) {
	c.batches = append(c.batches, batch)
	return c.replayed, c.err
}

func newTestPayments(firms ...domain.Firm) (*Payments, *fakeFirmFinder, *fakeBatchCreator) {
	finder := &fakeFirmFinder{firms: firms}
	creator := &fakeBatchCreator{}
	return NewPayments(finder, creator), finder, creator
}

// sampleInput is the request from the assignment: Pinecrest pays Nair twice and Lopez once.
func sampleInput() CreatePaymentsInput {
	return CreatePaymentsInput{
		PayerFirmUUID: pinecrest.UUID,
		Payments: []PaymentInput{
			{Amount: "6250", PayeeFirmUUID: nair.UUID, Description: "Q3 advisory"},
			{Amount: "5800.5", PayeeFirmUUID: nair.UUID, Description: "Q4 advisory"},
			{Amount: "1200.75", PayeeFirmUUID: lopez.UUID, Description: "Bookkeeping"},
		},
	}
}

func TestPayments_Create_Sample(t *testing.T) {
	svc, _, creator := newTestPayments(pinecrest, lopez, nair)

	result, err := svc.Create(context.Background(), sampleInput())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	got := result.Batch
	if result.Replayed {
		t.Error("Replayed = true, want false")
	}
	if len(got.RequestHash) != 32 {
		t.Errorf("RequestHash has %d bytes, want 32 (SHA-256)", len(got.RequestHash))
	}

	want := domain.PaymentBatch{
		Payer:      pinecrest,
		TotalCents: 1325125,
		Payments: []domain.Payment{
			{PayerFirmID: 1, PayeeFirmID: 3, AmountCents: 625000, Description: "Q3 advisory"},
			{PayerFirmID: 1, PayeeFirmID: 3, AmountCents: 580050, Description: "Q4 advisory"},
			{PayerFirmID: 1, PayeeFirmID: 2, AmountCents: 120075, Description: "Bookkeeping"},
		},
		RequestHash: got.RequestHash, // its content is tested in TestPayments_Create_RequestHash
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Create returned\n %+v\nwant\n %+v", got, want)
	}
	if len(creator.batches) != 1 || !reflect.DeepEqual(creator.batches[0], want) {
		t.Errorf("stored batches = %+v, want exactly %+v", creator.batches, want)
	}
}

func TestPayments_Create_LooksUpEachFirmOnce(t *testing.T) {
	svc, finder, _ := newTestPayments(pinecrest, lopez, nair)

	in := sampleInput()
	in.PayerFirmUUID = strings.ToUpper(pinecrest.UUID) // uuids are case-insensitive
	if _, err := svc.Create(context.Background(), in); err != nil {
		t.Fatalf("Create: %v", err)
	}

	want := []string{pinecrest.UUID, nair.UUID, lopez.UUID}
	if !reflect.DeepEqual(finder.gotUUID, want) {
		t.Errorf("looked up %v, want %v", finder.gotUUID, want)
	}
}

func TestPayments_Create_ExactBalanceIsEnough(t *testing.T) {
	payer := lopez // 500.00
	svc, _, creator := newTestPayments(payer, nair)

	_, err := svc.Create(context.Background(), CreatePaymentsInput{
		PayerFirmUUID: payer.UUID,
		Payments:      []PaymentInput{{Amount: "500.00", PayeeFirmUUID: nair.UUID}},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if len(creator.batches) != 1 {
		t.Fatalf("stored %d batches, want 1", len(creator.batches))
	}
}

func TestPayments_Create_InsufficientFunds(t *testing.T) {
	payer := lopez // 500.00
	svc, _, creator := newTestPayments(payer, nair, pinecrest)

	_, err := svc.Create(context.Background(), CreatePaymentsInput{
		PayerFirmUUID: payer.UUID,
		Payments: []PaymentInput{
			{Amount: "300", PayeeFirmUUID: nair.UUID},
			{Amount: "200.01", PayeeFirmUUID: pinecrest.UUID}, // total 500.01
		},
	})
	if !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	if len(creator.batches) != 0 {
		t.Errorf("stored %d batches, want none", len(creator.batches))
	}
}

func TestPayments_Create_Validation(t *testing.T) {
	const unknownUUID = "00000000-0000-4000-8000-000000000000"
	payment := func(amount, payee, description string) PaymentInput {
		return PaymentInput{Amount: amount, PayeeFirmUUID: payee, Description: description}
	}
	tooMany := make([]PaymentInput, MaxPaymentsPerRequest+1)
	for i := range tooMany {
		tooMany[i] = payment("1", nair.UUID, "")
	}

	tests := []struct {
		name      string
		in        CreatePaymentsInput
		wantField string
	}{
		{"malformed payer uuid", CreatePaymentsInput{PayerFirmUUID: "nope", Payments: []PaymentInput{payment("1", nair.UUID, "")}}, "payer_firm_uuid"},
		{"unknown payer", CreatePaymentsInput{PayerFirmUUID: unknownUUID, Payments: []PaymentInput{payment("1", nair.UUID, "")}}, "payer_firm_uuid"},
		{"no payments", CreatePaymentsInput{PayerFirmUUID: pinecrest.UUID}, "payments"},
		{"too many payments", CreatePaymentsInput{PayerFirmUUID: pinecrest.UUID, Payments: tooMany}, "payments"},
		{"invalid amount", CreatePaymentsInput{PayerFirmUUID: pinecrest.UUID, Payments: []PaymentInput{payment("1", nair.UUID, ""), payment("1.234", nair.UUID, "")}}, "payments[1].amount"},
		{"zero amount", CreatePaymentsInput{PayerFirmUUID: pinecrest.UUID, Payments: []PaymentInput{payment("0", nair.UUID, "")}}, "payments[0].amount"},
		{"malformed payee uuid", CreatePaymentsInput{PayerFirmUUID: pinecrest.UUID, Payments: []PaymentInput{payment("1", "nope", "")}}, "payments[0].payee_firm_uuid"},
		{"unknown payee", CreatePaymentsInput{PayerFirmUUID: pinecrest.UUID, Payments: []PaymentInput{payment("1", nair.UUID, ""), payment("1", unknownUUID, "")}}, "payments[1].payee_firm_uuid"},
		{"payee is payer", CreatePaymentsInput{PayerFirmUUID: pinecrest.UUID, Payments: []PaymentInput{payment("1", strings.ToUpper(pinecrest.UUID), "")}}, "payments[0].payee_firm_uuid"},
		{"description too long", CreatePaymentsInput{PayerFirmUUID: pinecrest.UUID, Payments: []PaymentInput{payment("1", nair.UUID, strings.Repeat("ж", MaxDescriptionLength+1))}}, "payments[0].description"},
		{"idempotency key with a space", withKey(sampleInput(), "a b"), "Idempotency-Key"},
		{"idempotency key not ASCII", withKey(sampleInput(), "ключ"), "Idempotency-Key"},
		{"idempotency key too long", withKey(sampleInput(), strings.Repeat("k", MaxIdempotencyKeySize+1)), "Idempotency-Key"},
		{"total overflows int64", CreatePaymentsInput{PayerFirmUUID: pinecrest.UUID, Payments: []PaymentInput{
			payment("92233720368547758.07", nair.UUID, ""), payment("0.01", nair.UUID, ""),
		}}, "payments"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, _, creator := newTestPayments(pinecrest, lopez, nair)

			_, err := svc.Create(context.Background(), tt.in)

			var verr *domain.ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("err = %v, want *domain.ValidationError", err)
			}
			if verr.Field != tt.wantField {
				t.Errorf("field = %q (%s), want %q", verr.Field, verr.Reason, tt.wantField)
			}
			if len(creator.batches) != 0 {
				t.Errorf("stored %d batches, want none", len(creator.batches))
			}
		})
	}
}

func TestPayments_Create_DescriptionAtLimitIsAccepted(t *testing.T) {
	svc, _, _ := newTestPayments(pinecrest, nair)
	_, err := svc.Create(context.Background(), CreatePaymentsInput{
		PayerFirmUUID: pinecrest.UUID,
		Payments:      []PaymentInput{{Amount: "1", PayeeFirmUUID: nair.UUID, Description: strings.Repeat("ж", MaxDescriptionLength)}},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
}

func TestPayments_Create_StoreErrorsArePassedThrough(t *testing.T) {
	// ErrInsufficientFunds from the store: the balance dropped after the service's own check.
	for _, storeErr := range []error{domain.ErrInsufficientFunds, errors.New("connection reset")} {
		t.Run(storeErr.Error(), func(t *testing.T) {
			svc, _, creator := newTestPayments(pinecrest, lopez, nair)
			creator.err = storeErr

			_, err := svc.Create(context.Background(), sampleInput())
			if !errors.Is(err, storeErr) {
				t.Fatalf("err = %v, want it to wrap %v", err, storeErr)
			}
		})
	}
}

func TestPayments_Create_FinderErrorIsWrapped(t *testing.T) {
	svc, finder, creator := newTestPayments()
	finder.err = fmt.Errorf("db down")

	_, err := svc.Create(context.Background(), sampleInput())
	if !errors.Is(err, finder.err) {
		t.Fatalf("err = %v, want it to wrap %v", err, finder.err)
	}
	if len(creator.batches) != 0 {
		t.Errorf("stored %d batches, want none", len(creator.batches))
	}
}

func withKey(in CreatePaymentsInput, key string) CreatePaymentsInput {
	in.IdempotencyKey = key
	return in
}

func TestPayments_Create_PassesIdempotencyKeyToStore(t *testing.T) {
	svc, _, creator := newTestPayments(pinecrest, lopez, nair)
	key := strings.Repeat("k", MaxIdempotencyKeySize) // at the limit

	if _, err := svc.Create(context.Background(), withKey(sampleInput(), key)); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if len(creator.batches) != 1 || creator.batches[0].IdempotencyKey != key {
		t.Errorf("stored batches = %+v, want one with the key", creator.batches)
	}
}

func TestPayments_Create_ReplayIsReported(t *testing.T) {
	// The first request spent the money: with a key the store decides, not the fast check.
	payer := lopez
	payer.BalanceCents = 0
	svc, _, creator := newTestPayments(payer, nair)
	creator.replayed = true

	in := CreatePaymentsInput{
		PayerFirmUUID:  payer.UUID,
		Payments:       []PaymentInput{{Amount: "500", PayeeFirmUUID: nair.UUID}},
		IdempotencyKey: "order-42",
	}
	result, err := svc.Create(context.Background(), in)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !result.Replayed {
		t.Error("Replayed = false, want true")
	}
	if result.Batch.TotalCents != 50000 || len(result.Batch.Payments) != 1 {
		t.Errorf("batch = %+v, want total 50000 with one payment", result.Batch)
	}
}

func TestPayments_Create_RequestHash(t *testing.T) {
	hashOf := func(t *testing.T, in CreatePaymentsInput) []byte {
		t.Helper()
		svc, _, _ := newTestPayments(pinecrest, lopez, nair)
		result, err := svc.Create(context.Background(), in)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		return result.Batch.RequestHash
	}
	base := hashOf(t, sampleInput())

	same := map[string]func(*CreatePaymentsInput){
		"amount spelled with decimals": func(in *CreatePaymentsInput) { in.Payments[0].Amount = "6250.00" },
		"uuids in upper case": func(in *CreatePaymentsInput) {
			in.PayerFirmUUID = strings.ToUpper(in.PayerFirmUUID)
			in.Payments[2].PayeeFirmUUID = strings.ToUpper(in.Payments[2].PayeeFirmUUID)
		},
		"another idempotency key": func(in *CreatePaymentsInput) { in.IdempotencyKey = "other" },
	}
	different := map[string]func(*CreatePaymentsInput){
		"amount":           func(in *CreatePaymentsInput) { in.Payments[0].Amount = "6250.01" },
		"payee":            func(in *CreatePaymentsInput) { in.Payments[0].PayeeFirmUUID = lopez.UUID },
		"description":      func(in *CreatePaymentsInput) { in.Payments[0].Description += " " },
		"order":            func(in *CreatePaymentsInput) { in.Payments[0], in.Payments[2] = in.Payments[2], in.Payments[0] },
		"one payment less": func(in *CreatePaymentsInput) { in.Payments = in.Payments[:2] },
		// Descriptions are quoted, so text can't be shifted between payments unnoticed.
		"text moved between descriptions": func(in *CreatePaymentsInput) {
			in.Payments[0].Description, in.Payments[1].Description = "Q3 advisory Q4", "advisory"
		},
	}
	for name, change := range same {
		t.Run("same/"+name, func(t *testing.T) {
			in := sampleInput()
			change(&in)
			if got := hashOf(t, in); !reflect.DeepEqual(got, base) {
				t.Error("hash changed, want the same")
			}
		})
	}
	for name, change := range different {
		t.Run("different/"+name, func(t *testing.T) {
			in := sampleInput()
			change(&in)
			if got := hashOf(t, in); reflect.DeepEqual(got, base) {
				t.Error("hash unchanged, want a different one")
			}
		})
	}
}
