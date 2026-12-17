import 'dart:async';

import 'package:flutter/material.dart';

import 'client.dart';
import 'labels.dart';
import 'models.dart';
import 'reader_screen.dart';
import 'theme.dart';
import 'ui.dart';

/// Opens one document in the gate's reader, read-only: the title, **Close**
/// and the text, with no accept button and no progress bar. The reader
/// appears at once with a loading state and fetches the document with
/// [ConsentClient.getDocument] ([version] and [language] as there); when the
/// fetch fails it shows the error with **Try again**.
///
/// Once the text is on screen, [key] is added to the client's
/// [ConsentClient.openedDocuments], which [ConsentClient.recordClickwrap]
/// sends as `opened_documents`.
///
/// The returned future completes when the reader is closed, or with the
/// error of the first fetch when that fails (the reader stays open with Try
/// again). It needs a `Navigator` above [context]. The look follows [theme]
/// and the app `Theme`'s [OpenConsentryTheme] extension, then the
/// workspace's appearance, like the gate's; full screen on phones, a 760
/// wide modal on wider screens.
Future<void> openDocument(
  BuildContext context,
  ConsentClient client,
  String key, {
  int? version,
  String? language,
  ConsentLabels labels = ConsentLabels.en,
  OpenConsentryTheme? theme,
  @Deprecated('Use theme: OpenConsentryTheme.accent(color) instead.')
  Color? accentColor,
}) {
  final done = Completer<void>();
  final code = codeTheme(context, theme, accentColor);
  Navigator.of(context)
      .push(
        readerRoute(
          (context) => _DocumentReader(
            client: client,
            documentKey: key,
            version: version,
            language: language,
            labels: labels,
            code: code,
            onFirstError: (e, s) {
              if (!done.isCompleted) done.completeError(e, s);
            },
          ),
        ),
      )
      .whenComplete(() {
        if (!done.isCompleted) done.complete();
      });
  return done.future;
}

class _DocumentReader extends StatefulWidget {
  const _DocumentReader({
    required this.client,
    required this.documentKey,
    required this.version,
    required this.language,
    required this.labels,
    required this.code,
    required this.onFirstError,
  });

  final ConsentClient client;
  final String documentKey;
  final int? version;
  final String? language;
  final ConsentLabels labels;
  final OpenConsentryTheme? code;
  final void Function(Object error, StackTrace stack) onFirstError;

  @override
  State<_DocumentReader> createState() => _DocumentReaderState();
}

class _DocumentReaderState extends State<_DocumentReader> {
  ReaderContent _content = const ReaderContent.loading();
  int _generation = 0;

  @override
  void initState() {
    super.initState();
    _fetch();
  }

  Future<void> _fetch() async {
    final mine = ++_generation;
    if (_content is! ReaderLoading) {
      setState(() => _content = const ReaderContent.loading());
    }
    try {
      final doc = await widget.client.getDocument(
        widget.documentKey,
        version: widget.version,
        language: widget.language,
      );
      if (!mounted || mine != _generation) return;
      setState(() => _content = ReaderContent.loaded(doc));
    } catch (e, s) {
      if (!mounted || mine != _generation) return;
      setState(() => _content = const ReaderContent.failed());
      widget.onFirstError(e, s);
    }
  }

  @override
  Widget build(BuildContext context) {
    final content = _content;
    final WorkspaceTheme? server = content is ReaderLoaded
        ? content.doc.theme
        : null;
    return OcScope(
      theme: resolveTheme(
        widget.code,
        server,
        Theme.of(context).brightness,
        warn: false,
      ),
      child: ReaderFrame(
        child: ReaderScreen(
          key: ValueKey(content is ReaderLoaded ? content.doc.versionId : ''),
          content: content,
          labels: widget.labels,
          onClose: () => Navigator.of(context).maybePop(),
          onRetry: _fetch,
          onShown: () => widget.client.markDocumentOpened(widget.documentKey),
        ),
      ),
    );
  }
}
