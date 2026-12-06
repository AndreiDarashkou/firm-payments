# Plan — Firm Payments

Bulk payment service in Go (see `TA Firm Payments.pdf`; decisions in `docs/assumptions.md` and `docs/adr/`).
Each step ends in a working, verifiable state and one or more small commits.
Tick a box only after its "Done when" check has actually been run.

## Phase 0 — Repository & tooling

- [x] Install Go toolchain (go1.27.4).
- [x] Git repo + GitHub remote `AndreiDarashkou/firm-payments` (already existed).
- [x] First commit with `.gitignore`, `HANDOFF.md`, `plan.md`, `CLAUDE.md` — after owner review.
- [x] `.claude/settings.json` hook (`SessionEnd` + `Stop`) copying the session transcript to
      `ai-logs/raw/<date>-<session-id>.jsonl` (`scripts/save-transcript.sh`).
- [x] Push to the private GitHub repo (`origin/main` exists; pushes are done by the owner).

Done when: `git log` shows the first commit; a finished Claude session leaves a file in `ai-logs/raw/`.

## Phase 1 — Empty skeleton that builds

- [x] `go mod init github.com/AndreiDarashkou/firm-payments`.
- [x] `cmd/server/main.go` + `internal/config`: starts an HTTP server on `:8080` (port from env `HTTP_ADDR`),
      graceful shutdown on SIGINT/SIGTERM.
- [x] `Makefile`: `build`, `run`, `test`, `lint` (`go vet` + `gofmt -l`), `fmt`, `clean`.

Done when: `make build` produces a binary and `go vet ./...` is clean.

## Phase 2 — First endpoint

- [x] Router (standard library `net/http` with Go 1.22+ method patterns — no framework needed).
- [x] `GET /healthz` returns `200 {}` (`POST /payments` comes with the real logic in phase 8).
- [x] Router + JSON response helper in `internal/api/rest`.

Done when: `curl -i localhost:8080/healthz` → `200` with `{}`.

## Phase 3 — Docker

- [x] Multi-stage `Dockerfile` (golang:1.27-alpine builder → distroless static, non-root; image 15 MB).
- [x] `deploy/docker-compose.yml`: `app` service (single instance for now).
- [x] `make up` / `make down` / `make logs`.

Done when: `make up` then `curl -i localhost:8080/healthz` → `200` from the container.

## Phase 4 — Basic tests

- [x] Handler tests with `net/http/httptest` (status code, content type, body).
- [x] Table-driven style, standard library only (no `testify`) — recorded in CLAUDE.md.
- [x] Config tests; `run()` test: real server on a random port, request over TCP, graceful shutdown.
- [x] `make cover` (coverage summary).
- [x] `make test` runs `go test -race ./...`.

Done when: `make test` is green.

## Phase 5 — PostgreSQL & migrations

- [x] Driver: `pgx/v5` (`pgxpool`). Migrations: `golang-migrate` (SQL files in `migrations/`, embedded). ADR 0001.
- [x] `0001_create_firms`, `0002_create_payments` — schema from the assignment
      (`firms(id, name, balance_cents, uuid)`, `payments(id, payer_firm_id, payee_firm_id, amount_cents, description)`).
      Deviations (BIGINT, UNIQUE(uuid), FKs, CHECKs, indexes) documented in `docs/assumptions.md`.
- [x] Seed script `deploy/seed.sql` (`make seed`), not a migration.
- [x] Postgres service in docker-compose; app waits for healthy DB and runs migrations on start.
- [x] Config from env (`DATABASE_URL`, `MIGRATE_ON_START`).
- [x] DB tests with testcontainers (migrations idempotent, seed, constraints); `make test-unit` skips them.
- [x] README with run/build/test instructions.

Done when: `make up` → tables exist and seeded (`psql ... -c 'select * from firms'`).

## Phase 6 — Firms: first vertical slice (API → service → repository)

- [x] `domain.Firm`, `repository.Firms` (pgx), `service.Firms`, handlers in `api/rest`:
      `POST /firms` (create), `GET /firms/{uuid}` (read, handy for verifying balances).
- [x] Validation + error mapping (400 malformed JSON, 422 invalid fields, 404 unknown firm, 409 duplicate uuid,
      413 body > 1 MiB) — documented in `docs/assumptions.md`.
- [x] Unit tests for service (fake store) and handlers (fake service); repository tests on real Postgres
      (one testcontainers instance per package, tables truncated per test).

Done when: create a firm via `curl`, read it back; integration tests green.

## Phase 7 — Money

- [x] `internal/money`: parse `"1200.75"` → `int64` cents without floats; reject >2 decimals,
      zero/negative, signs, exponents, whitespace, overflow; format cents → `"1200.75"`.
- [x] Exhaustive table tests + fuzz tests (`make fuzz`).
- [x] ADR 0003: money representation.

Done when: `go test ./internal/money/...` green, fuzz runs clean for a minute.

