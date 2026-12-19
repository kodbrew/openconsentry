import SwiftUI
import XCTest
@testable import OpenConsentry
@testable import OpenConsentryUI

/// One case of `sdk/theme-vectors.json`, the shared expectations of every SDK.
private struct Vector: Decodable {
    struct Scrim: Decodable {
        let color: String
        let alpha: Double
    }

    struct Derived: Decodable {
        let accentPressed, accentText, accentLine, disabledFill, disabledText, disabledOutline: String
        let subtleFill, divider, errorSurface: String
        let scrim: Scrim
        let accentNeedsEdge: Bool

        enum CodingKeys: String, CodingKey {
            case accentPressed = "accent_pressed", accentText = "accent_text", accentLine = "accent_line"
            case disabledFill = "disabled_fill", disabledText = "disabled_text", disabledOutline = "disabled_outline"
            case subtleFill = "subtle_fill", divider, errorSurface = "error_surface", scrim
            case accentNeedsEdge = "accent_needs_edge"
        }
    }

    let mode: String
    /// The code level alone; a vector with `code` and `server` has two levels instead.
    let input: [String: String]?
    let code: [String: String]?
    let server: [String: String]?
    let tokens: [String: String]
    let derived: Derived
    let failedChecks: [String]

    enum CodingKeys: String, CodingKey {
        case mode, input, code, server, tokens, derived, failedChecks = "failed_checks"
    }
}

final class ThemeTests: XCTestCase {
    private func vectors() throws -> [Vector] {
        // In this repository: sdk/swift/Tests/OpenConsentryTests/ThemeTests.swift -> sdk/theme-vectors.json.
        // In the openconsentry-swift mirror, which has no sdk/ folder, a copy sits at the package root, outside
        // every target (a file inside the test target would be an unhandled file).
        let package = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent()
        let copy = package.appendingPathComponent("theme-vectors.json")
        let url = FileManager.default.fileExists(atPath: copy.path)
            ? copy
            : package.deletingLastPathComponent().appendingPathComponent("theme-vectors.json")
        // Keys are snake_case, as on the wire; nothing else is read.
        return try JSONDecoder().decode([Vector].self, from: Data(contentsOf: url))
    }

    private func custom(_ input: [String: String]) -> ResolvedTheme.CustomTokens {
        func h(_ k: String) -> RGB8? { input[k].flatMap { RGB8(hex: $0) } }
        return ResolvedTheme.CustomTokens(
            accent: h("accent"), accentForeground: h("accent_foreground"), background: h("background"),
            surface: h("surface"), text: h("text"), secondaryText: h("secondary_text"), border: h("border"),
            error: h("error"))
    }

    func testDerivedColoursMatchTheSharedVectors() throws {
        let all = try vectors()
        XCTAssertGreaterThanOrEqual(all.count, 12)
        XCTAssertEqual(all.filter { $0.server != nil }.count, 4)
        for v in all {
            let levels = ResolvedTheme.merge(code: custom(v.input ?? v.code ?? [:]), server: custom(v.server ?? [:]))
            let r = ResolvedTheme.resolveColors(levels, dark: v.mode == "dark")
            let name = "\(v.mode) \(v.input ?? [:]) code \(v.code ?? [:]) server \(v.server ?? [:])"
            let t = r.tokens
            let tokens: [String: RGB8] = [
                "accent": t.accent, "accent_foreground": t.accentForeground, "background": t.background,
                "surface": t.surface, "text": t.text, "secondary_text": t.secondaryText, "border": t.border, "error": t.error,
            ]
            for (k, want) in v.tokens { XCTAssertEqual(tokens[k]?.description, want, "\(name) \(k)") }
            let d = v.derived
            XCTAssertEqual(r.accentPressed.description, d.accentPressed, "\(name) accentPressed")
            XCTAssertEqual(r.accentText.description, d.accentText, "\(name) accentText")
            XCTAssertEqual(r.accentLine.description, d.accentLine, "\(name) accentLine")
            XCTAssertEqual(r.disabledFill.description, d.disabledFill, "\(name) disabledFill")
            XCTAssertEqual(r.disabledText.description, d.disabledText, "\(name) disabledText")
            XCTAssertEqual(r.disabledOutline.description, d.disabledOutline, "\(name) disabledOutline")
            XCTAssertEqual(r.subtleFill.description, d.subtleFill, "\(name) subtleFill")
            XCTAssertEqual(r.divider.description, d.divider, "\(name) divider")
            XCTAssertEqual(r.errorSurface.description, d.errorSurface, "\(name) errorSurface")
            XCTAssertEqual(r.scrim.description, d.scrim.color, "\(name) scrim")
            XCTAssertEqual(r.scrimAlpha, d.scrim.alpha, "\(name) scrim alpha")
            XCTAssertEqual(r.accentNeedsEdge, d.accentNeedsEdge, "\(name) accentNeedsEdge")
            let failed = r.checks.filter { !$0.passed }.map(\.description)
            XCTAssertEqual(failed, v.failedChecks, name)
        }
    }

