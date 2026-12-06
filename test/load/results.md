# Load test results

Runs of `test/load/payments.js` (`make load`, ADR 0006). Thresholds and the meaning of the
scenarios: `docs/assumptions.md` → Non-functional numbers. Add new runs at the top, with the
commit and environment, so that results stay comparable.

## 2026-12-06 — baseline after phase 9.1

**Code:** commit `4ddfa8a` (conditional debit, ADR 0004; 3 replicas behind nginx, ADR 0005).

**Environment:** everything on one machine, with k6 competing with the service for the same CPUs.

| | |
|---|---|
| Host | Apple M4 Pro, 14 CPU cores |
| Docker | Docker Desktop VM: 14 CPU, 8 GB RAM |
| Load generator | k6 v2.4.0 (`grafana/k6:2.4.0`), on the compose `frontend` network → nginx |
| Proxy | nginx 1.29 (alpine), round-robin, upstream keepalive 32 |
| App | 3 replicas, `pool_max_conns=10` each |
| Database | Postgres 18 (alpine), default settings, Docker volume |
| Data | not empty: grew from ~1.5k to ~806k rows in `payments` across these runs |

**Scenarios:** open model (constant arrival rate).
- `independent`: 1–5 payments per request, random payer out of 50 → random payees out of 50
  (10 % to a hot firm).
- `hot`: one of 3 hot firms pays the next one in the ring + a random payee: contention on 3 rows.

Every payer has 10,000,000.00, so every request is expected to return `201`.

### Results

Rates are `RATE` + `HOT_RATE` (requests/s). Latency is `http_req_duration` of `POST /payments`
per scenario. "Achieved" includes the setup/teardown requests (`POST /firms`, `GET /firms`).

| Run | Offered (indep. + hot) | Duration | Requests | Achieved | p95 indep. | p95 hot | max | Failed | Dropped | Invariants | Verdict |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | 200 + 50 (default) | 60 s | 15,208 | 253/s | 3.08 ms | 3.12 ms | 19.8 ms | 0 | 0 | ✓ | pass |
| 2 | 1,000 + 250 | 20 s | 25,206 | 1,256/s | 1.03 ms | 1.03 ms | 11.7 ms | 0 | 0 | ✓ | pass |
| 3 | 2,000 + 500 | 20 s | 50,206 | 2,503/s | 1.09 ms | 1.04 ms | 26.8 ms | 0 | 0 | ✓ | pass |
| 4 | 4,000 + 1,000 | 20 s | 100,203 | 4,997/s | 2.24 ms | 2.18 ms | 51.0 ms | 0 | 4 | ✓ | fail (`dropped_iterations`) |
| 5 | 8,000 + 2,000 | 20 s | 96,625 | 4,795/s | 212.9 ms | 212.2 ms | 319.2 ms | 0 | 103,586 | ✓ | fail (rate, p95) |

Invariants: after each run the sum of all balances of the run's firms was unchanged (run 1: 103
firms, 53,000,000,000 cents as expected), and no balance was negative.

### Conclusions

- **Correctness held under every load**, including overload: no failed request, no overdraft,
  no lost or created money, no deadlock between the ring firms.
- **Saturation at ~5,000 req/s** on this machine. Above that, k6 can't start iterations on time
  (dropped) and latency jumps from ~2 ms to ~200 ms. The limit is the shared CPU (k6 + nginx +
  3 apps + Postgres on one VM), not the locking: the hot scenario's p95 stayed equal to the
  independent one at every rate.
- **Lower latency at higher rate** (runs 2–3 vs 1) is a warm-up/CPU-frequency effect: at 250
  req/s connections and cores are idle between requests. It is not a property of the service.
- **What wasn't measured:** a separate load-generator machine, a production-like Postgres (tuned,
  dedicated disk), long runs (hours) to find pool or memory leaks, and replica failure under load.
