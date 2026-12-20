import Foundation

/// The answer of a gate: `allow` or `consent_required`.
///
/// A value the SDK does not know still decodes, and is never `allow`.
public struct Decision: RawRepresentable, Hashable, Codable, Sendable, CustomStringConvertible {
    public let rawValue: String
    public init(rawValue: String) { self.rawValue = rawValue }

    public static let allow = Decision(rawValue: "allow")
    public static let consentRequired = Decision(rawValue: "consent_required")

    public var description: String { rawValue }
}

/// What a document asks of the person, which decides how it may be accepted.
///
/// A value the SDK does not know still decodes, and counts as consent.
public struct DocumentCategory: RawRepresentable, Hashable, Codable, Sendable, CustomStringConvertible {
    public let rawValue: String
    public init(rawValue: String) { self.rawValue = rawValue }

    /// Explicit consent (for example marketing). Never accepted with a purchase button.
    public static let consent = DocumentCategory(rawValue: "consent")
    /// A contract, such as terms of use. May be accepted with a purchase button.
    public static let contract = DocumentCategory(rawValue: "contract")
    /// A notice, such as a privacy notice. Acknowledged, and may be shown with a purchase button.
    public static let notice = DocumentCategory(rawValue: "notice")

    /// True for a contract or a notice: ``ConsentClient/recordClickwrap(gate:actionLabel:surface:language:idempotencyKey:metadata:)``
    /// may accept it.
    public var allowsClickwrap: Bool { self == .contract || self == .notice }

    public var description: String { rawValue }
}

/// A document version as shown to the person.
public struct ConsentDocument: Codable, Hashable, Sendable {
    /// Where the person stands with the document: `missing`, `outdated`, `accepted`, `declined` or
    /// `withdrawn`. A value the SDK does not know still decodes.
    public struct Status: RawRepresentable, Hashable, Codable, Sendable, CustomStringConvertible {
        public let rawValue: String
        public init(rawValue: String) { self.rawValue = rawValue }

        /// Never decided.
        public static let missing = Status(rawValue: "missing")
        /// An earlier version was accepted.
        public static let outdated = Status(rawValue: "outdated")
        public static let accepted = Status(rawValue: "accepted")
        public static let declined = Status(rawValue: "declined")
        public static let withdrawn = Status(rawValue: "withdrawn")

        public var description: String { rawValue }
    }

    public var document: String
    public var documentId: String
    public var name: String
    public var kind: String
    /// ``DocumentCategory/consent``, ``DocumentCategory/contract`` or ``DocumentCategory/notice``:
    /// whether the document may be accepted with a purchase button. Only contracts and notices may.
    /// A server that sends none means consent.
    public var category: DocumentCategory
    public var required: Bool
    public var status: Status
    public var versionId: String
    public var version: Int
    /// When the version took effect, RFC 3339.
    public var effectiveAt: String?
    /// When the version was published, by the server clock. RFC 3339.
    public var publishedAt: String?
    /// True when `effectiveAt` is more than a minute before `publishedAt`: the text of an earlier system.
    public var backdated: Bool
    public var language: String
    public var title: String
    /// HTML sanitized by the server.
    public var bodyHtml: String?
    public var sha256: String
    public var acceptedVersion: Int?
    /// The document's public web page, or nil when its public link is off or the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL.
    public var publicUrl: String?
    /// The versions in effect, newest first; present only on ``ConsentClient/getDocument(_:version:language:)``.
    public var versions: [DocumentVersion]?
    /// The workspace's appearance; present only on ``ConsentClient/getDocument(_:version:language:)``.
    public var theme: WorkspaceTheme?

    enum CodingKeys: String, CodingKey {
        case document
        case documentId = "document_id"
        case name, kind, category, required, status
        case versionId = "version_id"
        case version
        case effectiveAt = "effective_at"
        case publishedAt = "published_at"
        case backdated, language, title
        case bodyHtml = "body_html"
        case sha256
        case acceptedVersion = "accepted_version"
        case publicUrl = "public_url"
        case versions, theme
    }

