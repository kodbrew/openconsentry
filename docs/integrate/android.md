# Android apps (Jetpack Compose)

How to add a consent gate to an Android app with `com.kodbrew:openconsentry-android`. It is for Android developers who already have a backend that knows who the signed-in user is.

## Install

```kotlin
// build.gradle.kts
dependencies {
    implementation("com.kodbrew:openconsentry-android:0.1.0")
}
```

Android 7.0 (API 24) or newer, Jetpack Compose, Kotlin 2.1 or newer. It brings the [Kotlin client](../sdk/kotlin) (`com.kodbrew:openconsentry`) and the `INTERNET` permission with it.

## 1. Get a token from your backend

An app must never contain a secret key (`oc_live_…` or `oc_test_…`): it can do everything in your workspace, and anyone can pull it out of an app file. Your own backend, which already knows who is signed in, issues a short-lived client token (`oc_ct_…`) for that user instead.

1. The app calls your backend's `/consent-token`, with the login it already uses for your other API calls (a session cookie or your own bearer token). This is not an OpenConsentry login.
2. Your backend checks that login, then calls OpenConsentry `POST /v1/client-tokens` with `{ "customer": "<user id>" }` and the secret key.
3. OpenConsentry returns the token, and your backend passes it to the app.
4. The app calls OpenConsentry with the token. It works for that one customer, for 15 minutes.

