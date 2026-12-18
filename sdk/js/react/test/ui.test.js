// The gate and reader in a DOM (happy-dom) with React Testing Library: every
// state, the Read → reader → Accept flow, the scroll rule, the presentation,
// the keyboard and the theme on the root.
import { observers, reachEnd } from './dom.js'
import { test, afterEach } from 'node:test'
import assert from 'node:assert/strict'
import { createElement as h } from 'react'
import { render, screen, fireEvent, act, cleanup, waitFor, within } from '@testing-library/react'
import { ConsentError, ConsentGate, DocumentReader, createBrowserClient, labelsTr } from '../dist/index.js'

afterEach(() => {
  cleanup()
  observers.length = 0
})

const doc = (key, extra = {}) => ({
  document: key, document_id: `id-${key}`, name: key, kind: key, category: 'contract', required: true, status: 'missing',
  version_id: `v-${key}`, version: 3, effective_at: '2026-01-01T00:00:00Z', published_at: '2026-01-01T00:00:00Z',
  backdated: false, language: 'en', title: key === 'terms' ? 'Terms of Use' : key === 'privacy' ? 'Privacy Notice' : 'Marketing emails',
  body_html: `<p>${key} text</p>`, sha256: `sha-${key}`, ...extra,
})
const terms = doc('terms')
const privacy = doc('privacy', { version: 4, accepted_version: 3 })
const marketing = doc('marketing', { required: false, version: 1, category: 'consent' })
const gateRes = (extra = {}) => ({
  decision: 'consent_required', gate: 'signup', customer: 'u1', mode: 'test', language: 'en',
  pending: [terms, privacy], optional_pending: [marketing], documents: [terms, privacy, marketing], checked_at: '2026-01-02T00:00:00Z', ...extra,
})
const allow = (extra = {}) => ({ ...gateRes(), decision: 'allow', pending: [], optional_pending: [], ...extra })

function fakeClient({ check = async () => gateRes(), record = async () => ({ events: [], replayed: false, gate: allow() }) } = {}) {
  const calls = { check: 0, record: [] }
  return {
    calls,
    checkGate: async (...a) => (calls.check++, check(...a)),
    record: async (input) => (calls.record.push(input), record(input)),
    markDocumentOpened() {},
  }
}

function deferred() {
  let resolve
  const promise = new Promise((r) => (resolve = r))
  return { promise, resolve }
}

async function show(props = {}, child = h('p', { 'data-testid': 'content' }, 'content')) {
  const client = props.client ?? fakeClient()
  let r
  await act(async () => {
    r = render(h(ConsentGate, { client, gate: 'signup', ...props }, child))
  })
  return { client, ...r }
}

const card = (title) => screen.getByRole('heading', { name: title, level: 3 }).closest('section')
const dialog = () => document.querySelector('dialog.oc-reader')

async function readAndAccept(title) {
  await act(async () => fireEvent.click(within(card(title)).getByRole('button', { name: /^(Read|Read again)/ })))
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: /Accept/ })))
}

test('loading: nothing for 150 ms, then the title, skeletons and a disabled Continue', async () => {
  let resolve
  const client = fakeClient({ check: () => new Promise((r) => (resolve = r)) })
  const { container } = await show({ client })
  assert.equal(container.textContent, '')
  await act(() => new Promise((r) => setTimeout(r, 200)))
  assert.ok(screen.getByRole('heading', { name: 'Before you continue' }))
  assert.equal(screen.getByRole('status').textContent, 'Loading documents…')
  assert.equal(screen.getByRole('button', { name: 'Continue' }).getAttribute('aria-disabled'), 'true')
  assert.equal(container.querySelectorAll('.oc-gate__skeleton').length, 2)
  assert.equal(container.querySelector('.oc-gate').getAttribute('aria-busy'), 'true')
  await act(async () => resolve(gateRes()))
  assert.ok(screen.getByRole('heading', { name: 'Terms of Use' }))
})

test('a custom loading node replaces the gate loading state', async () => {
  const client = fakeClient({ check: () => new Promise(() => {}) })
  await show({ client, loading: h('p', null, 'wait') })
  assert.ok(screen.getByText('wait'))
})

test('error: an alert with Try again, which checks again', async () => {
  let fail = true
  const errors = []
  const client = fakeClient({ check: async () => (fail ? Promise.reject(new TypeError('offline')) : gateRes()) })
  await show({ client, onError: (e) => errors.push(e) })
  const alert = screen.getByRole('alert')
  assert.match(alert.textContent, /We could not load the documents\./)
  assert.match(alert.textContent, /Check your connection and try again\./)
  assert.equal(errors.length, 1)
  fail = false
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Try again' })))
  assert.equal(client.calls.check, 2)
  assert.ok(screen.getByRole('heading', { name: 'Terms of Use' }))
})

