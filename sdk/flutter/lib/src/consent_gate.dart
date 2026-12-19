import 'package:flutter/material.dart';

import 'client.dart';
import 'controller.dart';
import 'labels.dart';
import 'models.dart';
import 'reader_screen.dart';
import 'theme.dart';
import 'ui.dart';

/// Shows the gate's pending documents and shows [child] only after the server
/// answers allow.
///
/// Each document has a card with a **Read** button that opens the reader. Its
/// box unlocks once the text was opened, or, when reading to the end is
/// required ([requireScrollToEnd] or the gate's setting), once the reader
/// reached the end. Optional documents are boxes that never block; an
/// unticked one is recorded as declined. Errors keep the gate closed.
///
/// The look follows [OpenConsentryTheme]: [theme], else the app `Theme`'s
/// extension, else the workspace's appearance from the server, else the
/// OpenConsentry defaults, per token. Light or dark follows the app `Theme`'s
/// brightness.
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
    this.requireScrollToEnd,
    this.metadata,
    this.theme,
    required this.child,
  });

  /// The client, with a client token from your backend. Create it once,
  /// outside `build` (a field of your `State`, your service locator or
  /// provider): a new client starts a new check, so
  /// `ConsentGate(client: ConsentClient(...))` in `build` checks again on
  /// every rebuild.
  final ConsentClient client;

  /// Gate key, for example `signup`.
  final String gate;

  /// Language of the texts (default: the workspace's).
  final String? language;

  /// [ConsentLabels.en] (default), [ConsentLabels.tr], or your own.
  final ConsentLabels labels;

  /// Shown while checking (default: the gate's title with skeleton cards).
  final Widget? loading;

  /// Called once the gate allows, with the receipt when decisions were just
  /// recorded.
  final void Function(GateResult res, Receipt? receipt)? onAllow;

  /// Called when the check or the recording fails. The gate stays closed.
  final void Function(Object error)? onError;

  /// Also offer optional documents when the gate already allows. They never
  /// block.
  final bool offerOptional;

  /// Whether a box unlocks only after its text was scrolled to the end in
  /// the reader. Null (default) follows the gate's `require_scroll_to_end`
  /// setting in the panel; true or false decides for this screen.
  final bool? requireScrollToEnd;

  /// Stored with the decisions, for example `{'screen': 'signup'}`.
  final Map<String, Object?>? metadata;

  /// Colours, corner radius and font. Merged per token over the app
  /// `Theme`'s [OpenConsentryTheme] extension; unset tokens come from the
  /// workspace's appearance, then from the defaults.
  final OpenConsentryTheme? theme;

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
      requireScrollToEnd: widget.requireScrollToEnd,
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
      ..requireScrollToEnd = widget.requireScrollToEnd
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
    // The reader belongs to this gate and goes with it; the navigator may
    // not change while the tree is being torn down, so after this frame.
    final reader = _reader;
    _reader = null;
    if (reader != null) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (reader.isActive) reader.navigator?.removeRoute(reader);
      });
    }
    super.dispose();
  }

  (OpenConsentryTheme?, WorkspaceTheme?, Brightness)? _themeFor;
  ResolvedTheme? _theme;

  /// The resolved theme, again only when its inputs change: an unchanged
  /// theme keeps OcScope from rebuilding its dependents, and debug builds
  /// warn once per theme rather than on every build.
  ResolvedTheme _resolve(
    OpenConsentryTheme? code,
    WorkspaceTheme? server,
    Brightness brightness,
  ) {
    final inputs = (code, server, brightness);
    final cached = _theme;
    if (cached != null && inputs == _themeFor) return cached;
    _themeFor = inputs;
    return _theme = resolveTheme(code, server, brightness);
  }

  /// Opens the reader route for the open document, and closes it when the
  /// document is closed.
  void _syncReader() {
    final doc = _controller.openDocument;
    final open = _reader;
    if (doc != null && open == null) {
      final code = codeTheme(context, widget.theme);
      final route = readerRoute(
        (context) => ListenableBuilder(
          listenable: _controller,
          builder: (context, _) => OcScope(
            theme: resolveTheme(
              code,
              _controller.serverTheme,
              Theme.of(context).brightness,
              warn: false,
            ),
            child: ReaderFrame(
              child: ReaderScreen(
                content: ReaderContent.loaded(doc),
                labels: widget.labels,
                onClose: _controller.close,
                gate: ReaderGateOptions(
                  scrollRequired: _controller.scrollRequired,
                  progress: _controller.readerProgress,
                  atEnd: _controller.readerAtEnd,
                  onProgress: (p) => _controller.readerProgressed(doc, p),
                  onEnd: () => _controller.reachedEnd(doc),
                  onAccept: () => _controller.acceptInReader(doc),
                ),
                onShown: () => _controller.didOpen(doc),
              ),
            ),
          ),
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
    final code = codeTheme(context, widget.theme);
    final brightness = Theme.of(context).brightness;
    return ListenableBuilder(
      listenable: _controller,
      builder: (context, _) {
        final state = _controller.state;
        if (state is GateAllowed) return widget.child;
        final custom = widget.loading;
        if (state is GateLoading && custom != null) return custom;
        return OcScope(
          theme: _resolve(code, _controller.serverTheme, brightness),
          child: switch (state) {
            GateFailed() => GatePage(
              labels: labels,
              header: false,
              main: StateView(
                kind: StateKind.error,
                title: labels.errorTitle,
                message: labels.errorMessage,
                actionLabel: labels.retry,
                actionIcon: OcGlyph.reload,
                onAction: _controller.check,
              ),
            ),
            GateConsent() => ConsentForm(
              controller: _controller,
              labels: labels,
            ),
            _ => GateLoadingView(labels: labels),
          },
        );
      },
    );
  }
}

/// The gate's default loading view: the real title and intro, two skeleton
/// cards after 150 ms, and the progress line with a spinner.
class GateLoadingView extends StatelessWidget {
  const GateLoadingView({
    super.key,
    required this.labels,
    this.skeletonDelay = const Duration(milliseconds: 150),
  });

  final ConsentLabels labels;
  final Duration skeletonDelay;

  @override
  Widget build(BuildContext context) => Semantics(
    label: labels.loading,
    liveRegion: true,
    child: GatePage(
      labels: labels,
      header: true,
      footer: (wide) => GateFooter(
        wide: wide,
        status: StatusLine(icon: StatusIcon.spinner, text: labels.loading),
        button: PrimaryButton(
          label: labels.submit,
          disabled: true,
          fullWidth: !wide,
          minWidth: wide ? 180 : 0,
          onTap: () {},
        ),
      ),
      main: ExcludeSemantics(
        child: Delayed(
          delay: skeletonDelay,
          child: const Column(
            children: [
              _SkeletonCard(titleWidth: 0.62),
              SizedBox(height: 12),
              _SkeletonCard(titleWidth: 0.48),
            ],
          ),
        ),
      ),
    ),
  );
}

class _SkeletonCard extends StatelessWidget {
  const _SkeletonCard({required this.titleWidth});

  final double titleWidth;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: t.surface,
        borderRadius: BorderRadius.circular(t.cornerRadius),
        border: Border.all(color: t.divider),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SkeletonBlock(widthFactor: titleWidth, height: 18),
          const SizedBox(height: 10),
          const SizedBox(
            width: 82,
            child: SkeletonBlock(widthFactor: 1, height: 12),
          ),
          const SizedBox(height: 16),
          SkeletonBlock(widthFactor: 1, height: 48, radius: t.cornerRadius),
          const SizedBox(height: 16),
          const SkeletonBlock(widthFactor: 0.7, height: 20),
        ],
      ),
    );
  }
}

