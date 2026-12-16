# @openconsentry/react

A browser client and a `<ConsentGate>` component for [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). The gate shows the documents a customer still has to accept, and renders its children only after the server answers `allow`.

```sh
npm install @openconsentry/react
```

React 18 or newer.

## Use

Your backend issues a client token for the signed-in user, using `@openconsentry/node` `createClientToken`. Never ship a secret key to the browser.

```tsx
import { createBrowserClient, ConsentGate, labelsTr } from '@openconsentry/react'

const client = createBrowserClient({
  baseUrl: 'https://consent.example.com',
  token: () => fetch('/api/consent-token', { method: 'POST' }).then((r) => r.json()).then((j) => j.token),
})

<ConsentGate client={client} gate="signup" language="tr" labels={labelsTr}>
  <SignupForm />
</ConsentGate>
```

Add your site's origin to the workspace's allowed origins in the panel.

## How the gate behaves

- **Scroll to accept.** Each required document's box unlocks only after its text has been scrolled to the end.
- **Optional documents never block.** Documents such as marketing consent are unticked boxes. An unticked box is recorded as declined, and a declined version is not offered again.
- **Optional documents only appear with a required one.** They show only while a required document is pending. Pass `offerOptional` to also offer them when the gate already allows.
- **Errors keep the gate closed.** A failed check or save shows an error with a retry button, and the children stay hidden.
- **New versions are caught.** If a newer version is published while the form is open, the gate shows it instead of passing.

Props:
- **`labels`**: `labelsEn` (default), `labelsTr`, or your own partial override.
- **`loading`**: what to show while checking.
- **`onAllow(res, receipt?)`** and **`onError(err)`**: callbacks.
- **`metadata`**: stored with the decisions.
- **`className`**: for styling. Class names start with `oc-gate` (`oc-reader` for `DocumentReader`).

## Open a single document

Mount a `<DocumentReader>` once (for example next to your app's root), then open any document with the client:

```tsx
import { DocumentReader, labelsTr } from '@openconsentry/react'

<DocumentReader client={client} labels={labelsTr} />

await client.openDocument('terms') // resolves when the reader closes
```

`openDocument(key, { version?, language? })` fetches the document with `getDocument` and shows it in the SDK's reader, read-only, with a close button (`labels.close`). It rejects when the fetch fails or no `<DocumentReader>` for this client is mounted. Once the reader is on screen the key is added to `client.openedDocuments`.

- `getDocument(key, { version?, language? })`: the document with `body_html`, `category`, `public_url` and `versions` (every version in effect, newest first).
- `documentUrl(key)`: the document's public page, or `null` while its public link is off or the server has no `OC_PUBLIC_URL`.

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

`isAllowed(res)` is true only for an explicit `allow`.

Requests time out after 5 s (`timeoutMs`) and are retried once on network errors and 502/503/504. When `token` is a function, an expired token is replaced once; an error the function throws is passed on, and retried once only when it is a network error or a timeout.

## License

Apache-2.0
