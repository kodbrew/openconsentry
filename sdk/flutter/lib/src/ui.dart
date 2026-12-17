import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import 'theme.dart';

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
/// extension, then the widget's own `theme`, then the deprecated
/// `accentColor`, each set token winning over the one before.
OpenConsentryTheme? codeTheme(
  BuildContext context,
  OpenConsentryTheme? param,
  Color? accentColor,
) {
  final ext = Theme.of(context).extension<OpenConsentryTheme>();
  var t = ext == null ? param : ext.merge(param);
  if (accentColor != null) {
    t = (t ?? const OpenConsentryTheme()).merge(
      OpenConsentryTheme.accent(accentColor),
    );
  }
  return t;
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

/// The tracking Apple's system font gets by size (points), from the SF Pro
/// table in the Human Interface Guidelines. UIKit and SwiftUI apply it on
/// their own; Flutter does not, so its text runs about 4 % wider than the same
/// text in a native app.
const _sfTracking = {
  12: 0.0,
  13: -0.08,
  14: -0.15,
  15: -0.23,
  16: -0.31,
  17: -0.43,
  18: -0.44,
  19: -0.45,
  20: -0.45,
  21: -0.36,
  22: -0.26,
  23: -0.17,
  24: -0.07,
};

/// The system font's own tracking at [size] on Apple platforms; 0 elsewhere
/// and for a custom font family.
@visibleForTesting
double systemTracking(
  double size, {
  String? fontFamily,
  TargetPlatform? platform,
}) {
  final p = platform ?? defaultTargetPlatform;
  if (fontFamily != null) return 0;
  if (p != TargetPlatform.iOS && p != TargetPlatform.macOS) return 0;
  final t = _sfTracking[size.round().clamp(12, 24)] ?? 0;
  // SF Pro Display (see systemDisplayFamily) gets none of the optical
  // tracking UIKit gives it; this matches SwiftUI's width at 24 pt.
  return size >= 20 ? t + _displayTracking : t;
}

const _displayTracking = 0.35;

/// The system font's optical size on Apple platforms: SF Pro Display from 20
/// points, as UIKit and SwiftUI pick it (narrower than SF Pro Text at the same
/// size); null keeps the inherited family (SF Pro Text there, and elsewhere
/// the platform's own font).
@visibleForTesting
String? systemDisplayFamily(
  double size, {
  String? fontFamily,
  TargetPlatform? platform,
}) {
  final p = platform ?? defaultTargetPlatform;
  if (fontFamily != null || size < 20) return null;
  if (p != TargetPlatform.iOS && p != TargetPlatform.macOS) return null;
  return 'CupertinoSystemDisplay';
}

TextStyle ocStyle(
  ResolvedTheme t,
  TextRole role,
  Color color, {
  bool underline = false,
}) => TextStyle(
  inherit: true,
  fontFamily: role == TextRole.label
      ? monospaceFamily
      : t.fontFamily ?? systemDisplayFamily(role.size),
  fontFamilyFallback: role == TextRole.label ? monospaceFallback : null,
  fontSize: role.size,
  height: role.lineHeight / role.size,
  fontWeight: role.weight,
  letterSpacing:
      role.tracking * role.size +
      (role == TextRole.label
          ? 0
          : systemTracking(role.size, fontFamily: t.fontFamily)),
  color: color,
  decoration: underline ? TextDecoration.underline : TextDecoration.none,
  decorationColor: color,
  leadingDistribution: TextLeadingDistribution.even,
);

/// On Apple platforms the gate's title and intro use their line height only
/// to space the lines, as SwiftUI's `lineSpacing` does: no extra leading
/// above the first line or below the last, so the cards below sit where they
/// do in the native SDK. Elsewhere every line gets the full line height.
@visibleForTesting
TextHeightBehavior? appleTextHeight({TargetPlatform? platform}) {
  final p = platform ?? defaultTargetPlatform;
  if (p != TargetPlatform.iOS && p != TargetPlatform.macOS) return null;
  return const TextHeightBehavior(
    applyHeightToFirstAscent: false,
    applyHeightToLastDescent: false,
  );
}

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
    textHeightBehavior: role == TextRole.gateTitle || role == TextRole.intro
        ? appleTextHeight()
        : null,
    textAlign: align,
    maxLines: maxLines,
    overflow: maxLines == null ? null : TextOverflow.ellipsis,
  );
}