/// The page of the gate: full screen on phones; on wider screens a 560 wide
/// modal on the scrim. With [header], the title and intro scroll with
/// [main] above the pinned [footer].
class GatePage extends StatelessWidget {
  const GatePage({
    super.key,
    required this.labels,
    required this.header,
    required this.main,
    this.footer,
  });

  final ConsentLabels labels;
  final bool header;
  final Widget main;
  final Widget Function(bool wide)? footer;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    return Material(
      color: t.background,
      child: LayoutBuilder(
        builder: (context, c) {
          final wide = isWide(c.maxWidth);
          final panel = _panel(context, wide);
          if (!wide) return panel;
          return ModalPanel(
            width: 560,
            color: t.background,
            fixedHeight: !header,
            label: labels.title,
            child: panel,
          );
        },
      ),
    );
  }

  Widget _panel(BuildContext context, bool wide) {
    final t = OcScope.of(context);
    final pad = wide ? 28.0 : 20.0;
    if (!header) return SafeArea(child: main);
    final footer = this.footer;
    return Column(
      mainAxisSize: wide ? MainAxisSize.min : MainAxisSize.max,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Flexible(
          fit: wide ? FlexFit.loose : FlexFit.tight,
          child: SafeArea(
            bottom: footer == null,
            child: SingleChildScrollView(
              padding: EdgeInsets.fromLTRB(pad, wide ? 28 : 24, pad, 20),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Semantics(
                    header: true,
                    child: OcText(
                      labels.title,
                      TextRole.gateTitle,
                      color: t.text,
                    ),
                  ),
                  const SizedBox(height: 6),
                  OcText(labels.intro, TextRole.intro, color: t.secondaryText),
                  const SizedBox(height: 20),
                  main,
                ],
              ),
            ),
          ),
        ),
        if (footer != null)
          FooterBar(
            padding: EdgeInsets.symmetric(
              horizontal: pad,
              vertical: wide ? 16 : 12,
            ),
            child: footer(wide),
          ),
      ],
    );
  }
}

