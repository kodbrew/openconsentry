package panel

import "net/http"

// APIPrefix is where the panel's management routes live.
const APIPrefix = "/api/v1"

// RoleSuperadmin marks a route for instance administrators. The other minimum
// roles are workspace roles (viewer, editor, publisher, admin) and make the
// route a workspace route: its path has a {ws} segment.
const RoleSuperadmin = "superadmin"

// Auth is the set of authenticators a route accepts.
type Auth uint8

const (
	// AuthCookie is the panel session cookie, with the CSRF token and Origin
	// check on unsafe methods.
	AuthCookie Auth = 1 << iota
)

// Route is one management route. The table in managementRoutes is the only
// place they are registered: each entry is served under APIPrefix+Path and,
// while the old panel paths are kept, under Alias, by the same handler.
type Route struct {
	Method string
	// Path is relative to APIPrefix, for example "/workspaces/{ws}/documents".
	Path string
	// Alias is the path the route had before /api/v1, kept for one minor
	// version so open panel tabs keep working during an update; empty for none.
	// It accepts the session cookie only.
	Alias string
	// MinRole is RoleSuperadmin or the lowest workspace role allowed.
	MinRole string
	// Scope is reserved for management tokens and not used yet.
	Scope string
	Auth  Auth
	h     handler
}

// Pattern is the ServeMux pattern of the route under APIPrefix.
func (rt Route) Pattern() string { return rt.Method + " " + APIPrefix + rt.Path }

// AliasPattern is the ServeMux pattern of the old path, or "" when there is none.
func (rt Route) AliasPattern() string {
	if rt.Alias == "" {
		return ""
	}
	return rt.Method + " " + rt.Alias
}

// ManagementRoutes lists the management routes without their handlers, for
// tests and documentation checks.
func ManagementRoutes() []Route {
	rs := (&Server{}).managementRoutes()
	for i := range rs {
		rs[i].h = nil
	}
	return rs
}

func (s *Server) managementRoutes() []Route {
	const (
		get, post, put, patch, del = http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete
		sa                         = RoleSuperadmin
	)
	// inst is an instance route; its old path was under /api/admin.
	inst := func(method, path string, h handler) Route {
		return Route{Method: method, Path: path, Alias: "/api/admin" + path, MinRole: sa, Auth: AuthCookie, h: h}
	}
	// ws is a workspace route; its old path was /api/w/{ws}/...
	ws := func(method, role, path string, h handler) Route {
		return Route{Method: method, Path: "/workspaces/{ws}" + path, Alias: "/api/w/{ws}" + path, MinRole: role, Auth: AuthCookie, h: h}
	}
	return []Route{
		inst(get, "/workspaces", s.adminListWorkspaces),
		inst(post, "/workspaces", s.adminCreateWorkspace),
		inst(patch, "/workspaces/{ws}", s.adminUpdateWorkspace),
		inst(post, "/workspaces/{ws}/archive", s.adminArchiveWorkspace),
		inst(get, "/users", s.adminListUsers),
		inst(post, "/users", s.adminCreateUser),
		inst(patch, "/users/{id}", s.adminUpdateUser),
		inst(post, "/users/{id}/password-link", s.adminPasswordLink),

		ws(get, "viewer", "/overview", s.overview),
		ws(get, "viewer", "/settings", s.getSettings),
		ws(patch, "admin", "/settings", s.updateSettings),
		ws(get, "viewer", "/appearance", s.getAppearance),
		ws(put, "publisher", "/appearance", s.updateAppearance),

		ws(get, "viewer", "/documents", s.listDocuments),
		ws(post, "editor", "/documents", s.createDocument),
		ws(get, "viewer", "/documents/{id}", s.getDocument),
		ws(patch, "editor", "/documents/{id}", s.updateDocument),
		ws(post, "publisher", "/documents/{id}/archive", s.archiveDocument),
		ws(post, "publisher", "/documents/{id}/restore", s.restoreDocument),
		ws(put, "publisher", "/documents/{id}/public-link", s.publicLink),
		ws(get, "viewer", "/documents/{id}/versions/{n}", s.getVersion),
		ws(post, "editor", "/documents/{id}/draft", s.startDraft),
		ws(put, "editor", "/documents/{id}/draft", s.saveDraft),
		ws(del, "editor", "/documents/{id}/draft", s.discardDraft),
		ws(post, "publisher", "/documents/{id}/draft/publish", s.publishDraft),
		ws(post, "editor", "/documents/{id}/translate", s.translateDocument),
		ws(post, "editor", "/preview", s.preview),

		ws(get, "viewer", "/gates", s.listGates),
		ws(post, "publisher", "/gates", s.createGate),
		ws(get, "viewer", "/gates/{id}", s.getGate),
		ws(put, "publisher", "/gates/{id}", s.updateGate),
		ws(del, "publisher", "/gates/{id}", s.deleteGate),
		ws(post, "viewer", "/gates/{id}/preview", s.previewGate),

		ws(get, "viewer", "/customers", s.listCustomers),
		ws(get, "viewer", "/customers/{id}", s.getCustomer),
		ws(get, "viewer", "/customers/{id}/export", s.exportCustomer),
		ws(post, "admin", "/customers/{id}/erase", s.eraseCustomer),
		ws(get, "viewer", "/events", s.listEvents),
		ws(get, "viewer", "/events/{id}", s.getEvent),
		ws(post, "publisher", "/verify", s.verifyChain),

		ws(get, "admin", "/keys", s.listKeys),
		ws(post, "admin", "/keys", s.createKey),
		ws(del, "admin", "/keys/{id}", s.revokeKey),
		ws(get, "viewer", "/members", s.listMembers),
		ws(post, "admin", "/members", s.addMember),
		ws(patch, "admin", "/members/{user}", s.updateMember),
		ws(del, "admin", "/members/{user}", s.removeMember),
		ws(post, "admin", "/members/{user}/password-link", s.memberPasswordLink),
		ws(get, "admin", "/members/{user}/created", s.membersCreatedBy),
		ws(get, "admin", "/audit", s.listAudit),
	}
}

// guard wraps a route's handler in the authenticator and role check the
// table asks for.
func (s *Server) guard(rt Route) http.Handler {
	if rt.MinRole == RoleSuperadmin {
		return s.superadmin(rt.h)
	}
	return s.workspace(rt.MinRole, rt.h)
}

// registerManagement registers every management route under APIPrefix and
// its old path, both on the same handler.
func (s *Server) registerManagement(mux *http.ServeMux) {
	for _, rt := range s.managementRoutes() {
		h := s.guard(rt)
		mux.Handle(rt.Pattern(), h)
		if p := rt.AliasPattern(); p != "" {
			mux.Handle(p, h)
		}
	}
}
