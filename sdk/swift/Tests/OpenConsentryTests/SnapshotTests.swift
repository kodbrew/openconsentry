#if canImport(AppKit) && !targetEnvironment(macCatalyst)
import AppKit
import SwiftUI
import XCTest
@testable import OpenConsentry
@testable import OpenConsentryUI

/// Renders the gate's states with ImageRenderer and compares them with the PNGs in `__Snapshots__`.
///
/// Text rendering differs between macOS versions, so the images are compared only on the macOS version
/// they were recorded on (`__Snapshots__/os.txt`); elsewhere each state still renders as a smoke test.
/// Record again with `OC_RECORD_SNAPSHOTS=1 swift test --filter SnapshotTests`. With `OC_SNAPSHOT_OUT=<dir>`
/// every rendered image is also written there.
@MainActor
final class SnapshotTests: XCTestCase {
    nonisolated static let phone = CGSize(width: 390, height: 844)
    nonisolated static let large = CGSize(width: 1024, height: 768)

    private var snapshotDir: URL {
        URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("__Snapshots__")
    }

    private var osVersion: String {
        let v = ProcessInfo.processInfo.operatingSystemVersion
        return "\(v.majorVersion).\(v.minorVersion)"
    }

    private func gateModel(_ gateJSON: String) async -> ConsentGateModel {
        StubProtocol.set { _ in .respond(200, gateJSON) }
        let client = try! ConsentClient(baseURL: URL(string: "https://consent.example.com")!, token: "oc_ct_x",
                                        timeout: 0.5, session: StubProtocol.session())
        let m = ConsentGateModel(client: client, gate: "signup", language: "en")
        await m.check()
        return m
    }

    static func doc(_ key: String, _ title: String, version: Int, accepted: Int? = nil, required: Bool = true,
                    language: String = "en") -> String {
        """
        {"document":"\(key)","document_id":"d-\(key)","name":"\(key)","kind":"terms","required":\(required),
         "status":"missing","version_id":"v-\(key)","version":\(version),"backdated":false,"language":"\(language)",
         "title":"\(title)","body_html":"<p>text</p>","sha256":"sha","accepted_version":\(accepted.map(String.init) ?? "null")}
        """
    }

    static let enDocs = (
        [doc("terms", "Terms of Use", version: 3), doc("privacy", "Privacy Notice", version: 4, accepted: 3)],
        [doc("marketing", "Marketing emails", version: 1, required: false)]
    )
    static let trDocs = (
        [doc("terms", "Kullanım Koşulları", version: 3, language: "tr"),
         doc("privacy", "Kişisel Verilerin İşlenmesine İlişkin Aydınlatma Metni", version: 4, accepted: 3, language: "tr")],
        [doc("marketing", "Ticari elektronik ileti izni", version: 1, required: false, language: "tr")]
    )

    enum Progress { case none, partial, ready }

    private func form(_ progress: Progress, tr: Bool = false, saveError: Bool = false) async -> ConsentGateModel {
        let docs = tr ? Self.trDocs : Self.enDocs
        let m = await gateModel(Fixtures.gate("consent_required", pending: docs.0, optional: docs.1))
        let d = m.documents
        switch progress {
        case .none:
            break
        case .partial:
            m.readAndAccept(d[0])
            m.didOpen(d[1])
        case .ready:
            m.readAndAccept(d[0])
            m.readAndAccept(d[1])
        }
        return m
    }

