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

Non-goals for 1.0: cookie banners and tag management, e-signatures, billing.

## 2. Concepts

| Concept | Meaning |
| --- | --- |
| Workspace | Isolation boundary: documents, gates, customers, keys, members. |
| Mode | `live` or `test`. Chosen by the API key. Customers and evidence are separated per mode; documents and gates are shared. |
| Document | A stable legal text with a key (`terms`, `privacy`) and a free-text kind label. Has versions. |
| Version | Numbered (1, 2, 3, …). A document has at most one draft. Publishing freezes the HTML of every language and its SHA-256. `effective_at` may be in the future, and in the past only until the first decision about the document is recorded (for texts an earlier system showed). The *current* version is the latest published version whose `effective_at` has passed. |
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
- A gate without documents, or a required document without a current version,
  makes the gate fail closed (`gate_misconfigured`), and the panel warns about it.
- Acceptance is per document, not per gate: accepting version 3 of the terms at
  signup also satisfies the terms at checkout.

### Recording

The client echoes `document`, `version` and `sha256` of what it displayed. The
server re-checks in the same transaction, after locking the document, that this
version is still current and the hash matches; otherwise `409
version_mismatch` and nothing is written. An `idempotency_key` (scoped to the
customer) makes retries return the original receipt, also from another network;
reusing a key with a different payload is `409`.

The latest decision per customer and document is the latest in chain order
(`seq`), never the latest wall-clock time, so replicas with skewed clocks cannot
hide a withdrawal.

## 3. Components

