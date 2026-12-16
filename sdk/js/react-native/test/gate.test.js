// The React Native gate drops answers that arrive after its client or gate
// changed. Runs with test/setup.js, which stubs the native modules.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { act, createElement as h } from 'react'
import TestRenderer from 'react-test-renderer'
import { ConsentGate } from '../dist/index.js'

globalThis.IS_REACT_ACT_ENVIRONMENT = true

const doc = {
  document: 'terms', document_id: 'd1', name: 'Terms', kind: 'terms', required: true, status: 'missing',
  version_id: 'v1', version: 1, effective_at: '2026-01-01T00:00:00Z', published_at: '2026-01-01T00:00:00Z',
  backdated: false, language: 'en', title: 'Terms', body_html: '<p>text</p>', sha256: 'sha',
}
const result = (decision, extra = {}) => ({
  decision, gate: 'signup', customer: 'user-42', mode: 'test', language: 'en',
  pending: decision === 'allow' ? [] : [doc], optional_pending: [], documents: [doc], checked_at: '2026-01-02T00:00:00Z', ...extra,
})
const allowReceipt = (extra) => ({ events: [], replayed: false, gate: result('allow', extra) })

function deferred() {
  let resolve
  const promise = new Promise((r) => (resolve = r))
  return { promise, resolve }
}

/** A client whose answers come from the given functions. */
function fakeClient({ check = async () => result('consent_required'), record = async () => allowReceipt() } = {}) {
  return { checkGate: check, record, withdraw: async () => ({}), status: async () => ({}) }
}

const render = (props) => renderWith(props, h('Text', { id: 'secret' }, 'content'))

async function renderWith(props, child) {
  let r
  await act(async () => {
    r = TestRenderer.create(h(ConsentGate, props, child))
  })
  return r
}

const shown = (r) => r.root.findAll((n) => n.props.id === 'secret').length > 0

const pressables = (r, role) => r.root.findAll((n) => n.type === 'Pressable' && n.props.accessibilityRole === role)
const forms = (r) => pressables(r, 'checkbox')

/**
 * Accepts the document in the reader and presses Continue. The submit is not
 * returned by the button; the result settles once it has had time to run.
 */
async function tickAndSubmit(r) {
  const [read] = pressables(r, 'button')
  await act(async () => read.props.onPress())
  const webview = r.root.findByType('WebView')
  await act(async () => webview.props.onMessage({ nativeEvent: { data: 'end' } }))
  const accept = pressables(r, 'button').at(-1)
  await act(async () => accept.props.onPress())
  const submit = pressables(r, 'button').at(-1)
  await act(async () => submit.props.onPress())
  // Awaiting `submitting` waits a macrotask, so the submit's own awaits have run.
  return { submitting: { then: (onDone, onFail) => new Promise((resolve) => setTimeout(resolve, 0)).then(onDone, onFail) } }
}

test('a late receipt does not open a gate whose gate and client changed', async () => {
  const late = deferred()
  const allows = []
  const onAllow = (...a) => allows.push(a)
  const first = fakeClient({ record: () => late.promise })
  const r = await render({ client: first, gate: 'signup', onAllow })
  const { submitting } = await tickAndSubmit(r)

  const second = fakeClient({ check: async () => result('consent_required', { gate: 'checkout' }) })
  await act(async () => r.update(h(ConsentGate, { client: second, gate: 'checkout', onAllow }, h('Text', { id: 'secret' }, 'content'))))
  assert.ok(forms(r).length === 1, 'the new gate shows its form')

  await act(async () => {
    late.resolve(allowReceipt())
    await submitting
  })
  assert.equal(shown(r), false)
  assert.equal(allows.length, 0)
})

