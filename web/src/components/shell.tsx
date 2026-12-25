import { useEffect, useState, type ReactNode } from 'react'
import { Link, Outlet, useNavigate, useParams, useRouterState } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Dialog as D } from 'radix-ui'
import {
  ArrowRight,
  Building2,
  Check,
  ChevronsUpDown,
  FileText,
  Fingerprint,
  KeyRound,
  Languages,
  LayoutGrid,
  LogOut,
  Menu as MenuIcon,
  Monitor,
  Moon,
  Settings,
  ShieldCheck,
  SquareTerminal,
  Sun,
  Tags,
  UserRound,
  Users,
  UsersRound,
  X,
} from 'lucide-react'
import { get, post } from '@/lib/api'
import { WorkspaceContext, useMe, type WorkspaceCtx } from '@/lib/session'
import type { DocumentSummary, Me, Mode, Workspace } from '@/lib/types'
import { useI18n } from '@/i18n'
import { cn } from '@/lib/utils'
import { Menu, MenuContent, MenuItem, MenuLabel, MenuSeparator, MenuTrigger } from './ui/menu'
import { Segmented } from './ui/misc'
import { Logo } from './logo'

function useTheme() {
  const [pref, setPref] = useState<string>(() => {
    try {
      return localStorage.getItem('oc.theme') ?? 'system'
    } catch {
      return 'system'
    }
  })
  const set = (p: string) => {
    setPref(p)
    try {
      localStorage.setItem('oc.theme', p)
    } catch {
      /* ignore */
    }
    const dark = p === 'dark' || (p === 'system' && matchMedia('(prefers-color-scheme: dark)').matches)
    document.documentElement.classList.toggle('dark', dark)
  }
  return [pref, set] as const
}

function UserMenu({ me }: { me: Me }) {
  const { t, locale, setLocale } = useI18n()
  const [theme, setTheme] = useTheme()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const signOut = async () => {
    await post('/api/auth/logout')
    qc.clear()
    navigate({ to: '/login' })
  }
  const initials = (me.user.name || me.user.email).slice(0, 1).toUpperCase()
  return (
    <Menu>
      <MenuTrigger className="flex w-full items-center gap-2.5 rounded-md px-2 py-1.5 text-left hover:bg-wash">
        <span className="grid size-7 shrink-0 place-items-center rounded-full bg-ink text-xs font-semibold text-paper">
          {initials}
        </span>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-[13px] font-medium">{me.user.name || me.user.email}</span>
          {me.user.name && <span className="block truncate text-xs text-muted">{me.user.email}</span>}
        </span>
        <ChevronsUpDown className="size-4 text-muted" />
      </MenuTrigger>
      <MenuContent align="start" className="w-60">
        <MenuItem onSelect={() => navigate({ to: '/account' })}>
          <UserRound /> {t('nav.account')}
        </MenuItem>
        {me.user.is_superadmin && (
          <MenuItem onSelect={() => navigate({ to: '/admin' })}>
            <Building2 /> {t('nav.instance')}
          </MenuItem>
        )}
        <MenuSeparator />
        <MenuLabel>
          <Languages className="mr-1 inline size-3.5" /> {t('menu.language')}
        </MenuLabel>
        {(['tr', 'en'] as const).map((l) => (
          <MenuItem key={l} onSelect={() => setLocale(l)}>
            <Check className={cn(locale !== l && 'invisible')} /> {l === 'tr' ? 'Türkçe' : 'English'}
          </MenuItem>
        ))}
        <MenuSeparator />
        <MenuLabel>{t('menu.theme')}</MenuLabel>
        {(
          [
            ['system', Monitor, t('menu.themeSystem')],
            ['light', Sun, t('menu.themeLight')],
            ['dark', Moon, t('menu.themeDark')],
          ] as const
        ).map(([v, Icon, label]) => (
          <MenuItem key={v} onSelect={() => setTheme(v)}>
            <Icon /> <span className="flex-1">{label}</span>
            {theme === v && <Check className="!text-ink" />}
          </MenuItem>
        ))}
        <MenuSeparator />
        <MenuItem onSelect={signOut}>
          <LogOut /> {t('menu.signOut')}
        </MenuItem>
      </MenuContent>
    </Menu>
  )
}