    /// A document as the server would send it, for previews and tests; the client decodes the real ones.
    public init(document: String, documentId: String = "", name: String = "", kind: String = "",
                category: DocumentCategory = .consent, required: Bool = true, status: Status = .missing,
                versionId: String, version: Int = 1, effectiveAt: String? = nil, publishedAt: String? = nil,
                backdated: Bool = false, language: String = "", title: String, bodyHtml: String? = nil,
                sha256: String = "", acceptedVersion: Int? = nil, publicUrl: String? = nil,
                versions: [DocumentVersion]? = nil, theme: WorkspaceTheme? = nil) {
        self.document = document
        self.documentId = documentId
        self.name = name
        self.kind = kind
        self.category = category
        self.required = required
        self.status = status
        self.versionId = versionId
        self.version = version
        self.effectiveAt = effectiveAt
        self.publishedAt = publishedAt
        self.backdated = backdated
        self.language = language
        self.title = title
        self.bodyHtml = bodyHtml
        self.sha256 = sha256
        self.acceptedVersion = acceptedVersion
        self.publicUrl = publicUrl
        self.versions = versions
        self.theme = theme
    }
}

extension ConsentDocument {
    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        document = try c.decode(String.self, forKey: .document)
        documentId = try c.decode(String.self, forKey: .documentId)
        name = try c.decode(String.self, forKey: .name)
        kind = try c.decode(String.self, forKey: .kind)
        category = try c.decodeIfPresent(DocumentCategory.self, forKey: .category) ?? .consent
        required = try c.decode(Bool.self, forKey: .required)
        status = try c.decode(Status.self, forKey: .status)
        versionId = try c.decode(String.self, forKey: .versionId)
        version = try c.decode(Int.self, forKey: .version)
        effectiveAt = try c.decodeIfPresent(String.self, forKey: .effectiveAt)
        publishedAt = try c.decodeIfPresent(String.self, forKey: .publishedAt)
        backdated = try c.decode(Bool.self, forKey: .backdated)
        language = try c.decode(String.self, forKey: .language)
        title = try c.decode(String.self, forKey: .title)
        bodyHtml = try c.decodeIfPresent(String.self, forKey: .bodyHtml)
        sha256 = try c.decode(String.self, forKey: .sha256)
        acceptedVersion = try c.decodeIfPresent(Int.self, forKey: .acceptedVersion)
        publicUrl = try c.decodeIfPresent(String.self, forKey: .publicUrl)
        versions = try c.decodeIfPresent([DocumentVersion].self, forKey: .versions)
        theme = try? c.decodeIfPresent(WorkspaceTheme.self, forKey: .theme)
    }
}

/// One version of a document that is in effect, and its languages.
public struct DocumentVersion: Codable, Hashable, Sendable {
    public var version: Int
    /// When the version took effect, RFC 3339.
    public var effectiveAt: String?
    public var languages: [String]

    public init(version: Int, effectiveAt: String? = nil, languages: [String] = []) {
        self.version = version
        self.effectiveAt = effectiveAt
        self.languages = languages
    }

    enum CodingKeys: String, CodingKey {
        case version
        case effectiveAt = "effective_at"
        case languages
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        version = try c.decode(Int.self, forKey: .version)
        effectiveAt = try c.decodeIfPresent(String.self, forKey: .effectiveAt)
        languages = try c.decodeIfPresent([String].self, forKey: .languages) ?? []
    }
}

/// The answer to a gate check.
public struct GateResult: Codable, Hashable, Sendable {
    /// The client token's mode: `live` or `test`. A value the SDK does not know still decodes.
    public struct Mode: RawRepresentable, Hashable, Codable, Sendable, CustomStringConvertible {
        public let rawValue: String
        public init(rawValue: String) { self.rawValue = rawValue }