test('a late receipt does not open the gate for another client', async () => {
  const late = deferred()
  const allows = []
  const onAllow = (...a) => allows.push(a)
  const r = await render({ client: fakeClient({ record: () => late.promise }), gate: 'signup', onAllow })
  const { submitting } = await tickAndSubmit(r)

  const other = fakeClient({ check: async () => result('consent_required', { customer: 'user-7' }) })
  await act(async () => r.update(h(ConsentGate, { client: other, gate: 'signup', onAllow }, h('Text', { id: 'secret' }, 'content'))))
  await act(async () => {
    late.resolve(allowReceipt())
    await submitting
  })
  assert.equal(shown(r), false)
  assert.equal(allows.length, 0)
})

test('a late check answer does not open a gate whose client changed', async () => {
  const late = deferred()
  const allows = []
  const onAllow = (...a) => allows.push(a)
  const r = await render({ client: fakeClient({ check: () => late.promise }), gate: 'signup', onAllow })
  await act(async () => r.update(h(ConsentGate, { client: fakeClient(), gate: 'signup', onAllow }, h('Text', { id: 'secret' }, 'content'))))
  await act(async () => late.resolve(result('allow')))
  assert.equal(shown(r), false)
  assert.equal(allows.length, 0)
  assert.equal(forms(r).length, 1)
})

test('a receipt for another customer is not trusted', async () => {
  const allows = []
  let checks = 0
  const client = fakeClient({
    check: async () => (checks++, result('consent_required')),
    record: async () => allowReceipt({ customer: 'user-7' }),
  })
  const r = await render({ client, gate: 'signup', onAllow: (...a) => allows.push(a) })
  const { submitting } = await tickAndSubmit(r)
  await act(async () => submitting)
  assert.equal(shown(r), false)
  assert.equal(allows.length, 0)
  assert.equal(checks, 2, 'the gate asked again')
})

test('a matching receipt opens the gate', async () => {
  const allows = []
  const r = await render({ client: fakeClient(), gate: 'signup', onAllow: (...a) => allows.push(a) })
  const { submitting } = await tickAndSubmit(r)
  await act(async () => submitting)
  assert.equal(shown(r), true)
  assert.equal(allows.length, 1)
})

test('the child never renders for a new client, not even before its check starts', async () => {
  const renders = []
  const Child = ({ who }) => (renders.push(who), h('Text', { id: 'secret' }, who))
  const r = await renderWith({ client: fakeClient({ check: async () => result('allow') }), gate: 'signup' }, h(Child, { who: 'A' }))
  assert.deepEqual(renders, ['A'])

  renders.length = 0
  const late = deferred()
  const other = fakeClient({ check: () => late.promise })
  await act(async () => r.update(h(ConsentGate, { client: other, gate: 'signup' }, h(Child, { who: 'B' }))))
  assert.deepEqual(renders, [], 'the allow for the old client is not shown')
  await act(async () => late.resolve(result('consent_required')))
  assert.deepEqual(renders, [])
})

test('returning to a gate checks it again', async () => {
  const renders = []
  const Child = ({ who }) => (renders.push(who), h('Text', { id: 'secret' }, who))
  const asked = []
  let second
  const client = fakeClient({
    check: (gate) => {
      asked.push(gate)
      if (gate === 'signup' && asked.length > 1) return (second = deferred()).promise
      return Promise.resolve(gate === 'signup' ? result('allow') : result('consent_required', { gate }))
    },
  })
  const r = await renderWith({ client, gate: 'signup' }, h(Child, { who: 'signup' }))
  await act(async () => r.update(h(ConsentGate, { client, gate: 'checkout' }, h(Child, { who: 'checkout' }))))
  renders.length = 0
  await act(async () => r.update(h(ConsentGate, { client, gate: 'signup' }, h(Child, { who: 'signup' }))))
  assert.deepEqual(asked, ['signup', 'checkout', 'signup'])
  assert.deepEqual(renders, [], 'no cached allow while the new check runs')
  await act(async () => second.resolve(result('allow')))
  assert.deepEqual(renders, ['signup'])
})