test('empty: nothing to accept, and Continue asks the server again', async () => {
  const client = fakeClient({ check: async () => gateRes({ pending: [], optional_pending: [] }) })
  await show({ client })
  assert.ok(screen.getByRole('heading', { name: 'Nothing to accept' }))
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  assert.equal(client.calls.check, 2)
})

test('cards: version line, Optional badge, lock and hint, progress, a disabled Continue', async () => {
  const { container } = await show()
  const t = card('Terms of Use')
  assert.equal(t.querySelector('.oc-gate__meta').textContent, 'VERSION 3')
  assert.equal(card('Privacy Notice').querySelector('.oc-gate__meta').textContent, 'VERSION 4 · YOU ACCEPTED V3')
  assert.equal(card('Marketing emails').querySelector('.oc-gate__optional').textContent, 'OPTIONAL')
  assert.equal(card('Terms of Use').querySelector('.oc-gate__optional'), null)
  const box = within(t).getByRole('checkbox', { name: 'I have read and accept this.' })
  assert.equal(box.disabled, true)
  assert.equal(document.getElementById(box.getAttribute('aria-describedby')).textContent, 'Open and read the text to accept it.')
  assert.ok(t.querySelector('.oc-gate__box svg'), 'lock glyph')
  assert.equal(container.querySelector('.oc-gate__progress').textContent, '0 of 2 required accepted')
  assert.equal(screen.getByRole('button', { name: 'Continue' }).getAttribute('aria-disabled'), 'true')
  assert.equal(container.querySelectorAll('.oc-gate__read--again').length, 0)
})

test('Read opens the reader; without the scroll rule Accept is ready at once and ticks the box', async () => {
  const opened = []
  const client = fakeClient()
  client.markDocumentOpened = (k) => opened.push(k)
  const { container } = await show({ client })
  const readButton = within(card('Terms of Use')).getByRole('button', { name: /^Read/ })
  readButton.focus()
  await act(async () => fireEvent.click(readButton))
  const d = dialog()
  assert.ok(d.open)
  assert.equal(within(d).getByRole('heading').textContent, 'Terms of Use')
  assert.equal(d.querySelector('.oc-reader__meta').textContent, 'VERSION 3 · ENGLISH')
  assert.equal(d.getAttribute('lang'), 'en')
  assert.ok(d.querySelector('.oc-reader__progress'), 'progress bar from the gate')
  assert.deepEqual(opened, ['terms'])
  // Opened is enough: the box behind the reader is already unlocked.
  assert.equal(within(card('Terms of Use')).getByRole('checkbox').disabled, false)
  const accept = within(d).getByRole('button', { name: 'Accept' })
  assert.equal(accept.disabled, false)
  await act(async () => fireEvent.click(accept))
  assert.equal(dialog(), null)
  assert.equal(document.activeElement, readButton, 'focus returns to the Read button')
  assert.equal(within(card('Terms of Use')).getByRole('checkbox').checked, true)
  assert.equal(readButton.textContent, 'Read again')
  assert.equal(card('Terms of Use').querySelector('.oc-gate__readmark').textContent, 'Read')
  assert.equal(container.querySelector('.oc-gate__progress').textContent, '1 of 2 required accepted')
})

test('scroll rule on: Accept waits for the end of the text, then unlocks', async () => {
  await show({ requireScrollToEnd: true })
  await act(async () => fireEvent.click(within(card('Terms of Use')).getByRole('button', { name: /^Read/ })))
  const accept = within(dialog()).getByRole('button', { name: 'Scroll to the end to accept' })
  assert.equal(accept.disabled, true)
  assert.equal(within(card('Terms of Use')).getByRole('checkbox').disabled, true, 'opened is not enough')
  await act(async () => reachEnd())
  assert.equal(within(dialog()).getByRole('button', { name: 'Accept' }).disabled, false)
  assert.equal(within(card('Terms of Use')).getByRole('checkbox').disabled, false)
  assert.equal(dialog().querySelector('.oc-reader__progress').style.width, '100%')
  // Closed without accepting: the box is unlocked but not ticked; reading again starts over.
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Close' })))
  assert.equal(within(card('Terms of Use')).getByRole('checkbox').checked, false)
  await act(async () => fireEvent.click(within(card('Terms of Use')).getByRole('button', { name: /^Read again/ })))
  assert.equal(within(dialog()).getByRole('button', { name: 'Scroll to the end to accept' }).disabled, true)
})

