## Unreleased

### Breaking

- The deprecated `accentColor` parameter of `ConsentGate` and `openDocument`, and `ConsentGate.defaultAccentColor` and `defaultAccentColorDark`, are gone. Use `theme: OpenConsentryTheme.accent(color)`.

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
