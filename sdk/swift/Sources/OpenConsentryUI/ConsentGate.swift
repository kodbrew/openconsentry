import OpenConsentry
import SwiftUI

/// Shows the gate's pending documents and shows its content only after the
/// server answers allow. Each document has a Read button that opens the
/// reader; its box unlocks once the text was opened, or read to the end when
/// that is required. Optional documents are unticked boxes that never block;
/// an unticked one is recorded as declined. Errors keep the gate closed.
///
/// The look comes from ``OpenConsentryTheme`` (``SwiftUI/View/openConsentryTheme(_:)``), then the
/// workspace's appearance from the panel, then the OpenConsentry defaults; light or dark follows the
/// view's colour scheme.
public struct ConsentGate<Content: View, Loading: View>: View {
    private let client: ConsentClient
    private let gate: String
    private let language: String?
    private let labels: ConsentLabels
    private let offerOptional: Bool
    private let requireScrollToEnd: Bool?
    private let metadata: [String: JSONValue]?
    private let accentColor: Color?
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.openConsentryTheme) private var codeTheme
    private let onAllow: ((GateResult, Receipt?) -> Void)?
    private let onError: ((Error) -> Void)?
    private let loading: Loading
    private let content: Content

    @StateObject private var model: ConsentGateModel

    /// - Parameters:
    ///   - client: The client, with a client token from your backend.
    ///   - gate: Gate key, for example `"signup"`.
    ///   - language: Language of the texts (default: the workspace's).
    ///   - labels: ``ConsentLabels/en`` (default), ``ConsentLabels/tr``, or your own.
    ///   - offerOptional: Also offer optional documents when the gate already allows. They never block.
    ///   - requireScrollToEnd: True: a box unlocks only once its text was scrolled to the end. False: once it
    ///     was opened. Nil (default): the gate's setting in the panel.
    ///   - metadata: Stored with the decisions, for example `["screen": "signup"]`.
    ///   - onAllow: Called once the gate allows, with the receipt when decisions were just recorded.
    ///   - onError: Called when the check or the recording fails. The gate stays closed.
    ///   - loading: Shown while checking.
    ///   - content: Shown only after the server answers allow.
    public init(
        client: ConsentClient,
        gate: String,
        language: String? = nil,
        labels: ConsentLabels = .en,
        offerOptional: Bool = false,
        requireScrollToEnd: Bool? = nil,
        metadata: [String: JSONValue]? = nil,
        onAllow: ((GateResult, Receipt?) -> Void)? = nil,
        onError: ((Error) -> Void)? = nil,
        @ViewBuilder loading: () -> Loading,
        @ViewBuilder content: () -> Content
    ) {
        self.init(client: client, gate: gate, language: language, labels: labels, offerOptional: offerOptional,
                  requireScrollToEnd: requireScrollToEnd, metadata: metadata, accent: nil, onAllow: onAllow,
                  onError: onError, loading: loading(), content: content())
    }

    /// The same, with `accentColor`: use ``SwiftUI/View/openConsentryTheme(_:)`` instead.
    @available(*, deprecated, message: "Use .openConsentryTheme(OpenConsentryTheme(accent:)) instead.")
    public init(
        client: ConsentClient,
        gate: String,
        language: String? = nil,
        labels: ConsentLabels = .en,
        offerOptional: Bool = false,
        requireScrollToEnd: Bool? = nil,
        metadata: [String: JSONValue]? = nil,
        accentColor: Color?,
        onAllow: ((GateResult, Receipt?) -> Void)? = nil,
        onError: ((Error) -> Void)? = nil,
        @ViewBuilder loading: () -> Loading,
        @ViewBuilder content: () -> Content
    ) {
        self.init(client: client, gate: gate, language: language, labels: labels, offerOptional: offerOptional,
                  requireScrollToEnd: requireScrollToEnd, metadata: metadata, accent: accentColor, onAllow: onAllow,
                  onError: onError, loading: loading(), content: content())
    }

    init(client: ConsentClient, gate: String, language: String?, labels: ConsentLabels, offerOptional: Bool,
         requireScrollToEnd: Bool?, metadata: [String: JSONValue]?, accent: Color?,
         onAllow: ((GateResult, Receipt?) -> Void)?, onError: ((Error) -> Void)?, loading: Loading, content: Content) {
        self.client = client
        self.gate = gate
        self.language = language
        self.labels = labels
        self.offerOptional = offerOptional
        self.requireScrollToEnd = requireScrollToEnd
        self.metadata = metadata
        self.accentColor = accent
        self.onAllow = onAllow
        self.onError = onError
        self.loading = loading
        self.content = content
        _model = StateObject(wrappedValue: ConsentGateModel(client: client, gate: gate, language: language))
    }

    public var body: some View {
        Group {
            switch model.displayState(for: key) {
            case .allowed:
                content
            case .loading:
                loading
            case .error:
                GatePage(labels: labels, header: false) {
                    StateView(kind: .error, title: labels.errorTitle, message: labels.errorMessage,
                              actionLabel: labels.retry, actionIcon: "arrow.clockwise") {
                        configure()
                        Task { await model.check() }
                    }
                }
            case .consent:
                ConsentForm(model: model, labels: labels, configure: configure)
            }
        }
        .environment(\.ocResolved, theme)
        .task(id: key) {
            configure()
            await model.check()
        }
        .onChange(of: requireScrollToEnd) { model.requireScrollToEnd = $0 }
    }

    /// Code (with the deprecated accentColor on top) > the workspace's appearance > the defaults.
    private var theme: ResolvedTheme {
        var code = codeTheme
        if let accentColor {
            code.light.accent = accentColor
            code.dark.accent = accentColor
        }
        return ResolvedTheme.resolve(code: code, server: model.serverTheme, dark: colorScheme == .dark)
    }

    /// Hands the latest parameters to the model before it acts.
    private func configure() {
        model.client = client
        model.gate = gate
        model.language = language
        model.offerOptional = offerOptional
        model.requireScrollToEnd = requireScrollToEnd
        model.metadata = metadata
        model.onAllow = onAllow
        model.onError = onError
    }

    private var key: ConsentGateModel.Key {
        ConsentGateModel.Key(client: ObjectIdentifier(client), gate: gate, language: language, offerOptional: offerOptional)
    }
}

