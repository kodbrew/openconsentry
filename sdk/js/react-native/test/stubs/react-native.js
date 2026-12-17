export const View = 'View'
export const Text = 'Text'
export const Pressable = 'Pressable'
export const ScrollView = 'ScrollView'
export const Modal = 'Modal'
export const SafeAreaView = 'SafeAreaView'
export const ActivityIndicator = 'ActivityIndicator'
export const StyleSheet = { create: (s) => s, hairlineWidth: 1 }
export const Linking = { openURL: async () => {} }
// The screen and system settings, changeable by tests.
export const env = { scheme: 'light', width: 390, height: 844, announced: [] }
export const useColorScheme = () => env.scheme
export const useWindowDimensions = () => ({ width: env.width, height: env.height, scale: 2, fontScale: 1 })
export const Platform = { OS: 'ios', select: (o) => o.ios ?? o.default }
export const AccessibilityInfo = { announceForAccessibility: (m) => env.announced.push(m) }
