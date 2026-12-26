import type { Declaration } from './placeholders'

export type Mode = 'live' | 'test'
export type Role = 'viewer' | 'editor' | 'publisher' | 'admin'

export interface User {
  id: string
  email: string
  name: string
  has_password: boolean
  is_superadmin: boolean
  sso: boolean
  disabled_at: string | null
  last_login_at: string | null
  created_at: string
}

export interface Workspace {
  id: string
  slug: string
  name: string
  default_language: string
  languages: string[]
  allowed_origins: string[]
  network_retention_days: number | null
  /** Editors may send document text to a machine translation provider. Set by an instance admin. */
  ai_translation: boolean
  /** The theme of the SDKs' consent screens; only the keys that are set. */
  appearance: Appearance
  created_at: string
  archived_at: string | null
  role?: Role
}

/** The colour tokens of one mode, each "#RRGGBB"; a missing key uses the SDK default. */
export interface ThemeColors {
  accent?: string
  accent_foreground?: string
  background?: string
  surface?: string
  text?: string
  secondary_text?: string
  border?: string
  error?: string
}

/** A workspace's appearance, as the client API returns it in `theme`. */
export interface Appearance {
  light?: ThemeColors
  dark?: ThemeColors
  /** 0 to 24 (dp, pt or px). */
  corner_radius?: number
  /** A font the app already has; never downloaded. */
  font_family?: string
}

export interface Me {
  user: User
  workspaces: Workspace[]
  csrf_token: string
  local_auth: boolean
  /** Machine translation providers configured on this server, by name only. */
  translation_providers?: TranslationProvider[]
}

export type TranslationProvider = 'deepl' | 'openai'

export interface Version {
  id: string
  document_id: string
  number: number
  status: 'draft' | 'published'
  change_summary: string
  revision: number
  effective_at: string | null
  published_at: string | null
  /** True when the version took effect more than a minute before it was published. */
  backdated: boolean
  published_by: string
  updated_by: string
  created_at: string
  updated_at: string
  languages: string[]
  /** The {{name}} placeholders of the version's texts; absent when it has none. */
  placeholders?: Declaration
}

export interface Content {
  language: string
  title: string
  body_html: string
  sha256?: string
}

/** consent: explicit consent, never clickwrap. contract and notice: may be accepted with clickwrap. */
export type Category = 'consent' | 'contract' | 'notice'

export interface Document {
  id: string
  workspace_id: string
  key: string
  name: string
  kind: string
  description: string
  category: Category
  /** When an administrator last saved the category; null while it is the default it was given. */
  category_confirmed_at: string | null
  /** The public page's absolute address; null while the public link is off. */
  public_url: string | null
  /** The document's part of the public address, /doc/{workspace}/{slug}; null until the link is first turned on. */
  public_slug: string | null
  /** Whether the public page is on. */
  public_enabled: boolean
  /** Placeholder values come only from renders a server key makes for the customer (client tokens cannot render). On by default for contracts. */
  values_from_server_only: boolean
  /** How long the evidence of a decision (filled-in text and values) is kept after the customer is erased. Frozen on each decision when recorded. */
  evidence_retention: EvidenceRetention
  created_at: string
  archived_at: string | null
}

/** "none", or years (1-100) counted from the decision, with the basis for keeping the evidence. */
export type EvidenceRetention = 'none' | { years: number; basis: string }

export interface DocumentSummary extends Document {
  current: Version | null
  draft: Version | null
  scheduled: Version | null
  gate_count: number
}

export interface VersionStats {
  version_id: string
  accepted: number
  declined: number
  withdrawn: number
  standing: number
}

export interface DocumentDetail {
  document: Document
  versions: Version[]
  current_version_id: string | null
  gates: { id: string; key: string; name: string; required: boolean }[]
  stats: VersionStats[]
  role: Role
}

export interface GateDocument {
  document_id: string
  document_key: string
  name: string
  required: boolean
  position: number
}

export interface Gate {
  id: string
  workspace_id: string
  key: string
  name: string
  description: string
  /** The reader unlocks a document's checkbox only at the end of its text. */
  require_scroll_to_end: boolean
  created_at: string
  updated_at: string
  documents: GateDocument[]
}

export interface Customer {
  id: string
  workspace_id: string
  mode: Mode
  external_id: string
  display_name: string
  email: string
  erased_at: string | null
  created_at: string
  last_seen_at: string
}

export interface CustomerRow extends Customer {
  accepted: number
  outdated: number
  declined: number
}

export interface DocumentState {
  document_id: string
  document_key: string
  document_name: string
  action: '' | 'accepted' | 'declined' | 'withdrawn'
  version_id: string | null
  version_number: number | null
  current_version: number | null
  is_current: boolean
  event_id: string | null
  decided_at: string | null
}

