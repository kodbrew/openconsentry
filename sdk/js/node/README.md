# @openconsentry/node

Server-side client for [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). Use it to:
- check consent gates;
- record what a customer accepted, as evidence;
- fill in documents with placeholders (a price, a period) on the server;
- read a customer's state;
- issue short-lived tokens for the browser.

```sh
npm install @openconsentry/node
```

Node 20 or newer (or another server runtime with `fetch`). No dependencies. The package is ESM only: use `import`, or `await import()` from CommonJS.

It holds your secret key, so it runs on your server only: it throws when it finds itself in a browser. For browsers and apps, issue a client token with `createClientToken` and use `@openconsentry/react` or `@openconsentry/react-native`.

## Gate a step

```ts
import { OpenConsentry, isAllowed, accepting } from '@openconsentry/node'

const oc = new OpenConsentry({ baseUrl: 'https://consent.example.com', apiKey: process.env.OPENCONSENTRY_KEY! })

const res = await oc.checkGate('checkout', { customer: user.id, language: 'tr' }).catch(() => null)
if (!isAllowed(res)) {
  // A failed check (null) blocks; never let it pass.
  if (!res) return blockCheckout()
  // Show res.pending (each has title, body_html, version_id, sha256) and wait for the customer.
  return showDocuments(res.pending)
}
// Allowed: continue.
```

When the customer accepted what you showed, record exactly those documents, in the request that handles their answer:

```ts
await oc.record({ customer: user.id, gate: 'checkout', decisions: shown.map(accepting), ip, user_agent })
```

`isAllowed` is true only for an explicit `allow`. Errors, timeouts and `null` count as not allowed. Keep it that way: never let a failed check pass. It narrows the type, so after `if (!isAllowed(res))` TypeScript still makes you handle `null` before reading `res.pending`.

## Calls

| Method | |
|---|---|
| `checkGate(gate, { customer, language? })` | `allow` or `consent_required`, with the pending documents and their text |
| `record({ customer, decisions, gate?, language?, ip?, user_agent?, metadata?, idempotency_key?, presentation? })` | Store accept/decline decisions. An idempotency key is generated when omitted. `presentation` says how they were asked for (see below). |
| `withdraw({ customer, document })` | Withdraw the latest acceptance |
| `customer(id)` | Which version of each document they accepted, and whether it is current |
| `updateCustomer(id, { display_name?, email? })` | Display data for the panel |
| `customerEvents(id)` / `exportCustomer(id)` | History, or an evidence bundle with chain verification |
| `eraseCustomer(id)` | Remove personal data. Decisions stay, unlinked. |
| `createClientToken(customer)` | A 15-minute token for `@openconsentry/react` |
| `documents(lang?)` / `document(key, lang?)` / `documentVersion(key, n, lang?)` | Published texts |
| `render(key, { values, language?, version?, customer?, idempotencyKey? })` | Fill a document with placeholders in on the server; record with `acceptingRender` / `decliningRender` (see below) |
| `importEvents({ system, events })` | Bring in decisions from a previous system (needs an import key) |

