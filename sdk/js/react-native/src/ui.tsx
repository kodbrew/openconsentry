// Buttons, glyphs and the centred state view. Glyphs are drawn with views and
// text, so the SDK needs no SVG library.
import { useState, type ReactNode } from 'react'
import { ActivityIndicator, Pressable, Text, View, type StyleProp, type ViewStyle } from 'react-native'
import type { Styles } from './theme.js'

export type GlyphName = 'doc' | 'tick' | 'lock' | 'info' | 'close' | 'alert' | 'reload' | 'pending' | 'done' | 'chevron' | 'inbox'

/** A small icon in the given colour. */
export function Glyph({ name, color, size = 18 }: { name: GlyphName; color: string; size?: number }) {
  const line = Math.max(1.5, size / 10)
  const text = (c: string, scale = 1, weight: '400' | '700' | '800' = '700') => (
    <Text style={{ color, fontSize: size * scale, lineHeight: size * 1.1, fontWeight: weight, textAlign: 'center' }} allowFontScaling={false}>
      {c}
    </Text>
  )
  const wrap = (children: ReactNode, extra: ViewStyle = {}) => (
    <View style={[{ width: size, height: size, alignItems: 'center', justifyContent: 'center' }, extra]} importantForAccessibility="no-hide-descendants" accessibilityElementsHidden>
      {children}
    </View>
  )
  switch (name) {
    case 'doc':
      return wrap(
        <View style={{ width: size * 0.7, height: size * 0.86, borderWidth: line, borderColor: color, borderRadius: 2, paddingTop: size * 0.3, paddingHorizontal: size * 0.12, gap: size * 0.1 }}>
          <View style={{ height: line, backgroundColor: color }} />
          <View style={{ height: line, width: '70%', backgroundColor: color }} />
        </View>,
      )
    case 'lock':
      return wrap(
        <View style={{ alignItems: 'center' }}>
          <View style={{ width: size * 0.5, height: size * 0.36, borderWidth: line, borderBottomWidth: 0, borderColor: color, borderTopLeftRadius: size * 0.25, borderTopRightRadius: size * 0.25 }} />
          <View style={{ width: size * 0.84, height: size * 0.6, borderRadius: 2, backgroundColor: color }} />
        </View>,
      )
    case 'pending':
      return wrap(<View style={{ width: size * 0.84, height: size * 0.84, borderRadius: size, borderWidth: line, borderColor: color, borderStyle: 'dashed' }} />)
    case 'done':
    case 'info':
    case 'alert':
      return wrap(
        <View style={{ width: size * 0.9, height: size * 0.9, borderRadius: size, borderWidth: line, borderColor: color, alignItems: 'center', justifyContent: 'center' }}>
          {name === 'done' ? text('✓', 0.55) : name === 'info' ? text('i', 0.55) : text('!', 0.55)}
        </View>,
      )
    case 'tick':
      return wrap(text('✓', 0.95, '800'))
    case 'close':
      return wrap(text('✕', 0.9, '400'))
    case 'reload':
      return wrap(text('↻', 1.05))
    case 'chevron':
      return wrap(text('›', 1.4, '400'))
    case 'inbox':
      return wrap(text('∅', 1.1, '400'))
  }
}

/** A focus ring for keyboard, switch and D-pad focus (React Native draws none). */
export function useFocusRing() {
  const [focused, setFocused] = useState(false)
  return { focused, handlers: { onFocus: () => setFocused(true), onBlur: () => setFocused(false) } }
}

export function Button({
  s,
  variant,
  label,
  glyph,
  busy,
  wide,
  style,
  onPress,
}: {
  s: Styles
  variant: 'primary' | 'disabled' | 'plain'
  label: string
  glyph?: GlyphName
  busy?: boolean
  wide?: boolean
  style?: StyleProp<ViewStyle>
  onPress: () => void
}) {
  const ring = useFocusRing()
  const disabled = variant === 'disabled'
  const textStyle = [s.buttonText, disabled && s.buttonTextDisabled, variant === 'plain' && s.buttonTextPlain]
  const color = disabled ? (s.buttonTextDisabled.color as string) : variant === 'plain' ? (s.buttonTextPlain.color as string) : (s.buttonText.color as string)
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityState={{ disabled, busy: !!busy }}
      disabled={disabled}
      onPress={() => !busy && onPress()}
      {...ring.handlers}
      style={({ pressed }) => [
        s.button,
        variant === 'primary' && s.buttonPrimary,
        variant === 'primary' && pressed && !busy && s.buttonPrimaryPressed,
        disabled && s.buttonDisabled,
        variant === 'plain' && s.buttonPlain,
        wide && variant !== 'plain' && s.buttonWide,
        style,
      ]}
    >
      {busy ? <Busy color={color} /> : glyph ? <Glyph name={glyph} color={color} /> : null}
      <Text style={textStyle}>{label}</Text>
      {ring.focused && <View pointerEvents="none" style={s.focusRing} />}
    </Pressable>
  )
}

function Busy({ color }: { color: string }) {
  return <ActivityIndicator size="small" color={color} />
}

export function StateView({
  s,
  title,
  text,
  error,
  action,
}: {
  s: Styles
  title: string
  text: string
  error?: boolean
  action?: { label: string; glyph?: GlyphName; onPress: () => void }
}) {
  const color = (error ? s.stateIconTextError.color : s.stateIconText.color) as string
  return (
    <View style={s.state} accessibilityRole={error ? 'alert' : undefined} accessibilityLiveRegion={error ? 'assertive' : undefined}>
      <View style={[s.stateIcon, error && s.stateIconError]}>
        <Glyph name={error ? 'alert' : 'done'} color={color} size={26} />
      </View>
      <Text style={s.stateTitle} accessibilityRole="header">
        {title}
      </Text>
      <Text style={s.stateText}>{text}</Text>
      {action && <Button s={s} variant="primary" label={action.label} glyph={action.glyph} onPress={action.onPress} style={s.stateButton} />}
    </View>
  )
}
