import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:openconsentry_flutter/openconsentry_flutter.dart';
import 'package:openconsentry_flutter/src/consent_gate.dart';
import 'package:openconsentry_flutter/src/reader.dart';
import 'package:openconsentry_flutter/src/ui.dart';

import 'fixtures.dart';

/// Golden images of the gate and the reader. Fonts render differently per
/// OS, so the images are compared on macOS only (where they were recorded
/// with `flutter test --update-goldens test/golden_test.dart`); elsewhere
/// every scene still builds and lays out, without the comparison.
///
/// Text uses Roboto from the Flutter SDK (also standing in for the label
/// monospace), so the images show words rather than the test font's boxes.
void main() {
  var fonts = false;
  final compare = Platform.isMacOS;

  setUpAll(() async {
    fonts = await _loadFonts();
  });

  setUp(() {
    // A web view needs a device; this stand-in draws a few paragraphs in the
    // reader's colours.
    readerViewBuilder = (context, html, onEnd, onProgress) =>
        _FakePage(onEnd: onEnd, onProgress: onProgress);
  });

  Future<void> shoot(WidgetTester tester, String name) async {
    if (compare && fonts) {
      await expectLater(
        find.byType(MaterialApp),
        matchesGoldenFile('goldens/$name.png'),
      );
    }
  }

  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 6; i++) {
      await tester.pump(const Duration(milliseconds: 50));
    }
    await tester.pump(const Duration(seconds: 1));
  }

  Future<void> pumpApp(
    WidgetTester tester, {
    required Size size,
    required Widget home,
    bool dark = false,
  }) async {
    tester.view
      ..physicalSize = size
      ..devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final theme = ThemeData(
      brightness: dark ? Brightness.dark : Brightness.light,
      fontFamily: fonts ? 'Roboto' : null,
    );
    await tester.pumpWidget(
      MaterialApp(debugShowCheckedModeBanner: false, theme: theme, home: home),
    );
  }

  ConsentClient client(List<Object> answers) => ConsentClient(
    baseUrl: 'https://consent.example.com',
    token: 't',
    httpClient: MockClient((req) async {
      if (answers.isEmpty) return http.Response('', 500);
      final next = answers.removeAt(0);
      if (next is http.Response) return next;
      // As bytes: a String body is Latin-1, which Turkish titles are not.
      return http.Response.bytes(
        utf8.encode(js(next)),
        200,
        headers: {'content-type': 'application/json; charset=utf-8'},
      );
    }),
  );

  Map<String, dynamic> titled(
    String key,
    String title, {
    bool required = true,
    int version = 1,
    int? accepted,
  }) => {
    ...doc(key, required: required),
    'title': title,
    'version': version,
    'accepted_version': accepted,
  };

  Map<String, dynamic> twoAndOne({bool scroll = false}) => gate(
    'consent_required',
    pending: [
      titled('terms', 'Terms of Use', version: 3),
      titled('privacy', 'Privacy Notice', version: 4, accepted: 3),
    ],
    optional: [titled('marketing', 'Marketing emails', required: false)],
    extra: {'require_scroll_to_end': scroll},
  );

  Map<String, dynamic> twoAndOneTr() => {
    ...gate(
      'consent_required',
      pending: [
        titled('terms', 'Kullanım Koşulları', version: 3),
        titled(
          'privacy',
          'Kişisel Verilerin İşlenmesine İlişkin Aydınlatma Metni',
          version: 4,
          accepted: 3,
        ),
      ],
      optional: [
        titled('marketing', 'Ticari elektronik ileti izni', required: false),
      ],
    ),
    'language': 'tr',
  };

  Widget gateFor(
    List<Object> answers, {
    ConsentLabels labels = ConsentLabels.en,
    OpenConsentryTheme? theme,
    bool? scroll,
  }) => ConsentGate(
    client: client(answers),
    gate: 'signup',
    labels: labels,
    theme: theme,
    requireScrollToEnd: scroll,
    offerOptional: true,
    child: const Text('protected'),
  );

  /// Reads and accepts the first [n] cards in order.
  Future<void> acceptFirst(WidgetTester tester, int n, String read) async {
    for (var i = 0; i < n; i++) {
      final button = find
          .descendant(of: find.byType(ReadButton), matching: find.text(read))
          .first;
      await tester.ensureVisible(button);
      await tester.pump();
      await tester.tap(button);
      await settle(tester);
      final accept = find.text(ConsentLabels.en.acceptAndClose);
      final acceptTr = find.text(ConsentLabels.tr.acceptAndClose);
      await tester.tap(accept.evaluate().isEmpty ? acceptTr : accept);
      await settle(tester);
    }
    await tester.drag(find.byType(Scrollable).first, const Offset(0, 1000));
    await settle(tester);
  }

  const phone = Size(390, 844);
  const large = Size(1024, 768);

  group('gate', () {
    for (final dark in [false, true]) {
      final mode = dark ? 'dark' : 'light';

      testWidgets('$mode phone disabled', (tester) async {
        await pumpApp(
          tester,
          size: phone,
          dark: dark,
          home: gateFor([twoAndOne()]),
        );
        await settle(tester);
        await shoot(tester, 'gate-$mode-phone-disabled');
      });

      testWidgets('$mode phone partial', (tester) async {
        await pumpApp(
          tester,
          size: phone,
          dark: dark,
          home: gateFor([twoAndOne()]),
        );
        await settle(tester);
        await acceptFirst(tester, 1, 'Read');
        await shoot(tester, 'gate-$mode-phone-partial');
      });

      testWidgets('$mode phone enabled', (tester) async {
        await pumpApp(
          tester,
          size: phone,
          dark: dark,
          home: gateFor([twoAndOne()]),
        );
        await settle(tester);
        await acceptFirst(tester, 2, 'Read');
        await shoot(tester, 'gate-$mode-phone-enabled');
      });

      testWidgets('$mode large partial', (tester) async {
        await pumpApp(
          tester,
          size: large,
          dark: dark,
          home: gateFor([twoAndOne()]),
        );
        await settle(tester);
        await acceptFirst(tester, 1, 'Read');
        await shoot(tester, 'gate-$mode-large-partial');
      });

      testWidgets('$mode phone loading', (tester) async {
        // No answer yet: the client is still waiting.
        await pumpApp(
          tester,
          size: phone,
          dark: dark,
          home: ConsentGate(
            client: ConsentClient(
              baseUrl: 'https://consent.example.com',
              token: 't',
              httpClient: MockClient(
                (_) => Future<http.Response>.delayed(
                  const Duration(days: 1),
                  () => http.Response('', 500),
                ),
              ),
            ),
            gate: 'signup',
            child: const Text('protected'),
          ),
        );
        await tester.pump(const Duration(milliseconds: 200));
        await shoot(tester, 'gate-$mode-phone-loading');
        await tester.pumpWidget(const SizedBox());
        await tester.pump(const Duration(days: 2));
      });

      testWidgets('$mode phone error', (tester) async {
        await pumpApp(
          tester,
          size: phone,
          dark: dark,
          home: gateFor([http.Response('', 400)]),
        );
        await settle(tester);
        await shoot(tester, 'gate-$mode-phone-error');
      });
    }

    for (final (name, accent) in [
      ('blue', const Color(0xFF2563EB)),
      ('amber', const Color(0xFFF59E0B)),
    ]) {
      testWidgets('accent $name', (tester) async {
        await pumpApp(
          tester,
          size: phone,
          home: gateFor([
            twoAndOne(),
          ], theme: OpenConsentryTheme.accent(accent)),
        );
        await settle(tester);
        await acceptFirst(tester, 2, 'Read');
        await shoot(tester, 'gate-light-phone-accent-$name');
      });
    }

    testWidgets('Turkish', (tester) async {
      await pumpApp(
        tester,
        size: phone,
        home: gateFor([twoAndOneTr()], labels: ConsentLabels.tr),
      );
      await settle(tester);
      await shoot(tester, 'gate-tr-light-phone-disabled');
    });

    testWidgets('Turkish dark partial', (tester) async {
      await pumpApp(
        tester,
        size: phone,
        dark: true,
        home: gateFor([twoAndOneTr()], labels: ConsentLabels.tr),
      );
      await settle(tester);
      await acceptFirst(tester, 1, 'Oku');
      await shoot(tester, 'gate-tr-dark-phone-partial');
    });

    testWidgets('save error', (tester) async {
      await pumpApp(
        tester,
        size: phone,
        home: gateFor([
          twoAndOne(),
          http.Response('', 503),
          http.Response('', 503),
        ]),
      );
      await settle(tester);
      await acceptFirst(tester, 2, 'Read');
      await tester.tap(find.text('Continue'));
      await settle(tester);
      await shoot(tester, 'gate-light-phone-save-error');
    });
  });

  group('reader', () {
    for (final dark in [false, true]) {
      final mode = dark ? 'dark' : 'light';
      for (final scroll in [true, false]) {
        final s = scroll ? 'scroll-required' : 'scroll-off';
        testWidgets('$mode phone $s', (tester) async {
          await pumpApp(
            tester,
            size: phone,
            dark: dark,
            home: gateFor([twoAndOne(scroll: scroll)]),
          );
          await settle(tester);
          await tester.tap(find.text('Read').first);
          await settle(tester);
          await shoot(tester, 'reader-$mode-phone-$s');
          if (scroll) {
            await tester.tap(find.text('reach end'));
            await settle(tester);
            await shoot(tester, 'reader-$mode-phone-$s-end');
          }
        });
      }
    }

    testWidgets('large', (tester) async {
      await pumpApp(
        tester,
        size: large,
        home: gateFor([twoAndOne(scroll: true)]),
      );
      await settle(tester);
      await tester.tap(find.text('Read').first);
      await settle(tester);
      await shoot(tester, 'reader-light-large-scroll-required');
    });

    testWidgets('from a paywall link: Close only', (tester) async {
      await pumpApp(
        tester,
        size: phone,
        home: Builder(
          builder: (context) => Center(
            child: TextButton(
              onPressed: () => openDocument(
                context,
                client([titled('terms', 'Terms of Use', version: 3)]),
                'terms',
              ),
              child: const Text('open'),
            ),
          ),
        ),
      );
      await tester.tap(find.text('open'));
      await settle(tester);
      await shoot(tester, 'reader-light-phone-paywall');
    });
  });
}