test('the card says Read again and ✓ Read only once its box unlocks, the same on every platform', async () => {
  await show({ requireScrollToEnd: true })
  const read = () => within(card('Terms of Use')).getByRole('button', { name: /^Read/ })
  const mark = () => card('Terms of Use').querySelector('.oc-gate__readmark')
  const body = () => dialog().querySelector('.oc-reader__body')
  await act(async () => fireEvent.click(read()))
  await act(async () => {
    const b = body()
    Object.defineProperty(b, 'clientHeight', { configurable: true, value: 100 })
    Object.defineProperty(b, 'scrollHeight', { configurable: true, value: 1100 })
    b.scrollTop = 500
    fireEvent.scroll(b)
  })
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Close' })))
  assert.equal(within(card('Terms of Use')).getByRole('checkbox').disabled, true, 'half read: still locked')
  assert.match(read().textContent, /^Read$/, 'half read: the card still says Read')
  assert.equal(mark(), null, 'half read: no ✓ Read')
  await act(async () => fireEvent.click(read()))
  await act(async () => reachEnd())
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Close' })))
  assert.equal(within(card('Terms of Use')).getByRole('checkbox').disabled, false)
  assert.match(read().textContent, /^Read again$/, 'read to the end: Read again')
  assert.notEqual(mark(), null, 'read to the end: ✓ Read')
})

test('without the scroll rule, opening unlocks the box and the card says Read again', async () => {
  await show({ requireScrollToEnd: false })
  await act(async () => fireEvent.click(within(card('Terms of Use')).getByRole('button', { name: /^Read/ })))
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Close' })))
  assert.equal(within(card('Terms of Use')).getByRole('checkbox').disabled, false)
  assert.ok(within(card('Terms of Use')).getByRole('button', { name: /^Read again/ }))
})

test('every open of the reader starts at the top with no progress and Accept locked', async () => {
  const client = fakeClient({ check: async () => gateRes({ optional_pending: [] }) })
  await show({ client, requireScrollToEnd: true })
  const body = () => dialog().querySelector('.oc-reader__body')
  const progress = () => dialog().querySelector('.oc-reader__progress').style.width
  const close = () => act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Close' })))
  const open = (title, read = /^Read/) => act(async () => fireEvent.click(within(card(title)).getByRole('button', { name: read })))
  const fresh = (what) => {
    assert.equal(body().scrollTop, 0, `${what}: at the top`)
    assert.equal(progress(), '0%', `${what}: progress starts at 0`)
    assert.equal(within(dialog()).getByRole('button', { name: 'Scroll to the end to accept' }).disabled, true, `${what}: Accept is locked`)
    assert.equal(within(dialog()).queryByRole('button', { name: 'Accept' }), null, `${what}: no Accept`)
  }
  // A text taller than its box, scrolled half way: the layout happy-dom does not have.
  const scrollHalf = () => {
    const b = body()
    Object.defineProperty(b, 'clientHeight', { configurable: true, value: 100 })
    Object.defineProperty(b, 'scrollHeight', { configurable: true, value: 1100 })
    b.scrollTop = 500
    fireEvent.scroll(b)
  }

  // Part of the way down, then closed.
  await open('Terms of Use')
  fresh('first open')
  await act(async () => scrollHalf())
  assert.equal(progress(), '50%', 'partly read')
  await close()

  // The same document again: from the top.
  await open('Terms of Use')
  fresh('same document, after a partial read')

  // To the end, then closed without accepting.
  await act(async () => reachEnd())
  assert.equal(progress(), '100%')
  assert.equal(within(dialog()).getByRole('button', { name: 'Accept' }).disabled, false)
  await close()

  // Once more, now through Read again: the end reached before does not carry over.
  await open('Terms of Use', /^Read again/)
  fresh('same document, after reaching the end')
  await close()

  // Another document after one was read to the end.
  await open('Privacy Notice')
  fresh('another document')
  await act(async () => reachEnd())
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Accept' })))

  // Accept on the first one needs the end again in this open.
  await open('Terms of Use', /^Read again/)
  fresh('same document, opened to accept')
  await act(async () => reachEnd())
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Accept' })))
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  assert.deepEqual(client.calls.record[0].presentation, {
    method: 'explicit',
    opened_documents: ['terms', 'privacy'],
    scrolled_documents: ['terms', 'privacy'],
    scroll_required: true,
  })
})

test('the end reached in this gate session survives a reopen closed early: the box stays unlocked and the document is scrolled', async () => {
  const client = fakeClient({ check: async () => gateRes({ optional_pending: [] }) })
  await show({ client, requireScrollToEnd: true })
  const box = () => within(card('Terms of Use')).getByRole('checkbox')
  await act(async () => fireEvent.click(within(card('Terms of Use')).getByRole('button', { name: /^Read/ })))
  await act(async () => reachEnd())
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Close' })))
  assert.equal(box().disabled, false)
  // Reopened (locked again inside the reader) and closed before the end.
  await act(async () => fireEvent.click(within(card('Terms of Use')).getByRole('button', { name: /^Read again/ })))
  assert.equal(within(dialog()).getByRole('button', { name: 'Scroll to the end to accept' }).disabled, true)
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Close' })))
  assert.equal(box().disabled, false, 'the earlier end still counts in this session')
  await act(async () => fireEvent.click(box()))
  await act(async () => fireEvent.click(within(card('Privacy Notice')).getByRole('button', { name: /^Read/ })))
  await act(async () => reachEnd())
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Accept' })))
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  assert.deepEqual(client.calls.record[0].presentation.scrolled_documents, ['terms', 'privacy'])
})

