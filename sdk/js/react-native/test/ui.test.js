// The React Native gate's states, the reader, the scroll rule, the evidence it
// sends and the theme. Runs with test/setup.js, which stubs the native modules.
import { test, beforeEach } from 'node:test'
import assert from 'node:assert/strict'
import { act, createElement as h } from 'react'
import TestRenderer from 'react-test-renderer'
import { env } from 'react-native'
import {
  ConsentError,
  ConsentGate,
  ConsentThemeProvider,
  DocumentReader,
  createClient,
  labelsTr,
  resetThemeWarnings,
  useResolvedTheme,
} from '../dist/index.js'

globalThis.IS_REACT_ACT_ENVIRONMENT = true

const base = {
  document_id: 'd1', kind: 'terms', status: 'missing', version: 1, effective_at: '2026-01-01T00:00:00Z',
  published_at: '2026-01-01T00:00:00Z', backdated: false, language: 'en', body_html: '<p>text</p>', sha256: 'sha',
}
const terms = { ...base, document: 'terms', name: 'Terms', title: 'Terms of Use', required: true, version_id: 'v1' }
const privacy = { ...base, document: 'privacy', name: 'Privacy', title: 'Privacy Notice', required: true, version_id: 'v2' }
const news = { ...base, document: 'news', name: 'News', title: 'Newsletter', required: false, version_id: 'v3' }

const result = (extra = {}) => ({
  decision: 'consent_required', gate: 'signup', customer: 'user-42', mode: 'test', language: 'en',
  pending: [terms], optional_pending: [], documents: [terms], checked_at: '2026-01-02T00:00:00Z', ...extra,
})
const allow = { events: [], replayed: false, gate: { ...result(), decision: 'allow', pending: [] } }

function fakeClient({ check = async () => result(), record = async () => allow } = {}) {
  const calls = { checks: 0, records: [] }
  return {
    calls,
    checkGate: async (...a) => (calls.checks++, check(...a)),
    record: async (input) => (calls.records.push(input), record(input)),
    withdraw: async () => ({}),
    status: async () => ({}),
    markDocumentOpened() {},
  }
}

async function render(el) {
  let r
  await act(async () => {
    r = TestRenderer.create(el)
  })
  return r
}
const gate = (props, child = h('Text', { id: 'secret' }, 'content')) => render(h(ConsentGate, { gate: 'signup', ...props }, child))

const texts = (r) =>
  r.root
    .findAll((n) => n.type === 'Text')
    .map((n) => [].concat(n.props.children).filter((c) => typeof c === 'string').join(''))
const hasText = (r, t) => texts(r).some((x) => x.includes(t))
const buttons = (r) => r.root.findAll((n) => n.type === 'Pressable' && n.props.accessibilityRole === 'button')
const button = (r, label) => {
  const b = buttons(r).find((n) => n.props.accessibilityLabel === label || n.props.accessibilityLabel?.startsWith(label + ','))
  assert.ok(b, `a button "${label}" among ${buttons(r).map((n) => n.props.accessibilityLabel).join(' | ')}`)
  return b
}
const boxes = (r) => r.root.findAll((n) => n.type === 'Pressable' && n.props.accessibilityRole === 'checkbox')
const modal = (r) => r.root.findByType('Modal')
const flat = (style, state = { pressed: false }) => {
  const s = typeof style === 'function' ? style(state) : style
  return Object.assign({}, ...[s].flat(Infinity).filter(Boolean))
}
const press = (b) => act(async () => b.props.onPress())
const wait = (ms) => new Promise((res) => setTimeout(res, ms))

/** Opens a document in the reader and waits for the modal to report it on screen. */
async function open(r, title, read = 'Read') {
  await press(button(r, `${read}, ${title}`))
  await act(async () => modal(r).props.onShow())
}
const message = (r, data) => act(async () => r.root.findByType('WebView').props.onMessage({ nativeEvent: { data } }))

beforeEach(() => {
  env.scheme = 'light'
  env.width = 390
  env.height = 844
  env.announced.length = 0
  resetThemeWarnings()
})

