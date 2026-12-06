# ADR 0007 — Idempotent payment requests

Status: accepted · 2026-12-06

## Context

A client that gets no answer (a `504`, a dropped connection, a crashed replica) can't tell
whether its batch was stored. If the deadline passes right after `COMMIT`, the batch is stored
but the client sees `504` (assumptions.md → Deployment and connection pool). A retry then pays
twice. The assignment doesn't mention retries, but with load-balanced instances and timeouts
they will happen, and in a payment service a double charge is the worst failure.

A unique column on `payments` can't fix this. One request creates many rows, so a per-request
key would repeat. A repeat also has to get the original answer, and a key sent with a
different body has to be detected.

## Decision

- **Optional `Idempotency-Key` header** on `POST /payments` (as in the IETF
  draft `httpapi-idempotency-key-header`). It must be 1–255 printable ASCII characters,
  otherwise `422`, field `Idempotency-Key`. Without the header the API behaves as before, so the
  request from the assignment still works unchanged.
- **New table `payment_batches`**: one row per stored request, many `payments` rows point to it
  (`payments.batch_id`). Columns: `payer_firm_id`, `idempotency_key` (NULL without the header),
  `request_hash`, `created_at`. `UNIQUE (payer_firm_id, idempotency_key)` scopes keys to the
  payer. Several NULL keys don't conflict in Postgres.
- **`request_hash`**: SHA-256 of the validated, normalized request (payer uuid, then each
  payee uuid, amount in cents and description, in order). `"6250"` and `"6250.00"` are the
  same request. Changing this encoding is a breaking change for stored keys.
- **Flow, one transaction:** `INSERT INTO payment_batches … ON CONFLICT DO NOTHING` comes
  **first**, before any firm row is locked. Then the debit, credits and payment inserts follow
  as in ADR 0004.
  - Inserted: a new request.
  - Conflict: the key is already stored. Compare hashes. If they match, the transaction rolls
    back and the response is `201` with the same body plus `Idempotent-Replayed: true`. If they
    differ: `422`, "idempotency key already used for a different request".
- **Concurrent requests with one key** (any replicas): the second `INSERT` waits on the unique
  index until the first transaction ends. If the first commits, the second becomes a replay. If
  it rolls back (`422` insufficient funds, `504`), the second runs as a new request. A waiter
  holds no firm locks yet, so no deadlock is possible.
- **Only stored batches are remembered.** `422` and `504` leave nothing behind, so a retry is
  evaluated again. That is safe because nothing was charged.
- **The service's early balance check is skipped when a key is sent.** The first request
  may have spent the money, so the replay of a stored batch would wrongly get `422`.
  The `UPDATE … WHERE balance_cents >= total` stays the authoritative check.
- Keys are kept forever (the table is small). Expiry is in `out-of-scope-plans.md`.
- No index on `payments.batch_id`: no query reads payments by batch yet.

## Alternatives

- **Unique column on `payments`**: see Context; it can't hold one key per request.
- **Server-derived key (hash of the payload) when the client sends none:** the server can't
  tell a retry from an intended identical payment (the same monthly referral fee). Those would
  be silently dropped as replays (`201`, no money moved), which is worse than a double charge.
  A time window only moves the problem: identical payments inside it are still lost, retries
  after it still pay twice. It would also break the assignment's rule that every request the
  balance covers is executed. Only the client knows its intent, so the key comes from the client.
  A non-blocking "possible duplicate" warning is a product idea (`out-of-scope-plans.md`).
- **Required header:** safer clients, but it breaks the assignment's sample request.
- **Store the full response body:** not needed. A matching hash means the same payments, so
  `total_amount` and `payments_count` follow from the request itself.
- **Look the key up before the transaction:** racy across replicas; the unique index is the
  only place where two replicas meet.
- **`INSERT` and catch `23505`:** works, but the error aborts the transaction. `ON CONFLICT DO
  NOTHING` leaves it usable, and a READ COMMITTED `SELECT` then sees the committed row.
- **Cache (Redis) for keys:** a second store that must agree with Postgres; the key would not
  be committed atomically with the payments.

## Consequences

- A client that sends a key can retry after any failure without paying twice.
- One extra row and one index entry per batch. Requests with the same key are serialized,
  but each key belongs to one client request, so that is rare.
- The schema grows by one table, documented in assumptions.md. `payments.batch_id` is NULL for
  rows stored before this change.
- The `payment_batches` table is also the natural place for later batch-level data (status,
  `GET /payment-batches/{id}`).
