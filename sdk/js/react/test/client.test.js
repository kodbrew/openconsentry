// The browser client: documents, the opened set, clickwrap and retries, with
// fetch replaced by a stub.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { ConsentError, ConsentRequiresExplicitError, accepting, attachDocumentReader, clickwrapDocuments, createBrowserClient, declining, explicitDocuments, isAllowed } from '../dist/index.js'

const doc = (key, category, extra = {}) => ({
  document: key, document_id: `id-${key}`, name: key, kind: key, ...(category ? { category } : {}), required: true, status: 'missing',
  version_id: `v-${key}`, version: 3, effective_at: '2026-01-01T00:00:00Z', published_at: '2026-01-01T00:00:00Z',
  backdated: false, language: 'tr', title: key, sha256: `sha-${key}`, public_url: null, ...extra,
})
const gate = (pending, extra = {}) => ({
  decision: 'consent_required', gate: 'checkout', customer: 'u1', mode: 'test', language: 'tr',
  pending, optional_pending: [], documents: pending, checked_at: '2026-01-02T00:00:00Z', ...extra,
})

/** Replaces fetch; `answer(call)` returns [status, body] or throws. Returns the calls. */
function stubFetch(answer = () => [200, {}]) {
  const calls = []
  globalThis.fetch = async (url, init) => {
    const call = { url: String(url), method: init.method, headers: init.headers, body: init.body ? JSON.parse(init.body) : undefined }
    calls.push(call)
    const [status, body] = await answer(call)
    return new Response(body === undefined ? '' : JSON.stringify(body), { status })
  }
  return calls
}

const client = (o = {}) => createBrowserClient({ baseUrl: 'https://consent.example.com/', token: 'oc_ct_x', ...o })

test('record sends no presentation key without one', async () => {
  const calls = stubFetch(() => [201, { events: [], replayed: false }])
  await client().record({ decisions: [] })
  assert.equal('presentation' in calls[0].body, false)
  assert.ok(calls[0].body.idempotency_key)
})

test('record sends a presentation with opened_documents, [] when none', async () => {
  const calls = stubFetch(() => [201, { events: [], replayed: false }])
  await client().record({ decisions: [], presentation: { method: 'explicit', surface: 'signup' } })
  assert.deepEqual(calls[0].body.presentation, { method: 'explicit', surface: 'signup', opened_documents: [] })
})

test('getDocument asks for the version and language; documentUrl is public_url or null', async () => {
  let url = null
  const calls = stubFetch(() => [200, { ...doc('terms', 'contract'), public_url: url, versions: [{ version: 3, effective_at: 'x', languages: ['tr'] }] }])
  const c = client()
  const d = await c.getDocument('terms & co', { version: 2, language: 'en' })
  assert.equal(calls[0].url, 'https://consent.example.com/v1/client/documents/terms%20%26%20co?version=2&language=en')
  assert.equal(calls[0].method, 'GET')
  assert.equal(d.versions[0].version, 3)
  await c.getDocument('terms')
  assert.equal(calls[1].url, 'https://consent.example.com/v1/client/documents/terms')
  assert.equal(await c.documentUrl('terms'), null)
  url = 'https://consent.example.com/doc/shop/terms'
  assert.equal(await c.documentUrl('terms'), url)
})

test('getDocument passes on a 404', async () => {
  stubFetch(() => [404, { error: { code: 'not_found', message: 'document not found' } }])
  await assert.rejects(client().getDocument('terms', { version: 9 }), (e) => e instanceof ConsentError && e.status === 404 && e.code === 'not_found')
})

test('clickwrapDocuments and explicitDocuments split the pending documents; no category counts as consent', () => {
  const res = gate([doc('terms', 'contract'), doc('privacy', 'notice'), doc('marketing', 'consent'), doc('old')], {
    optional_pending: [doc('news', 'contract', { required: false })],
  })
  assert.deepEqual(clickwrapDocuments(res).map((d) => d.document), ['terms', 'privacy'])
  assert.deepEqual(explicitDocuments(res).map((d) => d.document), ['marketing', 'old'])
  assert.deepEqual(clickwrapDocuments(null), [])
})