test('loading: nothing for the first 150 ms, then skeletons and a disabled Continue', async () => {
  const r = await gate({ client: fakeClient({ check: () => new Promise(() => {}) }) })
  assert.equal(r.toJSON(), null)
  await act(async () => wait(200))
  assert.ok(hasText(r, 'Loading documents…'))
  const cont = button(r, 'Continue')
  assert.equal(cont.props.disabled, true)
  assert.equal(r.root.findAllByType('ActivityIndicator').length, 1)
})

test('a custom loading node replaces the loading state', async () => {
  const r = await gate({ client: fakeClient({ check: () => new Promise(() => {}) }), loading: h('Text', null, 'mine') })
  assert.deepEqual(texts(r), ['mine'])
})

test('error: the message and Try again, which checks again', async () => {
  let fail = true
  const errors = []
  const client = fakeClient({ check: async () => { if (fail) throw new Error('offline'); return result() } })
  const r = await gate({ client, onError: (e) => errors.push(e) })
  assert.ok(hasText(r, 'We could not load the documents.'))
  assert.ok(hasText(r, 'Check your connection and try again.'))
  assert.equal(errors.length, 1)
  fail = false
  await press(button(r, 'Try again'))
  assert.equal(client.calls.checks, 2)
  assert.equal(boxes(r).length, 1)
})

test('empty: nothing to accept, and Continue checks again', async () => {
  const client = fakeClient({ check: async () => result({ pending: [], documents: [] }) })
  const r = await gate({ client })
  assert.ok(hasText(r, 'Nothing to accept'))
  await press(button(r, 'Continue'))
  assert.equal(client.calls.checks, 2)
})

test('cards: Read, lock and hint, Optional badge, progress line, disabled Continue', async () => {
  const client = fakeClient({ check: async () => result({ pending: [terms, privacy], optional_pending: [news] }) })
  const r = await gate({ client })
  assert.equal(boxes(r).length, 3)
  for (const b of boxes(r)) {
    assert.equal(b.props.disabled, true)
    assert.equal(b.props.accessibilityHint, 'Open and read the text to accept it.')
  }
  assert.ok(hasText(r, 'OPTIONAL'))
  assert.ok(hasText(r, 'VERSION 1'))
  assert.ok(hasText(r, '0 of 2 required accepted'))
  const cont = button(r, 'Continue')
  assert.equal(cont.props.disabled, true)
  const style = flat(cont.props.style)
  assert.equal(style.backgroundColor, '#EDEDEF', 'neutral grey')
  assert.equal(style.borderWidth, 1)
  assert.ok(style.minHeight >= 48)
})

