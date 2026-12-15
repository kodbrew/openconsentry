# @kodbrew/openconsentry-react

A browser client and a `<ConsentGate>` component for [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). The gate shows the documents a customer still has to accept, and renders its children only after the server answers `allow`.

```sh
npm install @kodbrew/openconsentry-react
```

React 18 or newer.

## Use

Your backend issues a client token for the signed-in user, using `@kodbrew/openconsentry-node` `createClientToken`. Never ship a secret key to the browser.

```tsx
import { createBrowserClient, ConsentGate, labelsTr } from '@kodbrew/openconsentry-react'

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
- **`className`**: for styling. Class names start with `oc-gate`.

## The client alone

`createBrowserClient` also has:
- `checkGate`
- `record`
- `withdraw`
- `status`

`isAllowed(res)` is true only for an explicit `allow`.

Requests time out after 5 s (`timeoutMs`) and are retried once on network errors and 502/503/504. When `token` is a function, an expired token is replaced once.

## License

Apache-2.0
