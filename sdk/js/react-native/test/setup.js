// Replaces react-native and react-native-webview with plain host components,
// so the gate renders in Node with react-test-renderer.
import { registerHooks } from 'node:module'

const stubs = {
  'react-native': new URL('./stubs/react-native.js', import.meta.url).href,
  'react-native-webview': new URL('./stubs/react-native-webview.js', import.meta.url).href,
}

registerHooks({
  resolve(specifier, context, next) {
    const url = stubs[specifier]
    return url ? { url, shortCircuit: true } : next(specifier, context)
  },
})
