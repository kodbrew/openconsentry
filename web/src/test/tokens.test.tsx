import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { setCsrf } from '@/lib/api'
import { I18nProvider, useI18n, type Locale, type PluralKey } from '@/i18n'
import {
  allowedScopes,
  createStep,
  expiresAt,
  overlapEnd,
  overlapValue,
  presetOf,
  presetScopes,
  revokeToken,
  rotatedName,
  rotateToken,
  tokenStatus,
  type MgmtToken,
  type Rotated,
} from '@/lib/tokens'
import {
  emptyForm,
  emptyRotateForm,
  formerAdmins,
  RotatedSecret,
  RotateFields,
  TokenFields,
  TokenSecret,
  TokenTable,
  type RotateForm,
} from '@/components/tokens'
import { tr } from '@/i18n/tr'
import { auditActor, ViaLabel } from '@/routes/team'
import { en } from '@/i18n/en'
import type { User } from '@/lib/types'

const html = (node: ReactNode, locale: Locale = 'en') => renderToStaticMarkup(<I18nProvider locale={locale}>{node}</I18nProvider>)

const now = Date.parse('2026-12-18T12:00:00Z')

const token = (p: Partial<MgmtToken> = {}): MgmtToken => ({
  id: '00000000-0000-4000-8000-000000000001',
  workspace_id: null,
  name: 'provisioner',
  prefix: 'oc_mgmt_aaaaaa',
  scopes: ['read', 'documents:write'],
  created_by_user: '00000000-0000-4000-8000-0000000000aa',
  created_by_email: 'owner@example.org',
  created_via: 'panel',
  created_at: '2026-12-01T09:00:00Z',
  expires_at: null,
  last_used_at: null,
  revoked_at: null,
  ...p,
})

describe('scope presets', () => {
  it('fills the scopes of the panel role with the same name', () => {
    expect(presetScopes('viewer')).toEqual(['read'])
    expect(presetScopes('editor')).toEqual(['read', 'documents:write'])
    expect(presetScopes('publisher')).toEqual([
      'read',
      'documents:write',
      'documents:publish',
      'gates:write',
      'appearance:write',
      'evidence:verify',
    ])
    expect(presetScopes('admin')).toEqual([
      'read',
      'documents:write',
      'documents:publish',
      'gates:write',
      'appearance:write',
      'evidence:verify',
      'keys:write',
      'settings:write',
      'audit:read',
    ])
    expect(presetScopes('instance')).toContain('workspaces:write')
  })

  it('never offers workspaces:write on a workspace token', () => {
    expect(allowedScopes('workspace', 'admin')).not.toContain('workspaces:write')
    expect(allowedScopes('workspace', 'admin')).toEqual(presetScopes('admin'))
    expect(allowedScopes('instance')).toContain('workspaces:write')
  })

  it('offers a person at most the scopes of their role, as the server does', () => {
    expect(allowedScopes('workspace', 'editor')).toEqual(['read', 'documents:write'])
    expect(allowedScopes('workspace')).toEqual([])
  })

  it('recognises a preset from its scopes, in any order, and a custom choice', () => {
    expect(presetOf(['documents:write', 'read'], 'workspace')).toBe('editor')
    expect(presetOf(['read', 'keys:write'], 'workspace')).toBeNull()
    expect(presetOf(presetScopes('instance'), 'instance')).toBe('instance')
    expect(presetOf(presetScopes('instance'), 'workspace')).toBeNull()
  })
})

describe('expiry', () => {
  it('has no default expiry', () => {
    expect(emptyForm('workspace', 'admin').expiry).toBe('never')
    expect(expiresAt('never', '', now)).toBeNull()
  })

  it('turns a choice into a time in the future', () => {
    expect(expiresAt('90d', '', now)).toBe('2027-03-18T12:00:00.000Z')
    expect(Date.parse(expiresAt('date', '2027-01-31', now)!)).toBeGreaterThan(now)
    expect(expiresAt('date', '2026-12-01', now)).toBeUndefined()
    expect(expiresAt('date', '', now)).toBeUndefined()
  })

  it('shows a note on the no-expiry choice', () => {
    const view = (expiry: 'never' | '30d') =>
      html(<TokenFields id="f" kind="workspace" role="admin" form={{ ...emptyForm('workspace', 'admin'), expiry }} onChange={() => {}} onSubmit={() => {}} />)
    expect(view('never')).toContain(en['tokens.expiryNeverNote'])
    expect(view('30d')).not.toContain(en['tokens.expiryNeverNote'])
  })
})

