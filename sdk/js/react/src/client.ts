/**
 * Browser client. It uses a short-lived client token your server issues with
 * the secret key (POST /v1/client-tokens); it can act for that one customer
 * only, and only from the workspace's allowed origins.
 */

import { newKey } from './key.js'
import type { ServerTheme } from './theme.js'

export type Decision = 'allow' | 'consent_required'

/**
 * Whether a document may be accepted with a purchase button (clickwrap):
 * contracts and notices may, consent never may.
 */
export type DocumentCategory = 'consent' | 'contract' | 'notice'

/** The document categories. A document without one counts as consent. */
export const DocumentCategory = {
  /** Explicit consent, for example marketing. Never accepted with a purchase button. */
  consent: 'consent',
  /** A contract, such as terms of use. May be accepted with a purchase button. */
  contract: 'contract',
  /** A notice, such as a privacy notice. Acknowledged; may be shown with a purchase button. */
  notice: 'notice',
} as const

export interface ConsentDocument {
  document: string
  document_id: string
  name: string
  kind: string
  /** consent, contract or notice. Missing (an older server) counts as consent. */
  category?: DocumentCategory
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
  /** The document's public web page, or null when its public link is off or the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL. */
  public_url?: string | null
}

/** One version of a document that has taken effect. */
export interface DocumentVersion {
  version: number
  effective_at: string
  /** The languages this version has. */
  languages: string[]
}

/** A document as `getDocument` returns it: the text, and every version in effect, newest first. */
export interface ClientDocument extends ConsentDocument {
  versions: DocumentVersion[]
  /** The workspace's Appearance from the panel: only the keys set there. */
  theme?: ServerTheme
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
  /** The workspace's Appearance from the panel: only the keys set there (`{}` when none). Older servers omit it. */
  theme?: ServerTheme
  /** The gate's "Require reading to the end" setting. Older servers omit it (false). */
  require_scroll_to_end?: boolean
}

export interface DecisionInput {
  document: string
  version_id: string
  sha256: string
  action: 'accept' | 'decline'
}

/**
 * How the decisions were asked for, stored with each event as evidence.
 * Without one the server records as before, and stores nothing about it.
 */
export interface Presentation {
  /** explicit: the customer decided about each document; clickwrap: they pressed the button that completes an action. */
  method: 'explicit' | 'clickwrap'
  /** The button's words, exactly as shown: at most 80 characters. Required for clickwrap. */
  action_label?: string
  /** Where the decision was made, for example paywall: at most 40 characters of a-z, 0-9, _ and -. */
  surface?: string
  /** Keys of the documents the customer opened; each must be one of the request's documents. Sent as [] when omitted. */
  opened_documents?: string[]
  /** Keys of the opened documents whose reader reached the end of the text (a subset of `opened_documents`). Not sent when omitted. */
  scrolled_documents?: string[]
  /** Whether reading to the end was required on this screen. Not sent when omitted. */
  scroll_required?: boolean
}

export interface RecordInput {
  gate?: string
  language?: string
  decisions: DecisionInput[]
  idempotency_key?: string
  metadata?: Record<string, unknown>
  /** Without it, no presentation is sent. */
  presentation?: Presentation
}

export interface Receipt {
  events: { id: string; seq: number; document: string; version: number; action: string }[]
  replayed: boolean
  gate?: GateResult
}

export interface ClickwrapOptions {
  /** The button's text, for example "Buy" (at most 80 characters). */
  actionLabel: string
  /** Where the button is, for example "paywall" (at most 40 of a-z, 0-9, _ and -). */
  surface: string
  /** Defaults to the gate check's language. */
  language?: string
  idempotencyKey?: string
  metadata?: Record<string, unknown>
}

/**
 * Every error of the client. `status` is the HTTP status of the server's
 * answer, and `code` its error code (`http_error` when the body has none).
 * Without an answer `status` is 0 and `code` says why:
 * - `network`: the request failed (offline, DNS, CORS, a dropped connection);
 * - `timeout`: no answer, or no token from your token function, within `timeoutMs`;
 * - `bad_response`: a 2xx answer whose body is not JSON;
 * - `redirect`: the server answered with a redirect, which is not followed. In
 *   a browser the request is sent with `redirect: 'manual'`. React Native's
 *   fetch ignores that option: its native stack follows a 3xx before the SDK
 *   sees it, so there a redirect is followed and, at worst, the short-lived
 *   client token goes to the redirect's target;
 * - `invalid_token`: a token that is not a client token (`oc_ct_…`).
 * Network errors and timeouts are retried once before they are thrown.
 */
export class ConsentError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly details?: Record<string, unknown>,
    options?: { cause?: unknown },
  ) {
    super(message, options)
    this.name = 'ConsentError'
  }
}

