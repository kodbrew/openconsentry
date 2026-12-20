# @openconsentry/react-native

A consent gate for React Native and Expo apps, using [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). It shows the documents a person still has to accept, each in a reader, and renders its children only after the server answers `allow`.

```sh
npm install @openconsentry/react-native react-native-webview
# Expo:
npx expo install react-native-webview && npm install @openconsentry/react-native
```

Requires React Native 0.74+ and react-native-webview 13+. Expo Go includes react-native-webview.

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

In the app, the `token` function calls your backend's `/consent-token` with that same login and returns the token:

```tsx
import { createClient, ConsentGate } from '@openconsentry/react-native'

const client = createClient({
  baseUrl: 'https://consent.example.com',
  token: async () => {
    const r = await fetch('https://api.example.com/consent-token', {
      method: 'POST',
      // yourBackend is your app's existing login to its own backend, not part of OpenConsentry.
      headers: { Authorization: yourBackend.authHeader() },
    })
    if (!r.ok) throw new Error(`consent token: HTTP ${r.status}`) // signed out, or your backend failed
    return (await r.json()).token
  },
})

export function SignupScreen() {
  return (
    <ConsentGate client={client} gate="signup" language="tr">
      <SignupForm />
    </ConsentGate>
  )
}
```

A token lasts 15 minutes. When it expires, the SDK calls your `token` function again to get a new one, so you do not refresh anything yourself.

**No backend?** Without one there is nothing to hold the secret key or to say who the user is, so the app cannot record acceptance: a recorded decision must be tied to a verified user. What you can do is show a document read-only. Turn on **Public link** for the document in the panel, then link to its public page (`https://<your server>/doc/<workspace>/<document>`, the `public_url` the API returns). Anyone can open that page without a token.

Mobile requests carry no browser origin, so the workspace's allowed origins don't apply to them. The client token alone limits what the app can do: one customer, for 15 minutes.

## How the gate behaves

- **Reading unlocks the box.** Each document is a card with **Read**. The reader shows the text in a WebView, full screen on phones and as a 760-point modal on tablets, with a reading-progress bar. Its **Accept** ticks the box.
- **Reading to the end is the app's choice.** By default a box unlocks once its document was opened. When the gate requires reading to the end (a per-gate setting in the panel, or the `requireScrollToEnd` prop), it unlocks once the reader reached the end; until then the reader's button reads "Scroll to the end to accept". A screen reader that moves to the last element reaches the end too.
- **Optional documents never block.** They are unticked boxes; an unticked one is recorded as declined.
- **Continue needs every required box.** It is enabled once all required boxes are ticked, and then saves the decisions with `presentation: { method: 'explicit', opened_documents, scrolled_documents, scroll_required }`. Scroll evidence belongs to one gate session: reaching the end earlier in the same session still counts after the reader is reopened and closed early, and it never carries over a new gate, a reload or an app restart.
- **Links open outside the app.** Links in a text open in the system browser.
- **Errors keep the gate closed.** A failed check shows a message with **Try again**, and the children stay hidden. A failed save keeps the answers and shows a banner.
- **A save is recorded once.** The form keeps one idempotency key while it is open: Continue after a failed save sends the same answers with the same key, so a save that reached the server before the connection dropped is not recorded twice. If only the presentation or metadata changed in between, the gate is checked first: when the documents are no longer pending, the first save landed and counts; otherwise the request is sent with a new key. Changed decisions are a new choice and are always sent, with a new key.
- **New versions are caught.** If a newer version took effect meanwhile, the gate shows it instead of passing.

Props:
- **`labels`**: a partial override of the built-in labels, which follow `language`: `labelsTr` for `tr`, `labelsEn` otherwise.
- **`theme`** and **`colorScheme`**: see Theming below.
- **`requireScrollToEnd`**: overrides the gate's "Require reading to the end" setting for this screen.
- **`loading`**: what to show while checking (default: skeleton cards after 150 ms).
- **`onAllow`** and **`onError`**: callbacks.
- **`metadata`**: stored with the decisions.
- **`offerOptional`**: also offer optional documents when the gate already allows.
- **`style`**: style for the form.

## Theming

Each colour, the corner radius and the font come from the first place that sets them: the `theme` prop, a `ConsentThemeProvider`, the workspace's **Appearance** in the panel, then the defaults. The [theming guide](https://kodbrew.github.io/openconsentry/integrate/theming) lists every token.

