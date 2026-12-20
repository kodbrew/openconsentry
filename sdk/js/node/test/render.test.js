// Server renders of documents with placeholders, and recording with a
// render, against a local stub server.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { OpenConsentry, OpenConsentryError, PlaceholderError, acceptingRender, decliningRender } from '../dist/index.js'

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

function fail(res, status, code, details, headers = {}) {
  res.writeHead(status, { 'Content-Type': 'application/json', ...headers }).end(JSON.stringify({ error: { code, message: `${code} message`, details } }))
}

const rendered = {
  render_id: 'r1',
  html: '<p>Fiyat 1.490,00 TL</p>',
  rendered_sha256: '9a1e',
  document: 'sales',
  version_id: 'v3',
  version: 3,
  language: 'tr',
  expires_at: '2026-12-22T10:00:00Z',
}

test('render posts the values and options, and returns the render as the server sent it', async () => {
  const seen = []
  const { srv, url } = await stub((req, body, res) => {
    seen.push({ method: req.method, url: req.url, key: req.headers['idempotency-key'], body })
    res.writeHead(201, { 'Content-Type': 'application/json' }).end(JSON.stringify(rendered))
  })
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x' })
    const values = { price: { minor: 149000, currency: 'TRY' }, period: 'month_3', seats: 3, starts_on: '2026-12-10', buyer_name: 'Ada' }
    const r = await oc.render('sales', { values, language: 'tr', customer: 'u1', idempotencyKey: 'w1:sales' })
    assert.deepEqual(r, rendered)
    assert.equal(seen[0].method, 'POST')
    assert.equal(seen[0].url, '/v1/documents/sales/render')
    assert.equal(seen[0].key, 'w1:sales')
    assert.deepEqual(seen[0].body, { values, language: 'tr', customer: 'u1' })

    // Only what is given is sent; a version is sent as given.
    await oc.render('sales', { values: {}, version: 2 })
    assert.deepEqual(seen[1].body, { values: {}, version: 2 })
    assert.ok(seen[1].key, 'a key is generated when omitted')
    await oc.render('sales', { values: {} })
    assert.notEqual(seen[2].key, seen[1].key)
  } finally {
    srv.close()
  }
})

test('render: a retry after a 503 sends the same Idempotency-Key', async () => {
  const keys = []
  const { srv, url } = await stub((req, body, res) => {
    keys.push(req.headers['idempotency-key'])
    if (keys.length === 1) return res.writeHead(503).end()
    res.writeHead(201, { 'Content-Type': 'application/json' }).end(JSON.stringify(rendered))
  })
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x' })
    await oc.render('sales', { values: { period: 'month_3' } })
    assert.equal(keys.length, 2)
    assert.ok(keys[0] && keys[0] === keys[1])
  } finally {
    srv.close()
  }
})

test('placeholder errors are PlaceholderError with the details, and are not retried', async () => {
  let calls = 0
  const details = {
    missing: ['price'],
    unknown: ['colour'],
    invalid: [{ name: 'starts_on', reason: 'not_date' }],
    name: 'price',
  }
  const { srv, url } = await stub((req, body, res) => {
    calls++
    fail(res, 400, body.values.code, details)
  })
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x' })
    for (const code of ['placeholder_missing', 'placeholder_unknown', 'placeholder_invalid']) {
      await assert.rejects(oc.render('sales', { values: { code } }), (e) => {
        assert.ok(e instanceof PlaceholderError)
        assert.ok(e instanceof OpenConsentryError)
        assert.equal(e.status, 400)
        assert.equal(e.code, code)
        assert.equal(e.message, `${code} message`)
        assert.deepEqual(e.missing, ['price'])
        assert.deepEqual(e.unknown, ['colour'])
        assert.deepEqual(e.invalid, [{ name: 'starts_on', reason: 'not_date' }])
        assert.deepEqual(e.details, details)
        return true
      })
    }
    assert.equal(calls, 3)
  } finally {
    srv.close()
  }
})

