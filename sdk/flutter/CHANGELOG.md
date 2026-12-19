## Unreleased

### Breaking

- The deprecated `accentColor` parameter of `ConsentGate` and `openDocument`, and `ConsentGate.defaultAccentColor` and `defaultAccentColorDark`, are gone. Use `theme: OpenConsentryTheme.accent(color)`.
- One error type: every `ConsentClient` call throws a `ConsentError`. Network errors are `ConsentError(0, 'network')` instead of `http.ClientException`, timeouts `ConsentError(0, 'timeout')` instead of `TimeoutException`, and an answer that does not decode, is empty or is larger than 16 MiB `ConsentError(0, 'bad_response')` instead of a `FormatException`, `TypeError` or `ClientException`. A 3xx answer has `code` `redirect`. A bad base URL is `ConsentError(0, 'invalid_base_url')` instead of an `ArgumentError`, a request that cannot be sent as JSON (metadata with a `DateTime`, say) `ConsentError(0, 'bad_request')` instead of a `JsonUnsupportedObjectError`, and an error the token provider throws `ConsentError(0, 'token_provider')` with the error as the new `cause` instead of the error itself (a `ClientException` stays `network`).
- `ConsentRequiresExplicitException` is now `ConsentRequiresExplicitError`, a `ConsentError` (422 `consent_requires_explicit`). The server's 422 with that code throws it too, so one `on ConsentRequiresExplicitError` catches the client-side check and a stale gate result.
- `status()` returns `Map<String, dynamic>` instead of `Object?`.
- The client accepts only client tokens: a fixed token or a provider's token that does not start with `oc_ct_` fails as `ConsentError(0, 'invalid_token')` and is never sent.
- Every fixed value the API sends is an extension type over its string, so they share one pattern: `Decision` and `DocumentCategory` (before: a class and string constants), and the new `DocumentStatus` (`ConsentDocument.status`), `GateMode` (`GateResult.mode`) and `EventAction` (`ReceiptEvent.action`), which were `String`. Compare with the constants (`DocumentStatus.accepted`) or read `.value`. An unknown server value still decodes.
- `openDocument`'s future completes when the reader closes and never fails: the reader shows a failed fetch with Try again. It used to fail with the first fetch's error, an unhandled async error for every caller without `catchError`.
- Requires Flutter 3.32 and Dart 3.8 (was Flutter 3.47 and Dart 3.13); Dart 3.8 is the floor because the code uses null-aware elements. The dependencies' lower bounds go down to the oldest versions the code works with, so none needs more: `http` 1.5.0 (aborting requests), `url_launcher` 6.1.0, `webview_flutter` 4.10.0 and `webview_flutter_android` 4.2.0 (`setAllowFileAccess`). `platforms:` lists Android and iOS.

### Added

- `ConsentClient.close()` closes the HTTP client the client made.
- `DecisionAction` and `PresentationMethod`, which the SDK only sends, stay enums and have a `value` getter with the wire value.
- Requests send `User-Agent: openconsentry-flutter/<version>`.
- A timed-out request is aborted rather than left running.
- The token provider: calls that need a token at the same time share one call of it, and it has its own timeout (`tokenTimeout`, 5 s like the request's and the Kotlin and Swift clients'), apart from the request's.
- The reader's page has a Content-Security-Policy: only its own styles, https or data images and its own script.

### Fixed

- After a failed save, Continue sends the same idempotency key only while the whole request (decisions, presentation, metadata, language and gate) stays the same; any change takes a new key. Opening a document in between used to send the old key with a new presentation, which the server refuses (409 `idempotency_mismatch`). After a save that got no answer (a network error, a timeout or a server error), a request with the same decisions but another presentation or metadata first checks the gate: when none of the asked versions is pending any more, that save was the recording, and the gate shows its answer without recording again. Changed decisions are a new choice and are always recorded, with a new key. A new check starts with a new key.
- A 401 is retried once with a new token, and that is the call's one retry.
- A required document without text (or only whitespace) can be accepted: the reader counts it as read to the end and shows Accept.
- A gate that leaves the screen closes its open reader, which used to stay without an owner.
- The gate resolves its theme only when the theme, the workspace's appearance or the brightness changes.

### Removed

- The golden tests: CI never compared them (only on macOS, CI runs Linux). Tests are no longer in the published package (`.pubignore`).
- The SF Pro tracking table, the `CupertinoSystemDisplay` font switch and the Apple line-height rules that tried to match SwiftUI's text metrics.

## 0.1.0

First release.

- `ConsentClient`: `checkGate`, `record`, `withdraw` and `status` with a client token or a token provider. An error thrown by the token provider is retried only when it is a network error or a timeout.
- Documents have a `category` (`consent`, `contract` or `notice`; `consent` when missing), a `publicUrl` and, from `getDocument`, the `versions` in effect.
- `ConsentClient.getDocument` and `documentUrl`; `openDocument` shows one document in the gate's reader, read-only, and adds it to `client.openedDocuments`. It opens the reader at once with a loading state, and shows a failed fetch with Try again.
- `ConsentClient.recordClickwrap` accepts the gate's pending contracts and notices with a `presentation` (`method`, `action_label`, `surface`, `opened_documents`); it throws `ConsentRequiresExplicitException` and sends nothing when consent documents are pending. `record` takes an optional `presentation`. Helpers `clickwrapDocuments` and `explicitDocuments`.
- `ConsentGate` widget: required and optional documents, English and Turkish labels. Document cards with a Read button, a lock and hint until a document was opened, "✓ Read" mark, Optional badge, a progress line ("1 of 2 required accepted"), a neutral grey Continue with an outline while disabled, 48 high controls and a focus ring, loading placeholders, error and empty states, and a save-error banner whose Continue retries with the same idempotency key. On screens 600 wide or more the gate is a 560 wide modal and the reader a 760 wide one.
- `requireScrollToEnd` on `ConsentGate`, over the gate's `require_scroll_to_end`: off, opening a document unlocks its box and Accept is ready at once; on, the box unlocks at the end of the text. The reader shows a reading progress bar.
- The gate sends an explicit `presentation` with `opened_documents`, `scrolled_documents` and `scroll_required`.
- `OpenConsentryTheme`, a `ThemeExtension` (and a `theme:` parameter on `ConsentGate` and `openDocument`): accent, accent foreground, background, surface, text, secondary text, border and error per mode, corner radius and font family. Unset values come from the workspace's appearance (`theme` in the gate check and document answers), then from the defaults; the default accent is `#0E7A6D` (`#3FB9A7` in dark mode). Debug builds warn about failed contrast checks and missing fonts.
- The gate and the reader follow the app `Theme` brightness, not the phone's setting.
