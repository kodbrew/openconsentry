import Foundation
import XCTest
@testable import OpenConsentry
@testable import OpenConsentryUI

@MainActor
final class ConsentGateModelTests: XCTestCase {
    var allowed: [(GateResult, Receipt?)] = []
    var errors: [Error] = []

    func model(offerOptional: Bool = false, metadata: [String: JSONValue]? = nil) -> ConsentGateModel {
        allowed = []
        errors = []
        let client = try! ConsentClient(baseURL: URL(string: "https://consent.example.com")!, token: "oc_ct_x",
                                        timeout: 0.5, session: StubProtocol.session())
        return ConsentGateModel(client: client, gate: "signup", language: "en", offerOptional: offerOptional, metadata: metadata,
                                onAllow: { [unowned self] in allowed.append(($0, $1)) },
                                onError: { [unowned self] in errors.append($0) })
    }

    /// Answers gate checks with `check` and recordings with `record`.
    func serve(check: @escaping () -> StubProtocol.Answer, record: @escaping () -> StubProtocol.Answer = { .respond(500, "") }) {
        StubProtocol.set { seen in seen.request.url!.path.hasSuffix("/check") ? check() : record() }
    }

    let terms = Fixtures.doc("terms", version: "v-terms")
    let privacy = Fixtures.doc("privacy", version: "v-privacy")
    let news = Fixtures.doc("news", version: "v-news", required: false)

    func consentState(_ m: ConsentGateModel) -> GateResult? {
        if case .consent(let res) = m.state { return res }
        return nil
    }

    func testStartsLoadingThenAllows() async {
        serve(check: { .respond(200, Fixtures.allow) })
        let m = model()
        XCTAssertEqual(m.state, .loading)
        await m.check()
        XCTAssertEqual(m.state, .allowed)
        XCTAssertEqual(allowed.count, 1)
        XCTAssertNil(allowed.first?.1, "no receipt when nothing was recorded")
        XCTAssertTrue(errors.isEmpty)
    }

    func testAllowWithOptionalPendingPassesWithoutOfferOptional() async {
        serve(check: { .respond(200, Fixtures.gate("allow", optional: [self.news])) })
        let m = model()
        await m.check()
        XCTAssertEqual(m.state, .allowed)
    }

    func testOfferOptionalShowsOptionalDocumentsWhenAllowed() async throws {
        serve(check: { .respond(200, Fixtures.gate("allow", optional: [self.news])) },
              record: { .respond(201, Fixtures.receipt(gate: Fixtures.allow)) })
        let m = model(offerOptional: true)
        await m.check()
        XCTAssertNotNil(consentState(m))
        XCTAssertTrue(allowed.isEmpty)
        XCTAssertTrue(m.ready, "Continue stays enabled: optional documents never block")

        await m.submit()
        let body = try XCTUnwrap(StubProtocol.requests.last?.json)
        XCTAssertEqual(body["decisions"] as? [[String: String]], [
            ["document": "news", "version_id": "v-news", "sha256": "sha-v-news", "action": "decline"],
        ])
        XCTAssertEqual(m.state, .allowed)
    }

    func testOfferOptionalWithNothingOptionalAllows() async {
        serve(check: { .respond(200, Fixtures.allow) })
        let m = model(offerOptional: true)
        await m.check()
        XCTAssertEqual(m.state, .allowed)
    }