test('a new gate session starts with no scroll evidence', async () => {
  // Gate A: the first document read to the end, then the gate goes away.
  const a = await show({ requireScrollToEnd: true })
  await act(async () => fireEvent.click(within(card('Terms of Use')).getByRole('button', { name: /^Read/ })))
  await act(async () => reachEnd())
  assert.equal(within(card('Terms of Use')).getByRole('checkbox').disabled, false)
  a.unmount()
  cleanup()

  // Gate B, same documents, scroll rule on: nothing is unlocked.
  const clientB = fakeClient()
  const b = await show({ client: clientB, requireScrollToEnd: true })
  assert.equal(within(card('Terms of Use')).getByRole('checkbox').disabled, true, 'locked in a new gate')
  assert.equal(within(card('Privacy Notice')).getByRole('checkbox').disabled, true)
  await act(async () => fireEvent.click(within(card('Terms of Use')).getByRole('button', { name: /^Read/ })))
  assert.equal(within(dialog()).getByRole('button', { name: 'Scroll to the end to accept' }).disabled, true, 'the reader starts locked')
  assert.equal(within(card('Terms of Use')).getByRole('checkbox').disabled, true)
  b.unmount()
  cleanup()

  // Gate C accepts by another allowed path (rule off, opened only): no scrolled documents.
  const clientC = fakeClient({ check: async () => gateRes({ optional_pending: [] }) })
  await show({ client: clientC, requireScrollToEnd: false })
  await readAndAccept('Terms of Use')
  await readAndAccept('Privacy Notice')
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  assert.deepEqual(clientC.calls.record[0].presentation.scrolled_documents ?? [], [])
})

test("the server's require_scroll_to_end applies, and the prop overrides it", async () => {
  const client = fakeClient({ check: async () => gateRes({ require_scroll_to_end: true }) })
  await show({ client })
  await act(async () => fireEvent.click(within(card('Terms of Use')).getByRole('button', { name: /^Read/ })))
  assert.ok(within(dialog()).getByRole('button', { name: 'Scroll to the end to accept' }))
  cleanup()
  await show({ client: fakeClient({ check: async () => gateRes({ require_scroll_to_end: true }) }), requireScrollToEnd: false })
  await act(async () => fireEvent.click(within(card('Terms of Use')).getByRole('button', { name: /^Read/ })))
  assert.ok(within(dialog()).getByRole('button', { name: 'Accept' }))
})

test('a document without text shows the empty reader and counts as read to the end', async () => {
  const client = fakeClient({ check: async () => gateRes({ pending: [doc('terms', { body_html: '' })], optional_pending: [] }) })
  await show({ client, requireScrollToEnd: true })
  await act(async () => fireEvent.click(screen.getByRole('button', { name: /^Read/ })))
  assert.ok(within(dialog()).getByRole('heading', { name: 'This document has no text yet.' }))
  assert.ok(within(dialog()).getByRole('button', { name: 'Accept' }))
})

test('Continue records explicit decisions with the presentation', async () => {
  const client = fakeClient({ check: async () => gateRes({ require_scroll_to_end: true }) })
  await show({ client, metadata: { screen: 'signup' } })
  await act(async () => fireEvent.click(within(card('Terms of Use')).getByRole('button', { name: /^Read/ })))
  await act(async () => reachEnd())
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Accept' })))
  await act(async () => fireEvent.click(within(card('Privacy Notice')).getByRole('button', { name: /^Read/ })))
  await act(async () => reachEnd())
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Accept' })))
  // Marketing opened but neither read to the end nor ticked.
  await act(async () => fireEvent.click(within(card('Marketing emails')).getByRole('button', { name: /^Read/ })))
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Close' })))
  assert.equal(document.querySelector('.oc-gate__progress').textContent, '2 of 2 required accepted')
  const cont = screen.getByRole('button', { name: 'Continue' })
  assert.equal(cont.getAttribute('aria-disabled'), null)
  await act(async () => fireEvent.click(cont))
  assert.equal(client.calls.record.length, 1)
  const rec = client.calls.record[0]
  assert.deepEqual(
    rec.decisions.map((d) => [d.document, d.action]),
    [['terms', 'accept'], ['privacy', 'accept'], ['marketing', 'decline']],
  )
  assert.deepEqual(rec.presentation, {
    method: 'explicit',
    opened_documents: ['terms', 'privacy', 'marketing'],
    scrolled_documents: ['terms', 'privacy'],
    scroll_required: true,
  })
  assert.deepEqual(rec.metadata, { screen: 'signup' })
  assert.ok(screen.getByTestId('content'))
})

