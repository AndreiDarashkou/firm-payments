# Out-of-scope plans

Ideas that make sense for a production service but are deliberately **not** part of this
assignment. Each entry: what, why it matters, how we would do it, and what it depends on.
The in-scope roadmap is [`plan.md`](plan.md).

- [Technical](#technical): how the service is built, run and operated.
- [Non-technical (product)](#non-technical-product): what the service offers; each one is a
  business decision first, then an ADR.

## Technical

### TLS

Not needed for the assignment: everything runs locally in one Docker Compose project, and only
nginx is reachable from the host (`docs/assumptions.md` → Network access). In production all
traffic must be encrypted.

- **Client → load balancer:** terminate TLS at nginx (or a managed load balancer / gateway,
  ADR 0005), redirect HTTP → HTTPS, send `Strict-Transport-Security`; certificates from
  Let's Encrypt or the platform's certificate manager, not from the repository.
- **App → Postgres:** `sslmode=verify-full` in `DATABASE_URL` with the server CA mounted into the
  app; Postgres configured with `ssl = on` and `hostssl` rules in `pg_hba.conf`.
- **Between services (optional):** mTLS nginx → app, usually via a service mesh in Kubernetes
  rather than by hand.
- Depends on: the deployment target (managed LB, Kubernetes, VMs) and the gateway/auth decision
  (ADR 0005).

### Fitness functions (architecture tests, coverage, quality gates)

Not needed yet: the codebase is small (about 1,100 lines without tests), the owner reviews every
diff, and the layering rules of ADR 0002 hold today. They pay off once several people change the
code or the split into domain modules happens. Fitness functions turn reviewed rules into
checks that fail the build.

- **Architecture tests (ArchUnit analogue):** enforce ADR 0002 — `api/rest` → `service` →
  `repository`, never upwards; `domain` and `money` import nothing from the project; after a split,
  modules talk only through each other's public API. Options: a stdlib test with `go/build`
  or `golang.org/x/tools/go/packages` (no new dependency), `depguard` in golangci-lint,
  `arch-go` (YAML rules for dependencies, package contents, naming; closest to ArchUnit),
  `go-arch-lint`. After a split into `internal/<module>/internal/...`, the compiler already
  forbids cross-module imports of internals; the test covers the rest.
- **Coverage gate:** `go test -coverprofile` in CI with a minimum per package (higher for
  `service`, `repository`, `money`), and coverage of the diff on pull requests.
- **Quality gates in CI:** golangci-lint with a fixed rule set (`revive` for naming, `errcheck`,
  `gosec`, `staticcheck`), `deadcode`, `govulncheck` for dependencies, gofmt; e2e on a compose
  cluster.
- **Non-functional checks:** the k6 thresholds (`make load`: zero 5xx, p95) as a nightly or
  pre-release job; a migration check that every `up` has a `down` and existing scripts are never
  edited (compare against `main`).
- Depends on: CI (below) and the decision to split into domain modules (ADR 0002).

### Linting and CI

Not needed yet: one developer, `make lint` (`go vet`, gofmt) and `make test` run before every
commit, and the owner reviews each diff.

- **golangci-lint** in `make lint` with a committed `.golangci.yml`: `staticcheck`, `errcheck`,
  `revive` (naming rules from `CLAUDE.md`), `gosec`, `errorlint`, `gofmt`/`goimports`. Pinned
  version, run through `go run` or the official Docker image, so no local install is needed.
- **CI (GitHub Actions):** on every push and pull request: lint, `make test` (testcontainers
  works on hosted runners), `govulncheck`; e2e on a compose cluster (`make up && make e2e`);
  the quality gates from Fitness functions above. Required checks before merge.
- Depends on: a shared repository with branch protection.

### Infrastructure and deployment

Not needed for the assignment: Docker Compose on one machine is the delivery target
(`deploy/`), and production platform choices belong to the team that runs it.

- **Kubernetes:** Deployment for the app (replicas, readiness/liveness on `/healthz`, resource
  limits, rolling update with expand/contract migrations, see `CLAUDE.md`), Service and Ingress
  instead of nginx, HorizontalPodAutoscaler, PodDisruptionBudget; Helm or Kustomize.
- **NetworkPolicy:** default deny; ingress → app, app → Postgres only (the compose networks
  `frontend` / `backend` / `data` already model this).
- **Secrets:** DB credentials out of the compose files and from the platform's secret store (Kubernetes Secrets with external
  secrets, Vault, cloud secret manager), a separate DB role for migrations vs the app.
- **Infrastructure as code:** Terraform for the cluster, managed Postgres (backups,
  point-in-time recovery, a replica), DNS and certificates; environments dev / staging / prod.
- Depends on: the target platform (cloud, on-premises) and the gateway decision (ADR 0005).

### Threat model

Not needed for the assignment: the scope is local, with no users, no authentication and no
internet exposure (`docs/assumptions.md` → Network access). It becomes useful once the service
is exposed and handles real money.

- A short document (STRIDE per component: client, gateway, app replicas, Postgres, CI): assets
  (balances, payment history, credentials), trust boundaries, threats with their mitigations
  (TLS, authentication, rate limits, least-privilege DB roles, audit trail) and what is accepted.
- Reviewed on every change of the architecture or the exposure.
- Depends on: authentication, the deployment target and the security team's process.

### Authentication and authorization

Not part of the assignment: the spec has no users or credentials, and every caller may pay from
any firm. In production that is the first thing to close.

- **Authentication:** OAuth 2.0 / OIDC access tokens (JWT) validated at the gateway or in app
  middleware (ADR 0005 leaves this choice to a new ADR); service-to-service calls with client
  credentials or mTLS.
- **Authorization:** a caller may pay only from a firm it belongs to (`payer_firm_uuid` is
  checked against the token's claims); roles for creating firms and reading balances.
- Rate limits per client at the gateway.
- Depends on: the company's identity provider and the gateway choice (ADR 0005).

### Rate limiting

Decided: limits on both sides, not implemented for the assignment. Without authentication a
"client" is only an IP address, and the load test shows no overload below ~5,000 req/s on one
machine (`test/load/results.md`).

- **Load balancer (per client):** nginx `limit_req` / `limit_conn` keyed by client IP (by API key
  or token subject once authentication exists), with a small burst; `429 Too Many Requests` with
  `Retry-After`. One nginx sees all traffic, so the limit is global; with several balancers or a
  managed gateway, its own rate-limit feature (ADR 0005).
- **Application (per payer firm):** a limit per `payer_firm_uuid`, which only the app sees (it is
  in the body), so one hot payer can't hold all pool connections waiting on its row lock. An
  in-memory token bucket (`golang.org/x/time/rate`) per replica gives an approximate global
  limit (replicas × N); an exact one needs shared state: Redis, or a counter in Postgres
  (extra writes on the hot row — not worth it).
- Limits and bursts come from load tests and business expectations (requests per firm per minute).
- Depends on: authentication (a real client identity) and the gateway choice (ADR 0005).

### Observability: metrics, dashboards, alerts

Not needed yet: structured JSON logs (`log/slog`) and the k6 report cover local runs. Production
needs to see problems before users report them.

- **Metrics:** Prometheus `/metrics` on each replica (or OpenTelemetry): request rate, errors and
  latency per route and status (RED); payment outcomes (`201` vs `422 insufficient funds`), batch
  size; pgxpool stats (acquired, idle, wait time), transaction and lock wait durations; Go runtime.
- **Tracing:** OpenTelemetry traces HTTP → service → SQL, request id in logs and traces.
- **Grafana dashboards:** an **L0 dashboard** (one screen the on-call opens first: availability,
  error rate, p95/p99 latency, throughput, DB health, per replica) and drill-down boards for
  payments and the database.
- **Log aggregation:** the app already writes one JSON object per line to stdout (phase 10);
  shipping and storage are platform work. Either **Loki** (Promtail / Grafana Alloy / Vector
  scraping container stdout, a few low-cardinality labels such as `service`, `env`, `level`;
  everything else stays in the JSON body and is queried with LogQL) or **Elasticsearch /
  OpenSearch + Kibana / OpenSearch Dashboards** (Filebeat / Fluent Bit / Vector, an ingest
  pipeline mapping our field names to ECS if needed). Retention per environment, no secrets or
  personal data in logs, request id to jump from a log line to the trace.
- **Alerts:** on SLO burn rate (5xx ratio, p95 over budget), pool saturation, DB down or
  replication lag, a replica not ready; routed to on-call with a runbook link each.
- Depends on: the monitoring stack of the platform (Prometheus/Grafana, a managed APM) and
  agreed SLOs.

### API contract: RFC 9457 errors, contract tests, code generation

Decided: keep the error body `{"error", "field"}` (first error only) for the assignment; the
hand-written `api/openapi.yaml` describes it.

- **RFC 9457 `application/problem+json`:** `{"type", "title", "status", "detail", "instance"}`
  plus an `errors` array with every validation failure (`{"field", "detail"}`), not just the
  first. A standard shape for clients and gateways. Needs: `writeError`, validation that
  collects all errors, every test level, `openapi.yaml`, a version or a transition period for
  existing clients.
- **Contract tests:** validate every e2e response against `openapi.yaml` (e.g.
  `kin-openapi`'s `openapi3filter`), so the spec can't drift from the code.
- **Code generation** (`oapi-codegen`) of request/response types from the spec, if the API grows.
- Depends on: client needs and the number of API consumers.

### Idempotency keys: expiry and stricter use

Implemented (ADR 0007): optional `Idempotency-Key`, kept forever in `payment_batches`.

- **Expiry:** keys only need to outlive the client's retry window (e.g. 24 h). A periodic job
  sets `idempotency_key = NULL` on old batches (the batch row stays: payments point to it).
  Needs an index on `created_at` while the table is small, or a DBA-applied one later.
- **Required key:** make the header mandatory for `POST /payments` (`400` without it) once all
  clients send one: no accidental double charge at all. A breaking change, announced first.
- **Remember denials too:** today a retry after `422` is evaluated again. Storing the `422`
  answer would make the outcome stable even if money arrived in between; it needs a status
  column on `payment_batches`.
- Depends on: client behaviour (retry policy, whether they all send keys).

## Non-technical (product)

Product decisions that would change the domain model. Each needs a business owner's answer before
any design work.

### Partial batches ("pay what fits")

Today a batch is all or nothing, as the assignment requires (`docs/assumptions.md` → Processing a
batch).

- Option: accept the payments that fit the balance and deny the rest, returning per-payment
  results (`207`-style body). Then the order of payments matters: request order, priority field,
  or due date.
- Questions for the business: is a partly paid batch acceptable to the payer and payees, who
  chooses the order, how are the denied payments retried?
- Depends on: a batch status and per-payment status in `payment_batches`/`payments`; a new API
  version.

### Duplicate payment warning

Without an `Idempotency-Key`, a resent request is a new payment (ADR 0007). Deriving a key from
the payload on the server was rejected: it would silently drop intended identical payments.

- Option: detect a batch without a key that matches one from the same payer stored in the last N
  minutes (same request hash). The batch **is still executed**, and the response carries a flag
  (e.g. `possible_duplicate: true`) and a `WARN` is logged. A UI can then ask "you already sent
  this payment, undo?".
- Questions for the business: the window length; warn only, or require confirmation before
  executing (a two-step flow); is undo a reversal payment?
- Depends on: an index on `payment_batches (payer_firm_id, request_hash, created_at)`; the UI
  flow; reversals (see Ledger).

### Scheduled payments

The request has no date: a batch is executed when it arrives.

- A `pay_on` date per batch or payment, a queue of scheduled batches and a worker that executes
  them in date order, with the same balance check at execution time; cancellation before the date.
- Questions for the business: what if the balance is short on the day (retry, notify, cancel)?
- Depends on: a background worker, batch statuses, notifications.

### Multiple currencies

Today every amount is USD with 2 decimals (ADR 0003).

- Each firm account (or balance) has a currency; a payment is in one currency; amounts keep
  `int64` minor units, with the number of decimals per currency (ISO 4217: JPY 0, USD 2, BHD 3).
- Questions for the business: can a firm hold balances in several currencies? Can one bulk request
  mix currencies, and is the "all or nothing" check per currency?
- Depends on: a new ADR replacing parts of ADR 0003; schema change via expand/contract.

### Currency conversion

Paying a firm in another currency than the payer's.

- An FX rate source (provider, refresh interval), the rate and its timestamp stored with each
  payment, rounding rules and who absorbs the difference, fees, rate expiry for quotes.
- Questions for the business: who sets rates and margins, is a quote shown before paying,
  what happens if the rate changes during a request?
- Depends on: multiple currencies; legal and accounting requirements.

### Ledger (double-entry bookkeeping)

Today a payment changes two balance columns; the history is the `payments` table.

- An append-only ledger: every money movement is a set of entries (debit payer, credit payee)
  that sum to zero; balances are derived from entries or kept as a checked cache of them.
  Reversals and refunds are new entries, never updates.
- Gives reconciliation, point-in-time balances and statements per firm.
- Depends on: accounting requirements; replaces the balance update in ADR 0004 with entries
  plus a balance check under the same row lock.

### Audit trail

Who did what and when, for compliance and disputes.

- An immutable audit log of every change (firm created, payment batch accepted or denied, balance
  changed) with the actor, request id, time and before/after values; retention period; access only
  for auditors. The `version` counter on firms (ADR 0004) is a start.
- Questions for the business: which regulations apply, how long records are kept, whether denied
  requests must be recorded too.
- Depends on: authentication (an actor to record) and, ideally, the ledger.
