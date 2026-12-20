# Kotlin and Java services

How to check gates, record decisions and issue client tokens from a Kotlin or Java backend with `com.kodbrew:openconsentry`. It is for backend developers; the full call list is on the [Kotlin and Java SDK](../sdk/kotlin) page. For a consent screen in an Android app, see [Android apps](./android).

## Install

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

Java 11 or newer. Kotlin 2.1 or newer. It depends only on `kotlinx-serialization-json` and `kotlinx-coroutines-core`.

## Two clients

| Client | Where | Credential |
|---|---|---|
| `OpenConsentry` | Your server | The secret key (`oc_live_…` or `oc_test_…`) |
| `ConsentClient` | An Android or desktop app | A short-lived client token (`oc_ct_…`) from your server |

The secret key selects the workspace and mode. It stays on your server: read it from the environment or a secret store, and never ship it in an app. An app gets a client token instead, which names one customer and expires after 15 minutes by default (`OC_CLIENT_TOKEN_TTL`).

```kotlin
import com.kodbrew.openconsentry.*

val oc = OpenConsentry("https://consent.example.com", System.getenv("OPENCONSENTRY_KEY"))
```

Create it once and share it. In Kotlin the calls are `suspend` functions. From Java, `blocking()` gives the same calls as plain methods; call them off the UI thread.

## Check a gate

```kotlin
val res = runCatching { oc.checkGate("checkout", customer = user.id, language = "en") }.getOrNull()
if (!isAllowed(res)) {
    // Not allowed: show res.pending, or block. Errors and timeouts land here too.
    return
}
```

`isAllowed` is true only for an explicit `allow`; pass `null` for a failed call so a failure can never pass. Use your own user id as the customer.

```java
OpenConsentry.Blocking oc = new OpenConsentry("https://consent.example.com", System.getenv("OPENCONSENTRY_KEY")).blocking();

GateResult res;
try {
    res = oc.checkGate("checkout", userId, "en");
} catch (Exception e) {
    res = null; // fail closed
}
if (!Consent.isAllowed(res)) {
    // block
}
```

## Record decisions

When your service shows the documents itself, record what the person decided. `accepting` and `declining` copy the `versionId` and `sha256` you received.

```kotlin
// shown: the documents from res.pending that the person saw
val receipt = oc.record(
    RecordInput(
        customer = user.id,
        gate = "checkout",
        language = "en",
        decisions = shown.map(::accepting), // or ::declining
        ip = clientIp,
        userAgent = userAgent,
        metadata = buildJsonObject { put("screen", "checkout") },
    ),
)
if (isAllowed(receipt.gate)) {
    // continue
}
```

- `idempotencyKey` is generated when null and reused across the SDK's own retry. If you retry a failed call yourself, pass the same key each time.
- With `gate` set, `receipt.gate` is the gate's answer after the decisions.
- `ip` and `userAgent` are the end user's, not your server's.

Withdraw a consent with `oc.withdraw(WithdrawInput(customer = user.id, document = "marketing"))`.

## Issue client tokens for apps

An Android, iOS or Flutter app never gets the secret key. It asks your backend for a client token, and your backend issues one only for a signed-in user:

```kotlin
// Ktor
post("/consent-token") {
    val user = call.principal<UserIdPrincipal>() ?: return@post call.respond(HttpStatusCode.Unauthorized)
    val token = runCatching { oc.createClientToken(user.name).token }.getOrNull()
        ?: return@post call.respond(HttpStatusCode.BadGateway)
    call.response.header(HttpHeaders.CacheControl, "no-store")
    call.respondText("""{"token":"$token"}""", ContentType.Application.Json)
}
```

```java
// Spring
@PostMapping("/consent-token")
ResponseEntity<Map<String, String>> consentToken(@AuthenticationPrincipal AppUser user) throws Exception {
    ClientToken token = oc.createClientToken(user.getId()); // oc is OpenConsentry.Blocking
    return ResponseEntity.ok().cacheControl(CacheControl.noStore()).body(Map.of("token", token.getToken()));
}
```

The token names one customer, so take the customer from your session, never from the request. Mobile apps send no browser origin, so the workspace's allowed origins do not limit them: the token is the limit. See [Android apps](./android) for how an app fetches and uses the token.

## In an app

`ConsentClient` acts for the token's customer only. Give it a function that fetches a token from your backend; when a token expires (401), the client fetches a new one once and retries.

```kotlin
val client = ConsentClient("https://consent.example.com") { api.consentToken() } // a suspend call to your backend

val res = runCatching { client.checkGate("signup", language = "en") }.getOrNull()
when {
    res == null -> showError() // the check failed: keep the step closed
    isAllowed(res) -> proceed()
    else -> {
        // Show res.pending; after the person accepted them:
        client.record(res.pending.map(::accepting), gate = "signup", language = res.language)
    }
}
```

