# OpenConsentry Go SDK

[![Go Reference](https://pkg.go.dev/badge/github.com/kodbrew/openconsentry/sdk/go.svg)](https://pkg.go.dev/github.com/kodbrew/openconsentry/sdk/go)

```sh
go get github.com/kodbrew/openconsentry/sdk/go
```

Go 1.22 or newer. No dependencies outside the standard library.

```go
import openconsentry "github.com/kodbrew/openconsentry/sdk/go"

oc := openconsentry.New("https://consent.example.com", os.Getenv("OPENCONSENTRY_KEY"))

res, err := oc.CheckGate(ctx, "checkout", openconsentry.CheckInput{Customer: userID, Language: "tr"})
if !res.Allowed(err) {
	// Show res.Pending, or block. Errors and timeouts land here too.
	return
}
```

After the customer accepts what you showed:

```go
var ds []openconsentry.Decision
for _, d := range res.Pending {
	ds = append(ds, openconsentry.Accepting(d))
}
_, err = oc.Record(ctx, openconsentry.RecordInput{Customer: userID, Gate: "checkout", Decisions: ds, IP: ip, UserAgent: ua})
```

`(*GateResult).Allowed(err)` is true only when `err` is nil and the decision is `allow`. Use it instead of checking the decision yourself, so a failure can never pass.

## Calls

- **`CheckGate`**: allow or consent required, with the pending documents.
- **`Record`**, **`Withdraw`**: store decisions.
- **`Customer`**: which version of each document the customer accepted.
- **`UpdateCustomer`**: display data for the panel.
- **`CustomerEvents`**, **`ExportCustomer`**: history and the evidence bundle.
- **`EraseCustomer`**: remove personal data.
- **`CreateClientToken`**: for the browser SDK.
- **`Documents`**, **`Document`**, **`DocumentVersion`**: published texts.
- **`ImportEvents`**: bring in decisions from a previous system; needs an import key.
- **`Render`**: fill a document with placeholders in on the server; show `HTML` as it is and record with `AcceptingRender` / `DecliningRender`.

### Documents with placeholders

A document whose text has placeholders is rendered by the server for each customer. Show the returned HTML byte for byte, then record the decision with the render:

```go
r, err := oc.Render(ctx, "sales", map[string]any{
	"price":  openconsentry.Money{Minor: 149000, Currency: "TRY"},
	"period": "month_3",
}, "tr", &openconsentry.RenderOptions{Customer: userID, IdempotencyKey: windowID + ":sales"})
if err != nil {
	return err // fail closed
}
// show r.HTML exactly as it is, for example in a sandboxed iframe
_, err = oc.Record(ctx, openconsentry.RecordInput{Customer: userID, IdempotencyKey: windowID,
	Decisions: []openconsentry.Decision{openconsentry.AcceptingRender(r)}})
```

A render is good for one decision for 24 hours. After `render_expired` or `render_used`, render again. Contracts take values only from a server render made for the customer, so pass `Customer`.

### Presentation and clickwrap

`RecordInput.Presentation` says how the decisions were asked for, and is stored with each event as evidence. A backend that records a clickwrap acceptance (the customer pressed "Buy" next to the linked terms) sends:

```go
scrolled, required := []string{"terms"}, true
_, err = oc.Record(ctx, openconsentry.RecordInput{Customer: userID, Decisions: ds, IP: ip, UserAgent: ua,
	Presentation: &openconsentry.Presentation{
		Method:            openconsentry.PresentationClickwrap,
		ActionLabel:       "Satın al", // the button's words, exactly as shown
		Surface:           "checkout",
		OpenedDocuments:   []string{"terms"},
		ScrolledDocuments: &scrolled, // optional; nil when you do not track scrolling
		ScrollRequired:    &required, // optional; the rule your screen applied
	}})
if openconsentry.IsCode(err, "consent_requires_explicit") {
	// a consent document was in ds: ask for it with an explicit choice
}
```

- `Method` is `PresentationExplicit` or `PresentationClickwrap`. Clickwrap needs `ActionLabel` (at most 80 characters), records acceptances only, and accepts only documents whose `Category` is `CategoryContract` or `CategoryNotice`; otherwise the answer is 422 `consent_requires_explicit` with the keys in `Details["documents"]`, and nothing is recorded.
- `OpenedDocuments` is sent as `[]` when nil. `ScrolledDocuments` must be a subset of it; a pointer to an empty slice means none was read to the end.
- Without a `Presentation`, nothing about it is stored.

Documents carry `Category` and `PublicURL` (nil while the public link is off). A version with placeholders also carries `Placeholders`, its declaration (`FormatVersion` and `Items`, each with `Name`, `Type`, `Required`, `Personal` and, by type, `Labels`, `Example`, `MaxLength`, `Currencies`, `Display` and `Options`); its `BodyHTML` is then the template, not a text to show. `Placeholders` is nil when the version has none. A `GateResult` carries the workspace's `Theme` and the gate's `RequireScrollToEnd`. Events carry the presentation (`PresentationMethod`, `ActionLabel`, `Surface`, `DocumentOpened`, `DocumentScrolledToEnd`, `ScrollRequired`, `PresentationText`), the import source (`ImportSystem`, `ImportRef`, `ImportID`), the chain's hashes (`SubjectHash`, `IPHash`, `UAHash`, `MetadataHash`, `RenderedHash`, `ValuesHash`) and the erase times (`NetworkErasedAt`, `PersonalErasedAt`).

`Event.Action` and `DocumentState.Action` are `ActionAccepted`, `ActionDeclined` or `ActionWithdrawn`; `Document.Status` is one of the `Status…` constants; each `ImportResult.Events` entry is an `ImportedEvent` whose `Status` is `ImportStatusImported` or `ImportStatusExisting`.

API errors are `*openconsentry.Error`, with `Status`, `Code`, `Message` and `Details`. Test them with `openconsentry.IsCode(err, "version_mismatch")`. Network errors and timeouts are the standard library's errors.

## Connection

- `baseURL` must use `https`. Plain `http` is accepted only for `localhost`, `127.0.0.1` and `::1`, or with `openconsentry.WithAllowInsecureHTTP()` (for a private network, such as `http://openconsentry:8080` between containers). A bad base URL does not panic: every call returns an `*Error` with code `insecure_base_url` or `invalid_base_url`, so a gate check fails closed.
- Redirects are never followed, so the secret key never goes to another URL. A 3xx answer is an `*Error` with code `redirect` and is not retried. This holds for a client passed with `WithHTTPClient` too; the SDK uses a copy of it.
- Every request carries `User-Agent: openconsentry-go/<Version>`.

## Timeouts

The default HTTP client times out each attempt after 5 s. A dropped connection, a timeout or a 502/503/504 is retried once, and writes keep their idempotency key. A 4xx, a TLS certificate error and a redirect are never retried. Replace the client with `openconsentry.WithHTTPClient`.

- `EraseCustomer`: when the first attempt got no answer (a network error or a timeout, not a 502/503/504) and the retry gets `404 not_found`, the first one erased the customer (an erased customer is no longer found by id), and `nil` is returned.
- `ImportEvents`: a batch of up to 1000 events may take longer than 5 s. Send smaller batches, or use a client with a longer `Timeout` for imports. A retry while the server is still importing the same batch answers `409 import_in_progress`; send the batch again later. Ids already imported are not stored twice.

## License

Apache-2.0
