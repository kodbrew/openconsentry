# Testing

How to test an app that uses OpenConsentry gates: which key to use, how to test in CI, and what to assert. It is for developers and whoever owns the CI pipeline.

## Test keys and test mode

Every workspace has a **test** mode next to **live**. A key belongs to one mode:

- `oc_test_…` keys read and write test customers and the test evidence chain.
- `oc_live_…` keys touch real customers and real evidence.

The two are fully separate. Documents and gates are shared, so a gate you configure once works in both. Use a test key in development, CI and staging, and never a live key.

Create a test key under **Developers** in the panel (use **Test** and **Application**). Test data can pile up; use unique customer ids per run (for example `ci-${runId}`) and erase them at the end:

```ts
await oc.eraseCustomer(customer)
```

## What to assert

Gates fail closed, so test the closed cases as carefully as the open one.

| Case | Assert |
|---|---|
| New customer | `checkGate` is not allowed and `pending` lists the required documents with `body_html`, `version_id` and `sha256` |
| After accepting | `record` returns a receipt whose `gate` is `allow`; a new `checkGate` also allows |
| A required document declined | Still not allowed |
| Server unreachable or wrong key | Your code treats it as not allowed (see below) |
| New version published | An accepted customer is `consent_required` again, status `outdated` |
| Withdrawn | The gate closes again (required) |
| Your protected route | Answers 409 (or whatever you chose) without consent, and succeeds with it |

## Testing against a real server

Run OpenConsentry locally (see [Quick start](../guide/quickstart) or [Development setup](../development/setup)), create a workspace with a `signup` gate that has at least one required document, and create a test key. This is what the SDK's own end-to-end test does:

```ts
import { OpenConsentry, accepting, isAllowed } from '@openconsentry/node'

const oc = new OpenConsentry({ baseUrl: process.env.OC_E2E_URL!, apiKey: process.env.OC_E2E_KEY! })
const customer = `ci-${crypto.randomUUID()}`

const first = await oc.checkGate('signup', { customer })
expect(isAllowed(first)).toBe(false)

const receipt = await oc.record({ customer, gate: 'signup', decisions: first.pending.map(accepting) })
expect(isAllowed(receipt.gate)).toBe(true)

await oc.eraseCustomer(customer)
```

In CI, start PostgreSQL and the server as a service or with Docker, apply migrations with `OC_AUTO_MIGRATE=true` (fine for a throwaway database), create the first administrator on the panel's first-run screen (within 15 minutes of the start; a script can post to `POST /api/auth/first-run` from `127.0.0.1`), and then create the workspace, gate and key. Setup is done in the panel, so many teams keep a long-lived test instance and run CI against it with a test key.

## Browser tests: the Playwright example

`examples/signup` is a Node backend that issues client tokens plus a React page with `<ConsentGate gate="signup">`, and a Playwright test (`examples/signup/e2e/gate.spec.js`). The test:

1. opens the page with a fresh user and checks the protected content is **not** there and the **Continue** button is disabled;
2. scrolls each document to the end, ticks its box (it unlocks only after scrolling), and checks Continue becomes enabled;
3. clicks Continue and checks the protected content appears;
4. reloads and checks the page goes straight through, which proves the decision was recorded and the server answers `allow`.

To run it you need a running OpenConsentry, a test key, a `signup` gate with at least one required document, and `http://localhost:5199` in the workspace's allowed origins:

```sh
export OPENCONSENTRY_URL=http://localhost:8080
export OPENCONSENTRY_KEY=oc_test_…
npm ci
npm run e2e --workspace openconsentry-example-signup
```

Playwright uses the `chrome` channel by default; set `PW_CHANNEL` to use another. Copy the test as a starting point for your own gated pages.

## Mocking the SDK

For unit tests of your own routes you do not need a server. Inject a fake `fetch`, which `OpenConsentry` accepts in its options:

```ts
import { OpenConsentry } from '@openconsentry/node'

function fakeServer(decision: 'allow' | 'consent_required') {
  return new OpenConsentry({
    baseUrl: 'http://oc.test',
    apiKey: 'oc_test_x',
    fetch: async () =>
      new Response(JSON.stringify({ decision, gate: 'checkout', pending: [], optional_pending: [], documents: [] }), {
        status: 200,
      }),
  })
}
```

Or mock your own wrapper, for example `requireConsent`, and test the SDK separately. Always include a test where the fake throws or answers 500 and assert that your route refuses.

```ts
const broken = new OpenConsentry({
  baseUrl: 'http://oc.test',
  apiKey: 'oc_test_x',
  timeoutMs: 100,
  fetch: async () => { throw new Error('network') },
})
expect(isAllowed(await broken.checkGate('checkout', { customer: 'u' }).catch(() => null))).toBe(false)
```

Note that the SDK retries once on a network error, so the fake is called twice.

In Go, point the client at an `httptest.Server`:

```go
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte(`{"decision":"allow","gate":"checkout"}`))
}))
defer srv.Close()
oc := openconsentry.New(srv.URL, "oc_test_x")
```

In React tests, create the client with a fake token function and mock `fetch`, or render your own components around a stub `client` object with `checkGate`, `record`, `withdraw` and `status`.

## In CI

- Use a **test** key stored as a CI secret.
- Give each run its own customer ids and erase them afterwards.
- Do not let a failing OpenConsentry make unrelated tests flaky: unit tests mock the SDK, and only a small end-to-end job talks to a real server.
- Check [`/v1/health`](../reference/api#health) before the end-to-end job starts.