test('the wire presentation carries scrolled_documents and scroll_required only when given', async () => {
  const bodies = []
  globalThis.fetch = async (_url, init) => (bodies.push(JSON.parse(init.body)), new Response(JSON.stringify({ events: [], replayed: false }), { status: 201 }))
  const c = createBrowserClient({ baseUrl: 'https://consent.example.com', token: 'oc_ct_t' })
  await c.record({ decisions: [], presentation: { method: 'explicit', opened_documents: ['a'], scrolled_documents: ['a'], scroll_required: false } })
  await c.record({ decisions: [], presentation: { method: 'explicit' } })
  assert.deepEqual(bodies[0].presentation, { method: 'explicit', opened_documents: ['a'], scrolled_documents: ['a'], scroll_required: false })
  assert.deepEqual(bodies[1].presentation, { method: 'explicit', opened_documents: [] })
})

test('submitting shows Saving…; a failed save keeps the answers and shows the banner; Continue retries', async () => {
  let attempt = 0
  let release
  const client = fakeClient({
    check: async () => gateRes({ pending: [terms], optional_pending: [] }),
    record: () => {
      attempt++
      if (attempt === 1) return new Promise((_, reject) => (release = () => reject(new TypeError('network'))))
      return Promise.resolve({ events: [], replayed: false, gate: allow() })
    },
  })
  const errors = []
  await show({ client, onError: (e) => errors.push(e) })
  await readAndAccept('Terms of Use')
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  const busy = screen.getByRole('button', { name: 'Saving…' })
  assert.equal(busy.getAttribute('aria-disabled'), 'true')
  // Busy keeps the accent fill and its label: aria-busy, not the grey disabled look.
  assert.equal(busy.getAttribute('aria-busy'), 'true')
  assert.equal(busy.disabled, false)
  assert.ok(busy.classList.contains('oc-button--primary'))
  const greyRule = [...document.querySelectorAll('style')].map((s) => s.textContent).join('').match(/[^}]*\{background:var\(--oc-disabled\)[^}]*\}/)[0]
  assert.match(greyRule, /\.oc-button\[aria-disabled=true\]:not\(\[aria-busy=true\]\)/)
  assert.doesNotMatch(greyRule, /\.oc-button\[aria-disabled=true\](?!:not\(\[aria-busy=true\]\))/)
  assert.equal(document.querySelector('form').getAttribute('aria-busy'), 'true')
  await act(async () => release())
  assert.equal(screen.getByRole('alert').textContent, 'Your answers were not saved. Try again.')
  assert.equal(within(card('Terms of Use')).getByRole('checkbox').checked, true, 'answers kept')
  assert.equal(errors.length, 1)
  assert.equal(client.calls.check, 1, 'no new check for a network error')
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  assert.ok(screen.getByTestId('content'))
})

test('one idempotency key while the form is open: the same answers reuse it, changed answers take a new one', async () => {
  let fail = true
  const client = fakeClient({
    check: async () => gateRes({ pending: [terms], optional_pending: [marketing] }),
    record: async () => {
      if (fail) throw new ConsentError(0, 'timeout', 'no answer')
      return { events: [], replayed: true, gate: allow() }
    },
  })
  await show({ client, metadata: { screen: 'signup' } })
  await readAndAccept('Terms of Use')
  const cont = () => screen.getByRole('button', { name: 'Continue' })
  await act(async () => fireEvent.click(cont()))
  await act(async () => fireEvent.click(cont()))
  const [first, second] = client.calls.record
  assert.ok(first.idempotency_key, 'the gate sends a key')
  assert.equal(second.idempotency_key, first.idempotency_key, 'Continue again sends the same body with the same key')
  // Opening the optional document changes the presentation; ticking it changes the decisions.
  await act(async () => fireEvent.click(within(card('Marketing emails')).getByRole('button', { name: /^Read/ })))
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Close' })))
  await act(async () => fireEvent.click(cont()))
  const third = client.calls.record[2]
  assert.deepEqual(third.presentation.opened_documents, ['terms', 'marketing'])
  assert.notEqual(third.idempotency_key, first.idempotency_key, 'another body, another key')
  await act(async () => fireEvent.click(within(card('Marketing emails')).getByRole('checkbox')))
  fail = false
  await act(async () => fireEvent.click(cont()))
  const fourth = client.calls.record[3]
  assert.equal(fourth.decisions[1].action, 'accept')
  assert.notEqual(fourth.idempotency_key, third.idempotency_key)
  assert.ok(screen.getByTestId('content'))
})

