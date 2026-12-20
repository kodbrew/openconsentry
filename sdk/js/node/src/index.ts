/**
 * Server-side client for the OpenConsentry consent API.
 *
 * The server decides. Ask a gate before the protected step and continue only
 * on an explicit allow; errors and timeouts count as "not allowed":
 *
 *   const oc = new OpenConsentry({ baseUrl, apiKey: process.env.OPENCONSENTRY_KEY! })
 *   const res = await oc.checkGate('signup', { customer: user.id }).catch(() => null)
 *   if (!isAllowed(res)) return res ? showDocuments(res.pending) : block()
 *
 * Keep the secret key on your server. For browsers, issue a short-lived token
 * with createClientToken and use @openconsentry/react.
 */

/** This SDK's version, sent in the User-Agent header. */
export const VERSION = '0.3.0'

export type Decision = 'allow' | 'consent_required'
export type DocumentStatus = 'missing' | 'outdated' | 'accepted' | 'declined' | 'withdrawn'
export type Action = 'accept' | 'decline'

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
  /** The document's public web page, or null when its public link is off or the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL. */
  public_url?: string | null
  /**
   * The version's placeholder declaration, only when it has placeholders.
   * `body_html` is then the template with `{{name}}` in it, not a text to
   * show: fill it in with `render` and show the render's `html` instead.
   */
  placeholders?: PlaceholderDeclaration
}

/** The type of a placeholder, which decides the value it takes (see `PlaceholderValue`). */
export type PlaceholderType = 'text' | 'integer' | 'money' | 'date' | 'enum'

/** One option of an enum placeholder. */
export interface PlaceholderOption {
  /** The value to send. */
  key: string
  /** The text written in its place, per language. */
  labels: Record<string, string>
}

/** One placeholder of a version's declaration. */
export interface PlaceholderItem {
  name: string
  type: PlaceholderType
  /** A required value must be sent; an optional one left out is filled in as an empty string. */
  required: boolean
  /** The value is personal data, such as a buyer's name. */
  personal: boolean
  /** What readers are shown in place of the placeholder, per language. */
  labels?: Record<string, string>
  /** A valid value of the placeholder's type, for previews. */
  example?: PlaceholderValue
  /** Text only: the longest value, in characters. */
  max_length?: number
  /** Money only: the ISO 4217 codes a value may use. */
  currencies?: string[]
  /** Money: standard. Date: long or iso. */
  display?: string
  /** Enum only: the values it takes. */
  options?: PlaceholderOption[]
}

/** A version's placeholders, as `GET /v1/documents/{key}` and gate checks return them. */
export interface PlaceholderDeclaration {
  format_version: number
  items: PlaceholderItem[]
}

/** The value of a money placeholder: an amount in minor units (kuruş, cents), not negative, and an ISO 4217 currency code. */
export interface Money {
  minor: number
  currency: string
}

/**
 * A placeholder's value, by its type:
 * - text: a string;
 * - integer: a whole number;
 * - money: a `Money`;
 * - date: a `YYYY-MM-DD` string;
 * - enum: an option's key.
 * `null` leaves an optional value out.
 */
export type PlaceholderValue = string | number | Money | null

/** The values of one render, by placeholder name. */
export type PlaceholderValues = Record<string, PlaceholderValue>

export interface RenderInput {
  /** The values, by placeholder name: at most 4 KB of JSON. */
  values: PlaceholderValues
  /** The language to fill in; the workspace default when the version has no text in it. The answer says which was used. */
  language?: string
  /** A version number that has taken effect; the version in effect by default. Only a render of the version in effect can be recorded. */
  version?: number
  /**
   * Binds the render to a customer: a decision with it must be theirs.
   * Documents whose values come only from the server (contracts, by default)
   * need it.
   */
  customer?: string
  /**
   * Sent as the Idempotency-Key header, at most 200 characters: the same key
   * and values give the same render while it can be used. Generated when
   * omitted, and reused by the SDK's own retry.
   */
  idempotencyKey?: string
}

/**
 * A document version filled in by the server. Show `html` exactly as it is,
 * byte for byte, then record the decision with `acceptingRender` or
 * `decliningRender` before `expires_at`. A render is good for one decision.
 */
