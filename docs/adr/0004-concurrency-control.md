# ADR 0004 — Concurrency control for bulk payments

Status: accepted · 2026-12-06 (supersedes the optimistic lock from phase 8)

## Context

Several app instances debit and credit the same firms at the same time; a firm can be payer in
one request and payee in another. Phase 8 used an optimistic lock: read the payer, then
`UPDATE … WHERE version = $read`, and every credit also bumped `version`. A smoke test with
20 parallel requests from one payer gave 5×`201` and 15×`409`. Two problems:

- `409` is not the real answer. Clients must retry until they get `201` or `422`.
- Incoming money conflicts too: a firm that gets paid while it pays gets `409`, so a busy firm
  can be starved.

The only fact the decision depends on is *balance ≥ total*. Postgres can check that inside the
write itself.

## Decision

- **Conditional debit.** In one transaction, in firm id order:
  `UPDATE firms SET balance_cents = balance_cents - $total, version = version + 1
  WHERE id = $payer AND balance_cents >= $total`. Zero rows → `ErrInsufficientFunds` → `422`,
  and the transaction rolls back. Payees: `balance_cents + $sum`, no condition.
- **The `UPDATE` takes the row lock.** A concurrent request on the same firm waits for the first
  one to commit. Postgres (READ COMMITTED) then re-evaluates the `WHERE` against the new row,
  so the check always sees the latest balance. Requests queue up instead of failing.
- **No deadlocks:** every transaction locks rows in ascending firm id order (payer included),
  and the `payments` FK checks only need locks the transaction already holds.
- **No retries needed:** no serialization failures (READ COMMITTED) and no deadlocks. Any other
  error is a `500`.
- **The service keeps its early check** on the unlocked read. It is a fast `422` without opening
  a transaction; the authoritative check is the `UPDATE`.
- **`409 concurrent update` is removed** from the API (`domain.ErrConcurrentUpdate` is deleted).
- **`version`** stays and is still incremented on every balance change, as a change counter for a
  later ETag or audit. Nothing reads it. The column is kept (no migration); dropping it would be
  a separate expand/contract step.
- The `firms_balance_non_negative` CHECK stays as the safety net. If it ever fires, that's a bug
  → `500`.

## Alternatives

- **Optimistic lock + server retry with backoff:** still `409` after N attempts under load, wasted
  transactions, and tuning (attempts, jitter). Its advantage, holding no locks, is irrelevant
  here: the locks are held for one short transaction.
- **`SELECT … FOR UPDATE` in id order, check in Go, then `UPDATE`:** same locking behaviour, one
  extra round trip, and the rule moves from SQL into Go between two statements.
- **SERIALIZABLE isolation:** correct, but needs a retry loop for `40001`; no gain over row locks.
- **Advisory locks per firm:** the same as row locks, but manual and easy to leak.

## Consequences

- Concurrent requests from one payer are serialized on its row. Throughput per payer is bounded
  by the transaction time (a few ms). Different payers run in parallel.
- A waiting request holds a pooled DB connection. The pool size and the payment limit
  (1000 payments, about 1000 rows locked at most) bound this (assumptions.md → Connection pool).
  A `lock_timeout`/request timeout comes with hardening (phase 10).
- Outcomes are deterministic: N requests that only partly fit the balance give exactly as many
  `201`s as fit, and `422` for the rest.
