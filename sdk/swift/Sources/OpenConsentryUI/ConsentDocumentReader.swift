import OpenConsentry
import SwiftUI

/// Opens one document of the workspace in the gate's reader, read-only: the
/// title, the text and Close. Attach it to a view with
/// ``SwiftUI/View/documentReaderSheet(_:labels:)``, then call
/// ``openDocument(_:version:language:)``. The reader appears at once with a
/// loading state; when the fetch fails it shows the error and Try again.
///
/// Once the text is on screen, the document's key is added to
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
    enum Phase: Equatable {
        case closed
        case loading
        case failed
        case shown
    }

    /// The client the documents are read with.
    public var client: ConsentClient
    /// The document on screen, or nil while the reader is closed, loading or failed.
    @Published public private(set) var document: ConsentDocument?
    @Published private(set) var phase: Phase = .closed

    private var openedKey: String?
    private var request: (key: String, version: Int?, language: String?)?
    private var generation = 0

    public init(client: ConsentClient) {
        self.client = client
    }

    /// Shows the reader and fetches the document
    /// (``OpenConsentry/ConsentClient/getDocument(_:version:language:)``). When the fetch fails, the
    /// reader shows the error with Try again, and the error is thrown. A later call, or ``close()``,
    /// drops the answer of an earlier one.
    ///
    /// - Parameters:
    ///   - key: The document's key, for example `"terms"`.
    ///   - version: A version number in effect (default: the current one).
    ///   - language: Language of the text (default: the workspace's).
    public func openDocument(_ key: String, version: Int? = nil, language: String? = nil) async throws {
        generation += 1
        let mine = generation
        request = (key, version, language)
        openedKey = nil
        document = nil
        phase = .loading
        do {
            let doc = try await client.getDocument(key, version: version, language: language)
            guard mine == generation, !Task.isCancelled else { return }
            openedKey = key
            document = doc
            phase = .shown
        } catch {
            guard mine == generation, !Task.isCancelled else { throw error }
            phase = .failed
            throw error
        }
    }

    /// Closes the reader.
    public func close() {
        generation += 1
        openedKey = nil
        request = nil
        document = nil
        phase = .closed
    }

    /// Try again after a failed fetch.
    func retry() {
        guard let r = request else { return }
        Task { try? await openDocument(r.key, version: r.version, language: r.language) }
    }

    /// The sheet calls this once the text of `doc` is on screen.
    func didPresent(_ doc: ConsentDocument) {
        guard let key = openedKey, doc == document else { return }
        client.markDocumentOpened(key)
    }
}

extension View {
    /// Presents the document a ``ConsentDocumentReader`` opens, with the gate's reader and look: full
    /// screen on phones, a 760 pt modal on wider screens.
    ///
    /// - Parameters:
    ///   - reader: The reader whose ``ConsentDocumentReader/openDocument(_:version:language:)`` you call.
    ///   - labels: ``ConsentLabels/en`` (default), ``ConsentLabels/tr``, or your own.
    public func documentReaderSheet(_ reader: ConsentDocumentReader, labels: ConsentLabels = .en) -> some View {
        modifier(DocumentReaderSheet(reader: reader, labels: labels, accentColor: nil))
    }

    /// The same, with `accentColor`: use ``SwiftUI/View/openConsentryTheme(_:)`` instead.
    @available(*, deprecated, message: "Use .openConsentryTheme(OpenConsentryTheme(accent:)) instead.")
    public func documentReaderSheet(_ reader: ConsentDocumentReader, labels: ConsentLabels = .en,
                                    accentColor: Color?) -> some View {
        modifier(DocumentReaderSheet(reader: reader, labels: labels, accentColor: accentColor))
    }
}

private struct DocumentReaderSheet: ViewModifier {
    @ObservedObject var reader: ConsentDocumentReader
    let labels: ConsentLabels
    let accentColor: Color?
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.openConsentryTheme) private var codeTheme

    private var theme: ResolvedTheme {
        var code = codeTheme
        if let accentColor {
            code.light.accent = accentColor
            code.dark.accent = accentColor
        }
        return ResolvedTheme.resolve(code: code, server: reader.document?.theme, dark: colorScheme == .dark)
    }

    func body(content: Content) -> some View {
        content.readerCover(item: Binding(
            get: { reader.phase == .closed ? nil : ReaderItem(id: "reader") },
            set: { if $0 == nil { reader.close() } }
        )) { _ in
            ReaderFrame {
                Reader(content: readerContent, labels: labels, onClose: { reader.close() }, onRetry: { reader.retry() })
                    .onChange(of: reader.document) { doc in
                        if let doc { reader.didPresent(doc) }
                    }
                    .onAppear {
                        if let doc = reader.document { reader.didPresent(doc) }
                    }
            }
            .environment(\.ocResolved, theme)
        }
    }

    private var readerContent: ReaderContent {
        switch reader.phase {
        case .shown: return reader.document.map { .loaded($0) } ?? .loading(nil)
        case .failed: return .failed
        case .loading, .closed: return .loading(nil)
        }
    }
}
