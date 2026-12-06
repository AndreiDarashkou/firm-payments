# CLAUDE.md — Firm Payments

## Project

Take-home assignment (TaxDome): a web service that accepts a **bulk payment request from one firm**.
If the payer's balance covers the sum of all payments → insert payments, debit payer, credit payees,
return **201**. Otherwise deny the whole request → **422**. The service runs as **multiple
load-balanced instances** on top of **PostgreSQL**, so correctness must never rely on in-memory state.

- Spec: `TA Firm Payments.pdf` (source of truth); decisions: `docs/assumptions.md`, `docs/adr/`.
- Roadmap and current progress: `plan.md` — read it at the start of a session, tick boxes as steps finish.
- Ideas deliberately left out of the assignment: `out-of-scope-plans.md` — add new ones there, not to `plan.md`.

The owner is a Java engineer new to Go: AI writes code and tests, the owner owns the design and
reviews every diff. Explain non-obvious Go idioms briefly (Java analogies welcome) in the reply, not in code comments.

## Stack

- Go (latest stable), one module, standard library `net/http` router (Go 1.22+ patterns).
- PostgreSQL, driver `pgx/v5` (`pgxpool`), migrations `golang-migrate` (plain SQL).
- Logging `log/slog`, JSON lines on stdout via `internal/logging`. Tests: `testing` + `httptest`,
  real Postgres for integration/concurrency tests, k6 for load.
- Docker multi-stage build; `deploy/docker-compose.yml` (Postgres, app replicas, nginx).
- Prefer commonly used libraries; adding a new dependency needs a one-line justification.

## Layout

```
cmd/server/            # main: config, wiring (DI by hand), graceful shutdown
internal/
  config/              # settings from env
  api/rest/            # HTTP layer: router, handlers, request/response DTOs, error mapping
  service/             # business rules, transactions, validation
  repository/          # persistence: SQL via pgx, one file per aggregate (firms.go, payments.go)
  domain/              # entities and domain errors (Firm, Payment, ErrInsufficientFunds)
  money/               # string <-> int64 cents, no floats
  logging/             # slog JSON logger, request id in context
test/e2e/              # black-box HTTP tests against the running cluster (build tag e2e)
test/load/             # k6 load test scenarios
migrations/            # NNNN_name.up.sql / .down.sql
api/                   # openapi.yaml (hand-written spec, Swagger UI at /docs), firm-payments.http examples
deploy/                # docker-compose.yml (db, 3 app replicas, nginx, swagger-ui), .dev.yml override, nginx.conf, seed.sql
scripts/               # helper scripts (transcript hook, demo, log rendering)
docs/                  # assumptions.md, adr/NNNN-<slug>.md
ai-logs/{raw,rendered} # raw Claude Code transcripts (never edited) + rendered markdown
```

**Layered architecture now, domain modules later.** Dependencies point one way:
`api/rest` → `service` → `repository`; all of them may use `domain`, `money` and `logging`.
`domain` imports nothing from the project. A lower layer never imports a higher one.
When the app grows, split by domain module with the same layers inside
(`internal/payments/{rest,service,repository}`) — do it via an ADR, not ad hoc. Rationale and the
trigger for the split: `docs/adr/0002-layered-architecture.md`.

## Naming conventions (Go)

Follow Effective Go / Go Code Review Comments. Layer names `api/rest`, `service`, `repository`
are kept — they are valid Go package names.

**Names state their purpose.** A package, file, type, function or variable name must make clear
what it is or does without opening it (for humans and for AI alike); if a name needs a comment to
explain it, rename it.
- **Functions and methods are verbs** (or verb phrases): `Create`, `LockFirms`, `MigrateSchema`,
  `parseAmount`, `writeError`; conversions use `toX` (`toFirmResponse`), predicates `isX`/`hasX`/`canX`.
- **Everything else is a noun:** packages, files, types (structs, interfaces), variables, constants,
  fields (`Firm`, `PaymentRequest`, `db_pool.go`, `totalCents`). A struct is never named by an
  action (`CreateFirmInput`, not `CreateFirm`).
- Go idioms that are allowed exceptions: getters are nouns without `Get` (`firm.Balance()`);
  constructors `New`/`NewX`; single-method interfaces `-er` (`Locker`); methods required by
  standard interfaces (`Error`, `String`, `ServeHTTP`); `main`; test names `TestX`.
- Short names only for idiomatic, fixed meanings in small scopes: `ctx`, `tx`, `err`, `ok`, `i`,
  `t`, `w`/`r` (HTTP), and receivers. Anything else gets a full descriptive name.

- **Packages:** short, lowercase, one word, no `_` or camelCase (`repository`, not `repo_impl`).
  No `util`, `common`, `helpers`, `models` grab-bags.
