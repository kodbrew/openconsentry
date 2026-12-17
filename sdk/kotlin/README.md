# OpenConsentry Kotlin/JVM SDK

Client for [OpenConsentry](https://github.com/kodbrew/openconsentry#readme) in Kotlin and Java. Use it to:
- check consent gates;
- record what a customer accepted, as evidence;
- read a customer's state;
- issue short-lived tokens for apps.

It has two clients:
- `OpenConsentry`, for your server, with the secret key;
- `ConsentClient`, for an Android or desktop app, with a short-lived client token.

```kotlin
// build.gradle.kts
dependencies {
    implementation("com.kodbrew:openconsentry:0.1.0")
}
```

```xml
<!-- Maven -->
<dependency>
  <groupId>com.kodbrew</groupId>
  <artifactId>openconsentry</artifactId>
  <version>0.1.0</version>
</dependency>
```

Java 11 or newer. On Android it uses only what Android has: `HttpURLConnection` (not `java.net.http`) and no `java.time`. Your app needs the `INTERNET` permission. Dependencies: `kotlinx-serialization-json` and `kotlinx-coroutines-core`.

## Gate a step (server)

```kotlin
import com.kodbrew.openconsentry.*

val oc = OpenConsentry("https://consent.example.com", System.getenv("OPENCONSENTRY_KEY"))

val res = runCatching { oc.checkGate("checkout", customer = user.id, language = "tr") }.getOrNull()
if (!isAllowed(res)) {
    // Show res.pending (each has title, bodyHtml, versionId, sha256), or block.
}

// After the customer accepted what you showed:
oc.record(RecordInput(customer = user.id, gate = "checkout", decisions = res!!.pending.map(::accepting), ip = ip, userAgent = ua))
```

`isAllowed` is true only for an explicit `allow`. Errors, timeouts and `null` count as not allowed. Keep it that way: never let a failed check pass.

From Java, `blocking()` gives the same calls as plain methods. Call them off the UI thread.

```java
import com.kodbrew.openconsentry.*;

OpenConsentry.Blocking oc = new OpenConsentry("https://consent.example.com", System.getenv("OPENCONSENTRY_KEY")).blocking();

GateResult res;
try {
    res = oc.checkGate("checkout", userId, "tr");
} catch (Exception e) {
    res = null; // fail closed
}
if (!Consent.isAllowed(res)) {
    // Show res.getPending() when res is not null, or block.
}

// After the customer accepted what you showed:
List<DecisionInput> decisions = new ArrayList<>();
for (ConsentDocument d : shown) decisions.add(Consent.accepting(d));
oc.record(new RecordInput(userId, decisions, "checkout"));
```

## Calls

| Method | |
|---|---|
| `checkGate(gate, customer, language?)` | `allow` or `consent_required`, with the pending documents and their text |
| `record(RecordInput(customer, decisions, gate?, language?, idempotencyKey?, ip?, userAgent?, metadata?, presentation?))` | Store accept/decline decisions. An idempotency key is generated when omitted. |
| `withdraw(WithdrawInput(customer, document))` | Withdraw the latest acceptance |
| `customer(id)` | Which version of each document they accepted, and whether it is current |
| `updateCustomer(id, displayName?, email?)` | Display data for the panel |
| `customerEvents(id)` / `exportCustomer(id)` | History, or an evidence bundle with chain verification (as a `JsonElement`) |
| `eraseCustomer(id)` | Remove personal data. Decisions stay, unlinked. |
| `createClientToken(customer)` | A 15-minute token for `ConsentClient` or the browser SDK |
| `documents(language?)` / `document(key, language?)` / `documentVersion(key, n, language?)` | Published texts |
| `importEvents(system, events)` | Bring in decisions from a previous system (needs an import key) |

Fields use Kotlin names (`versionId`, `bodyHtml`); on the wire they are the API's JSON names (`version_id`, `body_html`). Times are RFC 3339 strings in UTC, as the server sends them.

A gate check also carries `theme` (the workspace's Appearance for the consent screens, only the values set in the panel, as a `ConsentTheme`) and `requireScrollToEnd` (the gate's scroll setting); `getDocument` carries `theme` too. A malformed theme value is left out and never fails the call. `Presentation` takes `scrolledDocuments` and `scrollRequired` for a consent screen that tracks scrolling; see [Theming](https://kodbrew.github.io/openconsentry/integrate/theming).

## In an app

Your app must never contain a secret key (`oc_live_…` or `oc_test_…`). A secret key can do everything in your workspace, and anyone can pull it out of an app file or a web page. Instead, your own backend, which already knows who is signed in, asks OpenConsentry for a short-lived **client token** (`oc_ct_…`) for that user and hands it to the app. The token works for one customer and one mode, and expires after 15 minutes.

How the token gets to the app:

```text
1. App ──────────► Your backend       POST /consent-token  (the app's usual login)
2.                 Your backend ────► OpenConsentry        POST /v1/client-tokens  { "customer": "<user id>" }  (secret key)
3.                 Your backend ◄──── OpenConsentry        { "token": "oc_ct_…" }
4. App ◄────────── Your backend       { "token": "oc_ct_…" }
5. App ──────────► OpenConsentry      checks and records, using the client token
```

Step 1 is not an OpenConsentry login. It is whatever your app already uses to call your own backend (a session cookie, or your own bearer token), and your backend checks it as it does for any other route. The customer is the id of that signed-in user, taken on the server, never from the request.

Your backend, in Node (Express) with `@openconsentry/node`:

```ts
import { OpenConsentry } from '@openconsentry/node'

const oc = new OpenConsentry({ baseUrl: 'https://consent.example.com', apiKey: process.env.OPENCONSENTRY_KEY! }) // the secret key stays here

app.post('/consent-token', requireLogin, async (req, res) => {
  const { token } = await oc.createClientToken(req.user.id)
  res.set('Cache-Control', 'no-store').json({ token })
})
```

Or in Kotlin (Ktor) with `com.kodbrew:openconsentry`:

```kotlin
val oc = OpenConsentry("https://consent.example.com", System.getenv("OPENCONSENTRY_KEY")) // the secret key stays here

post("/consent-token") {
    val user = call.principal<UserIdPrincipal>() ?: return@post call.respond(HttpStatusCode.Unauthorized)
    val token = runCatching { oc.createClientToken(user.name).token }.getOrNull()
        ?: return@post call.respond(HttpStatusCode.BadGateway)
    call.response.header(HttpHeaders.CacheControl, "no-store")
    call.respondText("""{"token":"$token"}""", ContentType.Application.Json)
}
```

Any other language can call `POST /v1/client-tokens` itself; the Go SDK has `CreateClientToken` too.

In the app (Android or desktop), the function you give `ConsentClient` calls your backend's `/consent-token` with that same login and returns the token:

```kotlin
val client = ConsentClient("https://consent.example.com") {
    // yourBackend is your app's existing login and API client, not part of OpenConsentry.
    // This suspend call does POST /consent-token with that login and returns the "token" field.
    yourBackend.consentToken()
}

val res = runCatching { client.checkGate("signup", language = "en") }.getOrNull()
if (!isAllowed(res)) {
    // Show res!!.pending, then:
    client.record(res!!.pending.map(::accepting), gate = "signup")
}
```

A token lasts 15 minutes. When it expires (the server answers 401), the client calls your function again to get a new one and retries once, so you do not refresh anything yourself.

**No backend?** Without one there is nothing to hold the secret key or to say who the user is, so the app cannot record acceptance: a recorded decision must be tied to a verified user. What you can do is show a document read-only. Turn on **Public link** for the document in the panel, then link to its public page (`https://<your server>/doc/<workspace>/<document>`, the `public_url` the API returns). Anyone can open that page without a token.

| Method | |
|---|---|
| `checkGate(gate, language?)` | The gate's answer for the token's customer |
| `record(decisions, gate?, language?, idempotencyKey?, metadata?)` | Store decisions |
| `withdraw(document, idempotencyKey?, metadata?)` | Withdraw the latest acceptance |
| `status()` | Which version of each document the customer accepted |
| `getDocument(key, version?, language?)` | One document with its text, `category`, `publicUrl` and the versions in effect |
| `documentUrl(key)` | The document's public page, or null when its public link is off or the server has no OC_PUBLIC_URL |
| `recordClickwrap(gate, actionLabel, surface, language?, idempotencyKey?, metadata?)` | Accept the gate's pending contracts and notices with a purchase button |

`ConsentClient(baseUrl, token)` takes a fixed token instead; then a 401 is an error. From Java:

```java
ConsentClient.Blocking client = ConsentClient.withTokenSupplier(
        "https://consent.example.com", () -> backend.fetchConsentToken()).blocking();
GateResult res = client.checkGate("signup", "en");
```

## Open a single document

```kotlin
val terms = client.getDocument("terms", language = "en") // bodyHtml, category, publicUrl, versions
val url: String? = client.documentUrl("terms")           // null when the public link is off or the server has no OC_PUBLIC_URL
```

## Purchase buttons (clickwrap)

Documents have a `category`: `consent`, `contract` or `notice`. Contracts and notices may be accepted with a tap on a purchase button, with the documents named next to it; consent never may.

```kotlin
val res = client.checkGate("paywall")
// Name clickwrapDocuments(res) next to the button, each opening the document, then on tap:
try {
    client.recordClickwrap(res, actionLabel = "Subscribe", surface = "paywall")
} catch (e: ConsentRequiresExplicitException) {
    // e.documents need explicit consent: ask for them with a consent form first
}
```

It sends `presentation` with `opened_documents` from `client.openedDocuments`, which the Android SDK's reader fills in; a reader of your own calls `client.markDocumentOpened(key)`. See the [clickwrap guide](https://kodbrew.github.io/openconsentry/integrate/clickwrap) (published with the server release that adds clickwrap).

## Errors

An error answer from the server throws `OpenConsentryException`, with `status`, `code`, `message` and `details`; `code` matches the [API error codes](https://kodbrew.github.io/openconsentry/reference/api#errors). A network failure or a timeout throws `java.io.IOException` (`SocketTimeoutException` for a timeout). Catch both and treat the gate as closed.

## Timeouts

Each attempt times out after `timeoutMillis` (default 5000), a constructor argument of both clients. A dropped connection, a timeout or a 502/503/504 is retried once with the same idempotency key; a 4xx is never retried. Keep the timeout short: a gate check sits on your user's path.

The base URL must use `https`: both clients refuse plain `http` unless the host is `localhost`, `127.0.0.1` or `::1`, or you pass `allowInsecureHttp = true`; redirects are never followed, so a 3xx fails as an `OpenConsentryException`.

## License

Apache-2.0