    private func render<V: View>(_ name: String, _ view: V, size: CGSize = phone, dark: Bool = false,
                                 theme: OpenConsentryTheme = OpenConsentryTheme()) throws {
        let resolved = ResolvedTheme.resolve(code: theme, server: nil, dark: dark, warn: false)
        let root = view
            .environment(\.ocResolved, resolved)
            .environment(\.ocStaticLayout, true)
            .environment(\.colorScheme, dark ? .dark : .light)
            .frame(width: size.width, height: size.height)
            .background(resolved.background)
        let r = ImageRenderer(content: root)
        r.scale = 1
        r.proposedSize = ProposedViewSize(size)
        let image = try XCTUnwrap(r.cgImage, "\(name) did not render")
        XCTAssertEqual(image.width, Int(size.width))
        let png = try XCTUnwrap(NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:]))

        if let out = ProcessInfo.processInfo.environment["OC_SNAPSHOT_OUT"] {
            try png.write(to: URL(fileURLWithPath: out).appendingPathComponent("\(name).png"))
        }
        let ref = snapshotDir.appendingPathComponent("\(name).png")
        if ProcessInfo.processInfo.environment["OC_RECORD_SNAPSHOTS"] == "1" {
            try FileManager.default.createDirectory(at: snapshotDir, withIntermediateDirectories: true)
            try png.write(to: ref)
            try Data(osVersion.utf8).write(to: snapshotDir.appendingPathComponent("os.txt"))
            return
        }
        let recordedOn = (try? String(contentsOf: snapshotDir.appendingPathComponent("os.txt"), encoding: .utf8)) ?? ""
        guard recordedOn.trimmingCharacters(in: .whitespacesAndNewlines) == osVersion,
              let want = NSBitmapImageRep(data: try Data(contentsOf: ref))?.cgImage else { return }
        XCTAssertLessThanOrEqual(difference(image, want), 0.002, "\(name) differs from its snapshot")
    }

    /// The share of pixels that differ by more than a small amount in any channel.
    private func difference(_ a: CGImage, _ b: CGImage) -> Double {
        guard a.width == b.width, a.height == b.height else { return 1 }
        func pixels(_ i: CGImage) -> [UInt8] {
            var buf = [UInt8](repeating: 0, count: i.width * i.height * 4)
            let ctx = CGContext(data: &buf, width: i.width, height: i.height, bitsPerComponent: 8, bytesPerRow: i.width * 4,
                                space: CGColorSpace(name: CGColorSpace.sRGB)!,
                                bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
            ctx.draw(i, in: CGRect(x: 0, y: 0, width: i.width, height: i.height))
            return buf
        }
        let p = pixels(a), q = pixels(b)
        var off = 0
        for i in stride(from: 0, to: p.count, by: 4) {
            if (0..<3).contains(where: { abs(Int(p[i + $0]) - Int(q[i + $0])) > 24 }) { off += 1 }
        }
        return Double(off) / Double(a.width * a.height)
    }

    private func gate(_ m: ConsentGateModel, _ labels: ConsentLabels = .en) -> some View {
        ConsentForm(model: m, labels: labels, configure: {})
    }

    private let blue = OpenConsentryTheme(accent: Color(.sRGB, red: 0x25 / 255, green: 0x63 / 255, blue: 0xEB / 255, opacity: 1))
    private let amber = OpenConsentryTheme(accent: Color(.sRGB, red: 0xF5 / 255, green: 0x9E / 255, blue: 0x0B / 255, opacity: 1))

    func testGateLightAndDark() async throws {
        for dark in [false, true] {
            let mode = dark ? "dark" : "light"
            try render("gate-\(mode)-phone-disabled", gate(await form(.none)), dark: dark)
            try render("gate-\(mode)-phone-partial", gate(await form(.partial)), dark: dark)
            try render("gate-\(mode)-phone-enabled", gate(await form(.ready)), dark: dark)
            try render("gate-\(mode)-large-partial", gate(await form(.partial)), size: Self.large, dark: dark)
        }
    }

    func testGateCustomAccents() async throws {
        for (name, theme) in [("blue", blue), ("amber", amber)] {
            for dark in [false, true] {
                try render("gate-accent-\(name)-\(dark ? "dark" : "light")", gate(await form(.ready)), dark: dark, theme: theme)
            }
        }
        var rounded = blue
        rounded.cornerRadius = 16
        try render("gate-radius-16-blue", gate(await form(.partial)), theme: rounded)
    }

    func testGateTurkish() async throws {
        try render("gate-tr-light-phone-disabled", gate(await form(.none, tr: true), .tr))
        try render("gate-tr-dark-phone-enabled", gate(await form(.ready, tr: true), .tr), dark: true)
    }

    func testGateStates() async throws {
        for dark in [false, true] {
            let mode = dark ? "dark" : "light"
            try render("gate-loading-\(mode)", ConsentGateDefaults.LoadingView(labels: .en, skeletonAtOnce: true), dark: dark)
            try render("gate-error-\(mode)", GatePage(labels: .en, header: false) {
                StateView(kind: .error, title: ConsentLabels.en.errorTitle, message: ConsentLabels.en.errorMessage,
                          actionLabel: ConsentLabels.en.retry, actionIcon: "arrow.clockwise") {}
            }, dark: dark)
        }
        try render("gate-error-large", GatePage(labels: .en, header: false) {
            StateView(kind: .error, title: ConsentLabels.en.errorTitle, message: ConsentLabels.en.errorMessage,
                      actionLabel: ConsentLabels.en.retry, actionIcon: "arrow.clockwise") {}
        }, size: Self.large)
        let empty = await gateModel(Fixtures.gate("consent_required"))
        try render("gate-empty-light", gate(empty))
    }

    func testReaderStates() throws {
        let doc = try JSONDecoder().decode(ConsentDocument.self, from: Data(Self.doc("terms", "Terms of Use", version: 3).utf8))
        try render("reader-loading-light", Reader(content: .loading(doc), labels: .en, onClose: {}))
        try render("reader-error-dark", Reader(content: .failed, labels: .en, onClose: {}, onRetry: {}), dark: true)
        var empty = doc
        empty.bodyHtml = ""
        try render("reader-empty-light", Reader(content: .loaded(empty), labels: .en, onClose: {}))
    }
}
#endif
