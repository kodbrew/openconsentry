# OpenConsentry architecture

OpenConsentry is a self-hosted service that manages legal documents (terms of
service, privacy notices, marketing permissions, …) for many applications, shows
them to end users at the moments an application chooses, and keeps tamper-evident
evidence of what each user accepted.

## 1. Goals

- **Workspaces.** One installation hosts many workspaces. A workspace is usually
  one application. Documents, gates, customers, API keys and evidence never
  cross workspace boundaries.
- **The server decides.** An application never decides on its own whether a user
  may continue. It asks OpenConsentry at a *gate* ("signup", "checkout") and
  continues only on an explicit `allow`. Timeouts, errors and unknown answers are
  not permission.
- **Immutable versions.** A published version never changes. A correction is a
  new version. Every new effective version of a required document requires a new
  acceptance.
- **Evidence.** Each decision records the workspace, mode, customer, document,
  exact version, SHA-256 of the exact HTML shown, decision, time, IP and
  User-Agent. Evidence rows are append-only at the database level and linked in
  a per-workspace hash chain. An export contains everything needed to verify it.
- **Visibility.** For any customer the workspace can see which version of every
  document they accepted, declined or withdrew, and whether it is the latest.
- **Self-hostable and open.** One binary plus PostgreSQL. Built-in users and
  roles, or any OIDC provider (Authentik, Keycloak, Google, …). No dependency on
  a particular company's infrastructure.

Non-goals for 1.0: cookie banners and tag management, per-transaction document
templates, e-signatures, billing.

## 2. Concepts

| Concept | Meaning |
| --- | --- |
| Workspace | Isolation boundary: documents, gates, customers, keys, members. |
| Mode | `live` or `test`. Chosen by the API key. Customers and evidence are separated per mode; documents and gates are shared. |
| Document | A stable legal text with a key (`terms`, `privacy`) and a free-text kind label. Has versions. |
| Version | Numbered (1, 2, 3, …). A document has at most one draft. Publishing freezes the HTML of every language and its SHA-256. `effective_at` may be in the future. The *current* version is the latest published version whose `effective_at` has passed. |
| Gate | A named point in the application (`signup`, `checkout`). Lists documents, each `required` or `optional`. |
| Customer | An end user of the application, identified by the application's own stable `external_id` within a workspace and mode. Optional display fields (name, email) help search in the panel. |
| Consent event | `accepted`, `declined` or `withdrawn` for one document version. Append-only. |
| Member | A panel user with a role in a workspace. |

### Decision rule

For a gate, customer and language:

- A **required** document is *satisfied* only when the customer's latest event
  for that document is `accepted` **and** its version is the current version.
  Otherwise it is *pending* (`missing`, `outdated`, `declined`, `withdrawn`).
- `allow` iff every required document is satisfied. Otherwise
  `consent_required` with the pending documents (full current content).
- Optional documents never block. Those with no decision on the current version
  are returned as `optional_pending` so the SDK can offer them once.
- A required document without a current version makes the gate fail closed
  (`gate_misconfigured`), and the panel warns about it.
- Acceptance is per document, not per gate: accepting version 3 of the terms at
  signup also satisfies the terms at checkout.

### Recording

The client echoes `document`, `version` and `sha256` of what it displayed. The
server re-checks in the same transaction, after locking the document, that this
version is still current and the hash matches; otherwise `409
version_mismatch` and nothing is written. An `idempotency_key` makes retries
return the original receipt; reusing a key with a different payload is `409`.

## 3. Components

```
cmd/openconsentry        single binary: serve, migrate, user, version
internal/config          environment configuration
internal/db              pgx pool, embedded SQL migrations
internal/store           data access, transactions, hash chain
internal/consent         gate evaluation and recording rules
internal/auth            panel sessions, password hashing, OIDC, roles
internal/api             public REST API (/v1), API key + client tokens, CORS
internal/panel           panel REST API (/api) and embedded SPA
internal/obs             slog JSON logging, optional OpenTelemetry
web/                     panel SPA (React, Vite, TanStack Router + Query, Tailwind)
sdk/js                   @openconsentry/node (server) and @openconsentry/react
sdk/go                   Go client
examples/                demo application
```

