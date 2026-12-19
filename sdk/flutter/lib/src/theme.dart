import 'dart:convert';
import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'models.dart';

/// The colours of one mode. Null: not set here.
@immutable
class OpenConsentryColors {
  const OpenConsentryColors({
    this.accent,
    this.accentForeground,
    this.background,
    this.surface,
    this.text,
    this.secondaryText,
    this.border,
    this.error,
  });

  /// Primary button, ticked box, links, focus ring and reading progress.
  final Color? accent;

  /// Label and tick on [accent]. When only [accent] is set, white or Night is
  /// picked by contrast.
  final Color? accentForeground;

  /// The page or modal ground.
  final Color? background;

  /// Cards, the footer bar and the reader.
  final Color? surface;

  /// Titles, body and checkbox labels.
  final Color? text;

  /// Intro, hint, version line, badge, progress and the disabled label.
  final Color? secondaryText;

  /// Outlines of controls: checkbox, Read button, disabled Continue.
  final Color? border;

  /// Error text, icon and banner.
  final Color? error;

  /// These colours with [other]'s set ones on top.
  OpenConsentryColors merge(OpenConsentryColors? other) => other == null
      ? this
      : OpenConsentryColors(
          accent: other.accent ?? accent,
          accentForeground: other.accentForeground ?? accentForeground,
          background: other.background ?? background,
          surface: other.surface ?? surface,
          text: other.text ?? text,
          secondaryText: other.secondaryText ?? secondaryText,
          border: other.border ?? border,
          error: other.error ?? error,
        );

  static OpenConsentryColors lerp(
    OpenConsentryColors a,
    OpenConsentryColors b,
    double t,
  ) {
    Color? l(Color? x, Color? y) =>
        (x == null || y == null) ? (t < 0.5 ? x : y) : Color.lerp(x, y, t);
    return OpenConsentryColors(
      accent: l(a.accent, b.accent),
      accentForeground: l(a.accentForeground, b.accentForeground),
      background: l(a.background, b.background),
      surface: l(a.surface, b.surface),
      text: l(a.text, b.text),
      secondaryText: l(a.secondaryText, b.secondaryText),
      border: l(a.border, b.border),
      error: l(a.error, b.error),
    );
  }

  @override
  bool operator ==(Object other) =>
      other is OpenConsentryColors &&
      other.accent == accent &&
      other.accentForeground == accentForeground &&
      other.background == background &&
      other.surface == surface &&
      other.text == text &&
      other.secondaryText == secondaryText &&
      other.border == border &&
      other.error == error;

  @override
  int get hashCode => Object.hash(
    accent,
    accentForeground,
    background,
    surface,
    text,
    secondaryText,
    border,
    error,
  );
}

/// The look of `ConsentGate` and the document reader: eight colours per mode,
/// a corner radius and a font family.
///
/// Add it to your app's theme (`ThemeData(extensions: [OpenConsentryTheme(...)])`)
/// or pass it to `ConsentGate(theme: ...)`. Whatever you leave unset falls
/// through, value by value, to the workspace's appearance from the panel and
/// then to the OpenConsentry defaults. Colours you set are used as given; the
/// shades derived from them (pressed, links, focus ring, dividers) adapt so
/// text stays readable.
@immutable
class OpenConsentryTheme extends ThemeExtension<OpenConsentryTheme> {
  const OpenConsentryTheme({
    this.light = const OpenConsentryColors(),
    this.dark = const OpenConsentryColors(),
    this.cornerRadius,
    this.fontFamily,
  });

  /// The same accent in both modes.
  OpenConsentryTheme.accent(Color accent, {this.cornerRadius, this.fontFamily})
    : light = OpenConsentryColors(accent: accent),
      dark = OpenConsentryColors(accent: accent);

  /// Colours in light mode.
  final OpenConsentryColors light;

  /// Colours in dark mode.
  final OpenConsentryColors dark;

  /// Corner radius of cards and buttons (0 to 24; default 8). Modals use it
  /// + 4, the checkbox and badge half of it (2 to 6).
  final double? cornerRadius;

  /// A font family the app bundles, for example `IBM Plex Sans`. Null: the
  /// platform font. A family the app does not have falls back to the
  /// platform font, with a warning in debug builds.
  final String? fontFamily;

  /// This theme with [other]'s set values on top.
  OpenConsentryTheme merge(OpenConsentryTheme? other) => other == null
      ? this
      : OpenConsentryTheme(
          light: light.merge(other.light),
          dark: dark.merge(other.dark),
          cornerRadius: other.cornerRadius ?? cornerRadius,
          fontFamily: other.fontFamily ?? fontFamily,
        );

