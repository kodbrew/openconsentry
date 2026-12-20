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

An app must never contain a secret key (`oc_live_…` or `oc_test_…`): it can do everything in your workspace, and anyone can pull it out of an app file. Your own backend, which already knows who is signed in, issues a short-lived client token (`oc_ct_…`) for that user instead.

1. The app calls your backend's `/consent-token`, with the login it already uses for your other API calls (a session cookie or your own bearer token). This is not an OpenConsentry login.
2. Your backend checks that login, then calls OpenConsentry `POST /v1/client-tokens` with `{ "customer": "<user id>" }` and the secret key.
3. OpenConsentry returns the token, and your backend passes it to the app.
4. The app calls OpenConsentry with the token. It works for that one customer, for 15 minutes.

See [Backends](./backend) for the route; the Express version is:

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
    <ConsentGate client={client} gate="signup" language="en" labels={labelsEn}>
      <SignupForm />
    </ConsentGate>
  )
}
```

`createClient` is `createBrowserClient` from `@openconsentry/react`, re-exported. When `token` is a function, an expired token is replaced once and the call retried. An error your function throws is passed on; it is retried once only when it is a network error or a timeout.

### How it behaves

- Each pending document is a card with **Read**. The reader shows the text in a WebView: full screen on phones, a 760-point modal on tablets (600 points wide and up), with a reading-progress bar.
- A document's box unlocks once the document was opened. When the gate requires reading to the end (a per-gate setting in the panel, or the `requireScrollToEnd` prop), it unlocks once the reader reached the end of the text instead; the reader's button reads "Scroll to the end to accept" until then. A screen reader that moves to the last element of the text reaches the end too, and hears that Accept is available.
- The reader's **Accept** ticks the box and closes; the card then shows "Read again" and a "✓ Read" mark.
- Optional documents are unticked boxes that never block; an unticked one is recorded as declined.
- **Continue** is enabled once every required box is ticked, and saves the decisions. Every save carries `presentation: { method: 'explicit', opened_documents, scrolled_documents, scroll_required }`.
- Links in a text open in the system browser.
- A failed check shows an error and **Try again**; the children stay hidden. A failed save keeps the answers and shows a banner above Continue.
- If a newer version took effect meanwhile, the gate shows it instead of passing.

Props:

| Prop | |
|---|---|
| `client`, `gate` | Required |
| `language` | Language of the texts; the workspace default when omitted |
| `labels` | A partial override of the built-in labels, which follow `language` (`labelsTr` for `tr`, `labelsEn` otherwise) |
| `theme`, `colorScheme` | Colours, corner radius and font; see [Theming](#theming) |
| `requireScrollToEnd` | Overrides the gate's "Require reading to the end" setting for this screen |
| `loading` | What to show while checking (default: skeleton cards after 150 ms) |
| `onAllow(res, receipt?)`, `onError(err)` | Callbacks |
| `metadata` | Stored with the decisions |
| `offerOptional` | Also offer optional documents when the gate already allows |
| `style` | Style for the form |

::: warning Changed in 0.2.0
Reading to the end used to be required for every document. It now follows the gate's setting in the panel (off by default), or the `requireScrollToEnd` prop; pass `requireScrollToEnd` to keep the old behaviour. The `error` label is now a title, with the hint in `errorMessage`. The Turkish Continue button now reads "Devam". `accentColor` was deprecated; it is removed in the next release, so set `light.accent` and `dark.accent` in `theme`.
:::

## Theming

The gate and the reader take each colour, the corner radius and the font from the first place that sets it: the `theme` prop, then a `ConsentThemeProvider` around them, then the workspace's **Appearance** in the panel (Settings), then the OpenConsentry defaults. The [theming guide](./theming) lists every token and the contrast rules.

```tsx
import { ConsentGate, ConsentThemeProvider, DocumentReader } from '@openconsentry/react-native'

const theme = {
  light: { accent: '#2563EB' },
  dark: { accent: '#4C7EED' },
  cornerRadius: 12,
  fontFamily: 'Inter', // must be a font your app already bundles
}

export function App() {
  return (
    <ConsentThemeProvider theme={theme} colorScheme="auto">
      <DocumentReader client={client} />
      <Navigator />
    </ConsentThemeProvider>
  )
}

// One screen that requires reading to the end, whatever the gate's setting:
<ConsentGate client={client} gate="checkout" requireScrollToEnd>
  <PayButton />
</ConsentGate>
```

- Colour tokens per mode (`#RRGGBB`): `accent`, `accentForeground`, `background`, `surface`, `text`, `secondaryText`, `border`, `error`. Set any subset; the rest fall through. With only `accent`, the label colour on it is chosen for you.
- `accent` and `accentForeground` go as a pair: the foreground is taken only from the place that set the accent in effect, or a higher one. If you set only `accent`, the Appearance's foreground is ignored and the label colour is chosen for your accent; if you set only `accentForeground`, it is used on the accent in effect.
- Link, focus-ring, pressed and disabled colours are derived from the tokens so they keep their contrast; your colours are never changed.
- `colorScheme` is `auto` (the system setting, `useColorScheme`), `light` or `dark`. A nested provider, or a `theme` prop on a component, wins token by token.
- OpenConsentry never downloads fonts. Use a font your app has loaded (for example with `expo-font`); React Native cannot tell whether a font exists, so the SDK does not check it.
- In development builds (`__DEV__`) each failed contrast check logs one `console.warn`; release builds stay silent. To assert it in your own tests: `expect(validateTheme(theme)).toEqual([])`.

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
<DocumentReader client={client} labels={labelsTr} />

// Anywhere:
<Pressable onPress={() => client.openDocument('terms').catch(showError)}>
  <Text>Kullanım koşulları</Text>
</Pressable>
```

`openDocument(key, { version?, language? })` fetches the document with `getDocument` and shows it in the gate's reader (full screen on phones, a modal on tablets): the title, **Close** (`labels.close`) and the text, with no accept button. While it fetches, the reader shows a loading state; a failed fetch shows an error with Try again. The call rejects when the fetch fails or when no `<DocumentReader>` for this client is mounted, and resolves when the reader closes. Once the reader is on screen, the key is added to `client.openedDocuments`, which [clickwrap](#purchase-buttons-clickwrap) reports.

Without the reader, `getDocument` returns the document as the customer would read it: `body_html`, `category`, `public_url`, and `versions` (every version in effect, newest first, with its languages):

```ts
const terms = await client.getDocument('terms', { language: 'en' })
const url = await client.documentUrl('terms') // the public web page, or null
```

`documentUrl` is `null` while the document's public link is off or the server has neither `OC_PUBLIC_URL` nor `OC_PUBLIC_DOCS_URL`.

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