export interface Render {
  render_id: string
  /** The text to show, byte for byte. */
  html: string
  /** The lowercase hex SHA-256 of `html`'s UTF-8 bytes. */
  rendered_sha256: string
  document: string
  version_id: string
  version: number
  /** The content's language, after the fallback to the workspace default. */
  language: string
  expires_at: string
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
  /** The workspace's appearance for consent screens: only the values set in the panel. Missing on an older server. */
  theme?: ServerTheme
  /**
   * The gate's setting: a document's checkbox unlocks only once the customer
   * reached the end of its text. Your screen may override it; send the rule
   * you applied as presentation.scroll_required. Missing on an older server.
   */
  require_scroll_to_end?: boolean
}

/** One mode's colours as the server sends them, each "#RRGGBB": only the keys set in the panel. */
export interface ServerThemeColors {
  accent?: string
  accent_foreground?: string
  background?: string
  surface?: string
  text?: string
  secondary_text?: string
  border?: string
  error?: string
}

/** A workspace's appearance for consent screens, as the server sends it: only the keys set in the panel, {} when none. */
export interface ServerTheme {
  light?: ServerThemeColors
  dark?: ServerThemeColors
  /** Corner radius in dp, pt or px: 0 to 24. */
  corner_radius?: number
  /** A font family the app already has. */
  font_family?: string
}

/** A decision about a document version you showed: copy `version_id` and `sha256` from it (see `accepting`). */
export interface VersionDecisionInput {
  document: string
  version_id: string
  sha256: string
  action: Action
  render_id?: undefined
}

/**
 * A decision about a server render you showed (see `acceptingRender`), for a
 * document with placeholders. `version_id` and `sha256` may be left out; when
 * sent, they must be the render's (`sha256` is then its `rendered_sha256`).
 */
export interface RenderDecisionInput {
  document: string
  render_id: string
  action: Action
  version_id?: string
  sha256?: string
}

export type DecisionInput = VersionDecisionInput | RenderDecisionInput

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
  /**
   * Keys of the opened documents whose end the customer reached in the
   * reader; each must also be in opened_documents. Leave it out when your
   * screen does not track scrolling; [] means none was read to the end.
   */
  scrolled_documents?: string[]
  /**
   * Whether the screen required reading to the end before accepting (the
   * gate's require_scroll_to_end or your override). The server records it;
   * it does not enforce it.
   */
  scroll_required?: boolean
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
  /**
   * How the decisions were asked for. Without it, none is sent. With
   * method clickwrap, every decision must be accept and every document a
   * contract or notice (422 consent_requires_explicit otherwise).
   */
  presentation?: Presentation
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
  /** Only on events recorded with a presentation. */
  presentation_method?: 'explicit' | 'clickwrap'
  action_label?: string
  surface?: string
  /** Whether this event's document was among the presentation's opened_documents. */
  document_opened?: boolean
  /** Only when the request listed scrolled_documents: whether this event's document was among them. */
  document_scrolled_to_end?: boolean
  /** Only when the request sent it: whether the screen required reading to the end. */
  scroll_required?: boolean
  /** The presentation in one sentence, for display. */
  presentation_text?: string
  /** Imported events only: the source system, the HMAC of the system and source id held by the chain, and the source id (empty once the customer is erased). */
  import_system?: string
  import_ref?: string
  import_id?: string
  occurred_at: string
  recorded_at: string
  prev_hash: string
  hash: string
  /** The event's fixed-order JSON; hash is its SHA-256. */
  canonical: string
  /** HMACs of the personal fields, which the chain covers instead of the values. */
  subject_hash: string
  ip_hash: string
  ua_hash: string
  metadata_hash: string
  /** When the network data (IP, user agent) and the other personal data were erased; null until then. */
  network_erased_at: string | null
  personal_erased_at: string | null
  /** Only on decisions recorded with a server render. */
  rendered_hash?: string
  values_hash?: string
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

/** A customer's evidence bundle (`exportCustomer`), for an audit or a data request. */
export interface CustomerExport {
  format: string
  generated_at: string
  workspace: Record<string, unknown>
  mode: 'live' | 'test'
  customer: Customer
  /** The HMAC key of this customer's personal fields, to check the hashes in `events`. */
  customer_salt: string
  current_state: DocumentState[]
  events: ConsentEvent[]
  /** The texts of the versions the events are about. */
  versions: Record<string, unknown>[]
  /** Every published version of those documents, to work out which was in effect when. */
  version_history: Record<string, unknown>[]
  /** The filled-in text of each decision recorded with a server render. */
  evidence: Record<string, unknown>[]
  /** The hash chain's verification. */
  chain: Record<string, unknown>
  verification: string[]
}

