import Foundation

/// The workspace's appearance as the server sends it with a gate check and a
/// document (`theme`): only the values set in the panel. The UI merges it per
/// value: what the app sets in code wins, then this, then the OpenConsentry
/// defaults.
public struct WorkspaceTheme: Codable, Hashable, Sendable {
    /// Colours as `#RRGGBB`, per mode. A value the panel left unset is nil.
    public struct Colors: Codable, Hashable, Sendable {
        public var accent: String?
        public var accentForeground: String?
        public var background: String?
        public var surface: String?
        public var text: String?
        public var secondaryText: String?
        public var border: String?
        public var error: String?

        public init(accent: String? = nil, accentForeground: String? = nil, background: String? = nil,
                    surface: String? = nil, text: String? = nil, secondaryText: String? = nil,
                    border: String? = nil, error: String? = nil) {
            self.accent = accent
            self.accentForeground = accentForeground
            self.background = background
            self.surface = surface
            self.text = text
            self.secondaryText = secondaryText
            self.border = border
            self.error = error
        }

        /// The server sends snake_case keys (`accent_foreground`, `secondary_text`).
        enum CodingKeys: String, CodingKey {
            case accent
            case accentForeground = "accent_foreground"
            case background, surface, text
            case secondaryText = "secondary_text"
            case border, error
        }

        /// A value that is not a string is dropped.
        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            func hex(_ k: CodingKeys) -> String? { try? c.decodeIfPresent(String.self, forKey: k) }
            accent = hex(.accent)
            accentForeground = hex(.accentForeground)
            background = hex(.background)
            surface = hex(.surface)
            text = hex(.text)
            secondaryText = hex(.secondaryText)
            border = hex(.border)
            error = hex(.error)
        }
    }

    public var light: Colors
    public var dark: Colors
    /// Corner radius of cards and buttons in points, 0 to 24.
    public var cornerRadius: Double?
    /// A font family name; the UI uses it only when the app has that font.
    public var fontFamily: String?

    public init(light: Colors = Colors(), dark: Colors = Colors(), cornerRadius: Double? = nil, fontFamily: String? = nil) {
        self.light = light
        self.dark = dark
        self.cornerRadius = cornerRadius
        self.fontFamily = fontFamily
    }

    enum CodingKeys: String, CodingKey {
        case light, dark
        case cornerRadius = "corner_radius"
        case fontFamily = "font_family"
    }

    /// A malformed value is dropped rather than failing the whole answer: the
    /// look must never keep a gate from working.
    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        light = (try? c.decodeIfPresent(Colors.self, forKey: .light)) ?? Colors()
        dark = (try? c.decodeIfPresent(Colors.self, forKey: .dark)) ?? Colors()
        cornerRadius = try? c.decodeIfPresent(Double.self, forKey: .cornerRadius)
        fontFamily = try? c.decodeIfPresent(String.self, forKey: .fontFamily)
    }
}