export interface ConsentEvent {
  /** Current display names; empty when the document or gate is gone. */
  document_name: string
  gate_name: string
  id: string
  workspace_id: string
  mode: Mode
  seq: number
  customer_id: string
  customer: string
  document_id: string
  document: string
  version_id: string
  version: number
  language: string
  sha256: string
  action: 'accepted' | 'declined' | 'withdrawn'
  gate: string
  source: 'api' | 'client' | 'import'
  /** Imported events only: the source system and the decision's id there. */
  import_system?: string
  /** The id in the source system; erased with the customer. */
  import_id?: string
  /** HMAC of the source system and id, keyed with the customer's salt: what the chain holds. */
  import_ref?: string
  /** How the decision was presented; absent on events recorded without it. */
  presentation_method?: 'explicit' | 'clickwrap'
  /** The button's words, exactly as shown (clickwrap). */
  action_label?: string
  /** Where in the app the decision was made, e.g. "paywall". */
  surface?: string
  /** Whether this event's document was opened before the decision. */
  document_opened?: boolean
  /** Whether the customer reached the end of this event's document; only when the app reported it. */
  document_scrolled_to_end?: boolean
  /** Whether the screen required reading to the end; only when the app reported it. */
  scroll_required?: boolean
  /** The same in one English sentence, as the export shows it. */
  presentation_text?: string
  /** Decisions recorded with a server render: HMACs, keyed with the event's render key, of the filled-in text's SHA-256 and of the values. */
  rendered_hash?: string
  values_hash?: string
  ip: string
  user_agent: string
  metadata: Record<string, unknown> | null
  subject_hash: string
  ip_hash: string
  ua_hash: string
  metadata_hash: string
  network_erased_at: string | null
  personal_erased_at: string | null
  occurred_at: string
  recorded_at: string
  prev_hash: string
  hash: string
  canonical: string
}

export interface ChainReport {
  /** "chain" for a full verification, "customer" for an export's check of one customer's events. */
  scope: 'chain' | 'customer'
  mode: Mode
  events: number
  head_seq: number
  head_hash: string
  ok: boolean
  first_bad_seq?: number
  problem?: string
  /** The first customer and document whose stored current state differs from the events. */
  state_customer_id?: string
  state_document?: string
  personal_checked: number
  /** Decisions recorded with a render whose stored text and values were checked against their hashes. */
  evidence_checked: number
  checked_at: string
}

export interface Stats {
  documents: number
  published_documents: number
  drafts: number
  gates: number
  customers: number
  customers_outdated: number
  events_30d: number
  accepted_30d: number
  declined_30d: number
  withdrawn_30d: number
  misconfigured_gates: number
  daily: { day: string; accepted: number; declined: number }[]
}

/** What a limited key may do on /v1, in the server's order. */
export const keyScopes = [
  'documents:list',
  'documents:render',
  'consents:write',
  'evidence:read',
  'evidence:extend',
  'customers:erase',
] as const
export type KeyScope = (typeof keyScopes)[number]

export interface ApiKey {
  id: string
  mode: Mode
  name: string
  /** app: used by applications; import: can only import past decisions; scoped: only what its scopes open. */
  purpose: 'app' | 'import' | 'scoped'
  /** A scoped key's scopes; null for the others. */
  scopes: KeyScope[] | null
  prefix: string
  created_at: string
  last_used_at: string | null
  revoked_at: string | null
}

export interface Member {
  user: User
  role: Role
  created_at: string
}

export interface AuditEntry {
  id: number
  user_email: string
  /** Who acted: a person (email), a management token (name and prefix), or the server. */
  actor?: { type: 'user' | 'token' | 'system'; email?: string; token_id?: string; token_name?: string; token_prefix?: string }
  /** Through what the change came. */
  via?: 'panel' | 'token' | 'cli' | 'api' | 'system' | string
  action: string
  target: string
  details: Record<string, unknown>
  created_at: string
}

export interface DocumentView {
  document: string
  document_id: string
  name: string
  kind: string
  category: Category
  required: boolean
  status: 'accepted' | 'missing' | 'outdated' | 'declined' | 'withdrawn'
  version_id: string
  version: number
  effective_at: string
  published_at: string
  backdated: boolean
  language: string
  title: string
  body_html?: string
  sha256: string
  accepted_version?: number
  /** The document's public page, or null while its public link is off. */
  public_url: string | null
}

export interface GateResult {
  decision: 'allow' | 'consent_required'
  gate: string
  customer: string
  mode: Mode
  language: string
  pending: DocumentView[]
  optional_pending: DocumentView[]
  documents: DocumentView[]
  theme: Appearance
  require_scroll_to_end: boolean
}
