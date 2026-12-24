# Logs, metrics and traces

What OpenConsentry logs, how to turn on traces, which endpoints to probe, and what to alert on. It is for whoever operates the server.

## Logs

Logs are one JSON object per line on stdout. Set the level with `OC_LOG_LEVEL` (`debug`, `info` default, `warn`, `error`).

| Field | |
|---|---|
| `ts` | Time |
| `level` | `debug`, `info`, `warn`, `error` |
| `msg` | Human-readable message |
| `event` | Stable event name, for filtering and alerts |
| `trace_id`, `span_id` | Present inside a request when tracing is active |
| `err.type`, `err.message` | On errors |

Other fields depend on the event. Request lines carry `http.method`, `http.route`, `http.status` and `duration_ms`, where `http.route` is the route pattern, not the raw path.

### Events

| `event` | Level | When | Extra fields |
|---|---|---|---|
| `server.started` | info | Startup | `version`, `addr`, `public_url`, `local_auth`, `oidc` |
| `server.stopping` | info | SIGTERM received | `delay_ms` |
| `db.migrated` | info | Migrations applied at startup (`OC_AUTO_MIGRATE`) | `count` |
| `http.request` | info (error for 5xx) | One per request, except health probes | `http.method`, `http.route`, `http.status`, `duration_ms` |
| `proxy.untrusted` | warn | Once per process: a request carried a forwarded client address, but `OC_TRUSTED_PROXIES` is not set. Behind a proxy, [set it](../reference/configuration.md#client-ip-and-proxies); on a server that clients reach directly, any client can cause the line, and there is nothing to do | `header` |
| `http.error` | error | A request failed with a server error | `http_method`, `http_route`, `err` |
| `auth.login` | info | Panel sign-in | `user_id` (`u_…`) |
| `auth.login_failed` | warn | Failed password sign-in | |
| `auth.oidc_failed` | warn | SSO sign-in failed | `reason`, `err` |
| `auth.oidc_error` | error | SSO could not start (discovery failed) | `err` |
| `consent.accepted`, `consent.declined`, `consent.withdrawn` | info | A decision was recorded (not for replays) | `workspace`, `mode`, `document`, `version`, `source` |
| `api.rate_limited` | info | A `/v1` request was refused with 429 by the [limit](../reference/configuration.md#api-rate-limits) per address or per credential (not for render limits) | `limit` (`ip` or `key`), `route_group` (`server` or `client`) |
| `customer.erased` | info | A customer was erased through the API | `workspace`, `mode` |
| `evidence.extended` | info | Evidence holds were extended through the API | `workspace`, `mode`, `count` |
| `document.published` | info | A version was published | `workspace`, `version` |
| `document.rendered` | info | A text with placeholders was filled in (not for replays); values and text are never logged | `workspace`, `mode`, `document`, `version`, `language`, `source` |
| `chain.anchor` | info | Hourly, once per chain | `workspace_id`, `mode`, `seq`, `head_hash` |
| `evidence.chain_broken` | error | A verification failed | `workspace`, `mode`, `first_bad_seq` |
| `job.finished` | info | An hourly job changed something: `retention` erased network data, `render_purge` cleared expired renders, deleted old ones, or erased what remained of erased customers, `evidence_retention` erased evidence whose retention ended | `job`, `count`, `duration_ms` |
| `job.retention_failed`, `job.anchor_failed`, `job.purge_failed`, `job.render_purge_failed`, `job.evidence_retention_failed` | warn | An hourly job failed (`job.evidence_retention_failed` also once per evidence row it could not erase, with `evidence_event_id`) | `err` |

### No personal data in logs

Logs never contain IP addresses, emails, customer ids, API keys, client tokens, request bodies, query strings or user agents. Request lines have the route pattern only, so `/v1/customers/{id}` appears, never the id. That means logs can be shipped to a log service and kept for a long time without becoming a second copy of personal data. Keep it that way: do not add a proxy access log that records full URLs in front of the server, because customer ids are in the paths.

### Chain anchors

Every hour each instance writes one `chain.anchor` line per workspace and mode:

```json
{"ts":"…","level":"info","msg":"chain head","event":"chain.anchor","workspace_id":"7ba7…","mode":"live","seq":812,"head_hash":"8c0d…"}
```

Ship these lines to storage that database administrators cannot edit, and keep them as long as you keep the evidence. A rewritten chain no longer contains the logged hashes at those positions. See [Evidence](../system/evidence#against-someone-with-database-access) and [Backups and upgrades](./operations#verifying-the-evidence-chain).

## Traces

Tracing is off until you set an OTLP/HTTP endpoint.

| Variable | |
|---|---|
| `OTEL_EXPORTER_OTLP_ENDPOINT` or `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | Turns on OTLP/HTTP trace export, for example `http://otel-collector:4318` |
| `OTEL_SERVICE_NAME` | Defaults to `openconsentry` |
| `OTEL_TRACES_EXPORTER=none` | Turns tracing off even when an endpoint is set |
| `HTTPS_PROXY`, `NO_PROXY` | Honored for the trace endpoint and the OIDC provider |

Other standard `OTEL_EXPORTER_OTLP_*` variables (headers, protocol options) are read by the OpenTelemetry exporter. The service name and version are attached as resource attributes. Incoming W3C `traceparent` headers are honored, so a trace started in your application continues through OpenConsentry.

Spans are one per HTTP request, named `METHOD /route/pattern`, with only the method, the route pattern and the status code. No client address, user agent, query string or customer id is recorded. Database calls appear as child spans. Health and readiness probes are not traced or logged.

## Health endpoints

| Endpoint | Meaning |
|---|---|
| `GET /healthz` | 200 while the process runs. Use for liveness. |
| `GET /readyz` | 200 only when the database answers within 2 s; 503 while draining after SIGTERM. Use for readiness and load balancing. |
| `GET /v1/health` | No key needed. `{"status":"ok"}` or 503 `{"status":"unavailable"}`. For your applications' checks and external monitoring; unaffected by draining. |

Never restart instances because of `/readyz` failures: a database outage would restart all of them at once.

## Metrics

OpenConsentry has no Prometheus endpoint and exports no metrics of its own. Use the access log lines (`http.request`, with `http.status` and `duration_ms`), traces, and probes of `/v1/health`. Count `api.rate_limited` lines by `limit` and `route_group` for the API's rate limit refusals. Container and PostgreSQL metrics come from their usual exporters.

## What to alert on

| Signal | Why |
|---|---|
| `/v1/health` or `/readyz` failing from outside, on all instances | Gates fail closed: sign-ups and checkouts that depend on them stop. Page someone. |
| `event=evidence.chain_broken` | The evidence chain failed verification. Treat it as a security incident; do not wait. |
| No `chain.anchor` lines for more than about 2 hours from a running cluster | The anchor job is failing or logs are not arriving; you lose tamper detection. Also alert on `job.anchor_failed`. |
| Rate of `http.request` with `http.status` 5xx, or `event=http.error` | Server errors. |
| Latency: p95 of `duration_ms` on `POST /v1/gates/{key}/check` | The check is on your users' path. Your applications wait up to 5 s per attempt. |
| Many `api.rate_limited` | A client is flooding the API or guessing keys (`limit=ip`), or a backend is looping (`limit=key`). If your own backends hit it in normal use, raise `OC_RATE_*`, or check `OC_TRUSTED_PROXIES`: without it everyone shares the proxy's address. |
| Many `auth.login_failed` or `auth.oidc_failed` | Someone is guessing passwords, or SSO is misconfigured. |
| `job.retention_failed` | Raw IP addresses and user agents are not being deleted on schedule. |
| `job.evidence_retention_failed` | Evidence of erased customers is not being deleted when its retention ends. |
| Only one instance ready | You lost redundancy. |
| Database: connections, disk, replication lag, backup age | The database is the single point of failure. |
