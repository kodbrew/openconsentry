# Android apps (Jetpack Compose)

How to add a consent gate to an Android app with `com.kodbrew:openconsentry-android`. It is for Android developers who already have a backend that knows who the signed-in user is.

## Install

```kotlin
// build.gradle.kts
dependencies {
    implementation("com.kodbrew:openconsentry-android:0.1.0")
}
```

Android 7.0 (API 24) or newer, Jetpack Compose. It brings the [Kotlin client](../sdk/kotlin) (`com.kodbrew:openconsentry`) and the `INTERNET` permission with it.

## 1. Get a token from your backend

An app must never contain a secret key. Your backend issues a client token for the signed-in user and returns it to the app. In Kotlin that is `createClientToken`, see [Kotlin and Java services](./kotlin#issue-client-tokens-for-apps); the Express version is:

```ts
app.post('/consent-token', requireLogin, async (req, res) => {
  const { token } = await oc.createClientToken(req.user.id)
  res.set('Cache-Control', 'no-store').json({ token })
})
```

The token names one customer and lasts 15 minutes by default (`OC_CLIENT_TOKEN_TTL`). Mobile apps send no browser origin, so the workspace's allowed origins do not limit them: **the token is the limit**. Issue one only for a user who is signed in, and take the customer from your session.

## 2. Create the client

```kotlin
import com.kodbrew.openconsentry.ConsentClient

val client = ConsentClient("https://consent.example.com") {
    api.consentToken() // a suspend call to your backend's /consent-token
}
```

The function is called for the first request and again whenever the server answers 401 because the token expired; the request is then retried once. Keep one `ConsentClient` per signed-in user, for example in your DI graph or a ViewModel, not one per recomposition. Create a new one when the user signs out or changes.

## 3. Wrap the screen

```kotlin
import com.kodbrew.openconsentry.android.ConsentGate
import com.kodbrew.openconsentry.android.ConsentLabels

@Composable
fun SignupScreen(client: ConsentClient) {
    ConsentGate(client = client, gate = "signup", language = "en", labels = ConsentLabels.En) {
        SignupForm()
    }
}
```

`SignupForm()` is composed only after the server answers `allow`.

## What it looks like

| Light | Dark | Custom accent |
|---|---|---|
| ![The gate in a light theme: two required documents and one optional, each with a Read button](/screenshots/android-gate-light.webp) | ![The same gate in a dark theme](/screenshots/android-gate-dark.webp) | ![The gate with a teal accent colour](/screenshots/android-gate-accent.webp) |

| Reader, light | Reader, dark |
|---|---|
| ![The reader with the terms text and a Scroll to the end to accept button](/screenshots/android-reader-light.webp) | ![The reader in a dark theme](/screenshots/android-reader-dark.webp) |

- Each pending document is a card with a **Read** button. The reader opens the text full screen; at the end, **Accept** ticks the box. A box can only be ticked after reading.
- Optional documents are unticked boxes that never block; an unticked one is recorded as declined.
- **Continue** is enabled once every required box is ticked, and saves the decisions. Until then it is grey, whatever the accent.
- Web, mail and phone links in a text open in another app. Every other link is blocked.
- If a newer version took effect meanwhile, the gate shows it instead of passing.
- The state lives in a ViewModel of the screen, so rotation keeps the form. A new `client`, `gate`, `language` or `offerOptional` starts a new check.

## Colours and dark mode

The gate follows your `MaterialTheme`. It decides light or dark from the luminance of `MaterialTheme.colorScheme.surface`, not from the system setting, so a light Compose theme gets a light gate and a light reader even inside a dark Activity theme.

`accentColor` sets the colour of buttons, links and ticked boxes:

```kotlin
ConsentGate(client = client, gate = "signup", accentColor = Color(0xFF0F766E)) {
    SignupForm()
}
```

Without it, the accent is `#1f4fd1` in a light theme and the lighter `#7d9fff` in a dark one. A colour you pass is used as given in both. The text on buttons is white or near-black, whichever has more contrast with the accent.

A disabled button never uses the accent: it is `#e5e5ea` with `#636366` text in a light theme and `#3a3a3c` with `#aeaeb2` text in a dark one, so it cannot pass for an enabled button, even with a dark custom accent.

## Options

| Parameter | |
|---|---|
| `client`, `gate` | Required |
| `language` | Language of the texts; the workspace default when null |
| `labels` | `ConsentLabels.En` (default), `ConsentLabels.Tr`, or your own, for example `ConsentLabels.En.copy(submit = "Next")` |
| `accentColor` | See above |
| `offerOptional` | Also offer optional documents when the gate already allows |
| `metadata` | A `JsonObject` stored with the decisions, for example `buildJsonObject { put("screen", "signup") }` |
| `onAllow(res, receipt)` | Called once the gate allows; `receipt` is set when decisions were just recorded |
| `onError(e)` | Called when the check or the save fails |
| `loading` | What to show while checking (default: a spinner) |
| `modifier` | Applied to the form, the error message and the default spinner |

## Open a single document

To show one document outside the gate, for example from a settings screen, use a `DocumentReader`. It fetches the text with `getDocument` and shows it in the gate's reader, with only a **Close** button:

```kotlin
val reader = rememberDocumentReader(client, language = "en", onError = { e -> log.warn("document", e) })
DocumentReaderSheet(reader, labels = ConsentLabels.En) // once on the screen

TextButton(onClick = { reader.openDocument("terms") }) { Text("Terms of use") }
```

`openDocument(key, version?, language?)` shows the current version unless you pass one. A document shown this way is added to `client.openedDocuments`, which clickwrap below sends. For a link to the document's public web page instead, `client.documentUrl("terms")` returns it, or null when its public link is off or the server has no OC_PUBLIC_URL.

## Purchase buttons (clickwrap)

A document has a `category`: `consent`, `contract` or `notice`, set in the panel. Contracts (terms of use, a sales contract) and notices (a privacy notice) may be accepted by tapping a purchase button, with the documents named next to it. Consent (for example KVKK explicit consent, marketing) never may: it needs its own box, so ask for it with `ConsentGate` first.

Your paywall draws the sentence under the button. Make each document's name a link that calls `reader.openDocument`, and call `recordClickwrap` with the same gate result when the button is tapped:

```kotlin
val reader = rememberDocumentReader(client, language = "en")
DocumentReaderSheet(reader)

val docs = clickwrapDocuments(gate) // the gate's pending contracts and notices
val sentence = buildAnnotatedString {
    append("By tapping Subscribe you agree to ")
    docs.forEachIndexed { i, doc ->
        if (i > 0) append(if (i == docs.lastIndex) " and " else ", ")
        // The version and language shown, so the customer reads exactly what they accept.
        withLink(LinkAnnotation.Clickable(doc.document) { reader.openDocument(doc.document, doc.version, doc.language) }) {
            append(doc.title)
        }
    }
    append(".")
}

Button(onClick = {
    scope.launch {
        try {
            client.recordClickwrap(gate, actionLabel = "Subscribe", surface = "paywall")
            startPurchase()
        } catch (e: ConsentRequiresExplicitException) {
            // e.documents need explicit consent: show ConsentGate for that gate first
        }
    }
}) { Text("Subscribe") }
Text(sentence, style = MaterialTheme.typography.bodySmall)
```

| Paywall | Reader opened from it |
|---|---|
| ![A paywall with a Subscribe button and the line: By tapping Subscribe you agree to Terms of use and Privacy notice, with both names as links](/screenshots/android-paywall.webp) | ![The terms of use in the reader, with only a Close button](/screenshots/android-document.webp) |

- `recordClickwrap` accepts the gate's pending contracts and notices, and sends the button's label, the surface and, as `opened_documents`, those of them the customer opened with `reader.openDocument` on this client.
- It throws `ConsentRequiresExplicitException` before sending anything when the gate also has pending consent documents.
- For a web link instead of the reader, use `client.documentUrl(key)`; a document opened in the browser does not count as opened.

The same calls in the other SDKs: [names in each SDK](../guide/integrate#the-same-calls-in-each-sdk). The [clickwrap guide](https://kodbrew.github.io/openconsentry/integrate/clickwrap) covers when to use it and what the evidence shows. It comes with the server release that adds clickwrap.

## Plain http in development

The base URL must use `https`. `ConsentClient` throws an `IllegalArgumentException` for plain `http` unless the host is `localhost`, `127.0.0.1` or `::1`.

The emulator reaches your development machine at `10.0.2.2`, which is **not** covered by that exception. For a local server, pass `allowInsecureHttp = true`, in debug builds only:

```kotlin
val client = ConsentClient(
    baseUrl = if (BuildConfig.DEBUG) "http://10.0.2.2:8080" else "https://consent.example.com",
    allowInsecureHttp = BuildConfig.DEBUG, // never true in a release build
) { api.consentToken() }
```

Android also blocks cleartext traffic by default. Allow it for `10.0.2.2` in a debug-only network security config, for example `src/debug/res/xml/network_security_config.xml`:

```xml
<network-security-config>
    <domain-config cleartextTrafficPermitted="true">
        <domain includeSubdomains="false">10.0.2.2</domain>
    </domain-config>
</network-security-config>
```

and reference it with `android:networkSecurityConfig="@xml/network_security_config"` on `<application>` in `src/debug/AndroidManifest.xml`. Redirects are never followed.

## Errors and retries

- Each request times out after 5 seconds (`timeoutMillis` on `ConsentClient`). A dropped connection, a timeout or a 502/503/504 is retried once with the same idempotency key; a 4xx never is.
- When the check fails, the gate shows an error with **Try again** and calls `onError`. The content stays hidden.
- When saving fails, the gate calls `onError` and checks again, so it shows the documents now in effect, or the error with **Try again**.
- `onError` gets an `OpenConsentryException` (with `status` and `code`, for example `version_mismatch`) for an error answer, or an `IOException` for a network failure or timeout. An exception thrown by your token function is passed on too.

## Check on the server too

An app can be modified, so check the gate in your backend before the step that matters, for example before creating the account or the order:

```kotlin
val res = runCatching { oc.checkGate("signup", customer = user.id) }.getOrNull()
if (!isAllowed(res)) {
    // answer 409 consent_required, and do not create the account
}
```

See [Kotlin and Java services](./kotlin) or [Backends](./backend).

## Without the component

`ConsentClient` has `checkGate`, `record`, `withdraw`, `status`, `getDocument`, `documentUrl` and `recordClickwrap`, so you can build your own screen. See [In an app](./kotlin#in-an-app) and [Your own consent screen](./custom-ui). The text in `bodyHtml` is HTML that the server sanitized; show it in a `WebView` with JavaScript and network loads off, as the gate's reader does.

## Related

- [Android SDK](../sdk/android) for the reader's security settings and every parameter.
- [Kotlin and Java SDK](../sdk/kotlin) for the client calls.
- [Testing](./testing) for test keys.
