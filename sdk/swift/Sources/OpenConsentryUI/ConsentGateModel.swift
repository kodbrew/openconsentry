import Foundation
import OpenConsentry

/// The state machine behind ``ConsentGate``: loading, allowed, error, or the
/// consent form with its opened, read-to-the-end and ticked documents.
@MainActor
final class ConsentGateModel: ObservableObject {
    enum State: Equatable {
        case loading
        case allowed
        case error
        case consent(GateResult)
    }

    /// The client, gate, language and offerOptional a state was produced for.
    struct Key: Hashable {
        let client: ObjectIdentifier
        let gate: String
        let language: String?
        let offerOptional: Bool
    }

    @Published private(set) var state: State = .loading
    /// What ``state`` was produced for (nil while loading).
    private(set) var stateKey: Key?
    /// Version ids whose text was on screen in the reader.
    @Published private(set) var opened: Set<String> = []
    /// Version ids whose reader reached the end of the text.
    @Published private(set) var scrolled: Set<String> = []
    /// Version ids whose box is ticked.
    @Published private(set) var agreed: Set<String> = []
    /// The document open in the reader.
    @Published private(set) var openDocument: ConsentDocument?
    /// How far this open of the reader got (0 to 1). Every open starts at 0.
    @Published private(set) var readerProgress: Double = 0
    /// This open of the reader reached the end of the text. Every open starts without it, even for a
    /// document read to the end before: Accept in the reader is evidence of reading in that open.
    @Published private(set) var readerAtEnd = false
    @Published private(set) var busy = false
    /// The last recording failed; the form stays and Continue retries.
    @Published private(set) var saveError = false
    /// The workspace's appearance from the last answer, kept while a new check loads.
    @Published private(set) var serverTheme: WorkspaceTheme?

    var client: ConsentClient
    var gate: String
    var language: String?
    var offerOptional: Bool
    var metadata: [String: JSONValue]?
    var onAllow: ((GateResult, Receipt?) -> Void)?
    var onError: ((Error) -> Void)?
    /// The screen's choice; nil follows the gate's `require_scroll_to_end`.
    var requireScrollToEnd: Bool?

    private var generation = 0
    /// Work the gate's buttons started, cancelled by ``stopWork()``.
    private var work: [UUID: Task<Void, Never>] = [:]
    /// The idempotency key of a recording that failed without a refusal, with the request it was sent
    /// with. Continue sends the same key while the request stays the same (decisions, presentation,
    /// metadata, language and gate), so a recording the server did make is not made twice. A changed
    /// request takes a new key, as the server refuses a key reused with another body. When the failure
    /// left it unsure whether the save landed (`unsure`) and only the presentation or metadata changed,
    /// Continue first checks the gate: if none of the asked versions is pending any more, that save was
    /// the recording. Changed decisions are a new choice and are always sent. A new check (another
    /// gate, say) forgets it.
    private var retry: (request: Data, decisions: [DecisionInput], key: String, unsure: Bool)?

    var key: Key {
        Key(client: ObjectIdentifier(client), gate: gate, language: language, offerOptional: offerOptional)
    }

    /// The state to show for the view's current values. A state produced for
    /// another client, gate, language or offerOptional (an allow for the
    /// previous customer, say) counts as loading, so it is never shown, not
    /// even for the frame before the new check starts.
    func displayState(for current: Key) -> State {
        state == .loading || stateKey == current ? state : .loading
    }

    init(
        client: ConsentClient,
        gate: String,
        language: String? = nil,
        offerOptional: Bool = false,
        metadata: [String: JSONValue]? = nil,
        onAllow: ((GateResult, Receipt?) -> Void)? = nil,
        onError: ((Error) -> Void)? = nil
    ) {
        self.client = client
        self.gate = gate
        self.language = language
        self.offerOptional = offerOptional
        self.metadata = metadata
        self.onAllow = onAllow
        self.onError = onError
    }

    /// Asks the server and moves to allowed, consent or error. A newer check
    /// or a cancelled task drops the answer of an older one.
    func check() async {
        generation += 1
        let mine = generation
        let asked = key
        retry = nil
        setState(.loading)
        do {
            let res = try await client.checkGate(gate, language: language)
            guard mine == generation, !Task.isCancelled else { return }
            settle(res, for: asked)
        } catch {
            guard mine == generation, !Task.isCancelled else { return }
            setState(.error, for: asked)
            onError?(error)
        }
    }

    /// Runs a button's `action` until it ends or ``stopWork()`` cancels it.
    func perform(_ action: @escaping @MainActor () async -> Void) {
        let id = UUID()
        work[id] = Task {
            await action()
            work[id] = nil
        }
    }

