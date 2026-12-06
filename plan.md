# Plan — Firm Payments

Bulk payment service in Go (see `TA Firm Payments.pdf`; decisions in `docs/assumptions.md` and `docs/adr/`).
Each step ends in a working, verifiable state and one or more small commits.
Tick a box only after its "Done when" check has actually been run.

## Phase 0 — Repository & tooling

- [x] Install Go toolchain (go1.27.4).
- [x] Git repo + GitHub remote `AndreiDarashkou/firm-payments` (already existed).
- [ ] First commit with `.gitignore`, `HANDOFF.md`, `plan.md`, `CLAUDE.md` — after owner review.
- [x] `.claude/settings.json` hook (`SessionEnd` + `Stop`) copying the session transcript to
      `ai-logs/raw/<date>-<session-id>.jsonl` (`scripts/save-transcript.sh`).
- [ ] Push to the private GitHub repo.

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

## Phase 10 — Hardening & polish

- [ ] Request size limit, timeouts, structured logging (`log/slog`), request id.
- [ ] Idempotency: discuss, optionally `Idempotency-Key` header + table.
- [ ] `golangci-lint` in `make lint`; GitHub Actions CI (lint + test).
- [ ] Fitness functions (architecture tests, ArchUnit analogue): enforce ADR 0002 dependency rules
      (`api/rest` → `service` → `repository`; `domain`/`money` import nothing from the project).
      Compare and pick: `arch-go` (YAML: dependencies, package contents, naming — closest to ArchUnit),
      `go-arch-lint`, `depguard` (in golangci-lint), own stdlib test via `go/build`. Naming checks via
      `revive`. Runs in `make test`/`make lint` and CI.

## Phase 10a — Network security (optional, decide later)

- TLS (client → proxy, app → Postgres, mTLS between services): out of scope for the assignment,
  see [`out-of-scope-plans.md`](out-of-scope-plans.md).
- [ ] DB credentials from secrets, not in compose files.
- [x] Network isolation in compose: separate `frontend`/`backend` networks, DB and app replicas not
      exposed on the host, only the proxy is. → `frontend` / `backend` / `data` (only app → db),
      dev override publishes Postgres on 127.0.0.1 only.
- [ ] If Kubernetes manifests are added: `NetworkPolicy` (default deny; proxy → app, app → db only),
      (mTLS between services: `out-of-scope-plans.md`).
- [ ] Document the threat model and what is in/out of scope in `docs/assumptions.md` or an ADR.

## Phase 11 — Docs & delivery

- [ ] `docs/task.md`, complete `docs/assumptions.md` (status codes, our own non-functional numbers), remaining ADRs
      (language choice, concurrency, money, non-functional assumptions, testing strategy).
- [ ] `api/openapi.yaml` (OpenAPI 3.1), written by hand, spec-first without codegen: endpoints
      `POST /firms`, `GET /firms/{uuid}`, `POST /payments`, all status codes from `docs/assumptions.md`,
      limits (`maxItems`, `maxLength`, amount `pattern`), `additionalProperties: false`.
- [ ] **Decision (owner):** error body format: keep `{"error", "field"}` or switch to RFC 9457
      `application/problem+json` (and report all validation errors, not only the first) — before OpenAPI.
      Optionally serve Swagger UI as static files.
- [ ] Render AI logs to `ai-logs/rendered/`.
- [ ] README as a PR description: solution, issues, assumptions, improvements, how to run/verify,
      time spent, how proud.
- [x] Remove `HANDOFF.md` (removed by the owner; the original is in git history).