        public static let live = Mode(rawValue: "live")
        public static let test = Mode(rawValue: "test")

        public var description: String { rawValue }
    }

    public var decision: Decision
    public var gate: String
    public var customer: String
    public var mode: Mode
    public var language: String
    public var pending: [ConsentDocument]
    public var optionalPending: [ConsentDocument]
    public var documents: [ConsentDocument]
    /// RFC 3339.
    public var checkedAt: String
    /// The workspace's appearance (only the values set in the panel), or nil from an older server.
    public var theme: WorkspaceTheme?
    /// The gate's setting: a document's box unlocks only once its text was scrolled to the end.
    /// False when the server sends none.
    public var requireScrollToEnd: Bool

    enum CodingKeys: String, CodingKey {
        case decision, gate, customer, mode, language, pending
        case optionalPending = "optional_pending"
        case documents
        case checkedAt = "checked_at"
        case theme
        case requireScrollToEnd = "require_scroll_to_end"
    }

    /// A gate result as the server would send it, for previews and tests; the client decodes the real ones.
    public init(decision: Decision, gate: String = "", customer: String = "", mode: Mode = .test, language: String = "",
                pending: [ConsentDocument] = [], optionalPending: [ConsentDocument] = [],
                documents: [ConsentDocument] = [], checkedAt: String = "", theme: WorkspaceTheme? = nil,
                requireScrollToEnd: Bool = false) {
        self.decision = decision
        self.gate = gate
        self.customer = customer
        self.mode = mode
        self.language = language
        self.pending = pending
        self.optionalPending = optionalPending
        self.documents = documents
        self.checkedAt = checkedAt
        self.theme = theme
        self.requireScrollToEnd = requireScrollToEnd
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        decision = try c.decode(Decision.self, forKey: .decision)
        gate = try c.decode(String.self, forKey: .gate)
        customer = try c.decode(String.self, forKey: .customer)
        mode = try c.decode(Mode.self, forKey: .mode)
        language = try c.decode(String.self, forKey: .language)
        pending = try c.decode([ConsentDocument].self, forKey: .pending)
        optionalPending = try c.decode([ConsentDocument].self, forKey: .optionalPending)
        documents = try c.decode([ConsentDocument].self, forKey: .documents)
        checkedAt = try c.decode(String.self, forKey: .checkedAt)
        theme = try? c.decodeIfPresent(WorkspaceTheme.self, forKey: .theme)
        requireScrollToEnd = (try? c.decodeIfPresent(Bool.self, forKey: .requireScrollToEnd)) ?? false
    }
}

/// One decision to record: the document and the exact version the person was shown.
public struct DecisionInput: Codable, Hashable, Sendable {
    public enum Action: String, Codable, Sendable {
        case accept
        case decline
    }

    public var document: String
    public var versionId: String
    public var sha256: String
    public var action: Action

    public init(document: String, versionId: String, sha256: String, action: Action) {
        self.document = document
        self.versionId = versionId
        self.sha256 = sha256
        self.action = action
    }

    enum CodingKeys: String, CodingKey {
        case document
        case versionId = "version_id"
        case sha256, action
    }
}

/// How the decisions were asked for, sent with a recording. The consent gate
/// sends an explicit one with the documents opened and read to the end;
/// ``ConsentClient/recordClickwrap(gate:actionLabel:surface:language:idempotencyKey:metadata:)``
/// fills it in for a purchase button.
public struct Presentation: Codable, Hashable, Sendable {
    public enum Method: String, Codable, Sendable {
        /// The person decided about each document itself.
        case explicit
        /// The person accepted the documents with the button that completes an action, such as "Buy".
        case clickwrap
    }