## Phase 8 — Bulk payments (core logic)

- [x] Concurrency strategy chosen by the owner: optimistic lock on the payer (`firms.version`,
      migration 0003); all balance updates in firm id order. ADR on handling conflicts under load → phase 9.
- [x] Payments across layers (`api/rest` DTO → `service.Payments` → `repository.Payments`): validation (empty list, max size, unknown payer/payee,
      payer == payee, duplicate payees allowed), service, repository.
- [x] One DB transaction per request: read firms → check balance → debit payer (version check) and
      credit payees (aggregated per payee), in id order → insert payments → commit.
      Insufficient funds → `422`, lost optimistic lock → `409`, success → `201`.
- [x] Status code table documented in `docs/assumptions.md`.
- [x] Sample request from the assignment works end to end and gives the expected balances.

Done when: sample request → `201`, balances `36748.75 / 1700.75 / 14050.50`; repeat until funds run out → `422`, no partial writes.

## Phase 9 — Concurrency & multiple instances

- [x] **ADR (owner decides): handling conflicts under load.** Smoke test on phase 8: 20 parallel
      requests from one payer → 5×`201`, 15×`409` (correct, but most clients must retry). Options:
      server-side retry with backoff, pessimistic `SELECT ... FOR UPDATE` in id order, conditional
      `UPDATE ... WHERE balance_cents >= total`; whether credits should bump the payee's version.
      → ADR 0004: conditional `UPDATE` in id order; no `409`, no retries; `version` kept as a counter.
- [x] **Decision point (owner):** load balancer vs API gateway. We will need authentication; depending on
      how it is done (JWT check, API keys, external IdP) it may belong in a gateway (Traefik, KrakenD, …)
      rather than in the app behind plain `nginx`. Stop here and decide together → ADR.
      → ADR 0005: plain nginx, auth deferred to a later ADR.
- [x] docker-compose: 2–3 `app` replicas behind the chosen proxy (`nginx` unless decided otherwise).
- [x] Connection pool sized explicitly: `pool_max_conns` in `DATABASE_URL` in compose; numbers justified
      in `docs/assumptions.md` (replicas × pool ≤ Postgres `max_connections`; `FOR UPDATE` waits hold a connection).
- [x] Concurrency tests on real Postgres: N parallel requests from one payer (no overdraft, total
      money conserved), A→B and B→A in parallel (no deadlock), hot payee.
- [x] Same scenario driven through nginx (`make demo`).
- [x] Retry on serialization/deadlock errors if the chosen strategy needs it. → not needed (ADR 0004):
      READ COMMITTED has no serialization failures, the id lock order rules out deadlocks.

Done when: concurrency tests green repeatedly (`-count=20`), sum of all balances unchanged.

## Phase 9.1 — End-to-end tests on the running cluster

Black-box tests against `make up` (nginx → 3 replicas → Postgres), over HTTP only, the way a
client sees the service. They complement the in-process tests (handlers with fakes, repository on
testcontainers): here the whole stack is tested, including nginx, the replicas and the real config.

- [x] **Decision (owner): tooling → ADR.** Functional, validation and race tests: Go `testing`
      in their own package behind a build tag (e.g. `test/e2e`, `//go:build e2e`), stdlib HTTP
      client, `BASE_URL` from env. Alternatives: Hurl or `.http` files. Load: k6 (Docker image,
      JS scenarios, thresholds, p95 report) vs vegeta vs a Go load generator.
      Where the numbers live: target RPS, latency, duration → `docs/assumptions.md`.
      → ADR 0006: Go `test/e2e` (build tag `e2e`) + k6 (`test/load`, Docker image).
- [x] Test isolation without touching the DB: every test creates its own firms via `POST /firms`,
      checks balances via `GET /firms/{uuid}`, so the suite runs repeatedly on a non-empty
      database and in parallel with `make demo`. Stored payments can't be read via the API:
      decide whether to check them with SQL (`docker compose exec db psql`) or by balances only.
      → balances only: the DB is unreachable from the host by design; rows are covered by repository tests.
- [x] `make e2e` (functional + validation + race) and `make load`; both expect `make up`, and
      fail fast with a clear message if the cluster isn't reachable.
- [x] **Business logic:** the sample request from the assignment → `201`, exact balances;
      insufficient funds → `422`, nothing changed; exactly equal balance → `201`, payer at 0;
      several payments to one payee → credited with their sum; a payee pays its money on;
      the response body (`total_amount`, `payments_count`).
- [x] **API validation** (table-driven, status and body): malformed JSON, wrong JSON types,
      unknown fields, several JSON values, body > 1 MiB (`413` from the app, not nginx),
      every field rule and limit at the boundary (1000/1001 payments, 1000/1001-character
      description, amount formats and max, total overflow), unknown payer/payee, payer == payee,
      uppercase uuids, `404` unknown firm, wrong method/path.