```
cmd/openconsentry        single binary: serve, migrate, user, token, version, and
                         the management API commands (api, ws, doc, draft, …)
internal/config          environment configuration
internal/db              pgx pool, embedded SQL migrations
internal/store           data access, transactions, hash chain
internal/consent         gate evaluation and recording rules
internal/auth            panel sessions, password hashing, OIDC, roles
internal/api             public REST API (/v1), API key + client tokens, CORS
internal/panel           panel REST API (/api, /api/v1) and embedded SPA
internal/mgmtclient      HTTP client of /api/v1 for the command line
internal/mgmtcli         the command line's management API commands
api/openapi              OpenAPI 3.1 document of /api/v1 (embedded)
internal/obs             slog JSON logging, optional OpenTelemetry
web/                     panel SPA (React, Vite, TanStack Router + Query, Tailwind)
sdk/js                   @openconsentry/node (server), @openconsentry/react,
                         @openconsentry/react-native
sdk/go                   Go client
sdk/kotlin               Kotlin/JVM client (servers and Android apps)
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
workspace, mode, customer and the API key that minted it; revoking the key
revokes its tokens). The browser SDK uses it for
`POST /v1/client/gates/{key}/check`, `POST /v1/client/consents` and
`POST /v1/client/consents/withdraw`. CORS allows only the workspace's configured
origins. IP and User-Agent come from the request itself. Proxy headers are
honoured only from `OC_TRUSTED_PROXIES`; `OC_CLIENT_IP_HEADER` picks
`x-forwarded-for` (right-most untrusted hop), `cf-connecting-ip`, `x-real-ip` or
`true-client-ip`.

### 4.3 Panel and management API (`/api`, `/api/v1`)

Sign-in and account routes stay at `/api/auth/*` and `/api/me*`. The
management routes are under `/api/v1`: instance routes at `/api/v1/workspaces`
and `/api/v1/users`, workspace routes at `/api/v1/workspaces/{ws}/…`. One
table in `internal/panel/routes.go` registers them with their minimum role.
The old paths, `/api/admin/…` and `/api/w/{ws}/…`, still answer from the same
handlers until the next minor version, so panel tabs opened before an update
keep working; new code uses `/api/v1`.

Two authenticators share that table. A request with an `Authorization`
header takes the token path only: it must carry a management token
(`oc_mgmt_…`), the route's scope is checked and cookies are never read. Every
other request takes the cookie path: cookie session, `SameSite=Lax`, CSRF
token header on unsafe methods, exact Origin check. Neither path sends CORS
headers. Routes for members, users, customers, events and token creation are
cookie-only. See [Management API](./management-api). Roles per workspace:

| Role | Can |
| --- | --- |
| viewer | read documents, gates, customers, evidence |
| editor | + create documents, edit drafts |
| publisher | + publish versions, edit gates, run a full chain verification |
| admin | + API keys, members, workspace settings, customer erasure |

An instance **superadmin** manages workspaces and users. Every change in the
panel is written to an audit log.

### 4.4 Authentication

`OC_AUTH_LOCAL=true` enables email + password (argon2id, concurrent hashing
capped). Sign-in attempts are limited per client IP (IPv6 per /64) and per
account; unknown emails are limited exactly like real ones, so a `429` reveals
nothing.

OIDC is enabled when `OC_OIDC_ISSUER` is set (authorization code + PKCE, state,
nonce). A returning identity is matched by issuer and subject. A new identity
with a verified email claims an existing account only if nobody has used that
account yet (an invitation, or an account created for single sign-on);
accounts that already have a password or a sign-in are linked only with
`OC_OIDC_LINK_EXISTING=true`. Linking removes the password. With
`OC_OIDC_AUTO_CREATE=true` unknown identities get an account without
workspaces. `OC_OIDC_ADMIN_GROUP`, when set, is authoritative for superadmin.
The first superadmin is created on the panel's first-run setup screen: only
while the users table is empty, within 15 minutes of the process start, over
https or at an IP-literal or `localhost` host (against DNS rebinding), and
under an advisory lock so that exactly one is created.

Password links are one-time, valid for 7 days, and carry the token in the URL
fragment so it never reaches access logs or traces. Setting or clearing a
password, linking SSO, disabling the account or granting superadmin revokes all
of its outstanding links (a promoted pending account gets a fresh one); a new
workspace membership revokes the links workspace admins issued. Every
such change also bumps the account's auth epoch; a session is valid only for
the epoch it was created in, and a sign-in whose credentials were checked
before a change gets no session. Decisions about an account's sign-in or rights
are taken under a row lock on the account. A workspace admin can issue links
only for pending accounts that their workspace invited. Links that
a workspace admin hands out work only while the account is still pending and
confined to that workspace; an account whose password came from such a link
gets a fresh link from an instance admin before it becomes superadmin or joins
another workspace.

Rights are checked twice. The middleware reads the session, the user and the
workspace role in epoch-consistent statements, after the whole request body has
arrived, so a client cannot pass the check and then hold the request open.
Every write transaction then share-locks the caller's user row (same epoch, not
disabled) and membership row and checks the route's required role again; a
removal, demotion or account change either waits for that transaction or is
seen by it. Two such changes that lock each other's rows in opposite order
make PostgreSQL abort one of them, which the panel reports as 409
`concurrent_change`.

Known limits, accepted:

- A workspace admin can create member accounts. Removing that admin does not
  remove or reset those accounts; review the member list when an admin leaves.
- API secret keys are shown once, to the admin who creates them, and keep
  working after that admin leaves. The remove-member dialog lists the keys the
  person created, with a revoke button, so the remaining admins can rotate them.
- The per-account sign-in limit (10 per 10 minutes) also blocks the right
  password, so anyone who knows an email can keep that account's password
  sign-in blocked. Single sign-on is unaffected. Pushing more than 100,000
  unknown emails through the limiter in one window could tell real accounts
  from unknown ones; that needs thousands of source networks.

## 5. Evidence integrity

- `consent_events` is insert-only: a trigger rejects UPDATE, DELETE and
  TRUNCATE. Published versions and their contents are frozen by trigger too.
  Triggers stop the application, not a database owner: production deployments
  run migrations with an owner role and the service with a separate role that
  has UPDATE, DELETE and TRUNCATE on evidence tables revoked (see
  `docs/reference/deployment.md`).
- Each event has `seq` and `hash = SHA-256(canonical(event))` per workspace and
  mode, where the canonical form is fixed-order JSON that includes `prev_hash`
  (see [Evidence](../system/evidence)). `chain_heads` is locked during the insert so the chain is
  linear.
- `openconsentry verify` and the panel recompute the chain and replay it into
  the current state, which must equal `customer_documents`. An export checks
  only its customer's events and the chain head, and includes
  events, the exact HTML of each referenced version, their hashes and the chain
  positions so a third party can recompute them.
- Every hour the service logs each chain's head (`event=chain.anchor`). Kept in
  a separate log store, these anchors expose a chain that someone with database
  write access rewrote and re-hashed.
- A hash proves the text matched; it does not by itself prove identity. IP and
  User-Agent are stored as observed and labelled with their source.

### Personal data and erasure

The chain itself holds no personal data. The customer id, IP, User-Agent and
metadata appear in events only as HMACs: the customer id and metadata keyed with
a per-customer salt, IP and User-Agent with a random key per event. Raw values
live in `event_personal`. Idempotency keys and request fingerprints of
decisions are HMACs with the customer salt as well; those of render requests
are plain SHA-256 and live only as long as the render (see
[Personal data](../system/privacy.md)).

- **Erasure** deletes the salt, the customer's raw values and profile, and
  renames the customer `erased:<uuid>`. The chain still verifies; the remaining
  decisions can no longer be linked to a person. The same person returning is a
  new customer.
- **Network retention** (`network_retention_days` per workspace) deletes raw IP,
  User-Agent and their per-event keys after the period, so the hashes can no
  longer be checked or brute-forced.

## 6. Operations

- Configuration through environment variables; secrets can be read from files
  (`*_FILE`).
- Logs: one JSON object per line on stdout (`ts`, `level`, `msg`, `trace_id`,
  `span_id`, `event`, `err`). Never IPs, emails, customer IDs, tokens or bodies.
- Tracing: OpenTelemetry OTLP when `OTEL_EXPORTER_OTLP_ENDPOINT` is set;
  `traceparent` is continued. Server spans carry only method, route pattern and
  status: no raw path, query, client address or User-Agent. Database spans carry
  SQL text without parameters.
- Migrations: embedded, forward-only, run by `openconsentry migrate` under an
  advisory lock.
- Health: `/healthz` (process), `/readyz` (database; 503 while draining) and
  `/v1/health` (for SDK clients, no key).
- Shutdown: on SIGTERM `/readyz` turns 503 for `OC_SHUTDOWN_DELAY` (5 s) so the
  proxy stops sending traffic, then in-flight requests get up to 20 s.

## 7. Importing existing evidence

`POST /v1/import/events` takes only **import keys** (`purpose=import`). It
accepts past decisions with their original time, the source system and the id
there; they are stored with `source=import` and chained like any other event.
Re-running an import is safe (idempotent per system and id), a batch is all or
nothing, times may not be in the future, and an import never replaces a
decision recorded live in OpenConsentry. See [Moving from another
system](../guide/import).

## 8. Licensing

Server: AGPL-3.0. SDKs and examples: Apache-2.0. Contributors agree to the
Kodbrew Contributor License Agreement (CLA); see
[Contributing](../development/contributing).
