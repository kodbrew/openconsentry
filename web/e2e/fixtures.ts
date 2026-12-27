// The data the layout test answers with. Every text that people or programs choose is long, and the parts that cannot
// wrap at a space (addresses, ids, keys) are longer than a phone is wide.
import type {
  ApiKey,
  AuditEntry,
  ChainReport,
  Content,
  ConsentEvent,
  Customer,
  CustomerRow,
  Document,
  DocumentDetail,
  DocumentState,
  DocumentSummary,
  Gate,
  GateResult,
  Me,
  Member,
  Role,
  Stats,
  User,
  Version,
  Workspace,
} from '../src/lib/types'
import type { Declaration } from '../src/lib/placeholders'
import type { MgmtToken } from '../src/lib/tokens'

export const long = {
  email: 'margaret.elizabeth.hamilton-featherstonehaugh.compliance@legal-department.example.com',
  person: 'Margaret Elizabeth Hamilton-Featherstonehaugh-Cholmondeley',
  customer: 'customer_7f3a9c1e5b8d2f4a6c0e9b7d5f3a1c8e6b4d2f0a9c7e5b3d1f8a6c4e2b0d9f7a',
  word: 'Donaudampfschifffahrtselektrizitaetenhauptbetriebswerkbauunterbeamtengesellschaft',
  document: 'Distance sales agreement and preliminary information form for digital subscriptions',
  key: 'distance-sales-agreement-and-preliminary-information-form-2026',
  gate: 'Everything a new customer accepts before the first paid subscription starts',
  workspace: 'Example International Subscription Services and Publishing Company',
  slug: 'example-international-subscription-ser',
  url: 'https://legal-documents-for-customers.example.com/doc/example-international-subscription-ser/distance-sales-agreement-and-preliminary',
  summary: 'Adds the right of withdrawal for digital content, a new contact address and the delivery times of the printed edition',
  name: 'nightly-provisioning-of-the-documentation-environment-and-its-gates',
}

/** The same texts at the length they usually have. */
export const ordinary: typeof long = {
  email: 'margaret.hamilton@example.com',
  person: 'Margaret Hamilton',
  customer: 'customer_7f3a9c1e5b8d2f4a',
  word: 'Privacy notice',
  document: 'Distance sales agreement',
  key: 'distance-sales-agreement',
  gate: 'Sign-up',
  workspace: 'Example Books',
  slug: 'example-books',
  url: 'https://legal.example.com/doc/example-books/distance-sales-agreement',
  summary: 'Adds the right of withdrawal for digital content',
  name: 'nightly-provisioning',
}

