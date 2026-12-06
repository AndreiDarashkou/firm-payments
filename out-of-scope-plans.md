# Out-of-scope plans

Ideas that make sense for a production service but are deliberately **not** part of this
assignment. Each entry: what, why it matters, how we would do it, and what it depends on.
The in-scope roadmap is [`plan.md`](plan.md).

## TLS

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
