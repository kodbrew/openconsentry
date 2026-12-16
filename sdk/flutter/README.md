# OpenConsentry for Flutter

A consent gate for Flutter apps, using [OpenConsentry](https://github.com/kodbrew/openconsentry#readme). It shows the documents a person still has to accept, each in a full-screen reader, and shows its child only after the server answers `allow`.

The package has two parts:
- **`ConsentClient`**: the client for client tokens.
- **`ConsentGate`**: the widget.

Requires Flutter 3.47+ (Dart 3.13+). Runs on Android and iOS; the reader uses [`webview_flutter`](https://pub.dev/packages/webview_flutter), and links open with [`url_launcher`](https://pub.dev/packages/url_launcher).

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

An app must never contain a secret key. Your backend issues a client token for the signed-in user (`POST /v1/client-tokens` with the secret key, or `createClientToken` in `@openconsentry/node`) and returns it to the app:

```ts
app.post('/consent-token', requireLogin, async (req, res) => {
  const { token } = await oc.createClientToken(req.user.id)
  res.set('Cache-Control', 'no-store').json({ token })
})
```

The app fetches it with its own login:

```dart
import 'dart:convert';

import 'package:http/http.dart' as http;
import 'package:openconsentry_flutter/openconsentry_flutter.dart';

final client = ConsentClient.withTokenProvider(
  baseUrl: 'https://consent.example.com',
  tokenProvider: () async {
    final res = await http.post(
      Uri.parse('https://api.example.com/consent-token'),
      headers: {'Authorization': 'Bearer ${await session.accessToken()}'},
    );
    return (jsonDecode(res.body) as Map<String, dynamic>)['token'] as String;
  },
);
```

A token lasts 15 minutes. With a provider, an expired token is replaced once and the call retried. You can also pass a fixed token: `ConsentClient(baseUrl: ..., token: ...)`.

The base URL must use `https`: the constructor throws an `ArgumentError` for plain `http` unless the host is `localhost`, `127.0.0.1` or `::1`, or you pass `allowInsecureHttp: true`. Redirects are never followed: a 3xx answer fails as a `ConsentError`, so the token is never sent to another URL.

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

The gate opens the reader as a full-screen route, so it needs a `Navigator` above it (any `MaterialApp` or `CupertinoApp` has one).

## How the gate behaves

- **Reading unlocks the box.** Each document is a card with **Read**. The reader shows the text in a web view; at the end, **Accept** ticks the box. The box can be ticked only after reading.
- **Optional documents never block.** They are unticked boxes; an unticked one is recorded as declined.
- **Continue needs every required box.** It is enabled once all required boxes are ticked, and then saves the decisions.
- **Links open outside the app.** Links in a text open in the system browser.
- **Errors keep the gate closed.** They show a message with **Try again**, and the child stays hidden.
- **New versions are caught.** If a newer version took effect meanwhile, the gate shows it instead of passing.

Parameters:
- **`language`**: language of the texts (default: the workspace's).
- **`labels`**: `ConsentLabels.en` (default), `ConsentLabels.tr`, or your own. Start from one and change what you need: `ConsentLabels.en.copyWith(submit: 'Next')`.
- **`accentColor`**: colour of buttons, links and ticked boxes. Default `#1f4fd1` in light mode and the lighter tint `#7d9fff` in dark mode, picked from the app's `Theme` brightness (at least 4.5:1 against dark surfaces: 7.38:1 on `#121212`, 5.49:1 on `#2c2c2e`). A colour you pass is used as given in both modes. Text on the accent is white or near-black, whichever has more contrast (at least 4.5:1 on both default accents).
- **`loading`**: what to show while checking (default: a spinner).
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
  loading: const Center(child: CircularProgressIndicator()),
  child: const SignupForm(),
)
```

## The client alone

`ConsentClient` has:
- `checkGate(gate, language: ...)`
- `record(gate: ..., language: ..., decisions: ..., idempotencyKey: ..., metadata: ...)`
- `withdraw(document: ..., idempotencyKey: ..., metadata: ...)`
- `status()`

```dart
final res = await client.checkGate('signup', language: 'en');
if (!isAllowed(res)) {
  final decisions = [
    for (final d in res.pending)
      DecisionInput(
        document: d.document,
        versionId: d.versionId,
        sha256: d.sha256,
        action: DecisionAction.accept,
      ),
  ];
  final receipt = await client.record(
    gate: 'signup',
    language: res.language,
    decisions: decisions,
  );
}
```

**Fail closed.** `isAllowed(res)` is true only for an explicit `allow`. Treat any thrown error, timeout or other answer as "not allowed".

Errors:
- A server error throws `ConsentError` with `status`, `code` (for example `version_mismatch`), `message` and `details`.
- A network error, or an answer larger than 16 MiB, throws the `http` package's `ClientException` (or the platform's error); a timeout throws `TimeoutException`.

Requests time out after 5 s and are retried once on network errors and 502/503/504. An expired token is replaced once. Pass your own `http.Client` with `httpClient:`, for example in tests.

## License

Apache-2.0
