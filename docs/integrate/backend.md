# Backends (Express, Next.js, NestJS)

How a Node.js backend uses `@openconsentry/node` to check gates, record decisions and issue client tokens. It is for backend developers; the browser side is in [Web apps](./web).

```sh
npm install @openconsentry/node
```

Node 20 or newer, no dependencies.

```ts
import { OpenConsentry, isAllowed, accepting, declining } from '@openconsentry/node'

export const oc = new OpenConsentry({
  baseUrl: process.env.OPENCONSENTRY_URL!, // https://consent.example.com
  apiKey: process.env.OPENCONSENTRY_KEY!, // oc_live_… or oc_test_…
})
```

Create the client once and reuse it. The key decides the workspace and the mode (live or test).

## Fail closed

A consent check that silently passes proves nothing. So:

- `checkGate` throws on any error (network, timeout, 4xx, 5xx). Catch it and treat it as "not allowed".
- Use `isAllowed(res)`. It is true only for an explicit `allow`, and false for `null`.
- Each attempt times out after 5 s (`timeoutMs`). A dropped connection, a timeout or a 502/503/504 is retried once with the same idempotency key. A 4xx and a redirect are never retried, and a redirect is never followed, so the key stays with your server. Without an answer the error has `status` 0 and `code` `network` or `timeout`. Keep the timeout short; do not add more retries.
- Do not cache `allow` beyond the current request.

```ts
const res = await oc.checkGate('checkout', { customer: user.id }).catch(() => null)
if (!isAllowed(res)) {
  // block, or return res.pending to your client
}
```

