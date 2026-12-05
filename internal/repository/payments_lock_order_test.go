package repository

import (
	"reflect"
	"testing"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
)

func TestToBalanceChanges_NetsPerFirmInIDOrder(t *testing.T) {
	batch := domain.PaymentBatch{
		Payer:      domain.Firm{ID: 5},
		TotalCents: 1000,
		Payments: []domain.Payment{
			{PayeeFirmID: 9, AmountCents: 100},
			{PayeeFirmID: 2, AmountCents: 300},
			{PayeeFirmID: 9, AmountCents: 200},
			{PayeeFirmID: 7, AmountCents: 400},
		},
	}

	want := []balanceChange{
		{firmID: 2, deltaCents: 300},
		{firmID: 5, deltaCents: -1000}, // the payer takes its place in id order, not first
		{firmID: 7, deltaCents: 400},
		{firmID: 9, deltaCents: 300},
	}
	// Map iteration order is random: repeat to make an unsorted result show up.
	for range 20 {
		if got := toBalanceChanges(batch); !reflect.DeepEqual(got, want) {
			t.Fatalf("toBalanceChanges = %+v, want %+v", got, want)
		}
	}
}
