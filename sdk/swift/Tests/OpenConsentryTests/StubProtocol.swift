import Foundation

/// A URLProtocol that answers from a handler instead of the network.
final class StubProtocol: URLProtocol, @unchecked Sendable {
    enum Answer {
        case respond(Int, String)
        case fail(URLError)
        /// Never answers (until the request is cancelled).
        case hang
        /// Answers after a delay, off the loading thread.
        case delayed(TimeInterval, Int, String)
        /// Redirects to a URL with the given 3xx status.
        case redirect(Int, String)
    }

    struct Seen {
        let request: URLRequest
        let body: Data?

        var json: [String: Any]? {
            body.flatMap { try? JSONSerialization.jsonObject(with: $0) as? [String: Any] }
        }
    }

    private static let lock = NSLock()
    private static var handler: (Seen) -> Answer = { _ in .respond(500, "") }
    private static var seen: [Seen] = []

    static func set(_ h: @escaping (Seen) -> Answer) {
        lock.lock(); defer { lock.unlock() }
        handler = h
        seen = []
    }

    static var requests: [Seen] {
        lock.lock(); defer { lock.unlock() }
        return seen
    }

    static func session() -> URLSession {
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [StubProtocol.self]
        return URLSession(configuration: config)
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let s = Seen(request: request, body: request.httpBody ?? request.httpBodyStream.map(Self.read))
        Self.lock.lock()
        Self.seen.append(s)
        let h = Self.handler
        Self.lock.unlock()
        switch h(s) {
        case .respond(let status, let body):
            let res = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: "HTTP/1.1",
                                      headerFields: ["Content-Type": "application/json"])!
            client?.urlProtocol(self, didReceive: res, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data(body.utf8))
            client?.urlProtocolDidFinishLoading(self)
        case .fail(let e):
            client?.urlProtocol(self, didFailWithError: e)
        case .redirect(let status, let location):
            let res = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: "HTTP/1.1",
                                      headerFields: ["Location": location])!
            client?.urlProtocol(self, wasRedirectedTo: URLRequest(url: URL(string: location)!), redirectResponse: res)
            // Reached only when the redirect is refused: the 3xx is the answer.
            client?.urlProtocol(self, didReceive: res, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data())
            client?.urlProtocolDidFinishLoading(self)
        case .hang:
            break
        case .delayed(let seconds, let status, let body):
            let request = self.request
            DispatchQueue.global().asyncAfter(deadline: .now() + seconds) { [self] in
                let res = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: "HTTP/1.1",
                                          headerFields: ["Content-Type": "application/json"])!
                client?.urlProtocol(self, didReceive: res, cacheStoragePolicy: .notAllowed)
                client?.urlProtocol(self, didLoad: Data(body.utf8))
                client?.urlProtocolDidFinishLoading(self)
            }
        }
    }

    override func stopLoading() {}

    private static func read(_ stream: InputStream) -> Data {
        stream.open()
        defer { stream.close() }
        var data = Data()
        var buf = [UInt8](repeating: 0, count: 4096)
        while stream.hasBytesAvailable {
            let n = stream.read(&buf, maxLength: buf.count)
            if n <= 0 { break }
            data.append(buf, count: n)
        }
        return data
    }
}

enum Fixtures {
    static func doc(_ key: String, version: String, required: Bool = true, category: String? = nil) -> String {
        let c = category.map { "\"category\":\"\($0)\"," } ?? ""
        return """
        {"document":"\(key)","document_id":"d-\(key)","name":"\(key) name","kind":"terms",\(c)"required":\(required),
         "status":"missing","version_id":"\(version)","version":2,"effective_at":"2026-01-01T00:00:00Z",
         "published_at":"2026-01-01T00:00:00Z","backdated":false,"language":"en","title":"\(key) title",
         "body_html":"<p>text</p>","sha256":"sha-\(version)","accepted_version":1}
        """
    }

    /// `extra` adds fields, for example `"require_scroll_to_end":true`.
    static func gate(_ decision: String, pending: [String] = [], optional: [String] = [], gate: String = "signup",
                     language: String = "en", extra: String = "") -> String {
        """
        {"decision":"\(decision)","gate":"\(gate)","customer":"user-42","mode":"test","language":"\(language)",
         "pending":[\(pending.joined(separator: ","))],"optional_pending":[\(optional.joined(separator: ","))],
         "documents":[],"checked_at":"2026-01-02T00:00:00Z"\(extra.isEmpty ? "" : "," + extra)}
        """
    }

    static let allow = gate("allow")

    /// A single document as `GET /v1/client/documents/{key}` returns it.
    static let document = """
        {"document":"terms","document_id":"d1","name":"Terms","kind":"terms","category":"contract","required":false,
         "status":"","version_id":"v3","version":3,"effective_at":"2026-12-01T10:00:00Z",
         "published_at":"2026-12-01T09:00:00Z","backdated":false,"language":"en","title":"Terms of use",
         "body_html":"<p>Hi</p>","sha256":"abc","public_url":"https://consent.example.com/doc/d_abc",
         "versions":[{"version":3,"effective_at":"2026-12-01T10:00:00Z","languages":["en","tr"]},
                     {"version":2,"effective_at":"2026-06-01T10:00:00Z","languages":["en"]}]}
        """

    static func receipt(gate: String? = nil) -> String {
        let g = gate.map { ",\"gate\":\($0)" } ?? ""
        return #"{"events":[{"id":"e1","seq":7,"document":"terms","version":2,"action":"accepted","hash":"x"}],"replayed":false"# + g + "}"
    }
}
