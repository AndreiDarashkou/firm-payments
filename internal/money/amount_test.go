package money

import (
	"errors"
	"math"
	"math/big"
	"testing"
)

func TestParseAmount_Valid(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want int64
	}{
		{"whole dollars", "1200", 120000},
		{"one decimal", "1200.7", 120070},
		{"two decimals", "1200.75", 120075},
		{"one cent", "0.01", 1},
		{"ten cents with one decimal", "0.1", 10},
		{"zero dollars with cents", "0.50", 50},
		{"trailing zero decimals", "5.00", 500},
		{"max int64 cents", "92233720368547758.07", math.MaxInt64},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseAmount(tt.in)
			if err != nil {
				t.Fatalf("ParseAmount(%q) error = %v, want nil", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("ParseAmount(%q) = %d, want %d", tt.in, got, tt.want)
			}
		})
	}
}

func TestParseAmount_Invalid(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{"empty", ""},
		{"zero", "0"},
		{"zero with decimals", "0.00"},
		{"negative", "-1.00"},
		{"plus sign", "+1.00"},
		{"three decimals", "1.234"},
		{"dot without decimals", "1."},
		{"dot without dollars", ".50"},
		{"only dot", "."},
		{"two dots", "1.2.3"},
		{"leading zero", "01.50"},
		{"exponent", "1e3"},
		{"leading space", " 1.00"},
		{"trailing space", "1.00 "},
		{"thousands separator", "1,000.00"},
		{"comma as decimal separator", "1,50"},
		{"currency sign", "$1.00"},
		{"letters", "abc"},
		{"hex", "0x10"},
		{"non-ascii digits", "١٢"},
		{"overflow dollars", "92233720368547758.08"},
		{"overflow huge", "99999999999999999999999"},
		{"nan", "NaN"},
		{"infinity", "Inf"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseAmount(tt.in)
			if !errors.Is(err, ErrInvalidAmount) {
				t.Fatalf("ParseAmount(%q) = (%d, %v), want ErrInvalidAmount", tt.in, got, err)
			}
		})
	}
}

func TestFormatCents(t *testing.T) {
	tests := []struct {
		name  string
		cents int64
		want  string
	}{
		{"zero", 0, "0.00"},
		{"one cent", 1, "0.01"},
		{"ten cents", 10, "0.10"},
		{"whole dollar", 100, "1.00"},
		{"dollars and cents", 120075, "1200.75"},
		{"negative", -5, "-0.05"},
		{"negative dollars", -120075, "-1200.75"},
		{"max int64", math.MaxInt64, "92233720368547758.07"},
		{"min int64", math.MinInt64, "-92233720368547758.08"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FormatCents(tt.cents); got != tt.want {
				t.Errorf("FormatCents(%d) = %q, want %q", tt.cents, got, tt.want)
			}
		})
	}
}

// FuzzParseAmount checks invariants on arbitrary input: no panics; every accepted
// amount is positive, equals the exact decimal value of the input (math/big as the
// reference) and survives a FormatCents -> ParseAmount round trip.
func FuzzParseAmount(f *testing.F) {
	for _, seed := range []string{"1200.75", "0.01", "1", "1.5", "0", "-1", "1e3", "1.234",
		" 1", "01", ".5", "92233720368547758.07", "92233720368547758.08"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		cents, err := ParseAmount(s)
		if err != nil {
			if !errors.Is(err, ErrInvalidAmount) {
				t.Fatalf("ParseAmount(%q) error = %v, want ErrInvalidAmount", s, err)
			}
			return
		}
		if cents <= 0 {
			t.Fatalf("ParseAmount(%q) = %d, want > 0", s, cents)
		}
		exact, ok := new(big.Rat).SetString(s)
		if !ok {
			t.Fatalf("ParseAmount accepted %q, math/big does not parse it", s)
		}
		if want := new(big.Rat).SetInt64(cents); exact.Mul(exact, big.NewRat(100, 1)).Cmp(want) != 0 {
			t.Fatalf("ParseAmount(%q) = %d, exact value × 100 = %s", s, cents, exact.FloatString(2))
		}
		back, err := ParseAmount(FormatCents(cents))
		if err != nil || back != cents {
			t.Fatalf("round trip %q -> %d -> %q -> (%d, %v)", s, cents, FormatCents(cents), back, err)
		}
	})
}

// FuzzFormatCents checks that every positive cents value formats to a string ParseAmount
// reads back unchanged.
func FuzzFormatCents(f *testing.F) {
	for _, seed := range []int64{1, 99, 100, 120075, math.MaxInt64} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, cents int64) {
		if cents <= 0 {
			t.Skip("only positive amounts are parseable")
		}
		s := FormatCents(cents)
		got, err := ParseAmount(s)
		if err != nil || got != cents {
			t.Fatalf("FormatCents(%d) = %q, ParseAmount -> (%d, %v)", cents, s, got, err)
		}
	})
}
