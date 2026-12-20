# Changelog

`@openconsentry/react`. Released together with `@openconsentry/node` and `@openconsentry/react-native` (tags `sdk-js-vX.Y.Z`).

## 0.4.0

No changes; released together with `@openconsentry/node` 0.4.0.

## 0.3.0

### Breaking

- The deprecated labels are removed: `ConsentLabels.updated` and `ConsentLabels.scrollHint`. The root's `labelsEn`, `labelsTr` and `ConsentLabels` are now those of `@openconsentry/react/labels`. Remove the two keys from your labels.
- The package root no longer exports the theme's maths and CSS. Import them from `@openconsentry/react/theme` instead:
  - functions and values: `resolveTheme`, `mergeThemes`, `fromServerTheme`, `validateTheme`, `contrastRatio`, `contrastWarning`, `defaultTheme`, `mixColors`, `autoForeground`, `isHexColor`, `tokenNames`, `wireName`;
  - for server rendering and shadow DOM: `fontStack`, `themeVariables`, and `consentStylesheet` (the stylesheet string);
  - types: `ColorMode`, `ContrastCheck`, `DerivedColors`, `ResolvedTheme`.

  For example `import { themeVariables, consentStylesheet } from '@openconsentry/react/theme'`. The root keeps the types its props use: `ConsentTheme`, `ThemeColors`, `ServerTheme`, `ServerThemeColors`, `ColorScheme`, `ThemeProps`.
- Every client failure is a `ConsentError`. Without an answer it has `status` 0 and `code` `network` or `timeout` (the original error in `cause`), instead of a raw `TypeError` or `AbortError`. A 2xx body that is not JSON throws `code` `bad_response` instead of resolving to `{}`. In a browser a redirect is not followed (`redirect: 'manual'`) and throws `code` `redirect`. React Native's fetch ignores `redirect: 'manual'` and follows it (see the React Native CHANGELOG). `ConsentRequiresExplicitError` is unchanged.
- The token must be a client token: a `token` string, or one the token function returns, that does not start with `oc_ct_` throws `ConsentError` with `code` `invalid_token` (from `createBrowserClient` for a string). A secret key must never be in a browser.
- `language="tr"` on `ConsentGate` gives the Turkish labels; `labels` still overrides them. Before, the labels were English unless `labelsTr` was passed.

### Added

- `@openconsentry/react/headless`: `useConsentGate`, `useConsentForm`, `useDocumentReaderHost` and `useLate`, the gate and the reader without markup. `ConsentGate`, `DocumentReader` and the React Native SDK are built on them.
- `accepting(d)` and `declining(d)`, as in the node SDK. `isAllowed` narrows to an allowed result.
- `labelsFor(language)` in `@openconsentry/react/labels`.

### Fixed

- A save that reached the server before the answer was lost (no answer, a broken body or a 5xx) is no longer recorded twice. The gate keeps one idempotency key while the form is open and sends it again when Continue sends the same answers. When only the presentation or metadata changed in between, the gate is checked first: if the documents are no longer pending, the first save landed and counts as the recording, and the gate shows what it asks for now (`onAllow` fires if nothing is left); only if they are still pending is the request sent again, with a new key. Changed decisions are a new choice and are always sent, with a new key. Every new check drops the key.
- Calls that need a token at the same time share one call of the token function, and an expired token is refreshed once for all of them. The token function has its own timeout (`timeoutMs`); before, its time came out of the request's.
- `onAllow` and `onError` are the ones of the latest render, not of the render the check started in.
- `client.markDocumentOpened` is called as the required method it is.
- `DocumentReader` settles the document it replaces outside React's state updaters.
- The font family name is escaped for CSS: every character outside letters, digits, space and `_ . , ' -` becomes a hex escape, so a name cannot end the CSS string or a `<style>` element. A name over 100 characters falls back to the system font. `cssFontName` in `@openconsentry/react/theme` does this; `fontStack` and `themeVariables` use it.

### Changed

- The font warning (development builds) uses `document.fonts` only: a font declared with `@font-face` that did not load. A family with no `@font-face` is no longer measured on a canvas.

## 0.2.0

- The gate no longer shows each text in an inline scroll box. Each document has a Read button and opens in the reader; the box unlocks once the document was opened (or read to the end, when required).
- The gate records an `explicit` presentation with every save.
- New labels: `locale`, `read`, `reread`, `readDone`, `readFirst`, `acceptAndClose`, `scrollToEnd`, `progress`, `allAccepted`, `version`, `acceptedVersion`, `loadingDocument`, `errorMessage`, `documentErrorTitle`, `saveError`, `emptyTitle`, `emptyMessage`, `documentEmptyTitle`, `documentEmptyMessage`. `updated` and `scrollHint` deprecated and no longer shown. Turkish: the button reads "Devam" and the box "Okudum, kabul ediyorum.".
- `DocumentReader`, `openDocument`, `getDocument`, `documentUrl`, `recordClickwrap`; documents carry `category` and `public_url`.
- Theming: `theme`, `colorScheme`, `unstyled`, and the workspace's Appearance from the panel.
- `DocumentReaderHost` is an interface with an optional `loading` hook; a plain function still works.
