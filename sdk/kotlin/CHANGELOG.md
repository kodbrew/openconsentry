# Changelog

Both libraries share one version: `com.kodbrew:openconsentry` (Kotlin/JVM, this directory) and `com.kodbrew:openconsentry-android` (Jetpack Compose, `android/`).

## Unreleased

Breaking:
- `OpenConsentryException` is now `ConsentException`, and every call throws only it. A network failure or a timeout no longer throws `IOException` / `SocketTimeoutException`: it is a `ConsentException` with `status` 0 and `code` `network` or `timeout` (the original as `cause`). An answer that does not decode (before: `SerializationException`) or is larger than 16 MiB is `bad_response`, and a 3xx is `redirect` with the 3xx status. The blocking methods declare only `ConsentException`.
- `ConsentRequiresExplicitException` extends `ConsentException` (status 422, code `consent_requires_explicit`) instead of `IllegalStateException`. The server's 422 `consent_requires_explicit` answer now throws it too, with `documents` from the answer.
- `ConsentClient` refuses a token that does not start with `oc_ct_`, fixed or returned by the token function, before sending anything: `ConsentException` with code `invalid_token`. Anything the token function throws (an `Error` such as `TODO()`'s, or a `CancellationException` that is not the caller's own cancellation) is a `ConsentException` with code `token_provider` and the original as `cause`.
- Android: removed the deprecated `ConsentGate(…, accentColor)`, `DocumentReaderSheet(…, accentColor)`, `ConsentGateDefaults.AccentColor` and `ConsentGateDefaults.AccentColorDark`. Use `theme = OpenConsentryTheme(light = OpenConsentryColors(accent = …), dark = OpenConsentryColors(accent = …))`, and `OpenConsentryColors.DefaultLight.accent` / `DefaultDark.accent`.

Fixed:
- Android gate: Continue after a failed save now sends the same request with the same idempotency key, so a save that reached the server is never recorded twice (0.1.0 said so, but sent a new key each time). Any change to the request (a box, an opened document, `metadata`, the language, the gate) takes a new key, so the server never sees one key with two bodies. After a save that got no answer (a network error, a timeout or a server error), a request with the same decisions but another presentation or metadata first checks the gate: when none of the asked versions is pending any more, that save was the recording, and the gate shows its answer without recording again. Changed decisions are a new choice and are always recorded, with a new key.
- The token function: calls that need a token at the same time share one call of it, and it has its own timeout (`timeoutMillis`), apart from the HTTP attempt's. Before, it ran outside the timeout and under a lock, so a backend that never answered kept the gate loading.
- A response over 16 MiB is not retried. A 401 refresh and the one retry of a network failure are counted apart: at most three requests per call.
- Android: a gate that leaves the composition (`if (show) ConsentGate(…)`, navigating away) drops its state and what it still runs; a late answer never calls `onAllow`. A rotation still keeps the form; the old screen's `onAllow` is never called, an allow that comes in during the rotation goes to the new screen's `onAllow` once, and a gate the new screen no longer shows is dropped once it has drawn.
- Android gate: a failed save is retried with Continue only when a retry can help, decided by the error's code: not for `invalid_token`, which fails the same way every time (the gate checks again instead), but still for `token_provider`. A save that failed before anything was sent (`invalid_token`, `token_provider`) no longer counts as one that may have landed. A new gate check (Retry, or a new client, gate or language) drops the idempotency key.
- A token function that throws a `CancellationException` no longer leaves the gate loading with no `onError`: it is a `token_provider` error. A token function that hangs without answering cancellation is given up on after `timeoutMillis`, and the next call asks it again; before, later calls waited on the stuck one. It runs on `Dispatchers.IO`, as it may block.
- Android reader: another document or theme loads in the open reader; opening another document shows the loading state, not the previous text.
- `ConsentClient.checkGate` sends no `language` when none is given, like `OpenConsentry.checkGate`.

Added:
- Requests carry `User-Agent: openconsentry-kotlin/<version>`.
- `ConsentException` constants for the client-side codes (`NETWORK`, `TIMEOUT`, `BAD_RESPONSE`, `REDIRECT`, `INVALID_TOKEN`, `TOKEN_PROVIDER`, `CONSENT_REQUIRES_EXPLICIT`).
- The reader's page has a Content-Security-Policy: only its own styles, embedded fonts and images (`data:`), and its own script; no form submission (`form-action 'none'`) and no `<base>` (`base-uri 'none'`).

Changed:
- Built for Kotlin 2.2: apps need Kotlin 2.1 or newer (0.1.0 needed 2.3). `kotlinx-serialization-json` is 1.9.0 or newer (was 1.13.0).
- The encoded reader font is read once per process, not on every theme change.

## 0.1.0

First release.

`com.kodbrew:openconsentry` (Kotlin and Java, Java 11 and Android 7.0 / API 24 APIs only):
- `OpenConsentry`, the server client: `checkGate`, `record`, `withdraw`, `customer`, `updateCustomer`, `customerEvents`, `exportCustomer`, `eraseCustomer`, `createClientToken`, `documents`, `document`, `documentVersion` and `importEvents`. `isAllowed` is true only for an explicit `allow`.
- `ConsentClient`, the app client, with a fixed client token or a function that fetches one (an expired token is replaced once and the call retried): `checkGate`, `record`, `withdraw`, `status`, `getDocument` (with `category`, `publicUrl` and the versions in effect), `documentUrl` and `recordClickwrap`. A blocking wrapper for Java.
- Documents have a `category` (`consent`, `contract` or `notice`). `recordClickwrap` accepts the pending contracts and notices with a `presentation`; it throws `ConsentRequiresExplicitException` and sends nothing when consent documents are pending. Helpers `clickwrapDocuments` and `explicitDocuments`.
- Gate checks carry the workspace's `theme` and `requireScrollToEnd`; `Presentation` takes `openedDocuments`, `scrolledDocuments` and `scrollRequired`.
- `https` only, except for `localhost`, `127.0.0.1` and `::1` or with `allowInsecureHttp`; redirects are never followed. Each attempt times out after 5 s; a network error, a timeout or a 502/503/504 is retried once with the same idempotency key.

`com.kodbrew:openconsentry-android` (Jetpack Compose, minSdk 24):
- `ConsentGate`: document cards with a Read button, a reader in a WebView (full screen on a phone, a dialog from 600 dp) with a reading progress bar, a lock until a document was opened, "✓ Read" mark, optional documents, a progress line, a save-error banner whose Continue tries again, error and empty states. English and Turkish labels. The state survives rotation.
- `requireScrollToEnd`, over the gate's setting. The gate records an explicit `presentation` with the opened and scrolled documents.
- `OpenConsentryTheme`: eight colours per mode, corner radius and font; unset values come from the workspace's appearance, then from the defaults. Debug builds warn about failed contrast checks and missing fonts. `accentColor` is deprecated.
- `rememberDocumentReader` and `DocumentReaderSheet` open a single document, read-only, for clickwrap screens.