    func testDefaultThemesPassEveryContrastCheck() {
        for dark in [false, true] {
            let r = ResolvedTheme.resolveColors(.init(), dark: dark)
            XCTAssertEqual(r.checks.count, 11)
            for c in r.checks { XCTAssertTrue(c.passed, "\(dark ? "dark" : "light"): \(c)") }
            // Non-text parts reach 3:1 on both grounds too.
            for g in [r.tokens.surface, r.tokens.background] {
                XCTAssertGreaterThanOrEqual(RGB8.contrast(r.accentLine, g), 3)
                XCTAssertGreaterThanOrEqual(RGB8.contrast(r.accentText, g), 4.5)
            }
        }
        XCTAssertTrue(OpenConsentryTheme().validate(.light).isEmpty)
        XCTAssertTrue(OpenConsentryTheme().validate(.dark).isEmpty)
    }

    func testContrastAndMixMaths() {
        XCTAssertEqual(RGB8.contrast(.white, .black), 21, accuracy: 0.001)
        XCTAssertEqual(RGB8.contrast(.white, .white), 1, accuracy: 0.001)
        XCTAssertEqual(RGB8.contrast(RGB8(hex: 0x0E7A6D), .white), 5.22, accuracy: 0.01)
        XCTAssertEqual(RGB8.contrast(RGB8(hex: 0x596178), RGB8(hex: 0xF5F6F8)), 5.70, accuracy: 0.01)
        XCTAssertEqual(RGB8(hex: 0x000000).mix(.white, 0.5), RGB8(128, 128, 128), "127.5 rounds half up")
        XCTAssertEqual(RGB8(hex: 0x123456).mix(.white, 0), RGB8(hex: 0x123456))
        XCTAssertEqual(RGB8(hex: 0x123456).mix(.white, 1), .white)
        XCTAssertEqual(RGB8(hex: "#0e7a6d"), RGB8(hex: 0x0E7A6D))
        XCTAssertEqual(RGB8(hex: "0E7A6D"), RGB8(hex: 0x0E7A6D))
        XCTAssertNil(RGB8(hex: "#0E7A6"))
        XCTAssertNil(RGB8(hex: "red"))
        XCTAssertEqual(RGB8(hex: 0x0E7A6D).description, "#0E7A6D")
        XCTAssertEqual(ResolvedTheme.autoForeground(RGB8(hex: 0xF59E0B)), .night)
        XCTAssertEqual(ResolvedTheme.autoForeground(RGB8(hex: 0x2563EB)), .white)
        XCTAssertEqual(ResolvedTheme.autoForeground(RGB8(hex: 0x777777)), .black, "neither reaches 4.5:1")
    }

    func testCodeBeatsServerBeatsDefaultsPerToken() {
        let server = WorkspaceTheme(
            light: .init(accent: "#2563EB", surface: "#FAFAFA", text: "#101010"),
            dark: .init(accent: "#F59E0B"),
            cornerRadius: 16, fontFamily: nil)
        var code = OpenConsentryTheme()
        code.light.text = Color(.sRGB, red: 0x20 / 255, green: 0x20 / 255, blue: 0x20 / 255, opacity: 1)
        let light = ResolvedTheme.resolve(code: code, server: server, dark: false, warn: false)
        XCTAssertEqual(light.tokens.accent, RGB8(hex: 0x2563EB), "server")
        XCTAssertEqual(light.tokens.accentForeground, .white, "auto foreground for the server's accent")
        XCTAssertEqual(light.tokens.surface, RGB8(hex: 0xFAFAFA), "server")
        XCTAssertEqual(light.tokens.text, RGB8(hex: 0x202020), "code wins over the server")
        XCTAssertEqual(light.tokens.background, RGB8(hex: 0xF5F6F8), "default")
        XCTAssertEqual(light.cornerRadius, 16)

        let dark = ResolvedTheme.resolve(code: code, server: server, dark: true, warn: false)
        XCTAssertEqual(dark.tokens.accent, RGB8(hex: 0xF59E0B))
        XCTAssertEqual(dark.tokens.accentForeground, .night)
        XCTAssertEqual(dark.tokens.text, RGB8(hex: 0xE8EBF3), "code set only light")

        code.cornerRadius = 4
        XCTAssertEqual(ResolvedTheme.resolve(code: code, server: server, dark: false, warn: false).cornerRadius, 4)
        let none = ResolvedTheme.resolve(code: OpenConsentryTheme(), server: nil, dark: false, warn: false)
        XCTAssertEqual(none.tokens, ResolvedTheme.lightDefaults)
        XCTAssertEqual(none.cornerRadius, 8)
        XCTAssertNil(none.fontFamily)
    }

