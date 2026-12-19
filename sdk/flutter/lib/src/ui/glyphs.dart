import 'dart:math' as math;

import 'package:flutter/material.dart';

/// The line icons of the design, drawn on a 24 grid so they need no icon
/// font.
enum OcGlyph {
  doc(2),
  chevron(2),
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
