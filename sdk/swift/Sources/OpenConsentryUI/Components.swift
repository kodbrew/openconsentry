import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

/// The type scale of the design. Every size scales with Dynamic Type.
enum TextRole {
    case gateTitle, intro, docTitle, label, checkbox, hint, button, link, readerTitle, stateTitle, stateBody

    var size: CGFloat {
        switch self {
        case .gateTitle: return 24
        case .intro, .checkbox, .button, .stateBody: return 16
        case .docTitle, .readerTitle: return 17
        case .label: return 12
        case .hint: return 14
        case .link: return 15
        case .stateTitle: return 19
        }
    }

    var lineHeight: CGFloat {
        switch self {
        case .gateTitle: return 30
        case .intro, .checkbox, .docTitle, .stateBody: return 24
        case .label: return 16
        case .hint, .button, .link: return 20
        case .readerTitle: return 22
        case .stateTitle: return 26
        }
    }

    var weight: Font.Weight {
        switch self {
        case .gateTitle, .docTitle, .button, .link, .readerTitle, .stateTitle: return .semibold
        case .label: return .medium
        default: return .regular
        }
    }

    var textStyle: Font.TextStyle {
        switch self {
        case .gateTitle: return .title2
        case .docTitle, .readerTitle: return .headline
        case .label: return .caption
        case .hint, .link: return .subheadline
        case .stateTitle: return .title3
        default: return .body
        }
    }

    /// Letter spacing in em.
    var tracking: CGFloat {
        switch self {
        case .gateTitle: return -0.01
        case .label: return 0.06
        default: return 0
        }
    }
}

/// A text in one of the design's roles, in the theme's font and the given colour.
struct OCText: View {
    let text: String
    let role: TextRole
    let color: Color
    var underline = false
    @Environment(\.ocResolved) private var theme
    @ScaledMetric private var size: CGFloat
    @ScaledMetric private var lineHeight: CGFloat

    init(_ text: String, _ role: TextRole, color: Color, underline: Bool = false) {
        self.text = text
        self.role = role
        self.color = color
        self.underline = underline
        _size = ScaledMetric(wrappedValue: role.size, relativeTo: role.textStyle)
        _lineHeight = ScaledMetric(wrappedValue: role.lineHeight, relativeTo: role.textStyle)
    }

    var body: some View {
        Text(text)
            .font(theme.font(size: size, weight: role.weight, monospaced: role == .label))
            .kerning(role.tracking * size)
            .underline(underline, color: color)
            .foregroundColor(color)
            .lineSpacing(max(0, lineHeight - size * 1.2))
            .fixedSize(horizontal: false, vertical: true)
    }
}

/// An SF Symbol at a fixed point size that scales with Dynamic Type.
struct OCIcon: View {
    let name: String
    let color: Color
    var weight: Font.Weight = .regular
    @ScaledMetric private var size: CGFloat

    init(_ name: String, size: CGFloat, color: Color, weight: Font.Weight = .regular) {
        self.name = name
        self.color = color
        self.weight = weight
        _size = ScaledMetric(wrappedValue: size, relativeTo: .body)
    }

    var body: some View {
        Image(systemName: name)
            .font(.system(size: size, weight: weight))
            .foregroundColor(color)
            .accessibilityHidden(true)
    }
}

/// The 2 pt accentLine focus ring with a gap, for keyboard and switch focus.
struct FocusRing: ViewModifier {
    var radius: CGFloat
    var gap: CGFloat = 2
    @FocusState private var focused: Bool
    @Environment(\.ocResolved) private var theme

    func body(content: Content) -> some View {
        content
            .focused($focused)
            .overlay(
                RoundedRectangle(cornerRadius: radius + gap + 1)
                    .stroke(theme.accentLine.color, lineWidth: 2)
                    .padding(-(gap + 1))
                    .opacity(focused ? 1 : 0)
                    .allowsHitTesting(false)
            )
    }
}

extension View {
    func ocFocusRing(radius: CGFloat, gap: CGFloat = 2) -> some View {
        modifier(FocusRing(radius: radius, gap: gap))
    }

    /// Reports the element as a toggle (iOS 17 and later) or a selected button before.
    @ViewBuilder func ocToggleTrait(_ on: Bool) -> some View {
        if #available(iOS 17, macOS 14, *) {
            accessibilityAddTraits(.isToggle).accessibilityValue(Text(on ? "1" : "0"))
        } else {
            accessibilityAddTraits(on ? .isSelected : [])
        }
    }
}

