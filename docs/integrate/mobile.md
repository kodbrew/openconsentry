# Mobile apps (React Native, Expo)

How to add a consent gate to a React Native or Expo app with `@kodbrew/openconsentry-react-native`. It is for mobile developers who already have a backend that knows who the signed-in user is.

::: info Example app
The repository has a working web example (`examples/signup`) but no Expo example app yet. The code below follows the package's README and source.
:::

## Install

Requires React Native 0.74 or newer and `react-native-webview` 13 or newer.

```sh
# React Native CLI
npm install @kodbrew/openconsentry-react-native react-native-webview

# Expo
npx expo install react-native-webview
npm install @kodbrew/openconsentry-react-native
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
import { createClient, ConsentGate, labelsEn } from '@kodbrew/openconsentry-react-native'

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

`createClient` is `createBrowserClient` from `@kodbrew/openconsentry-react`, re-exported. When `token` is a function, an expired token is replaced once and the call retried.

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

## Without the component

`createClient` also gives you `checkGate`, `record`, `withdraw` and `status`, so you can build your own screens. See [Your own consent screen](./custom-ui). Note that the HTML in `body_html` is sanitized by the server, but a React Native `Text` cannot render it; use a `WebView` as the package does.
