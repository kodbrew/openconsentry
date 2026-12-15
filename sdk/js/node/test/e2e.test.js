// Runs against a live server: OC_E2E_URL and OC_E2E_KEY (a test key), with a
// gate OC_E2E_GATE (default "signup") that has at least one required document.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { OpenConsentry, OpenConsentryError, accepting, isAllowed } from '../dist/index.js'

const url = process.env.OC_E2E_URL
const key = process.env.OC_E2E_KEY
const gate = process.env.OC_E2E_GATE ?? 'signup'

test('gate blocks until accepted, then allows', { skip: !url || !key }, async () => {
  const oc = new OpenConsentry({ baseUrl: url, apiKey: key })
  const customer = `node-e2e-${crypto.randomUUID()}`
  const first = await oc.checkGate(gate, { customer })
  assert.equal(isAllowed(first), false)
  assert.ok(first.pending.length > 0)
  assert.ok(first.pending[0].body_html)
  const rec = await oc.record({ customer, gate, decisions: first.pending.map(accepting) })
  assert.equal(rec.events.length, first.pending.length)
  assert.equal(isAllowed(rec.gate), true)
  const status = await oc.customer(customer)
  assert.ok(status.documents.some((d) => d.is_current))
  await oc.eraseCustomer(customer)
})

test('errors fail closed', { skip: !url }, async () => {
  const bad = new OpenConsentry({ baseUrl: url, apiKey: 'oc_test_wrong' })
  const res = await bad.checkGate(gate, { customer: 'x' }).catch((e) => {
    assert.ok(e instanceof OpenConsentryError)
    assert.equal(e.status, 401)
    return null
  })
  assert.equal(isAllowed(res), false)
  const down = new OpenConsentry({ baseUrl: 'http://127.0.0.1:1', apiKey: 'oc_test_x', timeoutMs: 2000 })
  assert.equal(isAllowed(await down.checkGate(gate, { customer: 'x' }).catch(() => null)), false)
})