/**
 * Every error of the client. `status` is the HTTP status of the server's
 * answer, and `code` its error code (`http_error` when the body has none).
 * Without an answer `status` is 0 and `code` says why:
 * - `network`: the request failed (DNS, refused or dropped connection);
 * - `timeout`: no answer within `timeoutMs`;
 * - `bad_response`: a 2xx answer whose body is not JSON.
 * A redirect is never followed: it is the 3xx status with code `redirect`.
 * Network errors and timeouts are retried once before they are thrown.
 */
export class OpenConsentryError extends Error {
  /**
   * For 429 rate_limited and 503: the seconds to wait before trying again,
   * from the Retry-After header, when the server sent one.
   */
  readonly retryAfter?: number

  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly details?: Record<string, unknown>,
    options?: { cause?: unknown; retryAfter?: number },
  ) {
    super(message, options)
    this.name = 'OpenConsentryError'
    if (options?.retryAfter !== undefined) this.retryAfter = options.retryAfter
  }
}

/** A value of a render request that does not fit its placeholder, as `PlaceholderError.invalid` lists it. */
export interface InvalidPlaceholder {
  name: string
  /** For example not_money, not_date, not_option, too_long or out_of_range. */
  reason: string
}

/**
 * 400 placeholder_missing, placeholder_unknown or placeholder_invalid: the
 * values of a render do not fit the version's declaration. Every problem is
 * listed, whichever code is reported, and nothing was rendered.
 * placeholder_unknown without names means the version has no placeholders:
 * show its text and record it with `accepting` (from `render`, or from
 * `record` with a `render_id`).
 */
export class PlaceholderError extends OpenConsentryError {
  /** Names of required values that were not sent. */
  readonly missing: string[]
  /** Keys that the version does not declare. */
  readonly unknown: string[]
  /** Values of the wrong type or format. */
  readonly invalid: InvalidPlaceholder[]

  constructor(code: 'placeholder_missing' | 'placeholder_unknown' | 'placeholder_invalid', message: string, details: Record<string, unknown> = {}) {
    super(400, code, message, details)
    this.name = 'PlaceholderError'
    this.missing = strings(details.missing)
    this.unknown = strings(details.unknown)
    this.invalid = (Array.isArray(details.invalid) ? (details.invalid as unknown[]) : []).flatMap((x) => {
      const o = x as { name?: unknown; reason?: unknown } | null
      return o && typeof o.name === 'string' && typeof o.reason === 'string' ? [{ name: o.name, reason: o.reason }] : []
    })
  }
}

/**
 * 422 consent_requires_explicit: a clickwrap presentation included documents
 * that need explicit consent. Nothing was recorded. Ask for `documents` with
 * an explicit choice.
 */
export class ConsentRequiresExplicitError extends OpenConsentryError {
  constructor(
    /** Keys of the documents that need explicit consent. */
    readonly documents: string[],
    message = `${documents.join(', ')} need explicit consent and cannot be accepted with a purchase button`,
  ) {
    super(422, 'consent_requires_explicit', message, { documents })
    this.name = 'ConsentRequiresExplicitError'
  }
}

/**
 * True only for a successful check that answered allow. It narrows `res`: to
 * an allowed result when true, and to `GateResult | null | undefined` when
 * false, so `res.pending` needs a check for `null` (a failed check) first.
 */
export function isAllowed(res: GateResult | null | undefined): res is GateResult & { decision: 'allow' } {
  return !!res && res.decision === 'allow'
}

/** An accept decision for a document you showed. */
export function accepting(d: ConsentDocument): VersionDecisionInput {
  return { document: d.document, version_id: d.version_id, sha256: d.sha256, action: 'accept' }
}

/** A decline decision for a document you showed. */
export function declining(d: ConsentDocument): VersionDecisionInput {
  return { document: d.document, version_id: d.version_id, sha256: d.sha256, action: 'decline' }
}

/** An accept decision for a server render you showed. */
export function acceptingRender(r: Render): RenderDecisionInput {
  return { document: r.document, render_id: r.render_id, action: 'accept' }
}

/** A decline decision for a server render you showed. */
export function decliningRender(r: Render): RenderDecisionInput {
  return { document: r.document, render_id: r.render_id, action: 'decline' }
}