test('after a save with no answer, changed answers check first: a save that landed counts, and nothing is recorded again', async () => {
  let landed = false
  const client = fakeClient({
    check: async () => (landed ? allow() : gateRes({ pending: [terms], optional_pending: [marketing] })),
    record: async () => {
      landed = true // the server stored it, but the answer never came
      throw new ConsentError(0, 'timeout', 'no answer')
    },
  })
  const allowed = []
  await show({ client, onAllow: (res, receipt) => allowed.push([res, receipt]) })
  await readAndAccept('Terms of Use')
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  assert.equal(client.calls.record.length, 1)
  // Opening the optional document changes the presentation, so the body changes.
  await act(async () => fireEvent.click(within(card('Marketing emails')).getByRole('button', { name: /^Read/ })))
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Close' })))
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  assert.equal(client.calls.check, 2, 'the gate was asked again')
  assert.equal(client.calls.record.length, 1, 'no second recording')
  assert.equal(allowed.length, 1)
  assert.equal(allowed[0][0].decision, 'allow')
  assert.ok(screen.getByTestId('content'))
})

test('after a save with no answer, changed decisions are sent with a new key', async () => {
  let n = 0
  const client = fakeClient({
    check: async () => gateRes({ pending: [terms], optional_pending: [marketing] }),
    record: async () => {
      if (++n === 1) throw new ConsentError(503, 'unavailable', 'try later')
      return { events: [], replayed: false, gate: allow() }
    },
  })
  await show({ client })
  await readAndAccept('Terms of Use')
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  await readAndAccept('Marketing emails')
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  assert.equal(client.calls.check, 1, 'changed decisions are sent without asking')
  const [a, b] = client.calls.record
  assert.ok(b, 'still pending, so it was sent')
  assert.notEqual(a.idempotency_key, b.idempotency_key)
  assert.ok(screen.getByTestId('content'))
})

test('after a save that landed without an answer, a changed optional decision is still recorded', async () => {
  let landed = false
  const client = fakeClient({
    check: async () => (landed ? allow() : gateRes({ pending: [terms], optional_pending: [marketing] })),
    record: async (input) => {
      if (!landed) {
        landed = true // stored with marketing accepted, but the answer never came
        throw new ConsentError(0, 'timeout', 'no answer')
      }
      return { events: [], replayed: false, gate: allow() }
    },
  })
  await show({ client, offerOptional: true })
  await readAndAccept('Terms of Use')
  await readAndAccept('Marketing emails')
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  // The user changes their mind about marketing and presses Continue again.
  await act(async () => fireEvent.click(within(card('Marketing emails')).getByRole('checkbox')))
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  const [a, b] = client.calls.record
  assert.ok(b, 'the new choice was sent')
  assert.notEqual(a.idempotency_key, b.idempotency_key)
  const m = (r) => r.decisions.find((d) => d.version_id === marketing.version_id)
  assert.notDeepEqual(m(a), m(b))
})

test('after a save that landed without an answer, a gate that now needs something else shows it and records nothing', async () => {
  let landed = false
  const added = doc('cookies', { title: 'Cookie Policy' })
  const client = fakeClient({
    check: async () => (landed ? gateRes({ pending: [added], optional_pending: [] }) : gateRes({ pending: [terms], optional_pending: [marketing] })),
    record: async () => {
      landed = true
      throw new ConsentError(502, 'bad_gateway', 'upstream')
    },
  })
  const allowed = []
  await show({ client, onAllow: (res) => allowed.push(res) })
  await readAndAccept('Terms of Use')
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  await act(async () => fireEvent.click(within(card('Marketing emails')).getByRole('button', { name: /^Read/ })))
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Close' })))
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  assert.equal(client.calls.record.length, 1, 'the landed save is not recorded again')
  assert.equal(allowed.length, 0)
  assert.equal(screen.queryByTestId('content'), null, 'the gate still needs the new document')
  assert.ok(card('Cookie Policy'), 'the new document is shown')
})

test('metadata with a timestamp: a retry after no answer does not record twice', async () => {
  let landed = false
  const client = fakeClient({
    check: async () => (landed ? allow() : gateRes({ pending: [terms], optional_pending: [] })),
    record: async () => {
      landed = true
      throw new ConsentError(0, 'network', 'connection dropped')
    },
  })
  const { rerender } = await show({ client, metadata: { at: '2026-12-19T10:00:00Z' } })
  await readAndAccept('Terms of Use')
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  await act(async () =>
    rerender(h(ConsentGate, { client, gate: 'signup', metadata: { at: '2026-12-19T10:00:05Z' } }, h('p', { 'data-testid': 'content' }, 'content'))),
  )
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  assert.equal(client.calls.record.length, 1, 'the new timestamp did not cause a second recording')
  assert.ok(screen.getByTestId('content'))
})

