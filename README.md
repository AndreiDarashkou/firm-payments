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
make cover      # tests with coverage summary
make lint       # go vet + gofmt check
```

## Layout

`cmd/server` entry point · `internal/api/rest` HTTP · `internal/service` business logic ·
`internal/repository` Postgres · `migrations/` SQL schema · `deploy/` compose and seed ·
`docs/` assumptions and ADRs · `ai-logs/` raw AI session logs.
