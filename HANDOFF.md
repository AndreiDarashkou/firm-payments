# Handoff — Firm Payments take-home

Context carried over from the planning session (2026-12-05). Start here, then turn this into
`CLAUDE.md`, `docs/task.md`, `docs/assumptions.md` and the first ADRs. This file can be removed
once those exist.

## The task (summary of the assignment)

Web service that receives a **bulk payment request from a single firm**.

- Payer must have enough balance for the **sum of all payments**; otherwise the whole request is
  denied → **422**.
- Otherwise: insert the payments, debit the payer, credit each payee → **201**.
- Service runs as **multiple load-balanced instances**; relational DB (PostgreSQL/MySQL).
- Language: **Ruby, Python or Go** only. Prefer commonly used libraries.
- Any AI tools allowed, but **unedited raw logs** of the conversations must be included; name the
  tools and where each fit in the workflow.

Request:

```json
{
  "payer_firm_uuid": "3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41",
  "payments": [
    { "amount": "1200.75", "payee_firm_uuid": "8b2e4c71-...", "description": "..." }
  ]
}
```

`amount` — USD as a string, positive, at most 2 optional decimal places.

Schema:

- `firms(id INTEGER, name TEXT, balance_cents INTEGER, uuid TEXT)`
- `payments(id INTEGER, payer_firm_id INTEGER, payee_firm_id INTEGER, amount_cents INTEGER, description TEXT)`

Seed + sample (must work end to end):

```sql
INSERT INTO firms (id, name, balance_cents, uuid) VALUES
 (1, 'Pinecrest CPA Group', 5000000, '3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41'),
 (2, 'Lopez Bookkeeping',     50000, '8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10'),
 (3, 'Nair Tax Services',    200000, 'e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25');
```

Pinecrest pays 6250 + 5800.5 → Nair and 1200.75 → Lopez (total $13,251.25) → 201.
After: Pinecrest $36,748.75, Lopez $1,700.75, Nair $14,050.50. Note: two payments to the same payee.

Deliverables:

1. Repository (GitHub, private + shared is fine) — clone, install, run, send the sample request.
   Verification approach and test depth are our call.
2. Commit history + AI transcripts, tools named.
3. README written like a PR description: solution & approach, issues, assumptions, possible
   improvements, how to run/verify. At the end answer: time spent (<3h / 3–6h / >6h how long)
   and how proud (very / fairly / good enough / somewhat disappointed).

No non-functional numbers are given (no RPS, request size, latency) — we define our own in
`docs/assumptions.md`.

## Decisions so far

- **Language:** Go, unless Java is allowed (asked the recruiter, waiting for the answer). I'm a
  Java engineer with no Go experience: AI writes the code and tests, I own the design and review
  every diff. Nothing is committed that I can't explain.
- **Time budget:** estimate 5–6 h; report the real time honestly in the README.
- **Repo:** `firm-payments`, private on GitHub, shared with the reviewers.
- **Load balancer:** not built by us. The task says *assume* multiple instances → correctness must
  not rely on in-memory state. Demo: `docker compose` with 2–3 app instances + nginx + Postgres;
  the concurrency test goes through nginx. k3s / custom gateway → "Possible improvements".
- **Rainbow / blue-green deploy:** skipped; one line in improvements (expand/contract migrations).
- **Build:** one Go module, `go build` / `go test`, `Makefile` (`up`, `test`, `lint`, `demo`).
  The "monorepo" is code + infra + docs + AI logs in one repo.

## Core correctness points (things the reviewers will look for)

- One DB transaction per request — all or nothing.
- Money in integer cents (`int64`); parse the string without floats; reject >2 decimals,
  zero/negative, overflow.
- Concurrency across instances: lock payer (and payees) rows `SELECT ... FOR UPDATE` **in a fixed
  order by id** to avoid deadlocks (A pays B while B pays A), or conditional
  `UPDATE ... WHERE balance_cents >= total`. Pick one in an ADR.
- Payer can also be a payee in other concurrent requests.
- Validation: unknown payer/payee uuid, payer == payee, empty `payments`, too many payments,
  malformed JSON. Decide the status codes (422 vs 400/404) and document them.
- Idempotency (retries) is not in the spec — at least discuss it; maybe an `Idempotency-Key`.
- Hot payee (many payers credit the same firm) is the scaling bottleneck → improvement: ledger /
  async crediting.

## Project rules (to put into CLAUDE.md)

- Concise code; packages by subdomain (`payments`, `firms`, `money`, `httpapi`), not by layer —
  locality, high cohesion, loose coupling, interfaces only at boundaries.
- Migrations are additive only (never edit an applied migration).
- Every logic change comes with a test; a real-Postgres concurrency test is mandatory.
- Before a new module or a large change → write an ADR in `docs/adr/NNNN-<slug>.md`
  (Context / Decision / Alternatives / Consequences, ≤ 1 page).
- Small, meaningful commits — the history is reviewed.
- AI does not commit until I've read the diff.

Planned layout:

```
cmd/server/
internal/{payments,firms,money,httpapi}/
migrations/
docs/{adr/,task.md,assumptions.md}
deploy/{docker-compose.yml,nginx.conf}
ai-logs/{raw/,rendered/}
.claude/settings.json   # SessionEnd/Stop hook → copy transcript
CLAUDE.md  README.md  Makefile
```

First ADRs: 0001 language (Go, why not Java) · 0002 concurrency strategy · 0003 money
representation & parsing · 0004 non-functional assumptions · 0005 testing strategy.

## AI logs

- Claude Code already stores every session as
  `~/.claude/projects/<encoded-project-path>/<session-id>.jsonl` — that is the raw log.
- Project hook (`SessionEnd`, plus `Stop` as a fallback) in `.claude/settings.json`: read
  `transcript_path` from the hook input and copy it to `ai-logs/raw/<date>-<session-id>.jsonl`.
- Small script to render jsonl → markdown into `ai-logs/rendered/`; raw files stay untouched.
- Work only from this folder; keep personal topics (comp, recruiter, other companies) out of these
  sessions. The planning session that produced this file is NOT part of the logs; this file is
  its summary.
- README: name the tool (Claude Code) and the model, and say where it was used.

## Next steps

0. Wait for the recruiter's answer on Java (steps 1–2 don't depend on it).
1. `git init`, hook for logs, `CLAUDE.md`, `docs/task.md`, `docs/assumptions.md`;
   `gh repo create firm-payments --private --source . --push`. (~1 h)
2. ADR 0001–0004. (~0.5 h)
3. Core: schema/migrations, endpoint, validation, transaction. (~2 h)
4. Tests, including the concurrency test through nginx. (~1.5 h)
5. README + the two questions. (~1 h)
