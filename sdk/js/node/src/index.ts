/**
 * Server-side client for the OpenConsentry consent API.
 *
 * The server decides. Ask a gate before the protected step and continue only
 * on an explicit allow; errors and timeouts count as "not allowed":
 *
 *   const oc = new OpenConsentry({ baseUrl, apiKey: process.env.OPENCONSENTRY_KEY! })
 *   const res = await oc.checkGate('signup', { customer: user.id }).catch(() => null)
 *   if (!isAllowed(res)) { ...show res.pending, then oc.record(...) }
 *
 * Keep the secret key on your server. For browsers, issue a short-lived token
 * with createClientToken and use @openconsentry/react.
 */

export type Decision = 'allow' | 'consent_required'
export type DocumentStatus = 'missing' | 'outdated' | 'accepted' | 'declined' | 'withdrawn'
export type Action = 'accept' | 'decline'

export interface ConsentDocument {
  document: string
  document_id: string
  name: string
  kind: string
  required: boolean
  status: DocumentStatus
  version_id: string
  version: number
  effective_at: string | null
  /** When the version was published, by the server clock. */
  published_at: string | null
  /** True when effective_at is more than a minute before published_at: the text of an earlier system. */
  backdated: boolean
  language: string
  languages?: string[]
  title: string
  /** Sanitized HTML; present on pending documents and single-document reads. */
  body_html?: string
  sha256: string
  /** The version the customer accepted before, when there is one. */
  accepted_version?: number
}

export interface GateResult {
  decision: Decision
  gate: string
  customer: string
  mode: 'live' | 'test'
  language: string
  pending: ConsentDocument[]
  optional_pending: ConsentDocument[]
  documents: ConsentDocument[]
  checked_at: string
}

export interface DecisionInput {
  document: string
  version_id: string
  sha256: string
  action: Action
}

export interface RecordInput {
  customer: string
  gate?: string
  language?: string
  decisions: DecisionInput[]
  /** Makes retries safe; generated when omitted. */
  idempotency_key?: string
  ip?: string
  user_agent?: string
  metadata?: Record<string, unknown>
}

export interface WithdrawInput {
  customer: string
  document: string
  idempotency_key?: string
  ip?: string
  user_agent?: string
  metadata?: Record<string, unknown>
}

export interface ConsentEvent {
  id: string
  seq: number
  mode: 'live' | 'test'
  customer: string
  document: string
  document_name: string
  version_id: string
  version: number
  language: string
  sha256: string
  action: 'accepted' | 'declined' | 'withdrawn'
  gate: string
  gate_name: string
  source: 'api' | 'client' | 'import'
  ip: string
  user_agent: string
  metadata: unknown
  occurred_at: string
  recorded_at: string
  prev_hash: string
  hash: string
}

export interface Receipt {
  events: ConsentEvent[]
  /** True when an earlier identical request was returned instead of recording again. */
  replayed: boolean
  /** The gate's answer after recording, when a gate was given. */
  gate?: GateResult
}

export interface Customer {
  id: string
  mode: 'live' | 'test'
  external_id: string
  display_name: string
  email: string
  erased_at: string | null
  created_at: string
  last_seen_at: string
}

export interface DocumentState {
  document_id: string
  document_key: string
  document_name: string
  action: 'accepted' | 'declined' | 'withdrawn' | ''
  version_id: string | null
  version_number: number | null
  current_version: number | null
  /** Accepted the version in effect now. */
  is_current: boolean
  decided_at: string | null
}

export interface CustomerStatus {
  customer: Customer
  documents: DocumentState[]
}

export interface ClientToken {
  token: string
  expires_at: string
  customer: string
  mode: 'live' | 'test'
}

/** One decision recorded by a previous system. */
export interface ImportEvent {
  /** The decision's id in the source system. */
  id: string
  customer: string
  document: string
  /** Number of the published version whose text the customer saw. */
  version: number
  action: 'accepted' | 'declined' | 'withdrawn'
  /** When it happened, RFC 3339. */
  occurred_at: string
  language?: string
  gate?: string
  ip?: string
  user_agent?: string
  metadata?: Record<string, unknown>
}

export interface ImportResult {
  imported: number
  existing: number
  events: { id: string; status: 'imported' | 'existing'; event_id: string; seq: number }[]
}

export class OpenConsentryError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly details?: Record<string, unknown>,
  ) {
    super(message)
    this.name = 'OpenConsentryError'
  }
}

/** True only for a successful check that answered allow. */
export function isAllowed(res: GateResult | null | undefined): boolean {
  return !!res && res.decision === 'allow'
}

/** An accept decision for a document you showed. */
export function accepting(d: ConsentDocument): DecisionInput {
  return { document: d.document, version_id: d.version_id, sha256: d.sha256, action: 'accept' }
}

/** A decline decision for a document you showed. */
export function declining(d: ConsentDocument): DecisionInput {
  return { document: d.document, version_id: d.version_id, sha256: d.sha256, action: 'decline' }
}

export interface Options {
  /** For example https://consent.example.com */
  baseUrl: string
  /** oc_live_… or oc_test_… */
  apiKey: string
  /** Timeout per attempt in milliseconds (default 5 000). A failed attempt is retried once. */
  timeoutMs?: number
  fetch?: typeof fetch
}