extension ConsentGate where Loading == ConsentGateDefaults.LoadingView {
    /// A gate that shows its own loading layout while checking: the title, skeleton cards and a spinner.
    public init(
        client: ConsentClient,
        gate: String,
        language: String? = nil,
        labels: ConsentLabels = .en,
        offerOptional: Bool = false,
        requireScrollToEnd: Bool? = nil,
        metadata: [String: JSONValue]? = nil,
        onAllow: ((GateResult, Receipt?) -> Void)? = nil,
        onError: ((Error) -> Void)? = nil,
        @ViewBuilder content: () -> Content
    ) {
        self.init(client: client, gate: gate, language: language, labels: labels, offerOptional: offerOptional,
                  requireScrollToEnd: requireScrollToEnd, metadata: metadata, accent: nil, onAllow: onAllow,
                  onError: onError, loading: ConsentGateDefaults.LoadingView(labels: labels), content: content())
    }

    /// The same, with `accentColor`: use ``SwiftUI/View/openConsentryTheme(_:)`` instead.
    @available(*, deprecated, message: "Use .openConsentryTheme(OpenConsentryTheme(accent:)) instead.")
    public init(
        client: ConsentClient,
        gate: String,
        language: String? = nil,
        labels: ConsentLabels = .en,
        offerOptional: Bool = false,
        requireScrollToEnd: Bool? = nil,
        metadata: [String: JSONValue]? = nil,
        accentColor: Color?,
        onAllow: ((GateResult, Receipt?) -> Void)? = nil,
        onError: ((Error) -> Void)? = nil,
        @ViewBuilder content: () -> Content
    ) {
        self.init(client: client, gate: gate, language: language, labels: labels, offerOptional: offerOptional,
                  requireScrollToEnd: requireScrollToEnd, metadata: metadata, accent: accentColor, onAllow: onAllow,
                  onError: onError, loading: ConsentGateDefaults.LoadingView(labels: labels), content: content())
    }
}

