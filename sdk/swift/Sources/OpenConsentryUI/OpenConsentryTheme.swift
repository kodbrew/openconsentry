import OpenConsentry
import SwiftUI
import os
#if canImport(UIKit)
import UIKit
#elseif canImport(AppKit)
import AppKit
#endif

/// The look of ``ConsentGate`` and the document reader: eight colours per mode, a corner radius and a font.
///
/// Set any subset; whatever you leave unset falls through, value by value, to the workspace's appearance
/// from the panel and then to the OpenConsentry defaults. Colours you set are used as given; the shades
/// derived from them (pressed, links, focus ring, dividers) adapt so text stays readable.
///
/// ```swift
/// ConsentGate(client: client, gate: "signup") { Home() }
///     .openConsentryTheme(OpenConsentryTheme(accent: Color(red: 0.145, green: 0.388, blue: 0.922)))
/// ```
public struct OpenConsentryTheme: Equatable {
    /// The colours of one mode. Nil: not set here.
    public struct Palette: Equatable {
        /// Primary button, ticked box, links, focus ring and reading progress.
        public var accent: Color?
        /// Label and tick on ``accent``. When only ``accent`` is set, white or Night is picked by contrast.
        public var accentForeground: Color?
        /// The page or modal ground.
        public var background: Color?
        /// Cards, the footer bar and the reader.
        public var surface: Color?
        /// Titles, body and checkbox labels.
        public var text: Color?
        /// Intro, hint, version line, badge, progress and the disabled label.
        public var secondaryText: Color?
        /// Outlines of controls: checkbox, Read button, disabled Continue.
        public var border: Color?
        /// Error text, icon and banner.
        public var error: Color?

        public init(accent: Color? = nil, accentForeground: Color? = nil, background: Color? = nil,
                    surface: Color? = nil, text: Color? = nil, secondaryText: Color? = nil,
                    border: Color? = nil, error: Color? = nil) {
            self.accent = accent
            self.accentForeground = accentForeground
            self.background = background
            self.surface = surface
            self.text = text
            self.secondaryText = secondaryText
            self.border = border
            self.error = error
        }
    }

    /// Colours in light mode.
    public var light: Palette
    /// Colours in dark mode.
    public var dark: Palette
    /// Corner radius of cards and buttons in points (0 to 24; default 8). Modals use it + 4, the
    /// checkbox and badge half of it (2 to 6).
    public var cornerRadius: CGFloat?
    /// A font family the app bundles, for example `"IBM Plex Sans"`. Nil: the system font. A family the
    /// app does not have falls back to the system font, with a warning in debug builds.
    public var fontFamily: String?

    public init(light: Palette = Palette(), dark: Palette = Palette(), cornerRadius: CGFloat? = nil,
                fontFamily: String? = nil) {
        self.light = light
        self.dark = dark
        self.cornerRadius = cornerRadius
        self.fontFamily = fontFamily
    }

    /// The same accent in both modes; everything else as given.
    public init(accent: Color, cornerRadius: CGFloat? = nil, fontFamily: String? = nil) {
        self.init(light: Palette(accent: accent), dark: Palette(accent: accent), cornerRadius: cornerRadius,
                  fontFamily: fontFamily)
    }

    /// A contrast check of a resolved theme, as listed in the design: for example `accent_foreground` on
    /// `accent` must reach 4.5:1. Tokens are named as on the wire (snake_case), like the panel's warnings.
    public struct ContrastCheck: Equatable, Sendable, CustomStringConvertible {
        /// The token in front, as on the wire, for example `"secondary_text"`.
        public let foreground: String
        /// The token behind, as on the wire, for example `"surface"`.
        public let background: String
        /// The WCAG 2.x contrast ratio.
        public let ratio: Double
        /// The ratio the check asks for: 4.5 for text, 3 for outlines.
        public let minimum: Double
        public var passed: Bool { ratio >= minimum }

        public var description: String {
            "\(foreground) on \(background) \(String(format: "%.2f", ratio)):1 < \(formatRatio(minimum)):1"
        }
    }