test('a new check starts with a new idempotency key', async () => {
  let n = 0
  const client = fakeClient({
    check: async () => gateRes({ pending: [terms], optional_pending: [] }),
    record: async () => {
      if (++n === 1) throw new ConsentError(409, 'version_not_current', 'stale') // checks again
      return { events: [], replayed: false, gate: allow() }
    },
  })
  await show({ client })
  await readAndAccept('Terms of Use')
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  await waitFor(() => assert.equal(client.calls.check, 2))
  await readAndAccept('Terms of Use')
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  const [a, b] = client.calls.record
  assert.deepEqual(a.decisions, b.decisions)
  assert.notEqual(a.idempotency_key, b.idempotency_key)
})

test('the gate calls the latest onAllow, not the one from when its check started', async () => {
  const pending = deferred()
  const client = fakeClient({ check: () => pending.promise })
  const calls = []
  const { rerender } = await show({ client, onAllow: () => calls.push('old') })
  await act(async () => rerender(h(ConsentGate, { client, gate: 'signup', onAllow: () => calls.push('new') }, h('p', {}, 'content'))))
  await act(async () => pending.resolve(allow()))
  assert.deepEqual(calls, ['new'])
})

test('language="tr" gives the Turkish labels; labels still override them', async () => {
  await show({ language: 'tr', labels: { submit: 'İleri' } })
  assert.ok(screen.getByRole('heading', { name: 'Devam etmeden önce' }))
  assert.ok(screen.getByRole('button', { name: 'İleri' }))
})

test('a 4xx from the server checks the gate again instead', async () => {
  const client = fakeClient({
    check: async () => gateRes({ pending: [terms], optional_pending: [] }),
    record: async () => {
      throw new ConsentError(409, 'version_not_current', 'stale')
    },
  })
  await show({ client })
  await readAndAccept('Terms of Use')
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Continue' })))
  await waitFor(() => assert.equal(client.calls.check, 2))
})

test('keyboard: the reader takes focus, Tab stays inside, Escape closes and returns focus', async () => {
  await show()
  const read = within(card('Privacy Notice')).getByRole('button', { name: /^Read/ })
  read.focus()
  await act(async () => fireEvent.click(read))
  const d = dialog()
  const close = within(d).getByRole('button', { name: 'Close' })
  const accept = within(d).getByRole('button', { name: 'Accept' })
  // happy-dom's showModal is not modal; the reader's own trap covers that case.
  accept.focus()
  fireEvent.keyDown(d, { key: 'Tab' })
  assert.equal(document.activeElement, close, 'Tab from the last control goes to the first')
  fireEvent.keyDown(d, { key: 'Tab', shiftKey: true })
  assert.equal(document.activeElement, accept, 'Shift+Tab from the first goes to the last')
  await act(async () => fireEvent.keyDown(d, { key: 'Escape' }))
  assert.equal(dialog(), null)
  assert.equal(document.activeElement, read)
  // The native cancel event (Escape with showModal) closes it too.
  await act(async () => fireEvent.click(read))
  await act(async () => fireEvent(dialog(), new window.Event('cancel', { cancelable: true })))
  assert.equal(dialog(), null)
  // The box is a real checkbox: focusable once unlocked and toggled with Space (a click).
  const box = within(card('Privacy Notice')).getByRole('checkbox')
  assert.equal(box.disabled, false)
  box.focus()
  assert.equal(document.activeElement, box)
  await act(async () => fireEvent.click(box))
  assert.equal(box.checked, true)
})

test('Turkish labels', async () => {
  await show({ labels: labelsTr })
  assert.ok(screen.getByRole('heading', { name: 'Devam etmeden önce' }))
  assert.equal(within(card('Terms of Use')).getByRole('button', { name: /^Oku/ }).textContent, 'Oku')
  assert.ok(within(card('Terms of Use')).getByRole('checkbox', { name: 'Okudum, kabul ediyorum.' }))
  assert.equal(card('Terms of Use').querySelector('.oc-gate__hint').textContent, 'Kabul etmek için metni açıp okuyun.')
  assert.equal(card('Marketing emails').querySelector('.oc-gate__optional').textContent, 'İSTEĞE BAĞLI')
  assert.equal(card('Privacy Notice').querySelector('.oc-gate__meta').textContent, 'SÜRÜM 4 · V3 KABUL EDİLMİŞTİ')
  assert.equal(document.querySelector('.oc-gate__progress').textContent, '2 zorunlu metinden 0 tanesi kabul edildi')
  assert.equal(document.querySelector('.oc-gate__intro').textContent, 'Lütfen aşağıdaki metinleri okuyup kabul edin.')
  assert.ok(screen.getByRole('button', { name: 'Devam' }))
  assert.equal(document.querySelector('.oc-gate').getAttribute('lang'), 'tr')
})

