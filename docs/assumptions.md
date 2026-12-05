# Assumptions

Decisions where the assignment is silent or where we deviate from it. Kept in sync with the code.

## Database schema

Column names follow the assignment exactly. Deviations:

| What | Assignment | Ours | Why |
|---|---|---|---|
| `id`, `*_firm_id` | `INTEGER` | `BIGINT`, identity | room to grow; identity lets the app create rows, explicit ids (seed) still work |
| `balance_cents`, `amount_cents` | `INTEGER` | `BIGINT` | Postgres `INTEGER` is 32-bit: max ~$21.4M per balance |
| `firms.uuid` | `TEXT` | `TEXT NOT NULL UNIQUE` | public identifier used in requests — must resolve to one firm |
| all columns | — | `NOT NULL` | no meaningful "unknown" values |

Extra constraints, a safety net behind service-level validation:

- `firms_balance_non_negative`: `balance_cents >= 0` — overdraft is impossible even on a bug.
- `payments_amount_positive`: `amount_cents > 0`.
- `payments_payer_not_payee`: a firm can't pay itself.
- Foreign keys `payments.payer_firm_id` / `payee_firm_id` → `firms.id`, with indexes
  (Postgres doesn't index FKs automatically).

Seeding with explicit ids does not advance the identity sequence, so `deploy/seed.sql` calls
`setval` afterwards.

_To be extended: status codes, validation rules, limits, non-functional numbers._
