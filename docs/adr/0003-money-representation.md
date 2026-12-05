# ADR 0003 — Money representation

Status: accepted · 2026-12-05

## Context

Payment amounts arrive as USD strings with at most 2 decimals (`"1200.75"`); the schema from the
assignment stores `balance_cents` / `amount_cents` as integers. A balance check must be exact:
one cent of rounding error either allows an overdraft or wrongly rejects a request.

## Decision

- **Money is `int64` cents** in Go and `BIGINT` in Postgres (assumptions.md: `INTEGER` caps at ~$21.4M).
- **Parsing without floats:** `internal/money.ParseAmount` reads the string digit by digit into
  cents, with an explicit overflow check. Strict format (digits, optional `.` and 1–2 digits, > 0);
  anything else is rejected, never rounded or normalised. Rules: `docs/assumptions.md` → Money.
- **`money.FormatCents`** renders cents back as `"1200.75"` (for responses and logs).
- **Plain `int64`, no `Cents` type** for now: values cross pgx, JSON and SQL as numbers with no
  conversion code. A named type is the first step if mixing cents with ids/counts becomes a risk.
- **Tests:** table tests for every accepted/rejected form; fuzz tests (`make fuzz`) check, with
  `math/big` as an exact reference, that every accepted string equals its value in cents and
  round-trips through `FormatCents`.

## Alternatives

- `float64`: `0.1 + 0.2 != 0.3`; unacceptable for money.
- `shopspring/decimal` or `math/big`: exact, but heavier, allocates, and the DB still stores
  integers; we need only 2 fixed decimals, so integer cents cover it without a dependency.
- Postgres `NUMERIC(…, 2)`: exact, but the assignment's schema uses integer cents and pgx would
  hand `NUMERIC` to Go as a string or decimal type anyway.
- Lenient parsing (`" 1.5 "`, `"1."`, `"01"`, rounding `1.234`): friendlier, but silently changes
  what the client meant; a payment API should reject ambiguity.

## Consequences

- Max amount and balance: `92233720368547758.07` USD; sums must be overflow-checked (phase 8).
- Only one currency with 2 decimals. Multi-currency would need a currency column and per-currency
  minor units: a new ADR.