test('recordClickwrap throws before sending when a consent document is pending', async () => {
  const calls = stubFetch()
  const c = client()
  for (const res of [gate([doc('terms', 'contract'), doc('marketing', 'consent')]), gate([doc('terms', 'contract'), doc('legacy')])]) {
    await assert.rejects(c.recordClickwrap(res, { actionLabel: 'Buy', surface: 'paywall' }), (e) => {
      assert.ok(e instanceof ConsentRequiresExplicitError)
      assert.ok(e instanceof ConsentError)
      assert.equal(e.code, 'consent_requires_explicit')
      assert.equal(e.documents.length, 1)
      return true
    })
  }
  assert.equal(calls.length, 0)
})

test('recordClickwrap with nothing to accept sends nothing', async () => {
  const calls = stubFetch()
  const receipt = await client().recordClickwrap(gate([], { decision: 'allow' }), { actionLabel: 'Buy', surface: 'paywall' })
  assert.deepEqual(receipt, { events: [], replayed: false })
  assert.equal(calls.length, 0)
})

test('recordClickwrap accepts the contracts and notices and sends the opened ones', async () => {
  const calls = stubFetch(() => [201, { events: [], replayed: false }])
  const c = client()
  c.markDocumentOpened('privacy')
  c.markDocumentOpened('elsewhere') // not in this request: never sent
  c.markDocumentOpened('privacy')
  assert.deepEqual(c.openedDocuments, ['privacy', 'elsewhere'])
  await c.recordClickwrap(gate([doc('terms', 'contract'), doc('privacy', 'notice')]), {
    actionLabel: 'Satın al',
    surface: 'paywall',
    idempotencyKey: 'order-1',
    metadata: { plan: 'yearly' },
  })
  assert.equal(calls.length, 1)
  assert.equal(calls[0].url, 'https://consent.example.com/v1/client/consents')
  assert.deepEqual(calls[0].body, {
    gate: 'checkout',
    language: 'tr',
    decisions: [
      { document: 'terms', version_id: 'v-terms', sha256: 'sha-terms', action: 'accept' },
      { document: 'privacy', version_id: 'v-privacy', sha256: 'sha-privacy', action: 'accept' },
    ],
    idempotency_key: 'order-1',
    metadata: { plan: 'yearly' },
    presentation: { method: 'clickwrap', action_label: 'Satın al', surface: 'paywall', opened_documents: ['privacy'] },
  })

  c.resetOpenedDocuments()
  assert.deepEqual(c.openedDocuments, [])
  await c.recordClickwrap(gate([doc('terms', 'contract')]), { actionLabel: 'Buy', surface: 'paywall', language: 'en' })
  assert.deepEqual(calls[1].body.presentation.opened_documents, [])
  assert.equal(calls[1].body.language, 'en')
})

test('a 422 consent_requires_explicit becomes ConsentRequiresExplicitError', async () => {
  const calls = stubFetch(() => [
    422,
    { error: { code: 'consent_requires_explicit', message: 'marketing cannot be accepted with clickwrap', details: { documents: ['marketing'] } } },
  ])
  // The gate says contract; the server knows better (the category changed).
  await assert.rejects(client().recordClickwrap(gate([doc('terms', 'contract')]), { actionLabel: 'Buy', surface: 'paywall' }), (e) => {
    assert.ok(e instanceof ConsentRequiresExplicitError)
    assert.deepEqual(e.documents, ['marketing'])
    assert.equal(e.status, 422)
    assert.equal(e.message, 'marketing cannot be accepted with clickwrap')
    return true
  })
  assert.equal(calls.length, 1, 'a 4xx is not retried')
})

