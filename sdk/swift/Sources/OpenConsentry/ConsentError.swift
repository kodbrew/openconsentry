import Foundation

/// Every error ``ConsentClient`` throws, except `CancellationError` when your
/// task is cancelled. Treat every error as "not allowed" (fail closed).
///
/// - The server answered: ``status`` is the HTTP status and ``code`` the
///   server's code, for example 409 `version_mismatch`, or `http_error` when
///   the answer had none. A redirect is never followed: it fails with its 3xx
///   status and `redirect`.
/// - No usable answer: ``status`` is 0 and ``code`` is `network` (no or a
///   dropped connection), `timeout`, `bad_response` (a success whose body is
///   not the expected JSON, or is larger than 16 MiB), `invalid_token` (a token
///   that is not a client token `oc_ct_…`), `invalid_base_url` or
///   `token_provider` (your token provider threw; see ``cause``).
/// - `consent_requires_explicit` (``requiresExplicitConsent``, with the keys in
///   ``documents``): the gate has pending documents that need explicit
///   consent, so a purchase button cannot accept them. ``ConsentClient/recordClickwrap(gate:actionLabel:surface:language:idempotencyKey:metadata:)``
///   throws it before sending anything, and the server answers it with 422.
public struct ConsentError: Error, Sendable, Equatable, LocalizedError, CustomStringConvertible {
    /// The HTTP status, or 0 when there was no usable answer.
    public let status: Int
    /// The server's error code, or one of the SDK's (see ``ConsentError``).
    public let code: String
    public let message: String
    public let details: [String: JSONValue]?
    /// The error behind this one: for `token_provider`, what your token provider threw.
    public let cause: (any Error)?

    public init(status: Int, code: String, message: String, details: [String: JSONValue]? = nil,
                cause: (any Error)? = nil) {
        self.status = status
        self.code = code
        self.message = message
        self.details = details
        self.cause = cause
    }

    /// Equal when status, code, message and details are; ``cause`` is not compared.
    public static func == (a: ConsentError, b: ConsentError) -> Bool {
        a.status == b.status && a.code == b.code && a.message == b.message && a.details == b.details
    }

    /// True for `consent_requires_explicit`: show ``documents`` with a consent
    /// form (for example `ConsentGate`), then check the gate again.
    public var requiresExplicitConsent: Bool { code == "consent_requires_explicit" }

    /// The keys in `details.documents`: for `consent_requires_explicit`, the
    /// documents that need explicit consent. Empty when there are none.
    public var documents: [String] {
        details?["documents"]?.arrayValue?.compactMap(\.stringValue) ?? []
    }

    public var errorDescription: String? { message }
    public var description: String { "ConsentError(\(status) \(code)): \(message)" }

    /// What ``ConsentClient/recordClickwrap(gate:actionLabel:surface:language:idempotencyKey:metadata:)``
    /// throws before sending, in the shape of the server's 422.
    static func requiresExplicit(_ documents: [String]) -> ConsentError {
        ConsentError(
            status: 422, code: "consent_requires_explicit",
            message: "OpenConsentry: \(documents.joined(separator: ", ")) need explicit consent and cannot be accepted with a purchase button",
            details: ["documents": .array(documents.map(JSONValue.string))])
    }

    /// An error without a usable answer (status 0).
    static func local(_ code: String, _ message: String) -> ConsentError {
        ConsentError(status: 0, code: code, message: "OpenConsentry: " + message)
    }
}
