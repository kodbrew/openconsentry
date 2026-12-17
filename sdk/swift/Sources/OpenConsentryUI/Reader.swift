import OpenConsentry
import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

/// What the reader shows.
enum ReaderContent: Equatable {
    case loading(ConsentDocument?)
    case failed
    case loaded(ConsentDocument)
}

/// The gate's part of the reader: the progress bar and the Accept footer.
/// The progress and the end come from the gate's model, which starts every open at 0 and locked.
struct ReaderGateOptions {
    /// Accept stays disabled until the end of the text.
    var scrollRequired: Bool
    /// How far this open got (0 to 1).
    var progress: Double = 0
    /// This open reached the end of the text.
    var atEnd = false
    var onShown: () -> Void
    var onProgress: (Double) -> Void = { _ in }
    var onEnd: () -> Void
    var onAccept: () -> Void
}

/// The document reader: a header with the title, version line and Close, the text, and, from the gate,
/// a reading-progress bar and the Accept footer. From a paywall link it has only Close.
struct Reader: View {
    let content: ReaderContent
    let labels: ConsentLabels
    var gate: ReaderGateOptions?
    let onClose: () -> Void
    var onRetry: (() -> Void)?
    /// Test hook: the reading progress to start from (0 to 1).
    var initialProgress: Double = 0
    @Environment(\.ocResolved) private var theme
    @Environment(\.ocReaderModal) private var modal
    @ScaledMetric(relativeTo: .body) private var bodySize: CGFloat = 16

    private var doc: ConsentDocument? {
        switch content {
        case .loading(let d): return d
        case .loaded(let d): return d
        case .failed: return nil
        }
    }

    private var shownProgress: Double { max(gate?.progress ?? 0, initialProgress) }

    var body: some View {
        VStack(spacing: 0) {
            header
            Group {
                switch content {
                case .loading:
                    loading
                case .failed:
                    StateView(kind: .error, title: labels.documentErrorTitle, message: labels.errorMessage,
                              actionLabel: onRetry == nil ? nil : labels.retry, actionIcon: "arrow.clockwise",
                              action: onRetry)
                case .loaded(let d) where (d.bodyHtml ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty:
                    StateView(kind: .done, title: labels.documentEmptyTitle, message: labels.documentEmptyMessage)
                case .loaded(let d):
                    ReaderWebView(html: readerPage(d, theme: theme, textScale: bodySize / 16),
                                  onEnd: { gate?.onEnd() },
                                  onProgress: { gate?.onProgress($0) })
                        .onAppear { gate?.onShown() }
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            if let gate, case .loaded(let d) = content, !(d.bodyHtml ?? "").isEmpty {
                footer(gate)
            }
        }
        .background(theme.surface.ignoresSafeArea())
    }

    private var header: some View {
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                if let doc {
                    OCText(doc.title, .readerTitle, color: theme.text)
                        .lineLimit(1)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityAddTraits(.isHeader)
                    OCText(labels.readerLine(doc.version, language: doc.language), .label, color: theme.secondaryText)
                }
            }
            Spacer(minLength: 0)
            Button(action: onClose) {
                HStack(spacing: 8) {
                    OCIcon("xmark", size: 17, color: theme.text, weight: .medium)
                    OCText(labels.close, .button, color: theme.text)
                }
                .padding(.horizontal, 8)
                .frame(minWidth: 48, minHeight: 48)
                .contentShape(Rectangle())
            }
            .buttonStyle(PlainPressStyle())
            .keyboardShortcut(.cancelAction)
            .ocFocusRing(radius: theme.cornerRadius)
            .padding(.trailing, -8)
        }
        .padding(.horizontal, 20)
        .padding(.vertical, 8)
        .frame(minHeight: 64)
        .background(theme.surface)
        .overlay(alignment: .bottom) {
            ZStack(alignment: .leading) {
                Rectangle().fill(theme.divider.color).frame(height: 1)
                if gate != nil, case .loaded = content {
                    GeometryReader { g in
                        Rectangle().fill(theme.accentLine.color)
                            .frame(width: g.size.width * shownProgress, height: 3)
                    }
                    .frame(height: 3)
                    .offset(y: -1)
                    .accessibilityHidden(true)
                }
            }
        }
    }

    private var loading: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 10) {
                Spinner(color: theme.secondaryText)
                OCText(labels.loadingDocument, .hint, color: theme.secondaryText)
            }
            .padding(.bottom, 24)
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.updatesFrequently)
            ForEach(Array([0.92, 0.84, 0.88, 0.58, 0, 0.38, 0.9, 0.86, 0.67].enumerated()), id: \.offset) { _, w in
                if w == 0 {
                    Color.clear.frame(height: 22)
                } else {
                    GeometryReader { g in SkeletonBlock(width: g.size.width * w, height: 14) }
                        .frame(height: 14)
                        .padding(.bottom, 12)
                }
            }
            Spacer()
        }
        .padding(20)
    }

    private func footer(_ gate: ReaderGateOptions) -> some View {
        let canAccept = !gate.scrollRequired || gate.atEnd
        // Full width on phones; in the modal, label-sized on the right.
        return HStack(spacing: 0) {
            if modal { Spacer(minLength: 0) }
            PrimaryButton(label: canAccept ? labels.acceptAndClose : labels.scrollToEnd,
                          icon: canAccept ? "checkmark" : nil, disabled: !canAccept, fullWidth: !modal,
                          minWidth: modal ? 220 : 0, action: gate.onAccept)
        }
        .padding(.horizontal, modal ? 28 : 20)
        .padding(.vertical, modal ? 16 : 12)
        .background(theme.surface.ignoresSafeArea(edges: .bottom))
        .overlay(alignment: .top) { Rectangle().fill(theme.divider.color).frame(height: 1) }
    }
}