    func testAccentAndItsForegroundResolveAsAPair() {
        func hex(_ v: UInt32) -> Color {
            Color(.sRGB, red: Double(v >> 16 & 0xFF) / 255, green: Double(v >> 8 & 0xFF) / 255,
                  blue: Double(v & 0xFF) / 255, opacity: 1)
        }
        let amberPair = WorkspaceTheme(light: .init(accent: "#F59E0B", accentForeground: "#0E1222"),
                                       dark: .init(), cornerRadius: nil, fontFamily: nil)
        let fgOnly = WorkspaceTheme(light: .init(accentForeground: "#FFFFFF"), dark: .init(),
                                    cornerRadius: nil, fontFamily: nil)
        func resolve(_ code: OpenConsentryTheme, _ server: WorkspaceTheme) -> ResolvedTheme.Tokens {
            ResolvedTheme.resolve(code: code, server: server, dark: false, warn: false).tokens
        }
        // Code sets the accent only: the server's foreground is dropped and one is computed.
        var t = resolve(OpenConsentryTheme(accent: hex(0xF59E0B)), fgOnly)
        XCTAssertEqual(t.accentForeground, .night)
        t = resolve(OpenConsentryTheme(accent: hex(0x2563EB)), amberPair)
        XCTAssertEqual(t.accent, RGB8(hex: 0x2563EB))
        XCTAssertEqual(t.accentForeground, .white)
        // Code sets both: the code's pair.
        var both = OpenConsentryTheme()
        both.light.accent = hex(0x2563EB)
        both.light.accentForeground = hex(0xFFFF00)
        XCTAssertEqual(resolve(both, amberPair).accentForeground, RGB8(hex: 0xFFFF00))
        // Code sets neither: the server's pair.
        XCTAssertEqual(resolve(OpenConsentryTheme(), amberPair).accentForeground, .night)
        // Code sets the foreground only: used with the accent in effect.
        var fg = OpenConsentryTheme()
        fg.light.accentForeground = hex(0xFFFFFF)
        t = resolve(fg, amberPair)
        XCTAssertEqual(t.accent, RGB8(hex: 0xF59E0B))
        XCTAssertEqual(t.accentForeground, .white)
    }

    func testAccentShortcutAndBadServerValues() {
        let blue = Color(.sRGB, red: 0x25 / 255, green: 0x63 / 255, blue: 0xEB / 255, opacity: 1)
        let t = OpenConsentryTheme(accent: blue)
        for dark in [false, true] {
            XCTAssertEqual(ResolvedTheme.resolve(code: t, server: nil, dark: dark, warn: false).tokens.accent, RGB8(hex: 0x2563EB))
        }
        let server = WorkspaceTheme(light: .init(accent: "teal", text: "#12345"), cornerRadius: 99)
        let r = ResolvedTheme.resolve(code: OpenConsentryTheme(), server: server, dark: false, warn: false)
        XCTAssertEqual(r.tokens.accent, RGB8(hex: 0x0E7A6D), "a malformed colour is ignored")
        XCTAssertEqual(r.tokens.text, RGB8(hex: 0x18203A))
        XCTAssertEqual(r.cornerRadius, 24, "clamped to 0…24")
        XCTAssertEqual(r.smallRadius, 6)
        XCTAssertEqual(r.modalRadius, 28)
        let small = ResolvedTheme.resolve(code: OpenConsentryTheme(cornerRadius: 0), server: nil, dark: false, warn: false)
        XCTAssertEqual(small.smallRadius, 2)
    }