## 4. Interfaces

### 4.1 Public API (`/v1`, server to server)

`Authorization: Bearer oc_live_…` / `oc_test_…`. The key selects workspace and mode.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/v1/documents` | Published documents with their current version |
| GET | `/v1/documents/{key}?language=` | Current version content |
| GET | `/v1/documents/{key}/versions/{n}?language=` | A specific published version |
| POST | `/v1/gates/{key}/check` | `{customer, language}` → decision |
| POST | `/v1/consents` | Record decisions |
| POST | `/v1/consents/withdraw` | Withdraw a document |
| GET | `/v1/customers/{external_id}` | Customer status per document |
| GET | `/v1/customers/{external_id}/events` | Evidence history |
| GET | `/v1/customers/{external_id}/export` | Verifiable evidence export |
| PUT | `/v1/customers/{external_id}` | Upsert display fields |
| POST | `/v1/client-tokens` | Short-lived browser token for one customer |

Server-side calls may pass the end user's `ip` and `user_agent` as observed by
the application backend.

### 4.2 Browser API (`/v1/client`)

The application backend mints a client token (`oc_ct_…`, 15 minutes, bound to
workspace, mode and customer). The browser SDK uses it for
`POST /v1/client/gates/{key}/check`, `POST /v1/client/consents` and
`POST /v1/client/consents/withdraw`. CORS allows only the workspace's configured
origins. IP and User-Agent come from the request itself (trusted proxy aware).

### 4.3 Panel API (`/api`)

Cookie session, `SameSite=Lax`, CSRF token header on unsafe methods, exact
Origin check. Roles per workspace:

| Role | Can |
| --- | --- |
| viewer | read documents, gates, customers, evidence |
| editor | + create documents, edit drafts |
| publisher | + publish versions, edit gates |
| admin | + API keys, members, workspace settings |

An instance **superadmin** manages workspaces and users. Every change in the
panel is written to an audit log.

### 4.4 Authentication

`OC_AUTH_LOCAL=true` enables email + password (argon2id). OIDC is enabled when
`OC_OIDC_ISSUER` is set (authorization code + PKCE, state, nonce). OIDC users
are matched by verified email to invited members or created on first login;
`OC_OIDC_ADMIN_GROUP` grants superadmin from the groups claim. The first
superadmin is created with `openconsentry user create --superadmin`.

## 5. Evidence integrity

- `consent_events` is insert-only: a trigger rejects UPDATE and DELETE and the
  runtime role has those privileges revoked. Published versions and their
  contents are frozen by trigger too.
- Each event has `seq` and `hash = SHA-256(prev_hash || canonical(event))` per
  workspace and mode. `chain_heads` is locked during the insert so the chain is
  linear.
- `openconsentry verify` and the panel recompute the chain. An export includes
  events, the exact HTML of each referenced version, their hashes and the chain
  positions so a third party can recompute them.
- A hash proves the text matched; it does not by itself prove identity. IP and
  User-Agent are stored as observed and labelled with their source.

## 6. Operations

- Configuration through environment variables; secrets can be read from files
  (`*_FILE`).
- Logs: one JSON object per line on stdout (`ts`, `level`, `msg`, `trace_id`,
  `span_id`, `event`, `err`). Never IPs, emails, customer IDs, tokens or bodies.
- Tracing: OpenTelemetry OTLP when `OTEL_EXPORTER_OTLP_ENDPOINT` is set;
  `traceparent` is continued.
- Migrations: embedded, forward-only, run by `openconsentry migrate` under an
  advisory lock.
- Health: `/healthz` (process) and `/readyz` (database).

## 7. Importing existing evidence

`POST /v1/import/events` (admin key scope) accepts historical decisions with
their original timestamps and the exact text; they are stored with
`source=import` and chained like any other event so existing consent tables can
be moved in.

## 8. Licensing

Server: AGPL-3.0. SDKs and examples: Apache-2.0. Contributions under the
Developer Certificate of Origin (DCO).
