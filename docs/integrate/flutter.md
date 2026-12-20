# Flutter apps

How to add a consent gate to a Flutter app with the `openconsentry_flutter` package. It is for Flutter developers who already have a backend that knows who the signed-in user is.

## Install

```sh
flutter pub add openconsentry_flutter
```

Flutter 3.32 or newer (Dart 3.8), on Android and iOS. The reader uses `webview_flutter`, and links open with `url_launcher`.

On Android 11 and later, `url_launcher` can open `mailto:` and `tel:` links in a document only if your app declares them. Add this to `android/app/src/main/AndroidManifest.xml`, inside `<manifest>`:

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

`https:` links need no entry.

## 1. Get a token from your backend

An app must never contain a secret key (`oc_live_…` or `oc_test_…`): it can do everything in your workspace, and anyone can pull it out of an app file. Your own backend, which already knows who is signed in, issues a short-lived client token (`oc_ct_…`) for that user instead.

1. The app calls your backend's `/consent-token`, with the login it already uses for your other API calls (a session cookie or your own bearer token). This is not an OpenConsentry login.
2. Your backend checks that login, then calls OpenConsentry `POST /v1/client-tokens` with `{ "customer": "<user id>" }` and the secret key.
3. OpenConsentry returns the token, and your backend passes it to the app.
4. The app calls OpenConsentry with the token. It works for that one customer, for 15 minutes.

