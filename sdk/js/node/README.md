# @openconsentry/node

Server-side client for [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). Use it to:
- check consent gates;
- record what a customer accepted, as evidence;
- read a customer's state;
- issue short-lived tokens for the browser.

```sh
npm install @openconsentry/node
```

Node 20 or newer. No dependencies.

## Gate a step

```ts
import { OpenConsentry, isAllowed, accepting } from '@openconsentry/node'

const oc = new OpenConsentry({ baseUrl: 'https://consent.example.com', apiKey: process.env.OPENCONSENTRY_KEY! })

const res = await oc.checkGate('checkout', { customer: user.id, language: 'tr' }).catch(() => null)
if (!isAllowed(res)) {
  // Show res.pending (each has title, body_html, version_id, sha256), or block.
}

// After the customer accepted what you showed:
await oc.record({ customer: user.id, gate: 'checkout', decisions: res.pending.map(accepting), ip, user_agent })
```

`isAllowed` is true only for an explicit `allow`. Errors, timeouts and `null` count as not allowed. Keep it that way: never let a failed check pass.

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
| `importEvents({ system, events })` | Bring in decisions from a previous system (needs an import key) |

Failures throw `OpenConsentryError`, with `status`, `code`, `message` and `details`; `code` matches the [API error codes](https://kodbrew.github.io/openconsentry/api#errors).

Documents carry `category` (`consent`, `contract` or `notice`; constants in `DocumentCategory`, and none counts as consent) and `public_url` (the public page, or `null`).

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

Each attempt times out after `timeoutMs` (default 5000). A dropped connection, a timeout or a 502/503/504 is retried once with the same idempotency key; a 4xx is never retried. Keep the timeout short: a gate check sits on your user's path.

## Unreleased

Only additions.

- `presentation` takes `scrolled_documents` and `scroll_required`; they were dropped before.
- `checkGate` results carry `theme` (`ServerTheme`, the workspace's appearance) and `require_scroll_to_end`.
- Events carry `document_scrolled_to_end`, `scroll_required`, `import_system`, `import_ref`, `import_id`, `canonical`, `subject_hash`, `ip_hash`, `ua_hash`, `metadata_hash`, `network_erased_at`, `personal_erased_at`, `rendered_hash` and `values_hash`.

## Changes in 0.2.0

Only additions; code written for 0.1.x keeps working.

- Documents carry `category` and `public_url`; `DocumentCategory` has the three values.
- `record` takes an optional `presentation` (`explicit` or `clickwrap`). A clickwrap record with a consent document throws `ConsentRequiresExplicitError`.
- Events from `customerEvents` that were recorded with a presentation carry `presentation_method`, `action_label`, `surface`, `document_opened` and `presentation_text`.

## License

Apache-2.0
