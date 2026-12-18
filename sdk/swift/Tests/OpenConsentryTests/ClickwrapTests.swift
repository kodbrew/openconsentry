import Foundation
import XCTest
@testable import OpenConsentry

final class ClickwrapTests: XCTestCase {
    let base = URL(string: "https://consent.example.com")!

    func client(token: String = "oc_ct_1") -> ConsentClient {
        try! ConsentClient(baseURL: base, token: token, session: StubProtocol.session())
    }

    func gate(_ pending: [String], optional: [String] = []) throws -> GateResult {
        let json = Fixtures.gate("consent_required", pending: pending, optional: optional, gate: "paywall", language: "tr")
        return try JSONDecoder().decode(GateResult.self, from: Data(json.utf8))
    }

    func doc(_ key: String, _ category: String?, required: Bool = true) -> String {
        Fixtures.doc(key, version: "v-\(key)", required: required, category: category)
    }

    func testGetDocumentReadsTheClientRouteWithVersionAndLanguage() async throws {
        StubProtocol.set { _ in .respond(200, Fixtures.document) }
        let c = client()
        let d = try await c.getDocument("terms")
        XCTAssertEqual(d.category, .contract)
        XCTAssertEqual(d.publicUrl, "https://consent.example.com/doc/d_abc")
        XCTAssertEqual(d.bodyHtml, "<p>Hi</p>")
        XCTAssertEqual(d.versions?.map(\.version), [3, 2])
        XCTAssertEqual(d.versions?[0].languages, ["en", "tr"])
        XCTAssertEqual(d.versions?[1].effectiveAt, "2026-06-01T10:00:00Z")

        _ = try await c.getDocument("terms & co", version: 2, language: "tr")
        _ = try await c.getDocument("terms", language: "en")
        XCTAssertEqual(StubProtocol.requests.map { "\($0.request.httpMethod!) \($0.request.url!.absoluteString)" }, [
            "GET https://consent.example.com/v1/client/documents/terms",
            "GET https://consent.example.com/v1/client/documents/terms%20%26%20co?version=2&language=tr",
            "GET https://consent.example.com/v1/client/documents/terms?language=en",
        ])
        XCTAssertEqual(StubProtocol.requests[0].request.value(forHTTPHeaderField: "Authorization"), "Bearer oc_ct_1")
        XCTAssertNil(StubProtocol.requests[0].body)
    }

    func testDocumentUrlIsThePublicUrlOrNil() async throws {
        let off = Fixtures.doc("privacy", version: "v1", category: "notice")
        StubProtocol.set { seen in .respond(200, seen.request.url!.path.hasSuffix("/terms") ? Fixtures.document : off) }
        let c = client()
        let url = try await c.documentUrl("terms")
        XCTAssertEqual(url, URL(string: "https://consent.example.com/doc/d_abc"))
        let none = try await c.documentUrl("privacy")
        XCTAssertNil(none)
    }

    func testADocumentWithoutACategoryCountsAsConsent() throws {
        let d = try JSONDecoder().decode(ConsentDocument.self, from: Data(Fixtures.doc("old", version: "v1").utf8))
        XCTAssertEqual(d.category, .consent)
        XCTAssertNil(d.publicUrl)
        XCTAssertNil(d.versions)
        let unknown = try JSONDecoder().decode(ConsentDocument.self, from: Data(doc("x", "waiver").utf8))
        XCTAssertEqual(unknown.category.rawValue, "waiver")
        XCTAssertFalse(unknown.category.allowsClickwrap)
    }

    func testHelpersSplitPendingByCategoryAndIgnoreOptional() throws {
        let res = try gate([doc("terms", "contract"), doc("kvkk", "consent"), doc("privacy", "notice"), doc("legacy", nil)],
                           optional: [doc("news", "contract", required: false)])
        XCTAssertEqual(clickwrapDocuments(res).map(\.document), ["terms", "privacy"])
        XCTAssertEqual(explicitDocuments(res).map(\.document), ["kvkk", "legacy"])
        XCTAssertTrue(clickwrapDocuments(nil).isEmpty)
        XCTAssertTrue(explicitDocuments(nil).isEmpty)
    }

    func testRecordClickwrapAcceptsThePendingContractsAndNoticesWithThePresentation() async throws {
        StubProtocol.set { _ in .respond(201, Fixtures.receipt()) }
        let c = client()
        let res = try gate([doc("terms", "contract"), doc("privacy", "notice")], optional: [doc("news", "consent", required: false)])
        c.markDocumentOpened("terms")
        c.markDocumentOpened("elsewhere")
        _ = try await c.recordClickwrap(gate: res, actionLabel: "Satın al", surface: "paywall")

        XCTAssertEqual(StubProtocol.requests.count, 1)
        let r = try XCTUnwrap(StubProtocol.requests.first)
        XCTAssertEqual(r.request.httpMethod, "POST")
        XCTAssertEqual(r.request.url?.path, "/v1/client/consents")
        let body = try XCTUnwrap(r.json)
        XCTAssertEqual(body["gate"] as? String, "paywall")
        XCTAssertEqual(body["language"] as? String, "tr")
        let decisions = try XCTUnwrap(body["decisions"] as? [[String: String]])
        XCTAssertEqual(decisions, [
            ["document": "terms", "version_id": "v-terms", "sha256": "sha-v-terms", "action": "accept"],
            ["document": "privacy", "version_id": "v-privacy", "sha256": "sha-v-privacy", "action": "accept"],
        ])
        XCTAssertEqual(body["presentation"] as? NSDictionary, [
            "method": "clickwrap", "action_label": "Satın al", "surface": "paywall", "opened_documents": ["terms"],
        ])
    }