    /// Cancels the buttons' work when the gate leaves the screen, so a late answer never calls `onAllow`
    /// or `onError`.
    func stopWork() {
        work.values.forEach { $0.cancel() }
        work = [:]
    }

    /// Required documents first, then optional ones.
    var documents: [ConsentDocument] {
        guard case .consent(let res) = state else { return [] }
        return res.pending + res.optionalPending
    }

    /// True once every required box is ticked.
    var ready: Bool {
        guard case .consent(let res) = state else { return false }
        return res.pending.allSatisfy { agreed.contains($0.versionId) }
    }

    /// Required documents and how many of them are ticked.
    var requiredProgress: (accepted: Int, required: Int) {
        guard case .consent(let res) = state else { return (0, 0) }
        return (res.pending.filter { agreed.contains($0.versionId) }.count, res.pending.count)
    }

    /// Whether a box unlocks only once its text was read to the end: the screen's
    /// `requireScrollToEnd`, else the gate's setting.
    var scrollRequired: Bool {
        if let requireScrollToEnd { return requireScrollToEnd }
        if case .consent(let res) = state { return res.requireScrollToEnd }
        return false
    }

    /// A box can be ticked once its text was opened, or read to the end when that is required.
    func isUnlocked(_ doc: ConsentDocument) -> Bool {
        scrollRequired ? scrolled.contains(doc.versionId) : opened.contains(doc.versionId)
    }

    /// Opens the reader on `doc`, at the top, with no progress and Accept locked when reading to the end is required.
    func open(_ doc: ConsentDocument) {
        resetReader()
        openDocument = doc
    }

    func close() {
        openDocument = nil
        resetReader()
    }

    private func resetReader() {
        readerProgress = 0
        readerAtEnd = false
    }

    /// The reader's progress through the text of `doc`.
    func readerProgressed(_ doc: ConsentDocument, _ progress: Double) {
        guard openDocument?.versionId == doc.versionId else { return }
        readerProgress = min(max(progress, 0), 1)
    }

    /// Whether Accept in the open reader works: the text was opened, and read to the end in this open
    /// when that is required.
    var canAcceptInReader: Bool {
        guard let doc = openDocument, opened.contains(doc.versionId) else { return false }
        return !scrollRequired || readerAtEnd
    }

    /// The reader shows the text of `doc`.
    func didOpen(_ doc: ConsentDocument) { opened.insert(doc.versionId) }

    /// The reader reached the end of the text (or a screen reader its last element).
    func reachedEnd(_ doc: ConsentDocument) {
        opened.insert(doc.versionId)
        scrolled.insert(doc.versionId)
        if openDocument?.versionId == doc.versionId {
            readerAtEnd = true
            readerProgress = 1
        }
    }

    /// Accept in the reader: ticks the box and closes the reader. Ignored until the end was reached in
    /// this open, when that is required.
    func acceptInReader(_ doc: ConsentDocument) {
        guard openDocument?.versionId == doc.versionId, canAcceptInReader else { return }
        agreed.insert(doc.versionId)
        openDocument = nil
    }

    /// Ticks or unticks a box. A box can change only once it is unlocked.
    func toggle(_ doc: ConsentDocument) {
        guard isUnlocked(doc) else { return }
        if agreed.contains(doc.versionId) {
            agreed.remove(doc.versionId)
        } else {
            agreed.insert(doc.versionId)
        }
    }

    /// What this screen showed, sent with the decisions: the documents opened and read to the end, and
    /// whether reading to the end was required.
    var presentation: Presentation {
        let docs = documents
        let openedKeys = docs.filter { opened.contains($0.versionId) }.map(\.document)
        let scrolledKeys = docs.filter { scrolled.contains($0.versionId) && opened.contains($0.versionId) }.map(\.document)
        return Presentation(method: .explicit, openedDocuments: unique(openedKeys), scrolledDocuments: unique(scrolledKeys),
                            scrollRequired: scrollRequired)
    }

