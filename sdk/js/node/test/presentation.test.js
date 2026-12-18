// The presentation on record, and the 422 consent_requires_explicit error,
// against a local stub server.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { ConsentRequiresExplicitError, DocumentCategory, OpenConsentry, OpenConsentryError } from '../dist/index.js'

function stub(handler) {
  return new Promise((resolve) => {
    const srv = createServer((req, res) => {
      let body = ''
      req.on('data', (c) => (body += c))
      req.on('end', () => handler(req, body ? JSON.parse(body) : undefined, res))
    })
    srv.listen(0, '127.0.0.1', () => resolve({ srv, url: `http://127.0.0.1:${srv.address().port}` }))
  })
}

const decision = { document: 'terms', version_id: 'v1', sha256: 'sha', action: 'accept' }

test('record sends a presentation only when given, with opened_documents always present', async () => {
  const bodies = []
  const { srv, url } = await stub((req, body, res) => {
    bodies.push(body)
    res.writeHead(201, { 'Content-Type': 'application/json' }).end('{"events":[],"replayed":false}')
  })
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x' })
    await oc.record({ customer: 'u1', decisions: [decision] })
    assert.equal('presentation' in bodies[0], false)
    await oc.record({ customer: 'u1', decisions: [decision], presentation: { method: 'clickwrap', action_label: 'Buy', surface: 'paywall' } })
    assert.deepEqual(bodies[1].presentation, { method: 'clickwrap', action_label: 'Buy', surface: 'paywall', opened_documents: [] })
    await oc.record({ customer: 'u1', decisions: [decision], presentation: { method: 'explicit', opened_documents: ['terms'] } })
    assert.deepEqual(bodies[2].presentation, { method: 'explicit', opened_documents: ['terms'] })
    await oc.record({
      customer: 'u1',
      decisions: [decision],
      presentation: { method: 'explicit', opened_documents: ['terms'], scrolled_documents: ['terms'], scroll_required: true },
    })
    assert.deepEqual(bodies[3].presentation, {
      method: 'explicit',
      opened_documents: ['terms'],
      scrolled_documents: ['terms'],
      scroll_required: true,
    })
    // An empty list and false are evidence too, and are sent as they are.
    await oc.record({
      customer: 'u1',
      decisions: [decision],
      presentation: { method: 'explicit', opened_documents: ['terms'], scrolled_documents: [], scroll_required: false },
    })
    assert.deepEqual(bodies[4].presentation, { method: 'explicit', opened_documents: ['terms'], scrolled_documents: [], scroll_required: false })
  } finally {
    srv.close()
  }
})

test('a 422 consent_requires_explicit is a ConsentRequiresExplicitError and is not retried', async () => {
  let calls = 0
  const { srv, url } = await stub((req, body, res) => {
    calls++
    res
      .writeHead(422, { 'Content-Type': 'application/json' })
      .end(JSON.stringify({ error: { code: 'consent_requires_explicit', message: 'marketing needs explicit consent', details: { documents: ['marketing'] } } }))
  })
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x' })
    await assert.rejects(
      oc.record({ customer: 'u1', decisions: [decision], presentation: { method: 'clickwrap', action_label: 'Buy' } }),
      (e) => {
        assert.ok(e instanceof ConsentRequiresExplicitError)
        assert.ok(e instanceof OpenConsentryError)
        assert.equal(e.status, 422)
        assert.equal(e.code, 'consent_requires_explicit')
        assert.deepEqual(e.documents, ['marketing'])
        assert.deepEqual(e.details, { documents: ['marketing'] })
        return true
      },
    )
    assert.equal(calls, 1)
  } finally {
    srv.close()
  }
})

test('document categories', () => {
  assert.deepEqual(DocumentCategory, { consent: 'consent', contract: 'contract', notice: 'notice' })
})
