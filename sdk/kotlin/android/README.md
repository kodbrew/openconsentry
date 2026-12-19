# OpenConsentry for Android

A consent gate for Jetpack Compose apps, using [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). It shows the documents a person still has to accept, each in a reader (full screen on a phone, a dialog from 600 dp), and shows its content only after the server answers `allow`.

```kotlin
// build.gradle.kts
dependencies {
    implementation("com.kodbrew:openconsentry-android:0.1.0")
}
```

Requirements:
- Android 7.0 (API 24) or newer, and `compileSdk` 36 or newer;
- Kotlin 2.1 or newer;
- Jetpack Compose 1.11 (Compose BOM 2026.06.01) or newer.

It brings the [Kotlin/JVM SDK](https://kodbrew.github.io/openconsentry/sdk/kotlin) (`com.kodbrew:openconsentry`) with it, and the `INTERNET` permission.

## Get a client token from your backend

Your app must never contain a secret key (`oc_live_…` or `oc_test_…`); `ConsentClient` refuses any token that does not start with `oc_ct_`. Your own backend, which already knows who is signed in, asks OpenConsentry for a short-lived **client token** (`oc_ct_…`) for that user with the secret key, and hands it to the app. The token works for one customer and one mode, and expires after 15 minutes. The backend route, in Node or Kotlin, is in the [Kotlin/JVM SDK guide](https://kodbrew.github.io/openconsentry/sdk/kotlin#in-an-app).

In the app, the function you give `ConsentClient` calls your backend's `/consent-token` with that same login and returns the token:

```kotlin
import com.kodbrew.openconsentry.ConsentClient
import com.kodbrew.openconsentry.android.ConsentGate
import com.kodbrew.openconsentry.android.ConsentLabels

val client = ConsentClient("https://consent.example.com") {
    // yourBackend is your app's existing API client (Retrofit here), not part of OpenConsentry:
    // POST /consent-token with the app's usual login.
    val res = yourBackend.consentToken()
    if (!res.isSuccessful) throw IOException("consent token: HTTP ${res.code()}")
    checkNotNull(res.body()).token
}

@Composable
fun SignupScreen() {
    ConsentGate(client = client, gate = "signup", language = "tr", labels = ConsentLabels.Tr) {
        SignupForm()
    }
}
```

Make the function throw when your backend answers an error, as above: the gate then shows its error with **Try again**, instead of sending a broken token. A token lasts 15 minutes. When it expires (the server answers 401), the client calls your function again to get a new one and retries once, so you do not refresh anything yourself.

**No backend?** Without one there is nothing to hold the secret key or to say who the user is, so the app cannot record acceptance: a recorded decision must be tied to a verified user. What you can do is show a document read-only. Turn on **Public link** for the document in the panel, then link to its public page (`https://<your server>/doc/<workspace>/<document>`, the `public_url` the API returns). Anyone can open that page without a token.

Keep one `ConsentClient` per signed-in user, for example in your DI graph or a ViewModel. Never create it inside a composable: every new client starts a new check, so `ConsentGate(client = ConsentClient(…))` checks again on every recomposition. Mobile requests carry no browser origin, so the workspace's allowed origins don't apply to them. The client token alone limits what the app can do: one customer, for 15 minutes.

## Plain http in development

The base URL must use `https`. The core allows plain `http` only for `localhost`, `127.0.0.1` and `::1`. The emulator's host alias **`10.0.2.2` is not covered by that exception**, so a server on your development machine needs `allowInsecureHttp = true` on the `ConsentClient`, which `ConsentGate` takes as built:

```kotlin
val client = ConsentClient(
    baseUrl = if (BuildConfig.DEBUG) "http://10.0.2.2:8080" else "https://consent.example.com",
    allowInsecureHttp = BuildConfig.DEBUG, // never true in a release build
) { api.consentToken() }
```

A cleartext request also needs the app to allow it: a debug-only `network_security_config` with `cleartextTrafficPermitted="true"` for `10.0.2.2`, or `android:usesCleartextTraffic="true"` in a debug manifest. Redirects are never followed.

## How the gate behaves

- **Reading unlocks the box.** Each document is a card with a **Read** button. The reader shows the text in a WebView with a reading progress bar; **Accept** ticks the box and closes it. The box unlocks once the document was opened, or once its text was scrolled to the end when the gate requires that (see [Scrolling to the end](#scrolling-to-the-end)). A locked box shows a lock and a hint, a read document a "✓ Read" mark, and the footer says how many required documents are accepted, so no state depends on colour alone.
- **Optional documents never block.** They are unticked boxes; an unticked one is recorded as declined.
- **Continue needs every required box.** It is enabled once all required boxes are ticked, and then saves the decisions.
- **Links open outside the app.** Web, mail and phone links in a text open in another app. The reader never navigates; every other link is blocked.
- **Errors keep the gate closed.** A failed check shows a message with **Try again**, and the content stays hidden. A save that fails for a network or server error keeps the form as it was, with a banner above **Continue**, which tries again.
- **New versions are caught.** If a newer version took effect meanwhile, the gate shows it instead of passing.
- **Rotation keeps the form.** The state lives in a ViewModel of the screen. A new `client`, `gate`, `language` or `offerOptional` starts a new check, and an answer still on its way for the old one is dropped. A gate that leaves the composition (`if (show) ConsentGate(…)`, navigating away) drops its state and what it still runs, so `onAllow` never comes late. During a rotation the old screen's `onAllow` is never called: an allow that comes in meanwhile goes to the new screen's `onAllow`, once, and a gate the new screen no longer shows is dropped with the screen.
- **A failed save is never recorded twice.** **Continue** after a failed save sends the same request with the same idempotency key; any change in between takes a new one. When the save got no answer and only the presentation or metadata changed (an opened document, say), Continue first checks the gate: if the save did land, it is not recorded again. Changed decisions (a box) are always recorded.

Parameters:
- **`labels`**: `ConsentLabels.En` (default), `ConsentLabels.Tr`, or your own, for example `ConsentLabels.En.copy(submit = "Next")`.
- **`language`**: language of the texts (default: the workspace's).
- **`theme`**: colours, corner radius and font, see [Theming](#theming). Default: `LocalOpenConsentryTheme.current`.
- **`requireScrollToEnd`**: `true` or `false` overrides the gate's setting for this screen; `null` (default) follows it.
- **`loading`**: what to show while checking (default: the gate's title with placeholder cards).
- **`onAllow`** and **`onError`**: callbacks. `onAllow` gets the gate's answer and, when decisions were just recorded, the receipt. `onError` gets a `ConsentException` (see [Errors](https://kodbrew.github.io/openconsentry/sdk/kotlin#errors)).
- **`metadata`**: a `JsonObject` stored with the decisions, for example `buildJsonObject { put("screen", "signup") }`.
- **`offerOptional`**: also offer optional documents when the gate already allows.
- **`modifier`**: applied to the gate's frame (form, loading and error). The gate draws edge to edge and pads itself for the system bars; inside a padded layout such as a `Scaffold`, pass the padding with `Modifier.padding(innerPadding).consumeWindowInsets(innerPadding)`.

```kotlin
ConsentGate(
    client = client,
    gate = "checkout",
    offerOptional = true,
    metadata = buildJsonObject { put("screen", "checkout") },
    onAllow = { res, receipt -> analytics.consentPassed(res.gate, recorded = receipt != null) },
    onError = { e -> log.warn("consent gate", e) },
) {
    CheckoutScreen()
}
```

## Theming

The gate and the reader use ten tokens: eight colours per mode (`accent`, `accentForeground`, `background`, `surface`, `text`, `secondaryText`, `border`, `error`), `cornerRadius` and a font. Per token, a value set in code wins over the workspace's **Appearance** in the panel (sent by the server with every gate check), which wins over the OpenConsentry default (Seal `#0E7A6D` on Paper; Seal Light `#3FB9A7` on Night in dark mode). Every other colour (pressed, links, focus ring, dividers, disabled) is derived by the same rules on every platform, so a bright brand colour stays readable: links and the focus ring turn into a darker shade of it.

```kotlin
val theme = OpenConsentryTheme(
    light = OpenConsentryColors(accent = Color(0xFF2563EB)),
    dark = OpenConsentryColors(accent = Color(0xFF4C7EED)),
    cornerRadius = 12.dp,
    fontFamilyName = "Inter", // R.font.inter, if the app has it
)

OpenConsentryTheme(theme) { // or ConsentGate(..., theme = theme)
    ConsentGate(client = client, gate = "signup") { SignupForm() }
}
```

- **Light or dark** follows `isSystemInDarkTheme()`; `OpenConsentryTheme(darkTheme = true / false)` fixes it. The SDK draws with its own tokens, not with your `MaterialTheme`.
- **Accent and its foreground are a pair:** `accentForeground` is taken only from the level that set the accent in effect, or a higher one. When you set `accent` in code without `accentForeground`, the panel's foreground is not used: the text on it is white or Night (`#0E1222`), whichever contrasts more. An `accentForeground` set alone in code goes with the accent in effect.
- **Font:** `fontFamily` takes a `FontFamily` of your app; when it is set, it wins over `fontFamilyName` and the panel's font name, which are then ignored, and the reader's page uses the system font. Otherwise `fontFamilyName`, and the panel's font name, are looked up as a font resource (`"IBM Plex Sans"` finds `R.font.ibm_plex_sans`) or a system font; the SDK never downloads fonts. A name it cannot find falls back to the system font with one warning in debug builds. A single-file font resource is also used in the reader's page.
- **Contrast:** your colours are never changed. In a debuggable app, each failed check logs one warning (`Log.w`, tag `OpenConsentry`), for example `[OpenConsentry] theme: accent_foreground on accent is 2.15:1, needs 4.5:1`; release builds stay silent. `theme.validate()` returns the failed checks, to assert in your own tests.

See [Theming the consent UI](https://kodbrew.github.io/openconsentry/integrate/theming) for the tokens, the derived colours and the panel.

## Scrolling to the end

By default a document's box unlocks as soon as the document was opened, and the reader's **Accept** works at once. A gate can ask for more in the panel (**Require scrolling to the end before accepting**): the reader then says "Scroll to the end to accept" until the end of the text was reached. `requireScrollToEnd = true / false` on `ConsentGate` overrides the gate's setting for that screen. With TalkBack on, reaching the last element of the text counts as the end.

The gate sends what happened with the decisions: `presentation` with `method: "explicit"`, `opened_documents`, `scrolled_documents` and `scroll_required`. The server records it; it does not enforce scrolling. Scroll evidence belongs to one gate session: reaching the end earlier in the same session still counts after the reader is reopened and closed early, and it never carries over a new gate, a process restart or a new consent flow (a rotation within the same gate keeps it).

## The reader

The text is HTML that the server sanitized when it was saved. The reader adds styles (the theme's colours as CSS variables) and a small script that reports the reading progress and the end, then shows it in an `android.webkit.WebView`. The page has no `prefers-color-scheme` rule, so neither the Activity theme nor the system can change its colours. The title, the version and language and **Close** are Compose views above the WebView, so they show on the first frame without a scroll; the text size follows the system's:
- JavaScript is on only for that script, which calls one bridge method; network loads (so images from the web too), file and content access, DOM storage, geolocation and new windows are off.
- A Content-Security-Policy allows only the page's own styles, embedded fonts and images (`data:`), and the reader's script by its nonce: no other script runs, not even an inline handler in the text. A form in the text cannot submit anywhere, and a `<base>` tag cannot redirect its links.
- Only the page itself (`about:blank`) and its anchors load in the reader.
- `http`, `https`, `mailto` and `tel` links open outside the app through an `ACTION_VIEW` intent; anything else (`data:`, `file:`, `content:`, `intent:`, app links) is blocked. WebView runs `javascript:` links without asking the app, so those rely on the server removing them when it sanitizes the text.

## Open a single document

```kotlin
val reader = rememberDocumentReader(client)
DocumentReaderSheet(reader) // once on the screen: the gate's reader, with only Close
TextButton(onClick = { reader.openDocument("terms") }) { Text("Terms of use") }
```

`openDocument(key, version?, language?)` opens the reader at once with a loading state, fetches the document with `getDocument` and shows it; a failure shows an error with **Try again** (`reader.retry()`). From a link like this the reader has only **Close**: no progress bar and no Accept. A document shown there is added to `client.openedDocuments`, which `recordClickwrap` sends. `DocumentReaderSheet` takes `theme` like the gate.

## Purchase buttons (clickwrap)

Contracts and notices (a document's `category`) may be accepted with a tap on a purchase button; consent documents never may. Your paywall names `clickwrapDocuments(gate)` under the button, each name calling `reader.openDocument(key)`, and on tap:

```kotlin
try {
    client.recordClickwrap(gate, actionLabel = "Subscribe", surface = "paywall")
} catch (e: ConsentRequiresExplicitException) {
    // e.documents need explicit consent: show them with ConsentGate first
} catch (e: ConsentException) {
    // not recorded: do not complete the purchase; let the customer try again
}
```

It sends `opened_documents` from the documents opened with `openDocument` on this client. `ConsentRequiresExplicitException` (a `ConsentException`) comes when the gate also has pending consent documents, found before sending or by the server. See the [clickwrap guide](https://kodbrew.github.io/openconsentry/integrate/clickwrap).

## The client alone

`ConsentClient` comes from `com.kodbrew:openconsentry`: `checkGate`, `record`, `withdraw`, `status`, `getDocument`, `documentUrl` and `recordClickwrap`. See the [Kotlin/JVM SDK](https://kodbrew.github.io/openconsentry/sdk/kotlin#in-an-app) to build your own screen.

## License

Apache-2.0
