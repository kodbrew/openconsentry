# Changelog

The Go SDK, `github.com/kodbrew/openconsentry/sdk/go`. Its tags are `sdk/go/vX.Y.Z`.

## Unreleased

### Added

- `Document.Placeholders`, the declaration of the version's placeholders (`PlaceholderDeclaration`, `PlaceholderItem`, `PlaceholderOption`, `PlaceholderType` and its constants), as `Documents`, `Document`, `DocumentVersion` and gate checks return it. It is nil when the version has none.

## 0.2.0

### Breaking

- `ImportResult.Events` is a slice of the named type `ImportedEvent` instead of an anonymous struct. Code that reads the fields keeps working; code that spelled out the anonymous struct type uses `ImportedEvent` now.
- Plain `http` base URLs are refused unless the host is `localhost`, `127.0.0.1` or `::1`: every call returns an `*Error` with code `insecure_base_url`. Pass `WithAllowInsecureHTTP()` for a private network.
- Redirects are never followed, also with a client from `WithHTTPClient` (the SDK uses a copy with its own `CheckRedirect`). A 3xx answer is an `*Error` with code `redirect`.
- Only a request without an answer (a network error, a timeout, a connection closed mid-answer) and 502/503/504 are retried. A request that cannot be built, a TLS certificate error and a body that does not decode are not retried any more.

### Changed

- `go.mod` asks for Go 1.22 instead of 1.26.2. The code needs nothing newer.

### Added

- `RecordInput.Presentation` (method, action label, surface, opened and scrolled documents, `ScrollRequired`), so a Go backend can record clickwrap evidence. `Document.Category` and `PublicURL`; `GateResult.Theme` and `RequireScrollToEnd`; the event's presentation, import, hash and erase-time fields.
- `Render`, `Money`, `AcceptingRender`, `DecliningRender`, and `RenderID` on decisions.
- Constants for event actions (`ActionAccepted`, `ActionDeclined`, `ActionWithdrawn`), document states (`StatusMissing` … `StatusWithdrawn`) and import outcomes (`ImportStatusImported`, `ImportStatusExisting`).
- `Version`, sent as `User-Agent: openconsentry-go/<Version>`.

### Fixed

- `EraseCustomer` returns nil when its first attempt got no answer (a network error or a timeout, not a 502/503/504) and the retry gets `404 not_found`: the first attempt erased the customer.

### Documentation

- The import timeout: a large batch can exceed the 5 s attempt; use smaller batches or a longer client timeout.

## 0.1.0

First release: `CheckGate`, `Record`, `Withdraw`, `Customer`, `UpdateCustomer`, `EraseCustomer`, `CustomerEvents`, `ExportCustomer`, `CreateClientToken`, `Documents`, `Document`, `DocumentVersion` and `ImportEvents`. `(*GateResult).Allowed(err)` fails closed. Each attempt times out after 5 s; a failed attempt is retried once with the same idempotency key.