/**
 * The documents need explicit consent and cannot be accepted with a purchase
 * button. `recordClickwrap` throws it before sending anything when the gate
 * also has pending consent documents, and every call throws it for the
 * server's 422 `consent_requires_explicit`. Show those documents with
 * `ConsentGate`, then check the gate again.
 */
export class ConsentRequiresExplicitError extends ConsentError {
  constructor(
    /** Keys of the documents that need explicit consent. */
    readonly documents: string[],
    message = `${documents.join(', ')} need explicit consent and cannot be accepted with a purchase button`,
  ) {
    super(422, 'consent_requires_explicit', message, { documents })
    this.name = 'ConsentRequiresExplicitError'
  }
}

export interface BrowserClientOptions {
  /** For example https://consent.example.com */
  baseUrl: string
  /**
   * The client token (`oc_ct_…`), or a function that fetches a fresh one from
   * your server. With a function, an expired token is replaced once and the
   * call retried; calls that need a token at the same time share one call of
   * the function. Anything that is not a client token is refused with
   * `ConsentError` code `invalid_token`: a secret key must never be in an app.
   */
  token: string | (() => Promise<string>)
  /**
   * Timeout in milliseconds (default 5 000) for each attempt, and separately
   * for each call of the token function. A failed attempt is retried once.
   */
  timeoutMs?: number
}

export interface DocumentOptions {
  /** A version number; without it, the version in effect. */
  version?: number
  /** The text's language; without it, the workspace's default. */
  language?: string
}

export interface BrowserClient {
  checkGate(gate: string, opts?: { language?: string }): Promise<GateResult>
  record(input: RecordInput): Promise<Receipt>
  withdraw(input: { document: string; idempotency_key?: string; metadata?: Record<string, unknown> }): Promise<Receipt>
  status(): Promise<unknown>
  /**
   * One document with its text, as the customer would read it, and the
   * versions in effect. A version that is not in effect is a 404 `not_found`.
   */
  getDocument(key: string, opts?: DocumentOptions): Promise<ClientDocument>
  /** The document's public web page, or null when its public link is off or the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL. */
  documentUrl(key: string): Promise<string | null>
  /**
   * Shows the document in the SDK's reader and, once it is on screen, adds
   * the key to `openedDocuments`. Needs a `<DocumentReader client={client} />`
   * mounted. Resolves when the reader closes; rejects when the fetch fails or
   * no reader is mounted.
   */
  openDocument(key: string, opts?: DocumentOptions): Promise<void>
  /** Keys of the documents opened in a reader with this client object, in the order first opened. */
  readonly openedDocuments: readonly string[]
  /** Notes that the customer opened a document. `openDocument` calls it; call it yourself only from your own reader. */
  markDocumentOpened(key: string): void
  /** Forgets the opened documents, for example when another person signs in on the same client. */
  resetOpenedDocuments(): void
  /**
   * Records acceptance of the gate's pending contracts and notices by a press
   * of a purchase button (clickwrap), with `opened_documents` from
   * `openedDocuments`. With nothing to accept it sends nothing and returns an
   * empty receipt. Throws `ConsentRequiresExplicitError` before sending when
   * the gate also has pending consent documents.
   */
  recordClickwrap(gate: GateResult, opts: ClickwrapOptions): Promise<Receipt>
}

/**
 * Shows a document and resolves when it is closed. It calls `shown` once the
 * document is on screen. `<DocumentReader>` is one; see `attachDocumentReader`.
 */
export interface DocumentReaderHost {
  (doc: ClientDocument, shown: () => void): Promise<void>
  /**
   * Optional: called when `openDocument` starts fetching, so the reader can
   * show its loading state. It returns a function that is called once the
   * fetch ends: with the error when it failed (`retry` opens the document
   * again), without one when it succeeded, just before the host is called
   * with the document.
   */
  loading?: (key: string, retry: () => void) => (error?: unknown) => void
}

const readers = new WeakMap<BrowserClient, DocumentReaderHost[]>()

/**
 * Makes `host` the reader that `client.openDocument` shows documents in, until
 * the returned function is called. The last one attached is used.
 * `<DocumentReader>` calls it; call it yourself only for a reader of your own.
 */
export function attachDocumentReader(client: BrowserClient, host: DocumentReaderHost): () => void {
  const list = readers.get(client) ?? []
  list.push(host)
  readers.set(client, list)
  return () => {
    const i = list.lastIndexOf(host)
    if (i >= 0) list.splice(i, 1)
  }
}

