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
| `firms.version` | — | `BIGINT NOT NULL DEFAULT 0` | change counter, incremented on every balance change (migration 0003); not checked since ADR 0004 |
| `payment_batches` | — | new table: `id`, `payer_firm_id`, `idempotency_key` (nullable), `request_hash`, `created_at` | one row per stored request; idempotency (ADR 0007, migration 0004) |
| `payments.batch_id` | — | `BIGINT` FK → `payment_batches.id`, nullable | links the payments of one request; NULL for rows stored before migration 0004 |

Extra constraints, a safety net behind service-level validation:

- `firms_balance_non_negative`: `balance_cents >= 0` — overdraft is impossible even on a bug
  (the debit itself already checks the balance, ADR 0004; a violation would be a `500`).
- `payments_amount_positive`: `amount_cents > 0`.
- `payments_payer_not_payee`: a firm can't pay itself.
- Foreign keys `payments.payer_firm_id` / `payee_firm_id` → `firms.id`, with indexes
  (Postgres doesn't index FKs automatically).

## Indexes

| Index | Used by |
|---|---|
| `firms_pkey (id)` | balance `UPDATE … WHERE id = $1` (debit and credits); FK checks on `INSERT INTO payments` |
| `firms_uuid_key (uuid)`, unique | firm lookup `WHERE uuid = ANY($1)` / `= $1`; guarantees one firm per uuid |
| `payments_pkey (id)` | primary key; no reads by id yet |
| `payments_payer_firm_id_idx`, `payments_payee_firm_id_idx` | **no query reads them yet** (0 scans after ~806k inserts in load tests) |
| `payment_batches_payer_key_unique (payer_firm_id, idempotency_key)`, unique | idempotency key per payer: `ON CONFLICT` and the replay lookup; also covers the FK to `firms` |

- No index on `payments.batch_id`: no query reads payments by batch yet (ADR 0007). Its FK only
  matters for deleting a batch, which never happens.

- No index on `balance_cents` or `version`: the balance condition is checked on the one row
  already found by `id` (verified with `EXPLAIN`).
- The two `payments` FK indexes are **deliberately added up front**, although they only cost
  writes today (each insert updates both; ~7 MB each at ~806k rows; load tests show no
  noticeable effect: `test/load/results.md`). Reasons:
  1. Postgres doesn't index foreign keys. Without them, deleting a firm or changing its `id` would
     scan all of `payments` to find references (firms are never deleted today).
  2. A firm's payment history (`GET /firms/{uuid}/payments`) is the obvious next query.
  3. Adding them later means an index on a large table. By our rules that can't go into a
     migration, and a DBA would have to apply it separately.
- The comment in migration 0002 says they serve "payments of a firm" lookups. No such query exists
  yet; migrations are never edited, so this section is the correction.
- If a release ships without the history endpoint and write cost ever matters, a new migration
  can drop them.

Seeding with explicit ids does not advance the identity sequence, so `deploy/seed.sql` calls
`setval` afterwards.

## HTTP API conventions

- Request and response bodies are JSON; field names are `snake_case` as in the assignment.
- Request bodies: one JSON object, max 1 MiB.
- **Strict schema: unknown fields are rejected** (`400 unknown field "x"`), not ignored. A
  misspelt field (`payee_uuid`) in a payment request must fail loudly, not be dropped. The
  trade-off: adding an optional request field later needs clients and server updated in the
  right order (server first).
- Errors: `{"error": "<message>", "field": "<field, if any>"}`. Internal details (SQL, hosts,
  Go type names) are logged, never returned. A wrong JSON type gives `400` with the field path
  and the expected JSON type: `{"error": "must be a string", "field": "payments[0].amount"}`.
- Firm uuids in requests are case-insensitive and normalised to the canonical lowercase form;
  the internal `id` is never exposed.

| Status | When |
|---|---|
| `400` | malformed JSON, wrong field types, unknown fields, more than one JSON value |
| `404` | unknown or malformed firm uuid in the path |
| `409` | uniqueness conflict (firm uuid) |
| `413` | body larger than 1 MiB |
| `422` | well-formed request that breaks a business rule: validation, unknown firm in the body, insufficient funds, idempotency key reused for a different request |
| `500` | unexpected error (details only in logs) |
| `504` | request took longer than `REQUEST_TIMEOUT` (30s): `{"error": "request timeout"}`; nothing was stored |

## Firms API (auxiliary)

Not required by the assignment; exists to set up and inspect data.

- `POST /firms` `{"name": "...", "balance_cents": 0}` → `201` + `Location: /firms/{uuid}`.
  The uuid is generated by the server. `name`: trimmed, 1–200 characters; `balance_cents` ≥ 0.
- `GET /firms/{uuid}` → `200 {"uuid", "name", "balance_cents"}`.
- Balances are integer cents here: it's an admin/test helper and integers are unambiguous.
  Payment amounts use the assignment's dollar-string format.

## Money

Integer cents (`int64`) everywhere: Go code, `BIGINT` columns. Never floats. ADR 0003.

Payment `amount` string (`internal/money.ParseAmount`):

- Format: ASCII digits, optionally `.` and 1–2 digits: `"12"`, `"12.5"`, `"12.50"`.
- Must be positive: `"0"` and `"0.00"` are rejected.
- Rejected: signs (`-1`, `+1`), whitespace, exponents (`1e3`), thousands separators (`1,000`),
  currency signs, `"1."`, `".5"`, more than 2 decimals (`1.234`, no rounding), leading zeros
  (`01.50`), non-ASCII digits, values above `92233720368547758.07` (int64 cents).
- An invalid amount gives `422` (field-level validation error), like other business-rule violations.
- The sum of all amounts in one request must also fit into int64 — checked when payments are added (phase 8).

## Payments API

`POST /payments` with the request from the assignment →
`201 {"payer_firm_uuid": "...", "total_amount": "13251.25", "payments_count": 3}`.
Payments have no public id, so the response summarises the batch.

Validation (all `422` with `field`, nothing is stored):

| Field | Rule |
|---|---|
| `payer_firm_uuid` | a valid uuid of an existing firm |
| `payments` | 1–1000 items; the total must fit into int64 cents |
| `payments[i].amount` | see Money above |
| `payments[i].payee_firm_uuid` | a valid uuid of an existing firm, not the payer |
| `payments[i].description` | at most 1000 characters; may be empty; stored as sent (not trimmed) |

- An unknown firm in the request **body** is `422` (the request is invalid), not `404` (that is
  for an unknown resource in the **path**).
- Several payments to the same payee are allowed: each is stored, the payee is credited once
  with their sum.
- Balance lower than the total → `422 {"error": "insufficient funds"}`; an exactly equal balance is enough.
- Atomicity: one transaction inserts all payments, debits the payer, credits the payees.
- Concurrency (ADR 0004): the payer is debited with
  `UPDATE … WHERE balance_cents >= total`. The row lock makes the check and the debit atomic
  across instances. Concurrent requests on the same firm wait for each other instead of failing:
  each one gets `201` or `422` based on the balance at its turn. All balance updates run in firm id
  order, so opposite payments (A→B, B→A) can't deadlock. There is no `409` for payments and no
  retry is needed.

### Processing a batch

- **No partial batches.** Payments of one request are not processed one by one: one
  transaction checks the total, writes all balance changes and inserts all rows. The result is
  either the whole batch or nothing. If the process or the database dies mid-way, Postgres
  rolls the open transaction back. The only uncertain case is the client not getting the
  answer to a committed request (timeout, dropped connection); a retry with the same
  `Idempotency-Key` resolves it (below).
- **Order inside a batch doesn't matter.** The decision is made on the total, not payment by
  payment, so no payment can be "the one that didn't fit". Payments are stored in request order.
  Balance updates run in firm id order, which only serves locking (no deadlocks).
- **Order between batches** is the order in which they reach the payer's row lock (arrival at the
  database), not a client timestamp. The request has no date field. Ordering by a client-supplied
  date would need a queue and delayed execution: out of scope. `payment_batches.created_at` records
  when each batch was stored.