- **No stutter:** the package name is part of the identifier — `repository.Firms`,
  `service.Payments`, `rest.NewRouter`, not `repository.FirmRepository`.
- **Exported** = `PascalCase`, unexported = `camelCase`. No `I`/`Impl` prefixes or suffixes.
- **Interfaces** are declared by the consumer (e.g. `service` declares the repository interface it
  needs), kept small; single-method ones end in `-er` (`Locker`).
- **Constructors:** `NewX(...)` returning `*X`; `New` when the package has one main type.
- **Initialisms** keep case: `ID`, `UUID`, `HTTP`, `URL`, `JSON` (`PayerFirmUUID`, `firmID`).
- **Errors:** variables `ErrX` (`ErrInsufficientFunds`), types `XError`; messages lowercase, no
  trailing punctuation; wrap with `fmt.Errorf("lock firms: %w", err)`.
- **Receivers:** 1–2 letters, same in all methods of a type (`func (s *Payments) Create`).
- **Getters** without `Get` (`firm.Balance()`); short local names in small scopes (`ctx`, `tx`, `err`).
- **Files:** lowercase `snake_case.go`; tests `x_test.go`. Name a file by **what it is about**, so a
  human or an AI can tell its content from the name alone: `<area>_<subject>.go` when the subject alone
  is ambiguous (`db_pool.go`, `db_migration.go`, not `migrate.go`); never by technology (`postgres.go`)
  or vaguely (`utils.go`, `helpers.go`, `misc.go`). One topic per file; the test file mirrors it
  (`db_migration.go` → `db_migration_test.go`).
  File names are read together with the package path (`money/amount.go`): a short name is fine
  when the package is small and focused. If a package needs long file names to stay navigable,
  split it into subpackages instead.
- **SQL/JSON:** columns and JSON fields `snake_case` as in the spec; Go struct fields `PascalCase`
  with explicit `json:"..."` / `db:"..."` tags.

## Commands

```bash
make build      # go build -o bin/server ./cmd/server
make run        # go run ./cmd/server (HTTP_ADDR, default :8080)
make test       # go test -race ./... (DB tests start Postgres via testcontainers: Docker needed)
make test-unit  # go test -race -short ./... (no Docker)
make e2e        # e2e tests through nginx against `make up` (BASE_URL to override)
make load       # k6 load test against `make up` (RATE, HOT_RATE, DURATION, P95_MS)
make fuzz       # fuzz internal/money (FUZZTIME=60s per target)
make cover      # tests with coverage summary
make lint       # go vet + gofmt check (golangci-lint and CI: out-of-scope-plans.md)
make openapi-lint # validate api/openapi.yaml (Redocly CLI in Docker; api/redocly.yaml)
make fmt        # gofmt -w .
make up / down  # docker compose (deploy/docker-compose.yml) up --build -d / down
make reset      # down + drop the DB volume
make db-up      # only Postgres, on 127.0.0.1:5432 (for `make run`)
make seed       # load sample firms (deploy/seed.sql)
make psql       # psql shell in the db container
make logs       # follow container logs
make demo       # concurrency demo through nginx against `make up` (scripts/demo.sh)
make ai-logs    # render ai-logs/raw/*.jsonl to Markdown in ai-logs/rendered (scripts/render-ai-logs.sh)
```

Update this section when the Makefile changes.

## Rules

### Correctness (money)
- Money is `int64` cents everywhere. Never `float64`. Parse amount strings with `internal/money` only.
- One DB transaction per bulk request — all or nothing.
- Concurrency (ADR 0004): conditional debit `UPDATE … WHERE balance_cents >= $total`: the row
  lock makes check + debit atomic across instances. Never decide on a balance read outside the
  write. All balance updates of a transaction run in **firm id order** to avoid deadlocks.
  `version` is a change counter, incremented on every balance change, not checked.
- A firm can be payer in one request and payee in another concurrently — always consider it.

### Code
- Concise, idiomatic Go: `gofmt`, errors wrapped with `%w`, `context.Context` first arg on I/O.
- No global state; dependencies passed explicitly from `main`.
- Status codes and validation rules are documented in `docs/assumptions.md` and `api/openapi.yaml`
  (spec-first, no codegen) — keep code and both docs in sync; run `make openapi-lint` after
  changing the spec.
- Layer contracts: `repository` translates DB errors into `domain` errors (`ErrNotFound`,
  `ErrAlreadyExists`, ...); `service` validates and returns `*domain.ValidationError`;
  `api/rest` handlers return `error`; `handleErrors` maps every error to HTTP in one place
  (`writeError`, the `@ControllerAdvice` analogue) and never leaks internals.
- Prefer the standard library when it covers the need (e.g. `net/http` routing, `log/slog`, `uuid`).
- HTTP middleware lives in `api/rest`, one file per concern (`request_timeout.go`,
  `request_logging.go`); the chain is assembled in `NewRouter`.

