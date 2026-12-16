import Foundation

/// An error answer from the server, for example 409 `version_mismatch`.
///
/// Network errors and timeouts are thrown as `URLError`. Treat every error as
/// "not allowed" (fail closed).
public struct ConsentError: Error, Sendable, Equatable, LocalizedError, CustomStringConvertible {
    /// The HTTP status.
    public let status: Int
    /// The server's error code, or `http_error` when the body had none.
    public let code: String
    public let message: String
    public let details: [String: JSONValue]?

    public init(status: Int, code: String, message: String, details: [String: JSONValue]? = nil) {
        self.status = status
        self.code = code
        self.message = message
        self.details = details
    }

    public var errorDescription: String? { message }
    public var description: String { "ConsentError(\(status) \(code)): \(message)" }
}