/// Primary button: accent fill and label, neutral grey with an outline while disabled, a spinner while busy.
struct PrimaryButton: View {
    let label: String
    var icon: String?
    var disabled = false
    var busy = false
    var fullWidth = true
    var minWidth: CGFloat = 0
    let action: () -> Void
    @Environment(\.ocResolved) private var theme

    var body: some View {
        Button(action: action) {
            HStack(spacing: 8) {
                if busy {
                    Spinner(color: theme.accentForeground, size: 18)
                } else if let icon {
                    OCIcon(icon, size: 17, color: disabled ? theme.secondaryText : theme.accentForeground, weight: .semibold)
                }
                OCText(label, .button, color: disabled ? theme.secondaryText : theme.accentForeground)
                    .multilineTextAlignment(.center)
            }
            .padding(.horizontal, 20)
            .padding(.vertical, 10)
            .frame(maxWidth: fullWidth ? .infinity : nil, minHeight: 48)
            .frame(minWidth: minWidth)
            .contentShape(Rectangle())
        }
        .buttonStyle(PrimaryStyle(disabled: disabled))
        .disabled(disabled || busy)
        .ocFocusRing(radius: theme.cornerRadius)
        .accessibilityAddTraits(busy ? .updatesFrequently : [])
    }
}

private struct PrimaryStyle: ButtonStyle {
    let disabled: Bool
    @Environment(\.ocResolved) private var theme

    func makeBody(configuration: Configuration) -> some View {
        let shape = RoundedRectangle(cornerRadius: theme.cornerRadius)
        let fill = disabled ? theme.disabledFill.color : (configuration.isPressed ? theme.accentPressed.color : theme.accent)
        let edge: Color? = disabled ? theme.border : (theme.accentNeedsEdge ? theme.accentLine.color : nil)
        return configuration.label
            .background(shape.fill(fill))
            .overlay(shape.strokeBorder(edge ?? .clear, lineWidth: edge == nil ? 0 : 1))
    }
}

/// The card's Read button: outlined, a document icon, the label and a chevron. Pressed: subtleFill.
struct ReadButton: View {
    let label: String
    let action: () -> Void
    @Environment(\.ocResolved) private var theme

    var body: some View {
        Button(action: action) {
            HStack(spacing: 12) {
                OCIcon("doc.text", size: 18, color: theme.text)
                OCText(label, .button, color: theme.text)
                Spacer(minLength: 8)
                OCIcon("chevron.right", size: 14, color: theme.secondaryText, weight: .semibold)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 10)
            .frame(maxWidth: .infinity, minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(OutlinedStyle())
        .ocFocusRing(radius: theme.cornerRadius)
    }
}

private struct OutlinedStyle: ButtonStyle {
    @Environment(\.ocResolved) private var theme

    func makeBody(configuration: Configuration) -> some View {
        let shape = RoundedRectangle(cornerRadius: theme.cornerRadius)
        return configuration.label
            .background(shape.fill(configuration.isPressed ? theme.subtleFill.color : theme.surface))
            .overlay(shape.strokeBorder(theme.border, lineWidth: 1))
    }
}

/// Draws the label as given; pressed lowers the opacity a little. Used for links and rows.
struct PlainPressStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.opacity(configuration.isPressed ? 0.7 : 1)
    }
}

/// The 24 pt checkbox: locked (subtleFill and a lock), open (border outline) or ticked (accent and a tick).
struct CheckBox: View {
    let checked: Bool
    let locked: Bool
    @Environment(\.ocResolved) private var theme
    @ScaledMetric(relativeTo: .body) private var side: CGFloat = 24

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: theme.smallRadius)
        ZStack {
            if checked {
                shape.fill(theme.accent)
                if theme.accentNeedsEdge { shape.strokeBorder(theme.accentLine.color, lineWidth: 1) }
                TickShape()
                    .stroke(theme.accentForeground, style: StrokeStyle(lineWidth: 3.2 * side / 24, lineCap: .round, lineJoin: .round))
            } else if locked {
                shape.fill(theme.subtleFill.color)
                shape.strokeBorder(theme.border, lineWidth: 2)
                OCIcon("lock", size: 11, color: theme.secondaryText, weight: .bold)
            } else {
                shape.fill(theme.surface)
                shape.strokeBorder(theme.border, lineWidth: 2)
            }
        }
        .frame(width: side, height: side)
        .accessibilityHidden(true)
    }
}