    func testConsentRequiredShowsRequiredThenOptional() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms, self.privacy], optional: [self.news])) })
        let m = model()
        await m.check()
        XCTAssertNotNil(consentState(m))
        XCTAssertEqual(m.documents.map(\.document), ["terms", "privacy", "news"])
        XCTAssertFalse(m.ready)
        XCTAssertTrue(allowed.isEmpty)
    }

    func testBoxUnlocksOnlyAfterReading() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) })
        let m = model()
        await m.check()
        let doc = try XCTUnwrap(m.documents.first)

        m.toggle(doc)
        XCTAssertFalse(m.agreed.contains(doc.versionId), "cannot tick before reading")

        m.open(doc)
        XCTAssertEqual(m.openDocument, doc)
        m.markRead(doc)
        m.close()
        XCTAssertNil(m.openDocument)
        m.toggle(doc)
        XCTAssertTrue(m.agreed.contains(doc.versionId))
        XCTAssertTrue(m.ready)
        m.toggle(doc)
        XCTAssertFalse(m.ready)
    }

    func testAcceptInReaderTicksAndCloses() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) })
        let m = model()
        await m.check()
        let doc = try XCTUnwrap(m.documents.first)
        m.open(doc)
        m.acceptInReader(doc)
        XCTAssertNil(m.openDocument)
        XCTAssertTrue(m.read.contains(doc.versionId))
        XCTAssertTrue(m.agreed.contains(doc.versionId))
        XCTAssertTrue(m.ready)
    }

    func testSubmitIsIgnoredUntilReady() async {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) })
        let m = model()
        await m.check()
        await m.submit()
        XCTAssertEqual(StubProtocol.requests.count, 1, "only the check")
    }

    func testSubmitRecordsAcceptsAndDeclinesThenAllows() async throws {
        let gate = Fixtures.gate("consent_required", pending: [terms], optional: [news])
        serve(check: { .respond(200, gate) }, record: { .respond(201, Fixtures.receipt(gate: Fixtures.allow)) })
        let m = model(metadata: ["screen": "signup"])
        await m.check()
        m.acceptInReader(m.documents[0])
        await m.submit()

        let r = try XCTUnwrap(StubProtocol.requests.last)
        XCTAssertEqual(r.request.url?.path, "/v1/client/consents")
        let body = try XCTUnwrap(r.json)
        XCTAssertEqual(body["gate"] as? String, "signup")
        XCTAssertEqual(body["language"] as? String, "en")
        XCTAssertEqual(body["metadata"] as? NSDictionary, ["screen": "signup"])
        XCTAssertEqual(body["decisions"] as? [[String: String]], [
            ["document": "terms", "version_id": "v-terms", "sha256": "sha-v-terms", "action": "accept"],
            ["document": "news", "version_id": "v-news", "sha256": "sha-v-news", "action": "decline"],
        ])
        XCTAssertEqual(m.state, .allowed)
        XCTAssertFalse(m.busy)
        XCTAssertEqual(allowed.count, 1)
        XCTAssertNotNil(allowed.first?.1, "the receipt is passed on")
    }

    func testTickedOptionalIsAccepted() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms], optional: [self.news])) },
              record: { .respond(201, Fixtures.receipt(gate: Fixtures.allow)) })
        let m = model()
        await m.check()
        m.acceptInReader(m.documents[0])
        m.markRead(m.documents[1])
        m.toggle(m.documents[1])
        await m.submit()
        let decisions = try XCTUnwrap(StubProtocol.requests.last?.json?["decisions"] as? [[String: String]])
        XCTAssertEqual(decisions.map { $0["action"] }, ["accept", "accept"])
    }

    func testNewerVersionDuringRecordingIsShown() async throws {
        let newer = Fixtures.gate("consent_required", pending: [Fixtures.doc("terms", version: "v-terms-3")])
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) },
              record: { .respond(201, Fixtures.receipt(gate: newer)) })
        let m = model()
        await m.check()
        m.acceptInReader(m.documents[0])
        await m.submit()
        XCTAssertEqual(consentState(m)?.pending.map(\.versionId), ["v-terms-3"])
        XCTAssertFalse(m.ready)
        XCTAssertTrue(allowed.isEmpty)
    }

    func testReceiptWithoutGateChecksAgain() async throws {
        var checks = 0
        serve(check: {
            checks += 1
            return checks == 1 ? .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) : .respond(200, Fixtures.allow)
        }, record: { .respond(201, Fixtures.receipt()) })
        let m = model()
        await m.check()
        m.acceptInReader(m.documents[0])
        await m.submit()
        XCTAssertEqual(checks, 2)
        XCTAssertEqual(m.state, .allowed)
    }

    func testRecordErrorReportsAndChecksAgain() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) },
              record: { .respond(409, #"{"error":{"code":"version_mismatch","message":"gone"}}"#) })
        let m = model()
        await m.check()
        m.acceptInReader(m.documents[0])
        await m.submit()
        XCTAssertEqual((errors.first as? ConsentError)?.code, "version_mismatch")
        XCTAssertNotNil(consentState(m), "shown again after the new check")
        XCTAssertTrue(m.agreed.isEmpty, "the form starts over")
        XCTAssertFalse(m.busy)
    }

    func testCheckErrorKeepsGateClosedAndRetryWorks() async {
        var checks = 0
        serve(check: {
            checks += 1
            return checks == 1 ? .respond(403, #"{"error":{"code":"forbidden","message":"no"}}"#) : .respond(200, Fixtures.allow)
        })
        let m = model()
        await m.check()
        XCTAssertEqual(m.state, .error)
        XCTAssertEqual(errors.count, 1)
        XCTAssertTrue(allowed.isEmpty)

        await m.check()
        XCTAssertEqual(m.state, .allowed)
    }

    func testNetworkFailureFailsClosed() async {
        serve(check: { .fail(URLError(.notConnectedToInternet)) })
        let m = model()
        await m.check()
        XCTAssertEqual(m.state, .error)
        XCTAssertTrue(errors.first is URLError)
    }

    func testUnknownDecisionFailsClosedWithoutOnError() async {
        serve(check: { .respond(200, Fixtures.gate("maybe")) })
        let m = model()
        await m.check()
        XCTAssertEqual(m.state, .error)
        XCTAssertTrue(errors.isEmpty)
        XCTAssertTrue(allowed.isEmpty)
    }

    func testLabels() {
        XCTAssertEqual(ConsentLabels.en.submit, "Continue")
        XCTAssertEqual(ConsentLabels.tr.submit, "Devam et")
        XCTAssertEqual(ConsentLabels.tr.optional, "İsteğe bağlı")
        var custom = ConsentLabels.en
        custom.submit = "Next"
        XCTAssertEqual(custom.title, "Before you continue")
    }

    func testReaderNavigation() {
        XCTAssertEqual(readerNavigation(URL(string: "about:blank")), .allow)
        XCTAssertEqual(readerNavigation(URL(string: "about:blank#section-2")), .allow)
        XCTAssertEqual(readerNavigation(URL(string: "https://example.com")), .openExternally)
        XCTAssertEqual(readerNavigation(URL(string: "HTTP://example.com")), .openExternally)
        XCTAssertEqual(readerNavigation(URL(string: "mailto:dpo@example.com")), .openExternally)
        XCTAssertEqual(readerNavigation(URL(string: "tel:+905550000000")), .openExternally)
        XCTAssertEqual(readerNavigation(URL(string: "javascript:alert(1)")), .block)
        XCTAssertEqual(readerNavigation(URL(string: "data:text/html,hi")), .block)
        XCTAssertEqual(readerNavigation(URL(string: "file:///etc/passwd")), .block)
        XCTAssertEqual(readerNavigation(URL(string: "myapp://open")), .block)
        XCTAssertEqual(readerNavigation(nil), .block)
    }

    func testReaderPageEscapesTitleAndLanguage() throws {
        var doc = try JSONDecoder().decode(ConsentDocument.self, from: Data(terms.utf8))
        doc.title = "<b>\"T&C\"</b>"
        doc.language = "en\"><script>"
        let html = readerPage(doc)
        XCTAssertTrue(html.contains("<h1>&lt;b&gt;&quot;T&amp;C&quot;&lt;/b&gt;</h1>"))
        XCTAssertTrue(html.contains(#"lang="en&quot;&gt;&lt;script&gt;""#))
        XCTAssertTrue(html.contains("<p>text</p>"))
        XCTAssertTrue(html.contains("messageHandlers.openconsentry.postMessage('end')"))
    }

    /// Shows the consent form and starts a submit whose answer (an allow
    /// receipt) arrives late.
    func startSlowSubmit(_ m: ConsentGateModel) async throws -> Task<Void, Never> {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) },
              record: { .delayed(0.3, 201, Fixtures.receipt(gate: Fixtures.allow)) })
        await m.check()
        let res = try XCTUnwrap(consentState(m))
        m.acceptInReader(res.pending[0])
        XCTAssertTrue(m.ready)
        let submit = Task { await m.submit() }
        for _ in 0..<100 where !StubProtocol.requests.contains(where: { $0.request.url!.path.hasSuffix("/consents") }) {
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        return submit
    }

    func testLateReceiptDoesNotOpenAnotherGate() async throws {
        let m = model()
        let submit = try await startSlowSubmit(m)
        // The view switches to another gate and client while the record is in flight.
        m.gate = "checkout"
        m.client = try ConsentClient(baseURL: URL(string: "https://consent.example.com")!, token: "oc_ct_other",
                                     timeout: 0.5, session: StubProtocol.session())
        await m.check()
        XCTAssertNotNil(consentState(m))
        await submit.value
        XCTAssertNotNil(consentState(m), "the old receipt must not open the new gate")
        XCTAssertNotEqual(m.state, .allowed)
        XCTAssertTrue(allowed.isEmpty)
    }

    func testLateReceiptDoesNotOpenGateForAnotherClient() async throws {
        let m = model()
        let submit = try await startSlowSubmit(m)
        // Only the client changes (another signed-in customer); no new check has run yet.
        m.client = try ConsentClient(baseURL: URL(string: "https://consent.example.com")!, token: "oc_ct_other",
                                     timeout: 0.5, session: StubProtocol.session())
        await submit.value
        XCTAssertNotEqual(m.state, .allowed)
        XCTAssertTrue(allowed.isEmpty)
    }

    func testReceiptForAnotherCustomerIsNotTrusted() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) },
              record: { .respond(201, Fixtures.receipt(gate: Fixtures.allow.replacingOccurrences(of: "user-42", with: "user-7"))) })
        let m = model()
        await m.check()
        m.acceptInReader(try XCTUnwrap(consentState(m)).pending[0])
        await m.submit()
        XCTAssertNotEqual(m.state, .allowed)
        XCTAssertTrue(allowed.isEmpty)
    }

    func testAllowForAnotherClientIsNeverShown() async throws {
        serve(check: { .respond(200, Fixtures.allow) })
        let m = model()
        await m.check()
        XCTAssertEqual(m.displayState(for: m.key), .allowed)

        // The view now has another client (another signed-in customer); its
        // body runs before the task that hands the client to the model.
        let other = try ConsentClient(baseURL: URL(string: "https://consent.example.com")!, token: "oc_ct_other",
                                      session: StubProtocol.session())
        let viewKey = ConsentGateModel.Key(client: ObjectIdentifier(other), gate: m.gate, language: m.language,
                                           offerOptional: m.offerOptional)
        XCTAssertEqual(m.displayState(for: viewKey), .loading)
        for changed in [
            ConsentGateModel.Key(client: ObjectIdentifier(m.client), gate: "checkout", language: m.language, offerOptional: false),
            ConsentGateModel.Key(client: ObjectIdentifier(m.client), gate: m.gate, language: "tr", offerOptional: false),
            ConsentGateModel.Key(client: ObjectIdentifier(m.client), gate: m.gate, language: m.language, offerOptional: true),
        ] {
            XCTAssertEqual(m.displayState(for: changed), .loading)
        }
    }

    func testReturningToAGateChecksAgain() async {
        serve(check: { .respond(200, Fixtures.allow) })
        let m = model()
        await m.check()
        let signup = m.key
        m.gate = "checkout"
        await m.check()
        XCTAssertEqual(m.displayState(for: signup), .loading, "no cached allow for the earlier gate")
        m.gate = "signup"
        await m.check()
        XCTAssertEqual(m.displayState(for: signup), .allowed)
        XCTAssertEqual(StubProtocol.requests.count, 3)
    }
}
