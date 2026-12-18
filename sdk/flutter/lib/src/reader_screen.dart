import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'labels.dart';
import 'models.dart';
import 'reader.dart';
import 'ui.dart';

/// What the reader shows.
sealed class ReaderContent {
  const ReaderContent();
  const factory ReaderContent.loading() = ReaderLoading;
  const factory ReaderContent.failed() = ReaderFailed;
  const factory ReaderContent.loaded(ConsentDocument doc) = ReaderLoaded;
}

final class ReaderLoading extends ReaderContent {
  const ReaderLoading();
}

final class ReaderFailed extends ReaderContent {
  const ReaderFailed();
}

final class ReaderLoaded extends ReaderContent {
  const ReaderLoaded(this.doc);
  final ConsentDocument doc;
}

/// The reader opened from the gate: the progress bar and the accept footer.
class ReaderGateOptions {
  const ReaderGateOptions({
    required this.scrollRequired,
    this.progress = 0,
    this.atEnd = false,
    this.onProgress,
    required this.onEnd,
    required this.onAccept,
  });

  /// Accept unlocks only at the end of the text.
  final bool scrollRequired;

  /// How far this open got, 0 to 1. The gate's controller starts every open
  /// at 0.
  final double progress;

  /// This open reached the end of the text.
  final bool atEnd;

  final ValueChanged<double>? onProgress;

  /// The text was scrolled to the end (or a screen reader reached its last
  /// element).
  final VoidCallback onEnd;
  final VoidCallback onAccept;
}

/// The reader of the gate and of `openDocument`: a header with the title,
/// the version line and Close; the text; and, from the gate, a 3 px reading
/// progress bar and the footer ("Scroll to the end to accept", then
/// "Accept"; or "Accept" at once when reading to the end is not required).
/// From a paywall link there is no footer: only Close.
class ReaderScreen extends StatefulWidget {
  const ReaderScreen({
    super.key,
    required this.content,
    required this.labels,
    required this.onClose,
    this.gate,
    this.onRetry,
    this.onShown,
  });

  final ReaderContent content;
  final ConsentLabels labels;
  final VoidCallback onClose;
  final ReaderGateOptions? gate;

  /// Try again after a failed fetch; null hides the button.
  final VoidCallback? onRetry;

  /// Called once, after the text is on screen.
  final VoidCallback? onShown;

  @override
  State<ReaderScreen> createState() => _ReaderScreenState();
}

class _ReaderScreenState extends State<ReaderScreen> {
  bool _shown = false;

  void _end() {
    if (mounted) widget.gate?.onEnd();
  }

  void _onProgress(double p) {
    if (mounted) widget.gate?.onProgress?.call(p);
  }

  /// Reports, once, that the text is on screen; with [end], also that it was
  /// read to the end (a document without text has nothing to scroll).
  void _reportShown({bool end = false}) {
    if (_shown) return;
    _shown = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      widget.onShown?.call();
      if (end) _end();
    });
  }

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    final content = widget.content;
    final gate = widget.gate;
    final labels = widget.labels;
    final doc = content is ReaderLoaded ? content.doc : null;
    final empty = doc != null && (doc.bodyHtml ?? '').trim().isEmpty;
    final Widget body;
    switch (content) {
      case ReaderLoading():
        body = _Loading(labels: labels);
      case ReaderFailed():
        body = StateView(
          kind: StateKind.error,
          title: labels.documentErrorTitle,
          message: labels.errorMessage,
          actionLabel: widget.onRetry == null ? null : labels.retry,
          actionIcon: OcGlyph.reload,
          onAction: widget.onRetry,
        );
      case ReaderLoaded() when empty:
        // Shown and read to the end, so Accept works for a required one.
        _reportShown(end: true);
        body = StateView(
          kind: StateKind.empty,
          title: labels.documentEmptyTitle,
          message: labels.documentEmptyMessage,
        );
      case ReaderLoaded(:final doc):
        _reportShown();
        final scale = MediaQuery.textScalerOf(context).scale(16) / 16;
        body = readerViewBuilder(
          context,
          readerPage(doc, theme: t, textScale: scale),
          _end,
          _onProgress,
        );
    }
    final canAccept = gate != null && (!gate.scrollRequired || gate.atEnd);
    return CallbackShortcuts(
      bindings: {
        const SingleActivator(LogicalKeyboardKey.escape): widget.onClose,
      },
      child: Focus(
        autofocus: true,
        child: Material(
          color: t.surface,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              SafeArea(
                bottom: false,
                child: _Header(
                  doc: doc,
                  labels: labels,
                  onClose: widget.onClose,
                  progress: gate != null && doc != null && !empty
                      ? gate.progress
                      : null,
                ),
              ),
              Expanded(
                child: SafeArea(
                  top: false,
                  bottom: gate == null || doc == null,
                  child: body,
                ),
              ),
              if (gate != null && doc != null)
                // Full width on phones; in the modal, label-sized on the right.
                LayoutBuilder(
                  builder: (context, c) {
                    final wide = isWide(c.maxWidth);
                    return FooterBar(
                      padding: EdgeInsets.symmetric(
                        horizontal: wide ? 28 : 20,
                        vertical: wide ? 16 : 12,
                      ),
                      child: Align(
                        alignment: AlignmentDirectional.centerEnd,
                        child: PrimaryButton(
                          label: canAccept
                              ? labels.acceptAndClose
                              : labels.scrollToEnd,
                          icon: canAccept ? OcGlyph.check : null,
                          disabled: !canAccept,
                          fullWidth: !wide,
                          minWidth: wide ? 220 : 0,
                          onTap: gate.onAccept,
                        ),
                      ),
                    );
                  },
                ),
            ],
          ),
        ),
      ),
    );
  }
}