/// Defaults of ``ConsentGate``.
public enum ConsentGateDefaults {
    /// #0E7A6D (Seal), the default accent in light mode.
    @available(*, deprecated, message: "The accent is part of OpenConsentryTheme now.")
    public static let accentColor = Color(.sRGB, red: 0x0E / 255, green: 0x7A / 255, blue: 0x6D / 255, opacity: 1)

    /// #3FB9A7 (Seal Light), the default accent in dark mode.
    @available(*, deprecated, message: "The accent is part of OpenConsentryTheme now.")
    public static let accentColorDark = Color(.sRGB, red: 0x3F / 255, green: 0xB9 / 255, blue: 0xA7 / 255, opacity: 1)

    /// The default loading view: the gate's title and intro, two skeleton cards (after 150 ms) and a
    /// spinner with "Loading documents…".
    public struct LoadingView: View {
        let labels: ConsentLabels
        @State private var showSkeleton: Bool

        init(labels: ConsentLabels, skeletonAtOnce: Bool = false) {
            self.labels = labels
            _showSkeleton = State(initialValue: skeletonAtOnce)
        }

        @Environment(\.ocResolved) private var theme

        public var body: some View {
            GatePage(labels: labels, header: true, footer: { wide in
                GateFooter(wide: wide) {
                    StatusLine(icon: .spinner, text: labels.loading)
                } button: {
                    PrimaryButton(label: labels.submit, disabled: true, fullWidth: !wide, minWidth: wide ? 180 : 0) {}
                }
            }) {
                VStack(spacing: 12) {
                    if showSkeleton {
                        ForEach([0.62, 0.48], id: \.self) { w in SkeletonCard(titleWidth: w) }
                    }
                }
                .accessibilityHidden(true)
            }
            .accessibilityElement(children: .contain)
            .accessibilityLabel(labels.loading)
            .task {
                try? await Task.sleep(nanoseconds: 150_000_000)
                showSkeleton = true
            }
        }
    }
}

/// A loading placeholder for one document card.
struct SkeletonCard: View {
    let titleWidth: CGFloat
    @Environment(\.ocResolved) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            GeometryReader { g in SkeletonBlock(width: g.size.width * titleWidth, height: 18) }.frame(height: 18)
            SkeletonBlock(width: 82, height: 12).padding(.top, 10)
            RoundedRectangle(cornerRadius: theme.cornerRadius).fill(theme.subtleFill.color)
                .frame(height: 48).padding(.top, 16)
            GeometryReader { g in SkeletonBlock(width: g.size.width * 0.7, height: 20) }.frame(height: 20).padding(.top, 16)
        }
        .padding(16)
        .background(RoundedRectangle(cornerRadius: theme.cornerRadius).fill(theme.surface))
        .overlay(RoundedRectangle(cornerRadius: theme.cornerRadius).strokeBorder(theme.divider.color, lineWidth: 1))
    }
}

// MARK: - Page layout

/// The gate's page: full screen on phones; on 600 pt and wider a 560 pt modal on the scrim. With a
/// header it shows the title and intro above the content; the footer is pinned.
struct GatePage<Main: View, Footer: View>: View {
    let labels: ConsentLabels
    let header: Bool
    let footer: ((Bool) -> Footer)?
    let main: Main
    @Environment(\.ocResolved) private var theme
    @Environment(\.ocStaticLayout) private var staticLayout

    init(labels: ConsentLabels, header: Bool, footer: ((Bool) -> Footer)?, @ViewBuilder main: () -> Main) {
        self.labels = labels
        self.header = header
        self.footer = footer
        self.main = main()
    }

