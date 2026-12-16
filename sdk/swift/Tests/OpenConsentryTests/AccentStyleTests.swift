import SwiftUI
import XCTest
@testable import OpenConsentryUI

final class AccentStyleTests: XCTestCase {
    /// The dark surfaces the gate sits on: pure black, the reader's #111, systemBackground elevated, secondarySystemBackground elevated.
    private let darkSurfaces = [0x000000, 0x111111, 0x1c1c1e, 0x2c2c2e].map(RGB8.init(hex:))
    private let lightSurfaces = [0xffffff, 0xf2f2f7].map(RGB8.init(hex:))

    func testLightKeepsTheDefaultAccent() {
        let r = AccentStyle.resolveRGB(custom: nil, dark: false)
        XCTAssertEqual(r.fill, RGB8(hex: 0x1f4fd1))
        XCTAssertEqual(r.text, RGB8(hex: 0xffffff))
        XCTAssertGreaterThanOrEqual(RGB8.contrast(r.fill, r.text), 4.5)
        for s in lightSurfaces { XCTAssertGreaterThanOrEqual(RGB8.contrast(r.fill, s), 4.5) }
    }

    func testDarkUsesALighterTintOfTheSameHue() {
        let r = AccentStyle.resolveRGB(custom: nil, dark: true)
        XCTAssertEqual(r.fill, RGB8(hex: 0x7d9fff))
        XCTAssertNotEqual(r.fill, AccentStyle.defaultLight)
        XCTAssertGreaterThan(r.fill.luminance, AccentStyle.defaultLight.luminance)
        for s in darkSurfaces { XCTAssertGreaterThanOrEqual(RGB8.contrast(r.fill, s), 4.5, "surface \(s)") }
        XCTAssertGreaterThanOrEqual(RGB8.contrast(r.fill, r.text), 4.5)
        XCTAssertEqual(r.text, RGB8(hex: 0x111111), "dark text on the light tint")
    }

    func testCustomAccentStaysAsGivenInBothModes() {
        let custom = RGB8(hex: 0x008060)
        for dark in [false, true] {
            let r = AccentStyle.resolveRGB(custom: custom, dark: dark)
            XCTAssertEqual(r.fill, custom)
            XCTAssertGreaterThanOrEqual(RGB8.contrast(r.fill, r.text), 4.5)
        }
        let lightCustom = RGB8(hex: 0xffd400)
        XCTAssertEqual(AccentStyle.resolveRGB(custom: lightCustom, dark: true).text, RGB8(hex: 0x111111))
        let style = AccentStyle.resolve(custom: Color(red: 0, green: 0.5, blue: 0.375), dark: true)
        XCTAssertEqual(style.fill, Color(red: 0, green: 0.5, blue: 0.375))
    }

    func testDisabledButtonIsTheSameNeutralGreyForEveryAccent() {
        XCTAssertEqual(AccentStyle.disabledRGB(dark: false).fill, RGB8(hex: 0xe5e5ea))
        XCTAssertEqual(AccentStyle.disabledRGB(dark: false).text, RGB8(hex: 0x636366))
        XCTAssertEqual(AccentStyle.disabledRGB(dark: true).fill, RGB8(hex: 0x3a3a3c))
        XCTAssertEqual(AccentStyle.disabledRGB(dark: true).text, RGB8(hex: 0xaeaeb2))
        for dark in [false, true] {
            let off = AccentStyle.disabledRGB(dark: dark)
            for custom in [nil, Color(red: 0, green: 0.5, blue: 0.375)] {
                let style = AccentStyle.resolve(custom: custom, dark: dark)
                XCTAssertEqual(style.disabledFill, off.fill.color)
                XCTAssertEqual(style.disabledText, off.text.color)
            }
        }
    }

    func testDisabledButtonContrast() {
        let light = AccentStyle.disabledRGB(dark: false)
        XCTAssertEqual(RGB8.contrast(light.text, light.fill), 4.77, accuracy: 0.01)
        XCTAssertGreaterThanOrEqual(RGB8.contrast(light.text, RGB8(hex: 0xffffff)), 3)
        let dark = AccentStyle.disabledRGB(dark: true)
        XCTAssertEqual(RGB8.contrast(dark.text, dark.fill), 5.13, accuracy: 0.01)
        for bg in [0x111111, 0x000000] {
            XCTAssertGreaterThanOrEqual(RGB8.contrast(dark.text, RGB8(hex: bg)), 3, "background \(bg)")
        }
        for off in [light, dark] { XCTAssertGreaterThanOrEqual(RGB8.contrast(off.text, off.fill), 3) }
    }

    func testHintAndSecondaryTextReachAA() {
        XCTAssertEqual(AccentStyle.secondaryRGB(dark: false), RGB8(hex: 0x636366))
        XCTAssertEqual(AccentStyle.secondaryRGB(dark: true), RGB8(hex: 0xaeaeb2))
        let light = AccentStyle.secondaryRGB(dark: false)
        XCTAssertEqual(RGB8.contrast(light, RGB8(hex: 0xffffff)), 5.99, accuracy: 0.01)
        for bg in [0xffffff, 0xf2f2f7] {
            XCTAssertGreaterThanOrEqual(RGB8.contrast(light, RGB8(hex: bg)), 4.5, "light background \(bg)")
        }
        let dark = AccentStyle.secondaryRGB(dark: true)
        XCTAssertEqual(RGB8.contrast(dark, RGB8(hex: 0x000000)), 9.50, accuracy: 0.05)
        for bg in [0x000000, 0x111111, 0x1c1c1e, 0x2c2c2e] {
            XCTAssertGreaterThanOrEqual(RGB8.contrast(dark, RGB8(hex: bg)), 4.5, "dark background \(bg)")
        }
        for dark in [false, true] {
            for custom in [nil, Color(red: 0x0f / 255.0, green: 0x76 / 255.0, blue: 0x6e / 255.0)] {
                let style = AccentStyle.resolve(custom: custom, dark: dark)
                XCTAssertEqual(style.secondaryText, AccentStyle.secondaryRGB(dark: dark).color)
            }
        }
    }

    func testContrastMaths() {
        XCTAssertEqual(RGB8.contrast(RGB8(hex: 0x000000), RGB8(hex: 0xffffff)), 21, accuracy: 0.001)
        XCTAssertEqual(RGB8.contrast(RGB8(hex: 0x1f4fd1), RGB8(hex: 0xffffff)), 6.78, accuracy: 0.01)
        XCTAssertEqual(RGB8.contrast(RGB8(hex: 0x7d9fff), RGB8(hex: 0x2c2c2e)), 5.49, accuracy: 0.01)
    }
}