```tsx
import { ConsentThemeProvider } from '@openconsentry/react-native'

<ConsentThemeProvider
  theme={{ light: { accent: '#2563EB' }, dark: { accent: '#4C7EED' }, cornerRadius: 12, fontFamily: 'Inter' }}
  colorScheme="auto" // the system setting; or 'light' / 'dark'
>
  <App />
</ConsentThemeProvider>
```

- Tokens per mode (`#RRGGBB`): `accent`, `accentForeground`, `background`, `surface`, `text`, `secondaryText`, `border`, `error`. With only `accent`, the label colour on it is chosen for you; link, focus, pressed and disabled colours are derived.
- `accent` and `accentForeground` go as a pair: the foreground is taken only from the place that set the accent in effect, or a higher one. If you set only `accent`, the Appearance's foreground is ignored and the label colour is chosen for your accent; if you set only `accentForeground`, it is used on the accent in effect.
- `fontFamily` must be a font your app already loads; the SDK never downloads fonts.
- In `__DEV__` builds each failed contrast check logs one `console.warn`. `validateTheme(theme)` returns the failed checks for your own tests.
- The resolver is shared with the web SDK: `resolveTheme`, `mergeThemes`, `fromServerTheme`, `contrastRatio` and `validateTheme` are exported.

## Open a single document

Mount a `<DocumentReader>` once (for example next to your navigator; it takes `theme` and `colorScheme` like the gate), then open any document with the client:

```tsx
import { DocumentReader, labelsTr } from '@openconsentry/react-native'

<DocumentReader client={client} labels={labelsTr} />

await client.openDocument('terms') // resolves when the reader closes
```

`openDocument(key, { version?, language? })` fetches the document with `getDocument` and shows it in the SDK's reader, read-only, with a close button (`labels.close`). While it fetches, the reader shows a loading state, and a failed fetch shows an error with Try again. The call rejects when the fetch fails or no `<DocumentReader>` for this client is mounted. Once the reader is on screen the key is added to `client.openedDocuments`.

- `getDocument(key, { version?, language? })`: the document with `body_html`, `category`, `public_url` and `versions` (every version in effect, newest first).
- `documentUrl(key)`: the document's public page, or `null` while its public link is off or the server has neither `OC_PUBLIC_URL` nor `OC_PUBLIC_DOCS_URL`.

## Purchase buttons (clickwrap)

A document's `category` is `consent`, `contract` or `notice` (`DocumentCategory`; none counts as consent). Contracts and notices may be accepted by tapping a purchase button with the documents named next to it; consent never may. Your app draws the sentence, from `clickwrapDocuments(res)`, with links that call `client.openDocument(d.document, { version: d.version, language: d.language })`, and records the press:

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

The [mobile guide](https://kodbrew.github.io/openconsentry/integrate/mobile#purchase-buttons-clickwrap) has a full paywall example.

## The client alone

`createClient` has:
- `checkGate`
- `record`
- `withdraw`
- `status`
- `getDocument`, `documentUrl`, `openDocument`
- `recordClickwrap`, `openedDocuments`, `markDocumentOpened`, `resetOpenedDocuments`

`isAllowed(res)` is true only for an explicit `allow`, and narrows `res` to an allowed result. `accepting(d)` and `declining(d)` build decisions for `record`. The client's types are `Client` and `ClientOptions` (also exported under the web SDK's names, `BrowserClient` and `BrowserClientOptions`).

Requests time out after 5 s (`timeoutMs`) and are retried once on network errors, timeouts and 502/503/504. Every failure is a `ConsentError`: with the server's `status` and `code`, or, without an answer, `status` 0 and `code` `network`, `timeout` or `bad_response` (a 2xx body that is not JSON); React Native's fetch ignores `redirect: 'manual'`, so a redirect is followed by the native stack: at worst the short-lived client token goes to the redirect's target. Point `baseUrl` at the final address. When `token` is a function, calls that need a token at the same time share one call of it, it has its own `timeoutMs`, and an expired token is replaced once; an error the function throws is passed on, and retried once only when it is a network error. A token that is not a client token (`oc_ct_…`) is refused with `code` `invalid_token`, so a secret key can never run in an app.

The gate's logic without UI is in `@openconsentry/react/headless`, for a UI of your own. Changes are in the [CHANGELOG](https://github.com/kodbrew/openconsentry/blob/master/sdk/js/react-native/CHANGELOG.md).

## License

Apache-2.0