export class OpenConsentry {
  private readonly base: string
  private readonly key: string
  private readonly timeout: number
  private readonly fetcher: typeof fetch

  constructor(opts: Options) {
    if (!opts.apiKey) throw new Error('OpenConsentry: apiKey is required')
    this.base = opts.baseUrl.replace(/\/+$/, '')
    this.key = opts.apiKey
    this.timeout = opts.timeoutMs ?? 5_000
    this.fetcher = opts.fetch ?? fetch
  }

  /** Asks whether the customer may pass the gate. */
  checkGate(gate: string, input: { customer: string; language?: string }): Promise<GateResult> {
    return this.request('POST', `/v1/gates/${enc(gate)}/check`, input)
  }

  /** Records the customer's decisions as evidence. */
  record(input: RecordInput): Promise<Receipt> {
    return this.request('POST', '/v1/consents', { ...input, idempotency_key: input.idempotency_key ?? newKey() })
  }

  /** Records that the customer withdrew their acceptance of a document. */
  withdraw(input: WithdrawInput): Promise<Receipt> {
    return this.request('POST', '/v1/consents/withdraw', { ...input, idempotency_key: input.idempotency_key ?? newKey() })
  }

  /** Which version of each document the customer accepted, and whether it is current. */
  customer(id: string): Promise<CustomerStatus> {
    return this.request('GET', `/v1/customers/${enc(id)}`)
  }

  /** Creates the customer if needed and sets display data shown in the panel. */
  updateCustomer(id: string, profile: { display_name?: string; email?: string }): Promise<Customer> {
    return this.request('PUT', `/v1/customers/${enc(id)}`, profile)
  }

  /** Removes the customer's personal data; decisions stay as unlinked evidence. Cannot be undone. */
  async eraseCustomer(id: string): Promise<void> {
    await this.request('DELETE', `/v1/customers/${enc(id)}`)
  }

  /** Every decision the customer made, oldest first. */
  async customerEvents(id: string): Promise<ConsentEvent[]> {
    return (await this.request<{ events: ConsentEvent[] }>('GET', `/v1/customers/${enc(id)}/events`)).events
  }

  /** The customer's evidence bundle with chain verification, for an audit or data request. */
  exportCustomer(id: string): Promise<unknown> {
    return this.request('GET', `/v1/customers/${enc(id)}/export`)
  }

  /** A short-lived token that lets a browser act for this customer only. */
  createClientToken(customer: string): Promise<ClientToken> {
    return this.request('POST', '/v1/client-tokens', { customer })
  }

  /**
   * Imports past decisions (needs a key created for import). At most 1000
   * events per call; re-sending the same ids stores nothing new.
   */
  importEvents(input: { system: string; events: ImportEvent[] }): Promise<ImportResult> {
    return this.request('POST', '/v1/import/events', input)
  }

  /** Documents in effect, without their text. */
  async documents(language?: string): Promise<ConsentDocument[]> {
    return (await this.request<{ documents: ConsentDocument[] }>('GET', `/v1/documents${lang(language)}`)).documents
  }

  /** The version of a document in effect, with its text. */
  document(key: string, language?: string): Promise<ConsentDocument> {
    return this.request('GET', `/v1/documents/${enc(key)}${lang(language)}`)
  }

  /** A specific published version, with its text. */
  documentVersion(key: string, version: number, language?: string): Promise<ConsentDocument> {
    return this.request('GET', `/v1/documents/${enc(key)}/versions/${version}${lang(language)}`)
  }

  private async request<T>(method: string, path: string, body?: unknown): Promise<T> {
    try {
      return await this.once<T>(method, path, body)
    } catch (e) {
      // One retry for a dropped connection, a timeout or an unavailable server.
      // Writes carry an idempotency key, so a retry never records twice.
      if (!retryable(e)) throw e
      return this.once<T>(method, path, body)
    }
  }

  private async once<T>(method: string, path: string, body?: unknown): Promise<T> {
    const ctrl = new AbortController()
    const timer = setTimeout(() => ctrl.abort(), this.timeout)
    try {
      const res = await this.fetcher(this.base + path, {
        method,
        headers: {
          Authorization: `Bearer ${this.key}`,
          Accept: 'application/json',
          ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
        },
        body: body === undefined ? undefined : JSON.stringify(body),
        signal: ctrl.signal,
      })
      const data = parse(await res.text())
      if (!res.ok) {
        const e = data?.error ?? {}
        throw new OpenConsentryError(res.status, e.code ?? 'http_error', e.message ?? res.statusText, e.details)
      }
      return data as T
    } finally {
      clearTimeout(timer)
    }
  }
}

function parse(text: string): any {
  if (!text) return {}
  try {
    return JSON.parse(text)
  } catch {
    return {}
  }
}

function retryable(e: unknown): boolean {
  if (e instanceof OpenConsentryError) return e.status === 502 || e.status === 503 || e.status === 504
  return true // network error or timeout
}

function enc(s: string) {
  return encodeURIComponent(s)
}

function lang(l?: string) {
  return l ? `?language=${encodeURIComponent(l)}` : ''
}

function newKey() {
  return globalThis.crypto.randomUUID()
}
