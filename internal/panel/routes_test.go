package panel

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/kodbrew/openconsentry/internal/obs"
	"github.com/kodbrew/openconsentry/internal/store"
)

// legacyRoutes are the management routes as they were registered before
// /api/v1, with their minimum role. The table must keep every one of them as
// an alias with the same role until the aliases are removed.
var legacyRoutes = []string{
	"GET /api/admin/workspaces superadmin",
	"POST /api/admin/workspaces superadmin",
	"PATCH /api/admin/workspaces/{ws} superadmin",
	"POST /api/admin/workspaces/{ws}/archive superadmin",
	"GET /api/admin/users superadmin",
	"POST /api/admin/users superadmin",
	"PATCH /api/admin/users/{id} superadmin",
	"POST /api/admin/users/{id}/password-link superadmin",
	"GET /api/w/{ws}/overview viewer",
	"GET /api/w/{ws}/settings viewer",
	"PATCH /api/w/{ws}/settings admin",
	"GET /api/w/{ws}/appearance viewer",
	"PUT /api/w/{ws}/appearance publisher",
	"GET /api/w/{ws}/documents viewer",
	"POST /api/w/{ws}/documents editor",
	"GET /api/w/{ws}/documents/{id} viewer",
	"PATCH /api/w/{ws}/documents/{id} editor",
	"POST /api/w/{ws}/documents/{id}/archive publisher",
	"POST /api/w/{ws}/documents/{id}/restore publisher",
	"PUT /api/w/{ws}/documents/{id}/public-link publisher",
	"GET /api/w/{ws}/documents/{id}/versions/{n} viewer",
	"POST /api/w/{ws}/documents/{id}/draft editor",
	"PUT /api/w/{ws}/documents/{id}/draft editor",
	"DELETE /api/w/{ws}/documents/{id}/draft editor",
	"POST /api/w/{ws}/documents/{id}/draft/publish publisher",
	"POST /api/w/{ws}/documents/{id}/translate editor",
	"POST /api/w/{ws}/preview editor",
	"GET /api/w/{ws}/gates viewer",
	"POST /api/w/{ws}/gates publisher",
	"GET /api/w/{ws}/gates/{id} viewer",
	"PUT /api/w/{ws}/gates/{id} publisher",
	"DELETE /api/w/{ws}/gates/{id} publisher",
	"POST /api/w/{ws}/gates/{id}/preview viewer",
	"GET /api/w/{ws}/customers viewer",
	"GET /api/w/{ws}/customers/{id} viewer",
	"GET /api/w/{ws}/customers/{id}/export viewer",
	"POST /api/w/{ws}/customers/{id}/erase admin",
	"GET /api/w/{ws}/events viewer",
	"GET /api/w/{ws}/events/{id} viewer",
	"POST /api/w/{ws}/verify publisher",
	"GET /api/w/{ws}/keys admin",
	"POST /api/w/{ws}/keys admin",
	"DELETE /api/w/{ws}/keys/{id} admin",
	"GET /api/w/{ws}/members viewer",
	"POST /api/w/{ws}/members admin",
	"PATCH /api/w/{ws}/members/{user} admin",
	"DELETE /api/w/{ws}/members/{user} admin",
	"POST /api/w/{ws}/members/{user}/password-link admin",
	"GET /api/w/{ws}/members/{user}/created admin",
	"GET /api/w/{ws}/audit admin",
}

// newRoutes are the routes added with /api/v1; they have no old path.
var newRoutes = []string{
	"GET /api/v1/tokens",
	"POST /api/v1/tokens",
	"DELETE /api/v1/tokens/{id}",
	"POST /api/v1/tokens/{id}/rotate",
	"GET /api/v1/tokens/self",
	"GET /api/v1/workspaces/{ws}/tokens",
	"POST /api/v1/workspaces/{ws}/tokens",
	"DELETE /api/v1/workspaces/{ws}/tokens/{id}",
	"POST /api/v1/workspaces/{ws}/tokens/{id}/rotate",
}

