# ADR 0002 — Layered architecture, domain modules later

Status: accepted · 2026-12-05

## Context

The service is small today: two tables, firm creation and one bulk-payment use case. The owner
reviews every diff and comes from Java, where controller → service → repository is the familiar
shape. Correctness rules (one transaction per request, row locking, money in cents) must sit in
one obvious place, testable without HTTP and, where possible, without a database.

Go favours packages by responsibility and small consumer-side interfaces; it has no DI container,
so wiring is explicit.

## Decision

Packages by **technical layer**, dependencies pointing one way:

```
cmd/server        wiring: config → pool → repository → service → rest (manual DI)
internal/api/rest HTTP: routing, JSON decode/encode, error → status mapping
internal/service  business rules, validation, transaction boundaries
internal/repository  SQL via pgx; DB errors → domain errors
internal/domain   entities and domain errors; imports nothing from the project
internal/money    amount parsing/formatting (pure functions)
```

- `rest` → `service` → `repository`; everyone may import `domain` (and `money`). Never upwards.
- Each consumer declares the interface it needs (`service.FirmStore`, `rest.FirmService`);
  implementations are concrete structs (`repository.Firms`, `service.Firms`). No `I`/`Impl`.
- Error contract: `repository` returns `domain.ErrNotFound` / `ErrAlreadyExists`, `service`
  returns `*domain.ValidationError`, `rest.writeError` is the only place that picks an HTTP status.
- Type names don't repeat the package: `repository.Firms`, `service.Payments`.

**When to switch to domain modules:** once a layer package holds several unrelated subdomains
(roughly: a third aggregate, or a layer file set that no longer fits in one's head), split into
`internal/<module>/{rest,service,repository}` (`firms`, `payments`, …), keeping the same rules
inside each module and cross-module calls only through a module's service API. That move gets its
own ADR.

## Alternatives

- **Packages by domain from day one** (`internal/firms`, `internal/payments`): better cohesion
  at scale and the more idiomatic Go default, but for two small aggregates it splits little code
  across many packages, and the payment use case touches both firms and payments anyway.
- **Hexagonal / ports-and-adapters with separate port packages:** more indirection than value at
  this size; consumer-side interfaces already give the testability.
- **Flat single package:** fastest to write, but no enforced boundary between HTTP, rules and SQL.

## Consequences

- Familiar to reviewers from any background; each layer is unit-tested with hand-written fakes,
  only `repository` needs Postgres.
- A payment request crosses all layers in a straight line, so the transaction boundary
  (service) and locking SQL (repository) are easy to find and review.
- Adding a feature touches several packages (one file in each) — acceptable at this size; it is
  the main signal to watch for the split into domain modules described above.