It has `checkGate`, `record`, `withdraw`, `status`, `getDocument`, `documentUrl` and `recordClickwrap`. From Java, use `ConsentClient.withTokenSupplier(baseUrl, () -> backend.fetchConsentToken()).blocking()`; the supplier runs on a background thread and may block. For a ready-made screen, use the [Compose gate](./android).

## Open a single document

`getDocument` reads one document as the customer would see it: the current version's text (`bodyHtml`), its `category`, its `publicUrl` and the versions in effect. Pass `version` for an older version that is still listed, and `language` for another language.

```kotlin
val terms = client.getDocument("terms", language = "en")
terms.versions?.forEach { println("v${it.version} from ${it.effectiveAt}: ${it.languages}") }

// A link to the document's public page, or null when its public link is off in the panel or the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL.
val url: String? = client.documentUrl("terms")
```

On Android, the [Android SDK](./android#open-a-single-document) (`openconsentry-android`) shows the document in its reader: get a `DocumentReader` with `rememberDocumentReader(client)`, put `DocumentReaderSheet(reader)` on the screen and call `reader.openDocument("terms")`. The reader also remembers that the customer opened it.

## Purchase buttons (clickwrap)

A document has a `category`: `consent`, `contract` or `notice`. Contracts (terms of use, a sales contract) and notices (a privacy notice) may be accepted by tapping a purchase button, with the documents named next to it. Consent (for example KVKK explicit consent, marketing) never may: it needs its own unticked box, so ask for it with a consent form first.

Your app draws the sentence next to the button, from the gate's pending contracts and notices, with each name as a link that opens the document:

```kotlin
val res = client.checkGate("paywall", language = "en")
val docs = clickwrapDocuments(res) // the pending contracts and notices
// "By tapping Subscribe you agree to Terms of use and Privacy notice."
// Each name opens the document: on Android with reader.openDocument(doc.document),
// or in a browser at client.documentUrl(doc.document).

// When the button is tapped:
try {
    client.recordClickwrap(res, actionLabel = "Subscribe", surface = "paywall")
} catch (e: ConsentRequiresExplicitException) {
    // e.documents need explicit consent: show them with a consent form, then check the gate again
}
```

`recordClickwrap` accepts the gate's pending contracts and notices and sends a `presentation`: `method` `clickwrap`, the button's `action_label`, the `surface` and `opened_documents`. It throws `ConsentRequiresExplicitException`, a `ConsentException`, before sending anything when the gate also has pending consent documents.

`opened_documents` comes from `client.openedDocuments`, the documents opened in this session on this client object. The Android SDK's reader adds to it; if you show documents yourself, call `client.markDocumentOpened(key)` once one is on screen.

The server SDK takes the same object: `RecordInput(..., presentation = Presentation(Presentation.CLICKWRAP, actionLabel = "Buy", surface = "web_checkout"))`.

The [clickwrap guide](https://kodbrew.github.io/openconsentry/integrate/clickwrap) covers when to use it and what the evidence shows. It comes with the server release that adds clickwrap.

## https only

Both clients refuse a base URL that is not `https`, with an `IllegalArgumentException` from the constructor. Plain `http` is allowed only for `localhost`, `127.0.0.1` and `::1`, so a local server works without changes:

```kotlin
val oc = OpenConsentry("http://localhost:8080", System.getenv("OPENCONSENTRY_KEY"))
```

For any other host over `http`, for example a test server on your network, pass `allowInsecureHttp = true`. Use it only in development. Redirects are never followed, so a key or token is never sent to another URL; a 3xx answer fails as a `ConsentException` with code `redirect`.

## Errors and retries

- Every call throws only `ConsentException`, with `status`, `code`, `message` and `details`. For an error answer, `code` is one of the [API error codes](../reference/api#errors), or `http_error` when the answer had no error body.
- A failure with no answer has `status` 0: `network` or `timeout` (the original is the `cause`), or `bad_response` for an answer that cannot be read or is larger than 16 MiB. A 3xx answer is `redirect`.
- `ConsentClient` accepts only client tokens: a token that does not start with `oc_ct_` is `invalid_token` and is never sent. An error your token function throws is `token_provider`, with the original as `cause`.

```kotlin
try {
    oc.record(input)
} catch (e: ConsentException) {
    when (e.code) {
        "version_mismatch" -> {
            // a newer version took effect: check the gate again and show the new text
        }
        else -> {
            // network, timeout or anything else: keep the gate closed
        }
    }
}
```

Each attempt times out after `timeoutMillis` (default 5000), a constructor argument of both clients. A dropped connection, a timeout or a 502/503/504 is retried once with the same idempotency key; a 4xx is never retried. Keep the timeout short: the check sits on your user's path. Whatever the error, the gate is **not allowed**.

## Related

- [Kotlin and Java SDK](../sdk/kotlin) for every call and field.
- [Android apps](./android) for the Compose `ConsentGate`.
- [Any language (HTTP)](./http) for the raw requests.
