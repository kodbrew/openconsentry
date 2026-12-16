import Foundation

/// Client for apps. It uses a short-lived client token your server issues with
/// the secret key (`POST /v1/client-tokens`); it can act for that one customer
/// only.
///
/// Every call fails closed: on any error it throws, and ``isAllowed(_:)`` is
/// false for anything but an explicit `allow`.
public final class ConsentClient: Sendable {
    private let base: String
    private let timeout: TimeInterval
    private let session: URLSession
    private let token: TokenSource

    /// - Parameters:
    ///   - baseURL: For example `https://consent.example.com`.
    ///   - token: A fixed client token.
    ///   - timeout: Timeout per attempt in seconds (default 5). A failed attempt is retried once.
    ///   - session: The URL session to use (default `.shared`).
    public convenience init(baseURL: URL, token: String, timeout: TimeInterval = 5, session: URLSession = .shared) {
        self.init(baseURL: baseURL, source: TokenSource(fixed: token), timeout: timeout, session: session)
    }

    /// - Parameters:
    ///   - baseURL: For example `https://consent.example.com`.
    ///   - tokenProvider: Fetches a fresh client token from your server. When the
    ///     server answers 401, the token is replaced once and the call retried.
    ///   - timeout: Timeout per attempt in seconds (default 5). A failed attempt is retried once.
    ///   - session: The URL session to use (default `.shared`).
    public convenience init(
        baseURL: URL,
        tokenProvider: @escaping @Sendable () async throws -> String,
        timeout: TimeInterval = 5,
        session: URLSession = .shared
    ) {
        self.init(baseURL: baseURL, source: TokenSource(provider: tokenProvider), timeout: timeout, session: session)
    }

    private init(baseURL: URL, source: TokenSource, timeout: TimeInterval, session: URLSession) {
        var b = baseURL.absoluteString
        while b.hasSuffix("/") { b.removeLast() }
        self.base = b
        self.token = source
        self.timeout = timeout
        self.session = session
    }

    /// Checks a gate for the token's customer. `language` picks the text's language (default: the workspace's).
    public func checkGate(_ gate: String, language: String? = nil) async throws -> GateResult {
        try await request("POST", "/v1/client/gates/\(encodeComponent(gate))/check", body: CheckBody(language: language ?? ""))
    }

    /// Records decisions. Without an idempotency key a random one is used, so the retry never records twice.
    public func record(
        gate: String? = nil,
        language: String? = nil,
        decisions: [DecisionInput],
        idempotencyKey: String? = nil,
        metadata: [String: JSONValue]? = nil
    ) async throws -> Receipt {
        try await request("POST", "/v1/client/consents", body: RecordBody(
            gate: gate, language: language, decisions: decisions,
            idempotencyKey: idempotencyKey ?? newKey(), metadata: metadata))
    }

    /// Withdraws the customer's acceptance of the version they last accepted.
    public func withdraw(document: String, idempotencyKey: String? = nil, metadata: [String: JSONValue]? = nil) async throws -> Receipt {
        try await request("POST", "/v1/client/consents/withdraw", body: WithdrawBody(
            document: document, idempotencyKey: idempotencyKey ?? newKey(), metadata: metadata))
    }

    /// Which version of each document the token's customer accepted (`GET /v1/client/status`).
    public func status() async throws -> JSONValue {
        try await request("GET", "/v1/client/status", body: Optional<CheckBody>.none)
    }

    // MARK: - Transport

    private func request<T: Decodable, B: Encodable>(_ method: String, _ path: String, body: B?) async throws -> T {
        let data = try body.map { try JSONEncoder().encode($0) }
        // One retry for a dropped connection, a timeout or an unavailable server.
        // Writes carry an idempotency key, so a retry never records twice.
        let answer: Data
        do {
            answer = try await once(method, path, data, retried: false)
        } catch {
            guard retryable(error) else { throw error }
            answer = try await once(method, path, data, retried: false)
        }
        return try JSONDecoder().decode(T.self, from: answer.isEmpty ? Data("{}".utf8) : answer)
    }

