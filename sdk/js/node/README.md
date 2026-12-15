# @kodbrew/openconsentry-node

Server-side client for [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). Use it to:
- check consent gates;
- record what a customer accepted, as evidence;
- read a customer's state;
- issue short-lived tokens for the browser.

```sh
npm install @kodbrew/openconsentry-node
```

Node 20 or newer. No dependencies.

## Gate a step

```ts
import { OpenConsentry, isAllowed, accepting } from '@kodbrew/openconsentry-node'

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
| `record({ customer, decisions, gate?, language?, ip?, user_agent?, metadata?, idempotency_key? })` | Store accept/decline decisions. An idempotency key is generated when omitted. |
| `withdraw({ customer, document })` | Withdraw the latest acceptance |
| `customer(id)` | Which version of each document they accepted, and whether it is current |
| `updateCustomer(id, { display_name?, email? })` | Display data for the panel |
| `customerEvents(id)` / `exportCustomer(id)` | History, or an evidence bundle with chain verification |
| `eraseCustomer(id)` | Remove personal data. Decisions stay, unlinked. |
| `createClientToken(customer)` | A 15-minute token for `@kodbrew/openconsentry-react` |
| `documents(lang?)` / `document(key, lang?)` / `documentVersion(key, n, lang?)` | Published texts |
| `importEvents({ system, events })` | Bring in decisions from a previous system (needs an import key) |

Failures throw `OpenConsentryError`, with `status`, `code` and `message`; `code` matches the [API error codes](https://kodbrew.github.io/openconsentry/api#errors).

## Timeouts

Each attempt times out after `timeoutMs` (default 5000). A dropped connection, a timeout or a 502/503/504 is retried once with the same idempotency key; a 4xx is never retried. Keep the timeout short: a gate check sits on your user's path.

## License

Apache-2.0
