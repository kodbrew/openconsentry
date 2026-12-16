import 'package:flutter/material.dart';

import 'client.dart';
import 'labels.dart';
import 'reader_screen.dart';

/// Opens one document in the gate's reader, read-only: the title, **Close**
/// and the text, with no accept button. It fetches the document with
/// [ConsentClient.getDocument] first ([version] and [language] as there).
///
/// Once the reader is on screen, [key] is added to the client's
/// [ConsentClient.openedDocuments], which [ConsentClient.recordClickwrap]
/// sends as `opened_documents`. The close button is [ConsentLabels.close].
///
/// The returned future completes when the reader is closed. When the fetch
/// fails it completes with that error and no reader is shown. It needs a
/// `Navigator` above [context]; the colours follow the app's `Theme`
/// brightness and [accentColor], like the gate's.
Future<void> openDocument(
  BuildContext context,
  ConsentClient client,
  String key, {
  int? version,
  String? language,
  ConsentLabels labels = ConsentLabels.en,
  Color? accentColor,
}) async {
  final doc = await client.getDocument(
    key,
    version: version,
    language: language,
  );
  if (!context.mounted) return;
  await Navigator.of(context).push(
    MaterialPageRoute<void>(
      fullscreenDialog: true,
      builder: (context) => ReaderScreen(
        doc: doc,
        closeLabel: labels.close,
        accent: accentColor,
        onClose: () => Navigator.of(context).pop(),
        onShown: () => client.markDocumentOpened(key),
      ),
    ),
  );
}