func TestRouteTableKeepsLegacyRoutesAndRoles(t *testing.T) {
	var got, added []string
	for _, rt := range ManagementRoutes() {
		if rt.Alias == "" {
			added = append(added, rt.Pattern())
			continue
		}
		got = append(got, rt.AliasPattern()+" "+rt.MinRole)
	}
	want := append([]string(nil), legacyRoutes...)
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("aliases changed:\n got %q\nwant %q", got, want)
	}
	if strings.Join(added, "\n") != strings.Join(newRoutes, "\n") {
		t.Fatalf("routes without an old path:\n got %q\nwant %q", added, newRoutes)
	}
}

// TestRouteTablePaths checks the /api/v1 path of every route against the
// mapping in the management API design: /api/w/{ws}/... moves to
// /api/v1/workspaces/{ws}/..., /api/admin/... to /api/v1/...
func TestRouteTablePaths(t *testing.T) {
	seen := map[string]bool{}
	for _, rt := range ManagementRoutes() {
		if seen[rt.Pattern()] {
			t.Errorf("duplicate route %s", rt.Pattern())
		}
		seen[rt.Pattern()] = true
		if rt.Alias == "" {
			continue
		}
		var want string
		switch {
		case strings.HasPrefix(rt.Alias, "/api/w/{ws}"):
			want = "/workspaces/{ws}" + strings.TrimPrefix(rt.Alias, "/api/w/{ws}")
			if rt.MinRole == RoleSuperadmin {
				t.Errorf("%s: a workspace route needs a workspace role", rt.Pattern())
			}
		case strings.HasPrefix(rt.Alias, "/api/admin/"):
			want = strings.TrimPrefix(rt.Alias, "/api/admin")
			if rt.MinRole != RoleSuperadmin {
				t.Errorf("%s: an instance route needs %s", rt.Pattern(), RoleSuperadmin)
			}
		default:
			t.Errorf("%s: unexpected alias %q", rt.Pattern(), rt.Alias)
		}
		if rt.Path != want {
			t.Errorf("%s %s: path %q, want %q", rt.Method, rt.Alias, rt.Path, want)
		}
	}
}

// cookieOnlyRoutes are closed to management tokens (403 cookie_only): users
// and members (people's personal data), password links, customer data, and
// token creation and rotation.
var cookieOnlyRoutes = []string{
	"GET /api/v1/users",
	"POST /api/v1/users",
	"PATCH /api/v1/users/{id}",
	"POST /api/v1/users/{id}/password-link",
	"GET /api/v1/tokens",
	"POST /api/v1/tokens",
	"POST /api/v1/tokens/{id}/rotate",
	"GET /api/v1/workspaces/{ws}/customers",
	"GET /api/v1/workspaces/{ws}/customers/{id}",
	"GET /api/v1/workspaces/{ws}/customers/{id}/export",
	"POST /api/v1/workspaces/{ws}/customers/{id}/erase",
	"GET /api/v1/workspaces/{ws}/events",
	"GET /api/v1/workspaces/{ws}/events/{id}",
	"GET /api/v1/workspaces/{ws}/tokens",
	"POST /api/v1/workspaces/{ws}/tokens",
	"POST /api/v1/workspaces/{ws}/tokens/{id}/rotate",
	"GET /api/v1/workspaces/{ws}/members",
	"POST /api/v1/workspaces/{ws}/members",
	"PATCH /api/v1/workspaces/{ws}/members/{user}",
	"DELETE /api/v1/workspaces/{ws}/members/{user}",
	"POST /api/v1/workspaces/{ws}/members/{user}/password-link",
	"GET /api/v1/workspaces/{ws}/members/{user}/created",
}

