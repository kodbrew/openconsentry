// Offline tests of the retry and timeout behavior, against a local stub server.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { OpenConsentry, OpenConsentryError, isAllowed } from '../dist/index.js'

function stub(handler) {
  return new Promise((resolve) => {
    const srv = createServer(handler)
    srv.listen(0, '127.0.0.1', () => resolve({ srv, url: `http://127.0.0.1:${srv.address().port}` }))
  })
}

const allow = JSON.stringify({ decision: 'allow', pending: [], optional_pending: [], documents: [] })

test('retries once after 503 and reuses the idempotency key', async () => {
  let calls = 0
  const keys = []
  const { srv, url } = await stub((req, res) => {
    let body = ''
    req.on('data', (c) => (body += c))
    req.on('end', () => {
      calls++
      if (body) keys.push(JSON.parse(body).idempotency_key)
      if (calls % 2 === 1) {
        res.writeHead(503).end('<html>busy</html>')
        return
      }
      res.writeHead(200, { 'Content-Type': 'application/json' }).end(req.url.endsWith('/check') ? allow : '{"events":[],"replayed":false}')
    })
  })
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x' })
    assert.equal(isAllowed(await oc.checkGate('signup', { customer: 'u1' })), true)
    assert.equal(calls, 2)
    await oc.record({ customer: 'u1', decisions: [] })
    assert.equal(keys.length, 4)
    assert.ok(keys[2] && keys[2] === keys[3])
  } finally {
    srv.close()
  }
})

test('two timeouts fail closed without a third attempt', async () => {
  let calls = 0
  const { srv, url } = await stub(() => {
    calls++ // never answers
  })
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x', timeoutMs: 100 })
    const res = await oc.checkGate('signup', { customer: 'u1' }).catch(() => null)
    assert.equal(isAllowed(res), false)
    assert.equal(calls, 2)
  } finally {
    srv.closeAllConnections()
    srv.close()
  }
})

test('client errors are not retried', async () => {
  let calls = 0
  const { srv, url } = await stub((req, res) => {
    calls++
    res.writeHead(401, { 'Content-Type': 'application/json' }).end('{"error":{"code":"unauthorized","message":"bad key"}}')
  })
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x' })
    await assert.rejects(oc.checkGate('signup', { customer: 'u1' }), (e) => e instanceof OpenConsentryError && e.status === 401)
    assert.equal(calls, 1)
  } finally {
    srv.close()
  }
})
