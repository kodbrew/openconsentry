import 'package:flutter/material.dart';

import '../theme.dart';

/// The theme the gate and the reader draw with, resolved once per build.
class OcScope extends InheritedWidget {
  const OcScope({super.key, required this.theme, required super.child});

  final ResolvedTheme theme;

  static final _fallback = resolveTheme(
    null,
    null,
    Brightness.light,
    warn: false,
  );

  static ResolvedTheme of(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<OcScope>()?.theme ?? _fallback;

  @override
  bool updateShouldNotify(OcScope old) => old.theme != theme;
}

/// The code-side theme of a widget: the app `Theme`'s [OpenConsentryTheme]
/// extension with the widget's own `theme` on top.
OpenConsentryTheme? codeTheme(BuildContext context, OpenConsentryTheme? param) {
  final ext = Theme.of(context).extension<OpenConsentryTheme>();
  return ext == null ? param : ext.merge(param);
}

/// The type scale of the design. Every size scales with the text scaler.
enum TextRole {
  gateTitle(24, 30, FontWeight.w600, -0.01),
  intro(16, 24, FontWeight.w400),
  docTitle(17, 24, FontWeight.w600),
  label(12, 16, FontWeight.w500, 0.06),
  checkbox(16, 24, FontWeight.w400),
  hint(14, 20, FontWeight.w400),
  button(16, 20, FontWeight.w600),
  link(15, 20, FontWeight.w600),
  readerTitle(17, 22, FontWeight.w600),
  stateTitle(19, 26, FontWeight.w600),
  stateBody(16, 24, FontWeight.w400);

  const TextRole(this.size, this.lineHeight, this.weight, [this.tracking = 0]);

  final double size;
  final double lineHeight;
  final FontWeight weight;

  /// Letter spacing in em.
  final double tracking;
}

/// The platform monospace, for the label style.
const monospaceFamily = 'Menlo';
const monospaceFallback = ['Roboto Mono', 'monospace', 'Courier New'];

TextStyle ocStyle(
  ResolvedTheme t,
  TextRole role,
  Color color, {
  bool underline = false,
}) => TextStyle(
  inherit: true,
  fontFamily: role == TextRole.label ? monospaceFamily : t.fontFamily,
  fontFamilyFallback: role == TextRole.label ? monospaceFallback : null,
  fontSize: role.size,
  height: role.lineHeight / role.size,
  fontWeight: role.weight,
  letterSpacing: role.tracking * role.size,
  color: color,
  decoration: underline ? TextDecoration.underline : TextDecoration.none,
  decorationColor: color,
  leadingDistribution: TextLeadingDistribution.even,
);

/// A text in one of the design's roles.
class OcText extends StatelessWidget {
  const OcText(
    this.text,
    this.role, {
    super.key,
    required this.color,
    this.underline = false,
    this.align,
    this.maxLines,
  });

  final String text;
  final TextRole role;
  final Color color;
  final bool underline;
  final TextAlign? align;
  final int? maxLines;

  @override
  Widget build(BuildContext context) => Text(
    text,
    style: ocStyle(OcScope.of(context), role, color, underline: underline),
    textAlign: align,
    maxLines: maxLines,
    overflow: maxLines == null ? null : TextOverflow.ellipsis,
  );
}