    var body: some View {
        GeometryReader { g in
            if isWide(g.size.width) {
                ZStack {
                    theme.background.ignoresSafeArea()
                    theme.scrim.color.opacity(theme.scrimAlpha).ignoresSafeArea()
                    panel(wide: true)
                        .frame(width: min(560, g.size.width - 48))
                        .background(theme.background)
                        .clipShape(RoundedRectangle(cornerRadius: theme.modalRadius))
                        .overlay(RoundedRectangle(cornerRadius: theme.modalRadius).strokeBorder(theme.divider.color, lineWidth: 1))
                        .background(
                            RoundedRectangle(cornerRadius: theme.modalRadius)
                                .fill(theme.background)
                                .shadow(color: Color(red: 14 / 255, green: 18 / 255, blue: 34 / 255).opacity(0.45), radius: 30, y: 24)
                        )
                        .accessibilityAddTraits(.isModal)
                        // The modal hugs its content and stops at 90 % of the height.
                        .frame(maxHeight: max(320, g.size.height * 0.9))
                }
                .frame(width: g.size.width, height: g.size.height)
            } else {
                panel(wide: false)
                    .background(theme.background.ignoresSafeArea())
            }
        }
    }

    @ViewBuilder private func panel(wide: Bool) -> some View {
        if header {
            if wide {
                modal
            } else {
                Scroller(isStatic: staticLayout) { content(wide: false) }
                    .safeAreaInset(edge: .bottom, spacing: 0) { footerBar(wide: false) }
            }
        } else if wide {
            main.fixedSize(horizontal: false, vertical: true)
        } else {
            main
        }
    }

    /// The wide layout: the content and the footer at their own height, or, when that is taller than the
    /// space, the content scrolling above the footer.
    private var modal: AnyView {
        if #available(iOS 16, macOS 13, tvOS 16, watchOS 9, *) {
            return AnyView(ViewThatFits(in: .vertical) {
                fitting
                scrolling
            })
        }
        return AnyView(scrolling)
    }

    private var fitting: some View {
        VStack(spacing: 0) {
            content(wide: true)
            footerBar(wide: true)
        }
    }

    private var scrolling: some View {
        VStack(spacing: 0) {
            Scroller(isStatic: staticLayout) { content(wide: true) }
            footerBar(wide: true)
        }
    }

    private func content(wide: Bool) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            OCText(labels.title, .gateTitle, color: theme.text)
                .accessibilityAddTraits(.isHeader)
            OCText(labels.intro, .intro, color: theme.secondaryText)
                .padding(.top, 6)
            main.padding(.top, 20)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, wide ? 28 : 20)
        .padding(.top, wide ? 28 : 24)
        .padding(.bottom, 20)
    }

    @ViewBuilder private func footerBar(wide: Bool) -> some View {
        if let footer {
            footer(wide)
                .padding(.horizontal, wide ? 28 : 20)
                .padding(.vertical, wide ? 16 : 12)
                .frame(maxWidth: .infinity)
                .background(theme.surface.ignoresSafeArea(edges: .bottom))
                .overlay(alignment: .top) { Rectangle().fill(theme.divider.color).frame(height: 1) }
        }
    }
}

extension GatePage where Footer == EmptyView {
    init(labels: ConsentLabels, header: Bool, @ViewBuilder main: () -> Main) {
        self.init(labels: labels, header: header, footer: nil, main: main)
    }
}

/// A vertical ScrollView, or (for snapshot tests, where ImageRenderer draws no scroll view) a clipped stack.
struct Scroller<C: View>: View {
    let isStatic: Bool
    @ViewBuilder let content: C

    var body: some View {
        if isStatic {
            GeometryReader { _ in content }.clipped()
        } else {
            ScrollView { content }
        }
    }
}

private struct StaticLayoutKey: EnvironmentKey {
    static let defaultValue = false
}

extension EnvironmentValues {
    /// Snapshot tests lay pages out without scroll views.
    var ocStaticLayout: Bool {
        get { self[StaticLayoutKey.self] }
        set { self[StaticLayoutKey.self] = newValue }
    }
}

/// The footer: on phones the status line above a full-width button, on wide screens side by side.
struct GateFooter<Status: View, Action: View>: View {
    let wide: Bool
    @ViewBuilder let status: Status
    @ViewBuilder let button: Action

