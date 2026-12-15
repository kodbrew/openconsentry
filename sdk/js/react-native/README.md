# @kodbrew/openconsentry-react-native

A consent gate for React Native and Expo apps, using [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). It shows the documents a person still has to accept, each in a full-screen reader, and renders its children only after the server answers `allow`.

```sh
npm install @kodbrew/openconsentry-react-native react-native-webview
# Expo:
npx expo install react-native-webview && npm install @kodbrew/openconsentry-react-native
```

Requires React Native 0.74+ and react-native-webview 13+. Expo Go includes react-native-webview.

## Use

Your backend issues a client token for the signed-in user with `@kodbrew/openconsentry-node` `createClientToken`. Never put a secret key in an app.

```tsx
import { createClient, ConsentGate, labelsTr } from '@kodbrew/openconsentry-react-native'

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

## The client alone

`createClient` has:
- `checkGate`
- `record`
- `withdraw`
- `status`

`isAllowed(res)` is true only for an explicit `allow`. Requests time out after 5 s and are retried once on network errors and 502/503/504. An expired token is replaced once.

## License

Apache-2.0
