import 'dart:math' as math;
import 'dart:ui';

/// Default accent in light mode: #1f4fd1.
const defaultAccentLight = Color(0xFF1F4FD1);

/// Default accent in dark mode, a lighter tint of the same hue: #7d9fff.
/// Contrast 7.38:1 against Material's dark surface #121212 and 5.49:1 against
/// #2c2c2e, the lightest dark surface.
const defaultAccentDark = Color(0xFF7D9FFF);

const _white = Color(0xFFFFFFFF);
const _nearBlack = Color(0xFF111111);

/// WCAG relative luminance of a colour, from its 8-bit sRGB channels.
double relativeLuminance(Color c) {
  double lin(double v) {
    return v <= 0.03928
        ? v / 12.92
        : math.pow((v + 0.055) / 1.055, 2.4).toDouble();
  }

  return 0.2126 * lin(((c.r * 255).round()) / 255) +
      0.7152 * lin(((c.g * 255).round()) / 255) +
      0.0722 * lin(((c.b * 255).round()) / 255);
}

/// WCAG contrast ratio between two colours.
double contrastRatio(Color a, Color b) {
  final la = relativeLuminance(a);
  final lb = relativeLuminance(b);
  return (math.max(la, lb) + 0.05) / (math.min(la, lb) + 0.05);
}

/// Fill of a disabled button in light mode: #e5e5ea.
const disabledFillLight = Color(0xFFE5E5EA);

/// Label of a disabled button in light mode: #636366 (4.77:1 on its fill).
const disabledTextLight = Color(0xFF636366);

/// Fill of a disabled button in dark mode: #3a3a3c.
const disabledFillDark = Color(0xFF3A3A3C);

/// Label of a disabled button in dark mode: #aeaeb2 (5.13:1 on its fill).
const disabledTextDark = Color(0xFFAEAEB2);

/// The fill of buttons, links and ticked boxes, the text colour on that fill,
/// and the colours of a disabled button.
class AccentStyle {
  const AccentStyle(
    this.fill,
    this.text, [
    this.disabledFill = disabledFillLight,
    this.disabledText = disabledTextLight,
  ]);

  final Color fill;
  final Color text;

  /// A disabled button is grey, the same for every accent: #e5e5ea with
  /// #636366 in light mode, #3a3a3c with #aeaeb2 in dark mode.
  final Color disabledFill;
  final Color disabledText;

  /// [custom] stays as given in both modes; only its text colour is picked
  /// (white or near-black, whichever has more contrast). Without it, light
  /// mode uses #1f4fd1 and dark mode the lighter tint #7d9fff.
  factory AccentStyle.resolve({Color? custom, required Brightness brightness}) {
    final dark = brightness == Brightness.dark;
    final fill = custom ?? (dark ? defaultAccentDark : defaultAccentLight);
    final text = contrastRatio(fill, _white) >= contrastRatio(fill, _nearBlack)
        ? _white
        : _nearBlack;
    return dark
        ? AccentStyle(fill, text, disabledFillDark, disabledTextDark)
        : AccentStyle(fill, text);
  }
}
