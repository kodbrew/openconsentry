# @openconsentry/react

A browser client and a `<ConsentGate>` component for [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). The gate shows the documents a customer still has to accept, and renders its children only after the server answers `allow`.

```sh
npm install @openconsentry/react
```

React 18 or newer.

## Get a client token from your backend

Your app must never contain a secret key (`oc_live_…` or `oc_test_…`). A secret key can do everything in your workspace, and anyone can pull it out of an app file or a web page. Instead, your own backend, which already knows who is signed in, asks OpenConsentry for a short-lived **client token** (`oc_ct_…`) for that user and hands it to the app. The token works for one customer and one mode, and expires after 15 minutes.

How the token gets to the app:

```text
1. App ──────────► Your backend       POST /consent-token  (the app's usual login)
2.                 Your backend ────► OpenConsentry        POST /v1/client-tokens  { "customer": "<user id>" }  (secret key)
3.                 Your backend ◄──── OpenConsentry        { "token": "oc_ct_…" }
4. App ◄────────── Your backend       { "token": "oc_ct_…" }
5. App ──────────► OpenConsentry      checks and records, using the client token
```

Step 1 is not an OpenConsentry login. It is whatever your app already uses to call your own backend (a session cookie, or your own bearer token), and your backend checks it as it does for any other route. The customer is the id of that signed-in user, taken on the server, never from the request.

Your backend, in Node (Express) with `@openconsentry/node`:

```ts
import { OpenConsentry } from '@openconsentry/node'

const oc = new OpenConsentry({ baseUrl: 'https://consent.example.com', apiKey: process.env.OPENCONSENTRY_KEY! }) // the secret key stays here

app.post('/consent-token', requireLogin, async (req, res) => {
  const { token } = await oc.createClientToken(req.user.id)
  res.set('Cache-Control', 'no-store').json({ token })
})
```

Or in Kotlin (Ktor) with `com.kodbrew:openconsentry`:

```kotlin
val oc = OpenConsentry("https://consent.example.com", System.getenv("OPENCONSENTRY_KEY")) // the secret key stays here

post("/consent-token") {
    val user = call.principal<UserIdPrincipal>() ?: return@post call.respond(HttpStatusCode.Unauthorized)
    val token = runCatching { oc.createClientToken(user.name).token }.getOrNull()
        ?: return@post call.respond(HttpStatusCode.BadGateway)
    call.response.header(HttpHeaders.CacheControl, "no-store")
    call.respondText("""{"token":"$token"}""", ContentType.Application.Json)
}
```

Any other language can call `POST /v1/client-tokens` itself; the Go SDK has `CreateClientToken` too.

In the browser, the `token` function calls your backend's `/consent-token` route (here `/api/consent-token`). The browser sends your site's own login with that request, for example its session cookie, and gets the token back:

```tsx
import { createBrowserClient, ConsentGate } from '@openconsentry/react'

const client = createBrowserClient({
  baseUrl: 'https://consent.example.com',
  // Your site's own login (for example its session cookie) goes along with this request to your backend.
  token: async () => {
    const r = await fetch('/api/consent-token', { method: 'POST' })
    if (!r.ok) throw new Error(`consent token: HTTP ${r.status}`) // signed out, or your backend failed
    return (await r.json()).token
  },
})

<ConsentGate client={client} gate="signup" language="tr">
  <SignupForm />
</ConsentGate>
```

Check the status of your backend's answer, as above: otherwise a signed-out user gets `Bearer undefined` and a puzzling 401.

A token lasts 15 minutes. When it expires, the SDK calls your `token` function again to get a new one, so you do not refresh anything yourself.

**No backend?** Without one there is nothing to hold the secret key or to say who the user is, so the app cannot record acceptance: a recorded decision must be tied to a verified user. What you can do is show a document read-only. Turn on **Public link** for the document in the panel, then link to its public page (`https://<your server>/doc/<workspace>/<document>`, the `public_url` the API returns). Anyone can open that page without a token.

Add your site's origin to the workspace's allowed origins in the panel.

## How the gate behaves