    func testDebugWarningsForFailedChecksAndAMissingFont() {
        var messages: [String] = []
        ThemeWarnings.sink = { messages.append($0) }
        defer { ThemeWarnings.sink = nil }
        var code = OpenConsentryTheme(light: .init(accent: Color(.sRGB, red: 0xF5 / 255, green: 0x9E / 255, blue: 0x0B / 255, opacity: 1),
                                                   accentForeground: .white))
        code.fontFamily = "No Such Font Family 42"
        let r = ResolvedTheme.resolve(code: code, server: nil, dark: false)
        XCTAssertNil(r.fontFamily, "falls back to the system font")
        XCTAssertEqual(messages, [
            "[OpenConsentry] font_family \"No Such Font Family 42\" is not available in this app; using the system font",
            "[OpenConsentry] theme: accent_foreground on accent 2.15:1 < 4.5:1",
        ])
        let failed = code.validate(.light)
        XCTAssertEqual(failed.map(\.description), ["accent_foreground on accent 2.15:1 < 4.5:1"])
        XCTAssertTrue(code.validate(.dark).isEmpty, "dark is untouched")
    }

    func testAnAvailableFontIsUsed() {
        #if canImport(AppKit) && !targetEnvironment(macCatalyst)
        let family = "Helvetica"
        #else
        let family = "Helvetica"
        #endif
        let r = ResolvedTheme.resolve(code: OpenConsentryTheme(fontFamily: family), server: nil, dark: false, warn: false)
        XCTAssertEqual(r.fontFamily, family)
        let server = WorkspaceTheme(fontFamily: family)
        XCTAssertEqual(ResolvedTheme.resolve(code: OpenConsentryTheme(), server: server, dark: false, warn: false).fontFamily, family)
    }

    func testTheCacheResolvesAgainOnlyWhenAnInputChanges() {
        let cache = ThemeCache()
        let blue = OpenConsentryTheme(accent: Color(.sRGB, red: 0x25 / 255, green: 0x63 / 255, blue: 0xEB / 255, opacity: 1))
        let light = cache.resolve(code: blue, server: nil, colorScheme: .light)
        XCTAssertEqual(light, ResolvedTheme.resolve(code: blue, server: nil, dark: false))
        XCTAssertEqual(cache.resolve(code: blue, server: nil, colorScheme: .light), light)
        XCTAssertTrue(cache.resolve(code: blue, server: nil, colorScheme: .dark).dark)
        let server = WorkspaceTheme(cornerRadius: 16)
        XCTAssertEqual(cache.resolve(code: blue, server: server, colorScheme: .light).cornerRadius, 16)
        XCTAssertEqual(cache.resolve(code: OpenConsentryTheme(), server: server, colorScheme: .light).tokens.accent,
                       ResolvedTheme.lightDefaults.accent)
    }

    func testServerThemeDecoding() throws {
        let json = #"""
        {"light":{"accent":"#2563EB","accent_foreground":"#FFFFFF","secondary_text":"#596178"},
         "dark":{"accent":"#F59E0B","secondary_text":"#9AA2B7"},"corner_radius":12,"font_family":"Inter"}
        """#
        let t = try JSONDecoder().decode(WorkspaceTheme.self, from: Data(json.utf8))
        XCTAssertEqual(t.light.accent, "#2563EB")
        XCTAssertEqual(t.light.accentForeground, "#FFFFFF")
        XCTAssertEqual(t.light.secondaryText, "#596178")
        XCTAssertNil(t.light.surface)
        XCTAssertEqual(t.dark.accent, "#F59E0B")
        XCTAssertEqual(t.dark.secondaryText, "#9AA2B7")
        XCTAssertEqual(t.cornerRadius, 12)
        XCTAssertEqual(t.fontFamily, "Inter")

        let camel = try JSONDecoder().decode(WorkspaceTheme.self, from: Data(##"""
            {"light":{"accentForeground":"#FFFFFF","secondaryText":"#596178"},"cornerRadius":12,"fontFamily":"Inter"}
            """##.utf8))
        XCTAssertEqual(camel, WorkspaceTheme(), "camelCase keys are not the server's and are ignored")

        let lightOnly = try JSONDecoder().decode(WorkspaceTheme.self, from: Data(##"{"light":{"text":"#18203A"}}"##.utf8))
        XCTAssertEqual(lightOnly.light.text, "#18203A")
        XCTAssertEqual(lightOnly.dark, WorkspaceTheme.Colors(), "a mode without colours is left out")

        let empty = try JSONDecoder().decode(WorkspaceTheme.self, from: Data("{}".utf8))
        XCTAssertEqual(empty, WorkspaceTheme())
        let odd = try JSONDecoder().decode(WorkspaceTheme.self, from: Data(#"{"light":5,"corner_radius":"x"}"#.utf8))
        XCTAssertEqual(odd, WorkspaceTheme(), "malformed parts are dropped")
    }
}