    /// Resolves the theme for a colour scheme (with the workspace's appearance from the server, when you
    /// have it) and returns the contrast checks that fail. Empty: every check passes. Use it in your own
    /// tests; the UI never refuses a theme.
    public func validate(_ colorScheme: ColorScheme, server: WorkspaceTheme? = nil) -> [ContrastCheck] {
        ResolvedTheme.resolve(code: self, server: server, dark: colorScheme == .dark).checks.filter { !$0.passed }
    }
}

private func formatRatio(_ v: Double) -> String {
    v == v.rounded() ? String(Int(v)) : String(v)
}

// MARK: - Environment

private struct ThemeKey: EnvironmentKey {
    static let defaultValue = OpenConsentryTheme()
}

private struct ResolvedThemeKey: EnvironmentKey {
    static let defaultValue = ResolvedTheme.resolve(code: OpenConsentryTheme(), server: nil, dark: false, warn: false)
}

extension EnvironmentValues {
    /// The theme of the OpenConsentry views below; set it with ``SwiftUI/View/openConsentryTheme(_:)``.
    public var openConsentryTheme: OpenConsentryTheme {
        get { self[ThemeKey.self] }
        set { self[ThemeKey.self] = newValue }
    }

    /// The theme a gate or reader resolved, for its own subviews.
    var ocResolved: ResolvedTheme {
        get { self[ResolvedThemeKey.self] }
        set { self[ResolvedThemeKey.self] = newValue }
    }
}

extension View {
    /// Sets the look of every ``ConsentGate`` and document reader below this view.
    public func openConsentryTheme(_ theme: OpenConsentryTheme) -> some View {
        environment(\.openConsentryTheme, theme)
    }
}

/// The theme a view resolved last and what from, so a body pass resolves it (and looks the font up)
/// only when the code's theme, the workspace's or the colour scheme changed. Keep one in `@State`.
final class ThemeCache {
    private var last: (code: OpenConsentryTheme, server: WorkspaceTheme?, colorScheme: ColorScheme, theme: ResolvedTheme)?

    func resolve(code: OpenConsentryTheme, server: WorkspaceTheme?, colorScheme: ColorScheme) -> ResolvedTheme {
        if let last, last.code == code, last.server == server, last.colorScheme == colorScheme { return last.theme }
        let theme = ResolvedTheme.resolve(code: code, server: server, dark: colorScheme == .dark)
        last = (code, server, colorScheme, theme)
        return theme
    }
}

// MARK: - Colour maths

/// An sRGB colour with 8-bit channels, for the contrast maths.
struct RGB8: Equatable, Hashable, CustomStringConvertible {
    var r: Int
    var g: Int
    var b: Int

    init(_ r: Int, _ g: Int, _ b: Int) {
        self.r = r
        self.g = g
        self.b = b
    }

    init(hex: Int) {
        self.init((hex >> 16) & 0xff, (hex >> 8) & 0xff, hex & 0xff)
    }

    /// Parses `#RRGGBB` (the `#` is optional); nil for anything else.
    init?(hex s: String) {
        var h = Substring(s.trimmingCharacters(in: .whitespaces))
        if h.hasPrefix("#") { h = h.dropFirst() }
        guard h.count == 6, h.allSatisfy(\.isHexDigit), let v = Int(h, radix: 16) else { return nil }
        self.init(hex: v)
    }

    static let white = RGB8(hex: 0xFFFFFF)
    static let black = RGB8(hex: 0x000000)
    static let night = RGB8(hex: 0x0E1222)

    var description: String { String(format: "#%02X%02X%02X", r, g, b) }

