import Foundation
import XCTest
@testable import OpenConsentry

final class ClientTests: XCTestCase {
    let base = URL(string: "https://consent.example.com/")!

    func client(token: String = "oc_ct_fixed", timeout: TimeInterval = 5) -> ConsentClient {
        try! ConsentClient(baseURL: base, token: token, timeout: timeout, session: StubProtocol.session())
    }

    func testCheckGateRequestShapeAndDecoding() async throws {
        StubProtocol.set { _ in .respond(200, Fixtures.gate("consent_required", pending: [Fixtures.doc("terms", version: "v2")])) }
        let res = try await client().checkGate("sign up/ü", language: "tr")

        let r = try XCTUnwrap(StubProtocol.requests.first)
        XCTAssertEqual(r.request.httpMethod, "POST")
        XCTAssertEqual(r.request.url?.absoluteString, "https://consent.example.com/v1/client/gates/sign%20up%2F%C3%BC/check")
        XCTAssertEqual(r.request.value(forHTTPHeaderField: "Authorization"), "Bearer oc_ct_fixed")
        XCTAssertEqual(r.request.value(forHTTPHeaderField: "Content-Type"), "application/json")
        XCTAssertEqual(r.json as NSDictionary?, ["language": "tr"])

        XCTAssertEqual(res.decision, .consentRequired)
        XCTAssertFalse(isAllowed(res))
        XCTAssertEqual(res.customer, "user-42")
        XCTAssertEqual(res.mode, "test")
        XCTAssertEqual(res.checkedAt, "2026-01-02T00:00:00Z")
        let d = try XCTUnwrap(res.pending.first)
        XCTAssertEqual(d.document, "terms")
        XCTAssertEqual(d.documentId, "d-terms")
        XCTAssertEqual(d.versionId, "v2")
        XCTAssertEqual(d.version, 2)
        XCTAssertEqual(d.acceptedVersion, 1)
        XCTAssertEqual(d.effectiveAt, "2026-01-01T00:00:00Z")
        XCTAssertEqual(d.publishedAt, "2026-01-01T00:00:00Z")
        XCTAssertEqual(d.bodyHtml, "<p>text</p>")
        XCTAssertEqual(d.sha256, "sha-v2")
        XCTAssertTrue(d.required)
    }

    func testCheckGateSendsEmptyLanguageByDefault() async throws {
        StubProtocol.set { _ in .respond(200, Fixtures.allow) }
        let res = try await client().checkGate("signup")
        XCTAssertTrue(isAllowed(res))
        XCTAssertEqual(StubProtocol.requests.first?.json as NSDictionary?, ["language": ""])
    }

    func testDecodesNullTimesAndMissingOptionalFields() throws {
        let json = #"{"document":"t","document_id":"d","name":"n","kind":"k","required":false,"status":"accepted","version_id":"v","version":1,"effective_at":null,"published_at":null,"backdated":true,"language":"en","title":"T","sha256":"s"}"#
        let d = try JSONDecoder().decode(ConsentDocument.self, from: Data(json.utf8))
        XCTAssertNil(d.effectiveAt)
        XCTAssertNil(d.bodyHtml)
        XCTAssertNil(d.acceptedVersion)
        XCTAssertTrue(d.backdated)
    }

