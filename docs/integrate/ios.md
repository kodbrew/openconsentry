# iOS apps (SwiftUI)

How to add a consent gate to an iOS app with the Swift package `OpenConsentryUI`. It is for iOS developers who already have a backend that knows who the signed-in user is.

## Install

In Xcode: **File > Add Package Dependencies…**, enter `https://github.com/kodbrew/openconsentry-swift`, and add `OpenConsentryUI` to your app target. It brings `OpenConsentry`, the client.

In `Package.swift`:

```swift
dependencies: [
    .package(url: "https://github.com/kodbrew/openconsentry-swift", from: "0.1.0"),
],
targets: [
    .target(name: "MyApp", dependencies: [
        .product(name: "OpenConsentryUI", package: "openconsentry-swift"),
    ]),
]
```

iOS 15 or newer (macOS 12 for the client alone), Swift 5.9 or newer. No other dependencies.

## 1. Get a token from your backend

An app must never contain a secret key. Your backend issues a client token for the signed-in user and returns it to the app. With [`@openconsentry/node`](../sdk/node) in Express:

```ts
app.post('/consent-token', requireLogin, async (req, res) => {
  const { token } = await oc.createClientToken(req.user.id)
  res.set('Cache-Control', 'no-store').json({ token })
})
```

See [Backends](./backend) for other frameworks, or `POST /v1/client-tokens` in [Any language (HTTP)](./http#client-tokens). The token names one customer and lasts 15 minutes by default (`OC_CLIENT_TOKEN_TTL`). Mobile apps send no browser origin, so the workspace's allowed origins do not limit them: **the token is the limit**. Issue one only for a user who is signed in, and take the customer from your session.

## 2. Create the client

```swift
import OpenConsentry

let client = try ConsentClient(baseURL: URL(string: "https://consent.example.com")!) {
    var req = URLRequest(url: URL(string: "https://api.example.com/consent-token")!)
    req.httpMethod = "POST"
    req.setValue("Bearer \(await session.accessToken())", forHTTPHeaderField: "Authorization")
    let (data, _) = try await URLSession.shared.data(for: req)
    struct Answer: Decodable { let token: String }
    return try JSONDecoder().decode(Answer.self, from: data).token
}
```

The closure is called for the first request and again whenever the server answers 401 because the token expired; the request is then retried once. Keep one client per signed-in user, for example in an object your views share, and create a new one when the user signs out or changes.

## 3. Wrap the screen

```swift
import OpenConsentryUI

struct SignupScreen: View {
    let client: ConsentClient

    var body: some View {
        ConsentGate(client: client, gate: "signup", language: "en") {
            SignupForm()
        }
    }
}
```

`SignupForm()` is shown only after the server answers `allow`.

## What it looks like

| Light | Dark | Custom accent |
|---|---|---|
| ![The gate in light mode: two required documents and one optional, each with a Read button](/screenshots/ios-gate-light.webp) | ![The same gate in dark mode](/screenshots/ios-gate-dark.webp) | ![The gate with a teal accent colour](/screenshots/ios-gate-accent.webp) |

- Each pending document is a card with **Read**. The reader opens the text full screen; at the end, **Accept** ticks the box. A box can only be ticked after reading.
- Optional documents are unticked boxes that never block; an unticked one is recorded as declined.
- **Continue** is enabled once every required box is ticked, and saves the decisions.
- Web, mail and phone links in a text open outside the app. Every other link is blocked.
- If a newer version took effect meanwhile, the gate shows it instead of passing.

## Colours and dark mode

The gate follows the view's colour scheme. `accentColor` sets the colour of buttons, links and ticked boxes:

```swift
ConsentGate(client: client, gate: "signup", accentColor: Color(red: 0x0f / 255, green: 0x76 / 255, blue: 0x6e / 255)) {
    SignupForm()
}
```

Without it, the accent is `#1f4fd1` in light mode and the lighter `#7d9fff` in dark mode (`ConsentGateDefaults.accentColor` and `.accentColorDark`). A colour you pass is used as given in both modes. The text on buttons is white or near-black, whichever has more contrast with the accent.

## Options

| Parameter | |
|---|---|
| `client`, `gate` | Required |
| `language` | Language of the texts; the workspace default when nil |
| `labels` | `.en` (default), `.tr`, or your own: `var l = ConsentLabels.en; l.submit = "Next"` |
| `accentColor` | See above |
| `offerOptional` | Also offer optional documents when the gate already allows |
| `metadata` | Stored with the decisions, for example `["screen": "signup"]` |
| `onAllow(res, receipt)` | Called once the gate allows; `receipt` is set when decisions were just recorded |
| `onError(error)` | Called when the check or the save fails |
| `loading` | A view builder shown while checking (default: a spinner) |

## Plain http in development

The base URL must use `https`. The `ConsentClient` initializer throws `URLError(.appTransportSecurityRequiresSecureConnection)` for plain `http` unless the host is `localhost`, `127.0.0.1` or `::1`. The simulator shares your Mac's network, so `http://localhost:8080` works as is:

```swift
#if DEBUG
let base = URL(string: "http://localhost:8080")!
#else
let base = URL(string: "https://consent.example.com")!
#endif
let client = try ConsentClient(baseURL: base, tokenProvider: fetchConsentToken)
```

For a server on another host over `http`, for example your Mac's address seen from a phone, pass `allowInsecureHttp: true` in debug builds only. App Transport Security also blocks plain `http` to such a host, so the debug build needs an ATS exception for it too. Never ship either in a release build. Redirects are never followed: a 3xx answer fails as a `ConsentError`, so the token is never sent to another URL.

## Errors and retries

- Each request times out after 5 seconds (`timeout:` on the initializer). A network error, a timeout or a 502/503/504 is retried once with the same idempotency key; a 4xx never is.
- When the check fails, the gate shows an error with **Try again** and calls `onError`. The content stays hidden.
- When saving fails, the gate calls `onError` and checks again, so it shows the documents now in effect, or the error with **Try again**.
- `onError` gets a `ConsentError` (with `status`, `code`, for example `version_mismatch`, `message` and `details`) for an error answer, or a `URLError` for a network error, a timeout or an answer larger than 16 MiB. An error thrown by your token closure is passed on too.

## Check on the server too

An app can be modified, so check the gate in your backend before the step that matters, for example before creating the account or the order. See [Backends](./backend):

```ts
const res = await oc.checkGate('signup', { customer: user.id }).catch(() => null)
if (!isAllowed(res)) return reply.code(409).send({ error: 'consent_required' })
```

## Without the component

`ConsentClient` has `checkGate(_:language:)`, `record(gate:language:decisions:idempotencyKey:metadata:)`, `withdraw(document:idempotencyKey:metadata:)` and `status()`, so you can build your own screen:

```swift
let res = try await client.checkGate("signup", language: "en")
if !isAllowed(res) {
    // Show res.pending; after the person accepted them:
    let decisions = res.pending.map {
        DecisionInput(document: $0.document, versionId: $0.versionId, sha256: $0.sha256, action: .accept)
    }
    _ = try await client.record(gate: "signup", language: res.language, decisions: decisions)
}
```

Treat any thrown error as "not allowed". The text in `bodyHtml` is HTML that the server sanitized; show it in a `WKWebView` that opens links outside the app, as the gate's reader does. See [Your own consent screen](./custom-ui).

## Related

- [Swift SDK](../sdk/swift) for the package README.
- [Mobile apps](./mobile) for React Native.
- [Testing](./testing) for test keys.