In Kotlin that is `createClientToken`, see [Kotlin and Java services](./kotlin#issue-client-tokens-for-apps); the Express version is:

```ts
app.post('/consent-token', requireLogin, async (req, res) => {
  const { token } = await oc.createClientToken(req.user.id)
  res.set('Cache-Control', 'no-store').json({ token })
})
```

The token names one customer and lasts 15 minutes by default (`OC_CLIENT_TOKEN_TTL`). Mobile apps send no browser origin, so the workspace's allowed origins do not limit them: **the token is the limit**. Issue one only for a user who is signed in, and take the customer from your backend's own sign-in, never from the request.

## 2. Create the client

```kotlin
import com.kodbrew.openconsentry.ConsentClient

val client = ConsentClient("https://consent.example.com") {
    // yourBackend is your app's existing login and API client, not part of OpenConsentry.
    // This suspend call does POST /consent-token with that login and returns the "token" field.
    yourBackend.consentToken()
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
| ![The gate in a light theme: two required documents, one read and accepted, and an optional one with a Read button](/screenshots/android-gate-light.webp) | ![The same gate in a dark theme](/screenshots/android-gate-dark.webp) | ![The gate with a blue accent colour](/screenshots/android-gate-accent.webp) |

| Reader, light | Reader, dark |
|---|---|
| ![The reader with the terms text, a reading progress bar and a Scroll to the end to accept button](/screenshots/android-reader-light.webp) | ![The reader in a dark theme, at the end, with Accept](/screenshots/android-reader-dark.webp) |

- Each pending document is a card with a **Read** button. The reader opens the text (full screen on a phone, a dialog from 600 dp) with a reading progress bar; **Accept** ticks the box and closes it.
- A box unlocks once its document was opened, or once its text was scrolled to the end when the gate requires that (see [Scrolling to the end](#scrolling-to-the-end)). Until then it shows a lock and the hint "Open and read the text to accept it."; a read document shows "✓ Read".
- Optional documents are unticked boxes that never block; an unticked one is recorded as declined.
- The footer says how many required documents are accepted ("1 of 2 required accepted"). **Continue** is enabled once every required box is ticked, and saves the decisions. Until then it is grey with an outline, whatever the accent.
- Web, mail and phone links in a text open in another app. Every other link is blocked.
- If a newer version took effect meanwhile, the gate shows it instead of passing.
- The state lives in a ViewModel of the screen, so rotation keeps the form. A new `client`, `gate`, `language` or `offerOptional` starts a new check.
- Every control is at least 48 dp tall and shows a 2 dp focus ring for a keyboard, switch or D-pad. Text sizes follow the system's.

## Theming

The gate and the reader use ten tokens: eight colours per mode, `cornerRadius` and a font. Set any of them in the panel (**Settings → Appearance**, for every app of the workspace) or in code. Per token, the value in code wins over the panel's, which wins over the default. The exception is `accent` with `accentForeground`, a pair: set `accent` in code without `accentForeground` and the SDK picks the text colour for your accent (white or Night `#0E1222`) instead of using the panel's. See [Theming the consent UI](./theming) for the tokens, their defaults and the derived colours.

In code, an `OpenConsentryTheme` goes to every gate and reader below it, or to one gate as `theme`:

```kotlin
import com.kodbrew.openconsentry.android.OpenConsentryColors
import com.kodbrew.openconsentry.android.OpenConsentryTheme

val brand = OpenConsentryTheme(
    light = OpenConsentryColors(accent = Color(0xFF2563EB)),
    dark = OpenConsentryColors(accent = Color(0xFF4C7EED), surface = Color(0xFF10162A)),
    cornerRadius = 12.dp,
)

OpenConsentryTheme(brand) {
    ConsentGate(client = client, gate = "signup") { SignupForm() }
}
```

- Light or dark follows `isSystemInDarkTheme()`; `OpenConsentryTheme(darkTheme = true)` (or `false`) fixes it. The gate does not use your `MaterialTheme`'s colours.
- Set only `accent` and the text on it is picked for you: white or Night (`#0E1222`), whichever contrasts more, even when the panel sets a foreground. A bright accent keeps its fill; links and the focus ring turn into a darker shade of it.
- `fontFamily = FontFamily(Font(R.font.inter))` uses a font of your app. When it is set, it wins over `fontFamilyName` and the panel's font name, which are then ignored; the reader's page, a web view, cannot use a `FontFamily` and shows the system font. Without it, `fontFamilyName = "Inter"` (or the panel's font name) is looked up as a font resource (`R.font.inter`; `"IBM Plex Sans"` finds `R.font.ibm_plex_sans`) or a system font. The SDK never downloads fonts: a name it cannot find falls back to the system font.
- Your colours are never changed. In a debuggable build, each failed contrast check logs one warning with the tag `OpenConsentry`, for example `[OpenConsentry] theme: accent_foreground on accent is 2.15:1, needs 4.5:1`, and so does a font it cannot find. Release builds stay silent. `brand.validate()` returns the failed checks, for an assertion in your tests.
- The old `accentColor` parameter is removed from `ConsentGate` and `DocumentReaderSheet`. Set `accent` in `theme` instead, for example `OpenConsentryTheme(light = OpenConsentryColors(accent = c), dark = OpenConsentryColors(accent = c))`.

## Scrolling to the end

By default a box unlocks as soon as its document was opened, and the reader's **Accept** works at once. When the gate's **Require scrolling to the end before accepting** is on in the panel, the reader says **Scroll to the end to accept** until the end of the text was reached, and only then **Accept**. With TalkBack on, reaching the last element counts as the end.

Your app decides in the end; `requireScrollToEnd` overrides the gate's setting for one screen:

```kotlin
ConsentGate(client = client, gate = "signup", requireScrollToEnd = true) { SignupForm() }
```

The gate records what happened with the decisions: `presentation` with `method` `explicit`, `opened_documents`, `scrolled_documents` (the documents read to the end) and `scroll_required` (the rule on this screen). The server stores it in the evidence; it does not enforce scrolling.

## Options

| Parameter | |
|---|---|
| `client`, `gate` | Required |
| `language` | Language of the texts; the workspace default when null |
| `labels` | `ConsentLabels.En` (default), `ConsentLabels.Tr`, or your own, for example `ConsentLabels.En.copy(submit = "Next")` |
| `theme` | Colours, corner radius and font, see [Theming](#theming). Default: `LocalOpenConsentryTheme.current` |
| `requireScrollToEnd` | `true` or `false` overrides the gate's scroll setting for this screen; `null` (default) follows it |
| `offerOptional` | Also offer optional documents when the gate already allows |
| `metadata` | A `JsonObject` stored with the decisions, for example `buildJsonObject { put("screen", "signup") }` |
| `onAllow(res, receipt)` | Called once the gate allows; `receipt` is set when decisions were just recorded |
| `onError(e)` | Called when the check or the save fails |
| `loading` | What to show while checking (default: the gate's title with placeholder cards) |
| `modifier` | Applied to the gate's frame. The gate draws edge to edge and pads itself for the system bars; in a `Scaffold`, use `Modifier.padding(innerPadding).consumeWindowInsets(innerPadding)` |

## Open a single document

To show one document outside the gate, for example from a settings screen, use a `DocumentReader`. It fetches the text with `getDocument` and shows it in the gate's reader, with only a **Close** button:

```kotlin
val reader = rememberDocumentReader(client, language = "en", onError = { e -> log.warn("document", e) })
DocumentReaderSheet(reader, labels = ConsentLabels.En) // once on the screen

TextButton(onClick = { reader.openDocument("terms") }) { Text("Terms of use") }
```

`openDocument(key, version?, language?)` shows the current version unless you pass one. The reader opens at once with a loading state; if the fetch fails it shows an error with **Try again**. From here it has only **Close**: no progress bar and no Accept. A document shown this way is added to `client.openedDocuments`, which clickwrap below sends. For a link to the document's public web page instead, `client.documentUrl("terms")` returns it, or null when its public link is off or the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL.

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
- When saving fails for a network or server error (a timeout, 429 or 5xx), the gate calls `onError` and keeps the form as it was, with the banner "Your answers were not saved. Try again." above **Continue**, which tries again. When the server refuses the decisions (for example `version_mismatch`), it calls `onError` and checks again, so it shows the documents now in effect.
- `onError` always gets a `ConsentException`, with `status`, `code`, `message` and `details`. An error answer has the server's code, for example `version_mismatch`. A failure with no answer has status 0 and the code `network`, `timeout` or `bad_response` (an answer that cannot be read, or larger than 16 MiB); a network failure or timeout keeps the original as `cause`. A 3xx answer is `redirect`: redirects are never followed. A token that does not start with `oc_ct_` is `invalid_token` and is never sent: only client tokens are accepted. An exception thrown by your token function is `token_provider`, with the original as `cause`.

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
