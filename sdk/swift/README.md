# OpenConsentry for Swift

> Swift Package Manager installs this package from [`kodbrew/openconsentry-swift`](https://github.com/kodbrew/openconsentry-swift), a read-only copy of [`sdk/swift`](https://github.com/kodbrew/openconsentry/tree/master/sdk/swift) in the OpenConsentry repository. Open issues and pull requests in [kodbrew/openconsentry](https://github.com/kodbrew/openconsentry).

A consent gate for iOS apps, using [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). It shows the documents a person still has to accept, each in a reader (full screen on phones, a modal on iPad), and shows its content only after the server answers `allow`.

Two libraries:
- **`OpenConsentry`**: the client. Foundation only.
- **`OpenConsentryUI`**: the SwiftUI `ConsentGate`.

Requires iOS 15+ (or macOS 12+) and Swift 5.10+ (Xcode 15.3 or later). No other dependencies.

## Install

In Xcode: **File > Add Package Dependencies…**, enter `https://github.com/kodbrew/openconsentry-swift`, and add `OpenConsentryUI` (it brings `OpenConsentry`).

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

In the app, the token closure calls your backend's `/consent-token` with that same login and returns the token:

```swift
import OpenConsentry

struct NoConsentToken: Error {}

let client = try ConsentClient(baseURL: URL(string: "https://consent.example.com")!) {
    var req = URLRequest(url: URL(string: "https://api.example.com/consent-token")!)
    req.httpMethod = "POST"
    // yourBackend is your app's existing login to its own backend, not part of OpenConsentry.
    req.setValue(await yourBackend.authHeader(), forHTTPHeaderField: "Authorization")
    let (data, res) = try await URLSession.shared.data(for: req)
    // Not signed in, or your backend failed: no token, so the gate stays closed.
    guard (res as? HTTPURLResponse)?.statusCode == 200 else { throw NoConsentToken() }
    struct Answer: Decodable { let token: String }
    return try JSONDecoder().decode(Answer.self, from: data).token
}
```

A token lasts 15 minutes. With a provider, an expired token is replaced once and the call retried, so you do not refresh anything yourself. Calls that need a token at the same time share one call of your provider, which has its own timeout (`tokenTimeout`, default 5 s). You can also pass a fixed token: `ConsentClient(baseURL:token:)`.

The client accepts only a client token: a token that does not start with `oc_ct_` (a secret key, say) fails as `ConsentError` `invalid_token` and is never sent.

**No backend?** Without one there is nothing to hold the secret key or to say who the user is, so the app cannot record acceptance: a recorded decision must be tied to a verified user. What you can do is show a document read-only. Turn on **Public link** for the document in the panel, then link to its public page (`https://<your server>/doc/<workspace>/<document>`, the `public_url` the API returns). Anyone can open that page without a token.

The base URL must use `https`: the initializer throws a `ConsentError` `invalid_base_url` for plain `http` unless the host is `localhost`, `127.0.0.1` or `::1`, or you pass `allowInsecureHttp: true`. Redirects are never followed: a 3xx answer fails as a `ConsentError` `redirect` and is not retried, so the token is never sent to another URL.

Mobile requests carry no browser origin, so the workspace's allowed origins don't apply to them. The client token alone limits what the app can do: one customer, for 15 minutes.

## Use

```swift
import OpenConsentryUI

struct SignupScreen: View {
    var body: some View {
        ConsentGate(client: client, gate: "signup", language: "tr", labels: .tr) {
            SignupForm()
        }
    }
}
```

## How the gate behaves

- **Reading unlocks the box.** Each document is a card with **Read**. The reader shows the text in a web view; **Accept** there ticks the box. Until then the box shows a lock and the hint "Open and read the text to accept it."
- **Reading to the end, when asked.** With the gate's panel setting, or `requireScrollToEnd: true`, a box unlocks only once the reader reached the end ("Scroll to the end to accept"). With VoiceOver, reaching the last element counts.
- **Optional documents never block.** They carry an **Optional** badge and are unticked boxes; an unticked one is recorded as declined.
- **Continue needs every required box.** The footer says "1 of 2 required accepted"; Continue is grey with an outline until all required boxes are ticked, and then saves the decisions with the documents opened and read to the end.
- **A failed save keeps the answers.** A banner says so and Continue tries again with the same idempotency key, as long as the request is the same; once anything in it changes, it takes a new key. When the save got no answer and only the presentation or metadata changed (another document opened, say), Continue first checks the gate: if the save did land, it is not recorded again. Changed decisions are always recorded.
- **Links open outside the app.** A tapped link in a text opens with the app's `openURL` (the system browser by default). The text runs no scripts of its own and loads nothing but its images; the web view keeps no data.
- **A document without text** says so, and its box can be ticked once it was opened.
- **Errors keep the gate closed.** They show a message with **Try again**, and the content stays hidden.
- **Leaving the screen stops the gate.** A check or a save still on its way is cancelled, so `onAllow` and `onError` are not called after the gate is gone.
- **New versions are caught.** If a newer version took effect meanwhile, the gate shows it instead of passing.

Parameters:
- **`language`**: language of the texts (default: the workspace's).
- **`labels`**: `.en` (default), `.tr`, or your own. Start from one and change what you need: `var l = ConsentLabels.en; l.submit = "Next"`.
- **`requireScrollToEnd`**: `true` or `false` to decide for this screen; `nil` (default) follows the gate's setting.
- **`loading`**: what to show while checking (default: the title with placeholder cards).
- **`onAllow`** and **`onError`**: callbacks. `onAllow` gets the receipt when decisions were just recorded.
- **`metadata`**: stored with the decisions, for example `["screen": "signup"]`.
- **`offerOptional`**: also offer optional documents when the gate already allows.

```swift
ConsentGate(
    client: client,
    gate: "signup",
    offerOptional: true,
    requireScrollToEnd: true,
    metadata: ["screen": "signup"],
    onAllow: { res, receipt in print("allowed", res.gate) },
    onError: { error in print("consent error", error) },
    loading: { ProgressView() }
) {
    SignupForm()
}
```

## Theming

Light or dark follows the view's colour scheme. Set the look with `.openConsentryTheme(_:)`:

```swift
ConsentGate(client: client, gate: "signup") { SignupForm() }
    .openConsentryTheme(OpenConsentryTheme(
        light: .init(accent: Color(red: 0x25 / 255, green: 0x63 / 255, blue: 0xEB / 255)),
        cornerRadius: 12,
        fontFamily: "IBM Plex Sans"
    ))
```

- Per mode (`light`, `dark`): `accent`, `accentForeground`, `background`, `surface`, `text`, `secondaryText`, `border`, `error`. Shared: `cornerRadius` (0 to 24, default 8) and `fontFamily` (a font the app bundles; nil is the system font). `OpenConsentryTheme(accent:)` sets one accent for both modes.
- Each value you leave unset falls through to the workspace's appearance from the panel, then to the defaults (Seal `#0E7A6D` light, `#3FB9A7` dark, system font). `accent` and `accentForeground` are a pair: set `accent` alone in code and the panel's `accent_foreground` is ignored; the label on your accent is computed (white or dark).
- Your colours are used as given; derived shades (pressed, links, focus ring, dividers) adapt to stay readable. Debug builds log one warning per failed contrast check and for a font the app lacks; release builds are silent. `theme.validate(.light)` returns the failed checks for your own tests.

The full guide: [Theming the consent UI](https://kodbrew.github.io/openconsentry/integrate/theming).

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

- `openDocument(_:version:language:)` shows the reader at once with a loading state and fetches the text with `client.getDocument(...)`. When the fetch fails, the reader shows the error with **Try again**. Closing the reader, or opening another document, cancels the fetch.
- Once the text is on screen, the key is added to `client.openedDocuments`. A purchase button sends these as evidence (below).
- `documentReaderSheet(_:labels:)` takes the same `labels` as `ConsentGate`, and the theme from `.openConsentryTheme(_:)`.

The client alone has `getDocument(_:version:language:)`, which returns the document with `bodyHtml`, `category`, `publicUrl` and `versions` (the versions in effect, newest first, with their languages), and `documentUrl(_:)`, which returns the document's public web page, or nil when its public link is off in the panel or the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL.

## Purchase buttons (clickwrap)

A purchase button can accept documents with its own tap: "By tapping Subscribe you agree to Terms of use and Privacy notice." This is clickwrap. Each document has a category, set in the panel:
- **`contract`** (terms of use, a sales contract) and **`notice`** (a privacy notice): may be accepted with a purchase button.
- **`consent`** (explicit consent, for example marketing or KVKK açık rıza): never. The person must decide about it on its own. A document whose category was never set counts as consent.

Your app draws the sentence and its links next to the button, in its own words and style. List `clickwrapDocuments(gate)`, the gate's required, pending contracts and notices; each link opens the document with `openDocument` (or its web page from `documentUrl`). When the button is tapped, call `recordClickwrap` with the same gate result:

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

- It accepts every document in `clickwrapDocuments(gate)` and sends a `presentation`: `method: "clickwrap"`, the button's `action_label`, the `surface`, and `opened_documents`, the keys of those documents the person opened in the reader in this session (`client.openedDocuments`). The evidence then reads, for example, "Clickwrap: 'Subscribe' on paywall. Terms of use opened; privacy notice not opened."
- When the gate also has pending `consent` documents (`explicitDocuments(gate)`), it throws a `ConsentError` with `requiresExplicitConsent` true and their keys in `documents`, and sends nothing. The server answers the same error (422 `consent_requires_explicit`) when the gate changed after your check, so one `catch` handles both.
- With nothing to accept, it sends nothing and returns an empty receipt.
- Pass the button's text exactly as shown (at most 80 characters) and a `surface` of at most 40 characters of `a-z`, `0-9`, `_` and `-`.
- `client.resetOpenedDocuments()` forgets the opened documents, for example when another person signs in on the same client. A reader you build yourself can call `client.markDocumentOpened(_:)`.

The full guide, with the evidence it stores: [Clickwrap](https://kodbrew.github.io/openconsentry/integrate/clickwrap). That page comes with the server release.

## The client alone

`ConsentClient` has:
- `checkGate(_:language:)`
- `record(gate:language:decisions:idempotencyKey:metadata:presentation:)`
- `recordClickwrap(gate:actionLabel:surface:language:idempotencyKey:metadata:)`
- `getDocument(_:version:language:)` and `documentUrl(_:)`
- `withdraw(document:idempotencyKey:metadata:)`
- `status()`

```swift
let res = try await client.checkGate("signup", language: "en")
if !isAllowed(res) {
    let decisions = res.pending.map {
        DecisionInput(document: $0.document, versionId: $0.versionId, sha256: $0.sha256, action: .accept)
    }
    let receipt = try await client.record(gate: "signup", language: res.language, decisions: decisions)
}
```

For SwiftUI previews and your own tests, `GateResult`, `ConsentDocument` and `Receipt.Event` have initializers with defaults:

```swift
let terms = ConsentDocument(document: "terms", category: .contract, versionId: "v3", title: "Terms of use")
let gate = GateResult(decision: .consentRequired, gate: "checkout", pending: [terms])
```

**Fail closed.** `isAllowed(res)` is true only for an explicit `allow`. Treat any thrown error, timeout or other answer as "not allowed".

Errors: every error is a `ConsentError` with `status`, `code`, `message` and `details`, except `CancellationError` when your task is cancelled.
- The server answered: `status` is the HTTP status and `code` the server's code, for example 409 `version_mismatch`.
- No usable answer: `status` is 0 and `code` is `network`, `timeout`, `bad_response` (a success that is not the expected JSON, or is larger than 16 MiB), `invalid_token`, `invalid_base_url` or `token_provider` (your token provider threw; its error is in `cause`).
- A redirect is never followed: `status` is the 3xx and `code` is `redirect`.
- `requiresExplicitConsent` is true for `consent_requires_explicit`, with the document keys in `documents`.

```swift
do {
    let res = try await client.checkGate("signup")
    if isAllowed(res) { /* go on */ }
} catch let e as ConsentError where e.status == 0 {
    // Offline or no answer: say so, and keep the gate closed.
} catch {
    // Anything else: keep the gate closed.
}
```

Requests time out after 5 s and are retried once on network errors, timeouts and 502/503/504; with a token provider, a 401 is retried once with a new token. A call makes at most two requests. An error your token provider throws is retried once only when it is a `URLError` (a network error or a timeout, which becomes a `ConsentError` `network` or `timeout`); any other error fails at once as a `ConsentError` `token_provider`. A cancelled task stops waiting for a token at once, while the provider call goes on for other calls that share it.

## License

Apache-2.0
