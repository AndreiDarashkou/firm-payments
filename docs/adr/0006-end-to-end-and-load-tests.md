# ADR 0006 — End-to-end and load tests on the running cluster

Status: accepted · 2026-12-06

## Context

In-process tests cover each layer: handlers with fake services, the service with fake stores,
the repository and concurrency on Postgres via testcontainers. Nothing tests the deployed stack
as a client sees it: nginx, 3 replicas, real configuration, connection pools, the network.
We also have no numbers for how the service behaves under sustained load.

## Decision

- **E2E tests: Go `testing` in `test/e2e`, build tag `e2e`.** They are black-box HTTP tests
  against `BASE_URL` (default `http://localhost:8080`, i.e. nginx from `make up`), run with
  `make e2e`. The build tag keeps them out of `make test`, which needs no running cluster.
  The language, the `testing` package and table tests are the same as in the rest of the repo,
  and there are no new dependencies.
- **Isolation through the API, not the database:** every test creates its own firms
  (`POST /firms`) and reads balances (`GET /firms/{uuid}`). Tests run in parallel
  (`t.Parallel()`), repeatedly, on a non-empty database, alongside `make demo`.
- **Payments are verified through balances only.** There is no API to list payments, and the
  database is deliberately unreachable from the host (ADR 0005). Rows in `payments` are covered by
  the repository tests; atomicity shows in the balances (a denied request changes none).
- **Load tests: k6** (`grafana/k6` Docker image, script `test/load/payments.js`, `make load`).
  `setup` creates firms, the scenarios run at a fixed request rate (open model, like Gatling's
  `constantUsersPerSec`), `thresholds` are pass/fail criteria, and `teardown` checks the
  invariants. k6 joins the compose `frontend` network and calls nginx directly. It needs nothing
  on the host but Docker, and adds no Go dependency.

## Alternatives

- **Hurl / `.http` files for E2E:** good for single requests, but weak for parallel scenarios
  and invariant checks. `api/firm-payments.http` stays as documentation.
- **vegeta:** replays a fixed list of requests. Creating firms and checking invariants would need
  extra Go code around it.
- **A load generator in Go:** full control, but we would hand-write rate control, percentiles and
  reports that k6 has built in.
- **Gatling:** familiar, but needs a JVM/Scala or Java project next to a Go repo.

## Consequences

- E2E needs a running cluster (`make up`) and doesn't run in `make test`. CI (phase 10) starts
  compose and then runs `make e2e`.
- Load thresholds are tied to the machine they run on. The numbers in `docs/assumptions.md` are
  a laptop baseline, not production capacity.
- Firms created by the tests stay in the database (no cleanup endpoint). `make reset` wipes them.
