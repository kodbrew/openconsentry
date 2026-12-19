import Foundation
import XCTest
@testable import OpenConsentry

final class ClientTests: XCTestCase {
    let base = URL(string: "https://consent.example.com/")!

    func client(token: String = "oc_ct_fixed", timeout: TimeInterval = 5) -> ConsentClient {
        try! ConsentClient(baseURL: base, token: token, timeout: timeout, session: StubProtocol.session())
    }

    /// The release adds its version to CHANGELOG.md (docs/development/releasing.md), so the
    /// User-Agent's version must be the newest released one there. The path works both here and in
    /// the openconsentry-swift copy, where CHANGELOG.md sits next to Tests.
    func testTheSDKVersionIsTheNewestInTheChangelog() throws {
        let changelog = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("CHANGELOG.md")
        let text = try String(contentsOf: changelog, encoding: .utf8)
        let newest = text.split(separator: "\n")
            .first { $0.range(of: #"^## \d+\.\d+\.\d+$"#, options: .regularExpression) != nil }
        XCTAssertEqual(newest.map { String($0.dropFirst(3)) }, sdkVersion,
                       "raise sdkVersion in ConsentClient.swift with every release")
    }

    func testCheckGateRequestShapeAndDecoding() async throws {
        StubProtocol.set { _ in .respond(200, Fixtures.gate("consent_required", pending: [Fixtures.doc("terms", version: "v2")])) }
        let res = try await client().checkGate("sign up/ü", language: "tr")

        let r = try XCTUnwrap(StubProtocol.requests.first)
        XCTAssertEqual(r.request.httpMethod, "POST")
        XCTAssertEqual(r.request.url?.absoluteString, "https://consent.example.com/v1/client/gates/sign%20up%2F%C3%BC/check")
        XCTAssertEqual(r.request.value(forHTTPHeaderField: "Authorization"), "Bearer oc_ct_fixed")
        XCTAssertEqual(r.request.value(forHTTPHeaderField: "Content-Type"), "application/json")
        XCTAssertEqual(r.request.value(forHTTPHeaderField: "User-Agent"), "openconsentry-swift/\(sdkVersion)")
        XCTAssertEqual(r.json as NSDictionary?, ["language": "tr"])

        XCTAssertEqual(res.decision, .consentRequired)
        XCTAssertFalse(isAllowed(res))
        XCTAssertEqual(res.customer, "user-42")
        XCTAssertEqual(res.mode, .test)
        XCTAssertEqual(res.pending.first?.status, .missing)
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

    func testUnknownValuesStillDecode() throws {
        let json = Fixtures.gate("allow").replacingOccurrences(of: #""mode":"test""#, with: #""mode":"sandbox""#)
        let res = try JSONDecoder().decode(GateResult.self, from: Data(json.utf8))
        XCTAssertEqual(res.mode.rawValue, "sandbox")
        let doc = try JSONDecoder().decode(ConsentDocument.self, from: Data(
            Fixtures.doc("terms", version: "v1").replacingOccurrences(of: #""status":"missing""#, with: #""status":"paused""#).utf8))
        XCTAssertEqual(doc.status.rawValue, "paused")
        XCTAssertEqual(try JSONSerialization.jsonObject(with: JSONEncoder().encode(Receipt.Event(
            id: "e", seq: 1, document: "terms", version: 1, action: .withdrawn))) as? NSDictionary,
                       ["id": "e", "seq": 1, "document": "terms", "version": 1, "action": "withdrawn"])
    }

    func testModelsCanBeBuiltForPreviewsAndTests() {
        let terms = ConsentDocument(document: "terms", category: .contract, versionId: "v3", version: 3, title: "Terms of use",
                                    bodyHtml: "<p>Hi</p>")
        let res = GateResult(decision: .consentRequired, gate: "checkout", pending: [terms])
        XCTAssertFalse(isAllowed(res))
        XCTAssertEqual(clickwrapDocuments(res), [terms])
        XCTAssertTrue(explicitDocuments(res).isEmpty)
        XCTAssertEqual(terms.status, .missing)
        XCTAssertTrue(terms.required)
        XCTAssertTrue(isAllowed(GateResult(decision: .allow)))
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

        XCTAssertEqual(receipt.events, [Receipt.Event(id: "e1", seq: 7, document: "terms", version: 2, action: .accepted)])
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
        let first = try XCTUnwrap(status["documents"]?.arrayValue?.first)
        XCTAssertEqual(first["document_key"]?.stringValue, "terms")
        XCTAssertEqual(first["is_current"]?.boolValue, true)
        XCTAssertNil(first["document_key"]?.boolValue)
        XCTAssertEqual(JSONValue.number(2).numberValue, 2)
        XCTAssertEqual(status["customer"]?.objectValue?.keys.sorted(), ["id"])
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
            XCTAssertEqual(e.code, "redirect")
        } catch {
            XCTFail("unexpected \(error)")
        }
        XCTAssertEqual(StubProtocol.requests.map { $0.request.url?.host }, ["consent.example.com"],
                       "the token never goes to the redirect target, and a redirect is not retried")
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

    func testNetworkErrorTwiceIsANetworkError() async {
        StubProtocol.set { _ in .fail(URLError(.notConnectedToInternet)) }
        do {
            _ = try await client().checkGate("signup")
            XCTFail("expected an error")
        } catch let e as ConsentError {
            XCTAssertEqual(e.status, 0)
            XCTAssertEqual(e.code, "network")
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
        } catch let e as ConsentError {
            XCTAssertEqual(e.status, 0)
            XCTAssertEqual(e.code, "timeout")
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
            seen.request.value(forHTTPHeaderField: "Authorization") == "Bearer oc_ct_2"
                ? .respond(200, Fixtures.allow)
                : .respond(401, #"{"error":{"code":"unauthorized","message":"expired"}}"#)
        }
        let c = try! ConsentClient(baseURL: base, tokenProvider: { "oc_ct_\(await tokens.next())" }, session: StubProtocol.session())
        let allowedRes = try await c.checkGate("signup")
        XCTAssertTrue(isAllowed(allowedRes))
        XCTAssertEqual(StubProtocol.requests.map { $0.request.value(forHTTPHeaderField: "Authorization") }, ["Bearer oc_ct_1", "Bearer oc_ct_2"])

        // The fresh token is kept for the next call.
        _ = try await c.checkGate("signup")
        let count = await tokens.value
        XCTAssertEqual(count, 2)
        XCTAssertEqual(StubProtocol.requests.last?.request.value(forHTTPHeaderField: "Authorization"), "Bearer oc_ct_2")
    }

    func testTokenProviderRefreshesOnlyOnce() async {
        let tokens = Counter()
        StubProtocol.set { _ in .respond(401, #"{"error":{"code":"unauthorized","message":"expired"}}"#) }
        let c = try! ConsentClient(baseURL: base, tokenProvider: { "oc_ct_\(await tokens.next())" }, session: StubProtocol.session())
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

    func testCallsAtTheSameTimeShareOneProviderCall() async throws {
        let tokens = Counter()
        StubProtocol.set { _ in .respond(200, Fixtures.allow) }
        let c = try ConsentClient(baseURL: base, tokenProvider: {
            try await Task.sleep(nanoseconds: 100_000_000)
            return "oc_ct_\(await tokens.next())"
        }, session: StubProtocol.session())
        try await withThrowingTaskGroup(of: Void.self) { group in
            for _ in 0..<5 { group.addTask { _ = try await c.checkGate("signup") } }
            try await group.waitForAll()
        }
        let calls = await tokens.value
        XCTAssertEqual(calls, 1)
        XCTAssertEqual(Set(StubProtocol.requests.map { $0.request.value(forHTTPHeaderField: "Authorization") }), ["Bearer oc_ct_1"])
    }

    func testManyRefusedCallsShareOneRefresh() async throws {
        let tokens = Counter()
        StubProtocol.set { seen in
            seen.request.value(forHTTPHeaderField: "Authorization") == "Bearer oc_ct_1"
                ? .respond(401, #"{"error":{"code":"unauthorized","message":"expired"}}"#)
                : .respond(200, Fixtures.allow)
        }
        let c = try ConsentClient(baseURL: base, tokenProvider: {
            try await Task.sleep(nanoseconds: 50_000_000)
            return "oc_ct_\(await tokens.next())"
        }, session: StubProtocol.session())
        try await withThrowingTaskGroup(of: Void.self) { group in
            for _ in 0..<4 { group.addTask { _ = try await c.checkGate("signup") } }
            try await group.waitForAll()
        }
        let calls = await tokens.value
        XCTAssertEqual(calls, 2, "one token at first, one refresh for every refused call")
    }

    func testTheTokenProviderHasItsOwnTimeout() async {
        StubProtocol.set { _ in .respond(200, Fixtures.allow) }
        let c = try! ConsentClient(baseURL: base, tokenProvider: {
            try await Task.sleep(nanoseconds: 10_000_000_000)
            return "oc_ct_late"
        }, timeout: 5, tokenTimeout: 0.1, session: StubProtocol.session())
        let started = Date()
        do {
            _ = try await c.checkGate("signup")
            XCTFail("expected an error")
        } catch let e as ConsentError {
            XCTAssertEqual(e.status, 0)
            XCTAssertEqual(e.code, "timeout")
        } catch {
            XCTFail("unexpected \(error)")
        }
        XCTAssertLessThan(Date().timeIntervalSince(started), 2)
        XCTAssertTrue(StubProtocol.requests.isEmpty)
    }

    func testASecretKeyIsRefused() async {
        XCTAssertThrowsError(try ConsentClient(baseURL: base, token: "oc_live_secret")) { error in
            XCTAssertEqual((error as? ConsentError)?.code, "invalid_token")
            XCTAssertFalse("\(error)".contains("oc_live_secret"), "the message never carries the token")
        }
        let calls = Counter()
        StubProtocol.set { _ in .respond(200, Fixtures.allow) }
        let c = try! ConsentClient(baseURL: base, tokenProvider: {
            _ = await calls.next()
            return "oc_test_secret"
        }, session: StubProtocol.session())
        do {
            _ = try await c.checkGate("signup")
            XCTFail("expected an error")
        } catch let e as ConsentError {
            XCTAssertEqual(e.status, 0)
            XCTAssertEqual(e.code, "invalid_token")
            XCTAssertFalse(e.message.contains("oc_test_secret"))
        } catch {
            XCTFail("unexpected \(error)")
        }
        let n = await calls.value
        XCTAssertEqual(n, 1, "not retried")
        XCTAssertTrue(StubProtocol.requests.isEmpty, "nothing is sent with it")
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
            XCTAssertEqual((error as? ConsentError)?.code, "bad_response")
            XCTAssertEqual((error as? ConsentError)?.status, 0)
        }
        XCTAssertEqual(StubProtocol.requests.count, 1)
    }

    func testRetryableRule() {
        XCTAssertTrue(retryable(ConsentError(status: 502, code: "x", message: "")))
        XCTAssertTrue(retryable(ConsentError(status: 503, code: "x", message: "")))
        XCTAssertTrue(retryable(ConsentError(status: 504, code: "x", message: "")))
        XCTAssertFalse(retryable(ConsentError(status: 500, code: "x", message: "")))
        XCTAssertFalse(retryable(ConsentError(status: 429, code: "x", message: "")))
        XCTAssertFalse(retryable(ConsentError(status: 302, code: "redirect", message: "")))
        XCTAssertTrue(retryable(transportError(URLError(.timedOut))))
        XCTAssertTrue(retryable(transportError(URLError(.notConnectedToInternet))))
        XCTAssertFalse(retryable(transportError(URLError(.cancelled))))
        XCTAssertTrue(transportError(URLError(.cancelled)) is CancellationError)
        XCTAssertFalse(retryable(CancellationError()))
        XCTAssertFalse(retryable(ProviderFailure()))
        XCTAssertFalse(retryable(ConsentError(status: 0, code: "bad_response", message: "")))
        XCTAssertFalse(retryable(ConsentError(status: 0, code: "invalid_token", message: "")))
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
        } catch let e as ConsentError {
            XCTAssertEqual(e.status, 0)
            XCTAssertEqual(e.code, "token_provider")
            XCTAssertTrue(e.cause is ProviderFailure, "the provider's error is kept as the cause")
        } catch {
            XCTFail("one ConsentError catches it, got \(error)")
        }
        let n = await calls.value
        XCTAssertEqual(n, 1)
        XCTAssertTrue(StubProtocol.requests.isEmpty)
    }

    func testACancellationErrorTheProviderThrowsByItselfIsATokenProviderError() async {
        let c = try! ConsentClient(baseURL: base, tokenProvider: { throw CancellationError() },
                                   session: StubProtocol.session())
        do {
            _ = try await c.checkGate("signup")
            XCTFail("expected an error")
        } catch {
            XCTAssertEqual((error as? ConsentError)?.code, "token_provider", "the caller was not cancelled")
        }
    }

    func testACancelledCallerStopsWaitingForASharedTokenAtOnce() async throws {
        let calls = Counter()
        StubProtocol.set { _ in .respond(200, Fixtures.allow) }
        let c = try ConsentClient(baseURL: base, tokenProvider: {
            _ = await calls.next()
            try await Task.sleep(nanoseconds: 500_000_000)
            return "oc_ct_slow"
        }, session: StubProtocol.session())
        let first = Task { try await c.checkGate("signup") }
        let second = Task { try await c.checkGate("signup") }
        try await Task.sleep(nanoseconds: 100_000_000)
        let started = Date()
        second.cancel()
        do {
            _ = try await second.value
            XCTFail("expected CancellationError")
        } catch {
            XCTAssertTrue(error is CancellationError, "not wrapped: \(error)")
        }
        XCTAssertLessThan(Date().timeIntervalSince(started), 0.3, "it does not wait for the provider")
        let res = try await first.value
        XCTAssertTrue(isAllowed(res), "the shared call goes on for the other caller")
        let n = await calls.value
        XCTAssertEqual(n, 1)
    }

    func testACancelledFirstCallerLeavesTheProviderCallToTheNextOne() async throws {
        let calls = Counter()
        StubProtocol.set { _ in .respond(200, Fixtures.allow) }
        let c = try ConsentClient(baseURL: base, tokenProvider: {
            _ = await calls.next()
            try await Task.sleep(nanoseconds: 300_000_000)
            return "oc_ct_slow"
        }, session: StubProtocol.session())
        let first = Task { try await c.checkGate("signup") }
        try await Task.sleep(nanoseconds: 50_000_000)
        first.cancel()
        _ = try? await first.value
        let res = try await c.checkGate("signup")
        XCTAssertTrue(isAllowed(res))
        let n = await calls.value
        XCTAssertEqual(n, 1, "the second call joins the call the first one started")
    }

    func testTokenProviderTransportErrorIsRetriedOnce() async throws {
        let calls = Counter()
        StubProtocol.set { _ in .respond(200, Fixtures.allow) }
        let c = try! ConsentClient(baseURL: base, tokenProvider: {
            if await calls.next() == 1 { throw URLError(.networkConnectionLost) }
            return "oc_ct_2"
        }, session: StubProtocol.session())
        let res = try await c.checkGate("signup")
        XCTAssertTrue(isAllowed(res))
        let n = await calls.value
        XCTAssertEqual(n, 2)
        XCTAssertEqual(StubProtocol.requests.map { $0.request.value(forHTTPHeaderField: "Authorization") }, ["Bearer oc_ct_2"])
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
            XCTAssertEqual((error as? ConsentError)?.code, "timeout")
        }
        let n = await calls.value
        XCTAssertEqual(n, 2)
    }

    func testPlainHttpIsRefusedExceptLoopbackOrOptIn() throws {
        func code(_ url: String) -> String? {
            do {
                _ = try ConsentClient(baseURL: URL(string: url)!, token: "oc_ct_x")
                return nil
            } catch let e as ConsentError {
                return e.code
            } catch {
                return "unexpected"
            }
        }
        XCTAssertEqual(code("http://consent.example.com"), "invalid_base_url")
        XCTAssertEqual(code("ftp://consent.example.com"), "invalid_base_url")
        XCTAssertNil(code("https://consent.example.com"))
        XCTAssertNil(code("http://localhost:8080"))
        XCTAssertNil(code("http://127.0.0.1:8080/"))
        XCTAssertNil(code("http://[::1]:8080"))
        XCTAssertThrowsError(try ConsentClient(baseURL: URL(string: "http://consent.example.com")!, tokenProvider: { "oc_ct_x" }))
        _ = try ConsentClient(baseURL: URL(string: "http://consent.internal")!, token: "oc_ct_x", allowInsecureHttp: true)
        _ = try ConsentClient(baseURL: URL(string: "http://consent.internal")!, tokenProvider: { "oc_ct_x" }, allowInsecureHttp: true)
    }

    func testOversizedBodyIsABadResponse() async {
        let big = String(repeating: " ", count: maxBodyBytes + 1)
        StubProtocol.set { _ in .respond(200, big) }
        do {
            _ = try await client(timeout: 30).checkGate("signup")
            XCTFail("expected an error")
        } catch let e as ConsentError {
            XCTAssertEqual(e.status, 0)
            XCTAssertEqual(e.code, "bad_response")
        } catch {
            XCTFail("unexpected \(error)")
        }
        XCTAssertEqual(StubProtocol.requests.count, 1, "not retried")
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
