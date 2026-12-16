import OpenConsentry
import SwiftUI

/// Opens one document of the workspace in the gate's reader, read-only: the
/// title, the text and Close. Attach it to a view with
/// ``SwiftUI/View/documentReaderSheet(_:labels:accentColor:)``, then call
/// ``openDocument(_:version:language:)``.
///
/// Once the reader is on screen, the document's key is added to
/// ``OpenConsentry/ConsentClient/openedDocuments``, which
/// ``OpenConsentry/ConsentClient/recordClickwrap(gate:actionLabel:surface:language:idempotencyKey:metadata:)``
/// sends as `opened_documents`.
///
/// ```swift
/// @StateObject private var reader = ConsentDocumentReader(client: client)
///
/// Button("Terms") { Task { try? await reader.openDocument("terms") } }
///     .documentReaderSheet(reader)
/// ```
@MainActor
public final class ConsentDocumentReader: ObservableObject {
    /// The client the documents are read with.
    public var client: ConsentClient
    /// The document on screen, or nil while the reader is closed.
    @Published public private(set) var document: ConsentDocument?

    private var openedKey: String?
    private var generation = 0

    public init(client: ConsentClient) {
        self.client = client
    }

    /// Fetches the document (``OpenConsentry/ConsentClient/getDocument(_:version:language:)``) and
    /// shows it. When the fetch fails, nothing is shown and the error is thrown. A later call, or
    /// ``close()``, drops the answer of an earlier one.
    ///
    /// - Parameters:
    ///   - key: The document's key, for example `"terms"`.
    ///   - version: A version number in effect (default: the current one).
    ///   - language: Language of the text (default: the workspace's).
    public func openDocument(_ key: String, version: Int? = nil, language: String? = nil) async throws {
        generation += 1
        let mine = generation
        let doc = try await client.getDocument(key, version: version, language: language)
        guard mine == generation, !Task.isCancelled else { return }
        openedKey = key
        document = doc
    }

    /// Closes the reader.
    public func close() {
        generation += 1
        openedKey = nil
        document = nil
    }

    /// The sheet calls this once the reader for `doc` is on screen.
    func didPresent(_ doc: ConsentDocument) {
        guard let key = openedKey, doc == document else { return }
        client.markDocumentOpened(key)
    }
}

extension View {
    /// Presents the document a ``ConsentDocumentReader`` opens in a sheet, with the
    /// gate's reader and look.
    ///
    /// - Parameters:
    ///   - reader: The reader whose ``ConsentDocumentReader/openDocument(_:version:language:)`` you call.
    ///   - labels: ``ConsentLabels/en`` (default), ``ConsentLabels/tr``, or your own; the reader uses `close`.
    ///   - accentColor: As on ``ConsentGate``: default #1f4fd1 in light mode and #7d9fff in dark mode.
    public func documentReaderSheet(_ reader: ConsentDocumentReader, labels: ConsentLabels = .en,
                                    accentColor: Color? = nil) -> some View {
        modifier(DocumentReaderSheet(reader: reader, labels: labels, accentColor: accentColor))
    }
}

private struct DocumentReaderSheet: ViewModifier {
    @ObservedObject var reader: ConsentDocumentReader
    let labels: ConsentLabels
    let accentColor: Color?
    @Environment(\.colorScheme) private var colorScheme

    func body(content: Content) -> some View {
        content.sheet(isPresented: Binding(get: { reader.document != nil }, set: { if !$0 { reader.close() } })) {
            if let doc = reader.document {
                Reader(doc: doc, closeLabel: labels.close,
                       style: AccentStyle.resolve(custom: accentColor, dark: colorScheme == .dark),
                       onClose: { reader.close() })
                    .id(doc.versionId)
                    .onAppear { reader.didPresent(doc) }
            }
        }
    }
}