function WorkspaceSwitcher({ me, current }: { me: Me; current?: Workspace }) {
  const { t } = useI18n()
  const navigate = useNavigate()
  return (
    <Menu>
      <MenuTrigger className="flex w-full items-center gap-2.5 rounded-md border border-rule bg-sheet px-2.5 py-2 text-left hover:border-rule-strong">
        <span className="grid size-7 shrink-0 place-items-center rounded bg-wash font-mono text-xs font-medium text-ink-2">
          {(current?.name ?? '?').slice(0, 2).toUpperCase()}
        </span>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-[13px] font-semibold">{current?.name ?? t('ws.choose')}</span>
          {current && <span className="block truncate font-mono text-[11.5px] text-muted">{current.slug}</span>}
        </span>
        <ChevronsUpDown className="size-4 text-muted" />
      </MenuTrigger>
      <MenuContent align="start" className="w-64">
        <MenuLabel>{t('ws.workspaces')}</MenuLabel>
        {me.workspaces.map((w) => (
          <MenuItem key={w.id} onSelect={() => navigate({ to: '/w/$ws', params: { ws: w.slug } })}>
            <Check className={cn(current?.id !== w.id && 'invisible')} />
            <span className="flex-1 truncate">{w.name}</span>
            {w.archived_at && <span className="text-xs text-muted">{t('common.archived')}</span>}
          </MenuItem>
        ))}
        {me.workspaces.length === 0 && <p className="px-2 py-1.5 text-[13px] text-muted">{t('ws.none')}</p>}
        {me.user.is_superadmin && (
          <>
            <MenuSeparator />
            <MenuItem onSelect={() => navigate({ to: '/admin' })}>
              <Building2 /> {t('ws.manage')}
            </MenuItem>
          </>
        )}
      </MenuContent>
    </Menu>
  )
}

function NavLink({ to, icon, children, exact }: { to: string; icon: ReactNode; children: ReactNode; exact?: boolean }) {
  const path = useRouterState({ select: (s) => s.location.pathname })
  const active = exact ? path === to || path === to + '/' : path === to || path.startsWith(to + '/')
  return (
    <Link
      to={to}
      className={cn(
        'flex items-center gap-2.5 rounded-md px-2.5 py-1.5 text-[13.5px] text-ink-2 hover:bg-wash hover:text-ink touch:py-2.5 [&_svg]:size-4 [&_svg]:text-muted',
        active && 'bg-sheet font-medium text-ink shadow-[0_0_0_1px_var(--rule)] [&_svg]:text-ink',
      )}
    >
      {icon}
      {children}
    </Link>
  )
}

