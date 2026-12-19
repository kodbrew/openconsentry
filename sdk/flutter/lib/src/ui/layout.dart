import 'dart:math' as math;

import 'package:flutter/material.dart';

import 'text.dart';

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