const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`
const sha = '9f2c41e0b7d35a8846f1c2b9e07d4a63518c9fbe20d7a6413e5f8b0c92d4e7a1'
const day = '2026-12-01T09:00:00Z'
export const ids = { document: id(1), published: id(2), gate: id(10), customer: id(20), member: id(31) }

export const user = (p: Partial<User> = {}): User => ({
  id: id(30),
  email: long.email,
  name: long.person,
  has_password: true,
  is_superadmin: true,
  sso: false,
  disabled_at: null,
  last_login_at: '2026-12-20T09:00:00Z',
  created_at: day,
  ...p,
})

const users = [
  user(),
  user({ id: id(31), is_superadmin: false, last_login_at: null, has_password: false }),
  user({ id: id(32), name: '', email: 'sam@example.com', is_superadmin: true, sso: true, disabled_at: day }),
]

export const workspace = (role: Role = 'admin'): Workspace => ({
  id: id(40),
  slug: long.slug,
  name: long.workspace,
  default_language: 'en',
  languages: ['en', 'tr', 'de'],
  allowed_origins: [long.url, 'https://app.example.com'],
  network_retention_days: 90,
  ai_translation: true,
  appearance: {},
  created_at: day,
  archived_at: null,
  role,
})

export const me = (role: Role = 'admin'): Me => ({
  user: user({ is_superadmin: role === 'admin' }),
  workspaces: [workspace(role), { ...workspace(role), id: id(41), slug: 'second', name: 'Second' }],
  csrf_token: 'csrf',
  local_auth: true,
  translation_providers: ['deepl', 'openai'],
})

export const placeholders: Declaration = {
  format_version: 1,
  items: [
    { name: 'full_name_of_the_customer_on_the_invoice', type: 'text', required: true, personal: true, max_length: 200, example: long.person, labels: { en: 'Full name of the customer as on the invoice', tr: 'Faturadaki ad soyad' } },
    { name: 'price', type: 'money', required: true, personal: false, currencies: ['TRY', 'EUR'], example: { minor: 14990, currency: 'TRY' } },
    { name: 'starts', type: 'date', required: true, personal: false, display: 'long', example: '2026-12-10' },
    { name: 'months', type: 'integer', required: false, personal: false, example: 12 },
    { name: 'plan', type: 'enum', required: true, personal: false, example: 'month_3', options: [{ key: 'month_3', labels: { en: 'Three months of the printed and digital edition', tr: 'Üç ay' } }, { key: 'year', labels: { en: 'One year', tr: 'Bir yıl' } }] },
  ],
}

/** The example values as the server's renderer writes them. */
export const previewValues: Record<string, string> = {
  full_name_of_the_customer_on_the_invoice: long.person,
  price: '₺149.90',
  starts: '10 December 2026',
  months: '12',
  plan: 'Three months of the printed and digital edition',
}

const row = (cell: string, n: number) => `<tr>${Array.from({ length: n }, (_, i) => `<${cell}><p>Column ${i + 1} subscription</p></${cell}>`).join('')}</tr>`
const body = (extra = '') =>
  `<p>Dear {{full_name_of_the_customer_on_the_invoice}}, the price is {{price}}.${extra}</p><h2>1. Contact and ${long.word}</h2><p>Write to <a href="mailto:${long.email}">${long.email}</a> or see ${long.url}.</p><ul><li>First item</li><li>${long.word}</li></ul><h3>2. Table</h3><table>${row('th', 6)}${row('td', 6)}</table><p>${'The right of withdrawal ends fourteen days after the contract. '.repeat(6)}</p>`

export const contents = (n: number): Content[] => [
  { language: 'en', title: `${long.document} ${long.word}`, body_html: body(n > 2 ? ' This sentence is new in this version.' : ''), sha256: sha },
  { language: 'tr', title: 'Mesafeli satış sözleşmesi', body_html: body(), sha256: sha },
]

const version = (n: number, p: Partial<Version> = {}): Version => ({
  id: id(100 + n),
  document_id: ids.document,
  number: n,
  status: 'published',
  change_summary: long.summary,
  revision: 1,
  effective_at: `2026-11-0${n}T09:00:00Z`,
  published_at: `2026-11-0${n}T10:00:00Z`,
  backdated: n === 1,
  published_by: long.email,
  updated_by: long.email,
  created_at: day,
  updated_at: day,
  languages: ['en', 'tr'],
  placeholders,
  ...p,
})
export const versions = [version(3, { status: 'draft', effective_at: null, published_at: null }), version(2), version(1)]

const document = (p: Partial<Document> = {}): Document => ({
  id: ids.document,
  workspace_id: id(40),
  key: long.key,
  name: long.document,
  kind: 'preliminary-information',
  description: long.summary,
  category: 'contract',
  category_confirmed_at: day,
  public_url: long.url,
  public_slug: 'distance-sales-agreement-and-preliminary',
  public_enabled: true,
  values_from_server_only: true,
  evidence_retention: { years: 10, basis: 'Evidence of the decision' },
  created_at: day,
  archived_at: null,
  ...p,
})

export const documents: DocumentSummary[] = [
  { ...document(), current: versions[1], draft: versions[0], scheduled: version(4, { effective_at: '2027-02-01T09:00:00Z' }), gate_count: 2 },
  { ...document({ id: id(3), name: long.word, key: 'word', category_confirmed_at: null }), current: null, draft: versions[0], scheduled: null, gate_count: 0 },
  { ...document({ id: ids.published, name: 'Privacy notice', key: 'privacy', category: 'notice' }), current: versions[1], draft: null, scheduled: null, gate_count: 12 },
]

export const documentDetail = (role: Role): DocumentDetail => ({
  document: document(),
  versions,
  current_version_id: versions[1].id,
  gates: [
    { id: ids.gate, key: long.key, name: long.gate, required: true },
    { id: id(11), key: 'optional', name: 'Marketing', required: false },
  ],
  stats: [
    { version_id: versions[1].id, accepted: 18204, declined: 12, withdrawn: 3, standing: 17950 },
    { version_id: versions[2].id, accepted: 9000, declined: 1, withdrawn: 0, standing: 120 },
  ],
  role,
})

export const gates: Gate[] = [
  {
    id: ids.gate,
    workspace_id: id(40),
    key: long.key,
    name: long.gate,
    description: long.summary,
    require_scroll_to_end: true,
    created_at: day,
    updated_at: day,
    documents: [
      { document_id: ids.document, document_key: long.key, name: long.document, required: true, position: 0 },
      { document_id: id(3), document_key: 'word', name: long.word, required: true, position: 1 },
    ],
  },
  { id: id(11), workspace_id: id(40), key: 'empty', name: 'Newsletter', description: '', require_scroll_to_end: false, created_at: day, updated_at: day, documents: [] },
]

export const gateResult: GateResult = {
  decision: 'consent_required',
  gate: long.key,
  customer: long.customer,
  mode: 'live',
  language: 'en',
  pending: [],
  optional_pending: [],
  documents: (['missing', 'outdated', 'accepted'] as const).map((status, i) => ({
    document: `${long.key}-${i}`,
    document_id: id(i + 1),
    name: i === 1 ? long.word : long.document,
    kind: '',
    category: 'contract',
    required: i < 2,
    status,
    version_id: versions[1].id,
    version: 2,
    effective_at: day,
    published_at: day,
    backdated: false,
    language: 'en',
    title: long.document,
    sha256: sha,
    public_url: null,
  })),
  theme: {},
  require_scroll_to_end: true,
}

export const customer: Customer = {
  id: ids.customer,
  workspace_id: id(40),
  mode: 'live',
  external_id: long.customer,
  display_name: long.person,
  email: long.email,
  erased_at: null,
  created_at: day,
  last_seen_at: '2026-12-20T09:00:00Z',
}

/** A full page, so the list offers to load more. */
export const customers: CustomerRow[] = Array.from({ length: 50 }, (_, i) => ({
  ...customer,
  id: i ? id(200 + i) : ids.customer,
  external_id: i % 2 ? `user-${i}` : long.customer,
  display_name: i % 3 ? customer.display_name : '',
  email: i % 3 ? customer.email : '',
  accepted: 1284 * i,
  outdated: i % 4,
  declined: i % 5,
}))

export const customerDocuments: DocumentState[] = [
  { document_id: ids.document, document_key: long.key, document_name: long.document, action: 'accepted', version_id: versions[2].id, version_number: 1, current_version: 2, is_current: false, event_id: id(300), decided_at: day },
  { document_id: id(3), document_key: 'word', document_name: long.word, action: '', version_id: null, version_number: null, current_version: null, is_current: false, event_id: null, decided_at: null },
]

const event = (n: number, p: Partial<ConsentEvent> = {}): ConsentEvent => ({
  document_name: n % 2 ? long.document : long.word,
  gate_name: long.gate,
  id: id(300 + n),
  workspace_id: id(40),
  mode: 'live',
  seq: 1820400 - n,
  customer_id: ids.customer,
  customer: n % 5 === 4 ? '' : long.customer,
  document_id: ids.document,
  document: long.key,
  version_id: versions[1].id,
  version: 2,
  language: 'en',
  sha256: sha,
  action: (['accepted', 'declined', 'withdrawn'] as const)[n % 3],
  gate: long.key,
  source: 'import',
  import_system: 'previous-consent-system',
  import_id: long.customer,
  presentation_method: 'clickwrap',
  action_label: 'Start my free trial and accept the distance sales agreement',
  surface: 'paywall-on-the-second-screen-of-the-onboarding',
  document_opened: true,
  document_scrolled_to_end: false,
  scroll_required: true,
  ip: '2001:0db8:85a3:0000:0000:8a2e:0370:7334',
  user_agent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Mobile/15E148 Safari/604.1',
  metadata: { order: long.customer, plan: 'yearly' },
  subject_hash: sha,
  ip_hash: sha,
  ua_hash: sha,
  metadata_hash: sha,
  network_erased_at: null,
  personal_erased_at: null,
  occurred_at: '2026-12-20T09:00:00Z',
  recorded_at: '2026-12-20T09:00:01Z',
  prev_hash: sha,
  hash: sha,
  canonical: `{"action":"accepted","customer":"${long.customer}","sha256":"${sha}"}`,
  ...p,
})
export const events = Array.from({ length: 50 }, (_, i) => event(i))

export const chain = (ok: boolean): ChainReport => ({
  scope: 'chain',
  mode: 'live',
  events: 1820400,
  head_seq: 1820400,
  head_hash: sha,
  ok,
  ...(ok ? {} : { first_bad_seq: 1204, problem: `stored hash differs from the computed one: ${sha}` }),
  personal_checked: 1820400,
  evidence_checked: 1204,
  checked_at: '2026-12-20T09:00:00Z',
})

export const stats: Stats = {
  documents: 12,
  published_documents: 11,
  drafts: 4,
  gates: 7,
  customers: 1820400,
  customers_outdated: 120400,
  events_30d: 1820400,
  accepted_30d: 1800000,
  declined_30d: 20000,
  withdrawn_30d: 400,
  misconfigured_gates: 2,
  daily: Array.from({ length: 30 }, (_, i) => ({ day: new Date(Date.UTC(2026, 10, 21 + i)).toISOString(), accepted: 60000 + 900 * i, declined: 700 * (i % 4) })),
}
export const emptyStats: Stats = {
  documents: 0,
  published_documents: 0,
  drafts: 0,
  gates: 0,
  customers: 0,
  customers_outdated: 0,
  events_30d: 0,
  accepted_30d: 0,
  declined_30d: 0,
  withdrawn_30d: 0,
  misconfigured_gates: 0,
  daily: [],
}

export const keys: ApiKey[] = [
  { id: id(50), mode: 'live', name: long.name, purpose: 'import', scopes: null, prefix: 'oc_live_9f2c41e0', created_at: day, last_used_at: day, revoked_at: null },
  {
    id: id(52),
    mode: 'live',
    name: long.name,
    purpose: 'scoped',
    scopes: ['documents:list', 'documents:render', 'consents:write', 'evidence:read', 'evidence:extend', 'customers:erase'],
    prefix: 'oc_live_77ab03d2',
    created_at: day,
    last_used_at: day,
    revoked_at: null,
  },
  { id: id(51), mode: 'test', name: 'Old key', purpose: 'app', scopes: null, prefix: 'oc_test_4be19a07', created_at: day, last_used_at: null, revoked_at: day },
]

export const tokens: MgmtToken[] = [
  {
    id: id(60),
    workspace_id: id(40),
    name: long.name,
    prefix: 'oc_mgmt_9f2c41',
    scopes: ['read', 'documents:write', 'documents:publish', 'gates:write', 'keys:write', 'settings:write'],
    created_by_user: id(31),
    created_by_email: long.email,
    created_via: 'panel',
    created_at: day,
    expires_at: '2027-12-01T09:00:00Z',
    last_used_at: day,
    revoked_at: null,
  },
]
tokens.push(
  { ...tokens[0], id: id(61), rotated_to: id(60), rotated_to_name: `${long.name} (rotated)`, rotated_at: day, expires_at: '2099-12-01T09:00:00Z' },
  { ...tokens[0], id: id(62), name: 'old', scopes: ['read'], created_via: 'cli', created_by_email: '', last_used_at: null, expires_at: null, revoked_at: day },
)
export const secret = 'oc_mgmt_example_0000000000000000000000000000000000000000000'

export const members: Member[] = users.map((u, i) => ({ user: u, role: (['admin', 'publisher', 'viewer'] as const)[i], created_at: day }))
export { users }

const audit = (n: number, p: Partial<AuditEntry>): AuditEntry => ({ id: 1000 - n, user_email: long.email, via: 'panel', action: 'version.published', target: long.key, details: {}, created_at: day, ...p })
export const entries: AuditEntry[] = [
  audit(0, { details: { backdated: true, effective_at: day } }),
  audit(1, { actor: { type: 'token', token_name: long.name, token_prefix: 'oc_mgmt_9f2c41' }, via: 'token', target: long.customer }),
  audit(2, { action: `something.the_panel_does_not_know_yet_${'x'.repeat(40)}`, actor: { type: 'system' }, user_email: '', via: 'system' }),
  ...Array.from({ length: 47 }, (_, i) => audit(i + 3, {})),
]

export const passwordLink = `https://consent.example.com/setup#${'k3J9xQ7m'.repeat(8)}`
