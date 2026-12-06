# Firm Payments

A web service that accepts bulk payment requests from one firm to other firms: if the payer's
balance covers all payments, they are recorded and balances updated atomically (`201`), otherwise
the whole request is denied (`422`). Go + PostgreSQL, designed to run as several instances behind
a load balancer. Take-home assignment — see `TA Firm Payments.pdf`.

## Solution: key decisions

- **Atomic and concurrency-safe debit** ([ADR 0004](docs/adr/0004-concurrency-control.md)): one
  transaction per request; the payer is debited with `UPDATE … WHERE balance_cents >= total`, so
  the row lock makes check and debit atomic across instances. All balance updates run in firm id
  order, so there are no deadlocks, no `409` and no retries.
- **Money** ([ADR 0003](docs/adr/0003-money-representation.md)): `int64` cents everywhere, amount
  strings parsed without floats, fuzz-tested.
- **Safe retries** ([ADR 0007](docs/adr/0007-idempotency.md)): optional `Idempotency-Key`; a
  repeated request is never charged twice, whichever replica gets it.
- **Several instances** ([ADR 0005](docs/adr/0005-load-balancer.md)): 3 stateless app replicas
  behind nginx, one Postgres; migrations embedded and applied on start
  ([ADR 0001](docs/adr/0001-database-access-and-migrations.md)).
- **Structure** ([ADR 0002](docs/adr/0002-layered-architecture.md)): layered `api/rest` →
  `service` → `repository`, standard library HTTP, `pgx`.
- **Verification** ([ADR 0006](docs/adr/0006-end-to-end-and-load-tests.md)): unit tests with
  fakes, repository and concurrency tests on real Postgres (testcontainers), black-box E2E tests
  through nginx, k6 load test with invariant checks.
- Rules where the assignment is silent (status codes, limits, batch semantics):
  [`docs/assumptions.md`](docs/assumptions.md). Roadmap as executed: [`plan.md`](plan.md).

## Requirements

- Go 1.27+
- Docker (with Compose) — for the database, the containerised app and DB-backed tests

## Run

```bash
make up        # build the image, start Postgres, 3 app replicas and nginx on :8080
make seed      # load the three sample firms from the assignment (into an empty database)
curl -i localhost:8080/healthz
make demo      # parallel payments through nginx: no overdraft, no deadlock, money conserved
make down      # stop (make reset also drops the database volume)
```

## API

| Method & path | Purpose | Success | Errors |
|---|---|---|---|
| `POST /payments` | bulk payment from one payer (the assignment); optional `Idempotency-Key` header | `201 {"payer_firm_uuid", "total_amount", "payments_count"}` (+ `Idempotent-Replayed: true` on a replay) | `400` malformed JSON · `413` body > 1 MiB · `422` validation, unknown firm, insufficient funds, key reused for another request · `504` over 30 s, nothing stored |
| `GET /firms/{uuid}` | read a firm and its balance (helper) | `200 {"uuid", "name", "balance_cents"}` | `404` unknown firm |
| `POST /firms` | create a firm (helper) | `201` + `Location` | `400` · `413` · `422` |
| `GET /healthz` | liveness | `200 {}` | — |