// createRoutes accept an Idempotency-Key; the starred ones answer with a
// secret.
var createRoutes = []string{
	"POST /api/v1/workspaces",
	"POST /api/v1/tokens *",
	"POST /api/v1/tokens/{id}/rotate *",
	"POST /api/v1/workspaces/{ws}/documents",
	"POST /api/v1/workspaces/{ws}/gates",
	"POST /api/v1/workspaces/{ws}/keys *",
	"POST /api/v1/workspaces/{ws}/tokens *",
	"POST /api/v1/workspaces/{ws}/tokens/{id}/rotate *",
}

// TestRouteScopes checks the token side of the table: which routes are closed
// to tokens, which accept an Idempotency-Key, and that every token scope
// matches the route's minimum cookie role, so the two rights systems cannot
// drift apart.
func TestRouteScopes(t *testing.T) {
	var closed, creates []string
	for _, rt := range ManagementRoutes() {
		p := rt.Pattern()
		if rt.Create {
			c := p
			if rt.Secret {
				c += " *"
			}
			creates = append(creates, c)
			if rt.Method != http.MethodPost {
				t.Errorf("%s: only a POST creates", p)
			}
		} else if rt.Secret {
			t.Errorf("%s: a secret route must be a create route", p)
		}
		if rt.CookieOnly() {
			closed = append(closed, p)
			if rt.Scope != "" || rt.Auth != AuthCookie {
				t.Errorf("%s: a cookie-only route has scope %q and auth %v", p, rt.Scope, rt.Auth)
			}
			continue
		}
		if rt.Auth&AuthToken == 0 {
			t.Errorf("%s: scope %q without token auth", p, rt.Scope)
		}
		switch rt.Scope {
		case ScopeSelf:
			if rt.Method != http.MethodDelete || !strings.HasSuffix(rt.Path, "/tokens/{id}") {
				t.Errorf("%s: only revoking a token is a self route", p)
			}
		case ScopeAnyToken:
			if rt.Auth != AuthToken || rt.MinRole != "" {
				t.Errorf("%s: an any-token route is for tokens only", p)
			}
		case store.ScopeRead:
			if rt.MinRole != "viewer" && rt.MinRole != RoleSuperadmin {
				t.Errorf("%s: read on a %s route", p, rt.MinRole)
			}
		case store.ScopeWorkspacesWrite:
			if rt.MinRole != RoleSuperadmin {
				t.Errorf("%s: workspaces:write on a workspace route", p)
			}
		default:
			if store.ScopeRole(rt.Scope) == "" {
				t.Errorf("%s: unknown scope %q", p, rt.Scope)
			} else if store.ScopeRole(rt.Scope) != rt.MinRole {
				t.Errorf("%s: scope %s is for %s, the route needs %s", p, rt.Scope, store.ScopeRole(rt.Scope), rt.MinRole)
			}
		}
	}
	if strings.Join(closed, "\n") != strings.Join(sorted(cookieOnlyRoutes, closed), "\n") {
		t.Errorf("cookie-only routes:\n got %q\nwant %q", closed, cookieOnlyRoutes)
	}
	if strings.Join(creates, "\n") != strings.Join(sorted(createRoutes, creates), "\n") {
		t.Errorf("create routes:\n got %q\nwant %q", creates, createRoutes)
	}
}

// sorted returns want in the order its items appear in got, followed by the
// items got lacks, so a comparison shows only real differences.
func sorted(want, got []string) []string {
	idx := map[string]int{}
	for i, g := range got {
		idx[g] = i
	}
	out := append([]string(nil), want...)
	sort.SliceStable(out, func(i, j int) bool {
		a, aok := idx[out[i]]
		b, bok := idx[out[j]]
		if aok != bok {
			return aok
		}
		return a < b
	})
	return out
}

// fill puts example values into a path pattern.
func fill(p string) string {
	return strings.NewReplacer(
		"{ws}", "shop",
		"{id}", "8f0c2a4e-6a43-4d0e-9a55-3f1f0c6b2d11",
		"{user}", "1b7e1f3c-0d2a-4f7e-8f55-2c9a6e3b4d22",
		"{n}", "1",
	).Replace(p)
}

