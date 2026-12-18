import Foundation
import XCTest
@testable import OpenConsentry
@testable import OpenConsentryUI

@MainActor
final class DocumentReaderTests: XCTestCase {
    func client() -> ConsentClient {
        try! ConsentClient(baseURL: URL(string: "https://consent.example.com")!, token: "oc_ct_x", timeout: 0.5,
                           session: StubProtocol.session())
    }

    func testMarksOpenedOnlyOnceShown() async throws {
        StubProtocol.set { _ in .respond(200, Fixtures.document) }
        let c = client()
        let reader = ConsentDocumentReader(client: c)
        reader.openDocument("terms", version: 3, language: "en")
        await reader.loading?.value
        XCTAssertEqual(StubProtocol.requests.first?.request.url?.absoluteString,
                       "https://consent.example.com/v1/client/documents/terms?version=3&language=en")
        let doc = try XCTUnwrap(reader.document)
        XCTAssertEqual(doc.title, "Terms of use")
        XCTAssertTrue(c.openedDocuments.isEmpty, "fetched but not on screen yet")
        reader.didPresent(doc)
        XCTAssertEqual(c.openedDocuments, ["terms"])
        reader.close()
        XCTAssertNil(reader.document)
        reader.didPresent(doc)
        XCTAssertEqual(c.openedDocuments, ["terms"])
    }

    func testFetchFailureShowsTheErrorAndTryAgainFetchesAgain() async {
        StubProtocol.set { _ in .respond(404, #"{"error":{"code":"not_found","message":"no such document"}}"#) }
        let c = client()
        let reader = ConsentDocumentReader(client: c)
        reader.openDocument("gone")
        await reader.loading?.value
        XCTAssertNil(reader.document)
        XCTAssertEqual(reader.phase, .failed, "the reader shows the error with Try again")
        XCTAssertTrue(c.openedDocuments.isEmpty)

        StubProtocol.set { _ in .respond(200, Fixtures.document) }
        reader.retry()
        XCTAssertEqual(reader.phase, .loading)
        await reader.loading?.value
        XCTAssertEqual(reader.phase, .shown)
        XCTAssertEqual(StubProtocol.requests.first?.request.url?.path, "/v1/client/documents/gone")
        reader.close()
        XCTAssertEqual(reader.phase, .closed)
    }

    func testShowsLoadingAtOnceThenTheDocumentWithItsTheme() async throws {
        let withTheme = Fixtures.document.replacingOccurrences(
            of: ##""sha256":"abc","##, with: ##""sha256":"abc","theme":{"light":{"accent":"#2563EB"},"dark":{}},"##)
        StubProtocol.set { _ in .delayed(0.2, 200, withTheme) }
        let reader = ConsentDocumentReader(client: client())
        reader.openDocument("terms")
        XCTAssertEqual(reader.phase, .loading, "at once")
        XCTAssertNil(reader.document)
        await reader.loading?.value
        XCTAssertEqual(reader.phase, .shown)
        XCTAssertEqual(reader.document?.theme?.light.accent, "#2563EB")
    }

    func testCloseDropsAnAnswerStillOnItsWay() async throws {
        StubProtocol.set { _ in .delayed(0.2, 200, Fixtures.document) }
        let reader = ConsentDocumentReader(client: client())
        reader.openDocument("terms")
        let pending = try XCTUnwrap(reader.loading)
        try await Task.sleep(nanoseconds: 50_000_000)
        reader.close()
        await pending.value
        XCTAssertNil(reader.document)
        XCTAssertEqual(reader.phase, .closed)
    }

    func testALaterOpenReplacesAnEarlierOne() async throws {
        StubProtocol.set { seen in
            seen.request.url!.path.hasSuffix("/slow") ? .delayed(0.2, 200, Fixtures.document) : .respond(200, Fixtures.document)
        }
        let reader = ConsentDocumentReader(client: client())
        reader.openDocument("slow")
        let first = try XCTUnwrap(reader.loading)
        reader.openDocument("terms")
        await reader.loading?.value
        await first.value
        XCTAssertEqual(reader.phase, .shown)
        reader.didPresent(try XCTUnwrap(reader.document))
        XCTAssertEqual(reader.client.openedDocuments, ["terms"])
    }
}
