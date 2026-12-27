# OpenConsentry API

Version 1. Every path starts with `/v1`. Bodies are JSON. Unknown fields are rejected.

## Authentication

| Caller | Header | Scope |
|---|---|---|
| Your server | `Authorization: Bearer oc_live_…` or `oc_test_…` (an application key) | One workspace and one mode (live or test), chosen by the key |
| A server that needs only part of the API | A [limited key](#limited-keys), also `oc_live_…` or `oc_test_…` | As an application key, but only the requests its scopes open |
| A one-off migration | An import key (`oc_live_…`/`oc_test_…` created with use "Import") | Only `POST /v1/import/events`. Application keys cannot import, and import keys can do nothing else. |
| A browser or mobile app | `Authorization: Bearer oc_ct_…` (client token) | One customer of that workspace and mode, for 15 minutes by default (`OC_CLIENT_TOKEN_TTL`), from allowed origins only |

Management tokens (`oc_mgmt_…`) are refused here with 401; they work only on the [management API](./management-api).

Secret keys are created in the panel (Developers) and shown once. Client tokens come from `POST /v1/client-tokens`. Revoking a key also kills the client tokens it issued.

Live and test data are fully separate: customers, decisions and the evidence chain. Documents and gates are shared.

### Limited keys

A limited key can do only what its scopes list. Use one where a leaked key would hurt most, such as a server that faces the internet, and give each part of your system its own.

| Scope | Opens |
|---|---|
| `documents:list` | `GET /v1/documents` |
| `documents:render` | `POST /v1/documents/{key}/render` |
| `consents:write` | `POST /v1/consents`, without `gate`: a receipt for a gate would tell the customer's standing on all of its documents. Withdrawals are not included, but a `decline` of a document accepted before ends that acceptance |
| `evidence:read` | `GET /v1/evidence`, `GET /v1/evidence/{event_id}`, `GET /v1/customers/{id}/events`. The events hold the IP address and user agent of each decision; the customer's display name and email are left out for a limited key |
| `evidence:extend` | `POST /v1/evidence/extend` |
| `customers:erase` | `DELETE /v1/customers/{id}` |

- `GET /v1/workspace` is open to every limited key. Everything else is closed, including client tokens and routes added in later versions.
- A refusal is 403 `insufficient_scope`; `details.required` names the missing scope, and is left out when no scope opens the route. An unknown or revoked key is 401, as always.
- The scopes are chosen when the key is created and never change. To change them, create a new key, move your server to it, and revoke the old one.
- Like every key, a limited key belongs to one workspace and one mode. `customers:erase` erases only customers of that workspace and mode; an id from anywhere else is answered like one that does not exist.
- A limited key's replay of `POST /v1/consents` returns the events with `ip` and `user_agent` empty: another key may have recorded them. Replays are shared by all keys of the workspace and mode, so use idempotency keys nobody can guess, such as a random window id.
- A limited key still speaks for your server: one with `consents:write` can record a decision for any customer id of its workspace, and one with `evidence:read` reads any customer's evidence. Keep it as secret as a full key.

Create one in the panel (**Developers → New key → Limited**), with the [management API](./management-api), or with `openconsentry key create --scopes`.

## Errors

```json
{ "error": { "code": "not_found", "message": "gate not found", "details": {} } }
```

| Status | Typical codes |
|---|---|
| 400 | `invalid_request`; for [placeholders](#rendering-placeholders): `render_required`, `placeholder_missing`, `placeholder_unknown`, `placeholder_invalid`, `render_too_large` |
| 401 | `unauthorized` |
| 403 | `forbidden` (origin not allowed, wrong token type), `insufficient_scope` (a [limited key](#limited-keys) on a request it may not make), `values_server_only` |
| 404 | `not_found`, `render_not_found`, `evidence_not_found` |
| 409 | `version_mismatch` (the shown version is no longer in effect), `idempotency_mismatch`, `render_used`, `render_customer_mismatch`, `gate_misconfigured`, `document_unpublished`, `document_archived`, `nothing_to_withdraw`, `import_conflict`, `import_in_progress`, `import_erased`, `evidence_erased`, `evidence_hold_ended` |
| 410 | `render_expired` |
| 422 | `consent_requires_explicit` (clickwrap with a consent document; see [Presentation](#presentation)) |
| 429 | `rate_limited` ([rate limits](#rate-limits) and renders; with `Retry-After`) |
| 5xx | server error |

**Fail closed.** Treat any error, timeout or answer other than `allow` as "not allowed". The SDKs provide `isAllowed(res)` / `res.Allowed(err)` for this.

**Timeouts and retries.** Use a short timeout (the SDKs use 5 s per attempt). Retry once after a dropped connection, a timeout or a 502/503/504, then give up and keep the gate closed. Never retry a 4xx. Writes carry an idempotency key, so the retry cannot record twice.

## Rate limits

Every `/v1` request counts against two limits of the server instance: one per client address, checked first (requests with a missing or wrong key count too), and one per credential, checked once the key or client token is known: per server key, and per client token's customer (all of that customer's tokens together). By default an address may send 400 requests a second with bursts of 4,000, and a credential 200 a second with bursts of 2,000; the operator sets them with [`OC_RATE_*`](./configuration.md#api-rate-limits). Renders have [their own limits](#rendering-placeholders) on top.

Over a limit the answer is 429 with `Retry-After` in whole seconds (at least 1), and the usual error body:

```json
{ "error": { "code": "rate_limited", "message": "too many requests with this API key; try again in 3 s", "details": { "retry_after": 3 } } }
```

A gate check answered 429 fails closed like any other error. A backend that meets this limit is usually looping; wait `Retry-After` seconds before sending again.

## Health

`GET /v1/health` needs no key (it counts against the [address limit](#rate-limits)). It answers 200 `{"status":"ok"}` when the service can serve checks and 503 `{"status":"unavailable"}` when it cannot reach its database. Use it in your application's readiness checks or dashboards.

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
  "pending": [ { "document": "terms", "document_id": "…", "name": "Kullanım Koşulları", "kind": "terms",
                 "category": "contract", "required": true, "status": "outdated", "version_id": "…", "version": 2, "accepted_version": 1,
                 "effective_at": "…", "published_at": "…", "backdated": false,
                 "language": "tr", "title": "…", "body_html": "<p>…</p>", "sha256": "…",
                 "public_url": "https://consent.example.com/doc/shop/terms" } ],
  "optional_pending": [],
  "documents": [ … every document of the gate with its status, without body_html … ],
  "checked_at": "…",
  "theme": { "light": { "accent": "#2563EB" }, "corner_radius": 12 },
  "require_scroll_to_end": false
}
```

- `decision` is `allow` only when every required document's version in effect is accepted.
- `status` is one of `missing`, `outdated`, `accepted`, `declined` or `withdrawn`.
- `effective_at` is when the version took effect, as its publisher stated it; `published_at` is when it was published, by the server clock, which nobody can set. `backdated` is `true` when `effective_at` is more than a minute before `published_at`: the text of an earlier system, published so that [imported decisions](#importing-past-decisions) point at the text in force when they were made. Every response that describes a version (documents, gate checks, exports) carries all three. All times in responses are RFC 3339 in UTC (`Z`), whatever the server's time zone.
- `optional_pending` lists optional documents the customer has not answered for this version. They never block.
- A gate with no documents, or whose required document has no version in effect, returns 409 `gate_misconfigured`. It never returns allow.
- `body_html` is sanitized when it is saved.
- `category` is `consent`, `contract` or `notice` (see [documents](../system/documents.md#categories)). Only `contract` and `notice` documents may be accepted through [clickwrap](../integrate/clickwrap.md).
- `public_url` is the document's [public page](../system/documents.md#public-links), or `null` while its public link is off or neither `OC_PUBLIC_URL` nor `OC_PUBLIC_DOCS_URL` is set.
- `theme` is the workspace's [appearance](#theme) for the SDKs' consent screens.
- `require_scroll_to_end` is the gate's setting: the reader unlocks a document's checkbox only once the customer reached the end of its text. An app may override it per screen.

`GET /v1/gates` lists the gates and their documents, with `require_scroll_to_end` on each gate and the workspace's `theme`:

```json
{ "gates": [ { "gate": "signup", "name": "Sign-up", "require_scroll_to_end": true,
               "documents": [ { "document": "terms", "required": true } ] } ],
  "theme": {} }
```

`GET /v1/workspace` describes the key's workspace:

```json
{ "workspace": "shop", "name": "Shop", "default_language": "tr", "languages": ["tr", "en"],
  "theme": { "light": { "accent": "#2563EB" }, "font_family": "Inter" },
  "mode": "live", "scopes": null }
```

`mode` is the key's mode, `live` or `test`. `scopes` lists what a [limited key](#limited-keys) may do and is `null` for a full application key. A server can check both when it starts.

### Theme

`theme` carries the values set under **Settings → Appearance** in the panel, and only those:

| Key | |
|---|---|
| `light`, `dark` | The colour tokens set for that mode, each `#RRGGBB`: `accent`, `accent_foreground`, `background`, `surface`, `text`, `secondary_text`, `border`, `error`. A mode with nothing set is left out. |
| `corner_radius` | A number from 0 to 24 (dp, pt or px). |
| `font_family` | A font family name the app must already have; it is never downloaded. |

With nothing set it is `{}`. The SDKs merge it token by token: a value set in the app's code wins, then this, then the default. It comes with the gate check, the record receipt's `gate` and the client document; there is no separate request. See [Theming the consent UI](../integrate/theming.md).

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
  "metadata": { "screen": "signup" },
  "presentation": { "method": "explicit", "surface": "signup", "opened_documents": ["terms"] }
}
```

`POST /v1/client/consents` takes the same body without `customer`, `ip` and `user_agent`. The server takes those from the token and the request.

- `version_id` and `sha256` must be the values the customer was shown. If either no longer matches, the server answers 409 `version_mismatch`.
- `action` is `accept` or `decline`.
- A document whose version in effect has [placeholders](../system/documents.md#placeholders) is recorded with the server render the customer was shown: `{ "document": "sales", "render_id": "…", "action": "accept" }`. See [Recording with a render](#recording-with-a-render). Without `render_id` the answer is 400 `render_required` (with `details.document`). [Imported](#importing-past-decisions) decisions cannot be about such a version.
- `gate` is optional. When given, the gate must exist (404 otherwise) and every document must belong to it (400 `invalid_request` otherwise).
- `user_agent` is kept to its first 512 characters and `ip` to 64; bytes that are not valid UTF-8 are replaced.
- `idempotency_key` is required, at most 200 characters, and scoped to the customer. It may come in the `Idempotency-Key` header instead; when both are sent they must be the same (400 otherwise). The same holds for the withdraw routes.
  - the same key with the same body returns the first receipt with `"replayed": true`;
  - the same key with a different body returns 409 `idempotency_mismatch`.
- The response is 201 (or 200 for a replay): `{ "events": [Event], "replayed": false, "gate": GateResult }`. `gate` is present when a gate was given.

### Presentation

`presentation` is optional. It says how the decision was asked for, and is stored with each event as evidence. Without it nothing new is stored, and the events are exactly as before.

| Field | |
|---|---|
| `method` | Required. `explicit`: the customer decided about the documents themselves, for example with a checkbox. `clickwrap`: they accepted them by pressing the button that completes an action, such as "Buy" ([clickwrap](../integrate/clickwrap.md)). |
| `action_label` | The button's words, exactly as shown: at most 80 characters, no line breaks or surrounding spaces. Required for `clickwrap`. |
| `surface` | Where the decision was made, such as `paywall`: at most 40 characters of `a-z`, `0-9`, `_` and `-`. Optional. |
| `opened_documents` | The keys of the documents the customer opened before deciding. Each must be one of the request's documents. |
| `scrolled_documents` | The keys of the documents whose end the customer reached in the reader. Each must also be in `opened_documents` (400 `invalid_request` otherwise). Optional: leave it out when your screen does not track scrolling; `[]` means none was read to the end. |
| `scroll_required` | Whether the screen required reading to the end before accepting (the gate's `require_scroll_to_end`, or your app's override). Optional. The server records it; it does not enforce it. |

With `method: "clickwrap"`:
- every decision must be `accept` (400 `invalid_request` otherwise);
- every document must have the category `contract` or `notice`. Otherwise the answer is 422 `consent_requires_explicit`, and nothing is recorded:

  ```json
  { "error": { "code": "consent_requires_explicit",
               "message": "marketing cannot be accepted with clickwrap: consent needs its own explicit decision",
               "details": { "documents": ["marketing"] } } }
  ```

The presentation is part of the request's idempotency fingerprint: the same key with a different presentation is 409 `idempotency_mismatch`.

The SDKs' gate sends `{ "method": "explicit", "opened_documents": […], "scrolled_documents": […], "scroll_required": … }`.

`POST /v1/consents/withdraw` with body `{ "customer", "document", "idempotency_key", … }` withdraws the customer's acceptance of the version they last accepted. The client-token route is `/v1/client/consents/withdraw`.

### Event

Each event has:
- `id`, `seq`, `mode`, `customer`
- `document`, `document_name`, `version_id`, `version`, `language`, `sha256`
- `action`: `accepted`, `declined` or `withdrawn`
- `gate`, `gate_name`, `source` (`api`, `client` or `import`)
- `import_system`, `import_ref`, `import_id`: imported events only. `import_ref` is the HMAC of the system and the source id that the chain holds; `import_id` is the source id itself and is empty once the customer is erased
- `ip`, `user_agent`, `metadata`
- `presentation_method`, `action_label`, `surface`, `document_opened`: only on events recorded with a [presentation](#presentation). `document_opened` says whether this event's document was among `opened_documents`
- `document_scrolled_to_end`: only when the request listed `scrolled_documents`; whether this event's document was among them
- `scroll_required`: only when the request sent it
- `presentation_text`: the same in one sentence, for example `Clickwrap: 'Satın al' on paywall. Kullanım Koşulları opened.` or `Explicit choice. Terms of use opened, read to the end (required).`
- `occurred_at`, `recorded_at`
- `prev_hash`, `hash`, `canonical`
- `subject_hash`, `ip_hash`, `ua_hash`, `metadata_hash`
- `network_erased_at`, `personal_erased_at`
- `rendered_hash`, `values_hash`: only on decisions recorded with a [render](#recording-with-a-render). HMAC-SHA256, keyed with the event's own random render key, of the raw SHA-256 of the text shown and of the values in canonical JSON. The text, the values and the key are kept in the decision's evidence, not in the event (see [Evidence](../system/evidence.md#filled-in-texts))

`hash` is the SHA-256 of `canonical`, the event's fixed-order JSON, which includes `prev_hash`. Each workspace and mode has one chain. The presentation fields are in `canonical` only on events that have them, after `prev_hash` in the order listed above (`document_scrolled_to_end` and `scroll_required` last, each only when sent), so events recorded before they existed hash exactly as they did. `rendered_hash` and `values_hash` come last, only on decisions recorded with a render. `document_name`, `gate_name` and `presentation_text` are for display; they are not evidence.

## Customers

| Request | Answer |
|---|---|
| `GET /v1/customers/{id}` | `{ "customer": Customer, "documents": [DocumentState] }`: which version of each document they accepted |
| `PUT /v1/customers/{id}` | Body `{ "display_name"?, "email"? }`. Creates the customer if needed and sets panel display data |
| `DELETE /v1/customers/{id}` | Erases personal data. Decisions stay in the chain but cannot be linked to the person again, except the evidence a document's [evidence retention](#evidence) keeps. Irreversible |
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
| `GET /v1/client/documents/{key}?version=&language=` | For a client token: a document to show in the app's own reader |

::: v-pre
The text comes in the requested language when the version has it, otherwise in the workspace default. Every document response has `category` and `public_url`. A version with [placeholders](../system/documents.md#placeholders) also has `placeholders`, its declaration, and its `body_html` is the template with `{{name}}` in it, not a text to show; documents without placeholders have no `placeholders` field.
:::

`GET /v1/client/documents/{key}` returns the version in effect, or with `version=n` that version, as a [gate check's](#gates) document, plus every version that has taken effect, newest first:

```json
{
  "document": "terms", "document_id": "…", "name": "Kullanım Koşulları", "kind": "terms", "category": "contract",
  "required": false, "status": "accepted", "version_id": "…", "version": 2,
  "effective_at": "…", "published_at": "…", "backdated": false,
  "language": "tr", "title": "…", "body_html": "<p>…</p>", "sha256": "…", "accepted_version": 2,
  "public_url": "https://consent.example.com/doc/shop/terms",
  "versions": [ { "version": 2, "effective_at": "…", "languages": ["tr", "en"] },
                { "version": 1, "effective_at": "…", "languages": ["tr"] } ],
  "theme": {}
}
```

- Only documents of the token's workspace that are not archived, and only versions that have taken effect. A scheduled version, a version that does not exist, an archived document and a document with nothing in effect are all 404.
- `version` must be a version number (400 otherwise).
- `status` and `accepted_version` are the token's customer's, measured against the version in effect. `required` is always `false`: it depends on a gate.
- `theme` is the workspace's [appearance](#theme), as on a gate check, so a reader opened from a paywall link looks like the gate.

## Rendering placeholders

::: v-pre
A version with [placeholders](../system/documents.md#placeholders) (`{{price}}`) is never shown as its template. The server fills it in with your values, stores the result and returns it; your app shows that HTML byte for byte, then records the decision with the render's `render_id`. Nothing is filled in a second time: the decision's evidence is a copy of the stored render.
:::

| Request | Caller |
|---|---|
| `POST /v1/documents/{key}/render` | Your server (application key) |
| `POST /v1/client/documents/{key}/render` | A client token, for its customer. Refused with 403 `values_server_only` for documents whose values come only from the server (contracts, by default) |

```json
{ "values": { "price": { "minor": 149000, "currency": "TRY" }, "period": "month_3" },
  "language": "tr", "version": 3, "customer": "user-42" }
```

- `values`: a JSON object, at most 4 KB, checked against the version's declaration. Problems are reported together: 400 `placeholder_missing` (a required value is missing), `placeholder_unknown` (a name the version does not declare) or `placeholder_invalid` (wrong type or format), with `details.missing`, `details.unknown` and `details.invalid`. A text larger than 4 MiB once filled in is 400 `render_too_large`. Values are never logged.
- `language`: the content is chosen as for document reads: the requested language when the version has it, otherwise the workspace default. The text is filled in, and formatted, in the language of the content chosen, and the answer says which.
- `version`: optional, a version number that has taken effect; the version in effect by default. A decision can only be recorded with a render of the version in effect.
- `customer`: server route only, optional. It binds the render to the customer: a decision with it must be theirs. A client token's render is always bound to its customer, and sending `customer` there is 400.
- A version without placeholders is 400 `placeholder_unknown`: show its text and record it with `version_id` and `sha256`. An unknown or archived document, or a version that has not taken effect, is 404.

The answer is 201 (200 for a replay):

```json
{ "render_id": "4f6c…", "html": "<p>Fiyat 1.490,00 TL, …</p>", "rendered_sha256": "9a1e…",
  "document": "sales", "version_id": "…", "version": 3, "language": "tr", "expires_at": "…" }
```

- `html` is the text to show, byte for byte; show it in a sandboxed `iframe` or as HTML, without changing it. `rendered_sha256` is the lowercase hex SHA-256 of its UTF-8 bytes.
- `render_id` is random (a UUIDv4). A render can be used by one decision, until `expires_at` (24 hours).
- `Idempotency-Key` (header, at most 200 characters) makes a retry safe: the same key and body give the same render while it can still be used; the same key with another body is 409 `idempotency_mismatch`. Once the render has been used or has expired, the same key and body render anew, so an integration can re-render after `render_used` or `render_expired` with the key it already has. Server keys share keys per workspace and mode; a client token's keys are its customer's.
- Renders are rate limited per server key (50 a second on average, bursts of 500) and per client token's customer (1 a second, bursts of 20), per server instance. Over the limit the answer is 429 `rate_limited` with `Retry-After`. A customer's client tokens can also hold at most 50 unused renders that have not expired, and make at most 200 renders in any 24 hours, used or not; over either cap a client render is 429 `rate_limited` with `Retry-After` (the seconds until a slot frees). Renders a server key makes are not counted or capped this way.

### Recording with a render

A decision names its render with `render_id`; `version_id` and `sha256` may be left out. When they are sent they must be the render's (`sha256` is then its `rendered_sha256`), otherwise 409 `version_mismatch`. Then:

| Answer | When |
|---|---|
| 404 `render_not_found` | No render with this id for this document, in this workspace and mode. A render of another workspace or mode is answered the same way. |
| 410 `render_expired` | The render's `expires_at` has passed. Render again. |
| 409 `render_used` | Another decision used it. Render again. A replay of the request that used it (same `idempotency_key` and body) returns that receipt instead. |
| 409 `render_customer_mismatch` | The render was made for another customer. |
| 403 `values_server_only` | The document takes values only from the server, and the render was not made by a server key for the customer. The decision itself may come through the client route. |
| 409 `version_mismatch` | A newer version is in effect than the render's. Render again. |
| 400 `placeholder_unknown` | The document's version in effect has no placeholders; record it with `version_id` and `sha256`. |

The event's `language` is the render's, its `sha256` is the template's (the version's text in that language), and it carries `rendered_hash` and `values_hash`. In the same transaction the stored text, values, version and language are copied into the decision's evidence and the render is marked used.

A payment integration renders each document of the checkout window (`Idempotency-Key: <window>:<document>`), shows them, then records them in one request (`Idempotency-Key: <window>`). `<window>` is a random id made for this checkout, not a counter or an order number. It fails closed on a timeout or error, re-renders after `render_expired` or `render_used`, and stops on any other 4xx.

## Evidence

The evidence of a decision recorded with a render (the text shown, byte for byte, and its values) can outlive the customer's erasure: each document has an [evidence retention](../system/privacy.md#evidence-retention), 10 years by default, frozen on each decision as `retain_until` when it is recorded. The requests need an application key, or a [limited key](#limited-keys) with the scope, and see only its workspace and mode. They read the stored evidence; nothing is filled in again.

`GET /v1/evidence?customer=<id>` finds the evidence of a customer id: that of the customer with this id now, and that kept after customers with this id were erased. The lookup is by customer id, not by person: if your application gives an id that was once someone else's to a new user, the answer includes the earlier holder's kept evidence too. Newest first, at most `limit` (1–100, default 50) a page; for the next page pass `before` = the last entry's `seq`.

```json
{ "evidence": [ { "event_id": "…", "seq": 812, "document": "sales", "version_id": "…", "version": 3, "language": "tr",
    "action": "accepted", "recorded_at": "…", "rendered_html": "<p>Fiyat 1.490,00 TL, …</p>", "rendered_sha256": "9a1e…",
    "placeholder_values": { "period": "month_3", "price": { "currency": "TRY", "minor": 149000 } },
    "retain_until": "2036-12-20T10:00:00Z", "retention_basis": "Sözleşme delili", "customer_erased_at": "…" } ],
  "has_more": false }
```

- `retain_until` and `retention_basis` are null when the document kept none when the decision was recorded; `customer_erased_at` is set when the customer was erased and the retention kept this evidence.
- Evidence already erased is not listed. Without the server's tombstone key the request is 503 `tombstone_key_missing`.
- A request that returns evidence kept for an erased customer is in the audit log as `evidence.read`, with the event ids (never the customer id you sent).

`GET /v1/evidence/{event_id}` returns the evidence of one decision, by the event id that `POST /v1/consents` returned: the same fields as an entry of the list. Store the event id with your order and you can show the contract as long as its evidence is kept, also after the customer was erased, without knowing their customer id and without the server's tombstone key.

- 404 `evidence_not_found` when the event is unknown in this workspace and mode, when its decision was recorded without a render (its text is the published version), or when its evidence is erased or due for erasure.
- Reading evidence kept for an erased customer is in the audit log as `evidence.read`, as for the list.

`POST /v1/evidence/extend` makes holds longer, never shorter, for a dispute or a court order:

```json
{ "event_ids": ["…", "…"], "retain_until": "2040-01-01T00:00:00Z" }
```

- 1–100 events of the key's workspace and mode. `retain_until` must be in the future and at most 100 years away. An event whose hold already ends later keeps it; one without a hold gets one, with the basis "Hold extended through the API".
- 404 `evidence_not_found` (with `details.missing`) when an event has no evidence here; 409 `evidence_erased` (with `details.erased`) when its evidence is already erased; 409 `evidence_hold_ended` (with `details.ended`) when its customer was erased and its hold has already ended, so it is due for erasure. Then nothing changes.
- The answer is `{ "evidence": [ { "event_id", "retain_until" } ] }`, each event's hold after the request. Each extension is in the audit log as `evidence.extended`.

## Public links

A document whose public link is on can be read by anyone at `public_url`, `<base>/doc/{workspace slug}/{document slug}`, without a key. The page is plain HTML with no scripts. It takes the query parameters `v` (a version number) and `lang` (a language code), and answers `GET` and `HEAD`.

- Without `v` it shows the version in effect. A `v` that has not taken effect, or does not exist, is 404.
- An unknown workspace or document slug, a turned-off link, an archived document and a document with nothing in effect all get the same 404 page.
- A changed slug breaks the old address at once; there are no redirects.
- Headers: a strict `Content-Security-Policy` (only the page's own stylesheet and fonts), `X-Robots-Tag: noindex`, `Referrer-Policy: no-referrer`, and a strong `ETag`. The current version is cached for 5 minutes (`public, max-age=300`); a page pinned with `v` for a day (`public, max-age=86400, immutable`).

The base of `public_url` is [`OC_PUBLIC_URL`](configuration.md), or `OC_PUBLIC_DOCS_URL` when set, and only that: without it `public_url` is `null`, even while the link is on. The address an app uses to call the API is often an internal one that customers cannot open, so it is never used.

## Client tokens

`POST /v1/client-tokens` with body `{ "customer": "user-42" }` returns `{ "token": "oc_ct_…", "expires_at", "customer", "mode" }`.

- Issue one from your backend for the signed-in user. Your app calls your backend with the login it already uses (not an OpenConsentry login), your backend calls this route with the secret key, and the app uses the returned token. A secret key never goes into an app or a web page.
- It names one customer and one mode, and expires after 15 minutes by default, so the app asks your backend for a new one when it does.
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
| `@openconsentry/node` | `sdk/js/node` | Server-side JS and TS ([backend](../integrate/backend.md)) |
| `@openconsentry/react` | `sdk/js/react` | Browser client, `<ConsentGate>` and `<DocumentReader>` ([web](../integrate/web.md)) |
| `@openconsentry/react-native` | `sdk/js/react-native` | React Native `<ConsentGate>` and `<DocumentReader>` ([mobile](../integrate/mobile.md)) |
| `github.com/kodbrew/openconsentry/sdk/go` | `sdk/go` | Go servers |
| `com.kodbrew:openconsentry` | `sdk/kotlin` | Kotlin and Java servers, Android apps |
| `com.kodbrew:openconsentry-android` | `sdk/kotlin/android` | Jetpack Compose `ConsentGate` ([Android](../integrate/android.md)) |
| `OpenConsentry`, `OpenConsentryUI` (Swift package [`kodbrew/openconsentry-swift`](https://github.com/kodbrew/openconsentry-swift)) | `sdk/swift` | iOS client and SwiftUI `ConsentGate` ([iOS](../integrate/ios.md)) |
| `openconsentry_flutter` | `sdk/flutter` | Flutter client and `ConsentGate` widget ([Flutter](../integrate/flutter.md)) |

Each SDK has its own CHANGELOG in its directory.

Besides the gate, the browser and React Native clients fetch a single document (`getDocument`), return its public page (`documentUrl`), show it in the SDK's reader (`openDocument`) and record purchase-button acceptance (`recordClickwrap`); see [clickwrap](../integrate/clickwrap.md).

`<ConsentGate client gate="signup">…</ConsentGate>` renders its children only after an `allow`.

- Each document's accept box unlocks once it was opened in the reader, or once its text was read to the end when the gate (or the screen) requires that.
- Optional documents (for example marketing consent) are unticked boxes that never block. An unticked box is recorded as a decline, and a declined version is not offered again.
- Optional documents appear only while a required one is pending. Pass `offerOptional` to also show them when the gate already allows; Continue stays enabled.
- Errors keep the gate closed and offer a retry.

`examples/signup` is a full app (a backend that issues tokens, plus a React page) with a Playwright test of the flow.