export interface Options {
  /** For example https://consent.example.com */
  baseUrl: string
  /** oc_live_… or oc_test_… */
  apiKey: string
  /** Timeout per attempt in milliseconds (default 5 000). A failed attempt is retried once. */
  timeoutMs?: number
  /**
   * Replaces the global fetch, for example in tests. It is called as a plain
   * function, and must honour `redirect: 'manual'` (return the 3xx instead of
   * following it), or the secret key goes to the redirect's target.
   */
  fetch?: typeof fetch
}

export class OpenConsentry {
  private readonly base: string
  private readonly key: string
  private readonly timeout: number
  private readonly fetcher: typeof fetch

  constructor(opts: Options) {
    // The secret key can do everything in the workspace: it must never reach a browser.
    const g = globalThis as { window?: unknown; document?: unknown }
    if (typeof g.window !== 'undefined' && typeof g.document !== 'undefined') {
      throw new Error(
        'OpenConsentry: @openconsentry/node holds your secret key and runs on your server only. In a browser, use @openconsentry/react with a client token.',
      )
    }
    if (!opts.apiKey) throw new Error('OpenConsentry: apiKey is required')
    let url: URL | undefined
    try {
      url = new URL(opts.baseUrl)
    } catch {
      // reported below
    }
    if (!url || (url.protocol !== 'https:' && url.protocol !== 'http:')) {
      throw new Error(`OpenConsentry: baseUrl must be an http(s) URL, such as https://consent.example.com`)
    }
    this.base = opts.baseUrl.replace(/\/+$/, '')
    this.key = opts.apiKey
    this.timeout = opts.timeoutMs ?? 5_000
    // Called without this: some runtimes' fetch throws "Illegal invocation" when called as a method of another object.
    const f = opts.fetch ?? globalThis.fetch
    this.fetcher = (input, init) => f.call(globalThis, input, init)
  }

  /** Asks whether the customer may pass the gate. */
  checkGate(gate: string, input: { customer: string; language?: string }): Promise<GateResult> {
    return this.request('POST', `/v1/gates/${enc(gate)}/check`, input)
  }

  /** Records the customer's decisions as evidence. */
  record(input: RecordInput): Promise<Receipt> {
    const { presentation, ...rest } = input
    return this.request('POST', '/v1/consents', {
      ...rest,
      idempotency_key: input.idempotency_key ?? newKey(),
      ...(presentation ? { presentation: wirePresentation(presentation) } : {}),
    })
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

  /**
   * Removes the customer's personal data; decisions stay as unlinked evidence.
   * Cannot be undone. When the first attempt got no answer (a network error or
   * a timeout, not a 502/503/504) and the retry gets 404 not_found, the first
   * one erased the customer, and this resolves.
   */
  async eraseCustomer(id: string): Promise<void> {
    await this.request('DELETE', `/v1/customers/${enc(id)}`)
  }

  /** Every decision the customer made, oldest first. */
  async customerEvents(id: string): Promise<ConsentEvent[]> {
    return (await this.request<{ events: ConsentEvent[] }>('GET', `/v1/customers/${enc(id)}/events`)).events
  }

  /** The customer's evidence bundle with chain verification, for an audit or data request. */
  exportCustomer(id: string): Promise<CustomerExport> {
    return this.request('GET', `/v1/customers/${enc(id)}/export`)
  }

  /** A short-lived token that lets a browser act for this customer only. */
  createClientToken(customer: string): Promise<ClientToken> {
    return this.request('POST', '/v1/client-tokens', { customer })
  }

  /**
   * Imports past decisions (needs a key created for import). At most 1000
   * events per call; re-sending the same ids stores nothing new. A large
   * batch can take longer than `timeoutMs`: send smaller batches, or use a
   * client with a longer timeout for imports. A retry while the server is
   * still importing the batch answers 409 import_in_progress; send it again
   * later.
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

  /**
   * Fills a document version's placeholders in with `values`, stores the
   * result and returns it. Show its `html` byte for byte, then record the
   * customer's decision with `acceptingRender(render)` or
   * `decliningRender(render)`. A version without placeholders is 400
   * placeholder_unknown; values that do not fit throw `PlaceholderError`.
   */
  render(key: string, input: RenderInput): Promise<Render> {
    const { values, language, version, customer, idempotencyKey } = input
    return this.request(
      'POST',
      `/v1/documents/${enc(key)}/render`,
      {
        values: values ?? {},
        ...(language ? { language } : {}),
        ...(version !== undefined ? { version } : {}),
        ...(customer ? { customer } : {}),
      },
      { 'Idempotency-Key': idempotencyKey || newKey() },
    )
  }