/// The footer's progress line and Continue: stacked on phones, side by side
/// on wider screens.
class GateFooter extends StatelessWidget {
  const GateFooter({
    super.key,
    required this.wide,
    required this.status,
    required this.button,
  });

  final bool wide;
  final Widget? status;
  final Widget button;

  @override
  Widget build(BuildContext context) {
    final status = this.status;
    if (wide) {
      return Row(
        children: [
          Expanded(child: status ?? const SizedBox.shrink()),
          const SizedBox(width: 16),
          button,
        ],
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      mainAxisSize: MainAxisSize.min,
      children: [
        if (status != null) ...[status, const SizedBox(height: 10)],
        button,
      ],
    );
  }
}

enum StatusIcon { pending, done, spinner }

/// The progress line: a status icon and a short text in secondaryText.
class StatusLine extends StatelessWidget {
  const StatusLine({super.key, required this.icon, required this.text});

  final StatusIcon icon;
  final String text;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    return Semantics(
      liveRegion: true,
      child: MergeSemantics(
        child: Row(
          children: [
            switch (icon) {
              StatusIcon.spinner => Spinner(color: t.secondaryText),
              StatusIcon.pending => OcIcon(
                OcGlyph.dashedCircle,
                size: 16,
                color: t.secondaryText,
              ),
              StatusIcon.done => OcIcon(
                OcGlyph.checkCircle,
                size: 16,
                color: t.secondaryText,
              ),
            },
            const SizedBox(width: 10),
            Flexible(
              child: OcText(text, TextRole.hint, color: t.secondaryText),
            ),
          ],
        ),
      ),
    );
  }
}

/// The consent form: the cards, the progress line and Continue.
class ConsentForm extends StatelessWidget {
  const ConsentForm({
    super.key,
    required this.controller,
    required this.labels,
  });

  final ConsentGateController controller;
  final ConsentLabels labels;

  @override
  Widget build(BuildContext context) {
    final docs = controller.documents;
    if (docs.isEmpty) {
      return GatePage(
        labels: labels,
        header: false,
        main: StateView(
          kind: StateKind.empty,
          title: labels.emptyTitle,
          message: labels.emptyMessage,
          actionLabel: labels.submit,
          onAction: controller.finishEmpty,
        ),
      );
    }
    return GatePage(
      labels: labels,
      header: true,
      footer: _footer,
      main: AbsorbPointer(
        absorbing: controller.busy,
        child: Column(
          children: [
            for (final (i, d) in docs.indexed) ...[
              if (i > 0) const SizedBox(height: 12),
              DocumentCard(
                key: ValueKey(d.versionId),
                doc: d,
                labels: labels,
                unlocked: controller.isUnlocked(d),
                agreed: controller.agreed.contains(d.versionId),
                onRead: () => controller.open(d),
                onToggle: () => controller.toggle(d),
              ),
            ],
          ],
        ),
      ),
    );
  }

