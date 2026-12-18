# OpenConsentry Go SDK

[![Go Reference](https://pkg.go.dev/badge/github.com/kodbrew/openconsentry/sdk/go.svg)](https://pkg.go.dev/github.com/kodbrew/openconsentry/sdk/go)

```sh
go get github.com/kodbrew/openconsentry/sdk/go
```

No dependencies outside the standard library.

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

API errors are `*openconsentry.Error`, with `Status`, `Code` and `Message`. Test them with `openconsentry.IsCode(err, "version_mismatch")`.

## Timeouts

The default HTTP client times out each attempt after 5 s. A dropped connection, a timeout or a 502/503/504 is retried once, and writes keep their idempotency key. A 4xx is never retried. Replace the client with `openconsentry.WithHTTPClient`.

## License

Apache-2.0
