import 'package:flutter/material.dart';

import 'accent.dart';
import 'client.dart';
import 'controller.dart';
import 'labels.dart';
import 'models.dart';
import 'reader_screen.dart';

/// Shows the gate's pending documents and shows [child] only after the server
/// answers allow. Each document opens in a reader; its box unlocks once the
/// text was scrolled to the end. Optional documents are unticked boxes that
/// never block; an unticked one is recorded as declined. Errors keep the gate
/// closed.
class ConsentGate extends StatefulWidget {
  const ConsentGate({
    super.key,
    required this.client,
    required this.gate,
    this.language,
    this.labels = ConsentLabels.en,
    this.loading,
    this.onAllow,
    this.onError,
    this.offerOptional = false,
    this.metadata,
    this.accentColor,
    required this.child,
  });

  /// #1f4fd1, the default accent in light mode.
  static const defaultAccentColor = defaultAccentLight;

  /// #7d9fff, the default accent in dark mode.
  static const defaultAccentColorDark = defaultAccentDark;

  /// The client, with a client token from your backend.
  final ConsentClient client;

  /// Gate key, for example `signup`.
  final String gate;

  /// Language of the texts (default: the workspace's).
  final String? language;

  /// [ConsentLabels.en] (default), [ConsentLabels.tr], or your own.
  final ConsentLabels labels;

  /// Shown while checking (default: a spinner).
  final Widget? loading;

  /// Called once the gate allows, with the receipt when decisions were just
  /// recorded.
  final void Function(GateResult res, Receipt? receipt)? onAllow;

  /// Called when the check or the recording fails. The gate stays closed.
  final void Function(Object error)? onError;

  /// Also offer optional documents when the gate already allows. They never
  /// block.
  final bool offerOptional;

  /// Stored with the decisions, for example `{'screen': 'signup'}`.
  final Map<String, Object?>? metadata;

  /// Colour of buttons, links and ticked boxes. Default: #1f4fd1 in light mode
  /// and the lighter tint #7d9fff in dark mode. A colour you pass is used as
  /// given in both modes.
  final Color? accentColor;

  /// Shown only after the server answers allow.
  final Widget child;

  @override
  State<ConsentGate> createState() => _ConsentGateState();
}

class _ConsentGateState extends State<ConsentGate> {
  late final ConsentGateController _controller;
  Route<void>? _reader;

  @override
  void initState() {
    super.initState();
    _controller = ConsentGateController(
      client: widget.client,
      gate: widget.gate,
      language: widget.language,
      offerOptional: widget.offerOptional,
      metadata: widget.metadata,
      onAllow: widget.onAllow,
      onError: widget.onError,
    )..addListener(_syncReader);
    _controller.check();
  }

  @override
  void didUpdateWidget(ConsentGate old) {
    super.didUpdateWidget(old);
    _controller
      ..client = widget.client
      ..gate = widget.gate
      ..language = widget.language
      ..offerOptional = widget.offerOptional
      ..metadata = widget.metadata
      ..onAllow = widget.onAllow
      ..onError = widget.onError;
    if (old.client != widget.client ||
        old.gate != widget.gate ||
        old.language != widget.language ||
        old.offerOptional != widget.offerOptional) {
      _controller.check();
    }
  }

  @override
  void dispose() {
    _controller
      ..removeListener(_syncReader)
      ..dispose();
    super.dispose();
  }

  /// Opens the reader route for the open document, and closes it when the
  /// document is closed.
  void _syncReader() {
    final doc = _controller.openDocument;
    final open = _reader;
    if (doc != null && open == null) {
      final route = MaterialPageRoute<void>(
        fullscreenDialog: true,
        builder: (_) => ReaderScreen(
          doc: doc,
          closeLabel: widget.labels.close,
          accent: widget.accentColor,
          onClose: _controller.close,
          onEnd: () => _controller.markRead(doc),
          onAccept: () => _controller.acceptInReader(doc),
          acceptLabel: widget.labels.acceptAndClose,
          scrollToEndLabel: widget.labels.scrollToEnd,
        ),
      );
      _reader = route;
      Navigator.of(context).push(route).then((_) {
        if (_reader == route) {
          _reader = null;
          _controller.close();
        }
      });
    } else if (doc == null && open != null) {
      _reader = null;
      final nav = open.navigator;
      if (nav == null || !open.isActive) return;
      if (open.isCurrent) {
        nav.pop();
      } else {
        nav.removeRoute(open);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final labels = widget.labels;
    final style = AccentStyle.resolve(
      custom: widget.accentColor,
      brightness: Theme.of(context).brightness,
    );
    return ListenableBuilder(
      listenable: _controller,
      builder: (context, _) => switch (_controller.state) {
        GateAllowed() => widget.child,
        GateLoading() =>
          widget.loading ??
              Center(
                child: Padding(
                  padding: const EdgeInsets.all(24),
                  child: CircularProgressIndicator(
                    semanticsLabel: labels.loading,
                  ),
                ),
              ),
        GateFailed() => Center(
          child: Semantics(
            liveRegion: true,
            child: Padding(
              padding: const EdgeInsets.all(24),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text(labels.error, textAlign: TextAlign.center, style: _body),
                  const SizedBox(height: 12),
                  AccentButton(
                    label: labels.retry,
                    style: style,
                    onPressed: _controller.check,
                  ),
                ],
              ),
            ),
          ),
        ),
        GateConsent() => _ConsentForm(
          controller: _controller,
          labels: labels,
          style: style,
        ),
      },
    );
  }
}