test('render_too_large is a plain error; rate_limited carries Retry-After', async () => {
  const { srv, url } = await stub((req, body, res) => {
    if (body.values.big) return fail(res, 400, 'render_too_large')
    fail(res, 429, 'rate_limited', undefined, { 'Retry-After': '7' })
  })
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x' })
    await assert.rejects(oc.render('sales', { values: { big: 'x' } }), (e) => {
      assert.ok(!(e instanceof PlaceholderError))
      return e instanceof OpenConsentryError && e.status === 400 && e.code === 'render_too_large' && e.retryAfter === undefined
    })
    await assert.rejects(oc.render('sales', { values: {} }), (e) => e instanceof OpenConsentryError && e.status === 429 && e.code === 'rate_limited' && e.retryAfter === 7)
  } finally {
    srv.close()
  }
})

test('acceptingRender and decliningRender name the render; record sends render_id and no version or hash', async () => {
  assert.deepEqual(acceptingRender(rendered), { document: 'sales', render_id: 'r1', action: 'accept' })
  assert.deepEqual(decliningRender(rendered), { document: 'sales', render_id: 'r1', action: 'decline' })

  const bodies = []
  const { srv, url } = await stub((req, body, res) => {
    bodies.push(body)
    res.writeHead(201, { 'Content-Type': 'application/json' }).end('{"events":[],"replayed":false}')
  })
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x' })
    const terms = { document: 'terms', version_id: 'v1', sha256: 'sha', action: 'accept' }
    await oc.record({
      customer: 'u1',
      gate: 'checkout',
      decisions: [acceptingRender(rendered), terms],
      idempotency_key: 'w1',
      ip: '203.0.113.9',
      user_agent: 'test',
    })
    assert.deepEqual(bodies[0], {
      customer: 'u1',
      gate: 'checkout',
      decisions: [{ document: 'sales', render_id: 'r1', action: 'accept' }, terms],
      idempotency_key: 'w1',
      ip: '203.0.113.9',
      user_agent: 'test',
    })
  } finally {
    srv.close()
  }
})

test('the render errors of record keep their status and code', async () => {
  const cases = [
    [404, 'render_not_found'],
    [410, 'render_expired'],
    [409, 'render_used'],
    [409, 'render_customer_mismatch'],
    [403, 'values_server_only'],
    [409, 'version_mismatch'],
  ]
  let calls = 0
  const { srv, url } = await stub((req, body, res) => {
    calls++
    const [status, code] = cases[Number(body.idempotency_key)]
    fail(res, status, code, { document: 'sales' })
  })
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x' })
    for (const [i, [status, code]] of cases.entries()) {
      await assert.rejects(
        oc.record({ customer: 'u1', decisions: [acceptingRender(rendered)], idempotency_key: String(i) }),
        (e) => e instanceof OpenConsentryError && !(e instanceof PlaceholderError) && e.status === status && e.code === code && e.details.document === 'sales',
      )
    }
    assert.equal(calls, cases.length, 'none is retried')
  } finally {
    srv.close()
  }
})

test('a document with placeholders exposes its declaration', async () => {
  const placeholders = {
    format_version: 1,
    items: [
      { name: 'price', type: 'money', required: true, personal: false, currencies: ['TRY'], display: 'standard', example: { minor: 149000, currency: 'TRY' } },
      {
        name: 'period',
        type: 'enum',
        required: true,
        personal: false,
        labels: { tr: 'Dönem', en: 'Period' },
        options: [{ key: 'month_3', labels: { tr: 'her 3 ayda bir', en: 'every 3 months' } }],
      },
    ],
  }
  const { srv, url } = await stub((req, body, res) => {
    res.writeHead(200, { 'Content-Type': 'application/json' }).end(JSON.stringify({ document: 'sales', version: 3, body_html: '<p>{{price}}</p>', placeholders }))
  })
  try {
    const oc = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_x' })
    const d = await oc.document('sales', 'tr')
    assert.deepEqual(d.placeholders, placeholders)
  } finally {
    srv.close()
  }
})