/// The line icons of the design, drawn on a 24 grid so they need no icon
/// font.
enum OcGlyph {
  doc(2),
  chevron(2),
  tick(3.2),
  check(2.4),
  lock(2.6),
  info(2),
  close(2.2),
  alert(2.2),
  reload(2.2),
  dashedCircle(2),
  checkCircle(2.2),
  inbox(2);

  const OcGlyph(this.stroke);
  final double stroke;
}

/// One glyph at [size] (scaled with the text scaler), in [color].
class OcIcon extends StatelessWidget {
  const OcIcon(
    this.glyph, {
    super.key,
    required this.size,
    required this.color,
    this.stroke,
  });

  final OcGlyph glyph;
  final double size;
  final Color color;

  /// The stroke on the 24 grid; null: the glyph's own.
  final double? stroke;

  @override
  Widget build(BuildContext context) {
    final s = scaled(context, size);
    return ExcludeSemantics(
      child: CustomPaint(
        size: Size.square(s),
        painter: GlyphPainter(glyph, color, stroke: stroke),
      ),
    );
  }
}

/// A fixed size that grows with the text scaler (at most twice).
double scaled(BuildContext context, double size) =>
    math.min(MediaQuery.textScalerOf(context).scale(size), size * 2);

class GlyphPainter extends CustomPainter {
  GlyphPainter(this.glyph, this.color, {this.stroke});

  final OcGlyph glyph;
  final Color color;
  final double? stroke;

  @override
  void paint(Canvas canvas, Size size) {
    canvas.save();
    canvas.scale(size.width / 24, size.height / 24);
    final paint = Paint()
      ..color = color
      ..style = PaintingStyle.stroke
      ..strokeWidth = stroke ?? glyph.stroke
      ..strokeCap = StrokeCap.round
      ..strokeJoin = StrokeJoin.round;
    final p = Path();
    void line(List<double> xy) {
      p.moveTo(xy[0], xy[1]);
      for (var i = 2; i < xy.length; i += 2) {
        p.lineTo(xy[i], xy[i + 1]);
      }
    }

    void circle() =>
        p.addOval(Rect.fromCircle(center: const Offset(12, 12), radius: 9));
    const r2 = Radius.circular(2);
    switch (glyph) {
      case OcGlyph.doc:
        p
          ..moveTo(14, 3)
          ..lineTo(6, 3)
          ..arcToPoint(const Offset(4, 5), radius: r2, clockwise: false)
          ..lineTo(4, 19)
          ..arcToPoint(const Offset(6, 21), radius: r2, clockwise: false)
          ..lineTo(18, 21)
          ..arcToPoint(const Offset(20, 19), radius: r2, clockwise: false)
          ..lineTo(20, 9)
          ..close();
        line([14, 3, 14, 9, 20, 9]);
        line([8, 13, 16, 13]);
        line([8, 17, 13, 17]);
      case OcGlyph.chevron:
        line([9, 6, 15, 12, 9, 18]);
      case OcGlyph.tick:
      case OcGlyph.check:
        line([5, 12.5, 9.5, 17, 19, 7.5]);
      case OcGlyph.lock:
        p.addRRect(RRect.fromLTRBR(5, 11, 19, 21, r2));
        p
          ..moveTo(8, 11)
          ..lineTo(8, 8)
          ..arcToPoint(const Offset(16, 8), radius: const Radius.circular(4))
          ..lineTo(16, 11);
      case OcGlyph.info:
        circle();
        line([12, 11, 12, 16]);
        line([12, 8, 12.01, 8]);
      case OcGlyph.close:
        line([6, 6, 18, 18]);
        line([18, 6, 6, 18]);
      case OcGlyph.alert:
        circle();
        line([12, 7.5, 12, 13]);
        line([12, 16.5, 12.01, 16.5]);
      case OcGlyph.reload:
        p
          ..moveTo(20, 12)
          ..arcToPoint(
            const Offset(17.66, 6.34),
            radius: const Radius.circular(8),
            largeArc: true,
          );
        line([20, 4, 20, 9, 15, 9]);
      case OcGlyph.dashedCircle:
        final ring = Path()
          ..addOval(Rect.fromCircle(center: const Offset(12, 12), radius: 9));
        for (final m in ring.computeMetrics()) {
          var d = 0.0;
          while (d < m.length) {
            p.addPath(m.extractPath(d, math.min(d + 3, m.length)), Offset.zero);
            d += 6.3;
          }
        }
      case OcGlyph.checkCircle:
        circle();
        line([8, 12.5, 10.8, 15.3, 16.5, 9.5]);
      case OcGlyph.inbox:
        line([4, 13, 6.5, 6, 17.5, 6, 20, 13, 20, 19, 4, 19, 4, 13]);
        line([4, 13, 8.5, 13, 9.5, 15, 14.5, 15, 15.5, 13, 20, 13]);
    }
    canvas.drawPath(p, paint);
    canvas.restore();
  }