class _Header extends StatelessWidget {
  const _Header({
    required this.doc,
    required this.labels,
    required this.onClose,
    required this.progress,
  });

  final ConsentDocument? doc;
  final ConsentLabels labels;
  final VoidCallback onClose;

  /// The reading progress, 0 to 1; null hides the bar.
  final double? progress;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    final doc = this.doc;
    final progress = this.progress;
    return Stack(
      children: [
        Container(
          constraints: const BoxConstraints(minHeight: 64),
          padding: const EdgeInsets.fromLTRB(20, 8, 12, 8),
          decoration: BoxDecoration(
            color: t.surface,
            border: Border(bottom: BorderSide(color: t.divider)),
          ),
          child: Row(
            children: [
              Expanded(
                child: doc == null
                    ? const SizedBox.shrink()
                    : Column(
                        mainAxisSize: MainAxisSize.min,
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Semantics(
                            header: true,
                            child: OcText(
                              doc.title,
                              TextRole.readerTitle,
                              color: t.text,
                              maxLines: 1,
                            ),
                          ),
                          const SizedBox(height: 2),
                          OcText(
                            labels.readerLine(doc.version, doc.language),
                            TextRole.label,
                            color: t.secondaryText,
                          ),
                        ],
                      ),
              ),
              const SizedBox(width: 12),
              Pressable(
                onTap: onClose,
                radius: t.cornerRadius,
                builder: (context, pressed) => Opacity(
                  opacity: pressed ? 0.7 : 1,
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(
                      minWidth: 48,
                      minHeight: 48,
                    ),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 8),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          OcIcon(OcGlyph.close, size: 17, color: t.text),
                          const SizedBox(width: 8),
                          OcText(labels.close, TextRole.button, color: t.text),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            ],
          ),
        ),
        if (progress != null)
          Positioned(
            left: 0,
            right: 0,
            bottom: 0,
            height: 3,
            child: ExcludeSemantics(
              child: FractionallySizedBox(
                alignment: Alignment.centerLeft,
                widthFactor: progress.clamp(0, 1).toDouble(),
                child: ColoredBox(color: t.accentLine),
              ),
            ),
          ),
      ],
    );
  }
}

class _Loading extends StatelessWidget {
  const _Loading({required this.labels});

  final ConsentLabels labels;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    return SingleChildScrollView(
      physics: const NeverScrollableScrollPhysics(),
      padding: const EdgeInsets.all(20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Semantics(
            liveRegion: true,
            child: MergeSemantics(
              child: Row(
                children: [
                  Spinner(color: t.secondaryText),
                  const SizedBox(width: 10),
                  OcText(
                    labels.loadingDocument,
                    TextRole.hint,
                    color: t.secondaryText,
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 24),
          for (final w in const [
            0.92,
            0.84,
            0.88,
            0.58,
            0,
            0.38,
            0.9,
            0.86,
            0.67,
          ])
            if (w == 0)
              const SizedBox(height: 22)
            else
              Padding(
                padding: const EdgeInsets.only(bottom: 12),
                child: SkeletonBlock(widthFactor: w.toDouble(), height: 14),
              ),
        ],
      ),
    );
  }
}

/// Full screen on phones; on wider screens a 760 wide modal on the scrim.
class ReaderFrame extends StatelessWidget {
  const ReaderFrame({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, c) => isWide(c.maxWidth)
        ? ModalPanel(
            width: 760,
            color: OcScope.of(context).surface,
            fixedHeight: true,
            safeArea: true,
            child: child,
          )
        : child,
  );
}

/// The reader's route: transparent, so on wide screens the page behind shows
/// through the scrim.
PageRoute<void> readerRoute(WidgetBuilder builder) => PageRouteBuilder<void>(
  opaque: false,
  fullscreenDialog: true,
  transitionDuration: const Duration(milliseconds: 200),
  reverseTransitionDuration: const Duration(milliseconds: 150),
  pageBuilder: (context, _, _) => builder(context),
  transitionsBuilder: (context, animation, _, child) =>
      FadeTransition(opacity: animation, child: child),
);
