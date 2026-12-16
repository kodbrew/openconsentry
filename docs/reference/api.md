# OpenConsentry API

Version 1. Every path starts with `/v1`. Bodies are JSON. Unknown fields are rejected.

## Authentication

| Caller | Header | Scope |
|---|---|---|
| Your server | `Authorization: Bearer oc_live_…` or `oc_test_…` (an application key) | One workspace and one mode (live or test), chosen by the key |
| A one-off migration | An import key (`oc_live_…`/`oc_test_…` created with use "Import") | Only `POST /v1/import/events`. Application keys cannot import, and import keys can do nothing else. |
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
| 409 | `version_mismatch` (the shown version is no longer in effect), `idempotency_mismatch`, `gate_misconfigured`, `document_unpublished`, `document_archived`, `nothing_to_withdraw`, `import_conflict`, `import_in_progress`, `import_erased` |
| 5xx | server error |

**Fail closed.** Treat any error, timeout or answer other than `allow` as "not allowed". The SDKs provide `isAllowed(res)` / `res.Allowed(err)` for this.

**Timeouts and retries.** Use a short timeout (the SDKs use 5 s per attempt). Retry once after a dropped connection, a timeout or a 502/503/504, then give up and keep the gate closed. Never retry a 4xx. Writes carry an idempotency key, so the retry cannot record twice.

## Health