Failures throw `OpenConsentryError`, with `status`, `code`, `message` and `details`; `code` matches the [API error codes](https://kodbrew.github.io/openconsentry/api#errors). Without an answer `status` is 0 and `code` is `network`, `timeout` or `bad_response` (a 2xx body that is not JSON); the cause is in `cause`. A redirect is never followed, so the key never goes to another URL: it is an error with the 3xx status and code `redirect`. A `fetch` you pass in must honour `redirect: 'manual'` (return the 3xx instead of following it), as Node's does.

Documents carry `category` (`consent`, `contract` or `notice`; constants in `DocumentCategory`, and none counts as consent) and `public_url` (the public page, or `null`). A version with placeholders also carries `placeholders`, its declaration (`format_version` and `items`, each with `name`, `type`, `required`, `personal` and, by type, `labels`, `example`, `max_length`, `currencies`, `display` and `options`); its `body_html` is then the template, not a text to show.

## Documents with placeholders

A document whose text has placeholders is filled in by the server for each customer. Render it, show the returned `html` byte for byte, then record the decision with the render:

```ts
import { acceptingRender } from '@openconsentry/node'

const sales = await oc.render('sales', {
  values: { price: { minor: 149000, currency: 'TRY' }, period: 'month_3' },
  language: 'tr',
  customer: user.id,
  idempotencyKey: `${windowId}:sales`,
})
// Show sales.html exactly as it is, for example in a sandboxed iframe.

await oc.record({
  customer: user.id,
  gate: 'checkout',
  decisions: [acceptingRender(sales)],
  idempotency_key: windowId,
  ip,
  user_agent,
})
```

- Values by type: `text` a string, `integer` a whole number, `money` `{ minor, currency }` (minor units and an ISO 4217 code), `date` a `'YYYY-MM-DD'` string, `enum` an option's key. `null` leaves an optional value out.
- `language` falls back to the workspace default when the version has no text in it; `sales.language` says which was used. `version` picks a version that has taken effect; only a render of the version in effect can be recorded.
- `customer` binds the render to the customer. Contracts take values only from a server render made for the customer, so pass it.
- `idempotencyKey` is sent as the `Idempotency-Key` header: the same key and values give the same render while it can be used. It is generated when omitted and reused by the SDK's own retry.
- Values that do not fit the declaration throw `PlaceholderError` (`400 placeholder_missing`, `placeholder_unknown` or `placeholder_invalid`) with every problem listed in `missing`, `unknown` and `invalid` (`{ name, reason }`). A filled-in text over 4 MiB is `400 render_too_large`. Over the rate limit the error is `429 rate_limited`, with `retryAfter` in seconds.
- A render is good for one decision for 24 hours. `record` then fails with `410 render_expired`, `409 render_used`, or `409 version_mismatch` when a newer version took effect: render again and show the new text. `404 render_not_found`, `409 render_customer_mismatch` and `403 values_server_only` are integration errors; stop on them.

## Presentation and clickwrap

`record` takes an optional `presentation`, stored with each event as evidence. Without it, none is sent.

```ts
await oc.record({
  customer: user.id,
  gate: 'checkout',
  decisions: contractsAndNotices.map(accepting),
  presentation: { method: 'clickwrap', action_label: 'Satın al', surface: 'checkout', opened_documents: ['terms'] },
})
```

- `method` is `explicit` or `clickwrap`; `action_label` (at most 80 characters) is required for clickwrap; `surface` is at most 40 characters of `a-z`, `0-9`, `_` and `-`; `opened_documents` is sent as `[]` when omitted.
- `scrolled_documents` lists the opened documents the customer read to the end, and `scroll_required` says whether your screen required that (the gate's `require_scroll_to_end`, or your override). Both are optional and sent only when set; leave `scrolled_documents` out when you do not track scrolling, since `[]` means none was read to the end.
- Clickwrap accepts only `contract` and `notice` documents. A consent document is refused with `422 consent_requires_explicit`, thrown as `ConsentRequiresExplicitError` with `documents`, the keys to ask about explicitly. Nothing is recorded then.

See the [clickwrap guide](https://kodbrew.github.io/openconsentry/integrate/clickwrap).

## Timeouts

Each attempt times out after `timeoutMs` (default 5000). A dropped connection, a timeout or a 502/503/504 is retried once with the same idempotency key; a 4xx, a redirect and a body that is not JSON are never retried. Keep the timeout short: a gate check sits on your user's path.

- `eraseCustomer`: when the first attempt got no answer (a network error or a timeout, not a 502/503/504) and the retry gets `404 not_found`, the first one erased the customer, and the call resolves.
- `importEvents`: a batch of up to 1000 events may take longer than `timeoutMs`. Send smaller batches, or use a second client with a longer `timeoutMs` for imports. A retry while the server is still importing the same batch answers `409 import_in_progress`; send it again later.

Requests carry `User-Agent: openconsentry-node/<version>`.

Changes are in the [CHANGELOG](https://github.com/kodbrew/openconsentry/blob/master/sdk/js/node/CHANGELOG.md).

## License

Apache-2.0
