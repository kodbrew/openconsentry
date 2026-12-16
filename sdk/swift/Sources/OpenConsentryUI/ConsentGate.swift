import OpenConsentry
import SwiftUI

/// Shows the gate's pending documents and shows its content only after the
/// server answers allow. Each document opens in a reader; its box unlocks once
/// the text was scrolled to the end. Optional documents are unticked boxes that
/// never block; an unticked one is recorded as declined. Errors keep the gate
/// closed.
public struct ConsentGate<Content: View, Loading: View>: View {
    private let client: ConsentClient
    private let gate: String
    private let language: String?
    private let labels: ConsentLabels
    private let offerOptional: Bool
    private let metadata: [String: JSONValue]?
    private let accentColor: Color?
    @Environment(\.colorScheme) private var colorScheme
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
    ///   - metadata: Stored with the decisions, for example `["screen": "signup"]`.
    ///   - accentColor: Colour of buttons and ticked boxes. Default: #1f4fd1 in light mode and the lighter
    ///     tint #7d9fff in dark mode. A colour you pass is used as given in both modes.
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
        metadata: [String: JSONValue]? = nil,
        accentColor: Color? = nil,
        onAllow: ((GateResult, Receipt?) -> Void)? = nil,
        onError: ((Error) -> Void)? = nil,
        @ViewBuilder loading: () -> Loading,
        @ViewBuilder content: () -> Content
    ) {
        self.client = client
        self.gate = gate
        self.language = language
        self.labels = labels
        self.offerOptional = offerOptional
        self.metadata = metadata
        self.accentColor = accentColor
        self.onAllow = onAllow
        self.onError = onError
        self.loading = loading()
        self.content = content()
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
                VStack(spacing: 12) {
                    Text(labels.error).multilineTextAlignment(.center)
                    FilledButton(label: labels.retry, style: style) {
                        configure()
                        Task { await model.check() }
                    }
                }
                .padding(24)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            case .consent:
                ConsentForm(model: model, labels: labels, style: style) { configure() }
            }
        }
        .task(id: key) {
            configure()
            await model.check()
        }
    }

    /// Hands the latest parameters to the model before it acts.
    private func configure() {
        model.client = client
        model.gate = gate
        model.language = language
        model.offerOptional = offerOptional
        model.metadata = metadata
        model.onAllow = onAllow
        model.onError = onError
    }

    /// What the gate shows a state for; a state made for other values is not shown.
    private var style: AccentStyle { AccentStyle.resolve(custom: accentColor, dark: colorScheme == .dark) }

    private var key: ConsentGateModel.Key {
        ConsentGateModel.Key(client: ObjectIdentifier(client), gate: gate, language: language, offerOptional: offerOptional)
    }
}

extension ConsentGate where Loading == ConsentGateDefaults.Spinner {
    /// A gate with the default spinner while checking.
    public init(
        client: ConsentClient,
        gate: String,
        language: String? = nil,
        labels: ConsentLabels = .en,
        offerOptional: Bool = false,
        metadata: [String: JSONValue]? = nil,
        accentColor: Color? = nil,
        onAllow: ((GateResult, Receipt?) -> Void)? = nil,
        onError: ((Error) -> Void)? = nil,
        @ViewBuilder content: () -> Content
    ) {
        self.init(client: client, gate: gate, language: language, labels: labels, offerOptional: offerOptional,
                  metadata: metadata, accentColor: accentColor, onAllow: onAllow, onError: onError,
                  loading: { ConsentGateDefaults.Spinner(label: labels.loading) }, content: content)
    }
}

/// Defaults of ``ConsentGate``.
public enum ConsentGateDefaults {
    /// #1f4fd1, the default accent in light mode.
    public static let accentColor = Color(red: 0x1f / 255, green: 0x4f / 255, blue: 0xd1 / 255)

    /// #7d9fff, the default accent in dark mode: 5.49:1 against #2c2c2e, the lightest dark surface, 7.44:1 against #111111.
    public static let accentColorDark = Color(red: 0x7d / 255, green: 0x9f / 255, blue: 0xff / 255)

    /// The default loading view: a spinner.
    public struct Spinner: View {
        let label: String