    var body: some View {
        if wide {
            HStack(spacing: 16) {
                status
                Spacer(minLength: 0)
                button
            }
        } else {
            VStack(alignment: .leading, spacing: 10) {
                status
                button
            }
        }
    }
}

/// The progress line: an icon (dashed circle, ticked circle or spinner) and a text.
struct StatusLine: View {
    enum Icon { case pending, done, spinner }
    let icon: Icon
    let text: String
    @Environment(\.ocResolved) private var theme

    var body: some View {
        HStack(spacing: 10) {
            switch icon {
            case .spinner:
                Spinner(color: theme.secondaryText)
            case .pending:
                OCIcon("circle.dashed", size: 16, color: theme.secondaryText)
            case .done:
                OCIcon("checkmark.circle", size: 16, color: theme.secondaryText)
            }
            OCText(text, .hint, color: theme.secondaryText)
        }
        .accessibilityElement(children: .combine)
    }
}

// MARK: - The form

struct ConsentForm: View {
    @ObservedObject var model: ConsentGateModel
    let labels: ConsentLabels
    let configure: () -> Void
    @Environment(\.ocResolved) private var theme

    var body: some View {
        let docs = model.documents
        Group {
            if docs.isEmpty {
                GatePage(labels: labels, header: false) {
                    StateView(kind: .done, title: labels.emptyTitle, message: labels.emptyMessage,
                              actionLabel: labels.submit) {
                        configure()
                        Task { await model.finishEmpty() }
                    }
                }
            } else {
                GatePage(labels: labels, header: true, footer: { wide in footer(wide: wide) }) {
                    VStack(spacing: 12) {
                        ForEach(docs, id: \.versionId) { doc in
                            DocumentCard(doc: doc, labels: labels, unlocked: model.isUnlocked(doc),
                                         agreed: model.agreed.contains(doc.versionId),
                                         onRead: { model.open(doc) }, onToggle: { model.toggle(doc) })
                        }
                    }
                    .disabled(model.busy)
                }
            }
        }
        .readerCover(item: Binding(
            get: { model.openDocument.map { ReaderItem(id: $0.versionId) } },
            set: { if $0 == nil { model.close() } }
        )) { _ in
            if let doc = model.openDocument {
                ReaderFrame {
                    Reader(content: .loaded(doc), labels: labels,
                           gate: ReaderGateOptions(scrollRequired: model.scrollRequired,
                                                   progress: model.readerProgress,
                                                   atEnd: model.readerAtEnd,
                                                   onShown: { model.didOpen(doc) },
                                                   onProgress: { model.readerProgressed(doc, $0) },
                                                   onEnd: { model.reachedEnd(doc) },
                                                   onAccept: { model.acceptInReader(doc) }),
                           onClose: { model.close() })
                }
                .environment(\.ocResolved, theme)
                .id(doc.versionId)
            }
        }
    }

    @ViewBuilder private func footer(wide: Bool) -> some View {
        let p = model.requiredProgress
        VStack(alignment: .leading, spacing: 10) {
            if model.saveError {
                SaveErrorBanner(text: labels.saveError)
            }
            GateFooter(wide: wide) {
                if !model.saveError && p.required > 0 {
                    StatusLine(icon: p.accepted >= p.required ? .done : .pending,
                               text: labels.progressLine(accepted: p.accepted, required: p.required))
                }
            } button: {
                PrimaryButton(label: model.busy ? labels.submitting : labels.submit, disabled: !model.ready,
                              busy: model.busy, fullWidth: !wide, minWidth: wide ? 180 : 0) {
                    configure()
                    Task { await model.submit() }
                }
            }
        }
    }
}