  @override
  OpenConsentryTheme copyWith({
    OpenConsentryColors? light,
    OpenConsentryColors? dark,
    double? cornerRadius,
    String? fontFamily,
  }) => OpenConsentryTheme(
    light: light ?? this.light,
    dark: dark ?? this.dark,
    cornerRadius: cornerRadius ?? this.cornerRadius,
    fontFamily: fontFamily ?? this.fontFamily,
  );

  @override
  OpenConsentryTheme lerp(OpenConsentryTheme? other, double t) {
    if (other == null) return this;
    final a = cornerRadius, b = other.cornerRadius;
    return OpenConsentryTheme(
      light: OpenConsentryColors.lerp(light, other.light, t),
      dark: OpenConsentryColors.lerp(dark, other.dark, t),
      cornerRadius: (a == null || b == null)
          ? (t < 0.5 ? a : b)
          : a + (b - a) * t,
      fontFamily: t < 0.5 ? fontFamily : other.fontFamily,
    );
  }

  /// Resolves the theme for [brightness] (with the workspace's appearance from
  /// the server, when you have it) and returns the contrast checks that fail.
  /// Empty: every check passes. Use it in your own tests; the UI never
  /// refuses a theme.
  List<ContrastCheck> validate(
    Brightness brightness, {
    WorkspaceTheme? server,
  }) => resolveTheme(
    this,
    server,
    brightness,
    warn: false,
  ).checks.where((c) => !c.passed).toList();

  @override
  bool operator ==(Object other) =>
      other is OpenConsentryTheme &&
      other.light == light &&
      other.dark == dark &&
      other.cornerRadius == cornerRadius &&
      other.fontFamily == fontFamily;

  @override
  int get hashCode => Object.hash(light, dark, cornerRadius, fontFamily);
}

/// A contrast check of a resolved theme, as listed in the design: for example
/// `accent_foreground` on `accent` must reach 4.5:1. Tokens are named as on
/// the wire (snake_case), like the panel's warnings.
@immutable
class ContrastCheck {
  const ContrastCheck(
    this.foreground,
    this.background,
    this.ratio,
    this.minimum,
  );

  /// The token in front, as on the wire, for example `secondary_text`.
  final String foreground;

  /// The token behind, as on the wire, for example `surface`.
  final String background;

  /// The WCAG 2.x contrast ratio.
  final double ratio;

  /// The ratio the check asks for: 4.5 for text, 3 for outlines.
  final double minimum;

  bool get passed => ratio >= minimum;

  @override
  String toString() =>
      '$foreground on $background ${ratio.toStringAsFixed(2)}:1 < ${_num(minimum)}:1';
}

String _num(double v) => v == v.roundToDouble() ? v.toInt().toString() : '$v';

// ---------------------------------------------------------------------------
// Colour maths, exactly as the design's theme.js.

/// An sRGB colour with 8-bit channels.
@immutable
class Rgb8 {
  const Rgb8(this.r, this.g, this.b);

  const Rgb8.hex(int v)
    : r = (v >> 16) & 0xff,
      g = (v >> 8) & 0xff,
      b = v & 0xff;

  /// The colour's channels, rounded to 8 bits.
  Rgb8.of(Color c)
    : r = (c.r * 255).round().clamp(0, 255),
      g = (c.g * 255).round().clamp(0, 255),
      b = (c.b * 255).round().clamp(0, 255);

  /// `#RRGGBB` (the `#` optional); null for anything else.
  static Rgb8? tryParse(String? s) {
    if (s == null) return null;
    var h = s.trim();
    if (h.startsWith('#')) h = h.substring(1);
    if (!RegExp(r'^[0-9a-fA-F]{6}$').hasMatch(h)) return null;
    return Rgb8.hex(int.parse(h, radix: 16));
  }

  final int r, g, b;

  static const white = Rgb8(255, 255, 255);
  static const black = Rgb8(0, 0, 0);
  static const night = Rgb8(0x0E, 0x12, 0x22);

  Color get color => Color.fromARGB(255, r, g, b);

  /// WCAG relative luminance.
  double get luminance {
    double lin(int c) {
      final v = c / 255;
      return v <= 0.03928
          ? v / 12.92
          : math.pow((v + 0.055) / 1.055, 2.4).toDouble();
    }

    return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
  }

  /// WCAG 2.x contrast ratio.
  static double contrast(Rgb8 a, Rgb8 b) {
    final x = a.luminance, y = b.luminance;
    return (math.max(x, y) + 0.05) / (math.min(x, y) + 0.05);
  }

