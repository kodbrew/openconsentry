// Management tokens (oc_mgmt_…): scopes, role presets and status, kept free
// of React so the rules can be tested on their own. They mirror the server's
// rules in internal/store/mgmt.go; the server checks them again.

import { del } from './api'
import type { Role } from './types'

export type Scope =
  | 'read'
  | 'documents:write'
  | 'documents:publish'
  | 'gates:write'
  | 'appearance:write'
  | 'evidence:verify'
  | 'keys:write'
  | 'settings:write'
  | 'audit:read'
  | 'workspaces:write'

/** Every scope, in the server's order (store.AllScopes). */
export const allScopes: Scope[] = [
  'read',
  'documents:write',
  'documents:publish',
  'gates:write',
  'appearance:write',
  'evidence:verify',
  'keys:write',
  'settings:write',
  'audit:read',
  'workspaces:write',
]

/** The lowest workspace role that has each scope; workspaces:write is for instance administrators only. */
export const scopeRole: Record<Scope, Role | 'superadmin'> = {
  read: 'viewer',
  'documents:write': 'editor',
  'documents:publish': 'publisher',
  'gates:write': 'publisher',
  'appearance:write': 'publisher',
  'evidence:verify': 'publisher',
  'keys:write': 'admin',
  'settings:write': 'admin',
  'audit:read': 'admin',
  'workspaces:write': 'superadmin',
}

const rank: Record<Role, number> = { viewer: 1, editor: 2, publisher: 3, admin: 4 }

/** A workspace token or an instance token. */
export type TokenKind = 'workspace' | 'instance'

/**
 * The scopes the signed-in person may hand to a new token, as the server's
 * store.RoleScopes: an instance administrator any scope on an instance
 * token; a workspace member at most the scopes of their role, never
 * workspaces:write.
 */
export function allowedScopes(kind: TokenKind, role?: Role): Scope[] {
  if (kind === 'instance') return [...allScopes]
  return allScopes.filter((s) => {
    const need = scopeRole[s]
    return need !== 'superadmin' && !!role && rank[role] >= rank[need]
  })
}

/** Presets fill the scope checkboxes; "instance" is offered on instance tokens only. */
export type Preset = Role | 'instance'

export function presetsFor(kind: TokenKind): Preset[] {
  return kind === 'instance' ? ['viewer', 'editor', 'publisher', 'admin', 'instance'] : ['viewer', 'editor', 'publisher', 'admin']
}

/** The scopes of a preset: those of the panel role with the same name; "instance" is every scope. */
export function presetScopes(preset: Preset): Scope[] {
  if (preset === 'instance') return [...allScopes]
  return allScopes.filter((s) => {
    const need = scopeRole[s]
    return need !== 'superadmin' && rank[preset] >= rank[need]
  })
}

/** The preset whose scopes are exactly these, or null for a custom selection. */
export function presetOf(scopes: readonly Scope[], kind: TokenKind): Preset | null {
  const set = new Set(scopes)
  for (const p of presetsFor(kind)) {
    const ps = presetScopes(p)
    if (ps.length === set.size && ps.every((s) => set.has(s))) return p
  }
  return null
}

/** Sorts scopes in the server's order and drops duplicates. */
export function sortScopes(scopes: Iterable<Scope>): Scope[] {
  const set = new Set(scopes)
  return allScopes.filter((s) => set.has(s))
}

export interface MgmtToken {
  id: string
  workspace_id: string | null
  name: string
  prefix: string
  scopes: Scope[]
  created_by_user: string | null
  /** Empty when no person created it (the command line) or the account is gone. */
  created_by_email: string
  created_via: 'panel' | 'token' | 'cli' | string
  created_at: string
  expires_at: string | null
  last_used_at: string | null
  revoked_at: string | null
}

export type TokenStatus = 'active' | 'expired' | 'revoked'

export function tokenStatus(t: Pick<MgmtToken, 'expires_at' | 'revoked_at'>, now: number = Date.now()): TokenStatus {
  if (t.revoked_at) return 'revoked'
  if (t.expires_at && new Date(t.expires_at).getTime() <= now) return 'expired'
  return 'active'
}

/** Expiry choices in the create dialog. There is no default expiry: "never" is a choice like the others. */
export type ExpiryChoice = 'never' | '30d' | '90d' | '365d' | 'date'

const days: Record<Exclude<ExpiryChoice, 'never' | 'date'>, number> = { '30d': 30, '90d': 90, '365d': 365 }

/**
 * The expires_at to send for a choice, or null for none. A chosen date
 * (YYYY-MM-DD) expires at the end of that day, local time. Returns
 * undefined for a date that is missing, malformed or not in the future.
 */
export function expiresAt(choice: ExpiryChoice, date: string, now: number = Date.now()): string | null | undefined {
  if (choice === 'never') return null
  if (choice === 'date') {
    const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date)
    if (!m) return undefined
    const end = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]), 23, 59, 59)
    if (Number.isNaN(end.getTime()) || end.getTime() <= now) return undefined
    return end.toISOString()
  }
  return new Date(now + days[choice] * 86400_000).toISOString()
}

/** Where a kind of token lives: /api/v1/tokens, or under its workspace. */
export function tokensPath(kind: TokenKind, slug?: string): string {
  return kind === 'instance' ? '/api/v1/tokens' : `/api/v1/workspaces/${encodeURIComponent(slug ?? '')}/tokens`
}

/** Revokes a token. Tokens are never deleted, only revoked, so the audit log keeps pointing at them. */
export function revokeToken(kind: TokenKind, id: string, slug?: string) {
  return del<{ ok: boolean }>(`${tokensPath(kind, slug)}/${encodeURIComponent(id)}`)
}

/**
 * The create dialog's two steps. The secret lives only in the "shown" step;
 * closing the dialog returns to the empty form, so nothing keeps it.
 */
export type CreateStep = { step: 'form' } | { step: 'shown'; secret: string; token: MgmtToken }

export type CreateAction = { type: 'created'; secret: string; token: MgmtToken } | { type: 'closed' }

export function createStep(_: CreateStep, a: CreateAction): CreateStep {
  return a.type === 'created' ? { step: 'shown', secret: a.secret, token: a.token } : { step: 'form' }
}