  @override
  bool shouldRepaint(GlyphPainter old) =>
      old.glyph != glyph || old.color != color || old.stroke != stroke;
}

/// The design's spinner: a faint ring with a turning quarter arc. It stands
/// still when the platform asks for less motion.
class Spinner extends StatefulWidget {
  const Spinner({super.key, required this.color, this.size = 16});

  final Color color;
  final double size;

  @override
  State<Spinner> createState() => _SpinnerState();
}

class _SpinnerState extends State<Spinner> with SingleTickerProviderStateMixin {
  late final AnimationController _turn = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 900),
  );

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (MediaQuery.disableAnimationsOf(context)) {
      _turn.stop();
    } else if (!_turn.isAnimating) {
      _turn.repeat();
    }
  }

  @override
  void dispose() {
    _turn.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final s = scaled(context, widget.size);
    return ExcludeSemantics(
      child: RotationTransition(
        turns: _turn,
        child: CustomPaint(
          size: Size.square(s),
          painter: _SpinnerPainter(widget.color),
        ),
      ),
    );
  }
}

class _SpinnerPainter extends CustomPainter {
  _SpinnerPainter(this.color);
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    canvas.scale(size.width / 24, size.height / 24);
    final p = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 2.6
      ..strokeCap = StrokeCap.round;
    const rect = Rect.fromLTWH(3, 3, 18, 18);
    canvas.drawOval(rect, p..color = color.withValues(alpha: 0.25));
    canvas.drawArc(rect, 0, -math.pi / 2, false, p..color = color);
  }

  @override
  bool shouldRepaint(_SpinnerPainter old) => old.color != color;
}

/// A tappable area with the design's press state and its 2 px focus ring
/// (shown for keyboard, switch and D-pad focus, not for touch). Enter and
/// Space activate it.
class Pressable extends StatefulWidget {
  const Pressable({
    super.key,
    required this.onTap,
    required this.builder,
    required this.radius,
    this.gap = 2,
    this.label,
    this.hint,
    this.checked,
    this.button = true,
  });

  /// Null: disabled.
  final VoidCallback? onTap;
  final Widget Function(BuildContext context, bool pressed) builder;
  final double radius;
  final double gap;

  /// Replaces the children's semantics when given.
  final String? label;
  final String? hint;

  /// A checkbox when not null.
  final bool? checked;
  final bool button;

  @override
  State<Pressable> createState() => _PressableState();
}

class _PressableState extends State<Pressable> {
  bool _pressed = false;
  bool _focused = false;

  void _press(bool v) {
    if (_pressed != v && mounted) setState(() => _pressed = v);
  }

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    final onTap = widget.onTap;
    final enabled = onTap != null;
    final out = widget.gap + 2;
    return Semantics(
      container: true,
      button: widget.checked == null && widget.button,
      checked: widget.checked,
      enabled: enabled,
      label: widget.label,
      hint: widget.hint,
      onTap: onTap,
      excludeSemantics: widget.label != null,
      child: FocusableActionDetector(
        enabled: enabled,
        mouseCursor: enabled ? SystemMouseCursors.click : MouseCursor.defer,
        onShowFocusHighlight: (v) {
          if (mounted) setState(() => _focused = v);
        },
        actions: {
          ActivateIntent: CallbackAction<ActivateIntent>(
            onInvoke: (_) {
              onTap?.call();
              return null;
            },
          ),
        },
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          excludeFromSemantics: true,
          onTapDown: enabled ? (_) => _press(true) : null,
          onTapUp: enabled ? (_) => _press(false) : null,
          onTapCancel: enabled ? () => _press(false) : null,
          onTap: onTap,
          child: Stack(
            clipBehavior: Clip.none,
            children: [
              widget.builder(context, _pressed),
              if (_focused && enabled)
                Positioned(
                  left: -out,
                  top: -out,
                  right: -out,
                  bottom: -out,
                  child: IgnorePointer(
                    child: DecoratedBox(
                      decoration: BoxDecoration(
                        border: Border.all(color: t.accentLine, width: 2),
                        borderRadius: BorderRadius.circular(
                          widget.radius + out,
                        ),
                      ),
                    ),
                  ),
                ),
            ],
          ),
        ),
      ),
    );
  }
}

