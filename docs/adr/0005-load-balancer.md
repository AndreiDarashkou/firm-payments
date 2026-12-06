# ADR 0005 — Load balancer in front of the app replicas

Status: accepted · 2026-12-06

## Context

The service runs as several identical, stateless instances on one Postgres (ADR 0004 keeps all
correctness in the database). Something has to spread requests over them. Authentication isn't
part of the assignment. When it comes, it could be done in the app (middleware) or at the edge
(gateway with JWT/API-key validation), and that would change what sits in front.

## Decision

- **Plain `nginx`** as a round-robin reverse proxy in `deploy/docker-compose.yml`. Only nginx
  publishes a host port (`8080`); the app replicas (`deploy.replicas: 3`) are reachable only on
  the compose network.
- Upstream `app:8080` is resolved through Docker's DNS (`resolve`, nginx ≥ 1.27.3), so replicas
  that restart with new IPs are picked up. Idle keepalive connections to the upstream are reused.
- Retry policy: nginx retries a request on another replica only if it could not connect
  (`proxy_next_upstream error timeout`), **never** after a timeout or a `5xx` on a `POST`
  (nginx default for non-idempotent methods). A payment must not be sent twice.
  Idempotency keys are phase 10.
- The access log includes `upstream_addr`, so the demo can show which replica served each request.
- **Auth is deferred.** When it is added, a new ADR decides between app middleware and a gateway
  (Traefik forward-auth, KrakenD, Envoy). nginx can be swapped out without changing the app.

## Alternatives

- **Traefik:** discovers replicas through Docker labels and has auth/rate-limit middlewares. More
  configuration than we need without auth.
- **KrakenD / other API gateway:** JWT validation, aggregation, rate limits. Overkill before auth
  exists.
- **No proxy, Docker DNS round-robin:** clients cache DNS, so no real balancing or retry on a dead
  replica.

## Consequences

- One extra container; nginx is a single point of failure in compose. In production this is a
  managed load balancer or several proxies.
- nginx is the only entry point: app and DB sit on internal networks, and only the app reaches
  the DB (assumptions.md → Network access). TLS termination would belong here (out of scope: `out-of-scope-plans.md`).