    /// WCAG relative luminance.
    var luminance: Double {
        func lin(_ c: Int) -> Double {
            let v = Double(c) / 255
            return v <= 0.03928 ? v / 12.92 : pow((v + 0.055) / 1.055, 2.4)
        }
        return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b)
    }

    /// WCAG 2.x contrast ratio between two colours.
    static func contrast(_ a: RGB8, _ b: RGB8) -> Double {
        let (x, y) = (a.luminance, b.luminance)
        return (max(x, y) + 0.05) / (min(x, y) + 0.05)
    }

    /// `a + (b − a) × t` per channel, rounded half up; `t = 0` gives `self`.
    func mix(_ other: RGB8, _ t: Double) -> RGB8 {
        func ch(_ p: Int, _ q: Int) -> Int {
            let v = Double(p) + Double(q - p) * t
            return Int((v + 0.5).rounded(.down))
        }
        return RGB8(ch(r, other.r), ch(g, other.g), ch(b, other.b))
    }

    /// The first of mix(t = 0, 0.1 … 1.0) toward `toward` that reaches `min` on every ground.
    func firstMix(toward: RGB8, grounds: [RGB8], min: Double) -> RGB8 {
        for k in 0...10 {
            let c = mix(toward, Double(k) / 10)
            if grounds.allSatisfy({ RGB8.contrast(c, $0) >= min }) { return c }
        }
        return toward
    }

    var color: Color { Color(.sRGB, red: Double(r) / 255, green: Double(g) / 255, blue: Double(b) / 255, opacity: 1) }

    /// Reads a SwiftUI colour as sRGB; nil when the platform cannot resolve it.
    init?(color: Color) {
        var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
        #if canImport(UIKit)
        guard UIColor(color).getRed(&r, green: &g, blue: &b, alpha: &a) else { return nil }
        #elseif canImport(AppKit)
        guard let c = NSColor(color).usingColorSpace(.sRGB) else { return nil }
        c.getRed(&r, green: &g, blue: &b, alpha: &a)
        #else
        return nil
        #endif
        func ch(_ v: CGFloat) -> Int { Int((min(max(v, 0), 1) * 255).rounded()) }
        self.init(ch(r), ch(g), ch(b))
    }
}

// MARK: - Resolution

/// The ten tokens with every derived colour, as the design's `resolveTheme` computes them.
struct ResolvedTheme: Equatable {
    struct Tokens: Equatable {
        var accent: RGB8
        var accentForeground: RGB8
        var background: RGB8
        var surface: RGB8
        var text: RGB8
        var secondaryText: RGB8
        var border: RGB8
        var error: RGB8
    }

    static let lightDefaults = Tokens(
        accent: RGB8(hex: 0x0E7A6D), accentForeground: RGB8(hex: 0xFFFFFF), background: RGB8(hex: 0xF5F6F8),
        surface: RGB8(hex: 0xFFFFFF), text: RGB8(hex: 0x18203A), secondaryText: RGB8(hex: 0x596178),
        border: RGB8(hex: 0x7A8297), error: RGB8(hex: 0xB4233C))
    static let darkDefaults = Tokens(
        accent: RGB8(hex: 0x3FB9A7), accentForeground: RGB8(hex: 0x0E1222), background: RGB8(hex: 0x0E1222),
        surface: RGB8(hex: 0x151A2E), text: RGB8(hex: 0xE8EBF3), secondaryText: RGB8(hex: 0x9AA2B7),
        border: RGB8(hex: 0x66708C), error: RGB8(hex: 0xF0758A))
    static let defaultRadius: CGFloat = 8

    var tokens: Tokens
    var accentPressed: RGB8
    var accentText: RGB8
    var accentLine: RGB8
    var disabledFill: RGB8
    var subtleFill: RGB8
    var divider: RGB8
    var errorSurface: RGB8
    var scrim: RGB8
    var scrimAlpha: Double
    /// The accent is under 3:1 on its ground: ticked boxes and filled buttons get a 1 pt accentLine edge.
    var accentNeedsEdge: Bool
    var cornerRadius: CGFloat
    /// The font family to use, or nil for the system font (also when the app lacks the one asked for).
    var fontFamily: String?
    var dark: Bool
    var checks: [OpenConsentryTheme.ContrastCheck]

    var disabledText: RGB8 { tokens.secondaryText }
    var disabledOutline: RGB8 { tokens.border }
    /// Checkbox and badge radius.
    var smallRadius: CGFloat { min(max(cornerRadius / 2, 2), 6) }
    /// Modal and sheet radius.
    var modalRadius: CGFloat { cornerRadius + 4 }

    // Colours as SwiftUI values.
    var accent: Color { tokens.accent.color }
    var accentForeground: Color { tokens.accentForeground.color }
    var background: Color { tokens.background.color }
    var surface: Color { tokens.surface.color }
    var text: Color { tokens.text.color }
    var secondaryText: Color { tokens.secondaryText.color }
    var border: Color { tokens.border.color }
    var error: Color { tokens.error.color }