    func testGateCarriesTheWorkspaceThemeAndTheScrollSetting() throws {
        let json = Fixtures.gate("consent_required", extra: ##""theme":{"light":{"accent":"#2563EB","secondary_text":"#596178"},"dark":{"accent":"#F59E0B"},"corner_radius":12,"font_family":"Inter"},"require_scroll_to_end":true"##)
        let res = try JSONDecoder().decode(GateResult.self, from: Data(json.utf8))
        XCTAssertTrue(res.requireScrollToEnd)
        XCTAssertEqual(res.theme?.light.accent, "#2563EB")
        XCTAssertEqual(res.theme?.light.secondaryText, "#596178")
        XCTAssertEqual(res.theme?.dark.accent, "#F59E0B")
        XCTAssertEqual(res.theme?.cornerRadius, 12)
        XCTAssertEqual(res.theme?.fontFamily, "Inter")

        let empty = try JSONDecoder().decode(GateResult.self, from: Data(Fixtures.gate("allow", extra: #""theme":{}"#).utf8))
        XCTAssertEqual(empty.theme, WorkspaceTheme())
        XCTAssertFalse(empty.requireScrollToEnd)

        let old = try JSONDecoder().decode(GateResult.self, from: Data(Fixtures.allow.utf8))
        XCTAssertNil(old.theme, "an older server sends none")
        XCTAssertFalse(old.requireScrollToEnd)
    }

    func testPresentationEncodesScrollFieldsOnlyWhenSet() throws {
        let plain = try JSONSerialization.jsonObject(with: JSONEncoder().encode(Presentation(method: .clickwrap))) as? [String: Any]
        XCTAssertNil(plain?["scrolled_documents"])
        XCTAssertNil(plain?["scroll_required"])
        let full = Presentation(method: .explicit, openedDocuments: ["terms"], scrolledDocuments: ["terms"], scrollRequired: true)
        let json = try JSONSerialization.jsonObject(with: JSONEncoder().encode(full)) as? [String: Any]
        XCTAssertEqual(json?["scrolled_documents"] as? [String], ["terms"])
        XCTAssertEqual(json?["scroll_required"] as? Bool, true)
        XCTAssertEqual(try JSONDecoder().decode(Presentation.self, from: JSONEncoder().encode(full)), full)
    }

    func testUnknownDecisionIsNotAllowed() async throws {
        StubProtocol.set { _ in .respond(200, Fixtures.gate("maybe")) }
        let res = try await client().checkGate("signup")
        XCTAssertEqual(res.decision.rawValue, "maybe")
        XCTAssertFalse(isAllowed(res))
        XCTAssertFalse(isAllowed(nil))
    }

    func testRecordBodyFieldNamesAndIdempotencyKey() async throws {
        StubProtocol.set { _ in .respond(201, Fixtures.receipt(gate: Fixtures.allow)) }
        let receipt = try await client().record(
            gate: "signup", language: "en",
            decisions: [DecisionInput(document: "terms", versionId: "v2", sha256: "abc", action: .accept),
                        DecisionInput(document: "news", versionId: "v9", sha256: "def", action: .decline)],
            metadata: ["screen": "signup", "step": 2, "ok": true])

        let r = try XCTUnwrap(StubProtocol.requests.first)
        XCTAssertEqual(r.request.url?.path, "/v1/client/consents")
        let body = try XCTUnwrap(r.json)
        XCTAssertEqual(Set(body.keys), ["gate", "language", "decisions", "idempotency_key", "metadata"])
        XCTAssertEqual(body["gate"] as? String, "signup")
        XCTAssertEqual(body["language"] as? String, "en")
        let decisions = try XCTUnwrap(body["decisions"] as? [[String: String]])
        XCTAssertEqual(decisions, [
            ["document": "terms", "version_id": "v2", "sha256": "abc", "action": "accept"],
            ["document": "news", "version_id": "v9", "sha256": "def", "action": "decline"],
        ])
        let key = try XCTUnwrap(body["idempotency_key"] as? String)
        XCTAssertNotNil(UUID(uuidString: key))
        XCTAssertEqual(key, key.lowercased())
        XCTAssertEqual(body["metadata"] as? NSDictionary, ["screen": "signup", "step": 2, "ok": true])

        XCTAssertEqual(receipt.events, [Receipt.Event(id: "e1", seq: 7, document: "terms", version: 2, action: "accepted")])
        XCTAssertFalse(receipt.replayed)
        XCTAssertTrue(isAllowed(receipt.gate))
    }

    func testRecordOmitsUnsetFieldsAndKeepsGivenKey() async throws {
        StubProtocol.set { _ in .respond(200, Fixtures.receipt()) }
        let receipt = try await client().record(decisions: [], idempotencyKey: "my-key")
        let body = try XCTUnwrap(StubProtocol.requests.first?.json)
        XCTAssertEqual(Set(body.keys), ["decisions", "idempotency_key"])
        XCTAssertEqual(body["idempotency_key"] as? String, "my-key")
        XCTAssertNil(receipt.gate)
    }

    func testWithdraw() async throws {
        StubProtocol.set { _ in .respond(201, Fixtures.receipt()) }
        _ = try await client().withdraw(document: "news", metadata: ["from": "settings"])
        let r = try XCTUnwrap(StubProtocol.requests.first)
        XCTAssertEqual(r.request.url?.path, "/v1/client/consents/withdraw")
        let body = try XCTUnwrap(r.json)
        XCTAssertEqual(Set(body.keys), ["document", "idempotency_key", "metadata"])
        XCTAssertEqual(body["document"] as? String, "news")
    }

    func testStatusIsAGetWithoutBody() async throws {
        StubProtocol.set { _ in .respond(200, #"{"customer":{"id":"user-42"},"documents":[{"document_key":"terms","is_current":true}]}"#) }
        let status = try await client().status()
        let r = try XCTUnwrap(StubProtocol.requests.first)
        XCTAssertEqual(r.request.httpMethod, "GET")
        XCTAssertEqual(r.request.url?.path, "/v1/client/status")
        XCTAssertNil(r.request.value(forHTTPHeaderField: "Content-Type"))
        XCTAssertNil(r.body)
        XCTAssertEqual(status["customer"]?["id"], "user-42")
        XCTAssertEqual(status["documents"], [["document_key": "terms", "is_current": true]])
    }

    func testErrorMapping() async {
        StubProtocol.set { _ in
            .respond(409, #"{"error":{"code":"version_mismatch","message":"the shown version is no longer in effect","details":{"document":"terms","index":1}}}"#)
        }
        do {
            _ = try await client().record(decisions: [])
            XCTFail("expected an error")
        } catch let e as ConsentError {
            XCTAssertEqual(e.status, 409)
            XCTAssertEqual(e.code, "version_mismatch")
            XCTAssertEqual(e.message, "the shown version is no longer in effect")
            XCTAssertEqual(e.details, ["document": "terms", "index": 1])
        } catch {
            XCTFail("unexpected \(error)")
        }
        XCTAssertEqual(StubProtocol.requests.count, 1, "a 4xx is not retried")
    }

    func testNeverFollowsARedirect() async {
        StubProtocol.set { seen in
            seen.request.url?.host == "elsewhere.example.com" ? .respond(200, Fixtures.allow) : .redirect(302, "https://elsewhere.example.com/")
        }
        do {
            _ = try await client().checkGate("signup")
            XCTFail("expected an error")
        } catch let e as ConsentError {
            XCTAssertEqual(e.status, 302)
        } catch {
            XCTFail("unexpected \(error)")
        }
        XCTAssertEqual(StubProtocol.requests.map { $0.request.url?.host }, ["consent.example.com"], "the token never goes to the redirect target")
    }

    func testErrorWithoutJSONBody() async {
        StubProtocol.set { _ in .respond(500, "<html>oops</html>") }
        do {
            _ = try await client().checkGate("signup")
            XCTFail("expected an error")
        } catch let e as ConsentError {
            XCTAssertEqual(e.status, 500)
            XCTAssertEqual(e.code, "http_error")
            XCTAssertFalse(e.message.isEmpty)
            XCTAssertNil(e.details)
        } catch {
            XCTFail("unexpected \(error)")
        }
        XCTAssertEqual(StubProtocol.requests.count, 1, "a 500 is not retried")
    }

    func testRetriesOnceOn502503504AndReusesIdempotencyKey() async throws {
        for status in [502, 503, 504] {
            var n = 0
            StubProtocol.set { _ in
                n += 1
                return n == 1 ? .respond(status, "<html>busy</html>") : .respond(201, Fixtures.receipt())
            }
            _ = try await client().record(decisions: [])
            let keys = StubProtocol.requests.compactMap { $0.json?["idempotency_key"] as? String }
            XCTAssertEqual(keys.count, 2, "status \(status)")
            XCTAssertEqual(keys[0], keys[1])
        }
    }

    func testGivesUpAfterTwoFailures() async {
        StubProtocol.set { _ in .respond(503, "") }
        do {
            _ = try await client().checkGate("signup")
            XCTFail("expected an error")
        } catch let e as ConsentError {
            XCTAssertEqual(e.status, 503)
        } catch {
            XCTFail("unexpected \(error)")
        }
        XCTAssertEqual(StubProtocol.requests.count, 2)
    }

    func testRetriesOnceOnNetworkError() async throws {
        var n = 0
        StubProtocol.set { _ in
            n += 1
            return n == 1 ? .fail(URLError(.networkConnectionLost)) : .respond(200, Fixtures.allow)
        }
        let allowedRes = try await client().checkGate("signup")
        XCTAssertTrue(isAllowed(allowedRes))
        XCTAssertEqual(StubProtocol.requests.count, 2)
    }

    func testTwoTimeoutsFailClosedWithoutAThirdAttempt() async {
        StubProtocol.set { _ in .hang }
        let started = Date()
        do {
            _ = try await client(timeout: 0.2).checkGate("signup")
            XCTFail("expected an error")
        } catch let e as URLError {
            XCTAssertEqual(e.code, .timedOut)
        } catch {
            XCTFail("unexpected \(error)")
        }
        XCTAssertEqual(StubProtocol.requests.count, 2)
        XCTAssertLessThan(Date().timeIntervalSince(started), 3)
    }

    func testTimeoutThenSuccess() async throws {
        var n = 0
        StubProtocol.set { _ in
            n += 1
            return n == 1 ? .hang : .respond(200, Fixtures.allow)
        }
        let allowedRes = try await client(timeout: 0.2).checkGate("signup")
        XCTAssertTrue(isAllowed(allowedRes))
        XCTAssertEqual(StubProtocol.requests.count, 2)
    }

    func testTokenProviderRefreshesOnceOn401() async throws {
        let tokens = Counter()
        StubProtocol.set { seen in
            seen.request.value(forHTTPHeaderField: "Authorization") == "Bearer t2"
                ? .respond(200, Fixtures.allow)
                : .respond(401, #"{"error":{"code":"unauthorized","message":"expired"}}"#)
        }
        let c = try! ConsentClient(baseURL: base, tokenProvider: { "t\(await tokens.next())" }, session: StubProtocol.session())
        let allowedRes = try await c.checkGate("signup")
        XCTAssertTrue(isAllowed(allowedRes))
        XCTAssertEqual(StubProtocol.requests.map { $0.request.value(forHTTPHeaderField: "Authorization") }, ["Bearer t1", "Bearer t2"])

        // The fresh token is kept for the next call.
        _ = try await c.checkGate("signup")
        let count = await tokens.value
        XCTAssertEqual(count, 2)
        XCTAssertEqual(StubProtocol.requests.last?.request.value(forHTTPHeaderField: "Authorization"), "Bearer t2")
    }

    func testTokenProviderRefreshesOnlyOnce() async {
        let tokens = Counter()
        StubProtocol.set { _ in .respond(401, #"{"error":{"code":"unauthorized","message":"expired"}}"#) }
        let c = try! ConsentClient(baseURL: base, tokenProvider: { "t\(await tokens.next())" }, session: StubProtocol.session())
        do {
            _ = try await c.checkGate("signup")
            XCTFail("expected an error")
        } catch let e as ConsentError {
            XCTAssertEqual(e.status, 401)
            XCTAssertEqual(e.code, "unauthorized")
        } catch {
            XCTFail("unexpected \(error)")
        }
        XCTAssertEqual(StubProtocol.requests.count, 2)
        let count = await tokens.value
        XCTAssertEqual(count, 2)
    }

    func testFixedTokenIsNotRetriedOn401() async {
        StubProtocol.set { _ in .respond(401, #"{"error":{"code":"unauthorized","message":"expired"}}"#) }
        do {
            _ = try await client().checkGate("signup")
            XCTFail("expected an error")
        } catch {
            XCTAssertEqual((error as? ConsentError)?.status, 401)
        }
        XCTAssertEqual(StubProtocol.requests.count, 1)
    }

    func testInvalidSuccessBodyFailsWithoutRetry() async {
        StubProtocol.set { _ in .respond(200, "not json") }
        do {
            _ = try await client().checkGate("signup")
            XCTFail("expected an error")
        } catch {
            XCTAssertTrue(error is DecodingError)
        }
        XCTAssertEqual(StubProtocol.requests.count, 1)
    }

    func testRetryableRule() {
        XCTAssertTrue(retryable(ConsentError(status: 502, code: "x", message: "")))
        XCTAssertTrue(retryable(ConsentError(status: 503, code: "x", message: "")))
        XCTAssertTrue(retryable(ConsentError(status: 504, code: "x", message: "")))
        XCTAssertFalse(retryable(ConsentError(status: 500, code: "x", message: "")))
        XCTAssertFalse(retryable(ConsentError(status: 429, code: "x", message: "")))
        XCTAssertTrue(retryable(URLError(.timedOut)))
        XCTAssertTrue(retryable(URLError(.notConnectedToInternet)))
        XCTAssertFalse(retryable(URLError(.cancelled)))
        XCTAssertFalse(retryable(CancellationError()))
        XCTAssertFalse(retryable(ProviderFailure()))
        XCTAssertFalse(retryable(DecodingError.dataCorrupted(.init(codingPath: [], debugDescription: "x"))))
    }

    func testTokenProviderErrorThatIsNotATransportErrorIsNotRetried() async {
        let calls = Counter()
        StubProtocol.set { _ in .respond(200, Fixtures.allow) }
        let c = try! ConsentClient(baseURL: base, tokenProvider: {
            _ = await calls.next()
            throw ProviderFailure()
        }, session: StubProtocol.session())
        do {
            _ = try await c.checkGate("signup")
            XCTFail("expected an error")
        } catch {
            XCTAssertTrue(error is ProviderFailure, "\(error)")
        }
        let n = await calls.value
        XCTAssertEqual(n, 1)
        XCTAssertTrue(StubProtocol.requests.isEmpty)
    }

    func testTokenProviderTransportErrorIsRetriedOnce() async throws {
        let calls = Counter()
        StubProtocol.set { _ in .respond(200, Fixtures.allow) }
        let c = try! ConsentClient(baseURL: base, tokenProvider: {
            if await calls.next() == 1 { throw URLError(.networkConnectionLost) }
            return "t2"
        }, session: StubProtocol.session())
        let res = try await c.checkGate("signup")
        XCTAssertTrue(isAllowed(res))
        let n = await calls.value
        XCTAssertEqual(n, 2)
        XCTAssertEqual(StubProtocol.requests.map { $0.request.value(forHTTPHeaderField: "Authorization") }, ["Bearer t2"])
    }

    func testTokenProviderTransportErrorTwiceFailsWithoutAThirdTry() async {
        let calls = Counter()
        let c = try! ConsentClient(baseURL: base, tokenProvider: {
            _ = await calls.next()
            throw URLError(.timedOut)
        }, session: StubProtocol.session())
        do {
            _ = try await c.checkGate("signup")
            XCTFail("expected an error")
        } catch {
            XCTAssertEqual((error as? URLError)?.code, .timedOut)
        }
        let n = await calls.value
        XCTAssertEqual(n, 2)
    }

    func testPlainHttpIsRefusedExceptLoopbackOrOptIn() throws {
        func code(_ url: String) -> URLError.Code? {
            do {
                _ = try ConsentClient(baseURL: URL(string: url)!, token: "t")
                return nil
            } catch let e as URLError {
                return e.code
            } catch {
                return .unknown
            }
        }
        XCTAssertEqual(code("http://consent.example.com"), .appTransportSecurityRequiresSecureConnection)
        XCTAssertEqual(code("ftp://consent.example.com"), .unsupportedURL)
        XCTAssertNil(code("https://consent.example.com"))
        XCTAssertNil(code("http://localhost:8080"))
        XCTAssertNil(code("http://127.0.0.1:8080/"))
        XCTAssertNil(code("http://[::1]:8080"))
        XCTAssertThrowsError(try ConsentClient(baseURL: URL(string: "http://consent.example.com")!, tokenProvider: { "t" }))
        _ = try ConsentClient(baseURL: URL(string: "http://consent.internal")!, token: "t", allowInsecureHttp: true)
        _ = try ConsentClient(baseURL: URL(string: "http://consent.internal")!, tokenProvider: { "t" }, allowInsecureHttp: true)
    }

    func testOversizedBodyFailsAsURLError() async {
        let big = String(repeating: " ", count: maxBodyBytes + 1)
        StubProtocol.set { _ in .respond(200, big) }
        do {
            _ = try await client(timeout: 30).checkGate("signup")
            XCTFail("expected an error")
        } catch let e as URLError {
            XCTAssertEqual(e.code, .dataLengthExceedsMaximum)
        } catch {
            XCTFail("unexpected \(error)")
        }
    }

    func testJSONValueRoundTrip() throws {
        let v: JSONValue = ["a": [1, 2.5, "x", true, nil], "b": ["c": false]]
        let back = try JSONDecoder().decode(JSONValue.self, from: JSONEncoder().encode(v))
        XCTAssertEqual(back, v)
    }
}

struct ProviderFailure: Error {}

actor Counter {
    var value = 0
    func next() -> Int {
        value += 1
        return value
    }
}