        public var body: some View {
            ProgressView()
                .accessibilityLabel(label)
                .padding(24)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }
}

private struct ConsentForm: View {
    @ObservedObject var model: ConsentGateModel
    let labels: ConsentLabels
    let style: AccentStyle
    let configure: () -> Void

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                Text(labels.title)
                    .font(.title2.weight(.semibold))
                    .accessibilityAddTraits(.isHeader)
                Text(labels.intro)
                ForEach(model.documents, id: \.versionId) { doc in
                    card(doc)
                }
                FilledButton(label: model.busy ? labels.submitting : labels.submit, style: style,
                             disabled: !model.ready || model.busy) {
                    configure()
                    Task { await model.submit() }
                }
                .padding(.top, 8)
            }
            .padding(20)
        }
        .sheet(isPresented: Binding(get: { model.openDocument != nil }, set: { if !$0 { model.close() } })) {
            if let doc = model.openDocument {
                Reader(doc: doc, closeLabel: labels.close, acceptLabel: labels.acceptAndClose,
                       scrollToEndLabel: labels.scrollToEnd, style: style,
                       onClose: { model.close() },
                       onEnd: { model.markRead(doc) },
                       onAccept: { model.acceptInReader(doc) })
                    .id(doc.versionId)
            }
        }
    }

    private func card(_ doc: ConsentDocument) -> some View {
        let isRead = model.read.contains(doc.versionId)
        let isAgreed = model.agreed.contains(doc.versionId)
        return VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Text(doc.title).font(.headline)
                if !doc.required {
                    Text(labels.optional)
                        .font(.caption)
                        .foregroundColor(style.secondaryText)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 1)
                        .overlay(RoundedRectangle(cornerRadius: 4).stroke(Color.secondary.opacity(0.5), lineWidth: 0.5))
                }
            }
            ReadButton(label: isRead ? labels.reread : labels.read, outlined: !isRead, style: style) { model.open(doc) }
            Button { model.toggle(doc) } label: {
                HStack(spacing: 10) {
                    ZStack {
                        RoundedRectangle(cornerRadius: 5)
                            .fill(isAgreed ? style.fill : Color.clear)
                        RoundedRectangle(cornerRadius: 5)
                            .stroke(isAgreed ? style.fill : Color.gray, lineWidth: 1.5)
                        if isAgreed {
                            Text("✓").font(.system(size: 14, weight: .bold)).foregroundColor(style.text)
                        }
                    }
                    .frame(width: 22, height: 22)
                    // Only the box looks disabled until the text was read; the hint stays readable.
                    .opacity(isRead ? 1 : 0.5)
                    Text(isRead ? labels.agree : labels.readFirst)
                        .multilineTextAlignment(.leading)
                        .foregroundColor(isRead ? .primary : style.secondaryText)
                }
            }
            .buttonStyle(SolidButtonStyle())
            .disabled(!isRead)
            .padding(.vertical, 4)
            .accessibilityAddTraits(isAgreed ? .isSelected : [])
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(RoundedRectangle(cornerRadius: 10).stroke(Color.gray.opacity(0.5), lineWidth: 0.5))
    }
}

/// The gate's reader. Without `onAccept` it is read-only: the title and
/// Close, with no Accept button (``ConsentDocumentReader``).
struct Reader: View {
    let doc: ConsentDocument
    let closeLabel: String
    var acceptLabel = ""
    var scrollToEndLabel = ""
    let style: AccentStyle
    let onClose: () -> Void
    var onEnd: () -> Void = {}
    var onAccept: (() -> Void)?
    @State private var atEnd = false

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 12) {
                Text(doc.title).font(.headline).lineLimit(2)
                Spacer()
                Button(action: onClose) {
                    Text(closeLabel).fontWeight(.semibold).foregroundColor(style.fill)
                        .frame(minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, 20)
            .padding(.vertical, 14)
            ReaderWebView(html: readerPage(doc)) {
                if !atEnd {
                    atEnd = true
                    onEnd()
                }
            }
            if let onAccept {
                FilledButton(label: atEnd ? acceptLabel : scrollToEndLabel, style: style, disabled: !atEnd, action: onAccept)
                    .padding(.horizontal, 20)
                    .padding(.bottom, 12)
                    .padding(.top, 8)
            }
        }
        #if os(macOS)
        .frame(minWidth: 480, minHeight: 560)
        #endif
    }
}

struct FilledButton: View {
    let label: String
    let style: AccentStyle
    var disabled = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(label)
                .font(.body.weight(.semibold))
                .foregroundColor(disabled ? style.disabledText : style.text)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 14)
                .padding(.horizontal, 20)
                .background(RoundedRectangle(cornerRadius: 10).fill(disabled ? style.disabledFill : style.fill))
        }
        .buttonStyle(SolidButtonStyle())
        .disabled(disabled)
    }
}

/// Draws the label as given. The plain style would also fade a disabled
/// button, which would wash out the grey disabled colours.
struct SolidButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.opacity(configuration.isPressed ? 0.8 : 1)
    }
}

/// A card's Read action: an outlined button before the text was opened, a
/// text link after. Both are at least 44 points tall.
struct ReadButton: View {
    let label: String
    let outlined: Bool
    let style: AccentStyle
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(label)
                .font(.subheadline.weight(.semibold))
                .foregroundColor(style.fill)
                .padding(.horizontal, outlined ? 14 : 0)
                .frame(minHeight: 44)
                .background {
                    if outlined {
                        RoundedRectangle(cornerRadius: 8).strokeBorder(style.fill, lineWidth: 1.5)
                    }
                }
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}