  /// `a + (b − a) × t` per channel, rounded half up; `t = 0` gives this.
  Rgb8 mix(Rgb8 o, double t) {
    int ch(int p, int q) => (p + (q - p) * t + 0.5).floor();
    return Rgb8(ch(r, o.r), ch(g, o.g), ch(b, o.b));
  }

  /// The first of mix(t = 0, 0.1 … 1.0) toward [toward] that reaches [min] on
  /// every ground.
  Rgb8 firstMix(Rgb8 toward, List<Rgb8> grounds, double min) {
    for (var k = 0; k <= 10; k++) {
      final c = mix(toward, k / 10);
      if (grounds.every((g) => contrast(c, g) >= min)) return c;
    }
    return toward;
  }

  @override
  bool operator ==(Object other) =>
      other is Rgb8 && other.r == r && other.g == g && other.b == b;

  @override
  int get hashCode => Object.hash(r, g, b);

  @override
  String toString() =>
      '#${[r, g, b].map((v) => v.toRadixString(16).padLeft(2, '0')).join().toUpperCase()}';
}

/// The eight colour tokens of one mode.
@immutable
class ThemeTokens {
  const ThemeTokens({
    required this.accent,
    required this.accentForeground,
    required this.background,
    required this.surface,
    required this.text,
    required this.secondaryText,
    required this.border,
    required this.error,
  });

  final Rgb8 accent,
      accentForeground,
      background,
      surface,
      text,
      secondaryText,
      border,
      error;

  Map<String, Rgb8> toMap() => {
    'accent': accent,
    'accent_foreground': accentForeground,
    'background': background,
    'surface': surface,
    'text': text,
    'secondary_text': secondaryText,
    'border': border,
    'error': error,
  };
}

const lightDefaults = ThemeTokens(
  accent: Rgb8.hex(0x0E7A6D),
  accentForeground: Rgb8.hex(0xFFFFFF),
  background: Rgb8.hex(0xF5F6F8),
  surface: Rgb8.hex(0xFFFFFF),
  text: Rgb8.hex(0x18203A),
  secondaryText: Rgb8.hex(0x596178),
  border: Rgb8.hex(0x7A8297),
  error: Rgb8.hex(0xB4233C),
);

const darkDefaults = ThemeTokens(
  accent: Rgb8.hex(0x3FB9A7),
  accentForeground: Rgb8.hex(0x0E1222),
  background: Rgb8.hex(0x0E1222),
  surface: Rgb8.hex(0x151A2E),
  text: Rgb8.hex(0xE8EBF3),
  secondaryText: Rgb8.hex(0x9AA2B7),
  border: Rgb8.hex(0x66708C),
  error: Rgb8.hex(0xF0758A),
);

const defaultCornerRadius = 8.0;

/// White or Night, whichever contrasts more with [accent]; black when neither
/// reaches 4.5:1.
Rgb8 autoForeground(Rgb8 accent) {
  final w = Rgb8.contrast(accent, Rgb8.white);
  final n = Rgb8.contrast(accent, Rgb8.night);
  if (math.max(w, n) >= 4.5) return w >= n ? Rgb8.white : Rgb8.night;
  return Rgb8.black;
}

const checkList = [
  ('accent_foreground', 'accent', 4.5),
  ('text', 'surface', 4.5),
  ('text', 'background', 4.5),
  ('secondary_text', 'surface', 4.5),
  ('secondary_text', 'background', 4.5),
  ('secondary_text', 'disabled_fill', 4.5),
  ('secondary_text', 'subtle_fill', 4.5),
  ('border', 'surface', 3.0),
  ('border', 'background', 3.0),
  ('error', 'surface', 4.5),
  ('error', 'error_surface', 4.5),
];

/// The ten tokens with every derived colour, as the design's `resolveTheme`
/// computes them.
@immutable
class ResolvedTheme {
  const ResolvedTheme({
    required this.tokens,
    required this.accentPressedRgb,
    required this.accentTextRgb,
    required this.accentLineRgb,
    required this.disabledFillRgb,
    required this.subtleFillRgb,
    required this.dividerRgb,
    required this.errorSurfaceRgb,
    required this.scrimRgb,
    required this.scrimAlpha,
    required this.accentNeedsEdge,
    required this.checks,
    required this.dark,
    this.cornerRadius = defaultCornerRadius,
    this.fontFamily,
  });

  final ThemeTokens tokens;
  final Rgb8 accentPressedRgb,
      accentTextRgb,
      accentLineRgb,
      disabledFillRgb,
      subtleFillRgb,
      dividerRgb,
      errorSurfaceRgb,
      scrimRgb;
  final double scrimAlpha;

