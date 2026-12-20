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

iOS 15 or newer (macOS 12 for the client alone), Swift 5.10 or newer (Xcode 15.3). No other dependencies.

## 1. Get a token from your backend

An app must never contain a secret key (`oc_live_…` or `oc_test_…`): it can do everything in your workspace, and anyone can pull it out of an app file. Your own backend, which already knows who is signed in, issues a short-lived client token (`oc_ct_…`) for that user instead.

1. The app calls your backend's `/consent-token`, with the login it already uses for your other API calls (a session cookie or your own bearer token). This is not an OpenConsentry login.
2. Your backend checks that login, then calls OpenConsentry `POST /v1/client-tokens` with `{ "customer": "<user id>" }` and the secret key.
3. OpenConsentry returns the token, and your backend passes it to the app.
4. The app calls OpenConsentry with the token. It works for that one customer, for 15 minutes.

Your backend route, with [`@openconsentry/node`](../sdk/node) in Express (Kotlin and Go work the same way, see [Backends](./backend) and [Kotlin and Java services](./kotlin#issue-client-tokens-for-apps)):

```ts
app.post('/consent-token', requireLogin, async (req, res) => {
  const { token } = await oc.createClientToken(req.user.id)
  res.set('Cache-Control', 'no-store').json({ token })
})
```

See [Backends](./backend) for other frameworks, or `POST /v1/client-tokens` in [Any language (HTTP)](./http#client-tokens). The token names one customer and lasts 15 minutes by default (`OC_CLIENT_TOKEN_TTL`). Mobile apps send no browser origin, so the workspace's allowed origins do not limit them: **the token is the limit**. Issue one only for a user who is signed in, and take the customer from your backend's own sign-in, never from the request.

## 2. Create the client

```swift
import OpenConsentry

let client = try ConsentClient(baseURL: URL(string: "https://consent.example.com")!) {
    var req = URLRequest(url: URL(string: "https://api.example.com/consent-token")!)
    req.httpMethod = "POST"
    // yourBackend is your app's existing login to its own backend, not part of OpenConsentry.
    req.setValue(await yourBackend.authHeader(), forHTTPHeaderField: "Authorization")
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
| ![The gate in light mode: two required documents, one read and accepted, and an optional one with a Read button](/screenshots/ios-gate-light.webp) | ![The same gate in dark mode](/screenshots/ios-gate-dark.webp) | ![The gate with a blue accent colour](/screenshots/ios-gate-accent.webp) |

- Each pending document is a card with a **Read** button that opens the reader: full screen on phones, a 760 pt modal on iPad and other wide windows. **Accept** in the reader ticks the box and closes it.
- Until its box unlocks (once the document was opened, or once its text was scrolled to the end when the gate requires that), the box shows a lock and the hint "Open and read the text to accept it."; then the card shows **Read again** and a "✓ Read" mark.
- Optional documents carry an **Optional** badge and are unticked boxes that never block; an unticked one is recorded as declined.
- The footer says how many required documents are accepted ("1 of 2 required accepted"). **Continue** is grey with an outline until every required box is ticked, and saves the decisions. If saving fails, a banner says so and **Continue** tries again.
- Loading shows the title with placeholder cards; a failed check shows **Try again**.
- Web, mail and phone links in a text open outside the app. Every other link is blocked.
- If a newer version took effect meanwhile, the gate shows it instead of passing.

## Theming

The gate and the reader follow the view's colour scheme. Set their look with `.openConsentryTheme(_:)` anywhere above them:

```swift
ConsentGate(client: client, gate: "signup") {
    SignupForm()
}
.openConsentryTheme(OpenConsentryTheme(
    light: .init(accent: Color(red: 0x25 / 255, green: 0x63 / 255, blue: 0xEB / 255)),
    dark: .init(accent: Color(red: 0x60 / 255, green: 0x8F / 255, blue: 0xF5 / 255)),
    cornerRadius: 12,
    fontFamily: "IBM Plex Sans"
))
```

- Per mode: `accent`, `accentForeground`, `background`, `surface`, `text`, `secondaryText`, `border` and `error`; shared: `cornerRadius` (0 to 24, default 8) and `fontFamily`. `OpenConsentryTheme(accent:)` sets the same accent in both modes.
- Each value you leave unset falls through to the workspace's appearance (panel → Settings → Appearance), then to the OpenConsentry defaults (Seal `#0E7A6D` in light mode, `#3FB9A7` in dark mode, and the system font).
- `accent` and `accentForeground` go together: the label colour is taken only from where the accent came from (or from your code). Set `accent` alone in code and the panel's label colour is not used; the SDK picks white or dark for your accent instead.
- Your colours are used as given. The shades derived from them adapt: with only `accent` set, the label on it is white or dark, whichever contrasts more; links and the focus ring get darker or lighter until they are readable.
- `fontFamily` must be a font your app bundles; the SDK never downloads fonts. A family the app does not have falls back to the system font. Sizes follow Dynamic Type.
- In debug builds, each failed contrast check and a missing font log one warning (`[OpenConsentry] theme: accent_foreground on accent 2.15:1 < 4.5:1`). Nothing is refused, and release builds stay silent. `theme.validate(.light)` returns the failed checks, so you can assert them in your own tests.
- The old `accentColor:` parameter is removed from `ConsentGate` and `documentReaderSheet`. Use `.openConsentryTheme(OpenConsentryTheme(accent: color))`.

The tokens, the derived colours and the panel setting are described in the [theming guide](./theming).

## Reading to the end

By default a box unlocks once its document was opened. With the gate's **Require scrolling to the end** setting in the panel, it unlocks only once the reader reached the end of the text; the reader's button reads "Scroll to the end to accept" until then. A screen can decide for itself:

```swift
ConsentGate(client: client, gate: "signup", requireScrollToEnd: true) {
    SignupForm()
}
```

`nil` (the default) follows the gate's setting. With VoiceOver, reaching the last element of the text counts as the end. The gate records, with the decisions, which documents were opened, which were read to the end and whether that was required.

## Options

| Parameter | |
|---|---|
| `client`, `gate` | Required |
| `language` | Language of the texts; the workspace default when nil |
| `labels` | `.en` (default), `.tr`, or your own: `var l = ConsentLabels.en; l.submit = "Next"` |
| `offerOptional` | Also offer optional documents when the gate already allows |
| `requireScrollToEnd` | See above; nil follows the gate's setting |
| `metadata` | Stored with the decisions, for example `["screen": "signup"]` |
| `onAllow(res, receipt)` | Called once the gate allows; `receipt` is set when decisions were just recorded |
| `onError(error)` | Called when the check or the save fails |
| `loading` | A view builder shown while checking (default: the title with placeholder cards) |

## Open a single document

`ConsentDocumentReader` opens one document in the gate's reader, read-only: the title, the text and **Close**, with the gate's theme and dark mode. Use it for a "Terms of use" link in settings, or next to a purchase button.

```swift
struct TermsLink: View {
    @StateObject private var reader: ConsentDocumentReader

    init(client: ConsentClient) {
        _reader = StateObject(wrappedValue: ConsentDocumentReader(client: client))
    }

    var body: some View {
        Button("Terms of use") {
            reader.openDocument("terms")
        }
        .documentReaderSheet(reader, labels: .en)
    }
}
```

- `openDocument(_:version:language:)` shows the reader at once with a loading state and fetches the text with `client.getDocument(...)`. When the fetch fails, the reader shows the error with **Try again**. The call is not `async` and does not throw.
- Once the text is on screen, the key is added to `client.openedDocuments`. A purchase button sends these as evidence (below).
- `documentReaderSheet(_:labels:)` takes the same `labels` as `ConsentGate` and the theme from `.openConsentryTheme(_:)`.

The client alone has `getDocument(_:version:language:)`, which returns the document with `bodyHtml`, `category`, `publicUrl` and `versions` (the versions in effect, newest first, with their languages), and `documentUrl(_:)`, which returns the document's public web page, or nil when its public link is off in the panel or the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL.

## Purchase buttons (clickwrap)

A purchase button can accept documents with its own tap: "By tapping Subscribe you agree to Terms of use and Privacy notice." This is clickwrap. Each document has a category, set in the panel:
- **`contract`** (terms of use, a sales contract) and **`notice`** (a privacy notice): may be accepted with a purchase button.
- **`consent`** (explicit consent, for example marketing or KVKK açık rıza): never. The person must decide about it on its own. A document whose category was never set counts as consent.

Your app draws the sentence and its links next to the button, in its own words and style. List `clickwrapDocuments(gate)`, the gate's required, pending contracts and notices; each link opens the document with `reader.openDocument(_:version:language:)` (or its web page from `client.documentUrl(_:)`). When the button is tapped, call `recordClickwrap` with the same gate result:

```swift
struct Paywall: View {
    let client: ConsentClient
    let gate: GateResult // from client.checkGate("checkout")
    @StateObject private var reader: ConsentDocumentReader

    init(client: ConsentClient, gate: GateResult) {
        self.client = client
        self.gate = gate
        _reader = StateObject(wrappedValue: ConsentDocumentReader(client: client))
    }

    var body: some View {
        let docs = clickwrapDocuments(gate) // pending contracts and notices
        VStack(spacing: 8) {
            Button("Subscribe") { Task { await subscribe() } }
            if !docs.isEmpty {
                Text(sentence(docs))
                    .font(.footnote)
                    .foregroundColor(.secondary)
                    .environment(\.openURL, OpenURLAction { url in
                        guard let i = Int(url.absoluteString.dropFirst(4)), docs.indices.contains(i) else { return .systemAction }
                        let doc = docs[i]
                        reader.openDocument(doc.document, version: doc.version, language: doc.language)
                        return .handled
                    })
            }
        }
        .documentReaderSheet(reader)
    }

    /// "By tapping Subscribe you agree to Terms of use and Privacy notice."
    func sentence(_ docs: [ConsentDocument]) -> AttributedString {
        var s = AttributedString("By tapping Subscribe you agree to ")
        for (i, doc) in docs.enumerated() {
            if i > 0 { s += AttributedString(i == docs.count - 1 ? " and " : ", ") }
            var link = AttributedString(doc.title)
            link.link = URL(string: "doc:\(i)")
            s += link
        }
        return s + AttributedString(".")
    }

    func subscribe() async {
        do {
            _ = try await client.recordClickwrap(gate: gate, actionLabel: "Subscribe", surface: "paywall")
            // Now start the purchase.
        } catch let e as ConsentError where e.requiresExplicitConsent {
            // e.documents need explicit consent: show them with ConsentGate first, then check the gate again.
            _ = e.documents
        } catch {
            // Fail closed: do not start the purchase.
        }
    }
}
```

| Paywall | Document opened from it |
|---|---|
| ![A paywall with a Subscribe button and the line: By tapping Subscribe you agree to Terms of Use and Privacy Notice, with both names as links](/screenshots/ios-paywall.webp) | ![The terms of use in the reader sheet, with only a Close button](/screenshots/ios-document.webp) |

- It accepts every document in `clickwrapDocuments(gate)` and sends a `presentation`: `method: "clickwrap"`, the button's `action_label`, the `surface`, and `opened_documents`, the keys of those documents the person opened in the reader in this session (`client.openedDocuments`). The evidence then reads, for example, "Clickwrap: 'Subscribe' on paywall. Terms of use opened; privacy notice not opened."
- When the gate also has pending `consent` documents (`explicitDocuments(gate)`), it throws a `ConsentError` with `requiresExplicitConsent` (code `consent_requires_explicit`) and their keys in `documents`, and sends nothing.
- With nothing to accept, it sends nothing and returns an empty receipt.
- Pass the button's text exactly as shown (at most 80 characters) and a `surface` of at most 40 characters of `a-z`, `0-9`, `_` and `-`.
- `client.resetOpenedDocuments()` forgets the opened documents, for example when another person signs in on the same client. A reader you build yourself can call `client.markDocumentOpened(_:)`.

The full guide, with the evidence it stores: [Clickwrap](https://kodbrew.github.io/openconsentry/integrate/clickwrap). That page comes with the server release.

## Plain http in development

The base URL must use `https`. The `ConsentClient` initializer throws a `ConsentError` with code `invalid_base_url` for plain `http` unless the host is `localhost`, `127.0.0.1` or `::1`. The simulator shares your Mac's network, so `http://localhost:8080` works as is:

```swift
#if DEBUG
let base = URL(string: "http://localhost:8080")!
#else
let base = URL(string: "https://consent.example.com")!
#endif
let client = try ConsentClient(baseURL: base, tokenProvider: fetchConsentToken)
```

For a server on another host over `http`, for example your Mac's address seen from a phone, pass `allowInsecureHttp: true` in debug builds only. App Transport Security also blocks plain `http` to such a host, so the debug build needs an ATS exception for it too. Never ship either in a release build. Redirects are never followed: a 3xx answer fails as a `ConsentError` with code `redirect`, so the token is never sent to another URL.

## Errors and retries

- Each request times out after 5 seconds (`timeout:` on the initializer). A network error, a timeout or a 502/503/504 is retried once with the same idempotency key; a 4xx never is.
- When the check fails, the gate shows an error with **Try again** and calls `onError`. The content stays hidden.
- When saving fails, the gate calls `onError` and checks again, so it shows the documents now in effect, or the error with **Try again**.
- `onError` always gets a `ConsentError`, with `status`, `code`, `message` and `details`. An error answer has the server's code, for example `version_mismatch`. A failure with no answer has status 0 and the code `network`, `timeout` or `bad_response` (an answer that cannot be read, or larger than 16 MiB). A 3xx answer is `redirect`. A token that does not start with `oc_ct_` is `invalid_token` and is never sent: only client tokens are accepted. An error thrown by your token closure is `token_provider`, with the error as `cause`; it is retried once only when it is a `URLError`, and any other fails at once. When your task is cancelled, the client throws `CancellationError`.

## Check on the server too

An app can be modified, so check the gate in your backend before the step that matters, for example before creating the account or the order. See [Backends](./backend):

```ts
const res = await oc.checkGate('signup', { customer: user.id }).catch(() => null)
if (!isAllowed(res)) return reply.code(409).send({ error: 'consent_required' })
```

## Without the component

`ConsentClient` has `checkGate(_:language:)`, `record(gate:language:decisions:idempotencyKey:metadata:presentation:)`, `recordClickwrap(gate:actionLabel:surface:language:idempotencyKey:metadata:)`, `getDocument(_:version:language:)`, `documentUrl(_:)`, `withdraw(document:idempotencyKey:metadata:)` and `status()`, so you can build your own screen:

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
