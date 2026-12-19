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
        m.didOpen(doc)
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
        m.didOpen(doc)
        m.acceptInReader(doc)
        XCTAssertNil(m.openDocument)
        XCTAssertTrue(m.opened.contains(doc.versionId))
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
        m.readAndAccept(m.documents[0])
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
        m.readAndAccept(m.documents[0])
        m.didOpen(m.documents[1])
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
        m.readAndAccept(m.documents[0])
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
        m.readAndAccept(m.documents[0])
        await m.submit()
        XCTAssertEqual(checks, 2)
        XCTAssertEqual(m.state, .allowed)
    }

    func testRecordRefusedReportsChecksAgainAndShowsTheSaveError() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) },
              record: { .respond(409, #"{"error":{"code":"version_mismatch","message":"gone"}}"#) })
        let m = model()
        await m.check()
        m.readAndAccept(m.documents[0])
        await m.submit()
        XCTAssertEqual((errors.first as? ConsentError)?.code, "version_mismatch")
        XCTAssertNotNil(consentState(m), "shown again after the new check")
        XCTAssertTrue(m.agreed.isEmpty, "the form starts over")
        XCTAssertTrue(m.saveError)
        XCTAssertFalse(m.busy)
    }

    func testSaveErrorKeepsTheFormAndRetriesWithTheSameKey() async throws {
        var records = 0
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) },
              record: {
                  records += 1
                  return records <= 2 ? .respond(503, "") : .respond(201, Fixtures.receipt(gate: Fixtures.allow))
              })
        let m = model()
        await m.check()
        m.readAndAccept(m.documents[0])
        await m.submit()
        XCTAssertEqual(records, 2, "one automatic retry")
        XCTAssertTrue(m.saveError)
        XCTAssertTrue(m.agreed.contains(self.versionId(terms)), "the answers stay")
        XCTAssertTrue(m.ready, "Continue stays enabled for the retry")
        XCTAssertEqual(errors.count, 1)

        await m.submit()
        XCTAssertEqual(m.state, .allowed)
        XCTAssertFalse(m.saveError)
        let keys = StubProtocol.requests.filter { $0.request.url!.path.hasSuffix("/consents") }
            .compactMap { $0.json?["idempotency_key"] as? String }
        XCTAssertEqual(keys.count, 3)
        XCTAssertEqual(Set(keys).count, 1, "the retry reuses the idempotency key")
    }

    func recordKeys() -> [String] {
        StubProtocol.requests.filter { $0.request.url!.path.hasSuffix("/consents") }
            .compactMap { $0.json?["idempotency_key"] as? String }
    }

    func testAChangedPresentationTakesANewKey() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms], optional: [self.news])) },
              record: { .respond(503, "") })
        let m = model()
        await m.check()
        m.readAndAccept(m.documents[0])
        await m.submit()
        await m.submit()
        // The person opens the optional document in between: the presentation, and so the body, changes.
        m.open(m.documents[1])
        m.didOpen(m.documents[1])
        m.close()
        await m.submit()
        let keys = recordKeys()
        XCTAssertEqual(keys.count, 6, "two attempts per Continue")
        XCTAssertEqual(Set(keys[0..<4]).count, 1, "the same body keeps its key")
        XCTAssertEqual(keys[4], keys[5])
        XCTAssertNotEqual(keys[4], keys[0], "another body takes a new key")
    }

    func testAChangedRequestAfterALostSaveOpensWhenTheSaveLanded() async throws {
        var checks = 0
        serve(check: {
                  checks += 1
                  // The first save reached the server; its answer was lost.
                  return checks == 1 ? .respond(200, Fixtures.gate("consent_required", pending: [self.terms],
                                                                    optional: [self.news]))
                                     : .respond(200, Fixtures.allow)
              },
              record: { .respond(503, "") })
        let m = model()
        await m.check()
        m.readAndAccept(m.documents[0])
        await m.submit()
        m.open(m.documents[1])
        m.didOpen(m.documents[1])
        m.close()
        await m.submit()
        XCTAssertEqual(m.state, .allowed)
        XCTAssertEqual(checks, 2, "the gate is asked before a new key")
        XCTAssertEqual(recordKeys().count, 2, "nothing is recorded twice")
        XCTAssertNil(allowed.last?.1)
    }

    func testChangedDecisionsAfterALostSaveAreRecordedWithANewKey() async throws {
        var checks = 0
        var records = 0
        serve(check: {
                  checks += 1
                  return .respond(200, Fixtures.gate("consent_required", pending: [self.terms], optional: [self.news]))
              },
              record: {
                  records += 1
                  // Both attempts land; their answers time out.
                  return records <= 2 ? .respond(504, "") : .respond(201, Fixtures.receipt(gate: Fixtures.allow))
              })
        let m = model()
        await m.check()
        m.readAndAccept(m.documents[0])
        m.readAndAccept(m.documents[1]) // marketing accepted
        await m.submit()
        m.toggle(m.documents[1]) // and unticked: a new choice
        await m.submit()
        XCTAssertEqual(m.state, .allowed)
        XCTAssertEqual(checks, 1, "changed decisions are sent without asking first")
        let keys = recordKeys()
        XCTAssertEqual(keys.count, 3)
        XCTAssertNotEqual(keys[2], keys[0])
        let last = StubProtocol.requests.filter { $0.request.url!.path.hasSuffix("/consents") }.last?.json
        let news = (last?["decisions"] as? [[String: Any]])?.first { $0["document"] as? String == "news" }
        XCTAssertEqual(news?["action"] as? String, "decline")
    }

    func testALandedSaveIsNeverRecordedAgainEvenWhenTheGateNowAsksForMore() async throws {
        var checks = 0
        serve(check: {
                  checks += 1
                  // The save landed; meanwhile a new required document was published.
                  return checks == 1 ? .respond(200, Fixtures.gate("consent_required", pending: [self.terms],
                                                                    optional: [self.news]))
                                     : .respond(200, Fixtures.gate("consent_required", pending: [self.privacy]))
              },
              record: { .respond(502, "") })
        let m = model()
        await m.check()
        m.readAndAccept(m.documents[0])
        await m.submit()
        m.open(m.documents[1])
        m.didOpen(m.documents[1])
        m.close()
        await m.submit()
        XCTAssertEqual(recordKeys().count, 2, "no second recording")
        XCTAssertEqual(consentState(m)?.pending.map(\.document), ["privacy"])
        XCTAssertTrue(allowed.isEmpty)
    }

    func testChangedMetadataTakesANewKey() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) },
              record: { .respond(503, "") })
        let m = model(metadata: ["screen": "signup"])
        await m.check()
        m.readAndAccept(m.documents[0])
        await m.submit()
        m.metadata = ["screen": "onboarding"]
        await m.submit()
        let keys = recordKeys()
        XCTAssertEqual(keys.count, 4)
        XCTAssertNotEqual(keys[0], keys[2])
    }

    func testAnotherGateForgetsTheKey() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) },
              record: { .respond(503, "") })
        let m = model()
        await m.check()
        m.readAndAccept(m.documents[0])
        await m.submit()
        m.gate = "checkout"
        await m.check()
        m.gate = "signup"
        await m.check()
        // The same answers on the same gate again: a new form, so a new key.
        m.readAndAccept(m.documents[0])
        await m.submit()
        let keys = recordKeys()
        XCTAssertEqual(keys.count, 4)
        XCTAssertNotEqual(keys[0], keys[2])
    }

    func versionId(_ doc: String) -> String {
        (try? JSONDecoder().decode(ConsentDocument.self, from: Data(doc.utf8)))?.versionId ?? ""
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

    /// Try again runs the check through `perform`, as the error view's button does. Only the view's
    /// onDisappear calls stopWork; a state change alone never cancels the retry.
    func testTryAgainThroughPerformReachesAFinalState() async throws {
        var checks = 0
        serve(check: {
            checks += 1
            return checks == 1 ? .respond(403, "") : .delayed(0.05, 200, Fixtures.allow)
        })
        let m = model()
        await m.check()
        XCTAssertEqual(m.state, .error)
        m.perform { await m.check() }
        XCTAssertEqual(m.state, .error, "the retry starts on the next turn")
        for _ in 0..<100 where m.state != .allowed {
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        XCTAssertEqual(m.state, .allowed)
        XCTAssertEqual(allowed.count, 1)
    }

    func testNetworkFailureFailsClosed() async {
        serve(check: { .fail(URLError(.notConnectedToInternet)) })
        let m = model()
        await m.check()
        XCTAssertEqual(m.state, .error)
        XCTAssertEqual((errors.first as? ConsentError)?.code, "network")
        XCTAssertEqual((errors.first as? ConsentError)?.status, 0)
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
        XCTAssertEqual(ConsentLabels.tr.submit, "Devam")
        XCTAssertEqual(ConsentLabels.tr.read, "Oku")
        XCTAssertEqual(ConsentLabels.tr.agree, "Okudum, kabul ediyorum.")
        XCTAssertEqual(ConsentLabels.tr.readFirst, "Kabul etmek için metni açıp okuyun.")
        XCTAssertEqual(ConsentLabels.en.read, "Read")
        XCTAssertEqual(ConsentLabels.en.agree, "I have read and accept this.")
        XCTAssertEqual(ConsentLabels.en.readFirst, "Open and read the text to accept it.")
        XCTAssertEqual(ConsentLabels.en.progressLine(accepted: 1, required: 2), "1 of 2 required accepted")
        XCTAssertEqual(ConsentLabels.en.progressLine(accepted: 2, required: 2), "2 of 2 required accepted")
        XCTAssertEqual(ConsentLabels.tr.progressLine(accepted: 1, required: 2), "2 zorunlu metinden 1 tanesi kabul edildi")
        XCTAssertEqual(ConsentLabels.en.versionLine(4, accepted: 3), "VERSION 4 · YOU ACCEPTED V3")
        XCTAssertEqual(ConsentLabels.en.versionLine(3, accepted: nil), "VERSION 3")
        XCTAssertEqual(ConsentLabels.en.versionLine(3, accepted: 3), "VERSION 3")
        XCTAssertEqual(ConsentLabels.tr.upper(ConsentLabels.tr.optional), "İSTEĞE BAĞLI", "Turkish upper-casing")
        XCTAssertEqual(ConsentLabels.tr.versionLine(4, accepted: 3), "SÜRÜM 4 · V3 KABUL EDİLMİŞTİ")
        XCTAssertEqual(ConsentLabels.tr.progressLine(accepted: 2, required: 2), "2 zorunlu metinden 2 tanesi kabul edildi")
        XCTAssertEqual(ConsentLabels.tr.intro, "Lütfen aşağıdaki metinleri okuyup kabul edin.")
        XCTAssertEqual(ConsentLabels.en.readerLine(3, language: "en"), "VERSION 3 · ENGLISH")
        XCTAssertEqual(ConsentLabels.tr.readerLine(3, language: "tr"), "SÜRÜM 3 · TÜRKÇE")
        XCTAssertEqual(ConsentLabels.tr.optional, "İsteğe bağlı")
        var custom = ConsentLabels.en
        custom.submit = "Next"
        XCTAssertEqual(custom.title, "Before you continue")
    }

    func testABadLabelNeverCrashes() {
        var l = ConsentLabels.en
        l.progress = "%@ of %2$d, %d%%"
        XCTAssertEqual(l.progressLine(accepted: 1, required: 2), "%@ of 2, 1%%")
        l.version = "v%d (%d)"
        XCTAssertEqual(l.versionLine(3, accepted: nil), "V3 (%D)")
        XCTAssertEqual(formatLabel("%1$d/%2$d", 1, 2), "1/2")
        XCTAssertEqual(formatLabel("%2$d zorunlu metinden %1$d", 1, 2), "2 zorunlu metinden 1")
    }

    func testAnEmptyBodyHasNoText() {
        XCTAssertFalse(hasText(ConsentDocument(document: "t", versionId: "v", title: "T", bodyHtml: " \n ")))
        XCTAssertFalse(hasText(ConsentDocument(document: "t", versionId: "v", title: "T")))
        XCTAssertTrue(hasText(ConsentDocument(document: "t", versionId: "v", title: "T", bodyHtml: "<p>x</p>")))
    }

    func testLeavingTheScreenCancelsTheButtonsWork() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) },
              record: { .delayed(0.3, 201, Fixtures.receipt(gate: Fixtures.allow)) })
        let m = model()
        await m.check()
        m.readAndAccept(m.documents[0])
        m.perform { await m.submit() }
        try await Task.sleep(nanoseconds: 50_000_000)
        m.stopWork()
        try await Task.sleep(nanoseconds: 500_000_000)
        XCTAssertTrue(allowed.isEmpty, "no onAllow after the gate left the screen")
        XCTAssertTrue(errors.isEmpty)
        XCTAssertNotEqual(m.state, .allowed)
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

    func testReaderPageEscapesTheLanguageAndCarriesTheTheme() throws {
        var doc = try JSONDecoder().decode(ConsentDocument.self, from: Data(terms.utf8))
        doc.title = "<b>T&C</b>"
        doc.language = "en\"><script>"
        let theme = ResolvedTheme.resolve(code: OpenConsentryTheme(), server: nil, dark: true, warn: false)
        let html = readerPage(doc, theme: theme, textScale: 1.25)
        XCTAssertFalse(html.contains("<b>T&C</b>"), "the title is in the native header, not the page")
        XCTAssertTrue(html.contains(#"lang="en&quot;&gt;&lt;script&gt;""#))
        XCTAssertTrue(html.contains("<main><p>text</p></main>"))
        XCTAssertTrue(html.contains(#"content="default-src 'none'; style-src 'unsafe-inline'; img-src https: data:""#))
        XCTAssertFalse(html.contains("<script"), "the reader's script is injected, not part of the page")
        XCTAssertTrue(readerScript.contains("messageHandlers.openconsentry"))
        XCTAssertTrue(readerScript.contains("postMessage('end')"))
        XCTAssertTrue(html.contains("--oc-text:#E8EBF3"))
        XCTAssertTrue(html.contains("--oc-surface:#151A2E"))
        XCTAssertTrue(html.contains("--oc-accent-text:#3FB9A7"))
        XCTAssertTrue(html.contains("--oc-divider:#353C54"))
        XCTAssertTrue(html.contains("color-scheme:dark"))
        XCTAssertTrue(html.contains("calc(16px * 1.250)"))
        XCTAssertTrue(html.contains(#"id="oc-end""#), "the end marker after the last element")
    }

    // MARK: Scrolling rule and presentation

    func testWithoutScrollRequiredOpeningUnlocks() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) })
        let m = model()
        await m.check()
        let doc = try XCTUnwrap(m.documents.first)
        XCTAssertFalse(m.scrollRequired, "default off")
        XCTAssertFalse(m.isUnlocked(doc))
        m.didOpen(doc)
        XCTAssertTrue(m.isUnlocked(doc))
        m.open(doc)
        m.acceptInReader(doc)
        XCTAssertTrue(m.agreed.contains(doc.versionId))
    }

    func testTheGatesScrollSettingLocksUntilTheEnd() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms],
                                                   extra: #""require_scroll_to_end":true"#)) })
        let m = model()
        await m.check()
        let doc = try XCTUnwrap(m.documents.first)
        XCTAssertTrue(m.scrollRequired)
        m.open(doc)
        m.didOpen(doc)
        XCTAssertFalse(m.isUnlocked(doc), "opened is not enough")
        m.acceptInReader(doc)
        XCTAssertFalse(m.agreed.contains(doc.versionId), "Accept is ignored before the end")
        XCTAssertNotNil(m.openDocument)
        m.reachedEnd(doc)
        XCTAssertTrue(m.isUnlocked(doc))
        m.acceptInReader(doc)
        XCTAssertTrue(m.agreed.contains(doc.versionId))
        XCTAssertNil(m.openDocument)
    }

    /// DocumentCard shows "Read again" and "✓ Read" from the same `unlocked` as the box, so a partial
    /// read leaves the card on Read, as on every platform.
    func testAPartialReadLeavesTheDocumentLockedSoTheCardStillSaysRead() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms],
                                                   extra: #""require_scroll_to_end":true"#)) })
        let m = model()
        await m.check()
        let doc = try XCTUnwrap(m.documents.first)
        m.open(doc)
        m.didOpen(doc)
        m.readerProgressed(doc, 0.5)
        m.close()
        XCTAssertFalse(m.isUnlocked(doc), "a partial read: still Read")
        m.open(doc)
        m.didOpen(doc)
        m.reachedEnd(doc)
        m.close()
        XCTAssertTrue(m.isUnlocked(doc), "read to the end: Read again")
    }

    /// Reading to the end is evidence, so the reader never starts a new open where an earlier one
    /// stopped: every open starts with no progress and Accept locked, for the same document after a
    /// partial read, after reaching the end, and for another document.
    func testEveryReaderOpenStartsWithNoProgressAndAcceptLocked() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms, self.privacy],
                                                   extra: #""require_scroll_to_end":true"#)) })
        let m = model()
        await m.check()
        let terms = try XCTUnwrap(m.documents.first)
        let privacy = try XCTUnwrap(m.documents.last)

        func assertFreshOpen(_ doc: ConsentDocument, _ what: String, line: UInt = #line) {
            m.open(doc)
            m.didOpen(doc)
            XCTAssertEqual(m.openDocument, doc, what, line: line)
            XCTAssertEqual(m.readerProgress, 0, "\(what): progress starts at 0", line: line)
            XCTAssertFalse(m.readerAtEnd, "\(what): the end is not reached yet", line: line)
            XCTAssertFalse(m.canAcceptInReader, "\(what): Accept is locked", line: line)
            m.acceptInReader(doc)
            XCTAssertFalse(m.agreed.contains(doc.versionId), "\(what): Accept is ignored", line: line)
            XCTAssertNotNil(m.openDocument, "\(what): the reader stays open", line: line)
        }

        // Part of the way down, then closed.
        assertFreshOpen(terms, "first open")
        m.readerProgressed(terms, 0.4)
        XCTAssertEqual(m.readerProgress, 0.4)
        m.close()

        // The same document again: from the top.
        assertFreshOpen(terms, "same document, after a partial read")

        // To the end, then closed without accepting.
        m.readerProgressed(terms, 0.9)
        m.reachedEnd(terms)
        XCTAssertEqual(m.readerProgress, 1)
        XCTAssertTrue(m.canAcceptInReader)
        m.close()
        XCTAssertTrue(m.isUnlocked(terms), "the box stays unlocked")

        // The same document once more: the end reached before does not carry over.
        assertFreshOpen(terms, "same document, after reaching the end")
        m.close()

        // Another document after one was read to the end.
        assertFreshOpen(privacy, "another document")
        m.close()

        // Accept in an open that reached the end works, and sends the scroll evidence.
        m.open(terms)
        m.didOpen(terms)
        m.reachedEnd(terms)
        m.acceptInReader(terms)
        XCTAssertTrue(m.agreed.contains(terms.versionId))
        XCTAssertNil(m.openDocument)
        XCTAssertEqual(m.presentation.scrolledDocuments, ["terms"])
    }

    /// The end reached earlier in the same gate session stays evidence after the reader is opened again
    /// and closed before the end: the box stays unlocked and the document is in `scrolled_documents`.
    func testTheEndReachedEarlierInTheSameSessionStaysEvidence() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms],
                                                   extra: #""require_scroll_to_end":true"#)) },
              record: { .respond(201, Fixtures.receipt(gate: Fixtures.allow)) })
        let m = model()
        await m.check()
        let doc = try XCTUnwrap(m.documents.first)
        m.open(doc)
        m.didOpen(doc)
        m.reachedEnd(doc)
        m.close()
        m.open(doc)
        m.didOpen(doc)
        m.readerProgressed(doc, 0.2)
        m.close() // closed early
        XCTAssertTrue(m.isUnlocked(doc), "the box stays unlocked")
        m.toggle(doc)
        XCTAssertTrue(m.agreed.contains(doc.versionId))
        await m.submit()
        let body = try XCTUnwrap(StubProtocol.requests.last?.json)
        let p = try XCTUnwrap(body["presentation"] as? [String: Any])
        XCTAssertEqual(p["scrolled_documents"] as? [String], ["terms"])
    }

    /// Reading to the end is evidence for one gate session only: a new gate (a new view, an app
    /// relaunch) for the same documents starts with none, and so does the same gate shown again.
    func testANewGateSessionStartsWithNoScrollEvidence() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms],
                                                   extra: #""require_scroll_to_end":true"#)) })
        var a: ConsentGateModel? = model()
        await a!.check()
        let doc = try XCTUnwrap(a!.documents.first)
        a!.open(doc)
        a!.didOpen(doc)
        a!.reachedEnd(doc)
        a!.close()
        XCTAssertTrue(a!.isUnlocked(doc))
        // The same gate shown again checks again and starts over.
        await a!.check()
        XCTAssertFalse(a!.isUnlocked(doc), "the same gate shown again keeps no evidence")
        a = nil

        let b = model()
        await b.check()
        let again = try XCTUnwrap(b.documents.first)
        XCTAssertEqual(again.versionId, doc.versionId)
        XCTAssertFalse(b.isUnlocked(again), "the box is locked in a new gate")
        b.toggle(again)
        XCTAssertFalse(b.agreed.contains(again.versionId))
        XCTAssertEqual(b.presentation.scrolledDocuments, [])
        XCTAssertEqual(b.presentation.openedDocuments, [])
    }

    func testTheScreensOptionOverridesTheGate() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms],
                                                   extra: #""require_scroll_to_end":true"#)) })
        let m = model()
        m.requireScrollToEnd = false
        await m.check()
        let doc = try XCTUnwrap(m.documents.first)
        XCTAssertFalse(m.scrollRequired)
        m.didOpen(doc)
        XCTAssertTrue(m.isUnlocked(doc))

        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) })
        let n = model()
        n.requireScrollToEnd = true
        await n.check()
        XCTAssertTrue(n.scrollRequired, "on even though the gate says off")
        n.didOpen(try XCTUnwrap(n.documents.first))
        XCTAssertFalse(n.isUnlocked(try XCTUnwrap(n.documents.first)))
    }

    func testTheGateSendsAnExplicitPresentation() async throws {
        let gate = Fixtures.gate("consent_required", pending: [terms, privacy], optional: [news],
                                 extra: #""require_scroll_to_end":true"#)
        serve(check: { .respond(200, gate) }, record: { .respond(201, Fixtures.receipt(gate: Fixtures.allow)) })
        let m = model()
        await m.check()
        let docs = m.documents
        m.open(docs[0])
        m.reachedEnd(docs[0])
        m.acceptInReader(docs[0])
        m.reachedEnd(docs[1])
        m.toggle(docs[1])
        m.didOpen(docs[2]) // opened but not read to the end
        await m.submit()
        let body = try XCTUnwrap(StubProtocol.requests.last?.json)
        let p = try XCTUnwrap(body["presentation"] as? [String: Any])
        XCTAssertEqual(p["method"] as? String, "explicit")
        XCTAssertEqual(p["opened_documents"] as? [String], ["terms", "privacy", "news"])
        XCTAssertEqual(p["scrolled_documents"] as? [String], ["terms", "privacy"])
        XCTAssertEqual(p["scroll_required"] as? Bool, true)
        XCTAssertNil(p["action_label"])
        XCTAssertNil(p["surface"])
    }

    func testPresentationWithNothingOpenedIsStillSent() async throws {
        serve(check: { .respond(200, Fixtures.gate("allow", optional: [self.news])) },
              record: { .respond(201, Fixtures.receipt(gate: Fixtures.allow)) })
        let m = model(offerOptional: true)
        await m.check()
        await m.submit()
        let p = try XCTUnwrap(StubProtocol.requests.last?.json?["presentation"] as? [String: Any])
        XCTAssertEqual(p["opened_documents"] as? [String], [])
        XCTAssertEqual(p["scrolled_documents"] as? [String], [])
        XCTAssertEqual(p["scroll_required"] as? Bool, false)
    }

    func testTheWorkspaceThemeIsKeptFromTheCheck() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms],
                                                   extra: ##""theme":{"light":{"accent":"#2563EB"},"dark":{},"corner_radius":12}"##)) })
        let m = model()
        await m.check()
        XCTAssertEqual(m.serverTheme?.light.accent, "#2563EB")
        XCTAssertEqual(m.serverTheme?.cornerRadius, 12)
    }

    func testRequiredProgress() async throws {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms, self.privacy], optional: [self.news])) })
        let m = model()
        await m.check()
        XCTAssertEqual(m.requiredProgress.accepted, 0)
        XCTAssertEqual(m.requiredProgress.required, 2)
        m.readAndAccept(m.documents[0])
        m.didOpen(m.documents[2])
        m.toggle(m.documents[2])
        XCTAssertEqual(m.requiredProgress.accepted, 1, "optional ones do not count")
    }

    /// Shows the consent form and starts a submit whose answer (an allow
    /// receipt) arrives late.
    func startSlowSubmit(_ m: ConsentGateModel) async throws -> Task<Void, Never> {
        serve(check: { .respond(200, Fixtures.gate("consent_required", pending: [self.terms])) },
              record: { .delayed(0.3, 201, Fixtures.receipt(gate: Fixtures.allow)) })
        await m.check()
        let res = try XCTUnwrap(consentState(m))
        m.readAndAccept(res.pending[0])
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
        m.readAndAccept(try XCTUnwrap(consentState(m)).pending[0])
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

extension ConsentGateModel {
    /// Opens the document in the reader and accepts it there.
    func readAndAccept(_ doc: ConsentDocument) {
        open(doc)
        reachedEnd(doc)
        acceptInReader(doc)
    }
}
