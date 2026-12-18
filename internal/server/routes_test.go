package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/kodbrew/openconsentry/internal/panel"
	"github.com/kodbrew/openconsentry/internal/store"
)

// routePath puts example values into a route path: a real workspace, ids that do not exist.
func routePath(p string) string {
	return strings.NewReplacer(
		"{ws}", "shop",
		"{id}", "8f0c2a4e-6a43-4d0e-9a55-3f1f0c6b2d11",
		"{user}", "1b7e1f3c-0d2a-4f7e-8f55-2c9a6e3b4d22",
		"{n}", "1",
	).Replace(p)
}

type answer struct {
	status int
	code   string
	body   string
}

// send is a panel request with full control over the CSRF token and Origin; an empty origin means the server's own.
func send(c *client, method, path, csrf, origin string) answer {
	c.e.t.Helper()
	var rd io.Reader
	if method != http.MethodGet {
		rd = strings.NewReader("{}")
	}
	req, _ := http.NewRequest(method, c.e.srv.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	if origin == "" {
		origin = c.e.srv.URL
	}
	req.Header.Set("Origin", origin)
	resp, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &e)
	return answer{resp.StatusCode, e.Error.Code, string(raw)}
}

// TestManagementRoutesAndAliases calls every management route under /api/v1 and under its old path, as every kind of
// caller, and requires the same answer from both. Writes are sent only where they must be refused, so nothing changes.
func TestManagementRoutesAndAliases(t *testing.T) {
	e := newEnv(t)
	e.user("root@example.com", "correct horse battery", true)
	root := e.login("root@example.com", "correct horse battery")
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "shop", "name": "Shop"}, nil)
	members := map[string]*client{}
	for _, role := range []string{"viewer", "editor", "publisher", "admin"} {
		email := role + "@example.com"
		e.user(email, role+" password 1", false)
		root.must("POST", "/api/v1/workspaces/shop/members", map[string]any{"email": email, "role": role}, nil)
		members[role] = e.login(email, role+" password 1")
	}
	e.user("out@example.com", "outsider password", false)
	outsider := e.login("out@example.com", "outsider password")

	routes := panel.ManagementRoutes()
	if len(routes) == 0 {
		t.Fatal("no management routes")
	}
	for _, rt := range routes {
		v1, old := routePath(panel.APIPrefix+rt.Path), routePath(rt.Alias)
		if rt.Alias == "" {
			old = v1 // a route added with /api/v1: no old path to compare with
		}
		write := rt.Method != http.MethodGet
		both := func(who string, c *client, csrf, origin string, want int) {
			t.Helper()
			a, b := send(c, rt.Method, v1, csrf, origin), send(c, rt.Method, old, csrf, origin)
			if a.status != b.status || a.code != b.code {
				t.Errorf("%s as %s: /api/v1 %d %q, old path %d %q", rt.Pattern(), who, a.status, a.code, b.status, b.code)
			}
			if a.status == http.StatusOK && a.body != b.body {
				t.Errorf("%s as %s: bodies differ:\n%s\n%s", rt.Pattern(), who, a.body, b.body)
			}
			if a.status == http.StatusNotFound && strings.Contains(a.body, `"route not found"`) {
				t.Errorf("%s as %s: route not found", rt.Pattern(), who)
			}
			if want != 0 && a.status != want {
				t.Errorf("%s as %s: %d %q, want %d", rt.Pattern(), who, a.status, a.code, want)
			}
		}

		both("anonymous", e.anon(), "", "", http.StatusUnauthorized)

		if rt.Auth&panel.AuthCookie == 0 {
			// A route for management tokens only: no session opens it.
			both("root", root, root.csrf, "", http.StatusUnauthorized)
			continue
		}
		for role, c := range members {
			if rt.MinRole == panel.RoleSuperadmin || !store.RoleAtLeast(role, rt.MinRole) {
				both(role, c, c.csrf, "", http.StatusForbidden)
			} else if !write {
				both(role, c, c.csrf, "", 0)
			}
		}
		if rt.MinRole != panel.RoleSuperadmin {
			// Not a member: the workspace does not exist for them.
			both("outsider", outsider, outsider.csrf, "", http.StatusNotFound)
		} else {
			both("outsider", outsider, outsider.csrf, "", http.StatusForbidden)
		}
		if write {
			// A cookie write needs the CSRF token and a same-origin Origin, whatever the role.
			both("root without CSRF", root, "", "", http.StatusForbidden)
			both("root cross-origin", root, root.csrf, "https://evil.example", http.StatusForbidden)
		} else {
			both("root", root, root.csrf, "", 0)
		}
	}
}