function Sidebar({ me, ws }: { me: Me; ws?: Workspace }) {
  const { t } = useI18n()
  const base = ws ? `/w/${ws.slug}` : ''
  return (
    <div className="flex h-full flex-col gap-4 overflow-y-auto p-3">
      <Link to="/" className="tap flex items-center gap-2 self-start px-1.5 pt-1">
        <Logo />
      </Link>
      <WorkspaceSwitcher me={me} current={ws} />
      {ws && (
        <nav className="flex flex-col gap-0.5" aria-label={t('nav.label')}>
          <NavLink to={base} exact icon={<LayoutGrid />}>
            {t('nav.overview')}
          </NavLink>
          <p className="mt-3 mb-1 px-2.5 text-xs text-muted">{t('nav.groupContent')}</p>
          <NavLink to={`${base}/documents`} icon={<FileText />}>
            {t('nav.documents')}
          </NavLink>
          <NavLink to={`${base}/gates`} icon={<ShieldCheck />}>
            {t('nav.gates')}
          </NavLink>
          <p className="mt-3 mb-1 px-2.5 text-xs text-muted">{t('nav.groupRecords')}</p>
          <NavLink to={`${base}/customers`} icon={<UsersRound />}>
            {t('nav.customers')}
          </NavLink>
          <NavLink to={`${base}/evidence`} icon={<Fingerprint />}>
            {t('nav.evidence')}
          </NavLink>
          <p className="mt-3 mb-1 px-2.5 text-xs text-muted">{t('nav.groupWorkspace')}</p>
          <NavLink to={`${base}/developers`} icon={<KeyRound />}>
            {t('nav.developers')}
          </NavLink>
          {ws.role === 'admin' && (
            <NavLink to={`${base}/tokens`} icon={<SquareTerminal />}>
              {t('nav.tokens')}
            </NavLink>
          )}
          <NavLink to={`${base}/team`} icon={<Users />}>
            {t('nav.team')}
          </NavLink>
          <NavLink to={`${base}/settings`} icon={<Settings />}>
            {t('nav.settings')}
          </NavLink>
        </nav>
      )}
      <div className="mt-auto">
        <UserMenu me={me} />
      </div>
    </div>
  )
}

/**
 * Shown while an active document still has the category it was given by
 * default: until someone marks contracts and notices, every document counts
 * as consent and cannot be accepted with clickwrap.
 */
function CategoryBanner({ ws }: { ws: Workspace }) {
  const { t, number } = useI18n()
  const path = useRouterState({ select: (s) => s.location.pathname })
  const q = useQuery({
    queryKey: ['documents', ws.slug, 'active'],
    queryFn: () => get<{ documents: DocumentSummary[] }>(`/api/v1/workspaces/${encodeURIComponent(ws.slug)}/documents`),
    staleTime: 30_000,
  })
  const n = q.data?.documents.filter((d) => !d.category_confirmed_at).length ?? 0
  if (n === 0 || ws.archived_at) return null
  const onList = path === `/w/${ws.slug}/documents`
  return (
    <div className="mb-6 flex flex-wrap items-center gap-x-4 gap-y-2 rounded-lg border border-amber/30 bg-amber-wash px-4 py-3 text-[13.5px] text-ink">
      <Tags className="size-4 shrink-0 text-amber" />
      <p className="min-w-0 flex-1 basis-52">{t('category.banner')}</p>
      {!onList && (
        <Link
          to="/w/$ws/documents"
          params={{ ws: ws.slug }}
          search={{ category: 'unconfirmed' }}
          className="tap inline-flex items-center gap-1 font-medium whitespace-nowrap text-amber hover:underline"
        >
          {t('category.bannerAction', { n: number(n) })}
          <ArrowRight className="size-3.5" />
        </Link>
      )}
    </div>
  )
}

function readMode(slug: string): Mode {
  try {
    return localStorage.getItem('oc.mode.' + slug) === 'test' ? 'test' : 'live'
  } catch {
    return 'live'
  }
}