/// The primary button: accent fill and label; neutral grey with an outline
/// while disabled; a spinner while busy.
class PrimaryButton extends StatelessWidget {
  const PrimaryButton({
    super.key,
    required this.label,
    required this.onTap,
    this.icon,
    this.disabled = false,
    this.busy = false,
    this.fullWidth = true,
    this.minWidth = 0,
  });

  final String label;
  final VoidCallback onTap;
  final OcGlyph? icon;
  final bool disabled;
  final bool busy;
  final bool fullWidth;
  final double minWidth;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    final fg = disabled ? t.secondaryText : t.accentForeground;
    return Pressable(
      onTap: disabled || busy ? null : onTap,
      radius: t.cornerRadius,
      builder: (context, pressed) {
        final edge = disabled
            ? t.border
            : (t.accentNeedsEdge ? t.accentLine : null);
        return ConstrainedBox(
          constraints: BoxConstraints(
            minHeight: 48,
            minWidth: fullWidth ? double.infinity : minWidth,
          ),
          child: DecoratedBox(
            decoration: BoxDecoration(
              color: disabled
                  ? t.disabledFill
                  : (pressed ? t.accentPressed : t.accent),
              borderRadius: BorderRadius.circular(t.cornerRadius),
              border: edge == null ? null : Border.all(color: edge),
            ),
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 10),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                mainAxisAlignment: MainAxisAlignment.center,
                children: [
                  if (busy) ...[
                    Spinner(color: t.accentForeground, size: 18),
                    const SizedBox(width: 8),
                  ] else if (icon != null) ...[
                    OcIcon(icon!, size: 17, color: fg),
                    const SizedBox(width: 8),
                  ],
                  Flexible(
                    child: OcText(
                      label,
                      TextRole.button,
                      color: fg,
                      align: TextAlign.center,
                    ),
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );
  }
}

/// The 24 checkbox: locked (subtleFill and a lock), open (border outline) or
/// ticked (accent and a tick).
class CheckBox extends StatelessWidget {
  const CheckBox({super.key, required this.checked, required this.locked});

  final bool checked;
  final bool locked;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    final side = scaled(context, 24);
    final radius = BorderRadius.circular(t.smallRadius);
    final BoxDecoration deco;
    Widget? mark;
    if (checked) {
      deco = BoxDecoration(
        color: t.accent,
        borderRadius: radius,
        border: t.accentNeedsEdge ? Border.all(color: t.accentLine) : null,
      );
      mark = CustomPaint(
        size: Size.square(side),
        painter: GlyphPainter(OcGlyph.tick, t.accentForeground),
      );
    } else if (locked) {
      deco = BoxDecoration(
        color: t.subtleFill,
        borderRadius: radius,
        border: Border.all(color: t.border, width: 2),
      );
      mark = OcIcon(OcGlyph.lock, size: 13, color: t.secondaryText);
    } else {
      deco = BoxDecoration(
        color: t.surface,
        borderRadius: radius,
        border: Border.all(color: t.border, width: 2),
      );
    }
    return ExcludeSemantics(
      child: Container(
        width: side,
        height: side,
        alignment: Alignment.center,
        decoration: deco,
        child: mark,
      ),
    );
  }
}

/// A grey placeholder block of the loading skeletons.
class SkeletonBlock extends StatelessWidget {
  const SkeletonBlock({
    super.key,
    required this.widthFactor,
    required this.height,
    this.radius = 4,
  });

  final double widthFactor;
  final double height;
  final double radius;

  @override
  Widget build(BuildContext context) => FractionallySizedBox(
    alignment: Alignment.centerLeft,
    widthFactor: widthFactor,
    child: Container(
      height: height,
      decoration: BoxDecoration(
        color: OcScope.of(context).subtleFill,
        borderRadius: BorderRadius.circular(radius),
      ),
    ),
  );
}

/// Shows [child] only after [delay], so a fast answer never flashes a
/// skeleton.
class Delayed extends StatefulWidget {
  const Delayed({super.key, required this.delay, required this.child});

  final Duration delay;
  final Widget child;

  @override
  State<Delayed> createState() => _DelayedState();
}

class _DelayedState extends State<Delayed> {
  Timer? _timer;
  bool _shown = false;

  @override
  void initState() {
    super.initState();
    if (widget.delay == Duration.zero) {
      _shown = true;
    } else {
      _timer = Timer(widget.delay, () {
        if (mounted) setState(() => _shown = true);
      });
    }
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) =>
      _shown ? widget.child : const SizedBox.shrink();
}

enum StateKind { error, empty }

/// The centred error and empty states: a disc with an icon, a title, a
/// message and an optional action.
class StateView extends StatelessWidget {
  const StateView({
    super.key,
    required this.kind,
    required this.title,
    required this.message,
    this.actionLabel,
    this.actionIcon,
    this.onAction,
  });

  final StateKind kind;
  final String title;
  final String message;
  final String? actionLabel;
  final OcGlyph? actionIcon;
  final VoidCallback? onAction;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    final error = kind == StateKind.error;
    final action = onAction;
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.all(24),
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 420),
          child: Semantics(
            liveRegion: error,
            container: true,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Container(
                  width: 56,
                  height: 56,
                  alignment: Alignment.center,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    color: error ? t.errorSurface : t.subtleFill,
                    border: Border.all(color: error ? t.error : t.divider),
                  ),
                  child: OcIcon(
                    error ? OcGlyph.alert : OcGlyph.inbox,
                    size: 26,
                    color: error ? t.error : t.text,
                  ),
                ),
                const SizedBox(height: 16),
                Semantics(
                  header: true,
                  child: OcText(
                    title,
                    TextRole.stateTitle,
                    color: t.text,
                    align: TextAlign.center,
                  ),
                ),
                const SizedBox(height: 6),
                OcText(
                  message,
                  TextRole.stateBody,
                  color: t.secondaryText,
                  align: TextAlign.center,
                ),
                if (actionLabel != null && action != null) ...[
                  const SizedBox(height: 20),
                  PrimaryButton(
                    label: actionLabel!,
                    icon: actionIcon,
                    fullWidth: false,
                    minWidth: 180,
                    onTap: action,
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// Whether a width gets the modal layout (tablets and large windows) rather
/// than the full-screen one.
bool isWide(double width) => width >= 600;

/// The modal's shadow: 0 24 60 −20 rgba(14,18,34,.45).
const modalShadow = [
  BoxShadow(
    color: Color(0x730E1222),
    offset: Offset(0, 24),
    blurRadius: 60,
    spreadRadius: -20,
  ),
];

/// A modal panel on the scrim, [width] wide (at most the screen less 48) and
/// at most 90 % of the height; [fixedHeight] makes it exactly that high.
class ModalPanel extends StatelessWidget {
  const ModalPanel({
    super.key,
    required this.width,
    required this.color,
    required this.child,
    this.fixedHeight = false,
    this.safeArea = false,
    this.label,
  });

  final double width;
  final Color color;
  final Widget child;
  final bool fixedHeight;

  /// Sizes and centres the panel in the safe area (the scrim still covers
  /// the whole screen), as SwiftUI lays out the reader's modal.
  final bool safeArea;
  final String? label;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    return LayoutBuilder(
      builder: (context, c) {
        final pad = safeArea ? MediaQuery.paddingOf(context) : EdgeInsets.zero;
        final maxW = c.maxWidth - pad.horizontal;
        final maxH = c.maxHeight - pad.vertical;
        final w = math.min(width, maxW - 48);
        final h = math.max(math.min(320.0, maxH), maxH * 0.9);
        final radius = BorderRadius.circular(t.modalRadius);
        return Stack(
          children: [
            Positioned.fill(child: ColoredBox(color: t.scrim)),
            Positioned.fill(
              child: Padding(
                padding: pad,
                child: Center(
                  child: Semantics(
                    scopesRoute: true,
                    namesRoute: label != null,
                    explicitChildNodes: true,
                    label: label,
                    child: Container(
                      width: w,
                      height: fixedHeight ? h : null,
                      constraints: BoxConstraints(maxHeight: h),
                      decoration: BoxDecoration(
                        color: color,
                        borderRadius: radius,
                        boxShadow: modalShadow,
                      ),
                      foregroundDecoration: BoxDecoration(
                        borderRadius: radius,
                        border: Border.all(color: t.divider),
                      ),
                      child: ClipRRect(
                        borderRadius: radius,
                        child: MediaQuery.removePadding(
                          context: context,
                          removeTop: true,
                          removeBottom: true,
                          removeLeft: true,
                          removeRight: true,
                          child: child,
                        ),
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ],
        );
      },
    );
  }
}

/// A bar pinned to the bottom: `surface` with a top `divider`, reaching under
/// the home indicator.
class FooterBar extends StatelessWidget {
  const FooterBar({super.key, required this.padding, required this.child});

  final EdgeInsets padding;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    return DecoratedBox(
      decoration: BoxDecoration(
        color: t.surface,
        border: Border(top: BorderSide(color: t.divider)),
      ),
      child: SafeArea(
        top: false,
        child: Padding(padding: padding, child: child),
      ),
    );
  }
}