  /// The accent is under 3:1 on its ground: ticked boxes and filled buttons
  /// get a 1 px accentLine edge.
  final bool accentNeedsEdge;
  final List<ContrastCheck> checks;
  final bool dark;
  final double cornerRadius;

  /// The font family to use, or null for the platform font.
  final String? fontFamily;

  ResolvedTheme withShape(double radius, String? family) => ResolvedTheme(
    tokens: tokens,
    accentPressedRgb: accentPressedRgb,
    accentTextRgb: accentTextRgb,
    accentLineRgb: accentLineRgb,
    disabledFillRgb: disabledFillRgb,
    subtleFillRgb: subtleFillRgb,
    dividerRgb: dividerRgb,
    errorSurfaceRgb: errorSurfaceRgb,
    scrimRgb: scrimRgb,
    scrimAlpha: scrimAlpha,
    accentNeedsEdge: accentNeedsEdge,
    checks: checks,
    dark: dark,
    cornerRadius: radius,
    fontFamily: family,
  );

  Color get accent => tokens.accent.color;
  Color get accentForeground => tokens.accentForeground.color;
  Color get background => tokens.background.color;
  Color get surface => tokens.surface.color;
  Color get text => tokens.text.color;
  Color get secondaryText => tokens.secondaryText.color;
  Color get border => tokens.border.color;
  Color get error => tokens.error.color;
  Color get accentPressed => accentPressedRgb.color;
  Color get accentText => accentTextRgb.color;
  Color get accentLine => accentLineRgb.color;
  Color get disabledFill => disabledFillRgb.color;
  Color get disabledText => secondaryText;
  Color get disabledOutline => border;
  Color get subtleFill => subtleFillRgb.color;
  Color get divider => dividerRgb.color;
  Color get errorSurface => errorSurfaceRgb.color;
  Color get scrim => scrimRgb.color.withValues(alpha: scrimAlpha);

  /// Checkbox and badge radius.
  double get smallRadius => (cornerRadius / 2).clamp(2, 6).toDouble();

  /// Modal and sheet radius.
  double get modalRadius => cornerRadius + 4;
}

/// The colour part of the design's `resolveTheme`, exactly. [custom] holds
/// the merged values set in code or by the server, keyed by token name.
ResolvedTheme resolveColors(Map<String, Rgb8?> custom, {required bool dark}) {
  final d = dark ? darkDefaults : lightDefaults;
  Rgb8 v(String k, Rgb8 def) => custom[k] ?? def;
  final accent = v('accent', d.accent);
  final t = ThemeTokens(
    accent: accent,
    accentForeground:
        custom['accent'] != null && custom['accent_foreground'] == null
        ? autoForeground(accent)
        : v('accent_foreground', d.accentForeground),
    background: v('background', d.background),
    surface: v('surface', d.surface),
    text: v('text', d.text),
    secondaryText: v('secondary_text', d.secondaryText),
    border: v('border', d.border),
    error: v('error', d.error),
  );
  final shade = t.accentForeground.luminance > t.accent.luminance
      ? Rgb8.black
      : Rgb8.white;
  final grounds = [t.surface, t.background];
  final accentLine = t.accent.firstMix(t.text, grounds, 3);
  final light = t.background.luminance > 0.5;
  final disabledFill = t.surface.mix(t.text, 0.08);
  final subtleFill = t.surface.mix(t.text, 0.05);
  final errorSurface = t.surface.mix(t.error, 0.08);
  final all = {
    ...t.toMap(),
    'disabled_fill': disabledFill,
    'subtle_fill': subtleFill,
    'error_surface': errorSurface,
  };
  return ResolvedTheme(
    tokens: t,
    accentPressedRgb: t.accent.mix(shade, 0.15),
    accentTextRgb: t.accent.firstMix(t.text, grounds, 4.5),
    accentLineRgb: accentLine,
    disabledFillRgb: disabledFill,
    subtleFillRgb: subtleFill,
    dividerRgb: t.surface.mix(t.border, 0.4),
    errorSurfaceRgb: errorSurface,
    scrimRgb: light ? t.text : Rgb8.black,
    scrimAlpha: light ? 0.4 : 0.6,
    accentNeedsEdge: accentLine != t.accent,
    dark: dark,
    checks: [
      for (final (fg, bg, min) in checkList)
        ContrastCheck(fg, bg, Rgb8.contrast(all[fg]!, all[bg]!), min),
    ],
  );
}