Your backend route, with [`@openconsentry/node`](../sdk/node) in Express (Kotlin and Go work the same way, see [Backends](./backend) and [Kotlin and Java services](./kotlin#issue-client-tokens-for-apps)):

```ts
app.post('/consent-token', requireLogin, async (req, res) => {
  const { token } = await oc.createClientToken(req.user.id)
  res.set('Cache-Control', 'no-store').json({ token })
})
```

See [Backends](./backend) for other frameworks, or `POST /v1/client-tokens` in [Any language (HTTP)](./http#client-tokens). The token names one customer and lasts 15 minutes by default (`OC_CLIENT_TOKEN_TTL`). Mobile apps send no browser origin, so the workspace's allowed origins do not limit them: **the token is the limit**. Issue one only for a user who is signed in, and take the customer from your backend's own sign-in, never from the request.

## 2. Create the client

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
    if (res.statusCode != 200) throw Exception('consent token: ${res.statusCode}');
    return (jsonDecode(res.body) as Map<String, dynamic>)['token'] as String;
  },
);
```

The provider is called for the first request and again whenever the server answers 401 because the token expired; the request is then retried once. Keep one client per signed-in user, for example in your state management, and create a new one when the user signs out or changes.

## 3. Wrap the screen

```dart
class SignupScreen extends StatelessWidget {
  const SignupScreen({super.key});

  @override
  Widget build(BuildContext context) => ConsentGate(
    client: client,
    gate: 'signup',
    language: 'en',
    child: const SignupForm(),
  );
}
```

`child` is shown only after the server answers `allow`. The gate opens the reader as a full-screen route, so it needs a `Navigator` above it; any `MaterialApp` or `CupertinoApp` has one.

## What it looks like

On the iOS simulator:

| Light | Dark | Custom accent |
|---|---|---|
| ![The gate in light mode: two required documents, one read and accepted, and an optional one with a Read button](/screenshots/flutter-gate-light.webp) | ![The same gate in dark mode](/screenshots/flutter-gate-dark.webp) | ![The gate with a blue accent colour](/screenshots/flutter-gate-accent.webp) |

- Each pending document is a card with a **Read** button that opens the reader: full screen on phones, a 760 wide modal on tablets and other wide windows. **Accept** in the reader ticks the box and closes it.
- Until its box unlocks (once the document was opened, or once its text was scrolled to the end when the gate requires that), the box shows a lock and the hint "Open and read the text to accept it."; then the card shows **Read again** and a "✓ Read" mark.
- Optional documents carry an **Optional** badge and are unticked boxes that never block; an unticked one is recorded as declined.
- The footer says how many required documents are accepted ("1 of 2 required accepted"). **Continue** is grey with an outline until every required box is ticked, and saves the decisions. If saving fails, a banner says so and **Continue** tries again.
- Loading shows the title with placeholder cards; a failed check shows **Try again**.
- On screens 600 wide or more the gate is a 560 wide modal. Every control is at least 48 high, and keyboard focus shows a 2 px ring.
- Web, mail and phone links in a text open outside the app. Every other link is blocked.
- If a newer version took effect meanwhile, the gate shows it instead of passing.

## Theming

The gate and the reader follow the brightness of the app's `Theme` (so `themeMode` decides, which by default follows the phone). Set their look with the `OpenConsentryTheme` extension on your app's themes:

```dart
const ocTheme = OpenConsentryTheme(
  light: OpenConsentryColors(accent: Color(0xFF2563EB)),
  dark: OpenConsentryColors(accent: Color(0xFF608FF5)),
  cornerRadius: 12,
  fontFamily: 'IBM Plex Sans',
);

MaterialApp(
  theme: ThemeData(extensions: const [ocTheme]),
  darkTheme: ThemeData(brightness: Brightness.dark, extensions: const [ocTheme]),
  home: const SignupScreen(),
)
```

Or pass it to one gate, which also works without a `MaterialApp` theme: `ConsentGate(theme: OpenConsentryTheme.accent(const Color(0xFF2563EB)), ...)`. Its values win over the extension's.

- Per mode: `accent`, `accentForeground`, `background`, `surface`, `text`, `secondaryText`, `border` and `error`; shared: `cornerRadius` (0 to 24, default 8) and `fontFamily`. `OpenConsentryTheme.accent(color)` sets the same accent in both modes.
- Each value you leave unset falls through to the workspace's appearance (panel → Settings → Appearance), then to the OpenConsentry defaults (Seal `#0E7A6D` in light mode, `#3FB9A7` in dark mode, and the platform font).
- `accent` and `accentForeground` go together: the label colour is taken only from where the accent came from (or from your code). Set `accent` alone in code and the panel's label colour is not used; the SDK picks white or dark for your accent instead.
- Your colours are used as given. The shades derived from them adapt: with only `accent` set, the label on it is white or dark, whichever contrasts more; links and the focus ring get darker or lighter until they are readable.
- `fontFamily` must be a font your app declares in `pubspec.yaml` (a package font counts); the SDK never downloads fonts. Sizes follow the text scaler.
- In debug builds, each failed contrast check and a font the app does not declare print one warning (`[OpenConsentry] theme: accent_foreground on accent 2.15:1 < 4.5:1`). Nothing is refused, and release builds stay silent. `theme.validate(Brightness.light)` returns the failed checks, so you can assert them in your own tests.
- The old `accentColor:` parameter is removed from `ConsentGate` and `openDocument`. Use `theme: OpenConsentryTheme.accent(color)`.

The tokens, the derived colours and the panel setting are described in the [theming guide](./theming).

## Reading to the end

By default a box unlocks once its document was opened. With the gate's **Require scrolling to the end** setting in the panel, it unlocks only once the reader reached the end of the text; the reader's button reads "Scroll to the end to accept" until then. A screen can decide for itself:

```dart
ConsentGate(
  client: client,
  gate: 'signup',
  requireScrollToEnd: true,
  child: const SignupForm(),
)
```

`null` (the default) follows the gate's setting. With TalkBack or VoiceOver, reaching the last element of the text counts as the end. The gate records, with the decisions, which documents were opened, which were read to the end and whether that was required.

## Options

| Parameter | |
|---|---|
| `client`, `gate`, `child` | Required |
| `language` | Language of the texts; the workspace default when null |
| `labels` | `ConsentLabels.en` (default), `ConsentLabels.tr`, or your own: `ConsentLabels.en.copyWith(submit: 'Next')` |
| `theme` | See [Theming](#theming) |
| `offerOptional` | Also offer optional documents when the gate already allows |
| `requireScrollToEnd` | See above; null follows the gate's setting |
| `metadata` | Stored with the decisions, for example `{'screen': 'signup'}` |
| `onAllow(res, receipt)` | Called once the gate allows; `receipt` is set when decisions were just recorded |
| `onError(error)` | Called when the check or the save fails |
| `loading` | A widget shown while checking (default: the title with placeholder cards) |

## Open a single document

`openDocument` shows one document in the gate's reader (full screen on phones, a 760 wide modal on wider screens): the title, **Close** and the text, with no accept button and no progress bar. Use it for links to your terms or privacy notice anywhere in the app:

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

The reader opens at once with a loading state and fetches the document with `getDocument`; when that fails, it shows the error with **Try again** and the returned future completes with the error. Pass `version` and `language` to show a particular text, and `theme` for its look (the app `Theme`'s extension and the workspace's appearance apply too, as in the gate). Once the text is on screen, the key is added to `client.openedDocuments` (see below). Otherwise the future completes when the reader is closed.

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

| Paywall | Document opened from it |
|---|---|
| ![A paywall with a Subscribe button and the line: By tapping Subscribe you agree to Terms of Use and Privacy Notice, with both names as links](/screenshots/flutter-paywall.webp) | ![The terms of use in the reader, with only a Close button](/screenshots/flutter-document.webp) |

`recordClickwrap` accepts the gate's pending contracts and notices and sends a `presentation`: `method` `clickwrap`, the button's `action_label` (at most 80 characters), the `surface` (at most 40 characters of `a-z`, `0-9`, `_` and `-`) and `opened_documents`. With nothing to accept it sends nothing and returns an empty receipt. It throws `ConsentRequiresExplicitError` before sending anything when the gate also has pending consent documents (`explicitDocuments(res)`); its `documents` are their keys.

`opened_documents` comes from `client.openedDocuments`: the documents opened with `openDocument` in this session on this client object, in the order first opened. Only keys among the accepted documents are sent. If you show documents in your own reader, call `client.markDocumentOpened(key)` once one is on screen; `client.resetOpenedDocuments()` forgets them.

`record` takes the same object for your own flows: `record(..., presentation: Presentation(method: PresentationMethod.clickwrap, actionLabel: 'Buy', surface: 'paywall', openedDocuments: [...]))`. Without `presentation`, nothing about it is sent.

The [clickwrap guide](https://kodbrew.github.io/openconsentry/integrate/clickwrap) covers when to use it and what the evidence shows. It comes with the server release that adds clickwrap.

## Plain http in development

The base URL must use `https`. `ConsentClient` throws a `ConsentError` with code `invalid_base_url` for plain `http` unless the host is `localhost`, `127.0.0.1` or `::1`.

The iOS simulator reaches your machine at `localhost`, so `http://localhost:8080` works as is. The Android emulator reaches it at `10.0.2.2`, which is **not** covered by that exception: pass `allowInsecureHttp: true`, in debug builds only:

```dart
import 'dart:io';

import 'package:flutter/foundation.dart';

final local = Platform.isAndroid ? 'http://10.0.2.2:8080' : 'http://localhost:8080';

final client = ConsentClient.withTokenProvider(
  baseUrl: kDebugMode ? local : 'https://consent.example.com',
  allowInsecureHttp: kDebugMode && Platform.isAndroid, // never true in a release build
  tokenProvider: fetchConsentToken,
);
```

The platforms block cleartext traffic too: on Android allow it for `10.0.2.2` in a debug-only network security config, and on iOS a host other than `localhost` needs an App Transport Security exception in debug builds. Redirects are never followed: a 3xx answer fails as a `ConsentError` with code `redirect`, so the token is never sent to another URL.

## Errors and retries

- Each request times out after 5 seconds (`timeout:` on the constructor). A network error, a timeout or a 502/503/504 is retried once with the same idempotency key; a 4xx never is.
- When the check fails, the gate shows an error with **Try again** and calls `onError`. The child stays hidden.
- When saving fails, the gate calls `onError` and shows "Your answers were not saved. Try again." above **Continue**, which tries again with the same idempotency key. When the server refused the decisions (a 4xx, for example `version_mismatch`), the gate checks again first, so it shows the documents now in effect.
- `onError` always gets a `ConsentError`, with `status`, `code`, `message` and `details`. An error answer has the server's code, for example `version_mismatch`. A failure with no answer has status 0 and the code `network`, `timeout` (also when your token provider runs out of time) or `bad_response` (an answer that cannot be read, or larger than 16 MiB). A 3xx answer is `redirect`. A token that does not start with `oc_ct_` is `invalid_token` and is never sent: only client tokens are accepted. An error thrown by your token provider is `token_provider`, with the error as `cause`; it is retried once only when it is a network error or a timeout, and any other fails at once.

Pass your own `http.Client` with `httpClient:`, for example in tests.

## Check on the server too

An app can be modified, so check the gate in your backend before the step that matters, for example before creating the account or the order. See [Backends](./backend):

```ts
const res = await oc.checkGate('signup', { customer: user.id }).catch(() => null)
if (!isAllowed(res)) return reply.code(409).send({ error: 'consent_required' })
```

## Without the widget

`ConsentClient` has `checkGate`, `record`, `withdraw`, `status`, `getDocument`, `documentUrl` and `recordClickwrap`, so you can build your own screen:

```dart
final res = await client.checkGate('signup', language: 'en');
if (!isAllowed(res)) {
  // Show res.pending; after the person accepted them:
  await client.record(
    gate: 'signup',
    language: res.language,
    decisions: [
      for (final d in res.pending)
        DecisionInput(
          document: d.document,
          versionId: d.versionId,
          sha256: d.sha256,
          action: DecisionAction.accept,
        ),
    ],
  );
}
```

Treat any thrown error as "not allowed". The text in `bodyHtml` is HTML that the server sanitized; show it in a web view that opens links outside the app, as the gate's reader does. See [Your own consent screen](./custom-ui).

## Related

- [Flutter SDK](../sdk/flutter) for the package README.
- [Mobile apps](./mobile) for React Native.
- [Testing](./testing) for test keys.