    /// Resolves per token: `code` > `server` > the defaults. Logs a debug warning per failed check.
    static func resolve(code: OpenConsentryTheme, server: WorkspaceTheme?, dark: Bool, warn: Bool = true) -> ResolvedTheme {
        let p = dark ? code.dark : code.light
        let s = dark ? server?.dark : server?.light
        func rgb(_ c: Color?) -> RGB8? { c.flatMap { RGB8(color: $0) } }
        func rgb(_ h: String?) -> RGB8? { h.flatMap { RGB8(hex: $0) } }
        let custom = merge(
            code: CustomTokens(
                accent: rgb(p.accent), accentForeground: rgb(p.accentForeground), background: rgb(p.background),
                surface: rgb(p.surface), text: rgb(p.text), secondaryText: rgb(p.secondaryText), border: rgb(p.border),
                error: rgb(p.error)),
            server: CustomTokens(
                accent: rgb(s?.accent), accentForeground: rgb(s?.accentForeground), background: rgb(s?.background),
                surface: rgb(s?.surface), text: rgb(s?.text), secondaryText: rgb(s?.secondaryText),
                border: rgb(s?.border), error: rgb(s?.error)))
        var radius = code.cornerRadius ?? server?.cornerRadius.map { CGFloat($0) } ?? defaultRadius
        if !radius.isFinite { radius = defaultRadius }
        radius = min(max(radius, 0), 24)
        var family = code.fontFamily ?? server?.fontFamily
        if let f = family?.trimmingCharacters(in: .whitespaces), !f.isEmpty, f.count <= 100 {
            if fontAvailable(f) {
                family = f
            } else {
                if warn { ThemeWarnings.emit("font_family \"\(f)\" is not available in this app; using the system font") }
                family = nil
            }
        } else {
            family = nil
        }
        var t = resolveColors(custom, dark: dark)
        t.cornerRadius = radius
        t.fontFamily = family
        if warn {
            for c in t.checks where !c.passed { ThemeWarnings.emit("theme: \(c.description)") }
        }
        return t
    }

    struct CustomTokens: Equatable {
        var accent: RGB8?
        var accentForeground: RGB8?
        var background: RGB8?
        var surface: RGB8?
        var text: RGB8?
        var secondaryText: RGB8?
        var border: RGB8?
        var error: RGB8?
    }

    /// Merges the code and server levels per token, except that `accent` and `accent_foreground` are a pair:
    /// the foreground comes only from the level that gave the accent or a higher one. When the code sets
    /// `accent` alone, the server's foreground is dropped and ``resolveColors(_:dark:)`` computes one.
    static func merge(code c: CustomTokens, server s: CustomTokens) -> CustomTokens {
        CustomTokens(
            accent: c.accent ?? s.accent,
            accentForeground: c.accentForeground ?? (c.accent == nil ? s.accentForeground : nil),
            background: c.background ?? s.background, surface: c.surface ?? s.surface, text: c.text ?? s.text,
            secondaryText: c.secondaryText ?? s.secondaryText, border: c.border ?? s.border, error: c.error ?? s.error)
    }

