/**
 * Browser client. It uses a short-lived client token your server issues with
 * the secret key (POST /v1/client-tokens); it can act for that one customer
 * only, and only from the workspace's allowed origins.
 */

export type Decision = 'allow' | 'consent_required'

export interface ConsentDocument {
  document: string
  document_id: string
  name: string
  kind: string
  required: boolean
  status: 'missing' | 'outdated' | 'accepted' | 'declined' | 'withdrawn'
  version_id: string
  version: number
  effective_at: string | null
  /** When the version was published, by the server clock. */
  published_at: string | null
  /** True when effective_at is more than a minute before published_at: the text of an earlier system. */
  backdated: boolean
  language: string
  title: string
  /** HTML sanitized by the server. */
  body_html?: string
  sha256: string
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
  action: 'accept' | 'decline'
}

export interface Receipt {
  events: { id: string; seq: number; document: string; version: number; action: string }[]
  replayed: boolean
  gate?: GateResult
}

export class ConsentError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message)
    this.name = 'ConsentError'
  }
}

export interface BrowserClientOptions {
  /** For example https://consent.example.com */
  baseUrl: string
  /**
   * The client token, or a function that fetches a fresh one from your server.
   * With a function, an expired token is replaced once and the call retried.
   */
  token: string | (() => Promise<string>)
  /** Timeout per attempt in milliseconds (default 5 000). A failed attempt is retried once. */
  timeoutMs?: number
}

export interface BrowserClient {
  checkGate(gate: string, opts?: { language?: string }): Promise<GateResult>
  record(input: { gate?: string; language?: string; decisions: DecisionInput[]; idempotency_key?: string; metadata?: Record<string, unknown> }): Promise<Receipt>
  withdraw(input: { document: string; idempotency_key?: string; metadata?: Record<string, unknown> }): Promise<Receipt>
  status(): Promise<unknown>
}

export function createBrowserClient(opts: BrowserClientOptions): BrowserClient {
  const base = opts.baseUrl.replace(/\/+$/, '')
  const timeout = opts.timeoutMs ?? 5_000
  let cached: string | null = typeof opts.token === 'string' ? opts.token : null

  const token = async (fresh: boolean) => {
    if (typeof opts.token === 'string') return opts.token
    if (!cached || fresh) cached = await opts.token()
    return cached
  }

  const once = async <T>(method: string, path: string, body?: unknown, retried = false): Promise<T> => {
    const ctrl = new AbortController()
    const timer = setTimeout(() => ctrl.abort(), timeout)
    try {
      const res = await fetch(base + path, {
        method,
        headers: { Authorization: `Bearer ${await token(retried)}`, ...(body === undefined ? {} : { 'Content-Type': 'application/json' }) },
        body: body === undefined ? undefined : JSON.stringify(body),
        signal: ctrl.signal,
        credentials: 'omit',
      })
      const data = parse(await res.text())
      if (res.status === 401 && !retried && typeof opts.token === 'function') {
        return once<T>(method, path, body, true)
      }
      if (!res.ok) throw new ConsentError(res.status, data?.error?.code ?? 'http_error', data?.error?.message ?? res.statusText)
      return data as T
    } finally {
      clearTimeout(timer)
    }
  }

  // One retry for a dropped connection, a timeout or an unavailable server.
  // Writes carry an idempotency key, so a retry never records twice.
  const request = async <T>(method: string, path: string, body?: unknown): Promise<T> => {
    try {
      return await once<T>(method, path, body)
    } catch (e) {
      if (!retryable(e)) throw e
      return once<T>(method, path, body)
    }
  }

  return {
    checkGate: (gate, o = {}) => request('POST', `/v1/client/gates/${encodeURIComponent(gate)}/check`, { language: o.language ?? '' }),
    record: (input) => request('POST', '/v1/client/consents', { ...input, idempotency_key: input.idempotency_key ?? newKey() }),
    withdraw: (input) => request('POST', '/v1/client/consents/withdraw', { ...input, idempotency_key: input.idempotency_key ?? newKey() }),
    status: () => request('GET', '/v1/client/status'),
  }
}

/** True only for a successful check that answered allow. */
export function isAllowed(res: GateResult | null | undefined): boolean {
  return !!res && res.decision === 'allow'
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
  if (e instanceof ConsentError) return e.status === 502 || e.status === 503 || e.status === 504
  return true // network error or timeout
}

/** A random idempotency key. Uses crypto.randomUUID where it exists (browsers);
 * React Native has no Web Crypto by default, and an idempotency key only needs
 * to be unique, not secret. */
function newKey(): string {
  const c = (globalThis as { crypto?: { randomUUID?: () => string } }).crypto
  if (c?.randomUUID) return c.randomUUID()
  const hex = (n: number) => Array.from({ length: n }, () => Math.floor(Math.random() * 16).toString(16)).join('')
  return `${hex(8)}-${hex(4)}-4${hex(3)}-${'89ab'[Math.floor(Math.random() * 4)]}${hex(3)}-${hex(12)}`
}
