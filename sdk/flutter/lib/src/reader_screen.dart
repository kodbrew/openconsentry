import 'package:flutter/material.dart';

import 'accent.dart';
import 'models.dart';
import 'reader.dart';

const docTitleStyle = TextStyle(fontSize: 17, fontWeight: FontWeight.w600);

/// The full-screen reader of the gate and of `openDocument`: the title, a
/// close button, the text and, when [onAccept] is given, the accept button
/// that unlocks at the end of the text. Without [onAccept] it is read-only.
class ReaderScreen extends StatefulWidget {
  const ReaderScreen({
    super.key,
    required this.doc,
    required this.closeLabel,
    required this.accent,
    required this.onClose,
    this.onEnd,
    this.onAccept,
    this.acceptLabel = '',
    this.scrollToEndLabel = '',
    this.onShown,
  });

  final ConsentDocument doc;
  final String closeLabel;
  final Color? accent;
  final VoidCallback onClose;

  /// Called once the text was scrolled to the end.
  final VoidCallback? onEnd;

  /// The accept button's action; null for a read-only reader.
  final VoidCallback? onAccept;
  final String acceptLabel;
  final String scrollToEndLabel;

  /// Called after the reader's first frame, once it is on screen.
  final VoidCallback? onShown;

  @override
  State<ReaderScreen> createState() => _ReaderScreenState();
}

class _ReaderScreenState extends State<ReaderScreen> {
  bool _atEnd = false;

  @override
  void initState() {
    super.initState();
    if (widget.onShown != null) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) widget.onShown?.call();
      });
    }
  }

  void _end() {
    if (_atEnd || !mounted) return;
    setState(() => _atEnd = true);
    widget.onEnd?.call();
  }

  @override
  Widget build(BuildContext context) {
    final brightness = Theme.of(context).brightness;
    final style = AccentStyle.resolve(
      custom: widget.accent,
      brightness: brightness,
    );
    final html = readerPage(widget.doc, dark: brightness == Brightness.dark);
    final onAccept = widget.onAccept;
    return Material(
      child: SafeArea(
        child: Column(
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 14),
              child: Row(
                children: [
                  Expanded(
                    child: Text(
                      widget.doc.title,
                      style: docTitleStyle,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                  const SizedBox(width: 12),
                  Semantics(
                    button: true,
                    child: GestureDetector(
                      behavior: HitTestBehavior.opaque,
                      onTap: widget.onClose,
                      child: Padding(
                        padding: const EdgeInsets.all(12),
                        child: Text(
                          widget.closeLabel,
                          style: TextStyle(
                            fontSize: 15,
                            fontWeight: FontWeight.w600,
                            color: style.fill,
                          ),
                        ),
                      ),
                    ),
                  ),
                ],
              ),
            ),
            Expanded(child: readerViewBuilder(context, html, _end)),
            if (onAccept != null)
              Padding(
                padding: const EdgeInsets.fromLTRB(20, 8, 20, 12),
                child: AccentButton(
                  label: _atEnd ? widget.acceptLabel : widget.scrollToEndLabel,
                  style: style,
                  disabled: !_atEnd,
                  onPressed: onAccept,
                ),
              ),
          ],
        ),
      ),
    );
  }
}

/// A full-width button in the accent colour. Disabled, it is grey: the same
/// for every accent, with a label of at least 4.5:1.
class AccentButton extends StatelessWidget {
  const AccentButton({
    super.key,
    required this.label,
    required this.style,
    this.disabled = false,
    required this.onPressed,
  });

  final String label;
  final AccentStyle style;
  final bool disabled;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) => Semantics(
    button: true,
    enabled: !disabled,
    child: GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: disabled ? null : onPressed,
      child: Container(
        padding: const EdgeInsets.symmetric(vertical: 14, horizontal: 20),
        alignment: Alignment.center,
        decoration: BoxDecoration(
          color: disabled ? style.disabledFill : style.fill,
          borderRadius: BorderRadius.circular(10),
        ),
        child: Text(
          label,
          textAlign: TextAlign.center,
          style: TextStyle(
            color: disabled ? style.disabledText : style.text,
            fontSize: 16,
            fontWeight: FontWeight.w600,
          ),
        ),
      ),
    ),
  );
}