/// Lays the reader out full screen under 600 pt wide, else as a 760 pt modal on the scrim.
struct ReaderFrame<Content: View>: View {
    @ViewBuilder let content: Content
    @Environment(\.ocResolved) private var theme

    var body: some View {
        #if os(macOS)
        content.environment(\.ocReaderModal, true)
        #else
        GeometryReader { g in
            if isWide(g.size.width) {
                ZStack {
                    theme.scrim.color.opacity(theme.scrimAlpha).ignoresSafeArea()
                    content
                        .environment(\.ocReaderModal, true)
                        .frame(width: min(760, g.size.width - 48), height: max(320, g.size.height * 0.9))
                        .clipShape(RoundedRectangle(cornerRadius: theme.modalRadius))
                        .overlay(RoundedRectangle(cornerRadius: theme.modalRadius).strokeBorder(theme.divider.color, lineWidth: 1))
                        .background(
                            RoundedRectangle(cornerRadius: theme.modalRadius)
                                .fill(theme.surface)
                                .shadow(color: Color(red: 14 / 255, green: 18 / 255, blue: 34 / 255).opacity(0.45), radius: 30, y: 24)
                        )
                }
                .frame(width: g.size.width, height: g.size.height)
            } else {
                content
            }
        }
        #endif
    }
}

extension View {
    /// Presents the reader over everything: a full-screen cover on iOS (its frame draws the modal on wide
    /// screens), a sheet on macOS.
    @ViewBuilder
    func readerCover<Item: Identifiable, C: View>(item: Binding<Item?>, @ViewBuilder content: @escaping (Item) -> C) -> some View {
        #if os(iOS) || os(tvOS) || os(visionOS)
        fullScreenCover(item: item) { value in
            content(value).clearCoverBackground()
        }
        #else
        sheet(item: item) { value in
            content(value).frame(minWidth: 560, idealWidth: 760, minHeight: 560, idealHeight: 720)
        }
        #endif
    }

    @ViewBuilder
    fileprivate func clearCoverBackground() -> some View {
        #if os(iOS)
        if #available(iOS 16.4, *) {
            presentationBackground(.clear)
        } else {
            self
        }
        #else
        self
        #endif
    }
}

private struct ReaderModalKey: EnvironmentKey {
    static let defaultValue = false
}

extension EnvironmentValues {
    /// True when the reader is drawn as a modal (wide screens and macOS) rather than full screen.
    var ocReaderModal: Bool {
        get { self[ReaderModalKey.self] }
        set { self[ReaderModalKey.self] = newValue }
    }
}

/// Identifies the document the reader shows, for `fullScreenCover(item:)`.
struct ReaderItem: Identifiable, Equatable {
    let id: String
}