export function createBrowserClient(opts: BrowserClientOptions): BrowserClient {
  const base = opts.baseUrl.replace(/\/+$/, '')
  const timeout = opts.timeoutMs ?? 5_000
  const provider = typeof opts.token === 'function' ? opts.token : null
  let cached: string | null = provider ? null : clientToken(opts.token)
  let pending: Promise<string> | null = null
  const opened = new Set<string>()

  // The token to send. `stale` is one the server refused (401): it is
  // replaced, unless another call replaced it meanwhile. Concurrent calls
  // share one call of the token function, which has its own timeout.
  const token = (stale?: string): Promise<string> => {
    if (cached && cached !== stale) return Promise.resolve(cached)
    if (!provider) return Promise.resolve(cached!)
    pending ??= withTimeout(provider(), timeout)
      .then((t) => (cached = clientToken(t)))
      .finally(() => (pending = null))
    return pending
  }

  const once = async <T>(method: string, path: string, body: unknown, bearer: string): Promise<T> => {
    const ctrl = new AbortController()
    const timer = setTimeout(() => ctrl.abort(), timeout)
    try {
      let res: Response
      let text: string
      try {
        res = await fetch(base + path, {
          method,
          headers: { Authorization: `Bearer ${bearer}`, ...(body === undefined ? {} : { 'Content-Type': 'application/json' }) },
          body: body === undefined ? undefined : JSON.stringify(body),
          signal: ctrl.signal,
          credentials: 'omit',
          redirect: 'manual',
        })
        text = await res.text()
      } catch (e) {
        throw ctrl.signal.aborted
          ? new ConsentError(0, 'timeout', `OpenConsentry: no answer within ${timeout} ms`, undefined, { cause: e })
          : new ConsentError(0, 'network', `OpenConsentry: the request failed: ${(e as Error)?.message ?? e}`, undefined, { cause: e })
      }
      if (res.type === 'opaqueredirect' || (res.status >= 300 && res.status < 400)) {
        throw new ConsentError(res.status, 'redirect', 'OpenConsentry: the server answered with a redirect, which is never followed: check baseUrl')
      }
      if (!res.ok) throw toError(res.status, res.statusText, parse(text))
      return decode<T>(text)
    } finally {
      clearTimeout(timer)
    }
  }

  // One retry for a dropped connection, a timeout or an unavailable server,
  // and with a token function one more for an expired token (401): at most
  // three attempts. Writes carry an idempotency key, so a retry never records
  // twice.
  const request = async <T>(method: string, path: string, body?: unknown): Promise<T> => {
    let stale: string | undefined
    let refreshed = false
    let retried = false
    for (;;) {
      let bearer: string | undefined
      try {
        bearer = await token(stale)
        return await once<T>(method, path, body, bearer)
      } catch (e) {
        if (provider && bearer && !refreshed && e instanceof ConsentError && e.status === 401) {
          refreshed = true
          stale = bearer
          continue
        }
        if (retried || !retryable(e)) throw e
        retried = true
      }
    }
  }

  const record = (input: RecordInput): Promise<Receipt> => {
    const { presentation, ...rest } = input
    return request('POST', '/v1/client/consents', {
      ...rest,
      idempotency_key: input.idempotency_key ?? newKey(),
      ...(presentation ? { presentation: wirePresentation(presentation) } : {}),
    })
  }

  const getDocument = (key: string, o: DocumentOptions = {}): Promise<ClientDocument> => {
    const q = new URLSearchParams()
    if (o.version !== undefined) q.set('version', String(o.version))
    if (o.language) q.set('language', o.language)
    const qs = q.toString()
    return request('GET', `/v1/client/documents/${encodeURIComponent(key)}${qs ? `?${qs}` : ''}`)
  }

  const client: BrowserClient = {
    checkGate: (gate, o = {}) => request('POST', `/v1/client/gates/${encodeURIComponent(gate)}/check`, { language: o.language ?? '' }),
    record,
    withdraw: (input) => request('POST', '/v1/client/consents/withdraw', { ...input, idempotency_key: input.idempotency_key ?? newKey() }),
    status: () => request('GET', '/v1/client/status'),
    getDocument,
    documentUrl: async (key) => (await getDocument(key)).public_url ?? null,
    openDocument: async (key, o) => {
      const first = currentReader(client)
      if (!first) throw noReader()
      const settle = first.loading?.(key, () => void client.openDocument(key, o).catch(() => {}))
      let doc: ClientDocument
      try {
        doc = await getDocument(key, o)
      } catch (e) {
        settle?.(e)
        throw e
      }
      settle?.()
      // Looked up again after the fetch: the reader may have changed meanwhile.
      const host = currentReader(client)
      if (!host) throw noReader()
      await host(doc, () => opened.add(key))
    },
    get openedDocuments() {
      return [...opened]
    },
    markDocumentOpened: (key) => void opened.add(key),
    resetOpenedDocuments: () => opened.clear(),
    recordClickwrap: async (gate, o) => {
      const explicit = explicitDocuments(gate)
      if (explicit.length > 0) throw new ConsentRequiresExplicitError(explicit.map((d) => d.document))
      const docs = clickwrapDocuments(gate)
      if (docs.length === 0) return { events: [], replayed: false }
      return record({
        gate: gate.gate || undefined,
        language: o.language ?? (gate.language || undefined),
        decisions: docs.map((d) => ({ document: d.document, version_id: d.version_id, sha256: d.sha256, action: 'accept' })),
        idempotency_key: o.idempotencyKey,
        metadata: o.metadata,
        presentation: {
          method: 'clickwrap',
          action_label: o.actionLabel,
          surface: o.surface,
          // The server accepts only keys among the recorded documents.
          opened_documents: docs.filter((d) => opened.has(d.document)).map((d) => d.document),
        },
      })
    },
  }
  return client
}