- **Read, then accept.** Each document is a card with a Read button that opens it in the reader: full screen under 600 px wide, a 760 px dialog from 600 px up. The card's box unlocks once the document was opened, or, when reading to the end is required, once the reader reached its end. The reader's Accept button ticks the box and closes.
- **Reading to the end is the app's choice.** The gate's "Require reading to the end" setting in the panel decides, and `requireScrollToEnd` overrides it for one screen. For a screen reader, reaching the last element of the text counts as the end.
- **Optional documents never block.** Documents such as marketing consent are unticked boxes. An unticked box is recorded as declined, and a declined version is not offered again.
- **Optional documents only appear with a required one.** They show only while a required document is pending. Pass `offerOptional` to also offer them when the gate already allows.
- **Errors keep the gate closed.** A failed check shows an error with Try again, and the children stay hidden. A failed save keeps the answers and shows "Your answers were not saved. Try again." above Continue.
- **A save is recorded once.** The form keeps one idempotency key while it is open: Continue after "not saved" sends the same answers with the same key, so a save that reached the server before the connection dropped is not recorded twice. If only the presentation or metadata changed in between, the gate is checked first: when the documents are no longer pending, the first save landed and counts; otherwise the request is sent with a new key. Changed decisions are a new choice and are always sent, with a new key.
- **New versions are caught.** If a newer version is published while the form is open, the gate shows it instead of passing.
- **Evidence.** The gate records with `presentation: { method: 'explicit', opened_documents, scrolled_documents, scroll_required }`: which documents were opened, which were read to the end, and whether that was required. Scroll evidence belongs to one gate session: reaching the end earlier in the same session still counts after the reader is reopened and closed early, and it never carries over a new gate, a reload or an app restart.