    func testLanguageAndIdempotencyKeyAndMetadataAreHandedOn() async throws {
        StubProtocol.set { _ in .respond(201, Fixtures.receipt()) }
        let res = try gate([doc("terms", "contract")])
        _ = try await client().recordClickwrap(gate: res, actionLabel: "Buy", surface: "paywall", language: "en",
                                               idempotencyKey: "k1", metadata: ["plan": "pro"])
        let body = try XCTUnwrap(StubProtocol.requests.first?.json)
        XCTAssertEqual(body["language"] as? String, "en")
        XCTAssertEqual(body["idempotency_key"] as? String, "k1")
        XCTAssertEqual(body["metadata"] as? NSDictionary, ["plan": "pro"])
    }

    func testOpenedDocumentsIsAlwaysSentEvenWhenEmpty() async throws {
        StubProtocol.set { _ in .respond(201, Fixtures.receipt()) }
        let res = try gate([doc("terms", "contract"), doc("privacy", "notice")])
        _ = try await client().recordClickwrap(gate: res, actionLabel: "Buy", surface: "paywall")
        let p = try XCTUnwrap(StubProtocol.requests.first?.json?["presentation"] as? NSDictionary)
        XCTAssertEqual(p, ["method": "clickwrap", "action_label": "Buy", "surface": "paywall", "opened_documents": []])
    }

    func testRecordClickwrapRefusesAGateWithPendingConsentDocumentsAndSendsNothing() async throws {
        StubProtocol.set { _ in .respond(201, Fixtures.receipt()) }
        let res = try gate([doc("terms", "contract"), doc("kvkk", "consent"), doc("legacy", "")])
        do {
            _ = try await client().recordClickwrap(gate: res, actionLabel: "Buy", surface: "paywall")
            XCTFail("expected an error")
        } catch let e as ConsentError where e.requiresExplicitConsent {
            XCTAssertEqual(e.documents, ["kvkk", "legacy"])
            XCTAssertEqual(e.status, 422)
            XCTAssertTrue(e.localizedDescription.contains("kvkk"))
        }
        XCTAssertTrue(StubProtocol.requests.isEmpty)
    }

    func testTheServers422IsTheSameError() async throws {
        // A stale gate result: the server knows of a consent document the result did not have.
        StubProtocol.set { _ in
            .respond(422, #"{"error":{"code":"consent_requires_explicit","message":"marketing cannot be accepted with clickwrap","details":{"documents":["marketing"]}}}"#)
        }
        let res = try gate([doc("terms", "contract")])
        do {
            _ = try await client().recordClickwrap(gate: res, actionLabel: "Buy", surface: "paywall")
            XCTFail("expected an error")
        } catch let e as ConsentError where e.requiresExplicitConsent {
            XCTAssertEqual(e.documents, ["marketing"])
            XCTAssertEqual(e.status, 422)
        }
        XCTAssertEqual(StubProtocol.requests.count, 1, "a 422 is not retried")
    }

    func testWithNothingToAcceptRecordClickwrapSendsNothing() async throws {
        StubProtocol.set { _ in .respond(201, Fixtures.receipt()) }
        let res = try JSONDecoder().decode(GateResult.self, from: Data(Fixtures.allow.utf8))
        let receipt = try await client().recordClickwrap(gate: res, actionLabel: "Buy", surface: "paywall")
        XCTAssertTrue(receipt.events.isEmpty)
        XCTAssertFalse(receipt.replayed)
        XCTAssertNil(receipt.gate)
        XCTAssertTrue(StubProtocol.requests.isEmpty)
    }

    func testPlainRecordSendsNoPresentationAndEachClientHasItsOwnSession() async throws {
        StubProtocol.set { _ in .respond(201, Fixtures.receipt()) }
        let a = client(token: "oc_ct_1")
        let b = client(token: "oc_ct_2")
        _ = try await a.record(decisions: [DecisionInput(document: "terms", versionId: "v2", sha256: "abc", action: .accept)])
        XCTAssertNil(StubProtocol.requests.first?.json?["presentation"])
        a.markDocumentOpened("terms")
        a.markDocumentOpened("privacy")
        a.markDocumentOpened("terms")
        XCTAssertEqual(a.openedDocuments, ["terms", "privacy"], "first-opened order, no repeats")
        XCTAssertTrue(b.openedDocuments.isEmpty)
        a.resetOpenedDocuments()
        XCTAssertTrue(a.openedDocuments.isEmpty)
    }

    func testRecordSendsAGivenPresentationWithEveryField() async throws {
        StubProtocol.set { _ in .respond(201, Fixtures.receipt()) }
        _ = try await client().record(decisions: [], presentation: Presentation(method: .explicit))
        XCTAssertEqual(StubProtocol.requests.first?.json?["presentation"] as? NSDictionary, [
            "method": "explicit", "opened_documents": [],
        ])
    }

    func testOpenedDocumentsAreSafeFromManyThreads() {
        let c = client()
        DispatchQueue.concurrentPerform(iterations: 200) { i in
            c.markDocumentOpened("d\(i % 10)")
            _ = c.openedDocuments
        }
        XCTAssertEqual(Set(c.openedDocuments), Set((0..<10).map { "d\($0)" }))
        XCTAssertEqual(c.openedDocuments.count, 10)
    }
}