Errors are `OpenConsentryError` with `status`, `code`, `message` and `details`. Codes are listed in the [API reference](../reference/api#errors).

## Express middleware

```ts
import type { RequestHandler } from 'express'

export const requireConsent =
  (gate: string): RequestHandler =>
  async (req, res, next) => {
    const user = req.user // set by your auth middleware
    if (!user) return res.status(401).end()

    const result = await oc.checkGate(gate, { customer: user.id }).catch(() => null)
    if (!isAllowed(result)) {
      return res.status(409).json({ error: 'consent_required', gate })
    }
    next()
  }

app.post('/api/orders', requireLogin, requireConsent('checkout'), createOrder)
```

Issue a client token for the browser or mobile app:

```ts
app.post('/api/consent-token', requireLogin, async (req, res) => {
  try {
    const { token } = await oc.createClientToken(req.user.id)
    res.set('Cache-Control', 'no-store').json({ token })
  } catch {
    res.status(502).end()
  }
})
```

## Next.js

A route handler, as in [Web apps](./web#_2-issue-a-token-for-the-signed-in-user), or a server action that guards a mutation:

```ts
// app/actions.ts
'use server'

import { isAllowed } from '@openconsentry/node'
import { oc } from '@/lib/openconsentry'
import { getSessionUser } from '@/lib/auth'

export async function placeOrder(formData: FormData) {
  const user = await getSessionUser()
  if (!user) throw new Error('unauthorized')

  const res = await oc.checkGate('checkout', { customer: user.id }).catch(() => null)
  if (!isAllowed(res)) throw new Error('consent_required')

  // ...create the order
}
```

Keep the SDK in server-only modules. The key must never reach a client component or a `NEXT_PUBLIC_` variable.

## NestJS guard

```ts
import { CanActivate, ExecutionContext, Injectable, SetMetadata, ConflictException } from '@nestjs/common'
import { Reflector } from '@nestjs/core'
import { isAllowed } from '@openconsentry/node'
import { oc } from './openconsentry'

export const RequireConsent = (gate: string) => SetMetadata('consentGate', gate)

@Injectable()
export class ConsentGuard implements CanActivate {
  constructor(private readonly reflector: Reflector) {}

  async canActivate(ctx: ExecutionContext): Promise<boolean> {
    const gate = this.reflector.get<string>('consentGate', ctx.getHandler())
    if (!gate) return true
    const req = ctx.switchToHttp().getRequest()
    const res = await oc.checkGate(gate, { customer: req.user.id }).catch(() => null)
    if (!isAllowed(res)) throw new ConflictException({ error: 'consent_required', gate })
    return true
  }
}

// @UseGuards(AuthGuard, ConsentGuard)
// @RequireConsent('checkout')
// @Post('orders')
```

## Recording decisions yourself

When your server shows the documents (an API for your own mobile UI, or a server-rendered page), record what the person decided. Send back the `version_id` and `sha256` you received; they prove which exact text was shown.

```ts
const res = await oc.checkGate('signup', { customer: user.id, language: 'en' }).catch(() => null)
if (!res) return fail()

if (!isAllowed(res)) {
  // show res.pending: each has title, body_html, version_id, sha256
}

// when the person accepted what was shown:
const receipt = await oc.record({
  customer: user.id,
  gate: 'signup',
  language: 'en',
  decisions: res.pending.map(accepting), // or declining(d) for an optional one
  ip: req.ip,
  user_agent: req.get('user-agent'),
  metadata: { screen: 'signup' },
})
if (isAllowed(receipt.gate)) {
  // continue
}
```

- `ip` and `user_agent` are the end user's, not your server's. They are optional, kept as evidence, and can be deleted after a retention period ([Personal data](../system/privacy)).
- With `gate` set, the receipt includes the gate's new answer in `receipt.gate`, so you do not need a second check.
- If a newer version took effect while the person was reading, `record` fails with `409 version_mismatch` and nothing is written. Fetch the gate again and show the new text.

```ts
import { OpenConsentryError } from '@openconsentry/node'

try {
  await oc.record({ /* ... */ })
} catch (e) {
  if (e instanceof OpenConsentryError && e.code === 'version_mismatch') {
    // run checkGate again and show the new version
  } else {
    throw e
  }
}
```

### Documents with placeholders

A document whose text has placeholders, such as a sales contract with a price, is never shown as its template. Render it on the server for the customer, show the returned `html` byte for byte, and record the decision with the render instead of `version_id` and `sha256`:

```ts
import { acceptingRender } from '@openconsentry/node'

const sales = await oc.render('sales', {
  values: { price: { minor: 149000, currency: 'TRY' }, period: 'month_3' },
  language: 'tr',
  customer: user.id,
  idempotencyKey: `${checkoutId}:sales`,
})
// show sales.html as it is

await oc.record({ customer: user.id, gate: 'checkout', decisions: [acceptingRender(sales)], idempotency_key: checkoutId })
```

A render is good for one decision for 24 hours: after `render_expired`, `render_used` or `version_mismatch`, render again. Values that do not fit throw `PlaceholderError` with `missing`, `unknown` and `invalid`. See [Rendering placeholders](../reference/api#rendering-placeholders) and the [Node.js SDK](../sdk/node#documents-with-placeholders).

### How the decision was asked for

`record` takes an optional `presentation`, stored with each event as evidence. Send it when your own screen recorded a purchase-button acceptance ([clickwrap](./clickwrap)), or to note which documents an explicit form had opened:

```ts
import { ConsentRequiresExplicitError } from '@openconsentry/node'

try {
  await oc.record({
    customer: user.id,
    gate: 'checkout',
    decisions: res.pending.filter((d) => d.category === 'contract' || d.category === 'notice').map(accepting),
    presentation: { method: 'clickwrap', action_label: 'Satın al', surface: 'checkout', opened_documents: ['terms'] },
    idempotency_key: `order-${order.id}`,
  })
} catch (e) {
  if (e instanceof ConsentRequiresExplicitError) {
    // e.documents need their own explicit choice; nothing was recorded
  } else {
    throw e
  }
}
```

- `action_label` is the button's words exactly as shown (at most 80 characters); `surface` is at most 40 characters of `a-z`, `0-9`, `_` and `-`; `opened_documents` must be among the request's documents and is sent as `[]` when omitted.
- With `method: 'clickwrap'` every decision must be an accept, and every document a `contract` or `notice` (see `category`; a document without one counts as consent). Otherwise the server answers `422 consent_requires_explicit`, thrown as `ConsentRequiresExplicitError` with `documents`.
- `scrolled_documents` (the opened documents read to the end) and `scroll_required` (whether your screen required that) are optional and sent only when set. Leave `scrolled_documents` out when you do not track scrolling; `[]` means none was read to the end.
- Without `presentation`, none is sent and the events are recorded as before.
- The Go SDK takes the same fields as `RecordInput.Presentation` (`ScrolledDocuments` and `ScrollRequired` are pointers, so that "not tracked" and "none" stay apart); see [Go services](./go#how-the-decision-was-asked-for).

## Withdrawing

```ts
await oc.withdraw({ customer: user.id, document: 'marketing' })
```

It records that the customer withdrew the version they last accepted. Without a standing acceptance it fails with `409 nothing_to_withdraw`.

## Idempotency keys

`record` and `withdraw` need an idempotency key. The SDK generates a UUID when you omit it, and reuses it across its own retry. If **you** retry a failed call (a queue, a job, a user pressing "Save" twice), pass the same key every time:

```ts
await oc.record({ customer: user.id, gate: 'signup', decisions, idempotency_key: `signup-${user.id}-${attemptId}` })
```

Keys are scoped to the customer, at most 200 characters. The same key with the same body returns the first receipt with `replayed: true`. The same key with a different body fails with `409 idempotency_mismatch`.

## Other calls

| Method | |
|---|---|
| `customer(id)` | Which version of each document the customer accepted, and whether it is current |
| `updateCustomer(id, { display_name?, email? })` | Display data for the panel |
| `customerEvents(id)`, `exportCustomer(id)` | History, evidence bundle |
| `eraseCustomer(id)` | Remove personal data; irreversible |
| `documents(lang?)`, `document(key, lang?)`, `documentVersion(key, n, lang?)` | Published texts |
| `importEvents({ system, events })` | Past decisions ([import guide](../guide/import)) |

See [Common tasks](./recipes) for how these fit together, and the [Node.js SDK](../sdk/node) page for the full reference.
