# @openconsentry/react-native

A consent gate for React Native and Expo apps, using [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). It shows the documents a person still has to accept, each in a full-screen reader, and renders its children only after the server answers `allow`.

```sh
npm install @openconsentry/react-native react-native-webview
# Expo:
npx expo install react-native-webview && npm install @openconsentry/react-native
```

Requires React Native 0.74+ and react-native-webview 13+. Expo Go includes react-native-webview.

## Use

Your backend issues a client token for the signed-in user with `@openconsentry/node` `createClientToken`. Never put a secret key in an app.

```tsx
import { createClient, ConsentGate, labelsTr } from '@openconsentry/react-native'

const client = createClient({
  baseUrl: 'https://consent.example.com',
  token: () => api.post('/consent-token').then((r) => r.data.token),
})

export function SignupScreen() {
  return (
    <ConsentGate client={client} gate="signup" language="tr" labels={labelsTr}>
      <SignupForm />
    </ConsentGate>
  )
}
```

Mobile requests carry no browser origin, so the workspace's allowed origins don't apply to them. The client token alone limits what the app can do: one customer, for 15 minutes.

## How the gate behaves

- **Reading unlocks the box.** Each document is a card with **Read**. The reader shows the text in a WebView; at the end, **Accept** ticks the box. The box can be ticked only after reading.
- **Optional documents never block.** They are unticked boxes; an unticked one is recorded as declined.
- **Continue needs every required box.** It is enabled once all required boxes are ticked, and then saves the decisions.
- **Links open outside the app.** Links in a text open in the system browser.
- **Errors keep the gate closed.** They show a message with **Try again**, and the children stay hidden.
- **New versions are caught.** If a newer version took effect meanwhile, the gate shows it instead of passing.

Props:
- **`labels`**: `labelsEn` (default), `labelsTr`, or your own override.
- **`accentColor`**: colour of buttons and ticked boxes.
- **`loading`**: what to show while checking.
- **`onAllow`** and **`onError`**: callbacks.
- **`metadata`**: stored with the decisions.
- **`offerOptional`**: also offer optional documents when the gate already allows.
- **`style`**: style for the form.

## Open a single document

Mount a `<DocumentReader>` once (for example next to your navigator; it takes `accentColor` like the gate), then open any document with the client:

```tsx
import { DocumentReader, labelsTr } from '@openconsentry/react-native'

<DocumentReader client={client} labels={labelsTr} />

await client.openDocument('terms') // resolves when the reader closes
```

`openDocument(key, { version?, language? })` fetches the document with `getDocument` and shows it in the SDK's reader, read-only, with a close button (`labels.close`). It rejects when the fetch fails or no `<DocumentReader>` for this client is mounted. Once the reader is on screen the key is added to `client.openedDocuments`.

- `getDocument(key, { version?, language? })`: the document with `body_html`, `category`, `public_url` and `versions` (every version in effect, newest first).
- `documentUrl(key)`: the document's public page, or `null` while its public link is off or the server has no `OC_PUBLIC_URL`.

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

`isAllowed(res)` is true only for an explicit `allow`. Requests time out after 5 s and are retried once on network errors and 502/503/504. An expired token is replaced once; an error your token function throws is passed on, and retried once only when it is a network error or a timeout.

## License

Apache-2.0
