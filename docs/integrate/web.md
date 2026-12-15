# Web apps (React, Next.js)

How to put a consent gate in a React or Next.js (App Router) app. It is for frontend and full-stack developers; the backend part is shared with [Backends](./backend).

The flow has three parts:

1. Your backend issues a short-lived **client token** for the signed-in user.
2. The browser uses that token with `<ConsentGate>` (or the client alone).
3. Before the protected action really happens, your server **checks the gate again**.

## Install

```sh
npm install @kodbrew/openconsentry-react
```

React 18 or newer. On your backend, install [`@kodbrew/openconsentry-node`](../sdk/node).

## 1. Allow your origin

A client token only works from the workspace's allowed origins. In the panel, open the workspace **Settings** and add every origin that will call OpenConsentry, for example `https://app.example.com` and, for development, `http://localhost:3000`. A request from any other origin is refused with `403 forbidden`.

## 2. Issue a token for the signed-in user

The secret key stays on the server. The token names one customer (your user id), expires after 15 minutes by default (`OC_CLIENT_TOKEN_TTL`), and can only check gates and record or withdraw that customer's decisions.

In Next.js, a route handler at `app/api/consent-token/route.ts`:

```ts
import { OpenConsentry } from '@kodbrew/openconsentry-node'
import { getSessionUser } from '@/lib/auth' // your own session helper

const oc = new OpenConsentry({
  baseUrl: process.env.OPENCONSENTRY_URL!,
  apiKey: process.env.OPENCONSENTRY_KEY!,
})

export async function POST() {
  const user = await getSessionUser()
  if (!user) return new Response(null, { status: 401 })
  try {
    const { token } = await oc.createClientToken(user.id)
    return Response.json({ token }, { headers: { 'Cache-Control': 'no-store' } })
  } catch {
    return new Response(null, { status: 502 })
  }
}
```

Use your own user id as the customer, and the same id on the server side later. For Express and NestJS versions see [Backends](./backend).

## 3. Wrap the step in the browser

`@kodbrew/openconsentry-react` has no `'use client'` directive, so in the App Router put the gate in your own client component:

```tsx
// components/consent.tsx
'use client'

import { ConsentGate, createBrowserClient, labelsEn } from '@kodbrew/openconsentry-react'
import type { ReactNode } from 'react'

const client = createBrowserClient({
  baseUrl: process.env.NEXT_PUBLIC_OPENCONSENTRY_URL!,
  token: () =>
    fetch('/api/consent-token', { method: 'POST' })
      .then((r) => {
        if (!r.ok) throw new Error('token')
        return r.json()
      })
      .then((j) => j.token),
})

export function Consent({ gate, children }: { gate: string; children: ReactNode }) {
  return (
    <ConsentGate client={client} gate={gate} labels={labelsEn}>
      {children}
    </ConsentGate>
  )
}
```

Then use it anywhere:

```tsx
import { Consent } from '@/components/consent'

export default function CheckoutPage() {
  return (
    <Consent gate="checkout">
      <PayButton />
    </Consent>
  )
}
```

When `token` is a function, the client calls it when it needs a token and, if the server answers 401 because the token expired, fetches a new one once and retries.

### What the gate does

- It asks the server, and renders its children only after `allow`.
- It shows each pending document. A required document's box unlocks after its text has been scrolled to the end.
- Optional documents are unticked boxes that never block. An unticked box is recorded as a decline.
- A failed check or save shows an error with a retry button; the children stay hidden.
- If a newer version takes effect while the form is open, it shows that version instead.

Props: `client`, `gate`, `language`, `labels` (`labelsEn`, `labelsTr` or a partial override), `loading`, `onAllow(res, receipt?)`, `onError(err)`, `metadata`, `offerOptional`, `className`. Full list in the [React SDK](../sdk/react).

## Where to put the gate

| Place | Why |
|---|---|
| Sign-up | Terms and privacy notice, before the account is useful |
| Checkout or booking | Terms of sale or cancellation rules, right before paying |
| Before a feature | For example a health-data notice before the first upload |
| Settings or onboarding | Optional consents such as marketing, with `offerOptional` |

Decisions are per document, not per gate, so accepting the terms at sign-up also satisfies the terms at checkout. See [Gates](../system/gates).

### Optional documents

Optional documents appear only while a required one is pending. To offer them when the gate already allows, for example on a preferences screen, pass `offerOptional`:

```tsx
<ConsentGate client={client} gate="signup" offerOptional>
  <Preferences />
</ConsentGate>
```

Continue stays enabled, and an unticked optional box is recorded as a decline that is not offered again until a new version.

## 4. Check again on the server

The browser can be tampered with. Before the protected action, for example before charging or creating the order, ask the gate from your server:

```ts
// app/api/checkout/route.ts
import { OpenConsentry, isAllowed } from '@kodbrew/openconsentry-node'

export async function POST() {
  const user = await getSessionUser()
  if (!user) return new Response(null, { status: 401 })

  const res = await oc.checkGate('checkout', { customer: user.id }).catch(() => null)
  if (!isAllowed(res)) {
    return Response.json({ error: 'consent_required' }, { status: 409 })
  }
  // ...charge, create the order
}
```

`isAllowed` is true only for an explicit `allow`. A failed check counts as not allowed. More in [Backends](./backend).

## Related

- [Mobile apps](./mobile) for React Native.
- [Your own consent screen](./custom-ui) if `<ConsentGate>` does not fit your design.
- [Testing](./testing) for test keys and the Playwright example.
