# Mobile apps (React Native, Expo)

How to add a consent gate to a React Native or Expo app with `@openconsentry/react-native`. It is for mobile developers who already have a backend that knows who the signed-in user is.

::: info Example app
The repository has a working web example (`examples/signup`) but no Expo example app yet. The code below follows the package's README and source.
:::

## Install

Requires React Native 0.74 or newer and `react-native-webview` 13 or newer.

```sh
# React Native CLI
npm install @openconsentry/react-native react-native-webview

# Expo
npx expo install react-native-webview
npm install @openconsentry/react-native
```

`react-native-webview` shows each document's text in a reader. Expo Go includes it.
## 1. Get a token from your backend

An app must never contain a secret key. Your backend issues a client token for the signed-in user with `createClientToken` and returns it to the app. See [Backends](./backend) for the route; the Express version is:

```ts
app.post('/consent-token', requireLogin, async (req, res) => {
  const { token } = await oc.createClientToken(req.user.id)
  res.set('Cache-Control', 'no-store').json({ token })
})
```

The token names one customer and lasts 15 minutes by default (`OC_CLIENT_TOKEN_TTL`).

## 2. Wrap the screen

```tsx
import { createClient, ConsentGate, labelsEn } from '@openconsentry/react-native'

const client = createClient({
  baseUrl: 'https://consent.example.com',
  token: () =>
    fetch('https://api.example.com/consent-token', {
      method: 'POST',
      headers: { Authorization: `Bearer ${sessionToken()}` },
    })
      .then((r) => r.json())
      .then((j) => j.token),
})

export function SignupScreen() {
  return (
    <ConsentGate client={client} gate="signup" language="en" labels={labelsEn} accentColor="#1f4fd1">
      <SignupForm />
    </ConsentGate>
  )
}
```

`createClient` is `createBrowserClient` from `@openconsentry/react`, re-exported. When `token` is a function, an expired token is replaced once and the call retried. An error your function throws is passed on; it is retried once only when it is a network error or a timeout.

### How it behaves

- Each pending document is a card with **Read**. The reader opens the text in a full-screen modal with a WebView. At the end of the text, **Accept** ticks the box. A box can only be ticked after reading.
- Optional documents are unticked boxes that never block; an unticked one is recorded as declined.
- **Continue** is enabled once every required box is ticked, and saves the decisions.
- Links in a text open in the system browser.
- A failed check or save shows an error and **Try again**; the children stay hidden.
- If a newer version took effect meanwhile, the gate shows it instead of passing.

Props:

| Prop | |
|---|---|
| `client`, `gate` | Required |
| `language` | Language of the texts; the workspace default when omitted |
| `labels` | `labelsEn` (default), `labelsTr`, or a partial override |
| `accentColor` | Colour of buttons and ticked boxes |
| `loading` | What to show while checking |
| `onAllow(res, receipt?)`, `onError(err)` | Callbacks |
| `metadata` | Stored with the decisions |
| `offerOptional` | Also offer optional documents when the gate already allows |
| `style` | Style for the form |

## No origin on mobile

Browsers are limited to the workspace's allowed origins. Mobile apps send no origin, so that limit does not apply: **the token is the limit**. That is why tokens are short-lived, tied to one customer, and why your backend should only issue one for a user who is signed in.

## Check on the server too

An app can be modified, so check the gate in your backend before the step that matters (creating the order, enabling the feature). See [Backends](./backend).

```ts
const res = await oc.checkGate('signup', { customer: user.id }).catch(() => null)
if (!isAllowed(res)) return reply.code(409).send({ error: 'consent_required' })
```

## Open a single document

To show one document anywhere in the app, for example the terms from a settings screen, mount a `<DocumentReader>` once and call `client.openDocument`:

```tsx
import { DocumentReader, labelsTr } from '@openconsentry/react-native'

// Once, next to your navigator:
<DocumentReader client={client} labels={labelsTr} accentColor="#1f4fd1" />

// Anywhere:
<Pressable onPress={() => client.openDocument('terms').catch(showError)}>
  <Text>Kullanım koşulları</Text>
</Pressable>
```