  private async request<T>(method: string, path: string, body?: unknown, headers?: Record<string, string>): Promise<T> {
    try {
      return await this.once<T>(method, path, body, headers)
    } catch (e) {
      // One retry for a dropped connection, a timeout or an unavailable server.
      // Writes carry an idempotency key, so a retry never records twice.
      if (!retryable(e)) throw e
      // After a 502, 503 or 504 the server answered; only "no answer" may hide a done DELETE.
      const noAnswer = e instanceof OpenConsentryError && e.status === 0
      try {
        return await this.once<T>(method, path, body, headers)
      } catch (e2) {
        // A DELETE whose first attempt got no answer may have been done: a 404 now means it is gone.
        if (method === 'DELETE' && noAnswer && e2 instanceof OpenConsentryError && e2.status === 404 && e2.code === 'not_found') return undefined as T
        throw e2
      }
    }
  }

  private async once<T>(method: string, path: string, body?: unknown, extra?: Record<string, string>): Promise<T> {
    const ctrl = new AbortController()
    const timer = setTimeout(() => ctrl.abort(), this.timeout)
    try {
      let res: Response
      let text: string
      try {
        res = await this.fetcher(this.base + path, {
          method,
          headers: {
            Authorization: `Bearer ${this.key}`,
            Accept: 'application/json',
            'User-Agent': `openconsentry-node/${VERSION}`,
            ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
            ...extra,
          },
          body: body === undefined ? undefined : JSON.stringify(body),
          signal: ctrl.signal,
          // The API never redirects; following one would send the secret key to another URL.
          redirect: 'manual',
        })
        text = await res.text()
      } catch (e) {
        throw ctrl.signal.aborted
          ? new OpenConsentryError(0, 'timeout', `OpenConsentry: no answer within ${this.timeout} ms`, undefined, { cause: e })
          : new OpenConsentryError(0, 'network', `OpenConsentry: the request failed: ${(e as Error)?.message ?? e}`, undefined, { cause: e })
      }
      if (res.type === 'opaqueredirect' || (res.status >= 300 && res.status < 400)) {
        throw new OpenConsentryError(res.status, 'redirect', 'OpenConsentry: the server answered with a redirect, which is never followed: check baseUrl')
      }
      if (!res.ok) throw toError(res.status, res.statusText, parse(text), retryAfter(res.headers.get('Retry-After')))
      if (!text) return {} as T
      try {
        return JSON.parse(text) as T
      } catch (e) {
        throw new OpenConsentryError(0, 'bad_response', 'OpenConsentry: the answer is not JSON', undefined, { cause: e })
      }
    } finally {
      clearTimeout(timer)
    }
  }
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

function toError(status: number, statusText: string, data: any, wait?: number): OpenConsentryError {
  const e = data?.error ?? {}
  const details = e.details && typeof e.details === 'object' ? (e.details as Record<string, unknown>) : undefined
  if (status === 400 && (e.code === 'placeholder_missing' || e.code === 'placeholder_unknown' || e.code === 'placeholder_invalid')) {
    return new PlaceholderError(e.code, typeof e.message === 'string' ? e.message : statusText, details)
  }
  if (status === 422 && e.code === 'consent_requires_explicit') {
    const listed = Array.isArray(details?.documents) ? (details.documents as unknown[]) : []
    return new ConsentRequiresExplicitError(
      listed.filter((x): x is string => typeof x === 'string'),
      typeof e.message === 'string' ? e.message : undefined,
    )
  }
  return new OpenConsentryError(status, e.code ?? 'http_error', e.message ?? statusText, details, wait === undefined ? undefined : { retryAfter: wait })
}

/** Retry-After in seconds, from delay-seconds or an HTTP date; undefined when missing or unreadable. */
function retryAfter(h: string | null): number | undefined {
  if (!h) return undefined
  const v = h.trim()
  if (/^\d+$/.test(v)) return Number(v)
  const at = Date.parse(v)
  return Number.isNaN(at) ? undefined : Math.max(0, Math.ceil((at - Date.now()) / 1000))
}

function strings(v: unknown): string[] {
  return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []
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

/** 502, 503 and 504, and no answer at all (a network error or a timeout). */
function retryable(e: unknown): boolean {
  if (!(e instanceof OpenConsentryError)) return false
  return e.status === 502 || e.status === 503 || e.status === 504 || (e.status === 0 && (e.code === 'network' || e.code === 'timeout'))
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
