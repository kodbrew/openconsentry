// The gate and the reader with fixed documents and no server, for the
// screenshot checks. Query parameters: s (gate, gate-loading, gate-error,
// gate-empty, reader, reader-loading, reader-error, reader-empty), lang (en,
// tr), a (accent hex without #), req (1: reading to the end required), rec
// (ok, hang, fail: what Continue's recording does).
import { Fragment, createElement as h, useEffect } from 'react'
import { createRoot } from 'react-dom/client'
import { ConsentGate, DocumentReader, createBrowserClient, labelsEn, labelsTr } from '../../dist/index.js'

const P = new URLSearchParams(location.search)
const s = P.get('s') ?? 'gate'
const lang = P.get('lang') ?? 'en'
const labels = lang === 'tr' ? labelsTr : labelsEn
const theme = P.get('a') ? { light: { accent: `#${P.get('a')}` }, dark: { accent: `#${P.get('a')}` } } : undefined

const BODY =
  '<p>These terms explain how you may use the service and what we promise in return. Read them in full; you can also read the <a href="https://example.com/terms">full terms online</a> or write to <a href="mailto:legal@example.com">legal@example.com</a>.</p>' +
  '<h2>1. Your account</h2><p>You are responsible for the activity on your account. Keep your password private and tell us at once if you think someone else has used it.</p>' +
  '<ul><li>You must be 18 or older to open an account.</li><li>One person may hold one account.</li><li>You can close your account at any time in Settings.</li></ul>' +
  '<h2>2. What we store</h2><table><tr><th>Data</th><th>Kept for</th></tr><tr><td>Account details</td><td>Until you close the account</td></tr><tr><td>Payment records</td><td>10 years (tax law)</td></tr></table>' +
  '<h2>3. Changes to these terms</h2><p>When we change these terms we publish a new version and ask you to accept it before you continue. The version you accepted stays on record together with the date and time.</p>' +
  '<h2>4. Contact</h2><p>Questions about these terms go to legal@example.com. We answer within 14 days.</p>' +
  '<h2>5. Law</h2><p>These terms are governed by the law of the country where you live, as far as that law allows.</p>'

const titles = {
  en: ['Terms of Use', 'Privacy Notice', 'Marketing emails'],
  tr: ['Kullanım Koşulları', 'Kişisel Verilerin İşlenmesine İlişkin Aydınlatma Metni', 'Ticari elektronik ileti izni'],
}[lang]

const doc = (i, key, extra) => ({
  document: key, document_id: `id-${key}`, name: key, kind: key, category: 'contract', required: true, status: 'missing',
  version_id: `v-${key}`, version: 3, effective_at: '2026-01-01T00:00:00Z', published_at: '2026-01-01T00:00:00Z', backdated: false,
  language: lang, title: titles[i], body_html: BODY, sha256: `sha-${key}`, public_url: null, ...extra,
})
const docs = [doc(0, 'terms'), doc(1, 'privacy', { version: 4, accepted_version: 3, status: 'outdated' }), doc(2, 'marketing', { required: false, version: 1, category: 'consent' })]
const res = {
  decision: 'consent_required', gate: 'signup', customer: 'u1', mode: 'test', language: lang,
  pending: docs.slice(0, 2), optional_pending: docs.slice(2), documents: docs, checked_at: '2026-01-02T00:00:00Z',
  theme: {}, require_scroll_to_end: P.get('req') === '1',
}

const never = () => new Promise(() => {})
const gateClient = {
  checkGate: async () => {
    if (s === 'gate-loading') return never()
    if (s === 'gate-error') throw new TypeError('offline')
    if (s === 'gate-empty') return { ...res, pending: [], optional_pending: [] }
    return res
  },
  record: async () => {
    const rec = P.get('rec') ?? 'ok'
    if (rec === 'hang') return never()
    if (rec === 'fail') throw new TypeError('offline')
    return { events: [], replayed: false, gate: { ...res, decision: 'allow', pending: [], optional_pending: [] } }
  },
  markDocumentOpened() {},
}

const root = createRoot(document.getElementById('root'))
if (s.startsWith('gate')) {
  root.render(
    h(ConsentGate, { client: gateClient, gate: 'signup', labels, theme }, h('p', { id: 'allowed', style: { font: '16px system-ui', padding: 20 } }, 'Allowed')),
  )
} else {
  window.fetch = async () => {
    if (s === 'reader-loading') return never()
    if (s === 'reader-error') return new Response('{}', { status: 503 })
    const d = { ...docs[0], versions: [{ version: 3, effective_at: '2026-01-01T00:00:00Z', languages: [lang] }], theme: {} }
    if (s === 'reader-empty') d.body_html = ''
    return new Response(JSON.stringify(d), { status: 200, headers: { 'content-type': 'application/json' } })
  }
  const client = createBrowserClient({ baseUrl: 'https://consent.example.com', token: 't', timeoutMs: 60_000 })
  // Opens the document once the reader (the sibling before it) is attached.
  const Opener = () => (useEffect(() => void client.openDocument('terms').catch(() => {}), []), null)
  root.render(h(Fragment, null, h(DocumentReader, { client, labels, theme }), h(Opener)))
}
window.__ready = true
