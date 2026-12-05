# ADR 0001 — Database access and migrations

Status: accepted · 2026-12-05

## Context

The service needs PostgreSQL access and a repeatable way to create the schema from the assignment.
It runs as several instances behind a load balancer, so several processes may start at the same time.
We want commonly used libraries and tests against a real database.

## Decision

- **Driver: `pgx/v5` with `pgxpool`.** The de-facto standard Postgres driver for Go; native API
  (no `database/sql` layer), typed errors (`*pgconn.PgError` with SQLSTATE and constraint name),
  built-in pool.
- **Migrations: `golang-migrate`, plain SQL files** in `migrations/`, embedded into the binary
  (`embed.FS`), applied on start when `MIGRATE_ON_START=true` (default). golang-migrate takes a
  Postgres advisory lock, so concurrent instance start-ups are safe.
- **Migrations are additive:** a committed migration is never edited; changes go into a new file.
  Every `up` has a `down` for local use.
- **Seed data is not a migration:** `deploy/seed.sql` (`make seed`) — demo data must not reach
  real environments.
- **DB tests use `testcontainers-go`** (throwaway `postgres:18-alpine` per test); skipped with `-short`.

## Alternatives

- `database/sql` + `lib/pq`: `lib/pq` is in maintenance mode; pgx is its recommended successor.
- `sqlc` / an ORM (GORM, ent): extra code generation or magic for two tables; plain SQL is easier
  to review, especially for row locking.
- `goose` / `atlas`: comparable to golang-migrate; golang-migrate is the most widespread.
- Separate one-shot `migrate` container in compose: cleaner separation, but one more moving part,
  and tests would still need to migrate from Go.
- Tests against the compose DB: no Docker-in-test dependency, but shared state between test runs.

## Consequences

- One binary carries its schema; `docker compose up` gives a ready database.
- In production one would rather run migrations as a separate deploy step (and with expand/contract
  for zero-downtime) — `MIGRATE_ON_START=false` allows it.
- `make test` needs Docker; `make test-unit` runs without it.