  Widget _footer(bool wide) {
    final p = controller.requiredProgress;
    final saveError = controller.saveError;
    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (saveError) ...[
          SaveErrorBanner(text: labels.saveError),
          const SizedBox(height: 10),
        ],
        GateFooter(
          wide: wide,
          status: !saveError && p.required > 0
              ? StatusLine(
                  icon: p.accepted >= p.required
                      ? StatusIcon.done
                      : StatusIcon.pending,
                  text: labels.progressLine(p.accepted, p.required),
                )
              : null,
          button: PrimaryButton(
            label: controller.busy ? labels.submitting : labels.submit,
            disabled: !controller.ready,
            busy: controller.busy,
            fullWidth: !wide,
            minWidth: wide ? 180 : 0,
            onTap: controller.submit,
          ),
        ),
      ],
    );
  }
}

/// "Your answers were not saved. Try again." above Continue, announced as an
/// alert.
class SaveErrorBanner extends StatelessWidget {
  const SaveErrorBanner({super.key, required this.text});

  final String text;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    return Semantics(
      liveRegion: true,
      container: true,
      child: MergeSemantics(
        child: Container(
          padding: const EdgeInsets.all(12),
          decoration: BoxDecoration(
            color: t.errorSurface,
            borderRadius: BorderRadius.circular(t.cornerRadius),
            border: Border.all(color: t.error),
          ),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              OcIcon(OcGlyph.alert, size: 18, color: t.error),
              const SizedBox(width: 10),
              Expanded(child: OcText(text, TextRole.hint, color: t.error)),
            ],
          ),
        ),
      ),
    );
  }
}

/// One document: title, version line, Optional badge, Read (or Read again
/// with the "✓ Read" mark) and the checkbox row.
class DocumentCard extends StatelessWidget {
  const DocumentCard({
    super.key,
    required this.doc,
    required this.labels,
    required this.unlocked,
    required this.agreed,
    required this.onRead,
    required this.onToggle,
  });

  final ConsentDocument doc;
  final ConsentLabels labels;
  final bool unlocked;
  final bool agreed;
  final VoidCallback onRead;
  final VoidCallback onToggle;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    return Semantics(
      container: true,
      explicitChildNodes: true,
      child: Container(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 8),
        decoration: BoxDecoration(
          color: t.surface,
          borderRadius: BorderRadius.circular(t.cornerRadius),
          border: Border.all(color: t.divider),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            _CardHeader(doc: doc, labels: labels),
            if (unlocked)
              _ReadAgain(labels: labels, onRead: onRead)
            else
              Padding(
                padding: const EdgeInsets.only(top: 12, bottom: 8),
                child: ReadButton(label: labels.read, onTap: onRead),
              ),
            Padding(
              padding: const EdgeInsets.only(top: 4),
              child: Container(height: 1, color: t.divider),
            ),
            _AgreeBox(
              labels: labels,
              unlocked: unlocked,
              agreed: agreed,
              onToggle: onToggle,
            ),
            if (!unlocked) _ReadFirstHint(text: labels.readFirst),
          ],
        ),
      ),
    );
  }
}

/// The card's title, version line and, for an optional document, its badge.
class _CardHeader extends StatelessWidget {
  const _CardHeader({required this.doc, required this.labels});

  final ConsentDocument doc;
  final ConsentLabels labels;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Semantics(
                header: true,
                child: OcText(doc.title, TextRole.docTitle, color: t.text),
              ),
              const SizedBox(height: 2),
              OcText(
                labels.versionLine(doc.version, doc.acceptedVersion),
                TextRole.label,
                color: t.secondaryText,
              ),
            ],
          ),
        ),
        if (!doc.required) ...[
          const SizedBox(width: 12),
          Semantics(
            label: labels.optional,
            excludeSemantics: true,
            child: Container(
              constraints: const BoxConstraints(minHeight: 22),
              padding: const EdgeInsets.symmetric(horizontal: 7),
              alignment: Alignment.center,
              decoration: BoxDecoration(
                color: t.subtleFill,
                borderRadius: BorderRadius.circular(t.smallRadius),
                border: Border.all(color: t.divider),
              ),
              child: OcText(
                labels.upper(labels.optional),
                TextRole.label,
                color: t.secondaryText,
              ),
            ),
          ),
        ],
      ],
    );
  }
}

