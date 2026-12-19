import 'dart:async';

import 'package:flutter/material.dart';

import 'glyphs.dart';
import 'text.dart';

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
        painter: GlyphPainter(OcGlyph.check, t.accentForeground, stroke: 3.2),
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
