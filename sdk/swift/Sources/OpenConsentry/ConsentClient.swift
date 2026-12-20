import Foundation

/// Client for apps. It uses a short-lived client token your server issues with
/// the secret key (`POST /v1/client-tokens`); it can act for that one customer
/// only.
///
/// Every call fails closed: on any error it throws a ``ConsentError``, and
/// ``isAllowed(_:)`` is false for anything but an explicit `allow`.
///
/// The base URL must use `https`. Plain `http` is refused unless the host is
/// `localhost`, `127.0.0.1` or `::1`, or you pass `allowInsecureHttp: true`.
public final class ConsentClient: Sendable {
    private let base: String
    /// Per request, in seconds.
    private let timeout: TimeInterval
    private let session: URLSession
    private let token: TokenSource

    private let opened = OpenedDocuments()

    /// - Parameters:
    ///   - baseURL: For example `https://consent.example.com`.
    ///   - token: A fixed client token (`oc_ct_…`).
    ///   - timeout: Timeout per attempt in seconds (default 5). A failed attempt is retried once.
    ///   - session: The URL session to use (default `.shared`).
    ///   - allowInsecureHttp: Allow a plain `http` URL for a host other than localhost.
    /// - Throws: ``ConsentError`` `invalid_base_url` for a plain `http` URL that is not allowed or any
    ///   other scheme, `invalid_token` for a token that is not a client token, such as a secret key.
    public convenience init(
        baseURL: URL,
        token: String,
        timeout: TimeInterval = 5,
        session: URLSession = .shared,
        allowInsecureHttp: Bool = false
    ) throws {
        try checkToken(token)
        try self.init(baseURL: baseURL, source: TokenSource(fixed: token), timeout: timeout, session: session,
                      allowInsecureHttp: allowInsecureHttp)
    }

    /// - Parameters:
    ///   - baseURL: For example `https://consent.example.com`.
    ///   - tokenProvider: Fetches a fresh client token (`oc_ct_…`) from your server. The token is
    ///     kept until the server answers 401; then it is replaced once and the call retried. Calls
    ///     that need a token at the same time share one provider call. A token that is not a client
    ///     token fails as ``ConsentError`` `invalid_token`. An error the provider throws fails as
    ///     ``ConsentError`` `token_provider` with the error as its ``ConsentError/cause``, except a
    ///     `URLError`, which is `network` or `timeout` and retried once like a request.
    ///   - timeout: Timeout per attempt in seconds (default 5). A failed attempt is retried once.
    ///   - tokenTimeout: Timeout of a provider call in seconds (default 5), apart from `timeout`. The
    ///     call is cancelled then and fails as ``ConsentError`` `timeout`.
    ///   - session: The URL session to use (default `.shared`).
    ///   - allowInsecureHttp: Allow a plain `http` URL for a host other than localhost.
    /// - Throws: ``ConsentError`` `invalid_base_url` for a plain `http` URL that is not allowed or any
    ///   other scheme.
    public convenience init(
        baseURL: URL,
        tokenProvider: @escaping @Sendable () async throws -> String,
        timeout: TimeInterval = 5,
        tokenTimeout: TimeInterval = 5,
        session: URLSession = .shared,
        allowInsecureHttp: Bool = false
    ) throws {
        try self.init(baseURL: baseURL, source: TokenSource(provider: tokenProvider, timeout: tokenTimeout),
                      timeout: timeout, session: session, allowInsecureHttp: allowInsecureHttp)
    }