/// Resolves per token: [code] > [server] > the defaults. Logs one debug
/// warning per failed check (and for a font family the app lacks).
/// Merges the code and server levels per token (wire names), except that
/// `accent` and `accent_foreground` are a pair: the foreground comes only
/// from the level that gave the accent or a higher one. When the code sets
/// `accent` alone, the server's foreground is dropped and [resolveColors]
/// computes one.
Map<String, Rgb8?> mergeLevels(
  Map<String, Rgb8?> code,
  Map<String, Rgb8?> server,
) => {
  for (final k in {...code.keys, ...server.keys}) k: code[k] ?? server[k],
  'accent_foreground':
      code['accent_foreground'] ??
      (code['accent'] == null ? server['accent_foreground'] : null),
};

/// The defaults in light mode, for a page drawn outside a gate or reader.
final defaultResolvedTheme = resolveTheme(
  null,
  null,
  Brightness.light,
  warn: false,
);

ResolvedTheme resolveTheme(
  OpenConsentryTheme? code,
  WorkspaceTheme? server,
  Brightness brightness, {
  bool warn = true,
}) {
  final dark = brightness == Brightness.dark;
  final p = dark ? code?.dark : code?.light;
  final s = dark ? server?.dark : server?.light;
  Rgb8? c(Color? v) => v == null ? null : Rgb8.of(v);
  final custom = mergeLevels(
    {
      'accent': c(p?.accent),
      'accent_foreground': c(p?.accentForeground),
      'background': c(p?.background),
      'surface': c(p?.surface),
      'text': c(p?.text),
      'secondary_text': c(p?.secondaryText),
      'border': c(p?.border),
      'error': c(p?.error),
    },
    {
      'accent': Rgb8.tryParse(s?.accent),
      'accent_foreground': Rgb8.tryParse(s?.accentForeground),
      'background': Rgb8.tryParse(s?.background),
      'surface': Rgb8.tryParse(s?.surface),
      'text': Rgb8.tryParse(s?.text),
      'secondary_text': Rgb8.tryParse(s?.secondaryText),
      'border': Rgb8.tryParse(s?.border),
      'error': Rgb8.tryParse(s?.error),
    },
  );
  var radius =
      code?.cornerRadius ?? server?.cornerRadius ?? defaultCornerRadius;
  if (!radius.isFinite) radius = defaultCornerRadius;
  radius = radius.clamp(0, 24).toDouble();
  var family = (code?.fontFamily ?? server?.fontFamily)?.trim();
  if (family != null && (family.isEmpty || family.length > 100)) family = null;
  final r = resolveColors(custom, dark: dark).withShape(radius, family);
  if (warn) {
    if (family != null) ThemeWarnings.checkFont(family);
    for (final c in r.checks) {
      if (!c.passed) ThemeWarnings.emit('theme: $c');
    }
  }
  return r;
}

/// Debug-only theme warnings through `debugPrint`: each distinct message once.
/// Release builds stay silent.
abstract final class ThemeWarnings {
  static final _seen = <String>{};
  static Set<String>? _families;

  /// Tests capture the messages here.
  @visibleForTesting
  static void Function(String message)? sink;

  /// Tests reset what was already said.
  @visibleForTesting
  static void reset() => _seen.clear();

  static void emit(String message) {
    if (!kDebugMode) return;
    final text = '[OpenConsentry] $message';
    final s = sink;
    if (s != null) {
      s(text);
      return;
    }
    if (_seen.add(text)) debugPrint(text);
  }

  /// Warns once when the app's font manifest has no [family]. Flutter itself
  /// falls back to the platform font for a family it does not know.
  static Future<void> checkFont(String family) async {
    if (!kDebugMode) return;
    try {
      _families ??= await _loadFamilies();
    } catch (_) {
      return;
    }
    if (!hasFamily(_families!, family)) {
      emit(
        'font_family "$family" is not among this app\'s fonts; using the platform font',
      );
    }
  }

  static Future<Set<String>> _loadFamilies() async {
    final raw = await rootBundle.loadString('FontManifest.json');
    return familiesFromManifest(raw);
  }

  /// The family names a `FontManifest.json` lists.
  @visibleForTesting
  static Set<String> familiesFromManifest(String raw) {
    final list = jsonDecode(raw);
    return {
      if (list is List)
        for (final e in list)
          if (e is Map && e['family'] is String) e['family'] as String,
    };
  }

  /// True when [families] holds [family], also as a package font
  /// (`packages/<name>/<family>`).
  @visibleForTesting
  static bool hasFamily(Set<String> families, String family) =>
      families.any((f) => f == family || f.endsWith('/$family'));

  /// Tests set the families the app has.
  @visibleForTesting
  static set families(Set<String>? value) => _families = value;
}
