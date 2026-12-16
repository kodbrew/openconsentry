# Flutter apps

How to add a consent gate to a Flutter app with the `openconsentry_flutter` package. It is for Flutter developers who already have a backend that knows who the signed-in user is.

## Install

```sh
flutter pub add openconsentry_flutter
```

Flutter 3.47 or newer (Dart 3.13), on Android and iOS. The reader uses `webview_flutter`, and links open with `url_launcher`.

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

An app must never contain a secret key. Your backend issues a client token for the signed-in user and returns it to the app. With [`@openconsentry/node`](../sdk/node) in Express:

```ts
app.post('/consent-token', requireLogin, async (req, res) => {
  const { token } = await oc.createClientToken(req.user.id)
  res.set('Cache-Control', 'no-store').json({ token })
})
```

See [Backends](./backend) for other frameworks, or `POST /v1/client-tokens` in [Any language (HTTP)](./http#client-tokens). The token names one customer and lasts 15 minutes by default (`OC_CLIENT_TOKEN_TTL`). Mobile apps send no browser origin, so the workspace's allowed origins do not limit them: **the token is the limit**. Issue one only for a user who is signed in, and take the customer from your session.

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
      headers: {'Authorization': 'Bearer ${await session.accessToken()}'},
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

| Light | Dark |
|---|---|
| ![The gate in light mode: two required documents and one optional, each with a Read button](/screenshots/flutter-gate-light.webp) | ![The same gate in dark mode](/screenshots/flutter-gate-dark.webp) |

- Each pending document is a card with **Read**. The reader opens the text full screen; at the end, **Accept** ticks the box. A box can only be ticked after reading.
- Optional documents are unticked boxes that never block; an unticked one is recorded as declined.
- **Continue** is enabled once every required box is ticked, and saves the decisions.
- Links in a text open outside the app.
- If a newer version took effect meanwhile, the gate shows it instead of passing.

## Colours and dark mode

The gate follows the brightness of the app's `Theme`. `accentColor` sets the colour of buttons, links and ticked boxes:

```dart
ConsentGate(
  client: client,
  gate: 'signup',
  accentColor: const Color(0xFF0F766E),
  child: const SignupForm(),
)
```

Without it, the accent is `#1f4fd1` in light mode and the lighter `#7d9fff` in dark mode. A colour you pass is used as given in both modes. The text on buttons is white or near-black, whichever has more contrast with the accent.

## Options

| Parameter | |
|---|---|
| `client`, `gate`, `child` | Required |
| `language` | Language of the texts; the workspace default when null |
| `labels` | `ConsentLabels.en` (default), `ConsentLabels.tr`, or your own: `ConsentLabels.en.copyWith(submit: 'Next')` |
| `accentColor` | See above |
| `offerOptional` | Also offer optional documents when the gate already allows |
| `metadata` | Stored with the decisions, for example `{'screen': 'signup'}` |
| `onAllow(res, receipt)` | Called once the gate allows; `receipt` is set when decisions were just recorded |
| `onError(error)` | Called when the check or the save fails |
| `loading` | A widget shown while checking (default: a spinner) |

## Plain http in development

The base URL must use `https`. `ConsentClient` throws an `ArgumentError` for plain `http` unless the host is `localhost`, `127.0.0.1` or `::1`.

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

The platforms block cleartext traffic too: on Android allow it for `10.0.2.2` in a debug-only network security config, and on iOS a host other than `localhost` needs an App Transport Security exception in debug builds. Redirects are never followed: a 3xx answer fails as a `ConsentError`, so the token is never sent to another URL.

## Errors and retries

- Each request times out after 5 seconds (`timeout:` on the constructor). A network error, a timeout or a 502/503/504 is retried once with the same idempotency key; a 4xx never is.
- When the check fails, the gate shows an error with **Try again** and calls `onError`. The child stays hidden.
- When saving fails, the gate calls `onError` and checks again, so it shows the documents now in effect, or the error with **Try again**.
- `onError` gets a `ConsentError` (with `status`, `code`, for example `version_mismatch`, `message` and `details`) for an error answer, a `TimeoutException` for a timeout, or the `http` package's `ClientException` for a network error or an answer larger than 16 MiB. An error thrown by your token provider is passed on too.

Pass your own `http.Client` with `httpClient:`, for example in tests.

## Check on the server too

An app can be modified, so check the gate in your backend before the step that matters, for example before creating the account or the order. See [Backends](./backend):

```ts
const res = await oc.checkGate('signup', { customer: user.id }).catch(() => null)
if (!isAllowed(res)) return reply.code(409).send({ error: 'consent_required' })
```

## Without the widget

`ConsentClient` has `checkGate`, `record`, `withdraw` and `status`, so you can build your own screen:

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