    private init(baseURL: URL, source: TokenSource, timeout: TimeInterval, session: URLSession, allowInsecureHttp: Bool) throws {
        try checkBaseURL(baseURL, allowInsecureHttp: allowInsecureHttp)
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
    ///
    /// - Parameter presentation: How the decisions were asked for; nil (the default) for an explicit form,
    ///   and then no `presentation` is sent.
    public func record(
        gate: String? = nil,
        language: String? = nil,
        decisions: [DecisionInput],
        idempotencyKey: String? = nil,
        metadata: [String: JSONValue]? = nil,
        presentation: Presentation? = nil
    ) async throws -> Receipt {
        try await request("POST", "/v1/client/consents", body: RecordBody(
            gate: gate, language: language, decisions: decisions,
            idempotencyKey: idempotencyKey ?? newKey(), metadata: metadata, presentation: presentation))
    }

    /// Keys of the documents the person opened in this session, in the order
    /// first opened. The `OpenConsentryUI` reader (`openDocument`) adds a key
    /// once the document is on screen;
    /// ``recordClickwrap(gate:actionLabel:surface:language:idempotencyKey:metadata:)``
    /// sends the ones it records as `opened_documents`. It belongs to this
    /// client object only.
    public var openedDocuments: [String] { opened.keys }

    /// Notes that the person opened `document` (a key), for a reader you built yourself.
    public func markDocumentOpened(_ document: String) { opened.add(document) }

    /// Forgets the opened documents, for example when another person signs in on the same client.
    public func resetOpenedDocuments() { opened.reset() }

    /// Records acceptance of the gate's pending contracts and notices by a tap
    /// on a purchase button ("clickwrap"). Call it when the person taps the
    /// button, with the gate result whose documents your text listed.
    ///
    /// It sends a `presentation` with the button's label, the surface and, as
    /// `opened_documents`, those of these documents that are in
    /// ``openedDocuments``. With nothing to accept it sends nothing and returns
    /// an empty receipt.
    ///
    /// - Parameters:
    ///   - gate: The gate check whose documents were shown next to the button.
    ///   - actionLabel: The button's text, for example "Buy". At most 80 characters.
    ///   - surface: Where the button is, for example "paywall". At most 40 characters of a-z, 0-9, _ and -.
    ///   - language: Language of the texts shown; default the gate check's.
    /// - Throws: ``ConsentError`` `consent_requires_explicit`
    ///   (``ConsentError/requiresExplicitConsent``) when the gate also has
    ///   pending documents that need explicit consent. Nothing is sent; show
    ///   those with a consent form first. The server answers the same with 422
    ///   when its gate is newer than the result you pass.
    public func recordClickwrap(
        gate: GateResult,
        actionLabel: String,
        surface: String,
        language: String? = nil,
        idempotencyKey: String? = nil,
        metadata: [String: JSONValue]? = nil
    ) async throws -> Receipt {
        let explicit = explicitDocuments(gate)
        if !explicit.isEmpty { throw ConsentError.requiresExplicit(explicit.map(\.document)) }
        let docs = clickwrapDocuments(gate)
        if docs.isEmpty { return Receipt() }
        return try await record(
            gate: gate.gate.isEmpty ? nil : gate.gate,
            language: language ?? (gate.language.isEmpty ? nil : gate.language),
            decisions: docs.map {
                DecisionInput(document: $0.document, versionId: $0.versionId, sha256: $0.sha256, action: .accept)
            },
            idempotencyKey: idempotencyKey,
            metadata: metadata,
            presentation: Presentation(
                method: .clickwrap,
                actionLabel: actionLabel,
                surface: surface,
                // The server accepts only keys among the recorded documents.
                openedDocuments: docs.map(\.document).filter(Set(openedDocuments).contains)))
    }

    /// One document of the workspace with its text, as the person would read
    /// it, and the versions in effect (``ConsentDocument/versions``).
    ///
    /// - Parameters:
    ///   - key: The document's key, for example `"terms"`.
    ///   - version: A version number in effect (default: the current one); others answer 404 `not_found`.
    ///   - language: Language of the text (default: the workspace's).
    public func getDocument(_ key: String, version: Int? = nil, language: String? = nil) async throws -> ConsentDocument {
        var query: [String] = []
        if let version { query.append("version=\(version)") }
        if let language, !language.isEmpty { query.append("language=\(encodeComponent(language))") }
        let path = "/v1/client/documents/\(encodeComponent(key))" + (query.isEmpty ? "" : "?" + query.joined(separator: "&"))
        return try await request("GET", path, body: Optional<CheckBody>.none)
    }

    /// The document's public web page, or nil when its public link is off or the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL.
    public func documentUrl(_ key: String) async throws -> URL? {
        try await getDocument(key).publicUrl.flatMap(URL.init(string:))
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
        let answer = try await attempt(method, path, data, retry: true, refused: nil)
        do {
            return try JSONDecoder().decode(T.self, from: answer.isEmpty ? Data("{}".utf8) : answer)
        } catch {
            throw ConsentError.local("bad_response", "the answer could not be read (\(error))")
        }
    }

    /// Sends the request; with `retry`, at most once more: after a dropped connection, a timeout or a
    /// 502, 503 or 504, or, with a token provider, after a 401 with a new token. Writes carry an
    /// idempotency key, so a retry never records twice.
    ///
    /// - Parameter refused: A token the server refused, to be replaced.
    private func attempt(_ method: String, _ path: String, _ body: Data?, retry: Bool, refused: String?) async throws -> Data {
        var bearer = ""
        do {
            bearer = try await token.get(replacing: refused)
            return try await send(method, path, body, bearer: bearer)
        } catch let e as ConsentError where retry && e.status == 401 && token.isProvider {
            return try await attempt(method, path, body, retry: false, refused: bearer)
        } catch {
            guard retry, retryable(error), !Task.isCancelled else { throw error }
            return try await attempt(method, path, body, retry: false, refused: nil)
        }
    }

    /// One HTTP request within ``timeout``; any answer but a success throws.
    private func send(_ method: String, _ path: String, _ body: Data?, bearer: String) async throws -> Data {
        let (status, data) = try await withTimeout(timeout, "the server") { [self] in
            guard let url = URL(string: base + path) else { throw ConsentError.local("invalid_base_url", "bad URL \(base + path)") }
            var req = URLRequest(url: url, timeoutInterval: timeout)
            req.httpMethod = method
            req.httpShouldHandleCookies = false
            req.setValue("Bearer \(bearer)", forHTTPHeaderField: "Authorization")
            req.setValue(userAgent, forHTTPHeaderField: "User-Agent")
            if let body {
                req.setValue("application/json", forHTTPHeaderField: "Content-Type")
                req.httpBody = body
            }
            do {
                let (bytes, res) = try await session.bytes(for: req, delegate: NoRedirects.shared)
                guard let http = res as? HTTPURLResponse else { throw ConsentError.local("bad_response", "not an HTTP answer") }
                return (http.statusCode, try await readLimited(bytes, expected: res.expectedContentLength))
            } catch let e as URLError {
                throw transportError(e)
            }
        }
        if (300..<400).contains(status) {
            throw ConsentError(status: status, code: "redirect",
                               message: "OpenConsentry: the server answered \(status), a redirect, which is never followed")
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

/// Refuses every redirect, like the Kotlin client: it would carry the token
/// to another URL. The 3xx answer is returned instead and fails as a
/// ``ConsentError`` `redirect`, which is not retried.
private final class NoRedirects: NSObject, URLSessionTaskDelegate, Sendable {
    static let shared = NoRedirects()

    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest) async -> URLRequest? {
        nil
    }
}

/// The largest response body read, like the Kotlin client.
let maxBodyBytes = 16 << 20

/// Reads a body of at most ``maxBodyBytes``; a larger one fails as `bad_response`.
private func readLimited(_ bytes: URLSession.AsyncBytes, expected: Int64) async throws -> Data {
    let tooLarge = ConsentError.local("bad_response", "response larger than \(maxBodyBytes) bytes")
    if expected > Int64(maxBodyBytes) { throw tooLarge }
    var data = Data()
    if expected > 0 { data.reserveCapacity(Int(expected)) }
    for try await byte in bytes {
        if data.count >= maxBodyBytes { throw tooLarge }
        data.append(byte)
    }
    return data
}

private let loopbackHosts: Set<String> = ["localhost", "127.0.0.1", "::1", "[::1]"]

/// Accepts https, and plain http only for a loopback host or with the opt-in,
/// so a token never crosses the network in cleartext by mistake.
func checkBaseURL(_ url: URL, allowInsecureHttp: Bool) throws {
    let scheme = url.scheme?.lowercased()
    let host = url.host?.lowercased() ?? ""
    guard (scheme == "https" || scheme == "http") && !host.isEmpty else {
        throw ConsentError.local("invalid_base_url", "baseURL must be an http(s) URL with a host, got \(url.absoluteString)")
    }
    guard scheme == "https" || allowInsecureHttp || loopbackHosts.contains(host) else {
        throw ConsentError.local("invalid_base_url", "baseURL must use https (got \(url.absoluteString)); "
            + "plain http is allowed only for localhost, 127.0.0.1 and ::1, or with allowInsecureHttp: true")
    }
}

/// Errors worth one more try: 502, 503 and 504, a network error and a
/// timeout. Other answers (a redirect, a bad response), a cancelled task and
/// anything else thrown, such as an error of the token provider, are final.
func retryable(_ error: Error) -> Bool {
    guard let e = error as? ConsentError else { return false }
    return e.status == 502 || e.status == 503 || e.status == 504
        || (e.status == 0 && (e.code == "network" || e.code == "timeout"))
}

/// A `URLError` as a ``ConsentError`` `network` or `timeout`; a cancelled request as `CancellationError`.
func transportError(_ e: URLError) -> Error {
    switch e.code {
    case .cancelled: return CancellationError()
    case .timedOut: return ConsentError.local("timeout", "the request timed out")
    default: return ConsentError.local("network", e.localizedDescription)
    }
}

/// The keys of opened documents, in the order first opened; safe from any thread.
private final class OpenedDocuments: @unchecked Sendable {
    private let lock = NSLock()
    private var list: [String] = []

    var keys: [String] {
        lock.lock(); defer { lock.unlock() }
        return list
    }

    func add(_ key: String) {
        lock.lock(); defer { lock.unlock() }
        if !list.contains(key) { list.append(key) }
    }

    func reset() {
        lock.lock(); defer { lock.unlock() }
        list = []
    }
}

/// Refuses anything but a client token, so a secret key (`oc_live_`, `oc_test_`, `oc_mgmt_`) is caught
/// before it is sent. The message never contains the token.
func checkToken(_ token: String) throws {
    guard token.hasPrefix("oc_ct_") else {
        throw ConsentError.local("invalid_token", "the token is not a client token (oc_ct_…); "
            + "never put a secret key in an app, have your backend issue a client token")
    }
}

/// A fixed token, or a provider whose last token is kept until the server refuses it. Callers that
/// need a new token at the same time share one provider call.
private actor TokenSource {
    private let fixed: String?
    private let provider: (@Sendable () async throws -> String)?
    private let timeout: TimeInterval
    private var current: String?
    private var pending: Task<String, Error>?

    init(fixed: String) {
        self.fixed = fixed
        self.provider = nil
        self.timeout = 0
    }

    init(provider: @escaping @Sendable () async throws -> String, timeout: TimeInterval) {
        self.fixed = nil
        self.provider = provider
        self.timeout = timeout
    }

    nonisolated var isProvider: Bool { fixed == nil }

    /// The token to send. With `refused`, a token the server refused, a new one is fetched, unless
    /// another call has replaced it already.
    ///
    /// The provider call is shared and runs in its own task, so a caller whose task is cancelled
    /// stops waiting at once (`CancellationError`) while the call goes on for the others.
    func get(replacing refused: String?) async throws -> String {
        guard let provider else { return fixed ?? "" }
        if let current, current != refused { return current }
        if let pending { return try await valueOrCancel(pending) }
        let timeout = self.timeout
        let call = Task {
            defer { self.pending = nil }
            let token = try await fetchToken(provider, timeout: timeout)
            self.current = token
            return token
        }
        pending = call
        return try await valueOrCancel(call)
    }
}

/// One provider call within `timeout`. Whatever it throws becomes a ``ConsentError``: a `URLError`
/// is `network` or `timeout` (retried once), anything else `token_provider` with the error as cause.
private func fetchToken(_ provider: @escaping @Sendable () async throws -> String, timeout: TimeInterval) async throws -> String {
    let token: String
    do {
        token = try await withTimeout(timeout, "the token provider") { try await provider() }
    } catch let e as ConsentError {
        throw e
    } catch let e as URLError where e.code != .cancelled {
        throw transportError(e)
    } catch {
        throw ConsentError(status: 0, code: "token_provider",
                           message: "OpenConsentry: the token provider failed: \(error)", cause: error)
    }
    try checkToken(token)
    return token
}

/// The value of a shared `task`. When the calling task is cancelled it throws `CancellationError`
/// at once, without cancelling `task`, which others may still wait for. (`task.value` alone would
/// wait until `task` ends.)
private func valueOrCancel<T: Sendable>(_ task: Task<T, Error>) async throws -> T {
    let once = ResumeOnce<T>()
    return try await withTaskCancellationHandler {
        try await withCheckedThrowingContinuation { continuation in
            once.set(continuation)
            Task { once.resume(with: await task.result) }
        }
    } onCancel: {
        once.resume(with: .failure(CancellationError()))
    }
}

/// Resumes a continuation with the first result it gets, even one that comes before the
/// continuation is set.
private final class ResumeOnce<T: Sendable>: @unchecked Sendable {
    private let lock = NSLock()
    private var continuation: CheckedContinuation<T, Error>?
    private var result: Result<T, Error>?

    func set(_ c: CheckedContinuation<T, Error>) {
        lock.lock()
        if let result {
            lock.unlock()
            c.resume(with: result)
            return
        }
        continuation = c
        lock.unlock()
    }

    func resume(with r: Result<T, Error>) {
        lock.lock()
        guard result == nil else { lock.unlock(); return }
        result = r
        let c = continuation
        continuation = nil
        lock.unlock()
        c?.resume(with: r)
    }
}

/// Runs `op`, cancelling it after `seconds`: then it fails as ``ConsentError`` `timeout`.
private func withTimeout<T: Sendable>(_ seconds: TimeInterval, _ what: String,
                                      _ op: @escaping @Sendable () async throws -> T) async throws -> T {
    try await withThrowingTaskGroup(of: T.self) { group in
        group.addTask { try await op() }
        group.addTask {
            try await Task.sleep(nanoseconds: UInt64(max(seconds, 0) * 1_000_000_000))
            throw ConsentError.local("timeout", "\(what) gave no answer within \(seconds) s")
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

/// Sent as the User-Agent: `openconsentry-swift/<version>`. A test keeps it equal to the newest
/// version in CHANGELOG.md, which the release adds.
let sdkVersion = "0.1.0"
private let userAgent = "openconsentry-swift/\(sdkVersion)"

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
    let presentation: Presentation?

    enum CodingKeys: String, CodingKey {
        case gate, language, decisions
        case idempotencyKey = "idempotency_key"
        case metadata, presentation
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
