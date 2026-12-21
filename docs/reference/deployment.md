# Deployment

OpenConsentry is one stateless binary (with the panel embedded) plus PostgreSQL 15 or newer (tested on 17). The image is `distroless/static`, runs as a non-root user, listens on 8080, and has no shell.

```sh
docker build -t openconsentry:0.1.0 --build-arg VERSION=0.1.0 .
```

## It sits in the critical path

Gates fail closed. If OpenConsentry or its database is unreachable, every app that checks a gate stops sign-ups, checkouts or whatever the gate protects. Plan for it like a payment dependency:

- **Run at least 2 replicas**, on different hosts. Instances share nothing but the database, so any number can run behind one load balancer.
- **Make PostgreSQL highly available**, with a replica or managed failover, and take backups ([below](#backups)). The database is the single point of failure; the app servers are not.
- **Separate liveness from readiness.**
  - `GET /healthz` answers 200 while the process runs; use it for liveness (restart on failure).
  - `GET /readyz` answers 200 only when the database answers within 2 s, and 503 while draining; use it for readiness (routing).
  - Never restart on readiness failures: a database outage would otherwise restart every instance at once.
- **Use rolling updates with start-first ordering**, so a new instance is ready before an old one stops.
- **Drain on shutdown.** On SIGTERM an instance answers 503 on `/readyz` for `OC_SHUTDOWN_DELAY` (default 5 s), then stops accepting connections, then gives in-flight requests up to 20 s. Set your orchestrator's stop grace period to at least 30 s.
- **Set `OC_TRUSTED_PROXIES`.** Behind a load balancer or reverse proxy, every request otherwise seems to come from the proxy: decisions record the proxy's IP, and the sign-in limit per IP lumps all users together. Name only your proxies' networks, never `0.0.0.0/0`. See [Configuration](./configuration#client-ip-and-proxies).
- **Limits are per instance.** Instances share no memory, so each one counts on its own: sign-in attempts (30 per IP and 10 per account in 10 minutes), machine translations (30 per workspace in 10 minutes), one running chain verification per chain, on the [management API](./management-api) 300 requests and 60 writes a minute per token and 30 unknown tokens per IP in 10 minutes, and on the public API the [limits per address and per credential](./configuration.md#api-rate-limits) and the render limits. With N replicas a client spread across them gets up to N times these numbers. If that matters, add rate limits at your proxy as well, or route the panel's sign-in to one instance with sticky sessions.
- **Give applications a health URL.** `GET /v1/health` needs no key. It answers `{"status":"ok"}` (200) when the service can serve checks and `{"status":"unavailable"}` (503) otherwise. It ignores draining, so a rolling update does not look like an outage. Apps can use it in their own readiness checks or dashboards.

### Guidance for applications

The SDKs use a 5 s timeout per attempt and retry once after a dropped connection, a timeout, or a 502/503/504. They never retry a 4xx. Writes keep their idempotency key across the retry, so a decision is never recorded twice. After the second failure the result is "not allowed".

- Keep the gate check on the request path short: do not raise the timeout above a few seconds, and do not add more retries.
- Show the person a clear "try again" state when the check fails. `<ConsentGate>` does this already.
- Do not cache an `allow` beyond the current request. A new document version must block on the next check.

## Database roles

Use two roles:
- an **owner** that runs migrations;
- a **runtime** role for the server, which cannot change the schema or rewrite evidence.

Triggers already reject updates and deletes on `consent_events`, `audit_log` and `consent_requests`. Only a table owner could disable those triggers, so the runtime role must not own the tables.

As a superuser:

```sql
CREATE ROLE oc_owner LOGIN PASSWORD '…';
CREATE ROLE oc_app   LOGIN PASSWORD '…';
CREATE DATABASE openconsentry OWNER oc_owner;
\c openconsentry
REVOKE ALL ON DATABASE openconsentry FROM PUBLIC;
GRANT CONNECT ON DATABASE openconsentry TO oc_app;
ALTER SCHEMA public OWNER TO oc_owner;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
```

Run the migrations as the owner:

```sh
docker run --rm -e OC_DATABASE_URL='postgres://oc_owner:…@db/openconsentry' openconsentry:0.1.0 migrate
```

Then, as the owner, grant the runtime role what it needs. Repeat this after every upgrade that adds tables.

```sql
GRANT USAGE ON SCHEMA public TO oc_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO oc_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO oc_app;
REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON schema_migrations FROM oc_app;
REVOKE UPDATE, DELETE, TRUNCATE ON consent_events, audit_log, consent_requests, import_tombstones FROM oc_app;
REVOKE DELETE, TRUNCATE ON event_evidence FROM oc_app;
```

Run the server with `oc_app` and leave `OC_AUTO_MIGRATE` off. The server checks at startup that no migration is pending and refuses to start otherwise.

With this setup, the runtime role is refused when it tries to update or truncate `consent_events`, delete from `audit_log`, or disable or drop the triggers. Even someone holding the runtime role's password can only append evidence.

## Backups

Back up the whole database: point-in-time recovery, or at least daily `pg_dump`.

- **Erasure is part of the data.** A restore brings back personal data that was erased after the backup. Keep backups no longer than your erasure promise allows, or re-run erasures after a restore: the audit log lists them as `customer.erased`.
- **The chain is self-checking.** `openconsentry verify --workspace SLUG`, or Verify in the panel, recomputes every link and hash.
  - Every hour each instance also logs the head of every chain (`event=chain.anchor`, with `seq` and `head_hash`). Ship those logs somewhere the database administrators cannot edit.
  - To prove history was not rewritten, compare a logged `head_hash` with the hash of the event at that `seq`, shown in the panel's evidence view and in exports. A rewrite would have to change the logs too.

## Example: Docker Swarm with Traefik

```yaml
services:
  openconsentry:
    image: registry.example.com/openconsentry:0.1.0
    environment:
      OC_PUBLIC_URL: https://consent.example.com
      OC_DATABASE_URL_FILE: /run/secrets/oc_database_url
      OC_TOMBSTONE_KEY_FILE: /run/secrets/oc_tombstone_key
      OC_TRUSTED_PROXIES: 10.0.0.0/8
      OC_OIDC_ISSUER: https://auth.example.com/application/o/openconsentry/
      OC_OIDC_CLIENT_ID: openconsentry
      OC_OIDC_CLIENT_SECRET_FILE: /run/secrets/oc_oidc_secret
      OC_OIDC_ADMIN_GROUP: openconsentry-admins
      # Single sign-on only: no first-run setup screen, so nothing is open to whoever reaches the panel first.
      OC_AUTH_LOCAL: "false"
      OTEL_EXPORTER_OTLP_ENDPOINT: http://otel-collector:4318
    secrets: [oc_database_url, oc_tombstone_key, oc_oidc_secret]
    stop_grace_period: 30s
    deploy:
      replicas: 2
      placement:
        max_replicas_per_node: 1
      update_config:
        order: start-first
        parallelism: 1
        failure_action: rollback
      labels:
        traefik.enable: "true"
        traefik.http.routers.openconsentry.rule: Host(`consent.example.com`)
        traefik.http.routers.openconsentry.tls.certresolver: letsencrypt
        # The panel port. In Swarm the first administrator comes from the admin group: a member who signs in with
        # single sign-on becomes an instance administrator. Password sign-in (OC_AUTH_LOCAL) can be turned on later.
        traefik.http.services.openconsentry.loadbalancer.server.port: "8080"
        traefik.http.services.openconsentry.loadbalancer.healthcheck.path: /readyz
        traefik.http.services.openconsentry.loadbalancer.healthcheck.interval: 5s
secrets:
  oc_database_url: { external: true }
  oc_tombstone_key: { external: true }
  oc_oidc_secret: { external: true }
```

The image's built-in `HEALTHCHECK` probes `http://127.0.0.1:8080/readyz`. Swarm uses it to decide when a new task is ready during a start-first update. If you change `OC_LISTEN_ADDR`, override the health check with `openconsentry healthcheck --url …`.

## Kubernetes

- `livenessProbe`: `httpGet /healthz`.
- `readinessProbe`: `httpGet /readyz`, period 5 s.
- Set `terminationGracePeriodSeconds: 30` and keep `OC_SHUTDOWN_DELAY` at 5 s or more.
- Add a PodDisruptionBudget with `minAvailable: 1`, and spread replicas across nodes.

## First run

Start the server and, within 15 minutes, open the panel: a server without users shows **Create the first administrator** instead of the sign-in. The account created there is the instance administrator. Until it exists anyone who can reach the panel can create it, so keep the port private until then; details in [Running in production](../self-hosting/production#first-administrator). With OIDC only, see [Connecting Authentik](../self-hosting/authentik#first-admin).

Then, in the panel:
1. Create a workspace (one per application).
2. Set its allowed origins for browser use.
3. Write and publish documents.
4. Group the documents into gates.
5. Create an application key under Developers.

## Moving from another system

Decisions recorded elsewhere can be brought in with `POST /v1/import/events` ([API](api.md#importing-past-decisions)). In short:
1. Publish the texts the old system showed as versions.
2. Create an **Import** key under Developers.
3. Send the decisions in batches, oldest first.
4. Revoke the key when you are done.

Imported decisions keep their original time, are marked as imported with their source, and never override a decision made in OpenConsentry.
