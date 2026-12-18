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

func TestRouteTableKeepsLegacyRoutesAndRoles(t *testing.T) {
	var got []string
	for _, rt := range ManagementRoutes() {
		if rt.Alias == "" {
			t.Errorf("%s has no alias", rt.Pattern())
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
		if rt.Auth != AuthCookie {
			t.Errorf("%s: auth %v, want the session cookie only", rt.Pattern(), rt.Auth)
		}
		if rt.Scope != "" {
			t.Errorf("%s: scopes are not used yet", rt.Pattern())
		}
	}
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
		check(rt.Method, fill(rt.Alias), rt.AliasPattern())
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
	// Anything else under /api is the JSON not-found answer.
	check("GET", "/api/v1/nope", "/api/")
	check("GET", "/api/v1/workspaces/shop/nope", "/api/")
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
		st2, c2 := call(rt.Method, fill(rt.Alias))
		if st1 != http.StatusUnauthorized || st1 != st2 || c1 != c2 {
			t.Errorf("%s: /api/v1 %d %q, alias %d %q; want the same 401", rt.Pattern(), st1, c1, st2, c2)
		}
	}
}
