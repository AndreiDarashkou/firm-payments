// Package money converts between dollar amount strings and int64 cents without floating point.
package money

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// ErrInvalidAmount is returned (wrapped, with the reason) for any amount string ParseAmount rejects.
var ErrInvalidAmount = errors.New("invalid amount")

const maxFractionDigits = 2

// ParseAmount converts a positive dollar amount such as "1200.75" into cents.
//
// Accepted format: ASCII digits, optionally followed by "." and 1–2 digits ("12", "12.5", "12.50").
// Rejected: signs, zero, whitespace, exponents, separators, leading zeros ("01"), "1." and ".5",
// more than 2 decimals and values that do not fit into int64 cents.
func ParseAmount(s string) (int64, error) {
	dollars, fraction, hasDot := strings.Cut(s, ".")
	if !isDigits(dollars) {
		return 0, invalidAmount("want digits before the decimal point")
	}
	if len(dollars) > 1 && dollars[0] == '0' {
		return 0, invalidAmount("leading zeros are not allowed")
	}
	if hasDot {
		if !isDigits(fraction) {
			return 0, invalidAmount("want 1 or 2 digits after the decimal point")
		}
		if len(fraction) > maxFractionDigits {
			return 0, invalidAmount("more than 2 decimal places")
		}
	}

	var cents int64
	for _, digit := range dollars + fraction + strings.Repeat("0", maxFractionDigits-len(fraction)) {
		d := int64(digit - '0')
		if cents > (math.MaxInt64-d)/10 {
			return 0, invalidAmount("too large")
		}
		cents = cents*10 + d
	}
	if cents == 0 {
		return 0, invalidAmount("must be positive")
	}
	return cents, nil
}

// FormatCents renders cents as a dollar string with exactly two decimals, e.g. 120075 -> "1200.75".
func FormatCents(cents int64) string {
	sign := ""
	magnitude := uint64(cents)
	if cents < 0 {
		sign = "-"
		magnitude = -magnitude // wraps correctly for math.MinInt64
	}
	return fmt.Sprintf("%s%d.%02d", sign, magnitude/100, magnitude%100)
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func invalidAmount(reason string) error {
	return fmt.Errorf("%w: %s", ErrInvalidAmount, reason)
}
