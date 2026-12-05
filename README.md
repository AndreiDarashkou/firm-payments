# Firm Payments

A web service that accepts bulk payment requests from one firm to other firms: if the payer's
balance covers all payments, they are recorded and balances updated atomically (`201`), otherwise
the whole request is denied (`422`). Go + PostgreSQL, designed to run as several instances behind
a load balancer. Take-home assignment — see `TA Firm Payments.pdf`.

> Work in progress — see [`plan.md`](plan.md) for the roadmap.

## Requirements

- Go 1.27+
- Docker (with Compose) — for the database, the containerised app and DB-backed tests

## Run

```bash
make up        # build the image, start Postgres + app on :8080 (migrations run on start)
make seed      # load the three sample firms from the assignment
curl -i localhost:8080/healthz
make down      # stop (make reset also drops the database volume)
```

## API

| Method & path | Purpose | Success | Errors |
|---|---|---|---|
| `POST /payments` | bulk payment from one payer (the assignment) | `201 {"payer_firm_uuid", "total_amount", "payments_count"}` | `400` malformed JSON · `409` concurrent update, retry · `413` body > 1 MiB · `422` validation, unknown firm, insufficient funds |
| `GET /firms/{uuid}` | read a firm and its balance (helper) | `200 {"uuid", "name", "balance_cents"}` | `404` unknown firm |
| `POST /firms` | create a firm (helper) | `201` + `Location` | `400` · `413` · `422` |
| `GET /healthz` | liveness | `200 {}` | — |

Errors are `{"error": "...", "field": "..."}`. Payment `amount` is a dollar string (`"1200.75"`);
firm balances are integer cents. Full rules: [`docs/assumptions.md`](docs/assumptions.md).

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

Run the app from source against the compose database:

```bash
make db-up     # Postgres only, on localhost:5432
make run       # go run ./cmd/server
```

Configuration (environment variables): `HTTP_ADDR` (`:8080`), `DATABASE_URL`
(local compose DB by default), `MIGRATE_ON_START` (`true`), `SHUTDOWN_TIMEOUT` (`10s`).

## Build & test

```bash
make build      # binary in bin/server
make test       # all tests with -race; DB tests start Postgres via testcontainers (Docker needed)
make test-unit  # tests that don't need Docker
make fuzz       # fuzz the money parser (FUZZTIME=60s per target)
make cover      # tests with coverage summary
make lint       # go vet + gofmt check
```

## Layout

`cmd/server` entry point · `internal/api/rest` HTTP · `internal/service` business logic ·
`internal/repository` Postgres · `internal/domain` entities and errors · `internal/money` amounts · `migrations/` SQL schema · `deploy/` compose and seed ·
`api/` HTTP request examples · `docs/` assumptions and ADRs · `ai-logs/` raw AI session logs.