/** True only for a successful check that answered allow. */
export function isAllowed(res: GateResult | null | undefined): res is GateResult & { decision: 'allow' } {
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

const clickwrapAllowed = (d: ConsentDocument) => d.category === 'contract' || d.category === 'notice'

/**
 * The gate's required, pending contracts and notices: the documents a
 * purchase button may accept. Name and link these next to the button.
 */
export function clickwrapDocuments(res: GateResult | null | undefined): ConsentDocument[] {
  return (res?.pending ?? []).filter(clickwrapAllowed)
}

/**
 * The gate's required, pending documents that need explicit consent (a
 * document without a category counts as consent). They can never be accepted
 * with a purchase button; show them with `ConsentGate`.
 */
export function explicitDocuments(res: GateResult | null | undefined): ConsentDocument[] {
  return (res?.pending ?? []).filter((d) => !clickwrapAllowed(d))
}

function currentReader(client: BrowserClient): DocumentReaderHost | undefined {
  const list = readers.get(client)
  return list?.[list.length - 1]
}

function noReader() {
  return new Error('OpenConsentry: openDocument needs a <DocumentReader client={client} /> mounted')
}

function wirePresentation(p: Presentation) {
  return {
    method: p.method,
    ...(p.action_label !== undefined ? { action_label: p.action_label } : {}),
    ...(p.surface !== undefined ? { surface: p.surface } : {}),
    opened_documents: p.opened_documents ?? [],
    ...(p.scrolled_documents !== undefined ? { scrolled_documents: p.scrolled_documents } : {}),
    ...(p.scroll_required !== undefined ? { scroll_required: p.scroll_required } : {}),
  }
}

function toError(status: number, statusText: string, data: any): ConsentError {
  const e = data?.error ?? {}
  const details = e.details && typeof e.details === 'object' ? (e.details as Record<string, unknown>) : undefined
  if (status === 422 && e.code === 'consent_requires_explicit') {
    const listed = Array.isArray(details?.documents) ? (details.documents as unknown[]) : []
    return new ConsentRequiresExplicitError(
      listed.filter((x): x is string => typeof x === 'string'),
      typeof e.message === 'string' ? e.message : undefined,
    )
  }
  return new ConsentError(status, e.code ?? 'http_error', e.message ?? statusText, details)
}

/** An error answer's body, read leniently: a proxy's HTML page is no error code. */
function parse(text: string): any {
  if (!text) return {}
  try {
    return JSON.parse(text)
  } catch {
    return {}
  }
}

/** A 2xx answer's body: empty is `{}`, anything else must be JSON. */
function decode<T>(text: string): T {
  if (!text) return {} as T
  try {
    return JSON.parse(text) as T
  } catch (e) {
    throw new ConsentError(0, 'bad_response', 'OpenConsentry: the answer is not JSON', undefined, { cause: e })
  }
}

/** The token, when it is a client token; never a secret key in an app. */
function clientToken(t: unknown): string {
  if (typeof t === 'string' && t.startsWith('oc_ct_')) return t
  throw new ConsentError(
    0,
    'invalid_token',
    'OpenConsentry: the token must be a client token (oc_ct_…) that your server issued. Never put a secret key (oc_live_…, oc_test_…, oc_mgmt_…) in an app.',
  )
}

/** The token function's answer, or a `timeout` ConsentError after `ms`. */
function withTimeout<T>(p: Promise<T>, ms: number): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined
  const late = new Promise<never>((_, reject) => {
    timer = setTimeout(() => reject(new ConsentError(0, 'timeout', `OpenConsentry: the token function did not answer within ${ms} ms`)), ms)
  })
  return Promise.race([p, late]).finally(() => clearTimeout(timer))
}

/**
 * Worth one more try: 502, 503 and 504, a network error or a timeout (status
 * 0). Other errors are final, including one your token function throws for
 * its own reasons; a network error inside it (fetch rejects with a TypeError)
 * is retried like the request's own.
 */
function retryable(e: unknown): boolean {
  if (e instanceof ConsentError) {
    return e.status === 502 || e.status === 503 || e.status === 504 || (e.status === 0 && (e.code === 'network' || e.code === 'timeout'))
  }
  return e instanceof TypeError
}