    private func once(_ method: String, _ path: String, _ body: Data?, retried: Bool) async throws -> Data {
        let (status, data) = try await withTimeout(timeout) { [self] in
            let bearer = try await token.get(fresh: retried)
            guard let url = URL(string: base + path) else { throw URLError(.badURL) }
            var req = URLRequest(url: url, timeoutInterval: timeout)
            req.httpMethod = method
            req.httpShouldHandleCookies = false
            req.setValue("Bearer \(bearer)", forHTTPHeaderField: "Authorization")
            if let body {
                req.setValue("application/json", forHTTPHeaderField: "Content-Type")
                req.httpBody = body
            }
            let (data, res) = try await session.data(for: req)
            guard let http = res as? HTTPURLResponse else { throw URLError(.badServerResponse) }
            return (http.statusCode, data)
        }
        if status == 401 && !retried && token.isProvider {
            return try await once(method, path, body, retried: true)
        }
        guard (200..<300).contains(status) else {
            let e = (try? JSONDecoder().decode(ErrorBody.self, from: data))?.error
            throw ConsentError(
                status: status,
                code: e?.code ?? "http_error",
                message: e?.message ?? HTTPURLResponse.localizedString(forStatusCode: status),
                details: e?.details)
        }
        return data
    }
}

/// Server errors worth one more try: 502, 503 and 504, a network error or a
/// timeout. Other answers, and a cancelled task, are final.
func retryable(_ error: Error) -> Bool {
    if let e = error as? ConsentError { return e.status == 502 || e.status == 503 || e.status == 504 }
    if error is CancellationError || Task.isCancelled { return false }
    if let e = error as? URLError, e.code == .cancelled { return false }
    return true // network error or timeout
}

/// A fixed token, or a provider whose last token is kept until the server refuses it.
private final class TokenSource: Sendable {
    private let fixed: String?
    private let provider: (@Sendable () async throws -> String)?
    private let cache = TokenCache()

    init(fixed: String) {
        self.fixed = fixed
        self.provider = nil
    }

    init(provider: @escaping @Sendable () async throws -> String) {
        self.fixed = nil
        self.provider = provider
    }

    var isProvider: Bool { provider != nil }

    func get(fresh: Bool) async throws -> String {
        if let fixed { return fixed }
        if !fresh, let t = await cache.value { return t }
        let t = try await provider!()
        await cache.set(t)
        return t
    }
}

private actor TokenCache {
    var value: String?
    func set(_ v: String) { value = v }
}

private func withTimeout<T: Sendable>(_ seconds: TimeInterval, _ op: @escaping @Sendable () async throws -> T) async throws -> T {
    try await withThrowingTaskGroup(of: T.self) { group in
        group.addTask { try await op() }
        group.addTask {
            try await Task.sleep(nanoseconds: UInt64(max(seconds, 0) * 1_000_000_000))
            throw URLError(.timedOut)
        }
        defer { group.cancelAll() }
        guard let first = try await group.next() else { throw CancellationError() }
        return first
    }
}

/// Like JavaScript's encodeURIComponent.
private func encodeComponent(_ s: String) -> String {
    var allowed = CharacterSet(charactersIn: "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789")
    allowed.insert(charactersIn: "-_.!~*'()")
    return s.addingPercentEncoding(withAllowedCharacters: allowed) ?? s
}

/// A random idempotency key. It only needs to be unique, not secret.
private func newKey() -> String { UUID().uuidString.lowercased() }

private struct CheckBody: Encodable {
    let language: String
}

private struct RecordBody: Encodable {
    let gate: String?
    let language: String?
    let decisions: [DecisionInput]
    let idempotencyKey: String
    let metadata: [String: JSONValue]?

    enum CodingKeys: String, CodingKey {
        case gate, language, decisions
        case idempotencyKey = "idempotency_key"
        case metadata
    }
}

private struct WithdrawBody: Encodable {
    let document: String
    let idempotencyKey: String
    let metadata: [String: JSONValue]?

    enum CodingKeys: String, CodingKey {
        case document
        case idempotencyKey = "idempotency_key"
        case metadata
    }
}

private struct ErrorBody: Decodable {
    struct Inner: Decodable {
        let code: String?
        let message: String?
        let details: [String: JSONValue]?
    }

    let error: Inner?
}
