# Changelog

`@openconsentry/node`. Released together with `@openconsentry/react` and `@openconsentry/react-native` (tags `sdk-js-vX.Y.Z`).

## 0.4.0

### Breaking

- `DecisionInput` is now `VersionDecisionInput | RenderDecisionInput`. Migration: type hand-built decisions as `VersionDecisionInput` (or use `accepting`/`declining`), and narrow before reading `version_id` or `sha256`.

### Added

- `render(key, { values, language?, version?, customer?, idempotencyKey? })` fills a document's placeholders in on the server (`POST /v1/documents/{key}/render`) and returns a `Render` (`render_id`, `html`, `rendered_sha256`, `document`, `version_id`, `version`, `language`, `expires_at`). `idempotencyKey` is sent as the `Idempotency-Key` header; one is generated when omitted, and the SDK's own retry reuses it. Values are typed as `PlaceholderValues`: a string (text, a `YYYY-MM-DD` date, an enum key), a number (integer) or `Money` (`{ minor, currency }`).
- `acceptingRender(render)` and `decliningRender(render)`: a decision that names the render with `render_id`. `DecisionInput` is now `VersionDecisionInput | RenderDecisionInput`; `accepting` and `declining` return `VersionDecisionInput`, so their `version_id` and `sha256` stay `string`.
- `PlaceholderError` for `400 placeholder_missing`, `placeholder_unknown` and `placeholder_invalid`, with `missing`, `unknown` and `invalid` (`{ name, reason }`) read from `details`.
- `OpenConsentryError.retryAfter`: the seconds of the `Retry-After` header when an error answer has one, such as `429 rate_limited`.
- Documents carry `placeholders` (`PlaceholderDeclaration`) when their version has placeholders.

## 0.3.0

### Breaking

- `new OpenConsentry(…)` throws in a browser (where `window` and `document` exist): the secret key must never reach one. Use `@openconsentry/react` with a client token there.
- `new OpenConsentry(…)` throws when `baseUrl` is not an `http(s)` URL.
- Redirects are never followed (`redirect: 'manual'`): a 3xx answer throws `OpenConsentryError` with that status and code `redirect`, and is not retried. Before, the key went along to the redirect's target.
- Failures without an answer throw `OpenConsentryError` with `status` 0 and code `network` or `timeout` (the original error in `cause`), instead of the raw `TypeError` or `AbortError`. A 2xx body that is not JSON throws code `bad_response` instead of resolving to `{}`. Only these, and 502/503/504, are retried.
- `isAllowed(res)` is a type guard (`res is GateResult & { decision: 'allow' }`). After `if (!isAllowed(res))`, `res` is `GateResult | null | undefined`, as before; after `if (isAllowed(res))` it is a result.

### Added

- `presentation` takes `scrolled_documents` and `scroll_required`; they were dropped before.
- `checkGate` results carry `theme` (`ServerTheme`, the workspace's appearance) and `require_scroll_to_end`.
- Events carry `document_scrolled_to_end`, `scroll_required`, `import_system`, `import_ref`, `import_id`, `canonical`, `subject_hash`, `ip_hash`, `ua_hash`, `metadata_hash`, `network_erased_at`, `personal_erased_at`, `rendered_hash` and `values_hash`.
- `exportCustomer` returns `CustomerExport` instead of `unknown`.
- `VERSION`, sent as `User-Agent: openconsentry-node/<VERSION>`.

### Fixed

- An injected `fetch` is called as a plain function, not as a method of the client, which some runtimes refuse ("Illegal invocation").
- `eraseCustomer` resolves when its first attempt got no answer (a network error or a timeout, not a 502/503/504) and the retry gets `404 not_found`: the first attempt erased the customer.

### Documentation

- The first README example handles a failed check before reading `res.pending`, and records only what was shown.
- The package is ESM only. The import timeout: a large batch can exceed `timeoutMs`.

## 0.2.0

Only additions; code written for 0.1.x keeps working.

- Documents carry `category` and `public_url`; `DocumentCategory` has the three values.
- `record` takes an optional `presentation` (`explicit` or `clickwrap`). A clickwrap record with a consent document throws `ConsentRequiresExplicitError`.
- Events from `customerEvents` that were recorded with a presentation carry `presentation_method`, `action_label`, `surface`, `document_opened` and `presentation_text`.

## 0.1.x

First releases: `checkGate`, `record`, `withdraw`, `customer`, `updateCustomer`, `eraseCustomer`, `customerEvents`, `exportCustomer`, `createClientToken`, `documents`, `document`, `documentVersion` and `importEvents`.
