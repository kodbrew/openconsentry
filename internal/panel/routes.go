package panel

import (
	"net/http"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/store"
)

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
	// AuthToken is a management token (Authorization: Bearer oc_mgmt_…),
	// accepted only under APIPrefix. Its scope must include the route's Scope.
	AuthToken
)

// Scopes of routes that are not a token scope.
const (
	// ScopeSelf lets a token call the route on itself only: the {id} in the
	// path must be the token's own id.
	ScopeSelf = "self"
	// ScopeAnyToken lets every valid token call the route.
	ScopeAnyToken = "any"
)

// maxTokenBody limits the body of a write made with a management token. The
// routes marked LargeBody (draft text, translation, preview) keep
// httpx.MaxBody.
const maxTokenBody = 64 << 10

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
	// MinRole is RoleSuperadmin or the lowest workspace role allowed with the
	// session cookie; "" for a route only tokens can call.
	MinRole string
	// Scope is what a management token needs: a store.Scope* value,
	// ScopeSelf or ScopeAnyToken. It is "" on routes closed to tokens.
	Scope string
	Auth  Auth
	// Create marks a POST that creates a resource; it accepts an
	// Idempotency-Key header.
	Create bool
	// Secret marks a create whose response carries a secret shown once; a
	// replay of it answers 409 secret_not_replayable.
	Secret bool
	// LargeBody keeps httpx.MaxBody for token requests instead of maxTokenBody.
	LargeBody bool
	h         handler
}

// CookieOnly reports whether management tokens are refused with cookie_only.
func (rt Route) CookieOnly() bool { return rt.Auth&AuthToken == 0 }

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
		cookie                     = "" // closed to management tokens
		read                       = store.ScopeRead
		docW, docP                 = store.ScopeDocumentsWrite, store.ScopeDocumentsPublish
	)
	auth := func(scope string) Auth {
		if scope == cookie {
			return AuthCookie
		}
		return AuthCookie | AuthToken
	}
	// inst is an instance route; its old path was under /api/admin.
	inst := func(method, path, scope string, h handler) Route {
		return Route{Method: method, Path: path, Alias: "/api/admin" + path, MinRole: sa, Scope: scope, Auth: auth(scope), h: h}
	}
	// ws is a workspace route; its old path was /api/w/{ws}/...
	ws := func(method, role, path, scope string, h handler) Route {
		return Route{Method: method, Path: "/workspaces/{ws}" + path, Alias: "/api/w/{ws}" + path, MinRole: role, Scope: scope,
			Auth: auth(scope), h: h}
	}
	// noAlias is a route added with /api/v1.
	noAlias := func(rt Route) Route { rt.Alias = ""; return rt }
	create := func(rt Route) Route { rt.Create = true; return rt }
	secret := func(rt Route) Route { rt.Create, rt.Secret = true, true; return rt }
	large := func(rt Route) Route { rt.LargeBody = true; return rt }
	return []Route{
		inst(get, "/workspaces", read, s.adminListWorkspaces),
		create(inst(post, "/workspaces", store.ScopeWorkspacesWrite, s.adminCreateWorkspace)),
		inst(patch, "/workspaces/{ws}", store.ScopeWorkspacesWrite, s.adminUpdateWorkspace),
		inst(post, "/workspaces/{ws}/archive", store.ScopeWorkspacesWrite, s.adminArchiveWorkspace),
		inst(get, "/users", cookie, s.adminListUsers),
		inst(post, "/users", cookie, s.adminCreateUser),
		inst(patch, "/users/{id}", cookie, s.adminUpdateUser),
		inst(post, "/users/{id}/password-link", cookie, s.adminPasswordLink),

		noAlias(inst(get, "/tokens", cookie, s.listInstanceTokens)),
		secret(noAlias(inst(post, "/tokens", cookie, s.createInstanceToken))),
		noAlias(inst(del, "/tokens/{id}", ScopeSelf, s.revokeInstanceToken)),
		secret(noAlias(inst(post, "/tokens/{id}/rotate", cookie, s.rotateInstanceToken))),
		{Method: get, Path: "/tokens/self", Scope: ScopeAnyToken, Auth: AuthToken, h: s.tokenSelf},

		ws(get, "viewer", "/overview", read, s.overview),
		ws(get, "viewer", "/settings", read, s.getSettings),
		ws(patch, "admin", "/settings", store.ScopeSettingsWrite, s.updateSettings),
		ws(get, "viewer", "/appearance", read, s.getAppearance),
		ws(put, "publisher", "/appearance", store.ScopeAppearanceWrite, s.updateAppearance),

		ws(get, "viewer", "/documents", read, s.listDocuments),
		create(ws(post, "editor", "/documents", docW, s.createDocument)),
		ws(get, "viewer", "/documents/{id}", read, s.getDocument),
		ws(patch, "editor", "/documents/{id}", docW, s.updateDocument),
		ws(post, "publisher", "/documents/{id}/archive", docP, s.archiveDocument),
		ws(post, "publisher", "/documents/{id}/restore", docP, s.restoreDocument),
		ws(put, "publisher", "/documents/{id}/public-link", docP, s.publicLink),
		ws(get, "viewer", "/documents/{id}/versions/{n}", read, s.getVersion),
		ws(post, "editor", "/documents/{id}/draft", docW, s.startDraft),
		large(ws(put, "editor", "/documents/{id}/draft", docW, s.saveDraft)),
		ws(del, "editor", "/documents/{id}/draft", docW, s.discardDraft),
		ws(post, "publisher", "/documents/{id}/draft/publish", docP, s.publishDraft),
		large(ws(post, "editor", "/documents/{id}/translate", docW, s.translateDocument)),
		large(ws(post, "editor", "/preview", docW, s.preview)),

		ws(get, "viewer", "/gates", read, s.listGates),
		create(ws(post, "publisher", "/gates", store.ScopeGatesWrite, s.createGate)),
		ws(get, "viewer", "/gates/{id}", read, s.getGate),
		ws(put, "publisher", "/gates/{id}", store.ScopeGatesWrite, s.updateGate),
		ws(del, "publisher", "/gates/{id}", store.ScopeGatesWrite, s.deleteGate),
		ws(post, "viewer", "/gates/{id}/preview", read, s.previewGate),

		ws(get, "viewer", "/customers", cookie, s.listCustomers),
		ws(get, "viewer", "/customers/{id}", cookie, s.getCustomer),
		ws(get, "viewer", "/customers/{id}/export", cookie, s.exportCustomer),
		ws(post, "admin", "/customers/{id}/erase", cookie, s.eraseCustomer),
		ws(get, "viewer", "/events", cookie, s.listEvents),
		ws(get, "viewer", "/events/{id}", cookie, s.getEvent),
		ws(post, "publisher", "/verify", store.ScopeEvidenceVerify, s.verifyChain),

		ws(get, "admin", "/keys", store.ScopeKeysWrite, s.listKeys),
		secret(ws(post, "admin", "/keys", store.ScopeKeysWrite, s.createKey)),
		ws(del, "admin", "/keys/{id}", store.ScopeKeysWrite, s.revokeKey),
		noAlias(ws(get, "admin", "/tokens", cookie, s.listWorkspaceTokens)),
		secret(noAlias(ws(post, "admin", "/tokens", cookie, s.createWorkspaceToken))),
		noAlias(ws(del, "admin", "/tokens/{id}", ScopeSelf, s.revokeWorkspaceToken)),
		secret(noAlias(ws(post, "admin", "/tokens/{id}/rotate", cookie, s.rotateWorkspaceToken))),
		ws(get, "viewer", "/members", cookie, s.listMembers),
		ws(post, "admin", "/members", cookie, s.addMember),
		ws(patch, "admin", "/members/{user}", cookie, s.updateMember),
		ws(del, "admin", "/members/{user}", cookie, s.removeMember),
		ws(post, "admin", "/members/{user}/password-link", cookie, s.memberPasswordLink),
		ws(get, "admin", "/members/{user}/created", cookie, s.membersCreatedBy),
		ws(get, "admin", "/audit", store.ScopeAuditRead, s.listAudit),
	}
}

