import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:openconsentry_flutter/openconsentry_flutter.dart';
import 'package:openconsentry_flutter/src/theme.dart';

/// `sdk/theme-vectors.json`, the shared expectations of every SDK. Tests run
/// with the package (`sdk/flutter`) as the working directory.
List<Map<String, dynamic>> vectors() =>
    (jsonDecode(File('../theme-vectors.json').readAsStringSync()) as List)
        .cast<Map<String, dynamic>>();

void main() {
  tearDown(() {
    ThemeWarnings.sink = null;
    ThemeWarnings.reset();
  });

  test('derived colours match the shared vectors', () {
    final all = vectors();
    expect(all.length, greaterThanOrEqualTo(12));
    expect(all.where((v) => v['server'] != null), hasLength(4));
    for (final v in all) {
      Map<String, Rgb8?> level(Object? m) => {
        for (final e in ((m as Map?) ?? const {}).entries)
          e.key as String: Rgb8.tryParse(e.value as String),
      };
      // `input` is the code level alone; `code` and `server` are two levels.
      final r = resolveColors(
        mergeLevels(level(v['input'] ?? v['code']), level(v['server'])),
        dark: v['mode'] == 'dark',
      );
      final name = '${v['mode']} ${v['input'] ?? v['code']} / ${v['server']}';
      final tokens = r.tokens.toMap();
      for (final e in (v['tokens'] as Map).entries) {
        expect('${tokens[e.key]}', e.value, reason: '$name ${e.key}');
      }
      final d = v['derived'] as Map<String, dynamic>;
      final got = {
        'accent_pressed': r.accentPressedRgb,
        'accent_text': r.accentTextRgb,
        'accent_line': r.accentLineRgb,
        'disabled_fill': r.disabledFillRgb,
        'disabled_text': r.tokens.secondaryText,
        'disabled_outline': r.tokens.border,
        'subtle_fill': r.subtleFillRgb,
        'divider': r.dividerRgb,
        'error_surface': r.errorSurfaceRgb,
      };
      for (final e in got.entries) {
        expect('${e.value}', d[e.key], reason: '$name ${e.key}');
      }
      final scrim = d['scrim'] as Map<String, dynamic>;
      expect('${r.scrimRgb}', scrim['color'], reason: '$name scrim');
      expect(r.scrimAlpha, scrim['alpha'], reason: '$name scrim alpha');
      expect(r.accentNeedsEdge, d['accent_needs_edge'], reason: name);
      expect(
        [
          for (final c in r.checks)
            if (!c.passed) '$c',
        ],
        v['failed_checks'],
        reason: name,
      );
    }
  });

  test('the vectors are snake_case only', () {
    final camel = RegExp('"[a-z]+[A-Z][A-Za-z]*"');
    final raw = File('../theme-vectors.json').readAsStringSync();
    expect(camel.hasMatch(raw), isFalse);
  });

  test('the default themes pass every contrast check', () {
    for (final b in Brightness.values) {
      final r = resolveTheme(null, null, b, warn: false);
      expect(r.checks, hasLength(11));
      for (final c in r.checks) {
        expect(c.passed, isTrue, reason: '$b $c');
      }
      for (final g in [r.tokens.surface, r.tokens.background]) {
        expect(Rgb8.contrast(r.accentLineRgb, g), greaterThanOrEqualTo(3));
        expect(Rgb8.contrast(r.accentTextRgb, g), greaterThanOrEqualTo(4.5));
      }
    }
  });

  test('contrast maths', () {
    expect(Rgb8.contrast(Rgb8.white, Rgb8.black), closeTo(21, 1e-9));
    expect(Rgb8.contrast(Rgb8.white, Rgb8.white), closeTo(1, 1e-9));
    expect(
      Rgb8.contrast(Rgb8.tryParse('#0E7A6D')!, Rgb8.white),
      closeTo(5.22, 0.01),
    );
    // Mixing rounds half up, like the reference resolver.
    expect(
      const Rgb8(0, 0, 0).mix(const Rgb8(1, 1, 1), 0.5),
      const Rgb8(1, 1, 1),
    );
    expect(Rgb8.tryParse('2563eb'), Rgb8.tryParse('#2563EB'));
    expect(Rgb8.tryParse('#25G3EB'), isNull);
    expect(Rgb8.of(const Color(0xFF2563EB)).toString(), '#2563EB');
  });

  test('auto foreground for a custom accent without one', () {
    expect(autoForeground(Rgb8.tryParse('#2563EB')!), Rgb8.white);
    expect(autoForeground(Rgb8.tryParse('#F59E0B')!), Rgb8.night);
    final r = resolveTheme(
      OpenConsentryTheme.accent(const Color(0xFFF59E0B)),
      null,
      Brightness.light,
      warn: false,
    );
    expect('${r.tokens.accentForeground}', '#0E1222');
    expect(r.accentNeedsEdge, isTrue, reason: 'amber needs an edge on white');
  });

  test('accent and its foreground resolve as a pair', () {
    final amberPair = WorkspaceTheme.tryParse({
      'light': {'accent': '#F59E0B', 'accent_foreground': '#0E1222'},
    });
    final fgOnly = WorkspaceTheme.tryParse({
      'light': {'accent_foreground': '#FFFFFF'},
    });
    ThemeTokens r(OpenConsentryTheme? code, WorkspaceTheme? server) =>
        resolveTheme(code, server, Brightness.light, warn: false).tokens;
    // Code sets the accent only: the server's foreground is dropped.
    var t = r(OpenConsentryTheme.accent(const Color(0xFFF59E0B)), fgOnly);
    expect('${t.accentForeground}', '#0E1222');
    t = r(OpenConsentryTheme.accent(const Color(0xFF2563EB)), amberPair);
    expect('${t.accent}', '#2563EB');
    expect('${t.accentForeground}', '#FFFFFF');
    // Code sets both: the code's pair.
    t = r(
      const OpenConsentryTheme(
        light: OpenConsentryColors(
          accent: Color(0xFF2563EB),
          accentForeground: Color(0xFFFFFF00),
        ),
      ),
      amberPair,
    );
    expect('${t.accentForeground}', '#FFFF00');
    // Code sets neither: the server's pair.
    expect('${r(null, amberPair).accentForeground}', '#0E1222');
    // Code sets the foreground only: used with the accent in effect.
    t = r(
      const OpenConsentryTheme(
        light: OpenConsentryColors(accentForeground: Color(0xFFFFFFFF)),
      ),
      amberPair,
    );
    expect('${t.accent}', '#F59E0B');
    expect('${t.accentForeground}', '#FFFFFF');
  });

  group('merge per token: code > server > defaults', () {
    final server = WorkspaceTheme.tryParse({
      'light': {'accent': '#7C3AED', 'surface': '#FAFAF7'},
      'dark': {'accent': '#A78BFA'},
      'corner_radius': 14,
      'font_family': 'Inter',
    });

    test('server fills what code leaves unset', () {
      final r = resolveTheme(
        const OpenConsentryTheme(
          light: OpenConsentryColors(surface: Color(0xFFFFFFFF)),
        ),
        server,
        Brightness.light,
        warn: false,
      );
      expect('${r.tokens.accent}', '#7C3AED', reason: 'server');
      expect('${r.tokens.surface}', '#FFFFFF', reason: 'code wins');
      expect('${r.tokens.text}', '#18203A', reason: 'default');
      expect(r.cornerRadius, 14);
      expect(r.fontFamily, 'Inter');
    });

    test('each mode merges on its own', () {
      final r = resolveTheme(
        const OpenConsentryTheme(
          light: OpenConsentryColors(accent: Color(0xFF2563EB)),
          cornerRadius: 4,
        ),
        server,
        Brightness.dark,
        warn: false,
      );
      expect('${r.tokens.accent}', '#A78BFA', reason: 'code set light only');
      expect('${r.tokens.surface}', '#151A2E');
      expect(r.cornerRadius, 4);
      expect(r.smallRadius, 2);
      expect(r.modalRadius, 8);
    });

    test('radius is clamped to 0..24; a bad font name is dropped', () {
      final r = resolveTheme(
        OpenConsentryTheme(cornerRadius: 99, fontFamily: '  '),
        null,
        Brightness.light,
        warn: false,
      );
      expect(r.cornerRadius, 24);
      expect(r.smallRadius, 6);
      expect(r.fontFamily, isNull);
    });

    test('a malformed server colour falls through to the default', () {
      final r = resolveTheme(
        null,
        WorkspaceTheme.tryParse({
          'light': {'accent': 'teal', 'text': '#000000'},
        }),
        Brightness.light,
        warn: false,
      );
      expect('${r.tokens.accent}', '#0E7A6D');
      expect('${r.tokens.text}', '#000000');
    });
  });

  group('server theme parsing', () {
    test('snake_case keys, as on the wire', () {
      final t = WorkspaceTheme.tryParse({
        'light': {
          'accent': '#2563EB',
          'accent_foreground': '#FFFFFF',
          'secondary_text': '#596178',
        },
        'corner_radius': 12,
        'font_family': 'Inter',
      })!;
      expect(t.light.accent, '#2563EB');
      expect(t.light.accentForeground, '#FFFFFF');
      expect(t.light.secondaryText, '#596178');
      expect(t.cornerRadius, 12);
      expect(t.fontFamily, 'Inter');
    });

    test('camelCase keys are not the server\'s and are ignored', () {
      final t = WorkspaceTheme.tryParse({
        'light': {'accentForeground': '#FFFFFF', 'secondaryText': '#596178'},
        'cornerRadius': 12,
        'fontFamily': 'Inter',
      })!;
      expect(t.light.accentForeground, isNull);
      expect(t.light.secondaryText, isNull);
      expect(t.cornerRadius, isNull);
      expect(t.fontFamily, isNull);
    });

    test('an empty theme and a missing one', () {
      expect(WorkspaceTheme.tryParse({}), isNotNull);
      expect(WorkspaceTheme.tryParse(null), isNull);
      expect(WorkspaceTheme.tryParse('x'), isNull);
    });
  });

  group('the ThemeExtension', () {
    test('accent() sets both modes; copyWith and merge', () {
      final t = OpenConsentryTheme.accent(const Color(0xFF2563EB));
      expect(t.light.accent, const Color(0xFF2563EB));
      expect(t.dark.accent, const Color(0xFF2563EB));
      final c = t.copyWith(cornerRadius: 12);
      expect(c.cornerRadius, 12);
      expect(c.light, t.light);
      final m = t.merge(
        const OpenConsentryTheme(
          light: OpenConsentryColors(surface: Color(0xFFFAFAF7)),
        ),
      );
      expect(m.light.accent, const Color(0xFF2563EB));
      expect(m.light.surface, const Color(0xFFFAFAF7));
    });

    test('lerp blends colours and the radius', () {
      const a = OpenConsentryTheme(
        light: OpenConsentryColors(accent: Color(0xFF000000)),
        cornerRadius: 0,
      );
      const b = OpenConsentryTheme(
        light: OpenConsentryColors(accent: Color(0xFFFFFFFF)),
        cornerRadius: 10,
      );
      final m = a.lerp(b, 0.5);
      expect(m.cornerRadius, 5);
      expect(Rgb8.of(m.light.accent!).r, inInclusiveRange(127, 128));
    });

    test('validate returns the failed checks with wire names', () {
      final failed = const OpenConsentryTheme(
        light: OpenConsentryColors(
          accent: Color(0xFFF59E0B),
          accentForeground: Color(0xFFFFFFFF),
        ),
      ).validate(Brightness.light);
      expect(failed.map((c) => '$c'), [
        'accent_foreground on accent 2.15:1 < 4.5:1',
      ]);
      expect(failed.single.foreground, 'accent_foreground');
      expect(const OpenConsentryTheme().validate(Brightness.dark), isEmpty);
    });
  });

  group('debug warnings', () {
    test('a failed check warns once per build, with wire names', () {
      final seen = <String>[];
      ThemeWarnings.sink = seen.add;
      resolveTheme(
        const OpenConsentryTheme(
          light: OpenConsentryColors(
            accent: Color(0xFFF59E0B),
            accentForeground: Color(0xFFFFFFFF),
          ),
        ),
        null,
        Brightness.light,
      );
      expect(seen, [
        '[OpenConsentry] theme: accent_foreground on accent 2.15:1 < 4.5:1',
      ]);
    });

    test('nothing for a theme that passes', () {
      final seen = <String>[];
      ThemeWarnings.sink = seen.add;
      resolveTheme(
        OpenConsentryTheme.accent(const Color(0xFF2563EB)),
        null,
        Brightness.light,
      );
      expect(seen, isEmpty);
    });

    test('a font the app does not have', () async {
      final seen = <String>[];
      ThemeWarnings.sink = seen.add;
      ThemeWarnings.families = ThemeWarnings.familiesFromManifest(
        jsonEncode([
          {'family': 'MaterialIcons'},
          {'family': 'packages/brand/Inter'},
        ]),
      );
      addTearDown(() => ThemeWarnings.families = null);
      await ThemeWarnings.checkFont('Inter');
      expect(seen, isEmpty, reason: 'a package font counts');
      await ThemeWarnings.checkFont('No Such Font');
      expect(seen, [
        '[OpenConsentry] font_family "No Such Font" is not among this app\'s '
            'fonts; using the platform font',
      ]);
    });
  });
}
