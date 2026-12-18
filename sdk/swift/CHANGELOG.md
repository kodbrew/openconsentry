# Changelog

The Swift package is published from `https://github.com/kodbrew/openconsentry-swift`, a copy of this directory; its tags are plain versions (`0.1.0`).

## Unreleased

Breaking:
- The deprecated `accentColor:` parameters of `ConsentGate` and `documentReaderSheet`, and `ConsentGateDefaults.accentColor` and `accentColorDark`, are gone. Set the accent with `.openConsentryTheme(OpenConsentryTheme(accent:))`.

Fixed:
- After a failed save, Continue sends the same idempotency key only while the whole request (decisions, presentation, metadata, language and gate) stays the same. Opening a document in between used to send the old key with a new presentation, which the server refuses (409 `idempotency_mismatch`). A new gate check starts with a new key.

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