test('theme: server Appearance on the root, code over server, colour scheme and unstyled', async () => {
  const client = fakeClient({
    check: async () => gateRes({ theme: { light: { accent: '#2563EB', text: '#111111', secondary_text: '#333333', secondaryText: '#999999' }, corner_radius: 12 } }),
  })
  await show({ client, theme: { light: { accent: '#F59E0B' } } })
  const root = document.querySelector('.oc-gate')
  assert.ok(root.classList.contains('oc-themed'))
  assert.equal(root.style.getPropertyValue('--oc-l-accent'), '#F59E0B')
  assert.equal(root.style.getPropertyValue('--oc-l-text'), '#111111')
  assert.equal(root.style.getPropertyValue('--oc-l-secondary'), '#333333', 'snake_case from the server; camelCase ignored')
  assert.equal(root.style.getPropertyValue('--oc-radius'), '12px')
  assert.equal(root.getAttribute('data-oc-scheme'), null, 'auto follows prefers-color-scheme')
  assert.ok(document.querySelector('style[data-precedence], style[href="openconsentry-ui"]'), 'the stylesheet is on the page')
  // The reader carries the same theme.
  await act(async () => fireEvent.click(within(card('Terms of Use')).getByRole('button', { name: /^Read/ })))
  assert.equal(dialog().style.getPropertyValue('--oc-l-accent'), '#F59E0B')
  cleanup()

  await show({ colorScheme: 'dark' })
  assert.equal(document.querySelector('.oc-gate').getAttribute('data-oc-scheme'), 'dark')
  cleanup()

  await show({ unstyled: true, className: 'mine' })
  const bare = document.querySelector('.oc-gate')
  assert.equal(bare.classList.contains('oc-themed'), false)
  assert.ok(bare.classList.contains('mine'))
  assert.equal(bare.getAttribute('style'), null)
})

test('debug warnings: one per failed contrast check and for a font the page lacks; never thrown', async () => {
  const warnings = []
  const orig = console.warn
  console.warn = (m) => warnings.push(m)
  const fonts = document.fonts
  Object.defineProperty(document, 'fonts', { value: { ready: Promise.resolve(), check: () => false }, configurable: true })
  try {
    await show({ theme: { light: { accent: '#F59E0B', accentForeground: '#FFFFFF' }, fontFamily: 'Nope Sans' }, colorScheme: 'light' })
    await act(() => new Promise((r) => setTimeout(r, 10)))
    cleanup()
    await show({ theme: { light: { accent: '#F59E0B', accentForeground: '#FFFFFF' }, fontFamily: 'Nope Sans' }, colorScheme: 'light' })
    await act(() => new Promise((r) => setTimeout(r, 10)))
    assert.deepEqual(warnings, [
      '[OpenConsentry] theme: accent_foreground on accent is 2.15:1, needs 4.5:1 (light)',
      '[OpenConsentry] theme: the font "Nope Sans" is not loaded on this page; the system font is used instead',
    ])
    assert.ok(screen.getByRole('heading', { name: 'Terms of Use' }), 'the gate still renders')
  } finally {
    console.warn = orig
    Object.defineProperty(document, 'fonts', { value: fonts, configurable: true })
  }
})

test('DocumentReader: loading, a failed load with Try again, then the document; Close only', async () => {
  const full = { ...terms, versions: [], theme: { light: { accent: '#2563EB' } } }
  let answer = () => Promise.reject(new TypeError('offline'))
  globalThis.fetch = (url) => answer(url)
  const client = createBrowserClient({ baseUrl: 'https://consent.example.com', token: 'oc_ct_t' })
  await act(async () => {
    render(h(DocumentReader, { client }))
  })
  let pending
  let release
  answer = () => new Promise((r) => (release = r))
  await act(async () => {
    pending = client.openDocument('terms').catch((e) => e)
  })
  assert.ok(dialog().open)
  assert.equal(dialog().getAttribute('aria-busy'), 'true')
  assert.equal(within(dialog()).getByRole('status').textContent, 'Loading…')
  // The client's own retry fails too (503 twice).
  answer = () => Promise.resolve(new Response('{}', { status: 503 }))
  await act(async () => release(new Response('{}', { status: 503 })))
  const err = await act(async () => pending)
  assert.equal(err.status, 503, 'openDocument still rejects')
  assert.match(within(dialog()).getByRole('alert').textContent, /We could not load this document\./)
  assert.equal(client.openedDocuments.length, 0)
  answer = () => Promise.resolve(new Response(JSON.stringify(full), { status: 200 }))
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Try again' })))
  await waitFor(() => assert.equal(within(dialog()).getByRole('heading').textContent, 'Terms of Use'))
  assert.deepEqual(client.openedDocuments, ['terms'])
  assert.equal(dialog().querySelector('.oc-reader__footer'), null, 'no Accept from a paywall link')
  assert.equal(dialog().querySelector('.oc-reader__progress'), null)
  assert.equal(dialog().style.getPropertyValue('--oc-l-accent'), '#2563EB', 'the document carries the Appearance')
  await act(async () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Close' })))
  assert.equal(dialog(), null)
})
