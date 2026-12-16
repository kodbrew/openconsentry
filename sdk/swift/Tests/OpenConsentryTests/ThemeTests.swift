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
    }

    let mode: String
    let input: [String: String]
    let tokens: [String: String]
    let derived: Derived
    let failedChecks: [String]
}

final class ThemeTests: XCTestCase {
    private func vectors() throws -> [Vector] {
        // sdk/swift/Tests/OpenConsentryTests/ThemeTests.swift -> sdk/theme-vectors.json
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("theme-vectors.json")
        // The file may spell keys in snake_case or camelCase; both read as the token names.
        let d = JSONDecoder()
        d.keyDecodingStrategy = .convertFromSnakeCase
        return try d.decode([Vector].self, from: Data(contentsOf: url)).map { v in
            Vector(mode: v.mode, input: camel(v.input), tokens: camel(v.tokens), derived: v.derived,
                   failedChecks: v.failedChecks.map(camelWords))
        }
    }

    private func camel(_ m: [String: String]) -> [String: String] {
        Dictionary(uniqueKeysWithValues: m.map { (camelWords($0.key), $0.value) })
    }

    /// `accent_foreground` -> `accentForeground`, in a key or in a sentence.
    private func camelWords(_ s: String) -> String {
        var out = ""
        var upper = false
        for c in s {
            if c == "_" {
                upper = true
            } else {
                out.append(upper ? Character(c.uppercased()) : c)
                upper = false
            }
        }
        return out
    }

    private func custom(_ input: [String: String]) -> ResolvedTheme.CustomTokens {
        func h(_ k: String) -> RGB8? { input[k].flatMap { RGB8(hex: $0) } }
        return ResolvedTheme.CustomTokens(
            accent: h("accent"), accentForeground: h("accentForeground"), background: h("background"),
            surface: h("surface"), text: h("text"), secondaryText: h("secondaryText"), border: h("border"),
            error: h("error"))
    }

    func testDerivedColoursMatchTheSharedVectors() throws {
        let all = try vectors()
        XCTAssertGreaterThanOrEqual(all.count, 8)
        for v in all {
            let r = ResolvedTheme.resolveColors(custom(v.input), dark: v.mode == "dark")
            let name = "\(v.mode) \(v.input)"
            let t = r.tokens
            let tokens: [String: RGB8] = [
                "accent": t.accent, "accentForeground": t.accentForeground, "background": t.background,
                "surface": t.surface, "text": t.text, "secondaryText": t.secondaryText, "border": t.border, "error": t.error,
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
            let failed = r.checks.filter { !$0.passed }.map {
                "\($0.foreground) on \($0.background) \(String(format: "%.2f", $0.ratio)):1 < \($0.minimum == 3 ? "3" : "\($0.minimum)"):1"
            }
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
            "[OpenConsentry] fontFamily \"No Such Font Family 42\" is not available in this app; using the system font",
            "[OpenConsentry] theme: accentForeground on accent is 2.15:1, needs 4.5:1",
        ])
        let failed = code.validate(.light)
        XCTAssertEqual(failed.map(\.description), ["accentForeground on accent is 2.15:1, needs 4.5:1"])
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