test('openDocument needs a reader, and fetches nothing without one', async () => {
  const calls = stubFetch()
  await assert.rejects(client().openDocument('terms'), /DocumentReader/)
  assert.equal(calls.length, 0)
})

test('openDocument shows the document in the attached reader and marks it opened once shown', async () => {
  const calls = stubFetch(() => [200, { ...doc('terms', 'contract'), versions: [] }])
  const c = client()
  const seen = []
  let close
  const detach = attachDocumentReader(c, (d, shown) => {
    seen.push(d.document)
    assert.deepEqual(c.openedDocuments, [], 'not opened before it is shown')
    shown()
    return new Promise((r) => (close = r))
  })
  let done = false
  const p = c.openDocument('terms', { version: 3, language: 'tr' }).then(() => (done = true))
  await new Promise((r) => setTimeout(r, 10))
  assert.equal(calls[0].url, 'https://consent.example.com/v1/client/documents/terms?version=3&language=tr')
  assert.deepEqual(seen, ['terms'])
  assert.deepEqual(c.openedDocuments, ['terms'])
  assert.equal(done, false, 'resolves only when the reader closes')
  close()
  await p
  detach()
  await assert.rejects(c.openDocument('terms'), /DocumentReader/)
})

test('openDocument does not mark a document whose fetch failed', async () => {
  stubFetch(() => [404, { error: { code: 'not_found', message: 'nope' } }])
  const c = client()
  const detach = attachDocumentReader(c, async () => assert.fail('no reader for a failed fetch'))
  await assert.rejects(c.openDocument('terms'), (e) => e.status === 404)
  assert.deepEqual(c.openedDocuments, [])
  detach()
})

test('the token function is retried once on a network error, never on its own errors', async () => {
  stubFetch(() => [200, gate([])])
  let calls = 0
  const failing = client({
    token: async () => {
      calls++
      throw new Error('signed out')
    },
  })
  await assert.rejects(failing.checkGate('checkout'), /signed out/)
  assert.equal(calls, 1)

  calls = 0
  const flaky = client({
    token: async () => {
      if (++calls === 1) throw new TypeError('fetch failed')
      return 'oc_ct_y'
    },
  })
  const res = await flaky.checkGate('checkout')
  assert.equal(res.gate, 'checkout')
  assert.equal(calls, 2)
})

test('a dropped connection and a 503 are retried once; a 400 is not', async () => {
  let n = 0
  stubFetch(() => {
    n++
    if (n === 1) throw new TypeError('fetch failed')
    return [200, gate([])]
  })
  await client().checkGate('checkout')
  assert.equal(n, 2)

  n = 0
  stubFetch(() => (++n, [503, {}]))
  await assert.rejects(client().checkGate('checkout'), (e) => e.status === 503)
  assert.equal(n, 2)

  n = 0
  stubFetch(() => (++n, [400, { error: { code: 'invalid_request', message: 'bad version', details: { field: 'version' } } }]))
  await assert.rejects(client().getDocument('terms'), (e) => e.status === 400 && e.details.field === 'version')
  assert.equal(n, 1)
})

test('an expired token is replaced once and the call retried; concurrent 401s share one refresh', async () => {
  const calls = stubFetch((call) => (call.headers.Authorization === 'Bearer oc_ct_new' ? [200, gate([])] : [401, { error: { code: 'unauthorized', message: 'expired' } }]))
  const tokens = ['oc_ct_old', 'oc_ct_new']
  let n = 0
  const c = client({ token: async () => tokens[Math.min(n++, 1)] })
  const [a, b] = await Promise.all([c.checkGate('checkout'), c.checkGate('checkout')])
  assert.equal(a.gate, 'checkout')
  assert.equal(b.gate, 'checkout')
  assert.equal(n, 2, 'one call for the first token, one for the refresh')
  assert.equal(calls.length, 4)

  // A token that stays refused: one refresh, then the 401.
  n = 0
  stubFetch(() => [401, { error: { code: 'unauthorized', message: 'expired' } }])
  const d = client({ token: async () => (n++, 'oc_ct_x') })
  await assert.rejects(d.checkGate('checkout'), (e) => e instanceof ConsentError && e.status === 401)
  assert.equal(n, 2)
})