Errors are `{"error": "...", "field": "..."}`, e.g. `422 {"error": "must be at most 1000 characters",
"field": "payments[2].description"}`; the first error found is reported. Payment `amount` is a
dollar string (`"1200.75"`); firm balances are integer cents. Every response carries an
`X-Request-ID` header (the client's own, if it sent a well-formed one), the key to its log lines.

**Strict request bodies:** a field the API doesn't define is rejected with
`400 {"error": "unknown field \"currency\""}`, not ignored. A typo such as `"payee_uuid"` then
fails loudly instead of being silently dropped, which matters for money.

**Limits**

| What | Limit | Response if exceeded |
|---|---|---|
| request body | 1 MiB, exactly one JSON object | `413` / `400` |
| `payments` per request | 1–1000 | `422`, field `payments` |
| `amount` | > 0, digits with optional `.` and 1–2 decimals, max `92233720368547758.07` | `422`, field `payments[i].amount` |
| total of one request | must fit int64 cents (same max) | `422`, field `payments` |
| `description` | 0–1000 characters (Unicode characters, not bytes); may be omitted | `422`, field `payments[i].description` |
| `payee_firm_uuid` | an existing firm, not the payer | `422` |
| firm `name` (`POST /firms`) | 1–200 characters after trimming | `422`, field `name` |
| firm `balance_cents` (`POST /firms`) | ≥ 0 | `422`, field `balance_cents` |

Full rules: [`docs/assumptions.md`](docs/assumptions.md).

**OpenAPI:** [`api/openapi.yaml`](api/openapi.yaml) (OpenAPI 3.1, written by hand), with
Swagger UI at <http://localhost:8080/docs> after `make up`: "Try it out" calls the running
cluster. **Postman:** Import → `api/openapi.yaml` builds a collection with all endpoints and
examples. `make openapi-lint` validates the spec.

Runnable examples for every endpoint, including error cases:
[`api/firm-payments.http`](api/firm-payments.http). Open it in IntelliJ/GoLand, or in VS Code
with the REST Client extension. With curl:

```bash
curl -si localhost:8080/payments -d '{
  "payer_firm_uuid": "3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41",
  "payments": [
    {"amount": "6250",    "payee_firm_uuid": "e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25", "description": "Q3"},
    {"amount": "5800.5",  "payee_firm_uuid": "e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25", "description": "Q4"},
    {"amount": "1200.75", "payee_firm_uuid": "8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10", "description": "Books"}]}'
curl -s localhost:8080/firms/3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41   # balance 3674875 after one run
```

Network access (ADR 0005): only nginx is published on the host (`:8080`). App replicas and
Postgres sit on internal Docker networks, and only the app replicas can reach the database.
`make db-up` (for `make run`) publishes Postgres on `127.0.0.1:5432` only.

Concurrent requests (ADR 0004): the payer's balance is checked and debited in one `UPDATE`
under a row lock, so parallel requests queue up and each gets the true answer (`201` or `422`),
never an overdraft or a "retry" error. Requests go through nginx to 3 replicas (ADR 0005).

Safe retries (ADR 0007): send an `Idempotency-Key` header (e.g. a uuid per logical request).
A retry with the same key and body is never charged twice, whichever replica gets it: it
returns the original `201` with `Idempotent-Replayed: true`. The same key with a different body
gives `422`. Without the header a resent request is a new payment.

Timeouts: a request that takes longer than 30 s (e.g. queued behind a long lock) is cancelled,
its transaction rolled back, and the client gets `504 {"error": "request timeout"}`. nginx waits
35 s, so the app always answers first. Details: `docs/assumptions.md` → Deployment and connection pool.

Run the app from source against the compose database:

```bash
make db-up     # Postgres only, on localhost:5432
make run       # go run ./cmd/server
```

Configuration (environment variables):

| Variable | Default | Meaning |
|---|---|---|
| `HTTP_ADDR` | `:8080` | listen address |
| `DATABASE_URL` | local compose DB | Postgres URL; pgxpool options such as `pool_max_conns` accepted |
| `MIGRATE_ON_START` | `true` | apply embedded migrations on start (safe with replicas) |
| `REQUEST_TIMEOUT` | `30s` | per-request deadline → `504`; keep below nginx `proxy_read_timeout` (35s) |
| `SHUTDOWN_TIMEOUT` | `10s` | graceful shutdown wait for in-flight requests |
| `LOG_LEVEL` | `info` | `debug` (adds health checks), `info`, `warn`, `error` |

Logs are JSON lines on stdout (app and nginx), linked by `request_id` (also returned as the
`X-Request-ID` header); fields: `docs/assumptions.md` → Logging. Example:
`make logs | grep '"request_id":"<id>"'`. Log shipping (Loki, OpenSearch) is out of scope.

## Build & test

```bash
make build      # binary in bin/server
make test       # all tests with -race; DB tests start Postgres via testcontainers (Docker needed)
make test-unit  # tests that don't need Docker
make fuzz       # fuzz the money parser (FUZZTIME=60s per target)
make cover      # tests with coverage summary
make lint       # go vet + gofmt check
make openapi-lint # validate api/openapi.yaml (Redocly CLI in Docker)
```

Against the running cluster (`make up` first; ADR 0006):

```bash
make e2e        # black-box HTTP tests through nginx: business rules, API validation, race scenarios
make load       # k6 load test: 250 req/s for 60 s, thresholds + invariants (RATE, HOT_RATE, DURATION, P95_MS)
```

The E2E tests create their own firms through the API, so they run repeatedly on a non-empty
database. `make load` fails if any request fails, the rate isn't sustained, p95 exceeds the
threshold, or the sum of balances changed. Measured results: [`test/load/results.md`](test/load/results.md).

## Layout

`cmd/server` entry point · `internal/api/rest` HTTP and middleware · `internal/service` business
logic · `internal/repository` Postgres · `internal/domain` entities and errors · `internal/money`
amounts · `internal/logging` JSON logger, request id · `migrations/` SQL schema · `deploy/`
compose, nginx and seed · `scripts/` demo · `api/` HTTP request examples · `test/e2e`,
`test/load` cluster tests · `docs/` assumptions and ADRs · `ai-logs/` AI session logs: `raw/` unedited transcripts, `rendered/` readable Markdown (`make ai-logs`).

## Not in this assignment

Deliberately left out, with how we would do them: [`out-of-scope-plans.md`](out-of-scope-plans.md).
Technical: TLS, linting and CI, fitness functions, Kubernetes and infrastructure, threat model,
authentication, rate limiting, metrics, dashboards and alerts, log shipping, RFC 9457 error bodies
and contract tests, idempotency key expiry and a mandatory key. Product: partial batches ("pay
what fits"), scheduled payments, a duplicate payment warning, multiple currencies, currency
conversion, a double-entry ledger, an audit trail.

## Issues along the way

- **An unfamiliar language and ecosystem.** The language options were not known before the
  assignment arrived, and Go was new to me (my background is Java). Time went into learning how
  Go code is built and run, its syntax, visibility rules, `internal/` packages and conventions.
- **Unclear focus.** The assignment doesn't say where the emphasis should be: business logic,
  infrastructure, security, product thinking, performance. I asked HR; the question is still
  unanswered. I covered the core (correctness under concurrency) thoroughly and recorded the
  rest as decisions and out-of-scope plans.

## Time spent

| Activity | Time |
|---|---|
| Reading the assignment, writing questions to HR (unanswered) | 0.5 h |
| Getting into Go: comparing it with Java, C++ and Rust (build and run, syntax, access modifiers, `internal/`, …) | 1 h |
| The assignment itself (time at the laptop, breaks excluded) | 3.5 h |
| Rendering the AI logs | 0.25 h |
| **Total** | **≈ 5.25 h** |

## How proud am I

It was a relatively straightforward task. I mostly focused on exploring the requirements and
guiding the AI-assisted implementation.