- [x] **Race conditions** (requests spread across replicas): N parallel requests from one payer →
      exactly as many `201`s as the balance covers, the rest `422`, no `5xx`; A → B and B → A in
      parallel → no deadlock; a firm paying while being paid; double-submit of the same request.
      After each scenario: no negative balances, money conserved across the test's firms.
- [x] **Concurrency and load:** sustained mixed traffic (many independent payers + a few hot
      firms) for a fixed time; thresholds: zero `5xx`, p95 latency, throughput; invariants checked
      after the run (sum of balances, no negatives). Watch connection pool saturation and lock
      waits; findings feed phase 10 (timeouts, `lock_timeout`, pool size).
- [x] Document how to run and read the results (README), numbers in `docs/assumptions.md`.

Done when: `make up && make e2e` green 5 runs in a row on the same database; `make load` meets
the agreed thresholds with invariants intact.

## Phase 10 — Hardening & polish

- [x] Structure review: stay layered — the ADR 0002 trigger for domain modules (a third aggregate)
      is not reached; the crux for a later split is who owns balance updates (`payments` writes
      `firms.balance_cents` today). Cleanup: no unreachable code (`deadcode`), unused
      `domain.Payment.ID` removed, firm row scanning shared, uuid canonicalisation unexported in
      its own file.
- [x] Request size limit (1 MiB, `413`, done in phase 6).
- [x] Timeouts: request deadline `REQUEST_TIMEOUT` (30s) → `504`, pgx cancels pool/lock/query waits and
      the transaction rolls back; `http.Server` read/write/idle timeouts; nginx `proxy_read_timeout`
      35s (above the app's). Rate limiting: out of scope.
- [x] Structured logging: JSON lines with standard `slog` keys (`time`, `level`, `msg`) from app
      and nginx, access log, `X-Request-ID` end to end, `LOG_LEVEL`. Shipping to Loki /
      OpenSearch: out of scope.
- [x] Idempotency: discuss, optionally `Idempotency-Key` header + table.
      → ADR 0007: optional `Idempotency-Key`, table `payment_batches` (one row per stored request,
      `payments.batch_id`), unique (payer, key) + request hash; replay → `201` +
      `Idempotent-Replayed: true`, other request → `422`. Batch semantics (no partial batches,
      ordering) in `docs/assumptions.md`; expiry, partial batches, scheduled payments →
      `out-of-scope-plans.md`.
- [x] `golangci-lint` and GitHub Actions CI: not now, moved to
      [`out-of-scope-plans.md`](out-of-scope-plans.md) → Linting and CI.
- [x] Fitness functions: not now — the code is small and every diff is reviewed by hand;
      after a split into modules, nested `internal/` enforces their boundaries for free. Moved to
      [`out-of-scope-plans.md`](out-of-scope-plans.md) (architecture tests, coverage, quality gates).

## Phase 10a — Network security (optional, decide later)

- TLS (client → proxy, app → Postgres, mTLS between services): out of scope for the assignment,
  see [`out-of-scope-plans.md`](out-of-scope-plans.md).
- [x] Network isolation in compose: separate `frontend`/`backend` networks, DB and app replicas not
      exposed on the host, only the proxy is. → `frontend` / `backend` / `data` (only app → db),
      dev override publishes Postgres on 127.0.0.1 only.
- Kubernetes, `NetworkPolicy`, DB credentials from secrets, infrastructure as code, authentication,
  metrics/dashboards/alerts, threat model: out of scope, see [`out-of-scope-plans.md`](out-of-scope-plans.md).

## Phase 11 — Docs & delivery

- [x] Complete `docs/assumptions.md` (status codes, our own non-functional numbers): done.
      `docs/task.md` dropped by the owner (the PDF is the spec). No further ADRs (owner's
      decision): ADRs 0001–0007 cover the decisions made.
- [x] `api/openapi.yaml` (OpenAPI 3.1), written by hand, spec-first without codegen: endpoints
      `POST /firms`, `GET /firms/{uuid}`, `POST /payments`, all status codes from `docs/assumptions.md`,
      limits (`maxItems`, `maxLength`, amount `pattern`), `additionalProperties: false`.
- [x] **Decision (owner):** keep `{"error", "field"}`; RFC 9457 → `out-of-scope-plans.md`. Was: keep or switch to RFC 9457
      `application/problem+json` (and report all validation errors, not only the first) — before OpenAPI.
      Optionally serve Swagger UI as static files. → Swagger UI container behind nginx at `/docs`,
      spec checked by `make openapi-lint` (Redocly CLI in Docker); Postman imports the spec.
- [x] Render AI logs to `ai-logs/rendered/`: `make ai-logs` (`scripts/render-ai-logs.sh`, jq), index in
      `ai-logs/rendered/README.md`.
- [x] README as a PR description: solution, issues, assumptions, improvements, how to run/verify,
      time spent, how proud.
- [x] Remove `HANDOFF.md` (removed by the owner; the original is in git history).
