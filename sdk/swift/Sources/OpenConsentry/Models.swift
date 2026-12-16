import Foundation

/// The answer of a gate: `allow` or `consent_required`.
///
/// A value the SDK does not know still decodes, and is never `allow`.
public struct Decision: RawRepresentable, Hashable, Codable, Sendable, CustomStringConvertible {
    public let rawValue: String
    public init(rawValue: String) { self.rawValue = rawValue }

    public static let allow = Decision(rawValue: "allow")
    public static let consentRequired = Decision(rawValue: "consent_required")

    public init(from decoder: Decoder) throws {
        rawValue = try decoder.singleValueContainer().decode(String.self)
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        try c.encode(rawValue)
    }

    public var description: String { rawValue }
}

/// A document version as shown to the person.
public struct ConsentDocument: Codable, Hashable, Sendable {
    public var document: String
    public var documentId: String
    public var name: String
    public var kind: String
    public var required: Bool
    /// One of `missing`, `outdated`, `accepted`, `declined` or `withdrawn`.
    public var status: String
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

    enum CodingKeys: String, CodingKey {
        case document
        case documentId = "document_id"
        case name, kind, required, status
        case versionId = "version_id"
        case version
        case effectiveAt = "effective_at"
        case publishedAt = "published_at"
        case backdated, language, title
        case bodyHtml = "body_html"
        case sha256
        case acceptedVersion = "accepted_version"
    }
}

/// The answer to a gate check.
public struct GateResult: Codable, Hashable, Sendable {
    public var decision: Decision
    public var gate: String
    public var customer: String
    /// `live` or `test`.
    public var mode: String
    public var language: String
    public var pending: [ConsentDocument]
    public var optionalPending: [ConsentDocument]
    public var documents: [ConsentDocument]
    /// RFC 3339.
    public var checkedAt: String

    enum CodingKeys: String, CodingKey {
        case decision, gate, customer, mode, language, pending
        case optionalPending = "optional_pending"
        case documents
        case checkedAt = "checked_at"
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

/// The result of recording or withdrawing.
public struct Receipt: Codable, Hashable, Sendable {
    public struct Event: Codable, Hashable, Sendable {
        public var id: String
        public var seq: Int64
        public var document: String
        public var version: Int
        public var action: String
    }

    public var events: [Event]
    /// True when the same idempotency key was used before; this is the first receipt.
    public var replayed: Bool
    /// The gate after recording, present when a gate was given.
    public var gate: GateResult?
}

/// True only for a successful check that answered allow.
///
/// Fail closed: treat any error, timeout or other answer as "not allowed".
public func isAllowed(_ res: GateResult?) -> Bool {
    res?.decision == .allow
}