export function AppShell({ me }: { me: Me }) {
  const { t } = useI18n()
  const params = useParams({ strict: false }) as { ws?: string }
  const ws = params.ws ? me.workspaces.find((w) => w.slug === params.ws) : undefined
  const [mode, setModeState] = useState<Mode>(() => (ws ? readMode(ws.slug) : 'live'))
  const [mobileOpen, setMobileOpen] = useState(false)
  const path = useRouterState({ select: (s) => s.location.pathname })
  useEffect(() => setMobileOpen(false), [path])
  useEffect(() => {
    if (ws) setModeState(readMode(ws.slug))
  }, [ws?.slug])
  const setMode = (m: Mode) => {
    setModeState(m)
    if (ws)
      try {
        localStorage.setItem('oc.mode.' + ws.slug, m)
      } catch {
        /* ignore */
      }
  }
  const ctx: WorkspaceCtx | null = ws ? { ws, role: ws.role ?? 'viewer', mode, setMode, base: `/w/${ws.slug}` } : null

  return (
    // What sticks to the top of the page starts below the band.
    <div className={cn('min-h-dvh', ctx && mode === 'test' ? '[--band:2.5rem] sm:[--band:1.5rem]' : '[--band:0px]')}>
      {ctx && mode === 'test' && (
        <div className="test-band sticky top-0 z-30 flex h-(--band) items-center justify-center px-4 text-center text-[12px] leading-tight font-semibold text-white">
          <span className="rounded bg-black/25 px-2 max-sm:py-0.5">{t('mode.testBanner')}</span>
        </div>
      )}
      <aside className="fixed top-(--band) bottom-0 left-0 z-20 hidden w-[248px] border-r border-rule bg-sidebar lg:block">
        <Sidebar me={me} ws={ws} />
      </aside>
      <D.Root open={mobileOpen} onOpenChange={setMobileOpen}>
        <D.Portal>
          <D.Overlay className="fixed inset-0 z-40 bg-ink/30 lg:hidden" />
          <D.Content className="fixed inset-y-0 left-0 z-50 w-[280px] border-r border-rule bg-sidebar lg:hidden">
            <D.Title className="sr-only">{t('nav.label')}</D.Title>
            <D.Close className="absolute top-3 right-3 z-10 rounded p-1 text-muted hover:bg-wash touch:top-1 touch:right-1 touch:p-3" aria-label={t('common.close')}>
              <X className="size-4" />
            </D.Close>
            <Sidebar me={me} ws={ws} />
          </D.Content>
        </D.Portal>
      </D.Root>
      <div className="lg:pl-[248px]">
        <header className="sticky top-(--band) z-10 flex h-14 items-center gap-3 border-b border-rule bg-paper/90 px-4 backdrop-blur lg:px-8">
          <button
            className="rounded-md p-1.5 text-ink-2 hover:bg-wash lg:hidden touch:-ml-2 touch:p-2.5"
            onClick={() => setMobileOpen(true)}
            aria-label={t('nav.open')}
          >
            <MenuIcon className="size-5" />
          </button>
          <div className="min-w-0 flex-1 truncate text-[13px] text-muted">
            {ws ? ws.name : <Logo compact />}
          </div>
          {ctx && (
            <Segmented
              value={mode}
              onChange={setMode}
              options={[
                { value: 'live', label: t('mode.live') },
                { value: 'test', label: t('mode.test') },
              ]}
            />
          )}
        </header>
        <main className="mx-auto w-full max-w-[1180px] px-4 py-6 lg:px-8 lg:py-8">
          {ctx ? (
            <WorkspaceContext.Provider value={ctx}>
              <CategoryBanner ws={ctx.ws} />
              <Outlet />
            </WorkspaceContext.Provider>
          ) : params.ws ? (
            <p className="text-muted">{t('ws.notFound')}</p>
          ) : (
            <Outlet />
          )}
        </main>
      </div>
    </div>
  )
}

export function PageHeader({
  title,
  description,
  actions,
  back,
}: {
  title: ReactNode
  description?: ReactNode
  actions?: ReactNode
  back?: ReactNode
}) {
  return (
    <div className="mb-6">
      {back && <div className="mb-3">{back}</div>}
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div className="max-w-full min-w-0">
          <h1 className="text-[22px] leading-tight font-semibold tracking-[-0.01em]">{title}</h1>
          {description && <p className="mt-1.5 max-w-2xl text-[13.5px] text-muted">{description}</p>}
        </div>
        {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
      </div>
    </div>
  )
}

export function AuthGate() {
  const me = useMe()
  const navigate = useNavigate()
  const path = useRouterState({ select: (s) => s.location.href })
  useEffect(() => {
    if (me.isError) navigate({ to: '/login', search: { return: path } })
  }, [me.isError])
  if (!me.data) {
    return (
      <div className="grid min-h-dvh place-items-center">
        <Logo />
      </div>
    )
  }
  return <AppShell me={me.data} />
}
