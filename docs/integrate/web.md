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
  token: async () => {
    const r = await fetch('/api/consent-token', { method: 'POST' })
    if (!r.ok) throw new Error(`consent token: HTTP ${r.status}`) // signed out, or your backend failed
    return (await r.json()).token
  },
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

When `token` is a function, the client calls it when it needs a token (calls at the same time share one call, with its own timeout) and, if the server answers 401 because the token expired, fetches a new one once and retries. An error your function throws is passed on; it is retried once only when it is a network error, like a request. A token that does not start with `oc_ct_` is refused, so a secret key never runs in the browser.

### What the gate does

- It asks the server, and renders its children only after `allow`.
- It shows each pending document as a card with a **Read** button. The button opens the document in the reader: full screen under 600 px wide, a 760 px dialog from 600 px up, with a reading-progress bar. Focus stays inside the reader, Escape closes it, and focus returns to the Read button.
- A document's box unlocks once the document was opened. When the gate requires reading to the end (a per-gate setting in the panel, or the `requireScrollToEnd` prop), it unlocks once the reader reached the end of the text instead; the reader's button reads "Scroll to the end to accept" until then. For a screen reader, reaching the last element of the text counts as the end.
- The reader's **Accept** ticks the box and closes; the card then shows "Read again" and a "✓ Read" mark.
- Optional documents are unticked boxes that never block. An unticked box is recorded as a decline.
- A failed check shows an error with Try again; the children stay hidden. A failed save keeps the answers and shows a banner above Continue.
- If a newer version takes effect while the form is open, it shows that version instead.
- Every save carries the evidence of how the documents were shown: `presentation: { method: 'explicit', opened_documents, scrolled_documents, scroll_required }`.

Props: `client`, `gate`, `language`, `labels` (`labelsEn`, `labelsTr` or a partial override), `theme`, `colorScheme`, `unstyled`, `requireScrollToEnd`, `loading`, `onAllow(res, receipt?)`, `onError(err)`, `metadata`, `offerOptional`, `className`. Full list in the [React SDK](../sdk/react).

::: warning Changed in 0.2.0
Earlier versions showed each text in an inline scroll box. The gate now uses the Read button and the reader, like the mobile SDKs, and records a presentation with every save. If your tests scrolled `.oc-gate__body`, open the reader instead (see `examples/signup/e2e/gate.spec.js`). The Turkish Continue button now reads "Devam".
:::

## Theming

The gate and the reader take each colour, the corner radius and the font from the first place that sets it: the `theme` prop, then the workspace's **Appearance** in the panel (Settings), then the OpenConsentry defaults. The [theming guide](./theming) lists every token and the contrast rules.

```tsx
<ConsentGate
  client={client}
  gate="checkout"
  theme={{
    light: { accent: '#2563EB' },
    dark: { accent: '#4C7EED' },
    cornerRadius: 12,
    fontFamily: 'Inter', // must already be loaded by your page
  }}
  colorScheme="auto" // follows prefers-color-scheme; or 'light' / 'dark'
  requireScrollToEnd // this screen requires reading to the end, whatever the gate's setting
>
  <PayButton />
</ConsentGate>
```

- Colour tokens per mode (`#RRGGBB`): `accent`, `accentForeground`, `background`, `surface`, `text`, `secondaryText`, `border`, `error`. Set any subset; the rest fall through. With only `accent`, the label colour on it is chosen for you.
- `accent` and `accentForeground` go as a pair: the foreground is taken only from the place that set the accent in effect, or a higher one. If you set only `accent`, the Appearance's foreground is ignored and the label colour is chosen for your accent; if you set only `accentForeground`, it is used on the accent in effect.
- Link, focus-ring, pressed and disabled colours are derived from the tokens so they keep their contrast; your colours are never changed.
- OpenConsentry never downloads fonts. If the page has not loaded `fontFamily`, the system font is used.
- In development builds each failed contrast check, and a font the page lacks, logs one `console.warn`. Production builds stay silent. To assert it in your own tests: `expect(validateTheme(theme)).toEqual([])`, with `validateTheme` from `@openconsentry/react/theme`.
- The theme is set as CSS custom properties on the gate's root, and the stylesheet is added once at runtime, so no CSS import is needed (React 19 renders it on the server too). With a strict Content Security Policy, allow inline styles, or pass `unstyled` and style the `oc-gate__…` and `oc-reader__…` class names yourself.
- `<DocumentReader>` takes the same `theme`, `colorScheme` and `unstyled`.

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

`openDocument(key, { version?, language? })` fetches the document with `getDocument` and shows it in the reader: the title, the version and language, the text and a close button (`labels.close`), with no accept button and no progress bar. The reader shows the loading, and a failed fetch with Try again. The promise rejects when the fetch fails or when no `<DocumentReader>` for this client is mounted, and resolves when the dialog closes. Once the dialog is on screen, the key is added to `client.openedDocuments`, which [clickwrap](#purchase-buttons-clickwrap) reports. The dialog's class names start with `oc-reader`.

Without the reader, `getDocument` returns the document as the customer would read it: `body_html`, `category`, `public_url`, and `versions` (every version in effect, newest first, with its languages):

```ts
const terms = await client.getDocument('terms', { language: 'en' })
for (const v of terms.versions) console.log(`v${v.version} from ${v.effective_at}: ${v.languages}`)

// The public web page, or null while the public link is off or the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL.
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