`openDocument(key, { version?, language? })` fetches the document with `getDocument` and shows it in the gate's full-screen reader: the title, **Close** (`labels.close`) and the text, with no accept button. It rejects when the fetch fails (nothing is shown then) or when no `<DocumentReader>` for this client is mounted, and resolves when the reader closes. Once the reader is on screen, the key is added to `client.openedDocuments`, which [clickwrap](#purchase-buttons-clickwrap) reports.

Without the reader, `getDocument` returns the document as the customer would read it: `body_html`, `category`, `public_url`, and `versions` (every version in effect, newest first, with its languages):

```ts
const terms = await client.getDocument('terms', { language: 'en' })
const url = await client.documentUrl('terms') // the public web page, or null
```

`documentUrl` is `null` while the document's public link is off or the server has no `OC_PUBLIC_URL`.

## Purchase buttons (clickwrap)

Each document has a `category`: `consent`, `contract` or `notice` (constants in `DocumentCategory`). Contracts (terms of use, a sales contract) and notices (a privacy notice) may be accepted by tapping a purchase button with the documents named next to it. Consent (for example marketing, KVKK explicit consent) never may: ask for it with `ConsentGate`. A document without a category counts as consent. The [clickwrap guide](./clickwrap) explains when to use it and what the evidence shows.

Your app draws the sentence next to the button, from the gate's pending contracts and notices, with each name as a link:

```tsx
import { clickwrapDocuments, ConsentRequiresExplicitError, type GateResult } from '@openconsentry/react-native'
import { Pressable, Text, View } from 'react-native'

function Paywall({ res }: { res: GateResult }) {
  // res is client.checkGate('paywall'); these are the documents the button accepts.
  const docs = clickwrapDocuments(res)

  async function subscribe() {
    try {
      await client.recordClickwrap(res, { actionLabel: 'Subscribe', surface: 'paywall' })
    } catch (e) {
      // e.documents need explicit consent: show them with ConsentGate, then check again.
      if (e instanceof ConsentRequiresExplicitError) return askForConsent(e.documents)
      throw e
    }
    await startPurchase()
  }

  return (
    <View>
      <Pressable accessibilityRole="button" onPress={() => void subscribe()}>
        <Text>Subscribe</Text>
      </Pressable>
      {docs.length > 0 && (
        <Text style={{ fontSize: 13 }}>
          By tapping Subscribe you agree to{' '}
          {docs.map((d, i) => (
            <Text key={d.document}>
              {i > 0 && (i === docs.length - 1 ? ' and ' : ', ')}
              <Text
                accessibilityRole="link"
                style={{ textDecorationLine: 'underline' }}
                // The exact text being accepted: the pending version, in its language.
                onPress={() => void client.openDocument(d.document, { version: d.version, language: d.language })}
              >
                {d.title}
              </Text>
            </Text>
          ))}
          .
        </Text>
      )}
    </View>
  )
}
```

To open the public page in the browser instead, use `Linking.openURL(d.public_url)` when it is not `null`; only the SDK's reader counts the document as opened.

`recordClickwrap(res, { actionLabel, surface, language?, idempotencyKey?, metadata? })`:
- accepts the gate's pending contracts and notices (`clickwrapDocuments(res)`) and sends a `presentation`: `method: 'clickwrap'`, the button's `action_label` (at most 80 characters, exactly as shown), the `surface` (at most 40 characters of `a-z`, `0-9`, `_` and `-`) and `opened_documents`;
- with nothing to accept, sends nothing and returns an empty receipt;
- throws `ConsentRequiresExplicitError` (with `documents`, the keys) before sending anything when the gate also has pending consent documents (`explicitDocuments(res)`). The server's `422 consent_requires_explicit` is thrown as the same error.

`opened_documents` comes from `client.openedDocuments`: the documents opened with `openDocument` on this client object, in the order first opened. Only keys among the accepted documents are sent. If you show documents in your own reader, call `client.markDocumentOpened(key)` once one is on screen; `client.resetOpenedDocuments()` forgets them, for example when another person signs in.

## Without the component

`createClient` also gives you `checkGate`, `record`, `withdraw`, `status`, `getDocument` and `documentUrl`, so you can build your own screens. See [Your own consent screen](./custom-ui). Note that the HTML in `body_html` is sanitized by the server, but a React Native `Text` cannot render it; use a `WebView` as the package does.
