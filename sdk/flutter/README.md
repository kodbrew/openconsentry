# OpenConsentry for Flutter

A consent gate for Flutter apps, using [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). It shows the documents a person still has to accept, each in a reader, and shows its child only after the server answers `allow`.

The package has three parts:
- **`ConsentClient`**: the client for client tokens.
- **`ConsentGate`**: the widget.
- **`openDocument`**: shows one document in the same reader, for example from links next to a purchase button.

Requires Flutter 3.32+ (Dart 3.8+). Runs on Android and iOS; the reader uses [`webview_flutter`](https://pub.dev/packages/webview_flutter), and links open with [`url_launcher`](https://pub.dev/packages/url_launcher).

## Install

```sh
flutter pub add openconsentry_flutter
```

On Android 11 and later, `url_launcher` can only open `mailto:` and `tel:` links found in a document if your app declares them. Add this to `android/app/src/main/AndroidManifest.xml`, inside `<manifest>`:

```xml
<queries>
  <intent>
    <action android:name="android.intent.action.SENDTO" />
    <data android:scheme="mailto" />
  </intent>
  <intent>
    <action android:name="android.intent.action.DIAL" />
    <data android:scheme="tel" />
  </intent>
</queries>
```

`https:` links need no entry. Without it, tapping an email or phone link in a document does nothing.

## Get a client token from your backend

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

In the app, the token provider calls your backend's `/consent-token` with that same login and returns the token:

```dart
import 'dart:convert';

import 'package:http/http.dart' as http;
import 'package:openconsentry_flutter/openconsentry_flutter.dart';

final client = ConsentClient.withTokenProvider(
  baseUrl: 'https://consent.example.com',
  tokenProvider: () async {
    final res = await http.post(
      Uri.parse('https://api.example.com/consent-token'),
      // yourBackend is your app's existing login to its own backend, not part of OpenConsentry.
      headers: {'Authorization': await yourBackend.authHeader()},
    );
    if (res.statusCode != 200) {
      throw StateError('consent token: HTTP ${res.statusCode}');
    }
    return (jsonDecode(res.body) as Map<String, dynamic>)['token'] as String;
  },
);
```

A token lasts 15 minutes. With a provider, an expired token is replaced once and the call retried, so you do not refresh anything yourself. You can also pass a fixed token: `ConsentClient(baseUrl: ..., token: ...)`.

**No backend?** Without one there is nothing to hold the secret key or to say who the user is, so the app cannot record acceptance: a recorded decision must be tied to a verified user. What you can do is show a document read-only. Turn on **Public link** for the document in the panel, then link to its public page (`https://<your server>/doc/<workspace>/<document>`, the `public_url` the API returns). Anyone can open that page without a token. Copy that address from the panel. (`client.documentUrl('terms')` returns it too, but it needs a client token, so it is for apps that have a backend.)

The base URL must use `https`: the constructor throws a `ConsentError` `invalid_base_url` for plain `http` (or any other scheme) unless the host is `localhost`, `127.0.0.1` or `::1`, or you pass `allowInsecureHttp: true`. Redirects are never followed: a 3xx answer fails as a `ConsentError`, so the token is never sent to another URL.

Mobile requests carry no browser origin, so the workspace's allowed origins don't apply to them. The client token alone limits what the app can do: one customer, for 15 minutes.

## Use

```dart
class SignupScreen extends StatelessWidget {
  const SignupScreen({super.key});

  @override
  Widget build(BuildContext context) => ConsentGate(
    client: client,
    gate: 'signup',
    language: 'tr',
    labels: ConsentLabels.tr,
    child: const SignupForm(),
  );
}
```

Create the client once, outside `build` (a top-level or `State` field, your service locator or provider). A new client starts a new check, so `ConsentGate(client: ConsentClient(...))` inside `build` checks again on every rebuild.

The gate opens the reader as a full-screen route, so it needs a `Navigator` above it (any `MaterialApp` or `CupertinoApp` has one).

## How the gate behaves

- **Reading unlocks the box.** Each document is a card with a **Read** button. The reader shows the text in a web view, full screen on phones and as a 760 wide modal on wider screens; **Accept** ticks the box. Until its box unlocks (once the document was opened, or once its text was scrolled to the end when the gate requires that), the box shows a lock and a hint; then the card shows **Read again** and a "✓ Read" mark.
- **Reading to the end, when required.** With the gate's **Require scrolling to the end** setting in the panel, or `requireScrollToEnd: true`, a box unlocks only once the reader reached the end of the text ("Scroll to the end to accept" until then). With TalkBack or VoiceOver, reaching the last element counts as the end.
- **Optional documents never block.** They carry an **Optional** badge and are unticked boxes; an unticked one is recorded as declined.
- **Continue needs every required box.** The footer says how many are accepted ("1 of 2 required accepted"); **Continue** is grey with an outline until all are ticked, and then saves the decisions with what was opened and read to the end. If saving fails, a banner says so and **Continue** tries again with the same idempotency key while the request is the same; any change takes a new key. When the save got no answer and only the presentation or metadata changed (another document opened, say), **Continue** first checks the gate: if the save did land, it is not recorded again. Changed decisions are always recorded.
- **Links open outside the app.** Web, mail and phone links in a text open in the system browser or app; every other link is blocked.
- **Errors keep the gate closed.** They show a message with **Try again**, and the child stays hidden.
- **New versions are caught.** If a newer version took effect meanwhile, the gate shows it instead of passing.

Parameters:
- **`language`**: language of the texts (default: the workspace's).
- **`labels`**: `ConsentLabels.en` (default), `ConsentLabels.tr`, or your own. Start from one and change what you need: `ConsentLabels.en.copyWith(submit: 'Next')`.
- **`theme`**: the look; see [Theming](#theming).
- **`requireScrollToEnd`**: `true` or `false` decides for this screen; `null` (default) follows the gate's setting.
- **`loading`**: what to show while checking (default: the title with placeholder cards).
- **`onAllow`** and **`onError`**: callbacks. `onAllow` gets the receipt when decisions were just recorded.
- **`metadata`**: stored with the decisions, for example `{'screen': 'signup'}`.
- **`offerOptional`**: also offer optional documents when the gate already allows.

```dart
ConsentGate(
  client: client,
  gate: 'signup',
  offerOptional: true,
  metadata: const {'screen': 'signup'},
  onAllow: (res, receipt) => debugPrint('allowed ${res.gate}'),
  onError: (error) => debugPrint('consent error $error'),
  child: const SignupForm(),
)
```

## Theming

The gate and the reader follow the brightness of the app's `Theme`. Set their look with the `OpenConsentryTheme` extension on your themes, or pass one to a gate (its values win, and it works without a `MaterialApp` theme):

```dart
const ocTheme = OpenConsentryTheme(
  light: OpenConsentryColors(accent: Color(0xFF2563EB)),
  dark: OpenConsentryColors(accent: Color(0xFF608FF5)),
  cornerRadius: 12,
);

MaterialApp(
  theme: ThemeData(extensions: const [ocTheme]),
  darkTheme: ThemeData(brightness: Brightness.dark, extensions: const [ocTheme]),
  home: const SignupScreen(),
);

// Or for one gate:
ConsentGate(
  client: client,
  gate: 'signup',
  theme: OpenConsentryTheme.accent(const Color(0xFF2563EB)),
  child: const SignupForm(),
);
```

- Per mode: `accent`, `accentForeground`, `background`, `surface`, `text`, `secondaryText`, `border`, `error`; shared: `cornerRadius` (0 to 24, default 8) and `fontFamily` (a font your app declares; never downloaded).
- Each value you leave unset falls through to the workspace's appearance set in the panel, then to the OpenConsentry defaults (accent `#0E7A6D` in light mode, `#3FB9A7` in dark mode). `accent` and `accentForeground` are a pair: set `accent` alone in code and the panel's `accent_foreground` is ignored; the label on your accent is computed (white or dark).
- Shades derived from your colours (pressed, links, focus ring, the label on the accent when you set none) adapt to stay readable.
- In debug builds a failed contrast check or a missing font prints one warning, for example `[OpenConsentry] theme: accent_foreground on accent 2.15:1 < 4.5:1`; release builds stay silent. `theme.validate(Brightness.light)` returns the failed checks for your own tests.

See [Theming the consent UI](https://kodbrew.github.io/openconsentry/integrate/theming) for the tokens and the panel setting.

## The client alone

`ConsentClient` has:
- `checkGate(gate, language: ...)`
- `record(gate: ..., language: ..., decisions: ..., idempotencyKey: ..., metadata: ...)`
- `withdraw(document: ..., idempotencyKey: ..., metadata: ...)`
- `status()`
- `getDocument(key, version: ..., language: ...)` and `documentUrl(key)`
- `recordClickwrap(gate, actionLabel: ..., surface: ...)`

With your own screen, record only what the person saw and chose there. `ConsentGate` does this for you.

```dart
final res = await client.checkGate('signup', language: 'en');
if (isAllowed(res)) {
  showSignupForm();
} else {
  // Your screen shows res.pending and returns the versions the person ticked.
  final ticked = await showMyConsentScreen(res.pending);
  final receipt = await client.record(
    gate: 'signup',
    language: res.language,
    decisions: [
      for (final d in res.pending)
        DecisionInput(
          document: d.document,
          versionId: d.versionId,
          sha256: d.sha256,
          action: ticked.contains(d.versionId)
              ? DecisionAction.accept
              : DecisionAction.decline,
        ),
    ],
  );
  if (isAllowed(receipt.gate)) showSignupForm();
}
```

**Fail closed.** `isAllowed(res)` is true only for an explicit `allow`. Treat any thrown error, timeout or other answer as "not allowed".

Errors: every call throws a `ConsentError` with `status`, `code`, `message` and `details`, so one `on ConsentError` catches them all.
- A server error has the HTTP `status` and the server's `code`, for example 409 `version_mismatch`.
- With no usable answer `status` is 0 and `code` says why: `network` (the request did not get through), `timeout`, `bad_response` (an answer that is not what the API sends, or one larger than 16 MiB), `invalid_token`, `bad_request` (a request that cannot be sent as JSON, for example metadata with a `DateTime`), `token_provider` or `invalid_base_url` (thrown by the constructor).
- A redirect is never followed: a 3xx answer fails with its `status` and `code` `redirect`.
- `ConsentRequiresExplicitError` is the `ConsentError` (422 `consent_requires_explicit`) for documents that need explicit consent; see [Purchase buttons](#purchase-buttons-clickwrap).
- An error your token provider throws is `token_provider`, with the error in `cause`; a network error (`http.ClientException`) is `network` and a provider slower than `tokenTimeout` (default 5 s) is `timeout`.

```dart
try {
  final res = await client.checkGate('signup');
  if (isAllowed(res)) showSignupForm();
} on ConsentError catch (e) {
  // Not allowed (fail closed). e.status == 0 means no answer came.
  showError(e.code == 'network' ? 'You are offline' : 'Try again');
}
```

Requests time out after 5 s and are retried once on network errors, timeouts and 502/503/504. An expired token is replaced once. An error your token provider throws is retried once only when it is a network error or a timeout; any other fails at once as `token_provider`. Pass your own `http.Client` with `httpClient:`, for example in tests.

## Open a single document

`openDocument` shows one document in the gate's reader (full screen on phones, a 760 wide modal on wider screens): the title, **Close** and the text, with no accept button. Use it for links to your terms or privacy notice anywhere in the app:

```dart
TextButton(
  onPressed: () => openDocument(
    context,
    client,
    'terms',
    labels: ConsentLabels.tr, // the Close button's text is labels.close
  ).catchError(showError),
  child: const Text('Kullanım koşulları'),
)
```

The reader opens at once with a loading state and fetches the document with `getDocument`; when that fails, it shows the error with **Try again** and the returned future completes with the error. Pass `version` and `language` to show a particular text, and `theme` for its look. Once the text is on screen, the key is added to `client.openedDocuments` (see below). Otherwise the future completes when the reader is closed.

Without the reader, `getDocument` returns the document as the customer would see it: the text (`bodyHtml`), its `category`, its `publicUrl` and the versions in effect.

```dart
final terms = await client.getDocument('terms', language: 'en');
for (final v in terms.versions ?? const <DocumentVersion>[]) {
  debugPrint('v${v.version} from ${v.effectiveAt}: ${v.languages}');
}

// The document's public web page, or null when its public link is off in the panel or the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL.
final url = await client.documentUrl('terms');
```

## Purchase buttons (clickwrap)

A document has a `category`: `consent`, `contract` or `notice` (constants in `DocumentCategory`). Contracts (terms of use, a sales contract) and notices (a privacy notice) may be accepted by tapping a purchase button, with the documents named next to it. Consent (for example KVKK explicit consent, marketing) never may: it needs its own unticked box, so ask for it with `ConsentGate` first. A document without a category counts as consent.

Your app draws the sentence next to the button, from the gate's pending contracts and notices (`clickwrapDocuments`), with each name as a link that opens the document:

```dart
class Paywall extends StatefulWidget {
  const Paywall({super.key, required this.res});

  /// From client.checkGate('paywall').
  final GateResult res;

  @override
  State<Paywall> createState() => _PaywallState();
}

class _PaywallState extends State<Paywall> {
  // The pending contracts and notices: the documents the button accepts.
  late final _docs = clickwrapDocuments(widget.res);
  late final _taps = [
    for (final d in _docs) TapGestureRecognizer()..onTap = () => _open(d),
  ];

  @override
  void dispose() {
    for (final t in _taps) {
      t.dispose();
    }
    super.dispose();
  }

  // Opens the exact text being accepted. For a web page instead, open
  // await client.documentUrl(d.document) with url_launcher.
  void _open(ConsentDocument d) => openDocument(
    context,
    client,
    d.document,
    version: d.version,
    language: d.language,
  ).catchError(showError);

  Future<void> _subscribe() async {
    try {
      await client.recordClickwrap(
        widget.res,
        actionLabel: 'Subscribe',
        surface: 'paywall',
      );
    } on ConsentRequiresExplicitError catch (e) {
      // e.documents need explicit consent: show them with ConsentGate, then
      // check the gate again.
      return showConsentGate(e.documents);
    }
    await startPurchase();
  }

  @override
  Widget build(BuildContext context) => Column(
    children: [
      FilledButton(onPressed: _subscribe, child: const Text('Subscribe')),
      if (_docs.isNotEmpty)
        // "By tapping Subscribe you agree to Terms of use and Privacy notice."
        Text.rich(
          TextSpan(
            style: const TextStyle(fontSize: 13),
            children: [
              const TextSpan(text: 'By tapping Subscribe you agree to '),
              for (final (i, d) in _docs.indexed) ...[
                if (i > 0)
                  TextSpan(text: i == _docs.length - 1 ? ' and ' : ', '),
                TextSpan(
                  text: d.title,
                  style: const TextStyle(decoration: TextDecoration.underline),
                  recognizer: _taps[i],
                ),
              ],
              const TextSpan(text: '.'),
            ],
          ),
        ),
    ],
  );
}
```

`recordClickwrap` accepts the gate's pending contracts and notices and sends a `presentation`: `method` `clickwrap`, the button's `action_label` (at most 80 characters), the `surface` (at most 40 characters of `a-z`, `0-9`, `_` and `-`) and `opened_documents`. With nothing to accept it sends nothing and returns an empty receipt. It throws `ConsentRequiresExplicitError` before sending anything when the gate also has pending consent documents (`explicitDocuments(res)`); its `documents` are their keys. The server's own 422 `consent_requires_explicit`, for a gate result that went stale, throws the same error.

`opened_documents` comes from `client.openedDocuments`: the documents opened with `openDocument` in this session on this client object, in the order first opened. Only keys among the accepted documents are sent. If you show documents in your own reader, call `client.markDocumentOpened(key)` once one is on screen; `client.resetOpenedDocuments()` forgets them.

`record` takes the same object for your own flows: `record(..., presentation: Presentation(method: PresentationMethod.clickwrap, actionLabel: 'Buy', surface: 'paywall', openedDocuments: [...]))`. Without `presentation`, nothing about it is sent.

The [clickwrap guide](https://kodbrew.github.io/openconsentry/integrate/clickwrap) covers when to use it and what the evidence shows. It comes with the server release that adds clickwrap.

## License

Apache-2.0