/// The tick drawn on a 24 grid.
struct TickShape: Shape {
    func path(in rect: CGRect) -> Path {
        let s = rect.width / 24
        var p = Path()
        p.move(to: CGPoint(x: 6.5 * s, y: 12.5 * s))
        p.addLine(to: CGPoint(x: 10.2 * s, y: 16.2 * s))
        p.addLine(to: CGPoint(x: 17.5 * s, y: 8.5 * s))
        return p
    }
}

/// A grey placeholder block of the loading skeletons.
struct SkeletonBlock: View {
    var width: CGFloat?
    var height: CGFloat
    @Environment(\.ocResolved) private var theme

    var body: some View {
        RoundedRectangle(cornerRadius: 4)
            .fill(theme.subtleFill.color)
            .frame(width: width, height: height)
            .frame(maxWidth: width == nil ? .infinity : nil, alignment: .leading)
    }
}

/// The centred error, empty and similar states: a disc with an icon, a title, a message and an action.
struct StateView: View {
    enum Kind { case error, done }
    let kind: Kind
    let title: String
    let message: String
    var actionLabel: String?
    var actionIcon: String?
    var action: (() -> Void)?
    @Environment(\.ocResolved) private var theme

    var body: some View {
        VStack(spacing: 0) {
            ZStack {
                Circle().fill(kind == .error ? theme.errorSurface.color : theme.subtleFill.color)
                Circle().strokeBorder(kind == .error ? theme.error : theme.divider.color, lineWidth: 1)
                OCIcon(kind == .error ? "exclamationmark.circle" : "checkmark.circle", size: 26,
                       color: kind == .error ? theme.error : theme.text, weight: .medium)
            }
            .frame(width: 56, height: 56)
            .padding(.bottom, 16)
            OCText(title, .stateTitle, color: theme.text)
                .multilineTextAlignment(.center)
                .accessibilityAddTraits(.isHeader)
            OCText(message, .stateBody, color: theme.secondaryText)
                .multilineTextAlignment(.center)
                .padding(.top, 6)
            if let actionLabel, let action {
                PrimaryButton(label: actionLabel, icon: actionIcon, fullWidth: false, minWidth: 180, action: action)
                    .padding(.top, 20)
            }
        }
        .frame(maxWidth: 420)
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .onAppear {
            if kind == .error { announce(title + " " + message) }
        }
    }
}

/// Reads a message out to VoiceOver, as an alert would.
func announce(_ message: String) {
    #if canImport(UIKit) && !os(watchOS)
    DispatchQueue.main.asyncAfter(deadline: .now() + 0.4) {
        UIAccessibility.post(notification: .announcement, argument: message)
    }
    #endif
}

extension View {
    /// A modal panel on wide screens: clipped to the modal radius and outlined, on a ground of `fill` with
    /// the modal's shadow.
    func ocModalPanel(_ theme: ResolvedTheme, fill: Color) -> some View {
        let shape = RoundedRectangle(cornerRadius: theme.modalRadius)
        return clipShape(shape)
            .overlay(shape.strokeBorder(theme.divider.color, lineWidth: 1))
            .background(shape.fill(fill)
                .shadow(color: Color(red: 14 / 255, green: 18 / 255, blue: 34 / 255).opacity(0.45), radius: 30, y: 24))
            .accessibilityAddTraits(.isModal)
    }
}

/// Whether a width gets the modal layout (tablets and large windows) rather than the full-screen one.
func isWide(_ width: CGFloat) -> Bool { width >= 600 }

/// The design's spinner: a faint ring with a turning quarter arc.
struct Spinner: View {
    let color: Color
    var size: CGFloat = 16
    @State private var turning = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let line = max(1.5, size * 2.6 / 24)
        ZStack {
            Circle().stroke(color.opacity(0.25), lineWidth: line)
            Circle().trim(from: 0, to: 0.25)
                .stroke(color, style: StrokeStyle(lineWidth: line, lineCap: .round))
                .rotationEffect(.degrees(turning ? 360 : 0))
                .animation(reduceMotion ? nil : .linear(duration: 0.9).repeatForever(autoreverses: false), value: turning)
        }
        .padding(line / 2 + size * 2 / 24)
        .frame(width: size, height: size)
        .onAppear { turning = true }
        .accessibilityHidden(true)
    }
}
