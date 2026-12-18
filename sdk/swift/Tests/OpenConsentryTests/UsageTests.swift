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

    func testClickwrapExamplesCompile() throws {
        let client = try ConsentClient(baseURL: URL(string: "https://consent.example.com")!, token: "oc_ct_x")
        _ = Paywall(client: client, gate: try JSONDecoder().decode(GateResult.self, from: Data(Fixtures.allow.utf8)))
        _ = TermsLink(client: client)
    }
}

/// The README's paywall example: the app draws the sentence and its links.
private struct Paywall: View {
    let client: ConsentClient
    let gate: GateResult // from client.checkGate("checkout")
    @StateObject private var reader: ConsentDocumentReader

    init(client: ConsentClient, gate: GateResult) {
        self.client = client
        self.gate = gate
        _reader = StateObject(wrappedValue: ConsentDocumentReader(client: client))
    }

    var body: some View {
        let docs = clickwrapDocuments(gate) // pending contracts and notices
        VStack(spacing: 8) {
            Button("Subscribe") { Task { await subscribe() } }
            if !docs.isEmpty {
                Text(sentence(docs))
                    .font(.footnote)
                    .foregroundColor(.secondary)
                    .environment(\.openURL, OpenURLAction { url in
                        guard let i = Int(url.absoluteString.dropFirst(4)), docs.indices.contains(i) else { return .systemAction }
                        let doc = docs[i]
                        Task { try? await reader.openDocument(doc.document, version: doc.version, language: doc.language) }
                        return .handled
                    })
            }
        }
        .documentReaderSheet(reader)
    }

    /// "By tapping Subscribe you agree to Terms of use and Privacy notice."
    func sentence(_ docs: [ConsentDocument]) -> AttributedString {
        var s = AttributedString("By tapping Subscribe you agree to ")
        for (i, doc) in docs.enumerated() {
            if i > 0 { s += AttributedString(i == docs.count - 1 ? " and " : ", ") }
            var link = AttributedString(doc.title)
            link.link = URL(string: "doc:\(i)")
            s += link
        }
        return s + AttributedString(".")
    }

    func subscribe() async {
        do {
            _ = try await client.recordClickwrap(gate: gate, actionLabel: "Subscribe", surface: "paywall")
            // Now start the purchase.
        } catch let e as ConsentError where e.requiresExplicitConsent {
            // e.documents need explicit consent: show them with ConsentGate first, then check the gate again.
            _ = e.documents
        } catch {
            // Fail closed: do not start the purchase.
        }
    }
}

/// The README's single document example.
private struct TermsLink: View {
    let client: ConsentClient
    @StateObject private var reader: ConsentDocumentReader

    init(client: ConsentClient) {
        self.client = client
        _reader = StateObject(wrappedValue: ConsentDocumentReader(client: client))
    }

    var body: some View {
        VStack {
            Button("Terms of use") {
                Task { try? await reader.openDocument("terms") }
            }
            Button("Open in the browser") {
                Task { if let url = try? await client.documentUrl("terms") { _ = url } }
            }
        }
        .documentReaderSheet(reader, labels: .tr)
    }
}