/// Once the box is unlocked: the Read again link at its own width, and the
/// "✓ Read" mark on the card's right edge.
class _ReadAgain extends StatelessWidget {
  const _ReadAgain({required this.labels, required this.onRead});

  final ConsentLabels labels;
  final VoidCallback onRead;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    return Padding(
      padding: const EdgeInsets.only(top: 4),
      child: Row(
        children: [
          Pressable(
            onTap: onRead,
            radius: 4,
            builder: (context, pressed) => Opacity(
              opacity: pressed ? 0.7 : 1,
              child: ConstrainedBox(
                constraints: const BoxConstraints(minHeight: 48),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    OcIcon(OcGlyph.doc, size: 17, color: t.accentText),
                    const SizedBox(width: 8),
                    OcText(
                      labels.reread,
                      TextRole.link,
                      color: t.accentText,
                      underline: true,
                    ),
                  ],
                ),
              ),
            ),
          ),
          const SizedBox(width: 12),
          const Spacer(),
          MergeSemantics(
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                OcIcon(
                  OcGlyph.check,
                  size: 18,
                  stroke: 2,
                  color: t.secondaryText,
                ),
                const SizedBox(width: 6),
                OcText(labels.readDone, TextRole.hint, color: t.secondaryText),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

/// The card's checkbox row; locked until the document was read.
class _AgreeBox extends StatelessWidget {
  const _AgreeBox({
    required this.labels,
    required this.unlocked,
    required this.agreed,
    required this.onToggle,
  });

  final ConsentLabels labels;
  final bool unlocked;
  final bool agreed;
  final VoidCallback onToggle;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    return Pressable(
      onTap: unlocked ? onToggle : null,
      radius: t.smallRadius,
      gap: 3,
      checked: agreed,
      label: labels.agree,
      hint: unlocked ? null : labels.readFirst,
      builder: (context, pressed) => Opacity(
        opacity: pressed ? 0.7 : 1,
        child: ConstrainedBox(
          constraints: const BoxConstraints(minHeight: 48),
          child: Padding(
            padding: const EdgeInsets.symmetric(vertical: 4),
            child: Row(
              children: [
                CheckBox(checked: agreed, locked: !unlocked),
                const SizedBox(width: 12),
                Expanded(
                  child: OcText(
                    labels.agree,
                    TextRole.checkbox,
                    color: unlocked ? t.text : t.secondaryText,
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// The hint under a locked box (screen readers get it as the box's hint).
class _ReadFirstHint extends StatelessWidget {
  const _ReadFirstHint({required this.text});

  final String text;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    return ExcludeSemantics(
      child: Padding(
        padding: const EdgeInsets.only(left: 36, bottom: 8),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Padding(
              padding: const EdgeInsets.only(top: 2),
              child: OcIcon(OcGlyph.info, size: 16, color: t.secondaryText),
            ),
            const SizedBox(width: 8),
            Expanded(
              child: OcText(text, TextRole.hint, color: t.secondaryText),
            ),
          ],
        ),
      ),
    );
  }
}

/// The card's Read button: outlined, a document icon, the label and a
/// chevron. Pressed: subtleFill.
class ReadButton extends StatelessWidget {
  const ReadButton({super.key, required this.label, required this.onTap});

  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final t = OcScope.of(context);
    return Pressable(
      onTap: onTap,
      radius: t.cornerRadius,
      builder: (context, pressed) => Container(
        constraints: const BoxConstraints(minHeight: 48),
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 10),
        decoration: BoxDecoration(
          color: pressed ? t.subtleFill : t.surface,
          borderRadius: BorderRadius.circular(t.cornerRadius),
          border: Border.all(color: t.border),
        ),
        child: Row(
          children: [
            OcIcon(OcGlyph.doc, size: 18, color: t.text),
            const SizedBox(width: 12),
            Expanded(child: OcText(label, TextRole.button, color: t.text)),
            const SizedBox(width: 8),
            OcIcon(OcGlyph.chevron, size: 18, color: t.secondaryText),
          ],
        ),
      ),
    );
  }
}