    public var method: Method
    /// The button's text, for example "Buy". At most 80 characters.
    public var actionLabel: String?
    /// Where the button is, for example "paywall". At most 40 characters of a-z, 0-9, _ and -.
    public var surface: String?
    /// Keys of the documents the person opened. Always sent, empty when none.
    public var openedDocuments: [String]
    /// Keys of this recording's documents whose reader reached the end; a subset of
    /// ``openedDocuments``. Nil: not sent.
    public var scrolledDocuments: [String]?
    /// Whether this screen required reading to the end before a box unlocked. Nil: not sent.
    public var scrollRequired: Bool?

    public init(method: Method, actionLabel: String? = nil, surface: String? = nil, openedDocuments: [String] = [],
                scrolledDocuments: [String]? = nil, scrollRequired: Bool? = nil) {
        self.method = method
        self.actionLabel = actionLabel
        self.surface = surface
        self.openedDocuments = openedDocuments
        self.scrolledDocuments = scrolledDocuments
        self.scrollRequired = scrollRequired
    }

    enum CodingKeys: String, CodingKey {
        case method
        case actionLabel = "action_label"
        case surface
        case openedDocuments = "opened_documents"
        case scrolledDocuments = "scrolled_documents"
        case scrollRequired = "scroll_required"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        method = try c.decode(Method.self, forKey: .method)
        actionLabel = try c.decodeIfPresent(String.self, forKey: .actionLabel)
        surface = try c.decodeIfPresent(String.self, forKey: .surface)
        openedDocuments = try c.decodeIfPresent([String].self, forKey: .openedDocuments) ?? []
        scrolledDocuments = try c.decodeIfPresent([String].self, forKey: .scrolledDocuments)
        scrollRequired = try c.decodeIfPresent(Bool.self, forKey: .scrollRequired)
    }
}

/// The result of recording or withdrawing.
public struct Receipt: Codable, Hashable, Sendable {
    public struct Event: Codable, Hashable, Sendable {
        /// What the event recorded: `accepted`, `declined` or `withdrawn`. A value the SDK does not know
        /// still decodes.
        public struct Action: RawRepresentable, Hashable, Codable, Sendable, CustomStringConvertible {
            public let rawValue: String
            public init(rawValue: String) { self.rawValue = rawValue }

            public static let accepted = Action(rawValue: "accepted")
            public static let declined = Action(rawValue: "declined")
            public static let withdrawn = Action(rawValue: "withdrawn")

            public var description: String { rawValue }
        }

        public var id: String
        public var seq: Int64
        public var document: String
        public var version: Int
        public var action: Action

        public init(id: String, seq: Int64, document: String, version: Int, action: Action) {
            self.id = id
            self.seq = seq
            self.document = document
            self.version = version
            self.action = action
        }
    }

    public var events: [Event]
    /// True when the same idempotency key was used before; this is the first receipt.
    public var replayed: Bool
    /// The gate after recording, present when a gate was given.
    public var gate: GateResult?

    public init(events: [Event] = [], replayed: Bool = false, gate: GateResult? = nil) {
        self.events = events
        self.replayed = replayed
        self.gate = gate
    }
}

/// True only for a successful check that answered allow.
///
/// Fail closed: treat any error, timeout or other answer as "not allowed".
public func isAllowed(_ res: GateResult?) -> Bool {
    res?.decision == .allow
}

/// The gate's required, pending documents that a purchase button may accept:
/// its contracts and notices. List these next to the button, and
/// ``ConsentClient/recordClickwrap(gate:actionLabel:surface:language:idempotencyKey:metadata:)``
/// accepts them. Optional documents are never included.
public func clickwrapDocuments(_ res: GateResult?) -> [ConsentDocument] {
    (res?.pending ?? []).filter { $0.category.allowsClickwrap }
}

/// The gate's required, pending documents that need explicit consent, so a
/// purchase button can never accept them. Show them with a consent form first,
/// for example `ConsentGate`.
public func explicitDocuments(_ res: GateResult?) -> [ConsentDocument] {
    (res?.pending ?? []).filter { !$0.category.allowsClickwrap }
}