// guard wraps a route's handler in the authenticators the table asks for.
// A request with an Authorization header takes the token path only: no
// cookie is read and no CSRF token is needed (a browser cannot add that
// header to a cross-site request without a preflight, and /api/v1 answers
// none). Without the header the session cookie path runs as before. Old
// paths (alias) take the session cookie only.
func (s *Server) guard(rt Route, alias bool) http.Handler {
	h := rt.h
	if rt.Create {
		h = s.idempotent(rt, h)
	}
	var cookie, token http.Handler
	if rt.Auth&AuthCookie != 0 {
		if rt.MinRole == RoleSuperadmin {
			cookie = s.superadmin(h)
		} else {
			cookie = s.workspace(rt.MinRole, h)
		}
	}
	if !alias {
		token = s.tokenGuard(rt, h)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only a Bearer credential takes the token path; another scheme (for
		// example Basic auth added by a proxy in front of the panel) leaves
		// the request to the cookie path.
		if _, ok := bearerToken(r); ok {
			if token == nil {
				httpx.Error(w, r, s.Log, apperr.New(http.StatusUnauthorized, "wrong_credential",
					"management tokens work only under %s", APIPrefix))
				return
			}
			token.ServeHTTP(w, r)
			return
		}
		if cookie == nil {
			httpx.Error(w, r, s.Log, apperr.New(http.StatusUnauthorized, "unauthorized",
				"a management token is required (Authorization: Bearer oc_mgmt_…)"))
			return
		}
		cookie.ServeHTTP(w, r)
	})
}

// registerManagement registers every management route under APIPrefix and
// its old path.
func (s *Server) registerManagement(mux *http.ServeMux) {
	for _, rt := range s.managementRoutes() {
		mux.Handle(rt.Pattern(), s.guard(rt, false))
		if p := rt.AliasPattern(); p != "" {
			mux.Handle(p, s.guard(rt, true))
		}
	}
}
