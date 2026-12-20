# Changelog

`@openconsentry/react-native`. Released together with `@openconsentry/node` and `@openconsentry/react` (tags `sdk-js-vX.Y.Z`); it uses `@openconsentry/react` of the same version.

## 0.4.0

No changes besides depending on `@openconsentry/react` 0.4.0; released together with `@openconsentry/node` 0.4.0.

## 0.3.0

### Breaking

- The deprecated `accentColor` prop is removed from `ConsentGate`, `DocumentReader` and `ThemeProps`. Use `theme={{ light: { accent }, dark: { accent } }}`.
- The client's errors and token rule are those of `@openconsentry/react` (see its CHANGELOG), except redirects: React Native's fetch ignores `redirect: 'manual'`, so the native stack still follows a 3xx and `code` `redirect` is not seen; at worst the short-lived client token goes to the redirect's target. Otherwise: every failure is a `ConsentError`, with `status` 0 and `code` `network`, `timeout` or `bad_response` when there was no usable answer, and a token that does not start with `oc_ct_` throws `code` `invalid_token`.
- `language="tr"` gives the Turkish labels; `labels` still overrides them.

### Added

- `Client` and `ClientOptions`, the type names that match `createClient` (`BrowserClient` and `BrowserClientOptions` stay).
- `accepting(d)` and `declining(d)`.

### Fixed

- A save that reached the server before the answer was lost is no longer recorded twice: one idempotency key while the form is open, and a check of the gate before changed answers are sent with a new key (see `@openconsentry/react`).
- The token function is called once for concurrent calls and has its own timeout.
- `onAllow` and `onError` are the ones of the latest render.
- The reader's page escapes the font family name the same way as `@openconsentry/react` (`cssFontName`) instead of only removing `" \ < >`; a name over 100 characters falls back to the system font.
- The reader's page has a Content Security Policy: only its own script runs (by a nonce), only images are fetched, and forms post nowhere.

### Changed

- The gate's and reader's logic is `@openconsentry/react/headless`, shared with the web components, instead of a copy.

### Known

- The gate and the reader use React Native's `SafeAreaView`, which React Native 0.89 deprecates (it logs a warning in development builds). Its replacement needs `react-native-safe-area-context` as a new peer dependency; that change is not made yet.

## 0.2.0

- Reading to the end is no longer always required; it follows the gate's setting (off by default). Pass `requireScrollToEnd` to keep the old behaviour.
- The `error` label is now a title; the hint is `errorMessage`. New labels: `readDone`, `progress`, `allAccepted`, `version`, `acceptedVersion`, `loadingDocument`, `documentErrorTitle`, `saveError`, and the empty-state texts.
- The Turkish Continue button reads "Devam".
- `accentColor` deprecated in favour of `theme`.
