# Web apps (React, Next.js)

How to put a consent gate in a React or Next.js (App Router) app. It is for frontend and full-stack developers; the backend part is shared with [Backends](./backend).

The flow has three parts:

1. Your backend issues a short-lived **client token** for the signed-in user.
2. The browser uses that token with `<ConsentGate>` (or the client alone).
3. Before the protected action really happens, your server **checks the gate again**.

## Install

```sh
npm install @openconsentry/react
```

React 18 or newer. On your backend, install [`@openconsentry/node`](../sdk/node).

## 1. Allow your origin

A client token only works from the workspace's allowed origins. In the panel, open the workspace **Settings** and add every origin that will call OpenConsentry, for example `https://app.example.com` and, for development, `http://localhost:3000`. A request from any other origin is refused with `403 forbidden`.

## 2. Issue a token for the signed-in user

The secret key stays on the server. The token names one customer (your user id), expires after 15 minutes by default (`OC_CLIENT_TOKEN_TTL`), and can only check gates and record or withdraw that customer's decisions.

In Next.js, a route handler at `app/api/consent-token/route.ts`:

```ts
import { OpenConsentry } from '@openconsentry/node'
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

`@openconsentry/react` has no `'use client'` directive, so in the App Router put the gate in your own client component:

```tsx
// components/consent.tsx
'use client'

import { ConsentGate, createBrowserClient, labelsEn } from '@openconsentry/react'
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

When `token` is a function, the client calls it when it needs a token and, if the server answers 401 because the token expired, fetches a new one once and retries. An error your function throws is passed on; it is retried once only when it is a network error or a timeout, like a request.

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
import { OpenConsentry, isAllowed } from '@openconsentry/node'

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

## Open a single document

To show one document anywhere in the app, for example the terms behind a footer link, mount a `<DocumentReader>` once and call `client.openDocument`:

```tsx
import { DocumentReader, labelsTr } from '@openconsentry/react'

// Once, next to your app's root:
<DocumentReader client={client} labels={labelsTr} />

// Anywhere:
<button onClick={() => client.openDocument('terms').catch(showError)}>Kullanım koşulları</button>
```

`openDocument(key, { version?, language? })` fetches the document with `getDocument` and shows it in a modal dialog: the title, the text and a close button (`labels.close`), with no accept box. It rejects when the fetch fails (nothing is shown then) or when no `<DocumentReader>` for this client is mounted, and resolves when the dialog closes. Once the dialog is on screen, the key is added to `client.openedDocuments`, which [clickwrap](#purchase-buttons-clickwrap) reports. The dialog's class names start with `oc-reader`.

Without the reader, `getDocument` returns the document as the customer would read it: `body_html`, `category`, `public_url`, and `versions` (every version in effect, newest first, with its languages):

```ts
const terms = await client.getDocument('terms', { language: 'en' })
for (const v of terms.versions) console.log(`v${v.version} from ${v.effective_at}: ${v.languages}`)

// The public web page, or null while the public link is off or the server has no OC_PUBLIC_URL.
const url = await client.documentUrl('terms')
```

A version that is not in effect, an archived document and an unknown key are `404 not_found`.

## Purchase buttons (clickwrap)

Each document has a `category`: `consent`, `contract` or `notice` (constants in `DocumentCategory`). Contracts (terms of use, a sales contract) and notices (a privacy notice) may be accepted by pressing a purchase button with the documents named next to it. Consent (for example marketing, KVKK explicit consent) never may: ask for it with `<ConsentGate>`. A document without a category counts as consent. The [clickwrap guide](./clickwrap) explains when to use it and what the evidence shows.

Your app draws the sentence next to the button, from the gate's pending contracts and notices, with each name as a link:

```tsx
import { clickwrapDocuments, ConsentRequiresExplicitError, type GateResult } from '@openconsentry/react'

function Paywall({ res }: { res: GateResult }) {
  // res is client.checkGate('paywall'); these are the documents the button accepts.
  const docs = clickwrapDocuments(res)

  async function subscribe() {
    try {
      await client.recordClickwrap(res, { actionLabel: 'Subscribe', surface: 'paywall' })
    } catch (e) {
      // e.documents need explicit consent: show them with <ConsentGate>, then check again.
      if (e instanceof ConsentRequiresExplicitError) return askForConsent(e.documents)
      throw e
    }
    await startPurchase()
  }

  return (
    <>
      <button onClick={() => void subscribe()}>Subscribe</button>
      {docs.length > 0 && (
        <p className="legal">
          By pressing Subscribe you agree to{' '}
          {docs.map((d, i) => (
            <span key={d.document}>
              {i > 0 && (i === docs.length - 1 ? ' and ' : ', ')}
              <a
                href={d.public_url ?? '#'}
                onClick={(e) => {
                  e.preventDefault()
                  // The exact text being accepted: the pending version, in its language.
                  void client.openDocument(d.document, { version: d.version, language: d.language })
                }}
              >
                {d.title}
              </a>
            </span>
          ))}
          .
        </p>
      )}
    </>
  )
}
```

To open the public page instead of the reader, use `d.public_url` (or `await client.documentUrl(d.document)`) when it is not `null`; the reader is the fallback, and only the reader counts the document as opened.

`recordClickwrap(res, { actionLabel, surface, language?, idempotencyKey?, metadata? })`:
- accepts the gate's pending contracts and notices (`clickwrapDocuments(res)`) and sends a `presentation`: `method: 'clickwrap'`, the button's `action_label` (at most 80 characters, exactly as shown), the `surface` (at most 40 characters of `a-z`, `0-9`, `_` and `-`) and `opened_documents`;
- with nothing to accept, sends nothing and returns an empty receipt;
- throws `ConsentRequiresExplicitError` (a `ConsentError` with `documents`, the keys) before sending anything when the gate also has pending consent documents (`explicitDocuments(res)`). The server's `422 consent_requires_explicit` is thrown as the same error.

`opened_documents` comes from `client.openedDocuments`: the documents opened with `openDocument` on this client object, in the order first opened. Only keys among the accepted documents are sent. If you show documents in your own reader, call `client.markDocumentOpened(key)` once one is on screen; `client.resetOpenedDocuments()` forgets them, for example when another person signs in.

`record` takes the same object for your own flows: `record({ ..., presentation: { method: 'explicit', surface: 'settings', opened_documents: ['terms'] } })`. Without `presentation`, none is sent.

## Related

- [Mobile apps](./mobile) for React Native.
- [Your own consent screen](./custom-ui) if `<ConsentGate>` does not fit your design.
- [Testing](./testing) for test keys and the Playwright example.
