# Go services

How to use the Go SDK to check gates and record decisions from a Go service. It is for backend developers; the full call list is on the [Go SDK](../sdk/go) page.

```sh
go get github.com/kodbrew/openconsentry/sdk/go
```

The SDK needs only the standard library.

```go
import openconsentry "github.com/kodbrew/openconsentry/sdk/go"

oc := openconsentry.New("https://consent.example.com", os.Getenv("OPENCONSENTRY_KEY"))
```

Create the client once and share it; it is safe for concurrent use. The key (`oc_live_…` or `oc_test_…`) selects the workspace and mode. Never put it in a browser or mobile app; use `CreateClientToken` for those.

## Check a gate

```go
res, err := oc.CheckGate(ctx, "checkout", openconsentry.CheckInput{Customer: userID, Language: "en"})
if !res.Allowed(err) {
	// Not allowed: show res.Pending, or block. Errors and timeouts land here too.
	return
}
```

`(*GateResult).Allowed(err)` is true only when `err` is nil and the decision is `allow`. Use it instead of comparing the decision yourself, so a failure can never pass. `res` can be nil when `err` is not.

## HTTP middleware

A middleware for `net/http` that blocks a route until the signed-in user passed a gate:

```go
func RequireConsent(oc *openconsentry.Client, gate string, userID func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := userID(r)
			if id == "" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			res, err := oc.CheckGate(r.Context(), gate, openconsentry.CheckInput{Customer: id})
			if !res.Allowed(err) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"consent_required","gate":"` + gate + `"}`))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

mux.Handle("POST /orders", RequireConsent(oc, "checkout", currentUserID)(http.HandlerFunc(createOrder)))
```

The request's context carries your cancellation. The SDK's own timeout is 5 s per attempt; a shorter context deadline wins.

## Record decisions

When your service shows the documents, record what the person decided. Send back the `VersionID` and `SHA256` you received.

```go
var ds []openconsentry.Decision
for _, d := range res.Pending {
	ds = append(ds, openconsentry.Accepting(d)) // or openconsentry.Declining(d)
}

receipt, err := oc.Record(ctx, openconsentry.RecordInput{
	Customer:  userID,
	Gate:      "checkout",
	Language:  "en",
	Decisions: ds,
	IP:        clientIP,
	UserAgent: r.UserAgent(),
	Metadata:  json.RawMessage(`{"screen":"checkout"}`),
})
if err != nil {
	// see "Errors" below
	return
}
if receipt.Gate.Allowed(nil) {
	// continue
}
```

- `IdempotencyKey` is generated when empty and reused across the SDK's own retry. If you retry a failed call yourself, set the same key each time (at most 200 characters, scoped to the customer).
- With `Gate` set, `receipt.Gate` holds the gate's answer after the decisions. It is nil when no gate was named.
- `IP` and `UserAgent` are the end user's, not your service's.

Withdraw a consent:

```go
_, err := oc.Withdraw(ctx, openconsentry.WithdrawInput{Customer: userID, Document: "marketing"})
```

### How the decision was asked for

`RecordInput.Presentation` is stored with each event as evidence. Send it when your own screen recorded a purchase-button acceptance ([clickwrap](./clickwrap)), or to note which documents an explicit form had opened:

```go
var ds []openconsentry.Decision
for _, d := range res.Pending {
	if d.Category == openconsentry.CategoryContract || d.Category == openconsentry.CategoryNotice {
		ds = append(ds, openconsentry.Accepting(d))
	}
}
scrolled, required := []string{"terms"}, res.RequireScrollToEnd
_, err := oc.Record(ctx, openconsentry.RecordInput{
	Customer:       userID,
	Gate:           "checkout",
	Decisions:      ds,
	IdempotencyKey: "order-" + orderID,
	IP:             clientIP,
	UserAgent:      r.UserAgent(),
	Presentation: &openconsentry.Presentation{
		Method:            openconsentry.PresentationClickwrap,
		ActionLabel:       "Satın al",
		Surface:           "checkout",
		OpenedDocuments:   []string{"terms"},
		ScrolledDocuments: &scrolled,
		ScrollRequired:    &required,
	},
})
if openconsentry.IsCode(err, "consent_requires_explicit") {
	// a consent document needs its own explicit choice; nothing was recorded
}
```

- `ActionLabel` is the button's words exactly as shown (at most 80 characters, required for clickwrap); `Surface` is at most 40 characters of `a-z`, `0-9`, `_` and `-`; `OpenedDocuments` must be among the request's documents and is sent as `[]` when nil.
- `ScrolledDocuments` (the opened documents read to the end) and `ScrollRequired` (the rule your screen applied, usually the gate's `RequireScrollToEnd`) are optional pointers. Leave `ScrolledDocuments` nil when you do not track scrolling; a pointer to an empty slice means none was read to the end.
- With `PresentationClickwrap` every decision must be an accept and every document a contract or notice; otherwise the answer is 422 `consent_requires_explicit`, with the keys in `Details["documents"]`.
- The events in the receipt and in `CustomerEvents` carry `PresentationMethod`, `ActionLabel`, `Surface`, `DocumentOpened`, `DocumentScrolledToEnd`, `ScrollRequired` and `PresentationText`.

## Other calls

```go
status, err := oc.Customer(ctx, userID)          // which version of each document they accepted
err = oc.EraseCustomer(ctx, userID)              // irreversible
tok, err := oc.CreateClientToken(ctx, userID)    // for the browser or app: tok.Token
doc, err := oc.Document(ctx, "terms", "en")      // the version in effect, with BodyHTML
```

## Import

To bring in decisions from a previous system you need an **import** key, not an application key. Send at most 1000 events per call, oldest first; re-sending the same ids stores nothing new.

```go
oc := openconsentry.New(baseURL, os.Getenv("OPENCONSENTRY_IMPORT_KEY"))

result, err := oc.ImportEvents(ctx, "legacy-crm", []openconsentry.ImportEvent{{
	ID:         "48213",
	Customer:   "user-42",
	Document:   "terms",
	Version:    1,
	Action:     "accepted",
	OccurredAt: time.Date(2024, 3, 1, 9, 30, 0, 0, time.UTC),
	Language:   "en",
}})
fmt.Println(result.Imported, result.Existing)
```

Read [Moving from another system](../guide/import) first: the texts must be published as versions before you import.

## Errors

API errors are `*openconsentry.Error` with `Status`, `Code`, `Message` and `Details`. Test them with `IsCode`:

```go
if openconsentry.IsCode(err, "version_mismatch") {
	// a newer version took effect: check the gate again and show the new text
}
```

Other failures (network, timeout, decode) are ordinary errors. In every case the right reaction for a gate is the same: **not allowed**.

Retries: a dropped connection, a timeout or a 502/503/504 is retried once, and writes keep their idempotency key. A 4xx, a TLS certificate error and a redirect are never retried. Redirects are never followed, so the key never goes to another URL; a 3xx is an `*Error` with code `redirect`. The base URL must use `https`, except for `localhost`, `127.0.0.1` and `::1` or with `openconsentry.WithAllowInsecureHTTP()` (a private network); otherwise every call returns code `insecure_base_url`. To change the timeout or transport, pass your own client (the SDK uses a copy that does not follow redirects):

```go
oc := openconsentry.New(baseURL, key, openconsentry.WithHTTPClient(&http.Client{Timeout: 3 * time.Second}))
```

Keep the timeout short; the check sits on your user's path.
