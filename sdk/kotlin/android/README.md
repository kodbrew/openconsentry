# OpenConsentry for Android

A consent gate for Jetpack Compose apps, using [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). It shows the documents a person still has to accept, each in a full-screen reader, and shows its content only after the server answers `allow`.

```kotlin
// build.gradle.kts
dependencies {
    implementation("com.kodbrew:openconsentry-android:0.1.0")
}
```

Android 7.0 (API 24) or newer, Jetpack Compose. It brings the [Kotlin/JVM SDK](https://kodbrew.github.io/openconsentry/sdk/kotlin) (`com.kodbrew:openconsentry`) with it, and the `INTERNET` permission.

## Use

Your backend issues a client token for the signed-in user with `createClientToken` (Kotlin, Node or Go SDK). Never put a secret key in an app. Give `ConsentClient` a function that fetches the token; when the token expires, the client fetches a new one once and retries.

```kotlin
import com.kodbrew.openconsentry.ConsentClient
import com.kodbrew.openconsentry.android.ConsentGate
import com.kodbrew.openconsentry.android.ConsentLabels

val client = ConsentClient("https://consent.example.com") { api.consentToken() } // a suspend call to your backend

@Composable
fun SignupScreen() {
    ConsentGate(client = client, gate = "signup", language = "tr", labels = ConsentLabels.Tr) {
        SignupForm()
    }
}
```

Keep one `ConsentClient` per signed-in user, for example in your DI graph or a ViewModel, not created on every recomposition. Mobile requests carry no browser origin, so the workspace's allowed origins don't apply to them. The client token alone limits what the app can do: one customer, for 15 minutes.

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

- **Reading unlocks the box.** Each document is a card with a **Read** button. The reader shows the text in a WebView; at the end, **Accept** ticks the box. The box can be ticked only after reading.
- **Optional documents never block.** They are unticked boxes; an unticked one is recorded as declined.
- **Continue needs every required box.** It is enabled once all required boxes are ticked, and then saves the decisions.
- **Links open outside the app.** Web, mail and phone links in a text open in another app. The reader never navigates; every other link is blocked.
- **Errors keep the gate closed.** They show a message with **Try again**, and the content stays hidden.
- **New versions are caught.** If a newer version took effect meanwhile, the gate shows it instead of passing.
- **Rotation keeps the form.** The state lives in a ViewModel of the screen. A new `client`, `gate`, `language` or `offerOptional` starts a new check, and an answer still on its way for the old one is dropped.

Parameters:
- **`labels`**: `ConsentLabels.En` (default), `ConsentLabels.Tr`, or your own, for example `ConsentLabels.En.copy(submit = "Next")`.
- **`language`**: language of the texts (default: the workspace's).
- **`accentColor`**: colour of buttons, links and ticked boxes. Default `#1f4fd1` in a light theme and the lighter tint `#7d9fff` in a dark one (at least 4.5:1 against dark surfaces: 7.44:1 on `#111111`, 7.33:1 on `#141218`, 5.49:1 on `#2c2c2e`). Light or dark is decided from the luminance of `MaterialTheme.colorScheme.surface`. A colour you pass is used as given in both. Text on the accent is white or near-black, whichever has more contrast (at least 4.5:1 on both default accents).
- **`loading`**: what to show while checking (default: a spinner).
- **`onAllow`** and **`onError`**: callbacks. `onAllow` gets the gate's answer and, when decisions were just recorded, the receipt.
- **`metadata`**: a `JsonObject` stored with the decisions, for example `buildJsonObject { put("screen", "signup") }`.
- **`offerOptional`**: also offer optional documents when the gate already allows.
- **`modifier`**: applied to the form, the error message and the default spinner.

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

## The reader

The text is HTML that the server sanitized when it was saved. The reader adds a title, styles and a small script that reports when the end was reached, then shows it in an `android.webkit.WebView`. The page colours (and the WebView's background) follow the Compose theme, not the Activity theme or `prefers-color-scheme`: a light `MaterialTheme` gets a light reader even inside a dark-only Activity theme. The title and **Close** are Compose views above the WebView, so they show on the first frame without a scroll:
- JavaScript is on only for that script, which calls one bridge method; network loads (so images from the web too), file and content access, DOM storage, geolocation and new windows are off.
- Only the page itself (`about:blank`) and its anchors load in the reader.
- `http`, `https`, `mailto` and `tel` links open outside the app through an `ACTION_VIEW` intent; anything else (`data:`, `file:`, `content:`, `intent:`, app links) is blocked. WebView runs `javascript:` links without asking the app, so those rely on the server removing them when it sanitizes the text.

## Open a single document

```kotlin
val reader = rememberDocumentReader(client)
DocumentReaderSheet(reader) // once on the screen: the gate's reader, with only Close
TextButton(onClick = { reader.openDocument("terms") }) { Text("Terms of use") }
```

`openDocument(key, version?, language?)` fetches the document with `getDocument` and shows it. A document shown there is added to `client.openedDocuments`, which `recordClickwrap` sends.

## Purchase buttons (clickwrap)

Contracts and notices (a document's `category`) may be accepted with a tap on a purchase button; consent documents never may. Your paywall names `clickwrapDocuments(gate)` under the button, each name calling `reader.openDocument(key)`, and on tap:

```kotlin
client.recordClickwrap(gate, actionLabel = "Subscribe", surface = "paywall")
```

It sends `opened_documents` from the documents opened with `openDocument` on this client, and throws `ConsentRequiresExplicitException` when the gate also has pending consent documents: show those with `ConsentGate`. See the [clickwrap guide](https://kodbrew.github.io/openconsentry/integrate/clickwrap) (published with the server release that adds clickwrap).

## The client alone

`ConsentClient` comes from `com.kodbrew:openconsentry`: `checkGate`, `record`, `withdraw`, `status`, `getDocument`, `documentUrl` and `recordClickwrap`. See the [Kotlin/JVM SDK](https://kodbrew.github.io/openconsentry/sdk/kotlin#in-an-app) to build your own screen.

## License

Apache-2.0
