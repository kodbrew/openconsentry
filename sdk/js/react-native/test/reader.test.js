// DocumentReader: openDocument shows the gate's reader, read-only. Runs with
// test/setup.js, which stubs the native modules.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { act, createElement as h } from 'react'
import TestRenderer from 'react-test-renderer'
import { DocumentReader, createClient } from '../dist/index.js'

globalThis.IS_REACT_ACT_ENVIRONMENT = true

const doc = {
  document: 'terms', document_id: 'd1', name: 'Terms', kind: 'terms', category: 'contract', required: false, status: 'missing',
  version_id: 'v1', version: 2, effective_at: '2026-01-01T00:00:00Z', published_at: '2026-01-01T00:00:00Z',
  backdated: false, language: 'tr', title: 'Kullanım Koşulları', body_html: '<p>metin</p>', sha256: 'sha', public_url: null,
  versions: [{ version: 2, effective_at: '2026-01-01T00:00:00Z', languages: ['tr'] }],
}

const tick = () => new Promise((r) => setTimeout(r, 10))
const buttons = (r) => r.root.findAll((n) => n.type === 'Pressable' && n.props.accessibilityRole === 'button')

test('openDocument shows the reader without an accept button and marks the document once shown', async () => {
  const calls = []
  globalThis.fetch = async (url) => {
    calls.push(String(url))
    return new Response(JSON.stringify(doc), { status: 200 })
  }
  const client = createClient({ baseUrl: 'https://consent.example.com', token: 'oc_ct_t' })
  let r
  await act(async () => {
    r = TestRenderer.create(h(DocumentReader, { client, labels: { close: 'Kapat' } }))
  })
  const modal = () => r.root.findByType('Modal')
  assert.equal(modal().props.visible, false)

  let closed = false
  let opening
  await act(async () => {
    opening = client.openDocument('terms', { version: 2, language: 'tr' }).then(() => (closed = true))
    await tick()
  })
  assert.deepEqual(calls, ['https://consent.example.com/v1/client/documents/terms?version=2&language=tr'])
  assert.equal(modal().props.visible, true)
  assert.match(r.root.findByType('WebView').props.source.html, /<p>metin<\/p>/)
  assert.equal(buttons(r).length, 1, 'only Close: nothing to accept')
  assert.deepEqual(client.openedDocuments, [], 'not opened until the modal is on screen')
  await act(async () => modal().props.onShow())
  assert.deepEqual(client.openedDocuments, ['terms'])

  // Scrolling to the end does nothing in a read-only reader.
  await act(async () => r.root.findByType('WebView').props.onMessage({ nativeEvent: { data: 'end' } }))
  assert.equal(buttons(r).length, 1)

  await act(async () => buttons(r)[0].props.onPress())
  await opening
  assert.equal(closed, true)
  assert.equal(modal().props.visible, false)

  await act(async () => r.unmount())
  await assert.rejects(client.openDocument('terms'), /DocumentReader/)
})