describe('create form', () => {
  it('lists only the scopes the token kind allows, checked as the preset says', () => {
    const ws = html(<TokenFields id="f" kind="workspace" role="admin" form={{ ...emptyForm('workspace', 'admin'), scopes: presetScopes('editor') }} onChange={() => {}} onSubmit={() => {}} />)
    expect(ws).not.toContain('workspaces:write')
    expect(ws.match(/type="checkbox"/g)).toHaveLength(9)
    expect(ws.match(/type="checkbox" class="[^"]*" checked=""/g)).toHaveLength(2)
    expect(ws).toMatch(/role="radio" aria-checked="true"[^>]*>Editor</)
    const inst = html(<TokenFields id="f" kind="instance" form={emptyForm('instance')} onChange={() => {}} onSubmit={() => {}} />)
    expect(inst).toContain('workspaces:write')
    expect(inst.match(/type="checkbox"/g)).toHaveLength(10)
    expect(inst).toContain('Instance admin')
  })

  it('warns about keys:write', () => {
    const v = html(<TokenFields id="f" kind="workspace" role="admin" form={{ ...emptyForm('workspace', 'admin'), scopes: presetScopes('admin') }} onChange={() => {}} onSubmit={() => {}} />)
    expect(v).toContain(en['tokens.keysWarning'])
    // The keys:write row is marked in amber, like its badge in the list.
    expect(v).toMatch(/bg-amber-wash[^>]*><input[^>]*>(<[^>]*>)*<code class="[^"]*text-amber[^"]*">keys:write</)
  })

  it('keeps every checkbox its full size when the description wraps', () => {
    const v = html(<TokenFields id="f" kind="workspace" role="admin" form={emptyForm('workspace', 'admin')} onChange={() => {}} onSubmit={() => {}} />)
    for (const m of v.match(/type="checkbox" class="[^"]*"/g) ?? []) expect(m).toContain('shrink-0')
  })
})

describe('show once', () => {
  const secret = 'oc_mgmt_' + 'x'.repeat(43)

  it('shows the secret with a copy button and says it will not be shown again', () => {
    const v = html(<TokenSecret secret={secret} token={token()} />)
    expect(v).toContain(secret)
    expect(v).toContain('aria-label="Copy"')
    expect(v).toContain('You won’t see this token again')
    expect(html(<TokenSecret secret={secret} token={token()} />, 'tr')).toContain('bir daha göremezsiniz')
  })

  it('forgets the secret when the dialog closes', () => {
    const shown = createStep({ step: 'form' }, { type: 'created', secret, token: token() })
    expect(shown).toMatchObject({ step: 'shown', secret })
    const closed = createStep(shown, { type: 'closed' })
    expect(closed).toEqual({ step: 'form' })
    expect(JSON.stringify(closed)).not.toContain('oc_mgmt_')
  })

  it('never shows a secret in the list, only the prefix', () => {
    const v = html(<TokenTable tokens={[token()]} onRevoke={() => {}} now={now} />)
    expect(v).toContain('oc_mgmt_aaaaaa…')
    expect(v).not.toContain(secret)
  })
})

describe('token list', () => {
  it('shows creator, last use, expiry and status', () => {
    const v = html(
      <TokenTable
        now={now}
        onRevoke={() => {}}
        tokens={[
          token(),
          token({ id: '2', name: 'nightly', created_via: 'cli', created_by_user: null, created_by_email: '', expires_at: '2026-12-10T00:00:00Z' }),
          token({ id: '3', name: 'old', revoked_at: '2026-12-05T00:00:00Z' }),
        ]}
      />,
    )
    // Each token is rendered twice: as a card (narrow screens) and as a table row.
    expect(v).toContain('md:hidden')
    expect(v).toContain('hidden md:block')
    expect(v).toContain('owner@example.org')
    expect(v).toContain('>CLI<')
    // "Never" is for last use only; no expiry has its own words.
    expect(v.match(/>Never</g)).toHaveLength(6)
    expect(v.match(/>No expiry</g)).toHaveLength(4)
    expect(v.match(/>Active</g)).toHaveLength(2)
    expect(v.match(/>Expired</g)).toHaveLength(2)
    expect(v.match(/>Revoked</g)).toHaveLength(2)
    // Active and expired tokens can be revoked; a revoked one cannot.
    expect(v.match(/>Revoke</g)).toHaveLength(4)
    // Dates do not wrap.
    expect(v).toMatch(/whitespace-nowrap[^"]*">10 Dec 2026</)
  })

  it('tells the status', () => {
    expect(tokenStatus(token(), now)).toBe('active')
    expect(tokenStatus(token({ expires_at: '2026-12-18T12:00:00Z' }), now)).toBe('expired')
    expect(tokenStatus(token({ expires_at: '2026-12-18T12:00:00Z', revoked_at: '2026-12-01T00:00:00Z' }), now)).toBe('revoked')
  })

  it('marks instance tokens whose creator is no longer an instance admin', () => {
    const users = [
      { id: 'a', is_superadmin: true, disabled_at: null },
      { id: 'b', is_superadmin: false, disabled_at: null },
    ] as User[]
    const notAdmin = formerAdmins(users)
    expect(notAdmin('a')).toBe(false)
    expect(notAdmin('b')).toBe(true)
    expect(notAdmin('gone')).toBe(true)
    const v = (by: string) => html(<TokenTable now={now} onRevoke={() => {}} notAdmin={notAdmin} tokens={[token({ created_by_user: by })]} />)
    expect(v('b')).toContain(en['tokens.creatorNotAdmin'])
    expect(v('a')).not.toContain(en['tokens.creatorNotAdmin'])
  })
})

describe('revoke', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('sends DELETE to the token, with the CSRF token', async () => {
    const fetch = vi.fn(async () => new Response('{"ok":true}', { status: 200 }))
    vi.stubGlobal('fetch', fetch)
    setCsrf('csrf-1')
    await revokeToken('workspace', 'tok-1', 'shop')
    await revokeToken('instance', 'tok-2')
    expect(fetch).toHaveBeenCalledTimes(2)
    const calls = fetch.mock.calls as unknown as [string, RequestInit][]
    expect(calls[0][0]).toBe('/api/v1/workspaces/shop/tokens/tok-1')
    expect(calls[0][1].method).toBe('DELETE')
    expect((calls[0][1].headers as Record<string, string>)['X-CSRF-Token']).toBe('csrf-1')
    expect(calls[1][0]).toBe('/api/v1/tokens/tok-2')
  })

  it('passes the server refusal on', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{"error":{"code":"not_found","message":"token not found"}}', { status: 404 })))
    await expect(revokeToken('workspace', 'x', 'shop')).rejects.toMatchObject({ status: 404, code: 'not_found' })
  })
})

describe('audit actor', () => {
  it('names a person, a token or the system', () => {
    const t = (k: string, v?: Record<string, string>) => (k === 'audit.actorToken' ? `token: ${v!.name} (${v!.prefix})` : k)
    expect(auditActor({ user_email: 'a@example.org', actor: { type: 'user', email: 'a@example.org' } }, t)).toBe('a@example.org')
    expect(auditActor({ user_email: '', actor: { type: 'token', token_name: 'provisioner', token_prefix: 'oc_mgmt_aaaaaa' } }, t)).toBe(
      'token: provisioner (oc_mgmt_aaaaaa…)',
    )
    expect(auditActor({ user_email: '', actor: { type: 'system' } }, t)).toBe('team.system')
  })

  it('labels the channel', () => {
    expect(html(<ViaLabel via="cli" />)).toContain('CLI')
    expect(html(<ViaLabel via="token" />, 'tr')).toContain('token')
  })
})

describe('plural messages', () => {
  const Count = ({ k, n }: { k: PluralKey; n: number }) => <>{useI18n().tn(k, n)}</>

  it('uses the singular for one and the plural otherwise', () => {
    expect(html(<Count k="tokens.memberReview" n={1} />)).toContain('created 1 management token that still works')
    expect(html(<Count k="tokens.memberReview" n={2} />)).toContain('created 2 management tokens that still work')
    expect(html(<Count k="tokens.memberReview" n={0} />)).toContain('created 0 management tokens')
    expect(html(<Count k="team.keysReview" n={1} />)).toContain('created 1 API key that still works')
    expect(html(<Count k="team.keysReview" n={3} />)).toContain('created 3 API keys that still work')
    expect(html(<Count k="team.createdReview" n={1} />)).toContain('created 1 account that is still a member')
    expect(html(<Count k="team.createdReview" n={4} />)).toContain('created 4 accounts that are still members')
    expect(html(<Count k="tokens.memberReview" n={2} />, 'tr')).toContain('2 yönetim token’ı')
  })

  it('has no "(s)" left in these messages', () => {
    for (const [k, v] of Object.entries(en)) if (/^(tokens\.memberReview|team\.keysReview|team\.createdReview)/.test(k)) expect(v).not.toContain('(s)')
  })
})

describe('rotate', () => {
  afterEach(() => vi.unstubAllGlobals())
  const rotatedOld = (p: Partial<MgmtToken> = {}) =>
    token({
      id: 'old',
      rotated_to: 'new',
      rotated_at: '2026-12-18T11:00:00Z',
      rotated_to_name: 'provisioner (rotated)',
      expires_at: '2026-12-25T11:00:00Z',
      ...p,
    })

  it('calls a rotated token that still works "rotating"', () => {
    expect(tokenStatus(rotatedOld(), now)).toBe('rotating')
    expect(tokenStatus(rotatedOld({ expires_at: '2026-12-18T11:30:00Z' }), now)).toBe('expired')
    expect(tokenStatus(rotatedOld({ revoked_at: '2026-12-18T11:30:00Z' }), now)).toBe('revoked')
  })

  it('shows the old token as "Rotated → new name, expires date" and offers no second rotation', () => {
    const v = html(<TokenTable now={now} onRevoke={() => {}} onRotate={() => {}} tokens={[rotatedOld(), token({ id: 'fresh', name: 'fresh' })]} />)
    expect(v).toMatch(/Rotated → provisioner \(rotated\), expires 25 Dec 2026/)
    expect(v.match(/data-rotated-to/g)).toHaveLength(2) // card and table row
    expect(v.match(/>Rotating</g)).toHaveLength(2)
    // Only the active token can be rotated; both can still be revoked.
    expect(v.match(/<\/svg>Rotate</g)).toHaveLength(2)
    expect(v.match(/>Revoke</g)).toHaveLength(4)
    expect(html(<TokenTable now={now} onRevoke={() => {}} tokens={[rotatedOld()]} />, 'tr')).toContain('Yenilendi → provisioner (rotated), bitiş')
  })

  it('keeps the link but drops the expiry once the old token has expired, and hides Rotate without a handler', () => {
    const v = html(<TokenTable now={now} onRevoke={() => {}} onRotate={() => {}} tokens={[rotatedOld({ expires_at: '2026-12-18T11:30:00Z' })]} />)
    expect(v).toContain('Rotated → provisioner (rotated)<')
    expect(v).not.toContain('</svg>Rotate<')
    expect(html(<TokenTable now={now} onRevoke={() => {}} tokens={[token()]} />)).not.toContain('</svg>Rotate<')
  })

  it('turns the overlap choice into what the server takes', () => {
    expect(overlapValue('7d', '', 'd')).toBe('7d')
    expect(overlapValue('1d', '', 'd')).toBe('1d')
    expect(overlapValue('custom', '36', 'h')).toBe('36h')
    expect(overlapValue('custom', '0', 'd')).toBe('0')
    expect(overlapValue('custom', '90', 'd')).toBe('90d')
    expect(overlapValue('custom', '2160', 'h')).toBe('2160h')
    for (const bad of ['91', '-1', '1.5', '', 'x']) expect(overlapValue('custom', bad, 'd')).toBeUndefined()
    expect(overlapValue('custom', '2161', 'h')).toBeUndefined()
    expect(overlapEnd('7d', now)).toBe(now + 7 * 86400_000)
    expect(overlapEnd('36h', now)).toBe(now + 36 * 3600_000)
    expect(overlapEnd('0', now)).toBe(now)
  })

  it('names the new token as the server does', () => {
    expect(rotatedName('provisioner')).toBe('provisioner (rotated)')
    expect(rotatedName('provisioner (rotated)')).toBe('provisioner (rotated)')
    expect(rotatedName('x'.repeat(80))).toHaveLength(80)
  })

  const form = (p: Partial<RotateForm> = {}, kind: 'instance' | 'workspace' = 'instance', locale: Locale = 'en') =>
    html(<RotateFields id="f" kind={kind} token={token()} form={{ ...emptyRotateForm(), ...p }} onChange={() => {}} onSubmit={() => {}} now={now} />, locale)

  it('offers 1, 7 and 30 days or a custom overlap, 7 days by default', () => {
    const v = form()
    expect(v).toMatch(/aria-checked="false"[^>]*>1 day</)
    expect(v).toMatch(/aria-checked="true"[^>]*>7 days</)
    expect(v).toMatch(/aria-checked="false"[^>]*>30 days</)
    expect(v).toMatch(/aria-checked="false"[^>]*>Custom</)
    expect(v).toContain('The old token stops working on 25 Dec 2026')
    expect(v).toContain('takes over the workspaces it reaches')
    expect(v).toContain('placeholder="provisioner (rotated)"')
    expect(form({}, 'workspace')).not.toContain('takes over the workspaces')
    expect(form({}, 'instance', 'tr')).toMatch(/aria-checked="true"[^>]*>7 gün</)
  })

  it('warns when the old token stops at once, and refuses more than 90 days', () => {
    expect(form({ overlap: 'custom', amount: '0' })).toContain('stops working immediately')
    const bad = form({ overlap: 'custom', amount: '91', unit: 'd' })
    expect(bad).toContain(en['tokens.rotate.invalid'])
    expect(bad).toContain('aria-invalid="true"')
    expect(form({ overlap: 'custom', amount: '36', unit: 'h' })).toContain('stops working on 20 Dec 2026')
  })

  it('keeps an earlier expiry of the old token in the preview', () => {
    const v = html(
      <RotateFields
        id="f"
        kind="instance"
        token={token({ expires_at: '2026-12-19T00:00:00Z' })}
        form={emptyRotateForm()}
        onChange={() => {}}
        onSubmit={() => {}}
        now={now}
      />,
    )
    expect(v).toContain('stops working on 19 Dec 2026')
  })

  it('says the new token keeps the old one’s lifetime, and nothing for a token without expiry', () => {
    // Created 1 Dec, expires 1 Mar: a 90-day lifetime counted again from now.
    const v = html(
      <RotateFields
        id="f"
        kind="instance"
        token={token({ created_at: '2026-12-01T12:00:00Z', expires_at: '2027-03-01T12:00:00Z' })}
        form={emptyRotateForm()}
        onChange={() => {}}
        onSubmit={() => {}}
        now={now}
      />,
    )
    expect(v).toContain('The new token keeps this one’s lifetime and expires on 18 Mar 2027.')
    expect(form()).not.toContain('data-rotate-lifetime')
  })

  const result = (p: Partial<Rotated> = {}): Rotated => ({
    token: token({ id: 'new', name: 'provisioner (rotated)' }),
    secret: 'oc_mgmt_' + 'a'.repeat(43),
    rotated_from: rotatedOld(),
    workspaces_moved: 2,
    ...p,
  })

  it('shows the new secret once and what happens to the old token', () => {
    const v = html(<RotatedSecret result={result()} kind="instance" now={now} />)
    expect(v).toContain('oc_mgmt_' + 'a'.repeat(43))
    expect(v).toContain('You won’t see this token again')
    expect(v).toMatch(/&quot;provisioner&quot; keeps working until 25 Dec 2026/)
    expect(v).toContain('2 workspaces moved to the new token.')
    expect(html(<RotatedSecret result={result({ workspaces_moved: 1 })} kind="instance" now={now} />)).toContain('1 workspace moved to the new token.')
    expect(html(<RotatedSecret result={result()} kind="workspace" now={now} />)).not.toContain('moved')
    const stopped = html(<RotatedSecret result={result({ rotated_from: rotatedOld({ expires_at: '2026-12-18T12:00:00Z' }) })} kind="instance" now={now} />)
    expect(stopped).toContain('has stopped working')
    expect(html(<RotatedSecret result={result()} kind="instance" now={now} />, 'tr')).toContain('2 çalışma alanı yeni token’a geçti.')
  })

  it('sends POST …/rotate with the overlap and the name, with the CSRF token', async () => {
    const fetch = vi.fn(async () => new Response(JSON.stringify(result()), { status: 201 }))
    vi.stubGlobal('fetch', fetch)
    setCsrf('csrf-2')
    await rotateToken('instance', 'tok-1', undefined, { overlap: '7d' })
    await rotateToken('workspace', 'tok-2', 'shop', { overlap: '0', name: 'deploy v2' })
    const calls = fetch.mock.calls as unknown as [string, RequestInit][]
    expect(calls[0][0]).toBe('/api/v1/tokens/tok-1/rotate')
    expect(calls[0][1].method).toBe('POST')
    expect(JSON.parse(calls[0][1].body as string)).toEqual({ overlap: '7d' })
    expect((calls[0][1].headers as Record<string, string>)['X-CSRF-Token']).toBe('csrf-2')
    expect(calls[1][0]).toBe('/api/v1/workspaces/shop/tokens/tok-2/rotate')
    expect(JSON.parse(calls[1][1].body as string)).toEqual({ overlap: '0', name: 'deploy v2' })
  })

  it('passes already_rotated on', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{"error":{"code":"already_rotated","message":"rotated"}}', { status: 409 })))
    await expect(rotateToken('instance', 'x', undefined, { overlap: '7d' })).rejects.toMatchObject({ status: 409, code: 'already_rotated' })
  })

  it('says instance tokens can be created and rotated on the server, without "first"', () => {
    expect(en['tokens.cliHint']).not.toMatch(/first/i)
    expect(en['tokens.cliHint']).toContain('rotate')
    expect(tr['tokens.cliHint']).not.toMatch(/ilk/i)
  })
})
