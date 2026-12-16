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

  Color? buttonFill(WidgetTester tester) {
    final box = tester.widget<Container>(
      find
          .ancestor(of: find.text('Continue'), matching: find.byType(Container))
          .first,
    );
    return (box.decoration as BoxDecoration).color;
  }

  testWidgets('the gate picks the accent from the theme brightness', (
    tester,
  ) async {
    await pumpForm(tester, ThemeData.light());
    expect(buttonFill(tester), const Color(0xFF1F4FD1));
    await pumpForm(tester, ThemeData.dark());
    expect(buttonFill(tester), const Color(0xFF7D9FFF));
    await pumpForm(tester, ThemeData.dark(), accent: const Color(0xFF008060));
    expect(buttonFill(tester), const Color(0xFF008060));
  });
}
