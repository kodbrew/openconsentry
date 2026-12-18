#if canImport(AppKit) && !targetEnvironment(macCatalyst)
import WebKit
import XCTest
@testable import OpenConsentry
@testable import OpenConsentryUI

/// The reader's locked-down web view (no page scripts, a content security policy, the script in the app's
/// world) still reports the end of the text.
@MainActor
final class ReaderWebViewTests: XCTestCase {
    func testTheLockedDownPageStillReportsTheEndAndRunsNoPageScript() async throws {
        let doc = ConsentDocument(document: "terms", versionId: "v1", title: "Terms",
                                  bodyHtml: "<p>Short.</p><script>document.title = 'page script ran'</script>")
        let ended = expectation(description: "the end is reported")
        let coordinator = ReaderCoordinator(onEnd: { ended.fulfill() }, onProgress: { _ in })
        let view = coordinator.makeWebView(html: readerPage(doc, theme: ResolvedTheme.resolve(
            code: OpenConsentryTheme(), server: nil, dark: false, warn: false)))
        view.frame = CGRect(x: 0, y: 0, width: 390, height: 800)
        await fulfillment(of: [ended], timeout: 10)
        let title = try await view.evaluateJavaScript("document.title", in: nil, contentWorld: .defaultClient)
        XCTAssertNotEqual(title as? String, "page script ran")
        ReaderCoordinator.dismantle(view)
    }
}
#endif
