// DocumentReader: the dialog that client.openDocument shows a document in.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { act, createElement as h } from 'react'
import TestRenderer from 'react-test-renderer'
import { DocumentReader, createBrowserClient } from '../dist/index.js'

globalThis.IS_REACT_ACT_ENVIRONMENT = true

const doc = {
  document: 'terms', document_id: 'd1', name: 'Terms', kind: 'terms', category: 'contract', required: false, status: 'missing',
  version_id: 'v1', version: 1, effective_at: '2026-01-01T00:00:00Z', published_at: '2026-01-01T00:00:00Z',
  backdated: false, language: 'en', title: 'Terms of use', body_html: '<p>text</p>', sha256: 'sha', public_url: null,
  versions: [{ version: 1, effective_at: '2026-01-01T00:00:00Z', languages: ['en'] }],
}

const byClass = (r, c) => r.root.find((n) => typeof n.type === 'string' && typeof n.props.className === 'string' && n.props.className.split(' ').includes(c))
const tick = () => new Promise((r) => setTimeout(r, 10))

test('DocumentReader shows the opened document, marks it opened and resolves on close', async () => {
  const calls = []
  globalThis.fetch = async (url) => {
    calls.push(String(url))
    return new Response(JSON.stringify(doc), { status: 200 })
  }
  const client = createBrowserClient({ baseUrl: 'https://consent.example.com', token: 'oc_ct_t' })
  let r
  await act(async () => {
    r = TestRenderer.create(h(DocumentReader, { client, labels: { close: 'Kapat' } }))
  })
  assert.equal(r.toJSON(), null, 'renders nothing until a document is opened')

  let closed = false
  let opening
  await act(async () => {
    opening = client.openDocument('terms', { version: 1, language: 'en' }).then(() => (closed = true))
    await tick()
  })
  assert.deepEqual(calls, ['https://consent.example.com/v1/client/documents/terms?version=1&language=en'])
  const dialog = r.root.findByType('dialog')
  assert.equal(dialog.props.lang, 'en')
  assert.equal(byClass(r, 'oc-reader__title').props.children, 'Terms of use')
  assert.equal(dialog.findAll((n) => n.props.dangerouslySetInnerHTML?.__html === '<p>text</p>').length, 1)
  assert.equal(r.root.findAll((n) => n.type === 'input').length, 0, 'read-only: nothing to accept')
  assert.deepEqual(client.openedDocuments, ['terms'])
  assert.equal(closed, false)

  const close = byClass(r, 'oc-reader__close')
  assert.equal(close.findByType('span').props.children, 'Kapat')
  assert.equal(r.root.findAll((n) => n.props.className === 'oc-reader__footer').length, 0, 'no Accept footer from a paywall link')
  assert.equal(r.root.findAll((n) => n.props.className === 'oc-reader__progress').length, 0, 'no progress bar')
  await act(async () => close.props.onClick())
  await opening
  assert.equal(closed, true)
  assert.equal(r.toJSON(), null)

  // Escape (the dialog's cancel event) closes it too.
  await act(async () => {
    opening = client.openDocument('terms')
    await tick()
  })
  await act(async () => r.root.findByType('dialog').props.onCancel({ preventDefault() {} }))
  await opening
  assert.equal(r.toJSON(), null)

  // A second document replaces the first, which settles.
  let first = false
  await act(async () => {
    opening = client.openDocument('terms').then(() => (first = true))
    await tick()
  })
  globalThis.fetch = async () => new Response(JSON.stringify({ ...doc, document: 'privacy', version_id: 'v2', title: 'Privacy' }), { status: 200 })
  let second
  await act(async () => {
    second = client.openDocument('privacy')
    await tick()
  })
  await opening
  assert.equal(first, true)
  assert.equal(byClass(r, 'oc-reader__title').props.children, 'Privacy')
  assert.deepEqual(client.openedDocuments, ['terms', 'privacy'])

  // Unmounted, the reader settles what it showed, and openDocument says it is gone.
  await act(async () => r.unmount())
  await second
  await assert.rejects(client.openDocument('terms'), /DocumentReader/)
})
