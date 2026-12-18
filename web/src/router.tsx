import { createRootRoute, createRoute, createRouter, Outlet, redirect } from '@tanstack/react-router'
import { AuthGate } from './components/shell'
import { LoginPage, SetupPage } from './routes/auth'
import { FirstRunPage } from './routes/first-run'
import { HomePage } from './routes/home'
import { AccountPage } from './routes/account'
import { AdminPage } from './routes/admin'
import { OverviewPage } from './routes/overview'
import { DocumentsPage } from './routes/documents'
import { DocumentPage } from './routes/document'
import { GatesPage, GatePage } from './routes/gates'
import { CustomersPage, CustomerPage } from './routes/customers'
import { EvidencePage } from './routes/evidence'
import { DevelopersPage } from './routes/developers'
import { TokensPage } from './routes/tokens'
import { TeamPage } from './routes/team'
import { SettingsPage } from './routes/settings'
import { AppearancePage } from './routes/appearance'

const root = createRootRoute({ component: Outlet })

const login = createRoute({
  getParentRoute: () => root,
  path: '/login',
  validateSearch: (s: Record<string, unknown>): { return?: string; error?: string } => ({
    return: typeof s.return === 'string' ? s.return : undefined,
    error: typeof s.error === 'string' ? s.error : undefined,
  }),
  component: LoginPage,
})
const setup = createRoute({ getParentRoute: () => root, path: '/setup', component: SetupPage })
const firstRun = createRoute({ getParentRoute: () => root, path: '/first-run', component: FirstRunPage })

const app = createRoute({ getParentRoute: () => root, id: 'app', component: AuthGate })
const home = createRoute({ getParentRoute: () => app, path: '/', component: HomePage })
const account = createRoute({ getParentRoute: () => app, path: '/account', component: AccountPage })
const admin = createRoute({ getParentRoute: () => app, path: '/admin', component: AdminPage })
const ws = createRoute({ getParentRoute: () => app, path: '/w/$ws', component: Outlet })
const overview = createRoute({ getParentRoute: () => ws, path: '/', component: OverviewPage })
const documents = createRoute({ getParentRoute: () => ws, path: '/documents', component: DocumentsPage })
const document = createRoute({
  getParentRoute: () => ws,
  path: '/documents/$id',
  validateSearch: (s: Record<string, unknown>): { v?: number; tab?: 'edit' | 'compare' | 'read' | 'preview' } => ({
    v: typeof s.v === 'number' ? s.v : typeof s.v === 'string' && /^\d+$/.test(s.v) ? Number(s.v) : undefined,
    tab:
      s.tab === 'edit' || s.tab === 'compare' || s.tab === 'read' || s.tab === 'preview'
        ? (s.tab as 'edit' | 'compare' | 'read' | 'preview')
        : undefined,
  }),
  component: DocumentPage,
})
const gates = createRoute({ getParentRoute: () => ws, path: '/gates', component: GatesPage })
const gate = createRoute({ getParentRoute: () => ws, path: '/gates/$id', component: GatePage })
const customers = createRoute({
  getParentRoute: () => ws,
  path: '/customers',
  validateSearch: (s: Record<string, unknown>): { q?: string; status?: 'outdated' | 'current'; document?: string; doc_status?: string } => ({
    q: typeof s.q === 'string' ? s.q : undefined,
    status: s.status === 'outdated' || s.status === 'current' ? (s.status as 'outdated' | 'current') : undefined,
    document: typeof s.document === 'string' ? s.document : undefined,
    doc_status: typeof s.doc_status === 'string' ? s.doc_status : undefined,
  }),
  component: CustomersPage,
})
const customer = createRoute({ getParentRoute: () => ws, path: '/customers/$id', component: CustomerPage })
const evidence = createRoute({
  getParentRoute: () => ws,
  path: '/evidence',
  validateSearch: (s: Record<string, unknown>): { action?: string; document?: string; days?: number } => {
    const days = typeof s.days === 'number' ? s.days : typeof s.days === 'string' && /^\d+$/.test(s.days) ? Number(s.days) : undefined
    return {
      action: typeof s.action === 'string' ? s.action : undefined,
      document: typeof s.document === 'string' ? s.document : undefined,
      days: days && days > 0 && days <= 3650 ? Math.floor(days) : undefined,
    }
  },
  component: EvidencePage,
})
const developers = createRoute({ getParentRoute: () => ws, path: '/developers', component: DevelopersPage })
const tokens = createRoute({ getParentRoute: () => ws, path: '/tokens', component: TokensPage })
const team = createRoute({ getParentRoute: () => ws, path: '/team', component: TeamPage })
const settings = createRoute({ getParentRoute: () => ws, path: '/settings', component: SettingsPage })
const appearance = createRoute({ getParentRoute: () => ws, path: '/settings/appearance', component: AppearancePage })

const notFound = createRoute({
  getParentRoute: () => root,
  path: '$',
  beforeLoad: () => {
    throw redirect({ to: '/' })
  },
})

const tree = root.addChildren([
  login,
  setup,
  firstRun,
  app.addChildren([
    home,
    account,
    admin,
    ws.addChildren([overview, documents, document, gates, gate, customers, customer, evidence, developers, tokens, team, settings, appearance]),
  ]),
  notFound,
])

export const router = createRouter({ routeTree: tree, defaultPreload: 'intent', scrollRestoration: true })

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