test('calls that need a token at the same time share one call of the token function', async () => {
  stubFetch(() => [200, gate([])])
  let n = 0
  let release
  const c = client({ token: () => (n++, new Promise((r) => (release = () => r('oc_ct_a')))) })
  const all = Promise.all([c.checkGate('checkout'), c.status(), c.getDocument('terms')])
  await new Promise((r) => setTimeout(r, 0))
  release()
  await all
  assert.equal(n, 1)
})

test('the token function has its own timeout', async () => {
  const calls = stubFetch(() => [200, gate([])])
  let n = 0
  const c = client({ timeoutMs: 30, token: () => (n++, new Promise(() => {})) })
  await assert.rejects(c.checkGate('checkout'), (e) => e instanceof ConsentError && e.status === 0 && e.code === 'timeout')
  assert.equal(n, 2, 'a timeout is retried once')
  assert.equal(calls.length, 0)
})

test('only client tokens are sent: a secret key is refused, from the options or the token function', async () => {
  const calls = stubFetch(() => [200, gate([])])
  for (const t of ['oc_live_x', 'oc_test_x', 'oc_mgmt_x', '']) {
    assert.throws(() => client({ token: t }), (e) => e instanceof ConsentError && e.code === 'invalid_token')
  }
  for (const t of ['oc_live_x', undefined]) {
    await assert.rejects(client({ token: async () => t }).checkGate('checkout'), (e) => e.code === 'invalid_token')
  }
  assert.equal(calls.length, 0)
})

test('no answer is a ConsentError with status 0: network, timeout; a broken 2xx body and a redirect are not retried', async () => {
  let n = 0
  stubFetch(() => {
    n++
    throw new TypeError('fetch failed')
  })
  await assert.rejects(client().checkGate('checkout'), (e) => e instanceof ConsentError && e.status === 0 && e.code === 'network' && e.cause instanceof TypeError)
  assert.equal(n, 2)

  n = 0
  globalThis.fetch = (_url, init) =>
    new Promise((_, reject) => {
      n++
      init.signal.addEventListener('abort', () => reject(init.signal.reason))
    })
  await assert.rejects(client({ timeoutMs: 20 }).checkGate('checkout'), (e) => e instanceof ConsentError && e.status === 0 && e.code === 'timeout')
  assert.equal(n, 2)

  n = 0
  globalThis.fetch = async () => (n++, new Response('<html>proxy</html>', { status: 200 }))
  await assert.rejects(client().checkGate('checkout'), (e) => e instanceof ConsentError && e.status === 0 && e.code === 'bad_response')
  assert.equal(n, 1)

  n = 0
  let redirect
  globalThis.fetch = async (_url, init) => ((redirect = init.redirect), n++, new Response(null, { status: 302, headers: { Location: 'https://elsewhere.example/' } }))
  await assert.rejects(client().checkGate('checkout'), (e) => e instanceof ConsentError && e.code === 'redirect')
  assert.equal(n, 1)
  assert.equal(redirect, 'manual')
})

test('isAllowed narrows to an allowed result; accepting and declining build decisions', () => {
  const allowed = { ...gate([]), decision: 'allow' }
  assert.equal(isAllowed(allowed), true)
  assert.equal(isAllowed(gate([doc('terms', 'contract')])), false)
  assert.equal(isAllowed(null), false)
  const d = doc('terms', 'contract')
  assert.deepEqual(accepting(d), { document: 'terms', version_id: 'v-terms', sha256: 'sha-terms', action: 'accept' })
  assert.equal(declining(d).action, 'decline')
})