/// The reader's text in Flutter widgets, standing in for the web view.
class _FakePage extends StatelessWidget {
  const _FakePage({required this.onEnd, required this.onProgress});

  final VoidCallback onEnd;
  final ValueChanged<double> onProgress;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    TextStyle s(double size, FontWeight w) => TextStyle(
      fontSize: size,
      height: 26 / 16,
      fontWeight: w,
      color: t.text,
    );
    const para =
        'These terms govern your use of the service. Please read them '
        'carefully: by accepting, you agree to be bound by them.';
    return ListView(
      padding: const EdgeInsets.fromLTRB(20, 20, 20, 32),
      children: [
        Text('1. Introduction', style: s(19, FontWeight.w600)),
        const SizedBox(height: 8),
        Text(para, style: s(16, FontWeight.w400)),
        const SizedBox(height: 12),
        Text.rich(
          TextSpan(
            style: s(16, FontWeight.w400),
            children: [
              const TextSpan(text: 'See also our '),
              TextSpan(
                text: 'privacy policy',
                style: TextStyle(
                  color: t.accentText,
                  decoration: TextDecoration.underline,
                  decorationColor: t.accentText,
                ),
              ),
              const TextSpan(text: '.'),
            ],
          ),
        ),
        const SizedBox(height: 20),
        Text('2. Your account', style: s(19, FontWeight.w600)),
        const SizedBox(height: 8),
        Text(para, style: s(16, FontWeight.w400)),
        TextButton(onPressed: onEnd, child: const Text('reach end')),
      ],
    );
  }
}

Future<bool> _loadFonts() async {
  final dir = _materialFonts();
  if (dir == null) return false;
  Future<void> load(String family, List<String> files) async {
    final loader = FontLoader(family);
    for (final f in files) {
      final bytes = File('${dir.path}/$f').readAsBytesSync();
      loader.addFont(Future.value(ByteData.sublistView(bytes)));
    }
    await loader.load();
  }

  const roboto = ['Roboto-Regular.ttf', 'Roboto-Medium.ttf', 'Roboto-Bold.ttf'];
  await load('Roboto', roboto);
  await load(monospaceFamily, roboto);
  return true;
}

/// The Flutter SDK's material fonts folder, found from FLUTTER_ROOT or from
/// the test runner's own path inside the SDK.
Directory? _materialFonts() {
  final roots = [
    Platform.environment['FLUTTER_ROOT'],
    for (
      var d = File(Platform.resolvedExecutable).parent;
      d.parent.path != d.path;
      d = d.parent
    )
      d.path,
  ];
  for (final r in roots) {
    if (r == null) continue;
    final dir = Directory('$r/bin/cache/artifacts/material_fonts');
    if (dir.existsSync()) return dir;
  }
  return null;
}
