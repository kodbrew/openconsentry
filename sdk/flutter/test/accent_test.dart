import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:openconsentry_flutter/openconsentry_flutter.dart';
import 'package:openconsentry_flutter/src/accent.dart';

import 'fixtures.dart';

void main() {
  const darkSurfaces = [
    Color(0xFF000000),
    Color(0xFF111111),
    Color(0xFF121212),
    Color(0xFF1C1C1E),
    Color(0xFF2C2C2E),
  ];

  test('light mode keeps #1f4fd1 with white text', () {
    final s = AccentStyle.resolve(brightness: Brightness.light);
    expect(s.fill, const Color(0xFF1F4FD1));
    expect(s.text, const Color(0xFFFFFFFF));
    expect(contrastRatio(s.fill, s.text), greaterThanOrEqualTo(4.5));
    expect(
      contrastRatio(s.fill, const Color(0xFFFFFFFF)),
      greaterThanOrEqualTo(4.5),
    );
  });

  test('dark mode uses the lighter tint with dark text', () {
    final s = AccentStyle.resolve(brightness: Brightness.dark);
    expect(s.fill, const Color(0xFF7D9FFF));
    expect(s.text, const Color(0xFF111111));
    expect(
      relativeLuminance(s.fill),
      greaterThan(relativeLuminance(defaultAccentLight)),
    );
    for (final surface in darkSurfaces) {
      expect(contrastRatio(s.fill, surface), greaterThanOrEqualTo(4.5));
    }
    expect(contrastRatio(s.fill, s.text), greaterThanOrEqualTo(4.5));
  });

  test('a custom accent stays as given in both modes', () {
    const custom = Color(0xFF008060);
    for (final b in Brightness.values) {
      final s = AccentStyle.resolve(custom: custom, brightness: b);
      expect(s.fill, custom);
      expect(contrastRatio(s.fill, s.text), greaterThanOrEqualTo(4.5));
    }
    expect(
      AccentStyle.resolve(
        custom: const Color(0xFFFFD400),
        brightness: Brightness.dark,
      ).text,
      const Color(0xFF111111),
    );
  });

  test('contrast maths', () {
    expect(
      contrastRatio(const Color(0xFF000000), const Color(0xFFFFFFFF)),
      closeTo(21, 0.001),
    );
    expect(
      contrastRatio(const Color(0xFF1F4FD1), const Color(0xFFFFFFFF)),
      closeTo(6.78, 0.01),
    );
  });

  test('disabled buttons are grey with a readable label in both modes', () {
    const custom = Color(0xFF008060);
    final light = [
      AccentStyle.resolve(brightness: Brightness.light),
      AccentStyle.resolve(custom: custom, brightness: Brightness.light),
    ];
    final dark = [
      AccentStyle.resolve(brightness: Brightness.dark),
      AccentStyle.resolve(custom: custom, brightness: Brightness.dark),
    ];
    for (final s in light) {
      expect(s.disabledFill, const Color(0xFFE5E5EA));
      expect(s.disabledText, const Color(0xFF636366));
      expect(
        contrastRatio(s.disabledText, s.disabledFill),
        closeTo(4.77, 0.01),
      );
      expect(
        contrastRatio(s.disabledText, const Color(0xFFFFFFFF)),
        greaterThanOrEqualTo(3),
      );
    }
    for (final s in dark) {
      expect(s.disabledFill, const Color(0xFF3A3A3C));
      expect(s.disabledText, const Color(0xFFAEAEB2));
      expect(
        contrastRatio(s.disabledText, s.disabledFill),
        closeTo(5.13, 0.01),
      );
      for (final bg in const [Color(0xFF111111), Color(0xFF000000)]) {
        expect(contrastRatio(s.disabledText, bg), greaterThanOrEqualTo(3));
      }
    }
    for (final s in [...light, ...dark]) {
      expect(
        contrastRatio(s.disabledText, s.disabledFill),
        greaterThanOrEqualTo(3),
      );
    }
  });

  Future<void> pumpForm(
    WidgetTester tester,
    ThemeData theme, {
    Color? accent,
  }) async {
    final client = ConsentClient(
      baseUrl: 'https://consent.example.com',
      token: 't',
      httpClient: MockClient(
        (req) async => http.Response(
          js(gate('consent_required', pending: [doc('terms')])),
          200,
        ),
      ),
    );
    await tester.pumpWidget(
      MaterialApp(
        theme: theme,
        home: Scaffold(
          body: ConsentGate(
            client: client,
            gate: 'signup',
            accentColor: accent,
            child: const Text('protected'),
          ),
        ),
      ),
    );
    await tester.pump(const Duration(milliseconds: 100));
  }

  BoxDecoration box(WidgetTester tester, String text) =>
      tester
              .widget<Container>(
                find
                    .ancestor(
                      of: find.text(text),
                      matching: find.byType(Container),
                    )
                    .first,
              )
              .decoration!
          as BoxDecoration;

  Color? readBorder(WidgetTester tester) =>
      (box(tester, 'Read').border! as Border).top.color;

  testWidgets('the gate picks the accent from the theme brightness', (
    tester,
  ) async {
    await pumpForm(tester, ThemeData.light());
    expect(readBorder(tester), const Color(0xFF1F4FD1));
    await pumpForm(tester, ThemeData.dark());
    expect(readBorder(tester), const Color(0xFF7D9FFF));
    await pumpForm(tester, ThemeData.dark(), accent: const Color(0xFF008060));
    expect(readBorder(tester), const Color(0xFF008060));
  });

  testWidgets('a disabled Continue is grey for every accent', (tester) async {
    for (final accent in [null, const Color(0xFF008060)]) {
      await pumpForm(tester, ThemeData.light(), accent: accent);
      expect(box(tester, 'Continue').color, const Color(0xFFE5E5EA));
      expect(
        tester.widget<Text>(find.text('Continue')).style!.color,
        const Color(0xFF636366),
      );
      await pumpForm(tester, ThemeData.dark(), accent: accent);
      expect(box(tester, 'Continue').color, const Color(0xFF3A3A3C));
      expect(
        tester.widget<Text>(find.text('Continue')).style!.color,
        const Color(0xFFAEAEB2),
      );
    }
    expect(
      find.ancestor(of: find.text('Continue'), matching: find.byType(Opacity)),
      findsNothing,
    );
  });

  testWidgets('Read is an outlined button at least 44 tall', (tester) async {
    await pumpForm(tester, ThemeData.light());
    final read = find
        .ancestor(of: find.text('Read'), matching: find.byType(Container))
        .first;
    final b = box(tester, 'Read');
    expect((b.border! as Border).top.width, 1.5);
    expect(b.borderRadius, BorderRadius.circular(8));
    expect(tester.getSize(read).height, greaterThanOrEqualTo(44));
  });
}