### Timeouts
- Every request has a deadline (`REQUEST_TIMEOUT`, 30s): all I/O must take the request's `ctx`,
  so pgx can cancel pool, lock and query waits; `context.DeadlineExceeded` → `504`.
- Layering: app deadline < nginx `proxy_read_timeout` (35s). Change `REQUEST_TIMEOUT` in
  `deploy/docker-compose.yml` and `proxy_read_timeout` in `deploy/nginx.conf` together.
- No separate `lock_timeout`/`statement_timeout`; a new one must stay below the request deadline.

### Logging
- Standard `slog` keys (`time`, `level`, `msg`); other fields flat `snake_case`
  (`request_id`, `duration_s`, `status`). Field list: `docs/assumptions.md` → Logging.
- Log with the `*Context` methods (`logger.ErrorContext(ctx, ...)`): `request_id` is added from
  the context automatically. No `fmt.Println` / `log.Printf`.
- One access line per request is written by middleware; handlers don't log successes. `500` →
  `ERROR` (in `writeError`), `504` → `WARN`.
- Never log request/response bodies (amounts, descriptions) or `DATABASE_URL` (password).

### Database
- **Never edit an existing migration script** — only add new ones (golang-migrate has no checksums,
  so nothing else will catch it).
- **Backward-compatible changes only (expand/contract):** old and new app versions run side by side
  during a rollout. To change a column: add the new column → code works with both (writes both,
  reads new with fallback) → backfill → drop the old column in a later migration/release. A rename
  is done the same way (add new, dual-write, drop old) — never `RENAME COLUMN`/`RENAME TABLE` in place.
- **Indexes** only on a table created in the same migration or on a table with few rows. The owner
  must confirm this before the migration is written, and the script must carry a comment saying so,
  e.g. `-- index on existing table: ~N rows, confirmed by <owner>, <date>`.
  Indexes on large tables never go into migrations (not even `CREATE INDEX CONCURRENTLY`): a DBA
  applies them separately.
- Files `migrations/NNNN_name.{up,down}.sql`, embedded in the binary, applied on start (ADR 0001).
- Name constraints explicitly (`<table>_<what>`) — errors are mapped by constraint name.
- Schema deviations from the assignment go to `docs/assumptions.md`.
- Seed/demo data lives in `deploy/seed.sql`, never in migrations.

### Tests
- Every logic change comes with a test. Table-driven tests by default.
- Standard library only (`testing`, `httptest`); no `testify`. Test names: `TestX` / `TestType_Method`,
  subtests named by behaviour. Tests live next to the code (same package, white-box) unless the
  public API is what's being tested (`package x_test`).
- A real-Postgres concurrency test for the payment flow is mandatory.
- DB-backed tests use testcontainers (`postgres:18-alpine`): one container per package in `TestMain`,
  `openTestDB(t)` truncates tables and skips under `testing.Short()`. Such tests don't use `t.Parallel()`.
- Service tests use hand-written fakes of the consumer-side interfaces (no mocking library).
- E2E tests (`test/e2e`, ADR 0006) are black-box: HTTP only, no imports from `internal/`, no DB
  access. Each test creates its own firms via the API, so they use `t.Parallel()` and must pass
  on a non-empty database. A new endpoint or rule gets an E2E case as well.
- Run `make test` (and `make lint`) before saying a step is done; report failures as they are.

### Design records
- Before a new module or a large change, write an ADR `docs/adr/NNNN-<slug>.md`
  (Context / Decision / Alternatives / Consequences, ≤ 1 page).

### Git
- Small, meaningful commits — the history is part of the review.
- **Do not commit until the owner has read the diff and said so.**
- **Never push.** Claude only commits locally; the owner pushes to the remote.
- Never commit secrets (`.env`).

### AI logs
- Transcripts are copied to `ai-logs/raw/` by the hook in `.claude/settings.json`; never edit them.
- `ai-logs/rendered/` is generated from them (`make ai-logs`); regenerate, never edit by hand.
- Keep sessions on-topic: no personal matters in this project's sessions.

## Procedures

- **Trace one request:** take `X-Request-ID` from the response, then
  `make logs | grep '"request_id":"<id>"'` (nginx line + app access line + any error line).
- **Change the request timeout:** `REQUEST_TIMEOUT` in `deploy/docker-compose.yml` and
  `proxy_read_timeout` (5s more) in `deploy/nginx.conf`; update `docs/assumptions.md`.
- **Add an out-of-scope idea:** a `###` entry in `out-of-scope-plans.md` under Technical or
  Non-technical (product): what, why it matters, how, depends on.

_To be extended as the project grows (e.g. "add a migration", "add an endpoint")._