/// "Your answers were not saved. Try again." above Continue, announced as an alert.
private struct SaveErrorBanner: View {
    let text: String
    @Environment(\.ocResolved) private var theme

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            OCIcon("exclamationmark.circle", size: 18, color: theme.error, weight: .medium)
            OCText(text, .hint, color: theme.error)
            Spacer(minLength: 0)
        }
        .padding(12)
        .background(RoundedRectangle(cornerRadius: theme.cornerRadius).fill(theme.errorSurface.color))
        .overlay(RoundedRectangle(cornerRadius: theme.cornerRadius).strokeBorder(theme.error, lineWidth: 1))
        .accessibilityElement(children: .combine)
        .onAppear { announce(text) }
    }
}

/// One document: title, version line, Optional badge, the Read button (or "Read again" and "✓ Read"),
/// and the checkbox row with the lock and hint while locked.
struct DocumentCard: View {
    let doc: ConsentDocument
    let labels: ConsentLabels
    let unlocked: Bool
    let agreed: Bool
    let onRead: () -> Void
    let onToggle: () -> Void
    @Environment(\.ocResolved) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .top, spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    OCText(doc.title, .docTitle, color: theme.text)
                        .accessibilityAddTraits(.isHeader)
                    OCText(labels.versionLine(doc.version, accepted: doc.acceptedVersion), .label, color: theme.secondaryText)
                }
                Spacer(minLength: 0)
                if !doc.required {
                    OCText(labels.upper(labels.optional), .label, color: theme.secondaryText)
                        .padding(.horizontal, 7)
                        .frame(minHeight: 22)
                        .background(RoundedRectangle(cornerRadius: theme.smallRadius).fill(theme.subtleFill.color))
                        .overlay(RoundedRectangle(cornerRadius: theme.smallRadius).strokeBorder(theme.divider.color, lineWidth: 1))
                        .accessibilityLabel(labels.optional)
                }
            }
            if unlocked {
                HStack(spacing: 12) {
                    Button(action: onRead) {
                        HStack(spacing: 8) {
                            OCIcon("doc.text", size: 17, color: theme.accentText.color)
                            OCText(labels.reread, .link, color: theme.accentText.color, underline: true)
                        }
                        .frame(minHeight: 48)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(PlainPressStyle())
                    .ocFocusRing(radius: 4)
                    Spacer(minLength: 0)
                    HStack(spacing: 6) {
                        OCIcon("checkmark", size: 13, color: theme.secondaryText, weight: .medium)
                        OCText(labels.readDone, .hint, color: theme.secondaryText)
                    }
                    .accessibilityElement(children: .combine)
                }
                .padding(.top, 4)
            } else {
                ReadButton(label: labels.read, action: onRead)
                    .padding(.top, 12)
                    .padding(.bottom, 8)
            }
            Rectangle().fill(theme.divider.color).frame(height: 1).padding(.top, 4)
            Button(action: onToggle) {
                HStack(spacing: 12) {
                    CheckBox(checked: agreed, locked: !unlocked)
                    OCText(labels.agree, .checkbox, color: unlocked ? theme.text : theme.secondaryText)
                        .multilineTextAlignment(.leading)
                    Spacer(minLength: 0)
                }
                .frame(minHeight: 48)
                .padding(.vertical, 4)
                .contentShape(Rectangle())
            }
            .buttonStyle(PlainPressStyle())
            .disabled(!unlocked)
            .ocFocusRing(radius: theme.smallRadius, gap: 3)
            .accessibilityLabel(labels.agree)
            .ocToggleTrait(agreed)
            .accessibilityHint(unlocked ? "" : labels.readFirst)
            if !unlocked {
                HStack(alignment: .top, spacing: 8) {
                    OCIcon("info.circle", size: 16, color: theme.secondaryText)
                        .padding(.top, 2)
                    OCText(labels.readFirst, .hint, color: theme.secondaryText)
                }
                .padding(.leading, 36)
                .padding(.bottom, 8)
                .accessibilityHidden(true)
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 16)
        .padding(.bottom, 8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: theme.cornerRadius).fill(theme.surface))
        .overlay(RoundedRectangle(cornerRadius: theme.cornerRadius).strokeBorder(theme.divider.color, lineWidth: 1))
        .accessibilityElement(children: .contain)
        .accessibilityLabel(doc.title)
    }
}
