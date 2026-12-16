# OpenConsentry for Swift

A consent gate for iOS apps, using [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). It shows the documents a person still has to accept, each in a full-screen reader, and shows its content only after the server answers `allow`.

Two libraries:
- **`OpenConsentry`**: the client. Foundation only.
- **`OpenConsentryUI`**: the SwiftUI `ConsentGate`.

Requires iOS 15+ (or macOS 12+) and Swift 5.9+. No other dependencies.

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

An app must never contain a secret key. Your backend issues a client token for the signed-in user (`POST /v1/client-tokens` with the secret key, or `createClientToken` in `@openconsentry/node`) and returns it to the app:

```ts
app.post('/consent-token', requireLogin, async (req, res) => {
  const { token } = await oc.createClientToken(req.user.id)
  res.set('Cache-Control', 'no-store').json({ token })
})
```

The app fetches it with its own login:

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

A token lasts 15 minutes. With a provider, an expired token is replaced once and the call retried. You can also pass a fixed token: `ConsentClient(baseURL:token:)`.

The base URL must use `https`: the initializer throws for plain `http` unless the host is `localhost`, `127.0.0.1` or `::1`, or you pass `allowInsecureHttp: true`. Redirects are never followed: a 3xx answer fails as a `ConsentError`, so the token is never sent to another URL.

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

- **Reading unlocks the box.** Each document is a card with **Read**. The reader shows the text in a web view; at the end, **Accept** ticks the box. The box can be ticked only after reading.
- **Optional documents never block.** They are unticked boxes; an unticked one is recorded as declined.
- **Continue needs every required box.** It is enabled once all required boxes are ticked, and then saves the decisions.
- **Links open outside the app.** Links in a text open in the system browser.
- **Errors keep the gate closed.** They show a message with **Try again**, and the content stays hidden.
- **New versions are caught.** If a newer version took effect meanwhile, the gate shows it instead of passing.

Parameters:
- **`language`**: language of the texts (default: the workspace's).
- **`labels`**: `.en` (default), `.tr`, or your own. Start from one and change what you need: `var l = ConsentLabels.en; l.submit = "Next"`.
- **`accentColor`**: colour of buttons, links and ticked boxes. Default `#1f4fd1` in light mode and the lighter tint `#7d9fff` in dark mode (at least 4.5:1 against dark surfaces: 5.49:1 on `#2c2c2e`, 7.44:1 on `#111111`). A colour you pass is used as given in both modes. Text on the accent is white or near-black, whichever has more contrast (at least 4.5:1 on both default accents).
- **`loading`**: what to show while checking (default: a spinner).
- **`onAllow`** and **`onError`**: callbacks. `onAllow` gets the receipt when decisions were just recorded.
- **`metadata`**: stored with the decisions, for example `["screen": "signup"]`.
- **`offerOptional`**: also offer optional documents when the gate already allows.

```swift
ConsentGate(
    client: client,
    gate: "signup",
    offerOptional: true,
    metadata: ["screen": "signup"],
    onAllow: { res, receipt in print("allowed", res.gate) },
    onError: { error in print("consent error", error) },
    loading: { ProgressView() }
) {
    SignupForm()
}
```

## Open a single document

`ConsentDocumentReader` opens one document in the gate's reader, read-only: the title, the text and **Close**, with the gate's accent and dark mode. Use it for a "Terms of use" link in settings, or next to a purchase button.

```swift
struct TermsLink: View {
    @StateObject private var reader: ConsentDocumentReader

    init(client: ConsentClient) {
        _reader = StateObject(wrappedValue: ConsentDocumentReader(client: client))
    }

    var body: some View {
        Button("Terms of use") {
            Task { try? await reader.openDocument("terms") }
        }
        .documentReaderSheet(reader, labels: .en)
    }
}
```

- `openDocument(_:version:language:)` fetches the text with `client.getDocument(...)` and then shows the sheet. When the fetch fails, no sheet opens and the error is thrown.
- Once the sheet is on screen, the key is added to `client.openedDocuments`. A purchase button sends these as evidence (below).
- `documentReaderSheet(_:labels:accentColor:)` takes the same `labels` (it uses `close`) and `accentColor` as `ConsentGate`.

The client alone has `getDocument(_:version:language:)`, which returns the document with `bodyHtml`, `category`, `publicUrl` and `versions` (the versions in effect, newest first, with their languages), and `documentUrl(_:)`, which returns the document's public web page, or nil when its public link is off in the panel or the server has no OC_PUBLIC_URL.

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
                        Task { try? await reader.openDocument(doc.document, version: doc.version, language: doc.language) }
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
        } catch let e as ConsentRequiresExplicitError {
            // e.documents need explicit consent: show them with ConsentGate first, then check the gate again.
            _ = e.documents
        } catch {
            // Fail closed: do not start the purchase.
        }
    }
}
```

- It accepts every document in `clickwrapDocuments(gate)` and sends a `presentation`: `method: "clickwrap"`, the button's `action_label`, the `surface`, and `opened_documents`, the keys of those documents the person opened in the reader in this session (`client.openedDocuments`). The evidence then reads, for example, "Clickwrap: 'Subscribe' on paywall. Terms of use opened; privacy notice not opened."
- When the gate also has pending `consent` documents (`explicitDocuments(gate)`), it throws `ConsentRequiresExplicitError` with their keys and sends nothing.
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

**Fail closed.** `isAllowed(res)` is true only for an explicit `allow`. Treat any thrown error, timeout or other answer as "not allowed".

Errors:
- A server error throws `ConsentError` with `status`, `code` (for example `version_mismatch`), `message` and `details`.
- A network error or a timeout throws `URLError`, as does an answer larger than 16 MiB (`.dataLengthExceedsMaximum`).

Requests time out after 5 s and are retried once on network errors, timeouts and 502/503/504. An expired token is replaced once. An error your token provider throws is retried once only when it is a `URLError` (a network error or a timeout); any other error is passed on at once.

## License

Apache-2.0
