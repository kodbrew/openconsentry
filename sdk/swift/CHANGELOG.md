# Changelog

The Swift package is published from `https://github.com/kodbrew/openconsentry-swift`, a copy of this directory; its tags are plain versions (`0.1.0`).

## Unreleased

Breaking:
- Swift 5.10 or later (Xcode 15.3): the package said 5.9, but did not build with it.
- The deprecated `accentColor:` parameters of `ConsentGate` and `documentReaderSheet`, and `ConsentGateDefaults.accentColor` and `accentColorDark`, are gone. Set the accent with `.openConsentryTheme(OpenConsentryTheme(accent:))`.

- One error type: the client throws only `ConsentError`, or `CancellationError` when your task is cancelled. An error your token provider throws is a `ConsentError` `token_provider` with the error as `cause` (a `URLError` is `network` or `timeout`, as before). `ConsentRequiresExplicitError` is gone: `recordClickwrap`'s check and the server's 422 are both `ConsentError` `consent_requires_explicit`; catch it with `catch let e as ConsentError where e.requiresExplicitConsent` and read `e.documents`. A network error, a timeout, a success that cannot be read (also one over 16 MiB) and a bad base URL used to be `URLError` or `DecodingError`; now they are a `ConsentError` with status 0 and `network`, `timeout`, `bad_response` or `invalid_base_url`. A redirect is `redirect` with its 3xx status.

- The client accepts only client tokens: a fixed token or a provider's token that does not start with `oc_ct_` fails as `ConsentError` `invalid_token` and is never sent.
- `ConsentDocumentReader.openDocument(_:version:language:)` no longer is `async throws`: call it straight from a button (`reader.openDocument("terms")`). It used to show the error in the reader and also throw it, which every example dropped with `try?`.
- `ConsentLabels`' 28-parameter initializer is no longer public, so a new label never breaks your code: start from `.en` or `.tr` and set what you need (`var l = ConsentLabels.en; l.submit = "Next"`).
- `ConsentDocument.status`, `GateResult.mode` and `Receipt.Event.action` are typed like `Decision`: `ConsentDocument.Status` (`.missing`, `.outdated`, `.accepted`, `.declined`, `.withdrawn`), `GateResult.Mode` (`.live`, `.test`) and `Receipt.Event.Action` (`.accepted`, `.declined`, `.withdrawn`). An unknown value still decodes; compare with `.rawValue` where you compared strings.

Added:
- Public initializers for `GateResult`, `ConsentDocument` and `Receipt.Event`, with defaults, for SwiftUI previews and your own tests.
- Calls that need a token at the same time share one call of the token provider, which has its own timeout (`tokenTimeout:`, default 5 s) instead of using up the request's.
- `JSONValue` accessors `stringValue` and `arrayValue`.
- Requests send `User-Agent: openconsentry-swift/<version>`.
- `ConsentError.cause`: for `token_provider`, the error your token provider threw.

Removed:
- The snapshot tests and their 24 PNGs: CI never compared them (they matched only on the macOS version they were recorded on), and `swift build` warned about the unhandled files. The test-only hooks they needed are gone from the library.

Fixed:
- A call whose task is cancelled while it waits for the token provider stops waiting at once; it used to wait until the provider answered or timed out. The provider call goes on for the other calls that share it.
- A required document without text (or only whitespace) can be accepted: the reader counts it as read to the end. Its Accept button used to show but do nothing, and the gate could not be completed.
- Leaving the screen cancels the gate's check or save on its way, so `onAllow` is never called after the gate is gone.
- A label with a placeholder other than `%d`, `%1$d` or `%2$d` no longer crashes the app; it is shown as written.
- The reader's web view is stricter: a content security policy (only its own styles and https or data images), page scripts off (the progress script runs in the app's own script world), no stored website data, and only a tapped link opens outside the app, through SwiftUI's `openURL`.
- The theme is resolved again only when it, the workspace's appearance or the colour scheme changes, not on every view update (with a font lookup each time).
- A 401 is retried once with a new token, and that is the call's one retry: a call makes at most two requests (it could make four).
- After a failed save, Continue sends the same idempotency key only while the whole request (decisions, presentation, metadata, language and gate) stays the same. Opening a document in between used to send the old key with a new presentation, which the server refuses (409 `idempotency_mismatch`). A new gate check starts with a new key. After a save that got no answer (a network error, a timeout or a server error), a request with the same decisions but another presentation or metadata first checks the gate: when none of the asked versions is pending any more, that save was the recording, and the gate shows its answer without recording again. Changed decisions are a new choice and are always recorded, with a new key.

## 0.1.0

First release. iOS 15+ or macOS 12+, Swift 5.9+, no dependencies.

`OpenConsentry` (the client, Foundation only):
- `ConsentClient` with a fixed client token or a token provider (an expired token is replaced once and the call retried): `checkGate`, `record`, `recordClickwrap`, `getDocument` (with `category`, `publicUrl` and the versions in effect), `documentUrl`, `withdraw` and `status`. `isAllowed` is true only for an explicit `allow`.
- Documents have a `category` (`consent`, `contract` or `notice`). `recordClickwrap` accepts the pending contracts and notices with a `presentation`; it throws `ConsentRequiresExplicitError` and sends nothing when consent documents are pending.
- `https` only, except for `localhost`, `127.0.0.1` and `::1` or with `allowInsecureHttp: true`; redirects are never followed. Requests time out after 5 s and are retried once on network errors, timeouts and 502/503/504. An error from the token provider is retried only when it is a `URLError`.

`OpenConsentryUI` (SwiftUI):
- `ConsentGate`: document cards with Read, a reader in a web view (full screen on phones, a modal on iPad), a lock until a document was opened, optional documents with a badge, a progress line, a save-error banner whose Continue retries with the same idempotency key, error states with Try again. English and Turkish labels.
- `requireScrollToEnd`, over the gate's setting; with VoiceOver, reaching the last element counts. The gate records an explicit `presentation` with the opened and scrolled documents.
- `.openConsentryTheme(_:)`: eight colours per mode, corner radius and font; unset values come from the workspace's appearance, then from the defaults. Debug builds log failed contrast checks and missing fonts.
- Opening a single document, read-only, for clickwrap screens.