    /// Records every shown document: ticked ones as accepted, unticked
    /// (optional) ones as declined. When it fails, the form stays with a save
    /// error and Continue tries again.
    func submit() async {
        guard ready, !busy, case .consent(let res) = state else { return }
        busy = true
        saveError = false
        defer { busy = false }
        let decisions = documents.map {
            DecisionInput(document: $0.document, versionId: $0.versionId, sha256: $0.sha256,
                          action: agreed.contains($0.versionId) ? .accept : .decline)
        }
        let presentation = self.presentation
        let request = signature(gate: gate, language: res.language, decisions: decisions, metadata: metadata,
                                presentation: presentation)
        // The gate or client may change while the answer is on its way; an
        // answer for the old one must not open the new one.
        let mine = generation
        let asked = key
        let client = self.client
        let gate = self.gate
        func stale() -> Bool {
            mine != generation || client !== self.client || gate != self.gate || Task.isCancelled
        }
        do {
            if retry?.request != request {
                if let retry, retry.unsure, retry.decisions == decisions {
                    // The last save may have landed and the decisions are the same (only the presentation
                    // or metadata changed): a new key would record them again, so ask first.
                    let now = try await client.checkGate(gate, language: language)
                    guard !stale() else { return }
                    let versions = Set(decisions.map(\.versionId))
                    let open = (now.pending + now.optionalPending).contains { versions.contains($0.versionId) }
                    if !open {
                        // It landed: that save is the recording. Show what the gate asks for now.
                        self.retry = nil
                        settle(now, for: asked)
                        return
                    }
                }
                retry = (request, decisions, UUID().uuidString.lowercased(), false)
            }
            let idempotencyKey = retry?.key ?? UUID().uuidString.lowercased()
            let receipt = try await client.record(gate: gate, language: res.language, decisions: decisions,
                                                  idempotencyKey: idempotencyKey, metadata: metadata,
                                                  presentation: presentation)
            guard !stale() else { return }
            retry = nil
            if let g = receipt.gate, g.gate != gate || g.customer != res.customer {
                await check() // the receipt is for another gate or customer: ask again
            } else if let g = receipt.gate, isAllowed(g) {
                setState(.allowed, for: asked)
                onAllow?(g, receipt)
            } else if let g = receipt.gate, g.decision == .consentRequired {
                setState(.consent(g), for: asked) // a newer version appeared meanwhile
            } else {
                await check()
            }
        } catch {
            guard !stale() else { return }
            if retry?.request == request, unsure(error) { retry?.unsure = true }
            onError?(error)
            // The server refused these decisions (a version changed, say): show the gate as it is now.
            if let e = error as? ConsentError, (400..<500).contains(e.status), e.status != 408, e.status != 429 {
                await check()
            }
            if case .consent = state { saveError = true }
        }
    }

    /// Shows a gate answer: allowed, the form, or an error.
    private func settle(_ res: GateResult, for asked: Key) {
        serverTheme = res.theme
        if isAllowed(res) && !(offerOptional && !res.optionalPending.isEmpty) {
            setState(.allowed, for: asked)
            onAllow?(res, nil)
        } else if res.decision == .allow || res.decision == .consentRequired {
            setState(.consent(res), for: asked)
        } else {
            setState(.error, for: asked)
        }
    }

    /// The empty form's Continue: an allowed gate opens, anything else is asked again.
    func finishEmpty() async {
        if case .consent(let res) = state, isAllowed(res) {
            setState(.allowed, for: key)
            onAllow?(res, nil)
        } else {
            await check()
        }
    }

    /// The form's read and ticked boxes live only while the form is shown.
    private func setState(_ new: State, for key: Key? = nil) {
        if case .consent = new {} else {
            opened = []
            scrolled = []
            agreed = []
            openDocument = nil
            resetReader()
        }
        saveError = false
        stateKey = key
        state = new
    }
}

/// The recording's request as JSON with sorted keys: equal only for the same gate, language, decisions,
/// metadata and presentation.
private func signature(gate: String, language: String, decisions: [DecisionInput], metadata: [String: JSONValue]?,
                       presentation: Presentation) -> Data {
    struct Request: Encodable {
        let gate: String
        let language: String
        let decisions: [DecisionInput]
        let metadata: [String: JSONValue]?
        let presentation: Presentation
    }
    let encoder = JSONEncoder()
    encoder.outputFormatting = .sortedKeys
    return (try? encoder.encode(Request(gate: gate, language: language, decisions: decisions, metadata: metadata,
                                        presentation: presentation))) ?? Data()
}

private func unique(_ keys: [String]) -> [String] {
    var seen = Set<String>()
    return keys.filter { seen.insert($0).inserted }
}

/// Whether the server may have stored a recording that failed this way: the request went out and no
/// clear answer came (no answer, a timeout, a broken body), or a server error. A client-side failure
/// (a token, a body that could not be encoded) sent nothing.
private func unsure(_ error: Error) -> Bool {
    guard let e = error as? ConsentError else { return false }
    if e.status == 0 { return ["network", "timeout", "bad_response"].contains(e.code) }
    return e.status == 408 || e.status >= 500
}
