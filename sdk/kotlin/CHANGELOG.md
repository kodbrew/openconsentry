# Changelog

Both libraries share one version: `com.kodbrew:openconsentry` (Kotlin/JVM, this directory) and `com.kodbrew:openconsentry-android` (Jetpack Compose, `android/`).

## 0.1.0

First release.

`com.kodbrew:openconsentry` (Kotlin and Java, Java 11 and Android 7.0 / API 24 APIs only):
- `OpenConsentry`, the server client: `checkGate`, `record`, `withdraw`, `customer`, `updateCustomer`, `customerEvents`, `exportCustomer`, `eraseCustomer`, `createClientToken`, `documents`, `document`, `documentVersion` and `importEvents`. `isAllowed` is true only for an explicit `allow`.
- `ConsentClient`, the app client, with a fixed client token or a function that fetches one (an expired token is replaced once and the call retried): `checkGate`, `record`, `withdraw`, `status`, `getDocument` (with `category`, `publicUrl` and the versions in effect), `documentUrl` and `recordClickwrap`. A blocking wrapper for Java.
- Documents have a `category` (`consent`, `contract` or `notice`). `recordClickwrap` accepts the pending contracts and notices with a `presentation`; it throws `ConsentRequiresExplicitException` and sends nothing when consent documents are pending. Helpers `clickwrapDocuments` and `explicitDocuments`.
- Gate checks carry the workspace's `theme` and `requireScrollToEnd`; `Presentation` takes `openedDocuments`, `scrolledDocuments` and `scrollRequired`.
- `https` only, except for `localhost`, `127.0.0.1` and `::1` or with `allowInsecureHttp`; redirects are never followed. Each attempt times out after 5 s; a network error, a timeout or a 502/503/504 is retried once with the same idempotency key.

`com.kodbrew:openconsentry-android` (Jetpack Compose, minSdk 24):
- `ConsentGate`: document cards with a Read button, a reader in a WebView (full screen on a phone, a dialog from 600 dp) with a reading progress bar, a lock until a document was opened, "✓ Read" mark, optional documents, a progress line, a save-error banner whose Continue retries with the same idempotency key, error and empty states. English and Turkish labels. The state survives rotation.
- `requireScrollToEnd`, over the gate's setting. The gate records an explicit `presentation` with the opened and scrolled documents.
- `OpenConsentryTheme`: eight colours per mode, corner radius and font; unset values come from the workspace's appearance, then from the defaults. Debug builds warn about failed contrast checks and missing fonts. `accentColor` is deprecated.
- `rememberDocumentReader` and `DocumentReaderSheet` open a single document, read-only, for clickwrap screens.
