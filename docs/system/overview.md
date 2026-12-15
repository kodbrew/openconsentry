# System overview

OpenConsentry is a single Go binary with the panel built in, plus a PostgreSQL database. Instances keep no state of their own, so you can run as many as you like behind a load balancer.

## Who talks to it

```
                 ┌──────────────────────────────────────────────┐
 Your backend ──▶│ /v1/…          public API (secret keys)      │
 Browser / app ─▶│ /v1/client/…   client API (client tokens)    │──▶ PostgreSQL
 Panel users ───▶│ /api/…  /      panel API + panel (sessions)  │
                 │ /healthz /readyz /v1/health                  │
                 └──────────────────────────────────────────────┘
                     │ OIDC sign-in            │ traces (optional)
                     ▼                         ▼
                 Authentik / Keycloak …    OpenTelemetry collector
```

- **Public API.** Your backend uses it with an application key: check gates, record decisions, read customers, issue client tokens. A separate import key can only import past decisions.
- **Client API.** Browsers and mobile apps use it with a short-lived client token that acts for exactly one customer.
- **Panel.** People use it to write documents, build gates, look up customers and evidence, and manage the team. It uses cookie sessions with CSRF protection, and per-workspace roles.

## Modules

| Package | What it does |
|---|---|
| `cmd/openconsentry` | The binary: `serve`, `migrate`, `user`, `verify`, `healthcheck`, `version` |
| `internal/config` | Reads the environment (and `*_FILE` secrets) and validates everything at start |
| `internal/db` | Connection pool and the embedded, forward-only SQL migrations |
| `internal/store` | All SQL: workspaces, documents, gates, customers, the evidence chain, audit log |
| `internal/consent` | The rules: gate evaluation, recording, withdrawal, erasure, export, import |
| `internal/api` | The public and client HTTP API, key and token checks, CORS |
| `internal/panel` | The panel's HTTP API, sessions, roles, OIDC sign-in; serves the panel files |
| `internal/auth` | Password hashing, tokens, OIDC client |
| `internal/htmlsafe` | Cleans document HTML when it is saved |
| `internal/httpx` | JSON helpers, errors, client IP behind proxies, security headers |
| `internal/obs` | JSON logs and optional OpenTelemetry tracing |
| `web/` | The panel (React), embedded into the binary at build time |
| `sdk/` | Node.js, React, React Native and Go clients |

The rules live in one place: `internal/consent`. Both APIs and the panel call it, so a gate answers the same way however it is asked.

## Data at a glance

```
workspace ─┬─ documents ── versions ── contents (one per language, frozen when published)
           ├─ gates ── gate_documents (required / optional)
           ├─ api_keys (app | import)
           ├─ members ── users
           └─ per mode (live | test):
                customers ── customer_documents   (current state, derived)
                consent_events  ── event_personal (erasable raw values)
                chain_heads     (head of the evidence chain)
```

- **Documents and gates** belong to the workspace and are shared by both modes.
- **Customers and evidence** are kept per mode, so test data never mixes with live.
- **`customer_documents`** holds each customer's current decision per document. It is derived from the events; the events are the source of truth.

## Where to read next

- [Documents and versions](./documents): drafts, publishing, effective dates, languages.
- [Gates and decisions](./gates): how a gate answers, and how a decision is recorded.
- [Evidence and the chain](./evidence): what is stored, how it is chained and verified, and what an export contains.
- [Personal data](./privacy): erasure, retention, and what stays.
- [Access and security](./access): panel accounts, roles, single sign-on, keys and tokens.