- Accepting only the payments that fit ("pay what you can") is a product change, not a bug fix:
  `out-of-scope-plans.md`.

### Idempotency (ADR 0007)

- Optional `Idempotency-Key` header, 1–255 printable ASCII characters without spaces
  (otherwise `422`, field `Idempotency-Key`). Keys are scoped to the payer and kept forever.
- Same key, same request → `201` with the same body and `Idempotent-Replayed: true`; nothing is
  charged again, even if the balance no longer covers the total.
- Same key, different request → `422 {"error": "already used for a different request", "field":
  "Idempotency-Key"}`. "Same" means the same payer and the same payments in the same order:
  amounts compared in cents (`"30"` = `"30.00"`), uuids case-insensitive, descriptions exact.
- Only stored batches occupy a key. After `422` or `504` nothing is stored, so a retry with the
  key is evaluated again.
- Concurrent requests with one key (any replicas) wait for each other on the unique index:
  exactly one is charged, the others are replays.
- Without the header nothing changes: a resent request is a new batch and is charged again if the
  balance allows (e2e `TestRace_DoubleSubmitIsChargedOnlyIfFundsAllow`).

## Network access

`deploy/docker-compose.yml`, comments there:

```
host ──8080──▶ nginx ──[backend]──▶ app ×3 ──[data]──▶ db
```

- Only nginx publishes a port. App replicas and Postgres publish none.
- `backend` (nginx, app) and `data` (app, db) are Docker `internal` networks: no route to the
  host or the internet. Only the app replicas can reach Postgres; nginx can't.