const _body = TextStyle(fontSize: 15, height: 21 / 15);
const _border = Color(0xFFC7C7CC);

class _ConsentForm extends StatelessWidget {
  const _ConsentForm({
    required this.controller,
    required this.labels,
    required this.style,
  });

  final ConsentGateController controller;
  final ConsentLabels labels;
  final AccentStyle style;

  @override
  Widget build(BuildContext context) {
    final busy = controller.busy;
    return SingleChildScrollView(
      padding: const EdgeInsets.all(20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Semantics(
            header: true,
            child: Text(
              labels.title,
              style: const TextStyle(fontSize: 22, fontWeight: FontWeight.w600),
            ),
          ),
          const SizedBox(height: 12),
          Text(labels.intro, style: _body),
          for (final d in controller.documents) ...[
            const SizedBox(height: 12),
            _card(d),
          ],
          const SizedBox(height: 20),
          AccentButton(
            label: busy ? labels.submitting : labels.submit,
            style: style,
            disabled: !controller.ready || busy,
            onPressed: controller.submit,
          ),
        ],
      ),
    );
  }

  /// Before reading, an outlined button; after, a text link. Both are at
  /// least 44 tall to tap.
  Widget _readButton(ConsentDocument d, bool isRead) => Semantics(
    button: true,
    child: GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: () => controller.open(d),
      child: Container(
        constraints: const BoxConstraints(minHeight: 44),
        padding: isRead ? null : const EdgeInsets.symmetric(horizontal: 14),
        decoration: isRead
            ? null
            : BoxDecoration(
                border: Border.all(color: style.fill, width: 1.5),
                borderRadius: BorderRadius.circular(8),
              ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Flexible(
              child: Text(
                isRead ? labels.reread : labels.read,
                style: TextStyle(
                  fontSize: 15,
                  fontWeight: FontWeight.w600,
                  color: style.fill,
                ),
              ),
            ),
          ],
        ),
      ),
    ),
  );

  Widget _card(ConsentDocument d) {
    final isRead = controller.read.contains(d.versionId);
    final isAgreed = controller.agreed.contains(d.versionId);
    return Container(
      key: ValueKey(d.versionId),
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        border: Border.all(color: _border, width: 0.5),
        borderRadius: BorderRadius.circular(10),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Flexible(child: Text(d.title, style: docTitleStyle)),
              if (!d.required) ...[
                const SizedBox(width: 8),
                Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 6,
                    vertical: 1,
                  ),
                  decoration: BoxDecoration(
                    border: Border.all(color: _border, width: 0.5),
                    borderRadius: BorderRadius.circular(4),
                  ),
                  child: Text(
                    labels.optional,
                    style: const TextStyle(
                      fontSize: 12,
                      color: Color(0xFF6E6E73),
                    ),
                  ),
                ),
              ],
            ],
          ),
          const SizedBox(height: 8),
          _readButton(d, isRead),
          const SizedBox(height: 8),
          Semantics(
            checked: isAgreed,
            enabled: isRead,
            child: GestureDetector(
              behavior: HitTestBehavior.opaque,
              onTap: isRead ? () => controller.toggle(d) : null,
              child: Opacity(
                opacity: isRead ? 1 : 0.5,
                child: Padding(
                  padding: const EdgeInsets.symmetric(vertical: 4),
                  child: Row(
                    children: [
                      Container(
                        width: 22,
                        height: 22,
                        alignment: Alignment.center,
                        decoration: BoxDecoration(
                          color: isAgreed ? style.fill : null,
                          border: Border.all(
                            color: isAgreed
                                ? style.fill
                                : const Color(0xFF8E8E93),
                            width: 1.5,
                          ),
                          borderRadius: BorderRadius.circular(5),
                        ),
                        child: isAgreed
                            ? Text(
                                '✓',
                                style: TextStyle(
                                  color: style.text,
                                  fontSize: 14,
                                  fontWeight: FontWeight.w700,
                                ),
                              )
                            : null,
                      ),
                      const SizedBox(width: 10),
                      Flexible(
                        child: Text(
                          isRead ? labels.agree : labels.readFirst,
                          style: _body,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }
}
