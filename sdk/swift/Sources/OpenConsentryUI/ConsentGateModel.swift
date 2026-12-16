import Foundation
import OpenConsentry

/// The state machine behind ``ConsentGate``: loading, allowed, error, or the
/// consent form with its read and ticked boxes.
@MainActor
final class ConsentGateModel: ObservableObject {
    enum State: Equatable {
        case loading
        case allowed
        case error
        case consent(GateResult)
    }

    @Published private(set) var state: State = .loading
    /// Version ids whose text was read to the end.
    @Published private(set) var read: Set<String> = []
    /// Version ids whose box is ticked.
    @Published private(set) var agreed: Set<String> = []
    /// The document open in the reader.
    @Published private(set) var openDocument: ConsentDocument?
    @Published private(set) var busy = false

    var client: ConsentClient
    var gate: String
    var language: String?
    var offerOptional: Bool
    var metadata: [String: JSONValue]?
    var onAllow: ((GateResult, Receipt?) -> Void)?
    var onError: ((Error) -> Void)?

    private var generation = 0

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
        setState(.loading)
        do {
            let res = try await client.checkGate(gate, language: language)
            guard mine == generation, !Task.isCancelled else { return }
            if isAllowed(res) && offerOptional && !res.optionalPending.isEmpty {
                setState(.consent(res))
            } else if isAllowed(res) {
                setState(.allowed)
                onAllow?(res, nil)
            } else if res.decision == .consentRequired {
                setState(.consent(res))
            } else {
                setState(.error)
            }
        } catch {
            guard mine == generation, !Task.isCancelled else { return }
            setState(.error)
            onError?(error)
        }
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

    func open(_ doc: ConsentDocument) { openDocument = doc }

    func close() { openDocument = nil }

    /// The reader reached the end of the text: the box unlocks.
    func markRead(_ doc: ConsentDocument) { read.insert(doc.versionId) }

    /// Accept in the reader: ticks the box and closes the reader.
    func acceptInReader(_ doc: ConsentDocument) {
        read.insert(doc.versionId)
        agreed.insert(doc.versionId)
        openDocument = nil
    }

    /// Ticks or unticks a box. A box can change only after its text was read.
    func toggle(_ doc: ConsentDocument) {
        guard read.contains(doc.versionId) else { return }
        if agreed.contains(doc.versionId) {
            agreed.remove(doc.versionId)
        } else {
            agreed.insert(doc.versionId)
        }
    }

    /// Records every shown document: ticked ones as accepted, unticked
    /// (optional) ones as declined.
    func submit() async {
        guard ready, !busy, case .consent(let res) = state else { return }
        busy = true
        defer { busy = false }
        let decisions = documents.map {
            DecisionInput(document: $0.document, versionId: $0.versionId, sha256: $0.sha256,
                          action: agreed.contains($0.versionId) ? .accept : .decline)
        }
        // The gate or client may change while the answer is on its way; an
        // answer for the old one must not open the new one.
        let mine = generation
        let client = self.client
        let gate = self.gate
        func stale() -> Bool {
            mine != generation || client !== self.client || gate != self.gate || Task.isCancelled
        }
        do {
            let receipt = try await client.record(gate: gate, language: res.language, decisions: decisions, metadata: metadata)
            guard !stale() else { return }
            if let g = receipt.gate, g.gate != gate || g.customer != res.customer {
                await check() // the receipt is for another gate or customer: ask again
            } else if let g = receipt.gate, isAllowed(g) {
                setState(.allowed)
                onAllow?(g, receipt)
            } else if let g = receipt.gate, g.decision == .consentRequired {
                setState(.consent(g)) // a newer version appeared meanwhile
            } else {
                await check()
            }
        } catch {
            guard !stale() else { return }
            onError?(error)
            await check()
        }
    }

    /// The form's read and ticked boxes live only while the form is shown.
    private func setState(_ new: State) {
        if case .consent = new {} else {
            read = []
            agreed = []
            openDocument = nil
        }
        state = new
    }
}
