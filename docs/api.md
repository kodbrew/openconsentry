# OpenConsentry API

Version 1. Every path starts with `/v1`. Bodies are JSON. Unknown fields are rejected.

## Authentication

| Caller | Header | Scope |
|---|---|---|
| Your server | `Authorization: Bearer oc_live_…` or `oc_test_…` | One workspace and one mode (live or test), chosen by the key |
| A browser or mobile app | `Authorization: Bearer oc_ct_…` (client token) | One customer of that workspace and mode, for 15 minutes by default (`OC_CLIENT_TOKEN_TTL`), from allowed origins only |

Secret keys are created in the panel (Developers) and shown once. Client tokens come from `POST /v1/client-tokens`. Revoking a key also kills the client tokens it issued.

Live and test data are fully separate: customers, decisions and the evidence chain. Documents and gates are shared.

## Errors

```json
{ "error": { "code": "not_found", "message": "gate not found", "details": {} } }
```

| Status | Typical codes |
|---|---|
| 400 | `invalid_request` |
| 401 | `unauthorized` |
| 403 | `forbidden` (origin not allowed, wrong token type) |
| 404 | `not_found` |
| 409 | `version_mismatch` (the shown version is no longer in effect), `idempotency_mismatch`, `gate_misconfigured`, `document_unpublished`, `document_archived`, `nothing_to_withdraw` |
| 5xx | server error |

**Fail closed.** Treat any error, timeout or answer other than `allow` as "not allowed". The SDKs provide `isAllowed(res)` / `res.Allowed(err)` for this.

## Gates

`POST /v1/gates/{key}/check` with body `{ "customer": "user-42", "language": "tr" }` (server key).

`POST /v1/client/gates/{key}/check` with body `{ "language": "tr" }` (client token; the customer comes from the token).

The response:

```json
{
  "decision": "consent_required",
  "gate": "signup",
  "customer": "user-42",
  "mode": "live",
  "language": "tr",
  "pending": [ { "document": "terms", "document_id": "…", "name": "Kullanım Koşulları", "kind": "terms", "required": true,
                 "status": "outdated", "version_id": "…", "version": 2, "accepted_version": 1,
                 "effective_at": "…", "language": "tr", "title": "…", "body_html": "<p>…</p>", "sha256": "…" } ],
  "optional_pending": [],
  "documents": [ … every document of the gate with its status, without body_html … ],
  "checked_at": "…"
}
```

- `decision` is `allow` only when every required document's version in effect is accepted.
- `status` is one of `missing`, `outdated`, `accepted`, `declined` or `withdrawn`.
- `optional_pending` lists optional documents the customer has not answered for this version. They never block.
- A gate whose required document has no version in effect returns 409 `gate_misconfigured`. It never returns allow.
- `body_html` is sanitized when it is saved.

`GET /v1/gates` lists the gates and their documents.

## Recording decisions

`POST /v1/consents` (server key) records decisions:

```json
{
  "customer": "user-42",
  "gate": "signup",
  "language": "tr",
  "decisions": [ { "document": "terms", "version_id": "…", "sha256": "…", "action": "accept" } ],
  "idempotency_key": "9f1c…",
  "ip": "203.0.113.9",
  "user_agent": "Mozilla/5.0 …",
  "metadata": { "screen": "signup" }
}
```

`POST /v1/client/consents` takes the same body without `customer`, `ip` and `user_agent`. The server takes those from the token and the request.

- `version_id` and `sha256` must be the values the customer was shown. If either no longer matches, the server answers 409 `version_mismatch`.
- `action` is `accept` or `decline`.
- `idempotency_key` is required, at most 200 characters, and scoped to the customer:
  - the same key with the same body returns the first receipt with `"replayed": true`;
  - the same key with a different body returns 409 `idempotency_mismatch`.
- The response is 201 (or 200 for a replay): `{ "events": [Event], "replayed": false, "gate": GateResult }`. `gate` is present when a gate was given.

`POST /v1/consents/withdraw` with body `{ "customer", "document", "idempotency_key", … }` withdraws the customer's acceptance of the version they last accepted. The client-token route is `/v1/client/consents/withdraw`.

### Event

Each event has:
- `id`, `seq`, `mode`, `customer`
- `document`, `document_name`, `version_id`, `version`, `language`, `sha256`
- `action`: `accepted`, `declined` or `withdrawn`
- `gate`, `gate_name`, `source` (`api`, `client` or `import`)
- `ip`, `user_agent`, `metadata`
- `occurred_at`, `recorded_at`
- `prev_hash`, `hash`, `canonical`
- `subject_hash`, `ip_hash`, `ua_hash`, `metadata_hash`
- `network_erased_at`, `personal_erased_at`

`hash` is SHA-256 over `prev_hash` and `canonical`. Each workspace and mode has one chain. `document_name` and `gate_name` are display names read at query time; they are not evidence.

## Customers

| Request | Answer |
|---|---|
| `GET /v1/customers/{id}` | `{ "customer": Customer, "documents": [DocumentState] }`: which version of each document they accepted |
| `PUT /v1/customers/{id}` | Body `{ "display_name"?, "email"? }`. Creates the customer if needed and sets panel display data |
| `DELETE /v1/customers/{id}` | Erases personal data. Decisions stay in the chain but cannot be linked to the person again. Irreversible |
| `GET /v1/customers/{id}/events` | All their decisions, oldest first |
| `GET /v1/customers/{id}/export` | Evidence bundle with chain verification, for an audit or a data-subject request |
| `GET /v1/client/status` | Same as `GET /v1/customers/{id}`, for the token's customer |

`DocumentState` has:
- `document_id`, `document_key`, `document_name`
- `action`: `accepted`, `declined`, `withdrawn`, or `""` when never decided
- `version_id`, `version_number`, `current_version`
- `is_current`: true when they accepted the version in effect
- `decided_at`

`{id}` is your own user id: 1–200 characters, no surrounding spaces, no control characters, and not starting with `erased:` (reserved for erased customers). URL-encode it in the path.

## Documents

| Request | Answer |
|---|---|
| `GET /v1/documents?language=tr` | Documents in effect, without text |
| `GET /v1/documents/{key}?language=tr` | The version in effect, with `body_html` |
| `GET /v1/documents/{key}/versions/{n}?language=tr` | A specific published version |

The text comes in the requested language when the version has it, otherwise in the workspace default.

## Client tokens

`POST /v1/client-tokens` with body `{ "customer": "user-42" }` returns `{ "token": "oc_ct_…", "expires_at", "customer", "mode" }`.

- Issue one from your backend for the signed-in user.
- The token works only from origins listed in the workspace settings (CORS).
- The browser SDK asks your backend for a new token when one expires.

## SDKs

| Package | Path | For |
|---|---|---|
| `@openconsentry/node` | `sdk/js/node` | Server-side JS and TS |
| `@openconsentry/react` | `sdk/js/react` | Browser client and `<ConsentGate>` |
| `github.com/kodbrew/openconsentry/sdk/go` | `sdk/go` | Go servers |

`<ConsentGate client gate="signup">…</ConsentGate>` renders its children only after an `allow`.

- Each document's accept box unlocks once its text is scrolled to the end.
- Optional documents are recorded as accept or decline.
- Errors keep the gate closed and offer a retry.

`examples/signup` is a full app (a backend that issues tokens, plus a React page) with a Playwright test of the flow.