- Swagger UI (`swagger-ui`, API docs) sits on `backend` too and is reachable only through nginx
  at `/docs`; it serves static files and the spec, its "Try it out" calls go through nginx.
- Local development: `make db-up` adds `deploy/docker-compose.dev.yml`, which publishes Postgres
  on `127.0.0.1:5432` (loopback only). Admin access: `make psql` (docker exec, no port).
- nginx hides its version (`server_tokens off`).
- No TLS: out of scope for the assignment (local compose only), see `out-of-scope-plans.md`.
- Out of scope, see `out-of-scope-plans.md`: DB credentials from secrets instead of compose, a
  separate DB role for migrations vs the app (least privilege), authentication, threat model.

## Deployment and connection pool

`deploy/docker-compose.yml`: nginx (only published port, `8080`) → 3 app replicas → one Postgres.
nginx balances round-robin and retries on another replica only if a connection can't be made,
never after a `POST` was sent (ADR 0005).

Pool per replica: `pool_max_conns=10` in `DATABASE_URL` (pgxpool; stripped from the URL used
for migrations).

- Budget: replicas × pool ≤ Postgres `max_connections` minus headroom for migrations, admin
  and monitoring. 3 × 10 = 30 of the default 100; headroom covers scaling to about 8 replicas.
- A payment transaction holds a connection while it waits for a locked firm row. Requests to one
  hot payer are serialized by the row lock anyway, so a bigger pool only means more connections
  waiting. When all 10 are busy, further requests wait in the pool queue.
- Waiting is bounded by the request deadline `REQUEST_TIMEOUT` (30s): when it passes, pgx
  cancels the wait (pool queue, row lock or query), the transaction rolls back and the client gets
  `504`. If the deadline passes right after `COMMIT`, the payment is stored although the client
  saw `504`. A retry with the same `Idempotency-Key` is always safe; without a key it can pay
  twice.
- Timeouts are layered so the innermost one fires first: app request deadline 30s < nginx
  `proxy_read_timeout` 35s (change both together: `deploy/docker-compose.yml`, `deploy/nginx.conf`);
  `http.Server` `ReadTimeout` 10s against slow senders, `WriteTimeout` = request deadline + 5s,
  `IdleTimeout` 120s. No separate `lock_timeout`/`statement_timeout`: the request deadline
  already covers them, and a second knob would have to be kept below it.

## Logging

One JSON object per line on stdout, from both the app (`log/slog`) and nginx, so a log shipper
(Loki, OpenSearch; see `out-of-scope-plans.md`) can read container output without parsing rules.

- Standard `slog` keys: `time` (RFC 3339), `level` (`DEBUG`/`INFO`/`WARN`/`ERROR`), `msg`; other
  fields are flat `snake_case`. Every app line has `service` and `instance` (the container id).
- **Access log:** one `"msg": "http request"` line per request with `method`, `path`, `status`,
  `duration_s` (seconds, as nginx's `request_time`), `response_bytes`, `client_ip`
  (first `X-Forwarded-For` entry). nginx writes the same shape with `service: nginx` and the
  `upstream` replica. Health checks are logged at `DEBUG` only.
- **Request id:** nginx keeps a client's `X-Request-ID` or generates one and passes it on; the
  app accepts it if it matches `[A-Za-z0-9._-]{1,128}` (otherwise it generates a uuid), returns
  it in the `X-Request-ID` response header and adds `request_id` to every line logged with the
  request's context. One id links the nginx line, the app's access line and any error line.
- Levels: `500` → `ERROR` with the internal error, `504` → `WARN`, everything else only in the
  access line. `LOG_LEVEL` (`info` by default) sets the minimum.
- Never logged: request and response bodies (amounts, descriptions), `DATABASE_URL` (password).

## Non-functional numbers (load test baseline)

`make load` (k6, `test/load/payments.js`, ADR 0006) runs two open-model scenarios through nginx
for 60 s:
- **independent:** 200 req/s, each request has 1–5 payments from 50 payers to 50 payees;
- **hot:** 50 req/s, 3 firms pay each other in a ring and are paid at the same time.

| Threshold (pass/fail) | Default |
|---|---|
| failed requests (any 4xx/5xx) | 0 |
| target rate sustained (`dropped_iterations`) | 0 |
| p95 latency, independent | < 100 ms (`P95_MS`) |
| p95 latency, hot | < 200 ms (row lock waits by design) |
| invariants after the run | sum of balances unchanged, none negative |

The defaults are deliberately far below what was measured, so the run stays green on a slower
CI runner. Measured runs and their environment are in
[`test/load/results.md`](../test/load/results.md). Summary for a dev laptop, with everything on one
machine: up to ~5,000 req/s at p95 ≈ 2 ms. Above that the machine saturates and latency grows to
~200 ms, but there are still no errors, no overdraft and no lost money. This is a correctness
baseline, not production capacity.
