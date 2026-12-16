// A browser-like global scope for React Testing Library: happy-dom's window
// properties copied onto globalThis, a controllable IntersectionObserver, and
// fonts. Import it before React DOM.
import { Window } from 'happy-dom'

const win = new Window({ url: 'https://app.example.com/' })
const keep = new Set(['fetch', 'Response', 'Request', 'Headers', 'AbortController', 'AbortSignal', 'setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'queueMicrotask', 'console', 'crypto', 'performance', 'URL', 'URLSearchParams', 'TextEncoder', 'TextDecoder', 'structuredClone'])
for (const k of Object.getOwnPropertyNames(win)) {
  // Node's own globals stay (reading some of them through the window crashes
  // Node); React Testing Library builds events from the node's own window.
  if (keep.has(k) || k in globalThis) continue
  try {
    Object.defineProperty(globalThis, k, { value: win[k], configurable: true, writable: true })
  } catch {
    // read-only in Node
  }
}
globalThis.window = win
globalThis.document = win.document
globalThis.IS_REACT_ACT_ENVIRONMENT = true

/** Every IntersectionObserver made, so a test can report the end of a text as in view. */
export const observers = []
globalThis.IntersectionObserver = win.IntersectionObserver = class {
  constructor(cb, opts) {
    this.cb = cb
    this.opts = opts
    this.targets = []
    observers.push(this)
  }
  observe(t) {
    this.targets.push(t)
  }
  disconnect() {
    this.targets = []
  }
  unobserve() {}
  takeRecords() {
    return []
  }
}

/** Reports every observed element as in view (the reader's end of text). */
export function reachEnd() {
  for (const o of observers) if (o.targets.length) o.cb(o.targets.map((target) => ({ target, isIntersecting: true })))
}