test("the reader page escapes the font family: it cannot leave the CSS string or the <style> element", async () => {
  const family = 'Evil"</style><script>alert(1)</script>\n'
  const r = await gate({ client: fakeClient({ check: async () => result({ pending: [terms] }) }), theme: { fontFamily: family } })
  await open(r, 'Terms of Use')
  const html = r.root.findByType('WebView').props.source.html
  assert.ok(!html.includes('</style><script>alert'), 'no element closed by the name')
  assert.match(html, /--oc-font:"Evil\\22 \\3c \\2f style\\3e /)
  assert.equal(html.split('</style>').length, 2, 'one style element, closed once')
})

test('reading and accepting in the reader ticks the box; Continue records and opens the gate', async () => {
  const allows = []
  const client = fakeClient({ check: async () => result({ pending: [terms, privacy] }) })
  const r = await gate({ client, onAllow: (...a) => allows.push(a) })
  await open(r, 'Terms of Use')
  assert.equal(modal(r).props.visible, true)
  const html = r.root.findByType('WebView').props.source.html
  assert.match(html, /<p>text<\/p>/)
  assert.match(html, /id="oc-end"/, 'the end is the last element, seen by an IntersectionObserver')
  assert.match(html, /IntersectionObserver/)
  // Only the reader's own script runs: a script in the text has no nonce.
  const nonce = html.match(/script-src 'nonce-([a-z0-9]+)'/)[1]
  assert.match(html, /http-equiv="Content-Security-Policy" content="default-src 'none';/)
  assert.ok(html.includes(`<script nonce="${nonce}">`))
  assert.equal(r.root.findByType('WebView').props.source.html, html, 'the same page on every render, so the web view does not reload')
  // Not required to scroll: Accept right away.
  await press(button(r, 'Accept'))
  assert.equal(modal(r).props.visible, false)
  assert.ok(hasText(r, '✓ Read'))
  assert.equal(boxes(r)[0].props.accessibilityState.checked, true)
  assert.ok(hasText(r, '1 of 2 required accepted'))
  // The second one through its box: opened, closed, then ticked.
  await open(r, 'Privacy Notice')
  await press(button(r, 'Close'))
  assert.equal(boxes(r)[1].props.disabled, false)
  await press(boxes(r)[1])
  assert.ok(hasText(r, '2 of 2 required accepted'))
  await press(button(r, 'Continue'))
  await act(async () => wait(0))
  assert.equal(allows.length, 1)
  assert.ok(r.root.findAll((n) => n.props.id === 'secret').length > 0)
  assert.deepEqual(client.calls.records[0].presentation, {
    method: 'explicit', opened_documents: ['terms', 'privacy'], scrolled_documents: [], scroll_required: false,
  })
})

test('scroll rule from the server: Accept waits for the end, which a screen reader hears', async () => {
  const client = fakeClient({ check: async () => result({ require_scroll_to_end: true }) })
  const r = await gate({ client })
  await open(r, 'Terms of Use')
  assert.equal(boxes(r)[0].props.disabled, true, 'opening is not enough')
  const locked = button(r, 'Scroll to the end to accept')
  assert.equal(locked.props.disabled, true)
  await message(r, 'p:0.4')
  const bar = r.root.findAll((n) => n.type === 'View' && n.props.importantForAccessibility === 'no' && flat(n.props.style).height === 3)
  assert.equal(flat(bar[0].props.style).width, '40%')
  await message(r, 'end')
  assert.deepEqual(env.announced, ['Accept'])
  await press(button(r, 'Accept'))
  await press(button(r, 'Continue'))
  await act(async () => wait(0))
  assert.deepEqual(client.calls.records[0].presentation, {
    method: 'explicit', opened_documents: ['terms'], scrolled_documents: ['terms'], scroll_required: true,
  })
})

test('the card says Read again and ✓ Read only once its box unlocks, the same on every platform', async () => {
  const client = fakeClient({ check: async () => result({ pending: [terms, privacy], documents: [terms, privacy] }) })
  const r = await gate({ client, requireScrollToEnd: true })
  const again = () => buttons(r).some((n) => n.props.accessibilityLabel?.startsWith('Read again,'))
  const mark = () => r.root.findAll((n) => n.type === 'Text' && n.props.accessibilityLabel === 'Read').length > 0
  await open(r, 'Terms of Use')
  await message(r, 'p:0.5')
  await press(button(r, 'Close'))
  assert.equal(boxes(r)[0].props.disabled, true, 'half read: still locked')
  assert.equal(again(), false, 'half read: the card still says Read')
  assert.equal(mark(), false, 'half read: no ✓ Read')
  await open(r, 'Terms of Use')
  await message(r, 'end')
  await press(button(r, 'Close'))
  assert.equal(boxes(r)[0].props.disabled, false)
  assert.equal(again(), true, 'read to the end: Read again')
  assert.equal(mark(), true, 'read to the end: ✓ Read')
})

test('without the scroll rule, opening unlocks the box and the card says Read again', async () => {
  const r = await gate({ client: fakeClient(), requireScrollToEnd: false })
  await open(r, 'Terms of Use')
  await press(button(r, 'Close'))
  assert.equal(boxes(r)[0].props.disabled, false)
  assert.ok(button(r, 'Read again'))
})

test('every open of the reader starts at the top with no progress and Accept locked', async () => {
  const client = fakeClient({ check: async () => result({ pending: [terms, privacy], documents: [terms, privacy] }) })
  const r = await gate({ client, requireScrollToEnd: true })
  const progress = () => {
    const bar = r.root.findAll((n) => n.type === 'View' && n.props.importantForAccessibility === 'no' && flat(n.props.style).height === 3)
    return flat(bar[0].props.style).width
  }
  let page = null
  const fresh = (what) => {
    // A new WebView with a new page: it is at the top of the text.
    const web = r.root.findByType('WebView')
    assert.notEqual(web, page, `${what}: a new page, at the top`)
    page = web
    assert.equal(progress(), '0%', `${what}: progress starts at 0`)
    assert.equal(button(r, 'Scroll to the end to accept').props.disabled, true, `${what}: Accept is locked`)
    assert.ok(!buttons(r).some((b) => b.props.accessibilityLabel === 'Accept'), `${what}: no Accept`)
  }

  // Part of the way down, then closed.
  await open(r, 'Terms of Use')
  fresh('first open')
  await message(r, 'p:0.5')
  assert.equal(progress(), '50%', 'partly read')
  await press(button(r, 'Close'))

  // The same document again (its card still says Read: the box is locked): from the top.
  await open(r, 'Terms of Use')
  fresh('same document, after a partial read')

  // To the end, then closed without accepting.
  await message(r, 'end')
  assert.equal(progress(), '100%')
  assert.equal(button(r, 'Accept').props.disabled, false)
  await press(button(r, 'Close'))

  // Once more, now through Read again: the end reached before does not carry over.
  await open(r, 'Terms of Use', 'Read again')
  fresh('same document, after reaching the end')
  await press(button(r, 'Close'))

  // Another document after one was read to the end.
  await open(r, 'Privacy Notice')
  fresh('another document')
  await message(r, 'end')
  await press(button(r, 'Accept'))

  // Accept on the first one needs the end again in this open.
  await open(r, 'Terms of Use', 'Read again')
  fresh('same document, opened to accept')
  await message(r, 'end')
  await press(button(r, 'Accept'))
  await press(button(r, 'Continue'))
  await act(async () => wait(0))
  assert.deepEqual(client.calls.records[0].presentation, {
    method: 'explicit', opened_documents: ['terms', 'privacy'], scrolled_documents: ['terms', 'privacy'], scroll_required: true,
  })
})

test('the end reached in this gate session survives a reopen closed early: the box stays unlocked and the document is scrolled', async () => {
  const client = fakeClient({ check: async () => result({ pending: [terms, privacy], documents: [terms, privacy] }) })
  const r = await gate({ client, requireScrollToEnd: true })
  await open(r, 'Terms of Use')
  await message(r, 'end')
  await press(button(r, 'Close'))
  assert.equal(boxes(r)[0].props.disabled, false)
  // Reopened (locked again inside the reader) and closed before the end.
  await open(r, 'Terms of Use', 'Read again')
  assert.equal(button(r, 'Scroll to the end to accept').props.disabled, true)
  await press(button(r, 'Close'))
  assert.equal(boxes(r)[0].props.disabled, false, 'the earlier end still counts in this session')
  await press(boxes(r)[0])
  await open(r, 'Privacy Notice')
  await message(r, 'end')
  await press(button(r, 'Accept'))
  await press(button(r, 'Continue'))
  await act(async () => wait(0))
  assert.deepEqual(client.calls.records[0].presentation.scrolled_documents, ['terms', 'privacy'])
})

test('a new gate session starts with no scroll evidence', async () => {
  const check = async () => result({ pending: [terms, privacy], documents: [terms, privacy] })
  // Gate A: the first document read to the end, then the gate goes away.
  const a = await gate({ client: fakeClient({ check }), requireScrollToEnd: true })
  await open(a, 'Terms of Use')
  await message(a, 'end')
  await press(button(a, 'Close'))
  assert.equal(boxes(a)[0].props.disabled, false)
  await act(async () => a.unmount())

  // Gate B, same documents, scroll rule on: nothing is unlocked.
  const b = await gate({ client: fakeClient({ check }), requireScrollToEnd: true })
  assert.deepEqual(boxes(b).map((x) => x.props.disabled), [true, true], 'locked in a new gate')
  await open(b, 'Terms of Use')
  assert.equal(button(b, 'Scroll to the end to accept').props.disabled, true, 'the reader starts locked')
  await press(button(b, 'Close'))
  assert.equal(boxes(b)[0].props.disabled, true)
  await act(async () => b.unmount())

  // Gate C accepts by another allowed path (rule off, opened only): no scrolled documents.
  const clientC = fakeClient({ check })
  const c = await gate({ client: clientC, requireScrollToEnd: false })
  for (const t of ['Terms of Use', 'Privacy Notice']) {
    await open(c, t)
    await press(button(c, 'Accept'))
  }
  await press(button(c, 'Continue'))
  await act(async () => wait(0))
  assert.deepEqual(clientC.calls.records[0].presentation.scrolled_documents ?? [], [])
})

test('the requireScrollToEnd prop wins over the server', async () => {
  const off = await gate({ client: fakeClient({ check: async () => result({ require_scroll_to_end: true }) }), requireScrollToEnd: false })
  await open(off, 'Terms of Use')
  assert.equal(button(off, 'Accept').props.disabled, false)
  const on = await gate({ client: fakeClient(), requireScrollToEnd: true })
  await open(on, 'Terms of Use')
  assert.equal(button(on, 'Scroll to the end to accept').props.disabled, true)
})

test('a document without text counts as read to the end and says so', async () => {
  const empty = { ...terms, body_html: '' }
  const r = await gate({ client: fakeClient({ check: async () => result({ pending: [empty], documents: [empty] }) }), requireScrollToEnd: true })
  await open(r, 'Terms of Use')
  assert.ok(hasText(r, 'This document has no text yet.'))
  assert.equal(button(r, 'Accept').props.disabled, false)
})

test('submitting, then a save error that keeps the answers; a 4xx checks again', async () => {
  let fail = new Error('offline')
  let release
  const client = fakeClient({
    record: () => new Promise((res, rej) => (release = () => (fail ? rej(fail) : res(allow)))),
  })
  const errors = []
  const r = await gate({ client, onError: (e) => errors.push(e) })
  await open(r, 'Terms of Use')
  await press(button(r, 'Accept'))
  await press(button(r, 'Continue'))
  const busy = button(r, 'Saving…')
  assert.equal(busy.props.accessibilityState.busy, true)
  await act(async () => (release(), wait(0)))
  assert.ok(hasText(r, 'Your answers were not saved. Try again.'))
  assert.equal(boxes(r)[0].props.accessibilityState.checked, true, 'answers kept')
  assert.equal(errors.length, 1)

  fail = new ConsentError(409, 'version_changed', 'changed')
  await press(button(r, 'Continue'))
  await act(async () => (release(), wait(0)))
  assert.equal(client.calls.checks, 2, 'a 4xx asks the server again')
})

test('one idempotency key while the form is open; changed answers take a new one', async () => {
  let fail = true
  const client = fakeClient({
    check: async () => result({ pending: [terms], optional_pending: [news] }),
    record: async () => {
      if (fail) throw new ConsentError(0, 'network', 'offline')
      return allow
    },
  })
  const r = await gate({ client })
  await open(r, 'Terms of Use')
  await press(button(r, 'Accept'))
  await press(button(r, 'Continue'))
  await act(async () => wait(0))
  await press(button(r, 'Continue'))
  await act(async () => wait(0))
  const [a, b] = client.calls.records
  assert.ok(a.idempotency_key)
  assert.equal(b.idempotency_key, a.idempotency_key)
  await open(r, 'Newsletter')
  await press(button(r, 'Close'))
  await press(boxes(r)[1])
  fail = false
  await press(button(r, 'Continue'))
  await act(async () => wait(0))
  const c = client.calls.records[2]
  assert.equal(c.decisions[1].action, 'accept')
  assert.notEqual(c.idempotency_key, a.idempotency_key)
  assert.ok(r.root.findAll((n) => n.props.id === 'secret').length > 0)
})

test('language="tr" gives the Turkish labels', async () => {
  const r = await gate({ client: fakeClient(), language: 'tr' })
  assert.ok(hasText(r, 'Devam etmeden önce'))
})

test('Turkish labels', async () => {
  const r = await gate({ client: fakeClient({ check: async () => result({ pending: [terms], optional_pending: [news] }) }), labels: labelsTr })
  assert.ok(hasText(r, 'Devam etmeden önce'))
  assert.ok(hasText(r, 'İSTEĞE BAĞLI'))
  assert.ok(hasText(r, '1 zorunlu metinden 0 tanesi kabul edildi'))
  await open(r, 'Terms of Use', 'Oku')
  await press(button(r, 'Kabul ediyorum'))
  assert.ok(hasText(r, '✓ Okundu'))
  button(r, 'Tekrar oku')
  button(r, 'Devam')
})

test('the reader is full screen on phones and a 760 modal on tablets', async () => {
  const phone = await gate({ client: fakeClient() })
  await open(phone, 'Terms of Use')
  assert.equal(modal(phone).props.presentationStyle, 'fullScreen')
  assert.equal(modal(phone).props.transparent, false)

  env.width = 1024
  env.height = 768
  const tablet = await gate({ client: fakeClient() })
  await open(tablet, 'Terms of Use')
  assert.equal(modal(tablet).props.transparent, true)
  const card = tablet.root.findAll((n) => n.type === 'View' && n.props.accessibilityViewIsModal)
  assert.equal(flat(card[0].props.style).width, 760)
  assert.equal(flat(card[0].props.style).height, 720)
})

test('the theme: prop over provider over server over defaults, dark mode', async () => {
  const seen = []
  const Probe = (props) => {
    const t = useResolvedTheme(props, props.server)
    seen.push(t)
    return null
  }
  const server = { light: { accent: '#0F766E', surface: '#FAFAFA' }, corner_radius: 4 }
  await render(
    h(ConsentThemeProvider, { theme: { light: { accent: '#2563EB', text: '#111111' } } }, h(Probe, { server, theme: { light: { text: '#222222' } } })),
  )
  let t = seen.at(-1)
  assert.equal(t.mode, 'light')
  assert.equal(t.tokens.accent, '#2563EB', 'provider over server')
  assert.equal(t.tokens.text, '#222222', 'prop over provider')
  assert.equal(t.tokens.surface, '#FAFAFA', 'server over defaults')
  assert.equal(t.radius, 4)

  await render(h(Probe, { theme: { light: { accent: '#F59E0B' } } }))
  t = seen.at(-1)
  assert.equal(t.tokens.accent, '#F59E0B')
  assert.equal(t.derived.accentNeedsEdge, true)

  env.scheme = 'dark'
  await render(h(Probe, {}))
  assert.equal(seen.at(-1).mode, 'dark')
  await render(h(ConsentThemeProvider, { colorScheme: 'light' }, h(Probe, {})))
  assert.equal(seen.at(-1).mode, 'light')

  // camelCase keys from the server are not read.
  env.scheme = 'light'
  await render(h(Probe, { server: { light: { accentForeground: '#000000', secondary_text: '#333333' } } }))
  assert.notEqual(seen.at(-1).tokens.accentForeground, '#000000')
  assert.equal(seen.at(-1).tokens.secondaryText, '#333333')
})

test('the gate takes the theme the server sends with the gate', async () => {
  const client = fakeClient({ check: async () => result({ theme: { light: { accent: '#0F766E' } } }) })
  const r = await gate({ client })
  await open(r, 'Terms of Use')
  await press(button(r, 'Accept'))
  assert.equal(flat(button(r, 'Continue').props.style).backgroundColor, '#0F766E')
})

test('debug warnings name the wire keys and never throw', async () => {
  const warns = []
  const orig = console.warn
  console.warn = (m) => warns.push(m)
  try {
    await gate({ client: fakeClient(), theme: { light: { accent: '#2563EB', accentForeground: '#3B6FEF' }, cornerRadius: 99 } })
  } finally {
    console.warn = orig
  }
  assert.ok(warns.some((w) => /^\[OpenConsentry\] theme: accent_foreground on accent is [\d.]+:1, needs 4\.5:1 \(light\)$/.test(w)), warns.join('\n'))
  assert.ok(warns.some((w) => /corner/i.test(w)), warns.join('\n'))
})

test('DocumentReader shows loading, then an error with Try again, then the document', async () => {
  let fail = true
  globalThis.fetch = async () => {
    await wait(5)
    if (fail) throw new TypeError('offline')
    return new Response(JSON.stringify({ ...terms, theme: { light: { accent: '#0F766E' } } }), { status: 200 })
  }
  const client = createClient({ baseUrl: 'https://consent.example.com', token: 'oc_ct_t' })
  const r = await render(h(DocumentReader, { client }))
  let opening
  await act(async () => {
    opening = client.openDocument('terms').catch((e) => e)
  })
  assert.equal(modal(r).props.visible, true)
  assert.ok(hasText(r, 'Loading…'))
  await act(async () => wait(20))
  assert.ok(await opening instanceof Error)
  assert.ok(hasText(r, 'We could not load this document.'))
  fail = false
  await press(button(r, 'Try again'))
  await act(async () => wait(20))
  assert.match(r.root.findByType('WebView').props.source.html, /<p>text<\/p>/)
  assert.equal(buttons(r).length, 1, 'only Close')
  await act(async () => r.unmount())
})