func newTestMux(t *testing.T) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	(&Server{Log: obs.NewLogger(io.Discard, "error")}).Routes(mux)
	return mux
}

// TestRoutesResolve sends an example request for every route, under /api/v1
// and under its alias, and checks that the mux picks the route's own pattern
// (no other pattern shadows it).
func TestRoutesResolve(t *testing.T) {
	mux := newTestMux(t)
	check := func(method, path, want string) {
		t.Helper()
		_, got := mux.Handler(httptest.NewRequest(method, path, nil))
		if got != want {
			t.Errorf("%s %s: pattern %q, want %q", method, path, got, want)
		}
	}
	for _, rt := range ManagementRoutes() {
		check(rt.Method, fill(APIPrefix+rt.Path), rt.Pattern())
		if rt.Alias != "" {
			check(rt.Method, fill(rt.Alias), rt.AliasPattern())
		}
	}
	// Session plumbing keeps its unversioned paths.
	for _, p := range []string{
		"GET /api/auth/config", "POST /api/auth/login", "POST /api/auth/logout", "POST /api/auth/setup/peek",
		"POST /api/auth/setup", "GET /api/auth/first-run", "POST /api/auth/first-run",
		"GET /api/me", "PATCH /api/me", "POST /api/me/password",
	} {
		m, path, _ := strings.Cut(p, " ")
		check(m, path, p)
	}
	// Panel-only routes, outside the management API.
	for _, p := range []string{PlaceholderPreviewPattern} {
		m, path, _ := strings.Cut(strings.Replace(p, "{ws}", "shop", 1), " ")
		if !strings.HasPrefix(path, "/api/panel/") {
			t.Errorf("%s: panel-only routes live under /api/panel/", p)
		}
		check(m, path, p)
	}
	// Anything else under /api is the JSON not-found answer.
	check("GET", "/api/v1/nope", "/api/")
	check("GET", "/api/v1/workspaces/shop/nope", "/api/")
	check("GET", "/api/panel/workspaces/shop/nope", "/api/")
}

// TestRoutesNeedASession: without a session cookie both paths of every route
// answer 401 with the same body, before anything else is looked at.
func TestRoutesNeedASession(t *testing.T) {
	mux := newTestMux(t)
	call := func(method, path string) (int, string) {
		t.Helper()
		var body io.Reader
		if method != http.MethodGet {
			body = strings.NewReader("{}")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, body))
		var e struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		return rec.Code, e.Error.Code
	}
	for _, rt := range ManagementRoutes() {
		st1, c1 := call(rt.Method, fill(APIPrefix+rt.Path))
		if rt.Alias == "" {
			if st1 != http.StatusUnauthorized {
				t.Errorf("%s: %d %q; want 401", rt.Pattern(), st1, c1)
			}
			continue
		}
		st2, c2 := call(rt.Method, fill(rt.Alias))
		if st1 != http.StatusUnauthorized || st1 != st2 || c1 != c2 {
			t.Errorf("%s: /api/v1 %d %q, alias %d %q; want the same 401", rt.Pattern(), st1, c1, st2, c2)
		}
	}
}

// TestPanelRoutesNeedASession: a panel-only route answers 401 without a
// session cookie, and refuses a management token before anything else.
func TestPanelRoutesNeedASession(t *testing.T) {
	mux := newTestMux(t)
	m, path, _ := strings.Cut(strings.Replace(PlaceholderPreviewPattern, "{ws}", "shop", 1), " ")
	for _, c := range []struct {
		auth, code string
	}{{"", "unauthorized"}, {"Bearer oc_mgmt_x", "wrong_credential"}} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(m, path, strings.NewReader("{}"))
		if c.auth != "" {
			req.Header.Set("Authorization", c.auth)
		}
		mux.ServeHTTP(rec, req)
		var e struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		if rec.Code != http.StatusUnauthorized || e.Error.Code != c.code {
			t.Errorf("auth %q: %d %q, want 401 %q", c.auth, rec.Code, e.Error.Code, c.code)
		}
	}
}