`GET /v1/health` needs no key. It answers 200 `{"status":"ok"}` when the service can serve checks and 503 `{"status":"unavailable"}` when it cannot reach its database. Use it in your application's readiness checks or dashboards.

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
                 "effective_at": "…", "published_at": "…", "backdated": false,
                 "language": "tr", "title": "…", "body_html": "<p>…</p>", "sha256": "…" } ],
  "optional_pending": [],
  "documents": [ … every document of the gate with its status, without body_html … ],
  "checked_at": "…"
}
```

- `decision` is `allow` only when every required document's version in effect is accepted.
- `status` is one of `missing`, `outdated`, `accepted`, `declined` or `withdrawn`.
- `effective_at` is when the version took effect, as its publisher stated it; `published_at` is when it was published, by the server clock, which nobody can set. `backdated` is `true` when `effective_at` is more than a minute before `published_at`: the text of an earlier system, published so that [imported decisions](#importing-past-decisions) point at the text in force when they were made. Every response that describes a version (documents, gate checks, exports) carries all three. All times in responses are RFC 3339 in UTC (`Z`), whatever the server's time zone.
- `optional_pending` lists optional documents the customer has not answered for this version. They never block.
- A gate with no documents, or whose required document has no version in effect, returns 409 `gate_misconfigured`. It never returns allow.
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
- `gate` is optional. When given, the gate must exist (404 otherwise) and every document must belong to it (400 `invalid_request` otherwise).
- `user_agent` is kept to its first 512 characters and `ip` to 64; bytes that are not valid UTF-8 are replaced.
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
- `import_system`, `import_ref`, `import_id`: imported events only. `import_ref` is the HMAC of the system and the source id that the chain holds; `import_id` is the source id itself and is empty once the customer is erased
- `ip`, `user_agent`, `metadata`
- `occurred_at`, `recorded_at`
- `prev_hash`, `hash`, `canonical`
- `subject_hash`, `ip_hash`, `ua_hash`, `metadata_hash`
- `network_erased_at`, `personal_erased_at`

`hash` is the SHA-256 of `canonical`, the event's fixed-order JSON, which includes `prev_hash`. Each workspace and mode has one chain. `document_name` and `gate_name` are display names read at query time; they are not evidence.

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

## Importing past decisions

`POST /v1/import/events` (import key only) brings in decisions recorded by a system you used before:

```json
{
  "system": "legacy-crm",
  "events": [
    { "id": "48213", "customer": "user-42", "document": "terms", "version": 1, "action": "accepted",
      "occurred_at": "2024-03-01T09:30:00Z", "language": "tr", "gate": "signup",
      "ip": "203.0.113.9", "user_agent": "…", "metadata": { "channel": "web" } }
  ]
}
```

Before importing, publish the texts the old system showed as versions of each document, each with the date from which the old system showed it as its effective date (see [when a past date is allowed](../guide/import#past-effective-dates)). An event names the version whose text the customer saw. Each field:
- **`system`**: a key such as `legacy-crm`. With each event's `id` it identifies a decision.
- **`id`**: the decision's id in that system: 1 to 200 printable characters, no spaces. Prefer an opaque id such as a row number. It is kept outside the evidence chain, which holds only an HMAC of it, and it is deleted when the customer is erased.
- **`version`**: the version number, which must be published.
- **`action`**: `accepted`, `declined` or `withdrawn`.
- **`occurred_at`**: when it happened. It may not be in the future, not before the named version took effect, and not at or after the next version of the document took effect (then the customer saw that version): 400 with the event's `index`.
- **`language`**, **`gate`**, **`ip`**, **`user_agent`** and **`metadata`** are optional. Text must be valid UTF-8 without NUL characters. `user_agent` is kept to 512 characters and `ip` to 64.

How imports behave:
- **Kept as imported.** Each event is stored with `source: "import"`, `import_system` and `import_ref`, keeps `occurred_at`, and gets `recorded_at` = now. Export and the panel show it as imported from that system. The caller cannot choose the source, and the native endpoints cannot set past times.
- **Chain order.** Events enter the evidence chain at import time, in request order, and are hashed like any other event, including the import fields.
- **Never overrides decisions made here.** An imported decision becomes a customer's current state only when no decision about that document was recorded in OpenConsentry. Among imported decisions, the newest in time wins. Once the customer decides in OpenConsentry, that decision stands, so an import key can never re-open a gate the customer closed. Imported events are still kept as evidence.
- **Idempotent.** Re-sending an event with the same `system` and `id` returns it as `existing` and stores nothing. The same id with different content is refused with 409 `import_conflict`.
- **Erased stays erased.** When a customer is erased, the source ids of their imported decisions are deleted and each leaves a tombstone (a keyed fingerprint that contains nothing about the customer; see [configuration](configuration#erasure-and-import)). Re-sending such a decision is refused with 409 `import_erased` and the event's `index`, so a re-run import can't bring an erased person back.
- **All or nothing.** A request carries up to 1000 events and at most 4 MB. If any event is invalid, nothing from it is stored, and the error's `details.index` names the bad event.

The response is 201 when something was imported and 200 when everything already existed:

```json
{ "imported": 1, "existing": 0, "events": [ { "id": "48213", "status": "imported", "event_id": "…", "seq": 812 } ] }
```

Send batches oldest first and revoke the import key when you are done. Each batch is written to the workspace's audit log.

## SDKs

| Package | Path | For |
|---|---|---|
| `@openconsentry/node` | `sdk/js/node` | Server-side JS and TS |
| `@openconsentry/react` | `sdk/js/react` | Browser client and `<ConsentGate>` |
| `github.com/kodbrew/openconsentry/sdk/go` | `sdk/go` | Go servers |
| `com.kodbrew:openconsentry` | `sdk/kotlin` | Kotlin and Java servers, Android apps |
| `com.kodbrew:openconsentry-android` | `sdk/kotlin/android` | Jetpack Compose `ConsentGate` |

`<ConsentGate client gate="signup">…</ConsentGate>` renders its children only after an `allow`.

- Each document's accept box unlocks once its text is scrolled to the end.
- Optional documents (for example marketing consent) are unticked boxes that never block. An unticked box is recorded as a decline, and a declined version is not offered again.
- Optional documents appear only while a required one is pending. Pass `offerOptional` to also show them when the gate already allows; Continue stays enabled.
- Errors keep the gate closed and offer a retry.

`examples/signup` is a full app (a backend that issues tokens, plus a React page) with a Playwright test of the flow.
