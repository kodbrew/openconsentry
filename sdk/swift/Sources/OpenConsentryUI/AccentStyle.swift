import SwiftUI
#if canImport(UIKit)
import UIKit
#elseif canImport(AppKit)
import AppKit
#endif

/// An sRGB colour with 8-bit channels, for the contrast maths.
struct RGB8: Equatable {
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

    /// WCAG relative luminance.
    var luminance: Double {
        func lin(_ c: Int) -> Double {
            let v = Double(c) / 255
            return v <= 0.03928 ? v / 12.92 : pow((v + 0.055) / 1.055, 2.4)
        }
        return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b)
    }

    /// WCAG contrast ratio between two colours.
    static func contrast(_ a: RGB8, _ b: RGB8) -> Double {
        let (hi, lo) = (max(a.luminance, b.luminance), min(a.luminance, b.luminance))
        return (hi + 0.05) / (lo + 0.05)
    }

    var color: Color { Color(red: Double(r) / 255, green: Double(g) / 255, blue: Double(b) / 255) }
}

/// The fill of buttons, links and ticked boxes, and the text colour on that fill.
struct AccentStyle: Equatable {
    var fill: Color
    var text: Color
    /// Fill of a disabled button: a neutral grey, the same for every accent.
    var disabledFill: Color
    /// Label of a disabled button, readable on ``disabledFill`` and on the page.
    var disabledText: Color
    /// Instructional and secondary text, such as the hint by an unread box:
    /// at least 4.5:1 on the page in both modes.
    var secondaryText: Color

    /// Default accent in light mode: #1f4fd1.
    static let defaultLight = RGB8(hex: 0x1f4fd1)
    /// Default accent in dark mode, a lighter tint of the same hue: #7d9fff.
    static let defaultDark = RGB8(hex: 0x7d9fff)
    static let white = RGB8(hex: 0xffffff)
    static let nearBlack = RGB8(hex: 0x111111)

    /// A disabled button in light mode: label #636366 on #e5e5ea (4.77:1). One rule in every SDK.
    static let disabledLight = (fill: RGB8(hex: 0xe5e5ea), text: RGB8(hex: 0x636366))
    /// A disabled button in dark mode: label #aeaeb2 on #3a3a3c (5.13:1).
    static let disabledDark = (fill: RGB8(hex: 0x3a3a3c), text: RGB8(hex: 0xaeaeb2))

    /// Secondary text in light mode: #636366, 5.99:1 on white and 5.37:1 on #f2f2f7. One rule in every SDK.
    static let secondaryLight = RGB8(hex: 0x636366)
    /// Secondary text in dark mode: #aeaeb2, 9.50:1 on black and 6.30:1 on #2c2c2e.
    static let secondaryDark = RGB8(hex: 0xaeaeb2)

    /// The secondary text colour for the mode, whatever the accent.
    static func secondaryRGB(dark: Bool) -> RGB8 { dark ? secondaryDark : secondaryLight }

    /// The disabled fill and label for the mode, whatever the accent.
    static func disabledRGB(dark: Bool) -> (fill: RGB8, text: RGB8) { dark ? disabledDark : disabledLight }

    /// White or near-black, whichever has more contrast on `fill`.
    static func textColor(on fill: RGB8) -> RGB8 {
        contrast(fill, white) >= contrast(fill, nearBlack) ? white : nearBlack
    }

    private static func contrast(_ a: RGB8, _ b: RGB8) -> Double { RGB8.contrast(a, b) }

    /// The fill and its text for the mode. A custom accent stays as given; only its text colour is picked.
    static func resolveRGB(custom: RGB8?, dark: Bool) -> (fill: RGB8, text: RGB8) {
        let fill = custom ?? (dark ? defaultDark : defaultLight)
        return (fill, textColor(on: fill))
    }

    static func resolve(custom: Color?, dark: Bool) -> AccentStyle {
        let off = disabledRGB(dark: dark)
        if let custom {
            let text = RGB8(color: custom).map { textColor(on: $0).color } ?? .white
            return AccentStyle(fill: custom, text: text, disabledFill: off.fill.color, disabledText: off.text.color,
                               secondaryText: secondaryRGB(dark: dark).color)
        }
        let r = resolveRGB(custom: nil, dark: dark)
        return AccentStyle(fill: r.fill.color, text: r.text.color, disabledFill: off.fill.color, disabledText: off.text.color,
                           secondaryText: secondaryRGB(dark: dark).color)
    }
}

extension RGB8 {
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
        func ch(_ v: CGFloat) -> Int { Int((v * 255).rounded()) }
        self.init(ch(r), ch(g), ch(b))
    }
}