Props:
- **`labels`**: a partial override of the built-in labels, which follow `language`: `labelsTr` for `tr`, `labelsEn` otherwise. `labelsEn` and `labelsTr` are exported to start from.
- **`theme`**, **`colorScheme`**, **`unstyled`**: see [Theming](#theming).
- **`requireScrollToEnd`**: overrides the gate's setting for this screen.
- **`loading`**: what to show while checking, instead of the gate's own loading state.
- **`onAllow(res, receipt?)`** and **`onError(err)`**: callbacks.
- **`metadata`**: stored with the decisions.
- **`offerOptional`**: also offer optional documents when the gate already allows.
- **`className`**: for styling. Class names start with `oc-gate` (`oc-reader` for the reader).

## Theming

The gate and the reader take their colours, corner radius and font from three places, token by token: the `theme` prop, then the workspace's Appearance in the panel, then the OpenConsentry defaults. Every colour is `#RRGGBB`; set any subset per mode. `accent` and `accentForeground` go as a pair: the foreground is taken only from the place that set the accent in effect, or a higher one. If you set only `accent`, the Appearance's foreground is ignored and the label colour is chosen for your accent; if you set only `accentForeground`, it is used on the accent in effect.

```tsx
<ConsentGate
  client={client}
  gate="signup"
  theme={{
    light: { accent: '#2563EB' },
    dark: { accent: '#4C7EED', background: '#0B1020' },
    cornerRadius: 12,
    fontFamily: 'Inter', // a font your page already loads; never downloaded
  }}
  colorScheme="auto" // or 'light' / 'dark'
>
```

- Tokens per mode: `accent`, `accentForeground`, `background`, `surface`, `text`, `secondaryText`, `border`, `error`. Shared: `cornerRadius` (0 to 24) and `fontFamily` (`null` for the system font).
- Set only `accent` and the label colour on it is chosen for you. Link, focus-ring and disabled colours are derived so they keep their contrast; your colours are never changed.
- In development builds the gate logs one `console.warn` per failed contrast check (for example `[OpenConsentry] theme: accent_foreground on accent is 2.15:1, needs 4.5:1 (light)`) and when the page has not loaded `fontFamily`; then it falls back to the system font. Production builds stay silent. `validateTheme(theme)` from `@openconsentry/react/theme` returns the failed checks, for your own tests.
- `<DocumentReader>` takes the same `theme`, `colorScheme` and `unstyled`.
- The theme is applied as CSS custom properties on the root element, and the stylesheet is added to the page once at runtime (no CSS import or bundler loader needed; React 19 also renders it on the server). With a strict Content Security Policy, allow inline styles or use `unstyled`.
- `unstyled` renders the bare markup with the `oc-gate__…` and `oc-reader__…` class names and no styles, for apps that style it themselves.
- The resolver is exported on its own, without React, from `@openconsentry/react/theme` (`resolveTheme`, `mergeThemes`, `fromServerTheme`, `validateTheme`, `contrastRatio` and the rest), with `themeVariables`, `fontStack` and `consentStylesheet` for server rendering and shadow DOM. The package root exports only the types its props use.

More in the [theming guide](https://kodbrew.github.io/openconsentry/integrate/theming).

## Open a single document

Mount a `<DocumentReader>` once (for example next to your app's root), then open any document with the client:

```tsx
import { DocumentReader, labelsTr } from '@openconsentry/react'

<DocumentReader client={client} labels={labelsTr} />

await client.openDocument('terms') // resolves when the reader closes
```

`openDocument(key, { version?, language? })` fetches the document with `getDocument` and shows it in the SDK's reader, read-only, with a close button (`labels.close`) and no Accept button. The reader shows the loading, and a failed fetch with Try again; the promise still rejects when the fetch fails or no `<DocumentReader>` for this client is mounted. Once the text is on screen the key is added to `client.openedDocuments`.

- `getDocument(key, { version?, language? })`: the document with `body_html`, `category`, `public_url` and `versions` (every version in effect, newest first).
- `documentUrl(key)`: the document's public page, or `null` while its public link is off or the server has neither `OC_PUBLIC_URL` nor `OC_PUBLIC_DOCS_URL`.

## Purchase buttons (clickwrap)

A document's `category` is `consent`, `contract` or `notice` (`DocumentCategory`; none counts as consent). Contracts and notices may be accepted by pressing a purchase button with the documents named next to it; consent never may. Your app draws the sentence, from `clickwrapDocuments(res)`, with links that call `client.openDocument(d.document, { version: d.version, language: d.language })`, and records the press:

```ts
try {
  await client.recordClickwrap(res, { actionLabel: 'Subscribe', surface: 'paywall' })
} catch (e) {
  if (e instanceof ConsentRequiresExplicitError) return askForConsent(e.documents) // with ConsentGate
  throw e
}
```

- `recordClickwrap(res, { actionLabel, surface, language?, idempotencyKey?, metadata? })` accepts the gate's pending contracts and notices with a `presentation` (`method: 'clickwrap'`, `action_label`, `surface`, `opened_documents`). With nothing to accept it sends nothing and returns an empty receipt.
- It throws `ConsentRequiresExplicitError` (with `documents`) before sending anything when the gate also has pending consent documents (`explicitDocuments(res)`), and for the server's `422 consent_requires_explicit`.
- `opened_documents` are the accepted documents among `client.openedDocuments` (filled by `openDocument`). From your own reader, call `client.markDocumentOpened(key)`; `client.resetOpenedDocuments()` forgets them.
- `record` takes an optional `presentation` for your own flows; without it, none is sent.

The [web guide](https://kodbrew.github.io/openconsentry/integrate/web#purchase-buttons-clickwrap) has a full paywall example.

## The client alone

`createBrowserClient` also has:
- `checkGate`
- `record`
- `withdraw`
- `status`
- `getDocument`, `documentUrl`, `openDocument`
- `recordClickwrap`, `openedDocuments`, `markDocumentOpened`, `resetOpenedDocuments`

`isAllowed(res)` is true only for an explicit `allow`, and narrows `res` to an allowed result. `accepting(d)` and `declining(d)` build decisions for `record`.

Requests time out after 5 s (`timeoutMs`) and are retried once on network errors, timeouts and 502/503/504. Every failure is a `ConsentError`: with the server's `status` and `code`, or, without an answer, `status` 0 and `code` `network`, `timeout` or `bad_response` (a 2xx body that is not JSON); in a browser a redirect is never followed (`code` `redirect`; React Native's fetch follows it, see the React Native SDK). When `token` is a function, calls that need a token at the same time share one call of it, it has its own `timeoutMs`, and an expired token is replaced once; an error the function throws is passed on, and retried once only when it is a network error. A token that is not a client token (`oc_ct_…`) is refused with `code` `invalid_token`, so a secret key can never run in a browser.

## Your own UI

`@openconsentry/react/headless` has the gate and the reader without markup, the same hooks `ConsentGate`, `DocumentReader` and the React Native SDK use: `useConsentGate` (the check, the states and the recording, with one idempotency key per open form), `useConsentForm` (what was opened, read to the end and ticked; Continue), `useDocumentReaderHost` (what `openDocument` shows) and `useLate`. They have no DOM.

Changes are in the [CHANGELOG](https://github.com/kodbrew/openconsentry/blob/master/sdk/js/react/CHANGELOG.md).

## License

Apache-2.0
