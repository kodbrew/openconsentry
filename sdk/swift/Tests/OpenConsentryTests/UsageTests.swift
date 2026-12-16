import SwiftUI
import XCTest
import OpenConsentry
import OpenConsentryUI

/// The README's examples compile against the public API.
@MainActor
final class UsageTests: XCTestCase {
    func testReadmeExamplesCompile() throws {
        let client = try ConsentClient(baseURL: URL(string: "https://consent.example.com")!) {
            "oc_ct_from_backend"
        }
        _ = try ConsentClient(baseURL: URL(string: "https://consent.example.com")!, token: "oc_ct_x")

        _ = ConsentGate(client: client, gate: "signup", language: "tr", labels: .tr) {
            Text("form")
        }
        var labels = ConsentLabels.en
        labels.submit = "Next"
        _ = ConsentGate(
            client: client,
            gate: "signup",
            labels: labels,
            offerOptional: true,
            metadata: ["screen": "signup"],
            onAllow: { res, receipt in _ = (res.gate, receipt?.replayed) },
            onError: { error in _ = error },
            loading: { ProgressView() }
        ) {
            Text("form")
        }
    }
}
