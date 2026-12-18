// Offline tests of the transport: redirects, the error model, the base URL,
// the browser guard, the injected fetch and the User-Agent.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { readFileSync } from 'node:fs'
import { OpenConsentry, OpenConsentryError, VERSION } from '../dist/index.js'

function stub(handler) {
  return new Promise((resolve) => {
    const srv = createServer(handler)
    srv.listen(0, '127.0.0.1', () => resolve({ srv, url: `http://127.0.0.1:${srv.address().port}` }))
  })
}

test('a redirect is never followed and not retried: the key stays with the server it was given to', async () => {
  let elsewhere = 0
  const other = await stub((req, res) => (elsewhere++, res.end('{"decision":"allow"}')))
  let calls = 0
  const { srv, url } = await stub((req, res) => (calls++, res.writeHead(307, { Location: other.url + req.url }).end()))
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x' })
    await assert.rejects(oc.checkGate('signup', { customer: 'u1' }), (e) => e instanceof OpenConsentryError && e.status === 307 && e.code === 'redirect')
    assert.equal(calls, 1)
    assert.equal(elsewhere, 0)
  } finally {
    srv.close()
    other.srv.close()
  }
})

test('no answer is status 0 with a code: network is retried once; a 2xx body that is not JSON is bad_response, not retried', async () => {
  let calls = 0
  const { srv, url } = await stub((req) => (calls++, req.socket.destroy()))
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x' })
    await assert.rejects(oc.checkGate('signup', { customer: 'u1' }), (e) => e instanceof OpenConsentryError && e.status === 0 && e.code === 'network' && e.cause instanceof TypeError)
    assert.equal(calls, 2)
  } finally {
    srv.close()
  }

  calls = 0
  const html = await stub((req, res) => (calls++, res.writeHead(200, { 'Content-Type': 'text/html' }).end('<html>proxy</html>')))
  try {
    const oc = new OpenConsentry({ baseUrl: html.url, apiKey: 'oc_test_x' })
    await assert.rejects(oc.checkGate('signup', { customer: 'u1' }), (e) => e instanceof OpenConsentryError && e.status === 0 && e.code === 'bad_response')
    assert.equal(calls, 1)
  } finally {
    html.srv.close()
  }
})

test('a timeout is status 0, code timeout', async () => {
  const { srv, url } = await stub(() => {})
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x', timeoutMs: 50 })
    await assert.rejects(oc.checkGate('signup', { customer: 'u1' }), (e) => e instanceof OpenConsentryError && e.status === 0 && e.code === 'timeout')
  } finally {
    srv.closeAllConnections()
    srv.close()
  }
})

test('eraseCustomer: a 404 on the retry after a lost answer means the first attempt erased the customer', async () => {
  let calls = 0
  const { srv, url } = await stub((req, res) => {
    calls++
    if (req.url === '/v1/customers/u1' && calls === 1) return req.socket.destroy()
    if (req.url === '/v1/customers/u3' && calls === 4) return res.writeHead(503).end()
    res.writeHead(404, { 'Content-Type': 'application/json' }).end('{"error":{"code":"not_found","message":"customer not found"}}')
  })
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x' })
    await oc.eraseCustomer('u1')
    assert.equal(calls, 2)
    await assert.rejects(oc.eraseCustomer('u2'), (e) => e.status === 404 && e.code === 'not_found')
    // The server answered 503, so the retry's 404 is a real one.
    await assert.rejects(oc.eraseCustomer('u3'), (e) => e.status === 404 && e.code === 'not_found')
    assert.equal(calls, 5)
  } finally {
    srv.close()
  }
})

test('the base URL must be an http(s) URL', () => {
  for (const baseUrl of ['consent.example.com', 'ftp://consent.example.com', '']) {
    assert.throws(() => new OpenConsentry({ baseUrl, apiKey: 'oc_test_x' }), /baseUrl/)
  }
})

test('refuses to run in a browser, where the secret key would be public', () => {
  globalThis.window = {}
  globalThis.document = {}
  try {
    assert.throws(() => new OpenConsentry({ baseUrl: 'https://consent.example.com', apiKey: 'oc_live_x' }), /server only/)
  } finally {
    delete globalThis.window
    delete globalThis.document
  }
})

test('an injected fetch is called as a plain function, with the User-Agent', async () => {
  const seen = []
  function strictFetch(input, init) {
    if (this !== undefined && this !== globalThis) throw new TypeError('Illegal invocation')
    seen.push(init.headers['User-Agent'])
    return Promise.resolve(new Response('{"documents":[]}', { status: 200 }))
  }
  const oc = new OpenConsentry({ baseUrl: 'https://consent.example.com', apiKey: 'oc_test_x', fetch: strictFetch })
  assert.deepEqual(await oc.documents(), [])
  const pkg = JSON.parse(readFileSync(new URL('../package.json', import.meta.url), 'utf8'))
  assert.equal(VERSION, pkg.version, 'VERSION follows package.json')
  assert.deepEqual(seen, [`openconsentry-node/${pkg.version}`])
})