    /// The colour part of the design's `resolveTheme`, exactly.
    static func resolveColors(_ c: CustomTokens, dark: Bool) -> ResolvedTheme {
        let d = dark ? darkDefaults : lightDefaults
        var t = Tokens(
            accent: c.accent ?? d.accent, accentForeground: c.accentForeground ?? d.accentForeground,
            background: c.background ?? d.background, surface: c.surface ?? d.surface, text: c.text ?? d.text,
            secondaryText: c.secondaryText ?? d.secondaryText, border: c.border ?? d.border, error: c.error ?? d.error)
        if c.accent != nil && c.accentForeground == nil { t.accentForeground = autoForeground(t.accent) }
        let shade = t.accentForeground.luminance > t.accent.luminance ? RGB8.black : RGB8.white
        let grounds = [t.surface, t.background]
        let accentLine = t.accent.firstMix(toward: t.text, grounds: grounds, min: 3)
        let lightGround = t.background.luminance > 0.5
        let disabledFill = t.surface.mix(t.text, 0.08)
        let subtleFill = t.surface.mix(t.text, 0.05)
        let errorSurface = t.surface.mix(t.error, 0.08)
        let all: [String: RGB8] = [
            "accent": t.accent, "accent_foreground": t.accentForeground, "background": t.background,
            "surface": t.surface, "text": t.text, "secondary_text": t.secondaryText, "border": t.border,
            "error": t.error, "disabled_fill": disabledFill, "subtle_fill": subtleFill, "error_surface": errorSurface,
        ]
        let checks = checkList.map { fg, bg, min in
            OpenConsentryTheme.ContrastCheck(foreground: fg, background: bg,
                                             ratio: RGB8.contrast(all[fg]!, all[bg]!), minimum: min)
        }
        return ResolvedTheme(
            tokens: t,
            accentPressed: t.accent.mix(shade, 0.15),
            accentText: t.accent.firstMix(toward: t.text, grounds: grounds, min: 4.5),
            accentLine: accentLine,
            disabledFill: disabledFill,
            subtleFill: subtleFill,
            divider: t.surface.mix(t.border, 0.4),
            errorSurface: errorSurface,
            scrim: lightGround ? t.text : .black,
            scrimAlpha: lightGround ? 0.4 : 0.6,
            accentNeedsEdge: accentLine != t.accent,
            cornerRadius: defaultRadius,
            fontFamily: nil,
            dark: dark,
            checks: checks)
    }

    static let checkList: [(String, String, Double)] = [
        ("accent_foreground", "accent", 4.5),
        ("text", "surface", 4.5),
        ("text", "background", 4.5),
        ("secondary_text", "surface", 4.5),
        ("secondary_text", "background", 4.5),
        ("secondary_text", "disabled_fill", 4.5),
        ("secondary_text", "subtle_fill", 4.5),
        ("border", "surface", 3),
        ("border", "background", 3),
        ("error", "surface", 4.5),
        ("error", "error_surface", 4.5),
    ]

    /// White or Night, whichever contrasts more with `accent`; black when neither reaches 4.5:1.
    static func autoForeground(_ accent: RGB8) -> RGB8 {
        let w = RGB8.contrast(accent, .white), n = RGB8.contrast(accent, .night)
        if max(w, n) >= 4.5 { return w >= n ? .white : .night }
        return .black
    }

    static func fontAvailable(_ family: String) -> Bool {
        #if canImport(UIKit)
        return UIFont.familyNames.contains(family) || UIFont(name: family, size: 12) != nil
        #elseif canImport(AppKit)
        return NSFontManager.shared.availableFontFamilies.contains(family) || NSFont(name: family, size: 12) != nil
        #else
        return false
        #endif
    }

    // MARK: Fonts

    /// The font for a text role at an already scaled size.
    func font(size: CGFloat, weight: Font.Weight, monospaced: Bool = false) -> Font {
        if monospaced { return .system(size: size, weight: weight, design: .monospaced) }
        if let fontFamily { return Font.custom(fontFamily, fixedSize: size).weight(weight) }
        return .system(size: size, weight: weight)
    }
}

/// Debug-only theme warnings: each distinct message is logged once, at fault level so Xcode shows it.
/// Release builds stay silent.
enum ThemeWarnings {
    /// The messages logged so far and the tests' sink, behind a lock: themes resolve on any thread.
    private final class State: @unchecked Sendable {
        let lock = NSLock()
        var seen: Set<String> = []
        var sink: ((String) -> Void)?
    }

    private static let state = State()

    /// Tests capture the messages here.
    static var sink: ((String) -> Void)? {
        get {
            state.lock.lock(); defer { state.lock.unlock() }
            return state.sink
        }
        set {
            state.lock.lock(); defer { state.lock.unlock() }
            state.sink = newValue
        }
    }

    static func emit(_ message: String) {
        #if DEBUG
        let text = "[OpenConsentry] \(message)"
        state.lock.lock()
        let first = state.seen.insert(text).inserted
        let sink = state.sink
        state.lock.unlock()
        if let sink {
            sink(text)
            return
        }
        guard first else { return }
        Logger(subsystem: "OpenConsentry", category: "theme").fault("\(text, privacy: .public)")
        #endif
    }
}
