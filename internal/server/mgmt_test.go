package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/panel"
	"github.com/kodbrew/openconsentry/internal/store"
)

// tresp is the answer to a management API call.
type tresp struct {
	status int
	code   string
	raw    []byte
	header http.Header
	json   map[string]any
}

func (r tresp) String() string { return fmt.Sprintf("%d %s", r.status, r.raw) }

// tcall calls the server with a bearer credential. It never stops the test,
// so goroutines may use it.
func tcall(e *env, tok, method, path string, body any, headers map[string]string) tresp {
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	default:
		raw, _ := json.Marshal(b)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return tresp{code: err.Error()}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := tresp{status: resp.StatusCode, raw: raw, header: resp.Header}
	_ = json.Unmarshal(raw, &out.json)
	if e, ok := out.json["error"].(map[string]any); ok {
		out.code, _ = e["code"].(string)
	}
	return out
}

// doH is client.do with extra headers.
func (c *client) doH(method, path string, body any, headers map[string]string) (int, map[string]any) {
	c.e.t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, c.e.srv.URL+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", c.csrf)
	req.Header.Set("Origin", c.e.srv.URL)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var g map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&g)
	return resp.StatusCode, g
}

// mgmtToken stores a management token directly, as the command line does,
// without the panel's mint quota.
func (e *env) mgmtToken(ws *uuid.UUID, scopes ...string) (string, store.MgmtToken) {
	e.t.Helper()
	secret, prefix := auth.NewMgmtToken()
	t, err := e.st.CreateMgmtToken(context.Background(), e.st.Pool, store.NewMgmtToken{WorkspaceID: ws,
		Name: fmt.Sprintf("test %d scopes", len(scopes)), Scopes: scopes, Prefix: prefix, Hash: auth.HashToken(secret),
		By: store.Actor{Via: store.ViaCLI}})
	if err != nil {
		e.t.Fatal(err)
	}
	return secret, t
}

func (e *env) wsID(slug string) *uuid.UUID {
	e.t.Helper()
	ws, err := e.st.WorkspaceBySlug(context.Background(), e.st.Pool, slug)
	if err != nil {
		e.t.Fatal(err)
	}
	return &ws.ID
}

func without(all []string, drop string) []string {
	var out []string
	for _, s := range all {
		if s != drop {
			out = append(out, s)
		}
	}
	return out
}

// wsScopes are the scopes a workspace token can hold.
var wsScopes = without(store.AllScopes, store.ScopeWorkspacesWrite)

// mgmtEnv is a server with a signed-in superadmin, a workspace "shop" made in
// the panel, and an instance token with every scope that made "tokshop".
type mgmtEnv struct {
	*env
	root    *client
	inst    string
	instTok store.MgmtToken
}

func newMgmtEnv(t *testing.T, e *env) *mgmtEnv {
	t.Helper()
	e.user("root@example.com", "correct horse battery", true)
	root := e.login("root@example.com", "correct horse battery")
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "shop", "name": "Shop"}, nil)
	return withTokenShop(t, e, root)
}

// withTokenShop adds the instance token and its workspace "tokshop".
func withTokenShop(t *testing.T, e *env, root *client) *mgmtEnv {
	t.Helper()
	inst, instTok := e.mgmtToken(nil, store.AllScopes...)
	if r := tcall(e, inst, "POST", "/api/v1/workspaces", map[string]any{"slug": "tokshop", "name": "Token shop",
		"default_language": "tr", "languages": []string{"tr", "en"}}, nil); r.status != 201 {
		t.Fatalf("token creates a workspace: %s", r)
	}
	return &mgmtEnv{env: e, root: root, inst: inst, instTok: instTok}
}

// TestMgmtCredentialsDoNotCross: /v1 secret keys and client tokens are
// refused on /api/v1, management tokens on /v1, and old panel paths take no
// bearer at all. /api/v1 sends no CORS headers.
func TestMgmtCredentialsDoNotCross(t *testing.T) {
	s := newShop(t, nil)
	ct := s.clientToken("cust-1")
	tok, _ := s.e.mgmtToken(s.e.wsID("shop"), wsScopes...)
	for _, c := range []struct{ name, cred string }{{"live key", s.key}, {"client token", ct}} {
		for _, p := range []string{"/api/v1/workspaces/shop/documents", "/api/v1/workspaces", "/api/v1/tokens/self"} {
			if r := tcall(s.e, c.cred, "GET", p, nil, nil); r.status != 401 || r.code != "wrong_credential" {
				t.Errorf("%s on %s: %s", c.name, p, r)
			}
		}
	}
	for _, p := range []string{"/v1/documents", "/v1/workspace", "/v1/gates"} {
		if r := tcall(s.e, tok, "GET", p, nil, nil); r.status != 401 {
			t.Errorf("management token on %s: %s", p, r)
		}
	}
	if r := tcall(s.e, tok, "POST", "/v1/client-tokens", map[string]any{"customer": "x"}, nil); r.status != 401 {
		t.Errorf("management token minting a client token: %s", r)
	}
	// The old paths take the session cookie only.
	if r := tcall(s.e, tok, "GET", "/api/w/shop/documents", nil, nil); r.status != 401 || r.code != "wrong_credential" {
		t.Errorf("token on an old path: %s", r)
	}
	for _, h := range []string{"Basic dXNlcjpwdw==", "Bearer", "Bearer oc_mgmt_short", "Bearer " + strings.Repeat("x", 51)} {
		req, _ := http.NewRequest("GET", s.e.srv.URL+"/api/v1/workspaces/shop/documents", nil)
		req.Header.Set("Authorization", h)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Errorf("Authorization %q: %d", h, resp.StatusCode)
		}
	}
	// No CORS, neither on answers nor on preflights.
	for _, method := range []string{"GET", "OPTIONS"} {
		r := tcall(s.e, tok, method, "/api/v1/workspaces/shop/documents", nil, map[string]string{
			"Origin": "https://evil.example", "Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "authorization"})
		for k := range r.header {
			if strings.HasPrefix(strings.ToLower(k), "access-control-") {
				t.Errorf("%s answered with %s", method, k)
			}
		}
	}
}

// TestMgmtBearerNeverReadsTheCookie: with an Authorization header the session
// cookie is ignored, whatever it would allow, and no CSRF token is needed;
// the cookie path keeps its CSRF and Origin checks.
func TestMgmtBearerNeverReadsTheCookie(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	readOnly, _ := m.mgmtToken(m.wsID("shop"), store.ScopeRead)
	call := func(cred string, method, path string, body any) answer {
		t.Helper()
		var rd io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			rd = bytes.NewReader(raw)
		}
		req, _ := http.NewRequest(method, m.srv.URL+path, rd)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", m.root.csrf)
		req.Header.Set("Origin", m.srv.URL)
		req.Header.Set("Authorization", "Bearer "+cred)
		resp, err := m.root.http.Do(req) // sends the superadmin's session cookie
		if err != nil {
			t.Fatal(err)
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
	if a := call("oc_mgmt_"+auth.RandomToken(32), "GET", "/api/v1/workspaces/shop/documents", nil); a.status != 401 || a.code != "token_invalid" {
		t.Errorf("unknown token with a superadmin cookie: %d %s", a.status, a.body)
	}
	if a := call(readOnly, "POST", "/api/v1/workspaces/shop/documents", map[string]any{"key": "x", "name": "x"}); a.status != 403 || a.code != "insufficient_scope" {
		t.Errorf("read-only token with a superadmin cookie: %d %s", a.status, a.body)
	}
	if a := call(readOnly, "GET", "/api/v1/users", nil); a.status != 403 || a.code != "cookie_only" {
		t.Errorf("token on a cookie-only route with a cookie: %d %s", a.status, a.body)
	}
	// A token needs neither a CSRF token nor a same-origin Origin.
	if r := tcall(m.env, m.inst, "POST", "/api/v1/workspaces/tokshop/documents", map[string]any{"key": "terms", "name": "Terms"},
		map[string]string{"Origin": "https://elsewhere.example"}); r.status != 201 {
		t.Errorf("token write: %s", r)
	}
	if a := send(m.root, "POST", "/api/v1/workspaces/shop/documents", "", ""); a.status != 403 {
		t.Errorf("cookie write without CSRF: %d", a.status)
	}
	if a := send(m.root, "POST", "/api/v1/workspaces/shop/documents", m.root.csrf, "https://evil.example"); a.status != 403 {
		t.Errorf("cookie write cross-origin: %d", a.status)
	}
	// Another Authorization scheme (Basic auth added by a proxy in front of
	// the panel) leaves the request to the cookie path.
	req, _ := http.NewRequest("GET", m.srv.URL+"/api/v1/workspaces/shop/documents", nil)
	req.Header.Set("Authorization", "Basic dXNlcjpwYXNz")
	resp, err := m.root.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("cookie request with a Basic Authorization header: %d", resp.StatusCode)
	}
}

// TestMgmtRouteAuthorization walks the whole route table with management
// tokens: a token without the route's scope gets 403 insufficient_scope, one
// with it gets through, cookie-only routes answer 403 cookie_only, and /v1
// keys, client tokens, unknown, revoked and expired tokens get 401.
func TestMgmtRouteAuthorization(t *testing.T) {
	s := newShop(t, nil)
	m := withTokenShop(t, s.e, s.admin)
	ct := s.clientToken("cust-1")
	tokshop := m.wsID("tokshop")
	wsFull, _ := m.mgmtToken(tokshop, wsScopes...)
	revoked, rt := m.mgmtToken(tokshop, wsScopes...)
	if _, err := m.st.RevokeMgmtToken(context.Background(), m.st.Pool, tokshop, rt.ID, store.Actor{Via: store.ViaCLI}); err != nil {
		t.Fatal(err)
	}
	expired, et := m.mgmtToken(nil, store.AllScopes...)
	if _, err := m.st.Pool.Exec(context.Background(), `UPDATE mgmt_tokens SET expires_at = now() - interval '1 second' WHERE id = $1`, et.ID); err != nil {
		t.Fatal(err)
	}
	// Tokens that lack exactly one scope, and workspace tokens with exactly one.
	lackInst, lackWS, onlyWS := map[string]string{}, map[string]string{}, map[string]string{}
	for _, sc := range store.AllScopes {
		lackInst[sc], _ = m.mgmtToken(nil, without(store.AllScopes, sc)...)
		if sc != store.ScopeWorkspacesWrite {
			lackWS[sc], _ = m.mgmtToken(tokshop, without(wsScopes, sc)...)
			onlyWS[sc], _ = m.mgmtToken(tokshop, sc)
		}
	}
	instance := func(rt panel.Route) bool { return rt.MinRole == panel.RoleSuperadmin || rt.MinRole == "" }
	for _, rt := range panel.ManagementRoutes() {
		p := strings.NewReplacer("{ws}", "tokshop", "{id}", "8f0c2a4e-6a43-4d0e-9a55-3f1f0c6b2d11",
			"{user}", "1b7e1f3c-0d2a-4f7e-8f55-2c9a6e3b4d22", "{n}", "1").Replace(panel.APIPrefix + rt.Path)
		var b any
		if rt.Method != http.MethodGet {
			b = "{}"
		}
		expect := func(who, tok string, want int, code string) {
			t.Helper()
			r := tcall(m.env, tok, rt.Method, p, b, nil)
			if r.status != want || r.code != code {
				t.Errorf("%s as %s: %s; want %d %s", rt.Pattern(), who, r, want, code)
			}
		}
		passes := func(who, tok string) {
			t.Helper()
			r := tcall(m.env, tok, rt.Method, p, b, nil)
			if r.status == 401 || r.status == 403 || r.status == 429 || strings.Contains(string(r.raw), "route not found") {
				t.Errorf("%s as %s: %s; want the route's own answer", rt.Pattern(), who, r)
			}
		}
		expect("a /v1 key", s.key, 401, "wrong_credential")
		expect("a client token", ct, 401, "wrong_credential")
		expect("a revoked token", revoked, 401, "token_invalid")
		expect("an expired token", expired, 401, "token_expired")
		if rt.Auth&panel.AuthToken != 0 && rt.Method == http.MethodGet {
			// Few of these: unknown tokens count against the client's address.
			expect("an unknown token", "oc_mgmt_"+auth.RandomToken(32), 401, "token_invalid")
		}

		full := wsFull
		if instance(rt) {
			full = m.inst
		}
		switch {
		case rt.CookieOnly():
			expect("a token with every scope", full, 403, "cookie_only")
		case rt.Scope == panel.ScopeAnyToken:
			passes("a read token", onlyWS[store.ScopeRead])
		case rt.Scope == panel.ScopeSelf:
			// Another token's id is refused; revoking itself is in TestMgmtAudit.
			expect("another token", full, 403, "insufficient_scope")
		case instance(rt):
			expect("an instance token without "+rt.Scope, lackInst[rt.Scope], 403, "insufficient_scope")
			passes("the instance token that made the workspace", m.inst)
		default:
			expect("a workspace token without "+rt.Scope, lackWS[rt.Scope], 403, "insufficient_scope")
			passes("a workspace token with only "+rt.Scope, onlyWS[rt.Scope])
		}
	}
	// Tokens cannot create tokens.
	for _, p := range []string{"/api/v1/tokens", "/api/v1/workspaces/tokshop/tokens"} {
		if r := tcall(m.env, m.inst, "POST", p, map[string]any{"name": "x", "scopes": []string{"read"}}, nil); r.status != 403 || r.code != "cookie_only" {
			t.Errorf("token creating a token at %s: %s", p, r)
		}
	}
	// keys:write mints application keys only; an import key needs the panel.
	if r := tcall(m.env, wsFull, "POST", "/api/v1/workspaces/tokshop/keys", map[string]any{"name": "imp", "mode": "live", "purpose": "import"}, nil); r.status != 403 || r.code != "cookie_only" {
		t.Errorf("token creating an import key: %s", r)
	}
	if r := tcall(m.env, wsFull, "POST", "/api/v1/workspaces/tokshop/keys", map[string]any{"name": "app", "mode": "live", "purpose": "app"}, nil); r.status != 201 {
		t.Errorf("token creating an app key: %s", r)
	}
	// A document's category needs documents:publish inside the transaction too.
	if r := tcall(m.env, onlyWS[store.ScopeDocumentsWrite], "POST", "/api/v1/workspaces/tokshop/documents",
		map[string]any{"key": "cat", "name": "Cat", "category": "contract"}, nil); r.status != 403 || r.code != "insufficient_scope" {
		t.Errorf("category without documents:publish: %s", r)
	}
}

// TestMgmtTokensSeeNoPersonalData seeds customer decisions and people's
// email addresses, then calls every route a token can read and checks that
// none of it comes back: customer data and people stay with the panel.
func TestMgmtTokensSeeNoPersonalData(t *testing.T) {
	s := newShop(t, nil)
	pub := s.member("pii-publisher@example.com", "publisher")
	var d store.Document
	pub.must("POST", "/api/v1/workspaces/shop/documents", map[string]any{"key": "terms", "name": "Terms"}, &d)
	var draft store.Version
	pub.must("POST", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/draft", nil, &draft)
	var saved struct {
		Version store.Version `json:"version"`
	}
	pub.must("PUT", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/draft", map[string]any{"revision": draft.Revision,
		"contents": []map[string]any{{"language": "tr", "title": "Koşullar", "body_html": "<p>Metin</p>"}}}, &saved)
	pub.must("POST", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/draft/publish", map[string]any{"revision": saved.Version.Revision}, nil)
	s.gate("signup", d)
	const customer, agent, ip = "pii-customer-7781", "PII-Agent/9.9", "203.0.113.77"
	st, res := s.api("POST", "/v1/gates/signup/check", map[string]any{"customer": customer})
	if st != 200 {
		t.Fatalf("check: %d %v", st, res)
	}
	var ds []any
	for _, p := range res["pending"].([]any) {
		p := p.(map[string]any)
		ds = append(ds, map[string]any{"document": p["document"], "version_id": p["version_id"], "sha256": p["sha256"], "action": "accept"})
	}
	if st, g := s.api("POST", "/v1/consents", map[string]any{"customer": customer, "gate": "signup", "idempotency_key": "pii-1",
		"decisions": ds, "ip": ip, "user_agent": agent}); st != 201 {
		t.Fatalf("record: %d %v", st, g)
	}
	// Start a new draft so drafts by a person show up too.
	pub.must("POST", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/draft", nil, nil)
	var gates struct {
		Gates []store.Gate `json:"gates"`
	}
	s.admin.must("GET", "/api/v1/workspaces/shop/gates", nil, &gates)
	tok, _ := s.e.mgmtToken(s.e.wsID("shop"), wsScopes...)
	ids := strings.NewReplacer("{ws}", "shop", "{id}", d.ID.String(), "{n}", "1")
	personal := []string{customer, agent, ip, "@example.com"}
	// People's ids are personal too: every user id may not appear.
	uids, err := s.e.st.Pool.Query(context.Background(), `SELECT id::text FROM users`)
	if err != nil {
		t.Fatal(err)
	}
	for uids.Next() {
		var id string
		if err := uids.Scan(&id); err != nil {
			t.Fatal(err)
		}
		personal = append(personal, id)
	}
	uids.Close()
	// A token a person made in the panel does not show that person to itself.
	var made struct {
		Secret string `json:"secret"`
	}
	s.admin.must("POST", "/api/v1/workspaces/shop/tokens", map[string]any{"name": "panel-made", "scopes": []string{store.ScopeRead}}, &made)
	if r := tcall(s.e, made.Secret, "GET", "/api/v1/tokens/self", nil, nil); r.status != 200 {
		t.Errorf("self of a panel-made token: %s", r)
	} else {
		for _, v := range personal {
			if strings.Contains(string(r.raw), v) {
				t.Errorf("tokens/self shows %q: %s", v, r.raw)
			}
		}
	}
	for _, rt := range panel.ManagementRoutes() {
		if rt.CookieOnly() || (rt.Method != http.MethodGet && rt.Pattern() != "POST /api/v1/workspaces/{ws}/gates/{id}/preview") {
			continue
		}
		p := ids.Replace(panel.APIPrefix + rt.Path)
		var body any
		if strings.Contains(rt.Path, "/gates/{id}") {
			p = strings.Replace(panel.APIPrefix+rt.Path, "{id}", gates.Gates[0].ID.String(), 1)
			p = strings.Replace(p, "{ws}", "shop", 1)
			body = map[string]any{}
		}
		for _, q := range []string{"", "?mode=live"} {
			r := tcall(s.e, tok, rt.Method, p+q, body, nil)
			if r.status != 200 {
				t.Errorf("%s: %s", rt.Pattern(), r)
				continue
			}
			for _, v := range personal {
				if strings.Contains(string(r.raw), v) {
					t.Errorf("%s shows %q to a token: %s", rt.Pattern(), v, r.raw)
				}
			}
		}
	}
	// The panel still sees them where it did.
	var ov map[string]any
	s.admin.must("GET", "/api/v1/workspaces/shop/overview", nil, &ov)
	if raw, _ := json.Marshal(ov); !strings.Contains(string(raw), customer) {
		t.Errorf("the panel's overview lost its events: %s", raw)
	}
	// A gate preview for a named customer is panel only.
	if r := tcall(s.e, tok, "POST", "/api/v1/workspaces/shop/gates/"+gates.Gates[0].ID.String()+"/preview",
		map[string]any{"customer": customer}, nil); r.status != 403 || r.code != "cookie_only" {
		t.Errorf("token previewing for a customer: %s", r)
	}
}

// TestMgmtOwnedOnly: an instance token reaches only the workspaces it
// created, which get no member; a workspace token only its own workspace.
func TestMgmtOwnedOnly(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	other, _ := m.mgmtToken(nil, store.AllScopes...)
	shopTok, _ := m.mgmtToken(m.wsID("shop"), wsScopes...)
	var n int
	if err := m.st.Pool.QueryRow(context.Background(), `SELECT count(*) FROM workspace_members WHERE workspace_id = $1`, *m.wsID("tokshop")).Scan(&n); err != nil || n != 0 {
		t.Fatalf("members of a token's workspace: %d %v", n, err)
	}
	for _, c := range []struct {
		who, tok, method, path string
		body                   any
	}{
		{"another instance token", other, "GET", "/api/v1/workspaces/tokshop/settings", nil},
		{"another instance token", other, "PATCH", "/api/v1/workspaces/tokshop", map[string]any{"ai_translation": true}},
		{"another instance token", other, "POST", "/api/v1/workspaces/tokshop/archive", map[string]any{"archived": true}},
		{"another instance token", other, "POST", "/api/v1/workspaces/tokshop/documents", map[string]any{"key": "x", "name": "x"}},
		{"the creating token", m.inst, "GET", "/api/v1/workspaces/shop/settings", nil},
		{"the creating token", m.inst, "PATCH", "/api/v1/workspaces/shop", map[string]any{"ai_translation": true}},
		{"the creating token", m.inst, "GET", "/api/v1/workspaces/nope/settings", nil},
		{"a workspace token of shop", shopTok, "GET", "/api/v1/workspaces/tokshop/settings", nil},
	} {
		if r := tcall(m.env, c.tok, c.method, c.path, c.body, nil); r.status != 404 || r.code != "not_found" {
			t.Errorf("%s: %s %s: %s", c.who, c.method, c.path, r)
		}
	}
	list := func(tok string) []string {
		t.Helper()
		r := tcall(m.env, tok, "GET", "/api/v1/workspaces", nil, nil)
		out := []string{}
		ws, ok := r.json["workspaces"].([]any)
		if !ok {
			t.Fatalf("list: %s", r)
		}
		for _, w := range ws {
			out = append(out, w.(map[string]any)["slug"].(string))
		}
		return out
	}
	if got := list(m.inst); !slices.Equal(got, []string{"tokshop"}) {
		t.Errorf("creating token lists %v", got)
	}
	if got := list(other); len(got) != 0 {
		t.Errorf("another instance token lists %v", got)
	}
	if got := list(shopTok); !slices.Equal(got, []string{"shop"}) {
		t.Errorf("workspace token lists %v", got)
	}
	var all struct {
		Workspaces []store.Workspace `json:"workspaces"`
	}
	m.root.must("GET", "/api/v1/workspaces", nil, &all)
	if len(all.Workspaces) != 2 {
		t.Errorf("superadmin lists %d workspaces", len(all.Workspaces))
	}
	m.root.must("GET", "/api/v1/workspaces/tokshop/settings", nil, nil)
}

// TestMgmtRevokedAndExpired: revoked and expired tokens get 401; a token can
// revoke itself and nothing else; last use is recorded.
func TestMgmtRevokedAndExpired(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	ctx := context.Background()
	tok, tt := m.mgmtToken(m.wsID("tokshop"), store.ScopeRead)
	if r := tcall(m.env, tok, "GET", "/api/v1/tokens/self", nil, nil); r.status != 200 || r.json["token"].(map[string]any)["id"] != tt.ID.String() {
		t.Fatalf("self: %s", r)
	}
	cur, err := m.st.MgmtTokenByID(ctx, m.st.Pool, tt.ID)
	if err != nil || cur.LastUsedAt == nil {
		t.Fatalf("last_used_at after use: %v %v", cur.LastUsedAt, err)
	}
	for _, p := range []string{"/api/v1/tokens/" + m.instTok.ID.String(), "/api/v1/workspaces/tokshop/tokens/" + m.instTok.ID.String()} {
		if r := tcall(m.env, tok, "DELETE", p, nil, nil); r.status != 403 {
			t.Errorf("revoking another token at %s: %s", p, r)
		}
	}
	if r := tcall(m.env, tok, "DELETE", "/api/v1/tokens/"+tt.ID.String(), nil, nil); r.status != 200 {
		t.Fatalf("self revoke: %s", r)
	}
	if r := tcall(m.env, tok, "GET", "/api/v1/workspaces/tokshop/settings", nil, nil); r.status != 401 || r.code != "token_invalid" {
		t.Errorf("revoked: %s", r)
	}
	exp, et := m.mgmtToken(nil, store.ScopeRead)
	if r := tcall(m.env, exp, "GET", "/api/v1/workspaces", nil, nil); r.status != 200 {
		t.Fatalf("before expiry: %s", r)
	}
	if _, err := m.st.Pool.Exec(ctx, `UPDATE mgmt_tokens SET expires_at = now() - interval '1 second' WHERE id = $1`, et.ID); err != nil {
		t.Fatal(err)
	}
	if r := tcall(m.env, exp, "GET", "/api/v1/workspaces", nil, nil); r.status != 401 || r.code != "token_expired" {
		t.Errorf("expired: %s", r)
	}
	// The superadmin revokes instance tokens; a workspace admin the workspace's.
	if st, g := m.root.do("DELETE", "/api/v1/tokens/"+m.instTok.ID.String(), nil, nil); st != 200 {
		t.Fatalf("superadmin revoke: %d %v", st, g)
	}
	if r := tcall(m.env, m.inst, "GET", "/api/v1/workspaces", nil, nil); r.status != 401 {
		t.Errorf("after superadmin revoke: %s", r)
	}
	ws, wt := m.mgmtToken(m.wsID("shop"), store.ScopeRead)
	if st, _ := m.root.do("DELETE", "/api/v1/tokens/"+wt.ID.String(), nil, nil); st != 404 {
		t.Errorf("instance path revoking a workspace token: %d", st)
	}
	m.root.must("DELETE", "/api/v1/workspaces/shop/tokens/"+wt.ID.String(), nil, nil)
	if r := tcall(m.env, ws, "GET", "/api/v1/workspaces/shop/settings", nil, nil); r.status != 401 {
		t.Errorf("after workspace admin revoke: %s", r)
	}
	var revokes int
	if err := m.st.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'mgmt_token.revoked'`).Scan(&revokes); err != nil || revokes != 3 {
		t.Errorf("revocations audited: %d %v", revokes, err)
	}
}

// TestMgmtRevokeRacesWrite: a write that passed the middleware while a
// revocation was being committed is refused by the check inside its own
// transaction, and changes nothing.
func TestMgmtRevokeRacesWrite(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	ctx := context.Background()
	tok, tt := m.mgmtToken(m.wsID("tokshop"), store.ScopeDocumentsWrite, store.ScopeRead)
	// Use it once, so last_used_at is fresh and the write does not update it.
	if r := tcall(m.env, tok, "GET", "/api/v1/workspaces/tokshop/documents", nil, nil); r.status != 200 {
		t.Fatal(r)
	}
	tx, err := m.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `UPDATE mgmt_tokens SET revoked_at = now() WHERE id = $1`, tt.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan tresp, 1)
	go func() {
		done <- tcall(m.env, tok, "POST", "/api/v1/workspaces/tokshop/documents", map[string]any{"key": "raced", "name": "Raced"}, nil)
	}()
	// The middleware read the committed row (not revoked yet); the write's
	// transaction now waits for the revocation's row lock.
	waiting := false
	for i := 0; i < 500 && !waiting; i++ {
		var n int
		if err := m.st.Pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()
			AND wait_event_type = 'Lock' AND query LIKE '%FROM mgmt_tokens WHERE id = $1 FOR SHARE%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if waiting = n > 0; !waiting {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if !waiting {
		t.Fatal("the write never waited for the token row")
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if r := <-done; r.status != 401 || r.code != "token_invalid" {
		t.Fatalf("write racing a revocation: %s", r)
	}
	var n int
	if err := m.st.Pool.QueryRow(ctx, `SELECT count(*) FROM documents WHERE key = 'raced'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("document written: %d %v", n, err)
	}
}

// TestMgmtAudit runs every state-changing route a token can call and checks
// that each wrote an audit row with the token as actor and via "token".
func TestMgmtAudit(t *testing.T) {
	f := newFakeProviders(t)
	m := newMgmtEnv(t, newEnvWith(t, f.configure))
	ctx := context.Background()
	tokshop := m.wsID("tokshop")
	selfWS, selfWSTok := m.mgmtToken(tokshop, store.ScopeRead)
	selfInst, selfInstTok := m.mgmtToken(nil, store.ScopeRead)

	// Writes that change nothing and so write no audit row.
	noState := map[string]bool{
		"POST /api/v1/workspaces/{ws}/preview":            true, // sanitizes posted HTML
		"POST /api/v1/workspaces/{ws}/gates/{id}/preview": true, // runs in a rolled-back transaction
		"POST /api/v1/workspaces/{ws}/verify":             true, // reads the evidence chain
	}
	var lastID int64
	if err := m.st.Pool.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM audit_log`).Scan(&lastID); err != nil {
		t.Fatal(err)
	}
	done := map[string]bool{}
	step := func(pattern, tok string, tokID uuid.UUID, method, path string, body any, want int) tresp {
		t.Helper()
		r := tcall(m.env, tok, method, path, body, nil)
		if r.status != want {
			t.Fatalf("%s: %s", pattern, r)
		}
		rows, err := m.st.Pool.Query(ctx, `SELECT id, token_id, coalesce(via, ''), user_id IS NULL FROM audit_log WHERE id > $1 ORDER BY id`, lastID)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for rows.Next() {
			var id int64
			var via string
			var tid *uuid.UUID
			var noUser bool
			if err := rows.Scan(&id, &tid, &via, &noUser); err != nil {
				t.Fatal(err)
			}
			lastID = id
			if tid != nil && *tid == tokID && via == "token" && noUser {
				found = true
			}
		}
		rows.Close()
		if !found {
			t.Errorf("%s wrote no audit row for the token", pattern)
		}
		done[pattern] = true
		return r
	}
	inst, instID := m.inst, m.instTok.ID
	W := "/api/v1/workspaces/tokshop"
	step("POST /api/v1/workspaces", inst, instID, "POST", "/api/v1/workspaces", map[string]any{"slug": "second", "name": "Second"}, 201)
	step("PATCH /api/v1/workspaces/{ws}", inst, instID, "PATCH", W, map[string]any{"ai_translation": true}, 200)
	step("POST /api/v1/workspaces/{ws}/archive", inst, instID, "POST", W+"/archive", map[string]any{"archived": false}, 200)
	step("PATCH /api/v1/workspaces/{ws}/settings", inst, instID, "PATCH", W+"/settings",
		map[string]any{"name": "Token shop 2", "default_language": "tr", "languages": []string{"tr", "en"}}, 200)
	step("PUT /api/v1/workspaces/{ws}/appearance", inst, instID, "PUT", W+"/appearance", map[string]any{"corner_radius": 8}, 200)
	r := step("POST /api/v1/workspaces/{ws}/documents", inst, instID, "POST", W+"/documents", map[string]any{"key": "terms", "name": "Terms"}, 201)
	docID := r.json["id"].(string)
	D := W + "/documents/" + docID
	step("PATCH /api/v1/workspaces/{ws}/documents/{id}", inst, instID, "PATCH", D, map[string]any{"name": "Terms of use"}, 200)
	var doc struct {
		Versions []store.Version `json:"versions"`
	}
	if err := json.Unmarshal(tcall(m.env, inst, "GET", D, nil, nil).raw, &doc); err != nil || len(doc.Versions) == 0 {
		t.Fatalf("document: %v", err)
	}
	r = step("PUT /api/v1/workspaces/{ws}/documents/{id}/draft", inst, instID, "PUT", D+"/draft", map[string]any{"revision": doc.Versions[0].Revision,
		"contents": []map[string]any{{"language": "tr", "title": "Koşullar", "body_html": "<p>Metin</p>"}}}, 200)
	rev := r.json["version"].(map[string]any)["revision"]
	step("POST /api/v1/workspaces/{ws}/documents/{id}/draft/publish", inst, instID, "POST", D+"/draft/publish", map[string]any{"revision": rev}, 200)
	step("POST /api/v1/workspaces/{ws}/documents/{id}/draft", inst, instID, "POST", D+"/draft", nil, 200)
	step("DELETE /api/v1/workspaces/{ws}/documents/{id}/draft", inst, instID, "DELETE", D+"/draft", nil, 200)
	step("POST /api/v1/workspaces/{ws}/documents/{id}/translate", inst, instID, "POST", D+"/translate",
		map[string]any{"from": "tr", "to": "en", "provider": "deepl", "title": "Koşullar", "html": "<p>Metin</p>"}, 200)
	step("PUT /api/v1/workspaces/{ws}/documents/{id}/public-link", inst, instID, "PUT", D+"/public-link", map[string]any{"enabled": true}, 200)
	r = step("POST /api/v1/workspaces/{ws}/gates", inst, instID, "POST", W+"/gates", map[string]any{"key": "signup", "name": "Signup",
		"documents": []map[string]any{{"document_id": docID, "required": true}}}, 201)
	gateID := r.json["id"].(string)
	step("PUT /api/v1/workspaces/{ws}/gates/{id}", inst, instID, "PUT", W+"/gates/"+gateID, map[string]any{"key": "signup", "name": "Sign up",
		"documents": []map[string]any{{"document_id": docID, "required": true}}}, 200)
	step("DELETE /api/v1/workspaces/{ws}/gates/{id}", inst, instID, "DELETE", W+"/gates/"+gateID, nil, 200)
	r = step("POST /api/v1/workspaces/{ws}/keys", inst, instID, "POST", W+"/keys", map[string]any{"name": "backend", "mode": "live"}, 201)
	keyID := r.json["key"].(map[string]any)["id"].(string)
	step("DELETE /api/v1/workspaces/{ws}/keys/{id}", inst, instID, "DELETE", W+"/keys/"+keyID, nil, 200)
	step("POST /api/v1/workspaces/{ws}/documents/{id}/archive", inst, instID, "POST", D+"/archive", nil, 200)
	step("POST /api/v1/workspaces/{ws}/documents/{id}/restore", inst, instID, "POST", D+"/restore", nil, 200)
	step("DELETE /api/v1/workspaces/{ws}/tokens/{id}", selfWS, selfWSTok.ID, "DELETE", W+"/tokens/"+selfWSTok.ID.String(), nil, 200)
	step("DELETE /api/v1/tokens/{id}", selfInst, selfInstTok.ID, "DELETE", "/api/v1/tokens/"+selfInstTok.ID.String(), nil, 200)

	for _, rt := range panel.ManagementRoutes() {
		if rt.Method == http.MethodGet || rt.CookieOnly() || noState[rt.Pattern()] {
			continue
		}
		if !done[rt.Pattern()] {
			t.Errorf("%s: a state-changing token route this test does not cover", rt.Pattern())
		}
	}
	// What the token wrote is attributed to it, never to a person.
	var byUser, byToken int
	if err := m.st.Pool.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE created_by IS NOT NULL OR updated_by IS NOT NULL OR published_by IS NOT NULL),
		count(*) FILTER (WHERE created_by_token = $1 AND updated_by_token = $1 AND published_by_token = $1)
		FROM document_versions WHERE document_id = $2`, instID, docID).Scan(&byUser, &byToken); err != nil {
		t.Fatal(err)
	}
	if byUser != 0 || byToken != 1 {
		t.Errorf("versions by a person %d, by the token %d", byUser, byToken)
	}
	var keyTok *uuid.UUID
	if err := m.st.Pool.QueryRow(ctx, `SELECT created_by_token FROM api_keys WHERE id = $1`, keyID).Scan(&keyTok); err != nil || keyTok == nil || *keyTok != instID {
		t.Errorf("key creator %v %v", keyTok, err)
	}
	// The audit list names the token.
	var audit struct {
		Entries []store.AuditEntry `json:"entries"`
	}
	m.root.must("GET", "/api/v1/workspaces/tokshop/audit", nil, &audit)
	first := audit.Entries[len(audit.Entries)-1] // oldest: workspace.created
	if first.Action != "workspace.created" || first.Actor.Type != "token" || first.Actor.TokenPrefix != m.instTok.Prefix || first.Via != "token" {
		t.Errorf("audit entry: %+v", first)
	}
}

// TestMgmtArchivedWorkspace: writes to an archived workspace answer 409, for
// tokens as for the panel; reads and restoring still work.
func TestMgmtArchivedWorkspace(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	ws, _ := m.mgmtToken(m.wsID("tokshop"), wsScopes...)
	if r := tcall(m.env, m.inst, "POST", "/api/v1/workspaces/tokshop/archive", map[string]any{"archived": true}, nil); r.status != 200 {
		t.Fatal(r)
	}
	for _, tok := range []string{m.inst, ws} {
		if r := tcall(m.env, tok, "POST", "/api/v1/workspaces/tokshop/documents", map[string]any{"key": "x", "name": "x"}, nil); r.status != 409 || r.code != "workspace_archived" {
			t.Errorf("write to an archived workspace: %s", r)
		}
		if r := tcall(m.env, tok, "GET", "/api/v1/workspaces/tokshop/documents", nil, nil); r.status != 200 {
			t.Errorf("read of an archived workspace: %s", r)
		}
	}
	if r := tcall(m.env, m.inst, "POST", "/api/v1/workspaces/tokshop/archive", map[string]any{"archived": false}, nil); r.status != 200 {
		t.Fatal(r)
	}
	if r := tcall(m.env, ws, "POST", "/api/v1/workspaces/tokshop/documents", map[string]any{"key": "x", "name": "x"}, nil); r.status != 201 {
		t.Errorf("write after restore: %s", r)
	}
}

// TestMgmtIdempotency: create routes replay a repeated Idempotency-Key,
// refuse it for another request, never store a secret, and keep no failed
// request.
func TestMgmtIdempotency(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	ctx := context.Background()
	W := "/api/v1/workspaces/tokshop"
	key := map[string]string{"Idempotency-Key": "create-terms-1"}
	a := tcall(m.env, m.inst, "POST", W+"/documents", map[string]any{"key": "terms", "name": "Terms"}, key)
	b := tcall(m.env, m.inst, "POST", W+"/documents", map[string]any{"key": "terms", "name": "Terms"}, key)
	if a.status != 201 || b.status != 201 || !bytes.Equal(a.raw, b.raw) || b.header.Get("Idempotent-Replayed") != "true" || a.header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("replay: %s / %s", a, b)
	}
	if r := tcall(m.env, m.inst, "POST", W+"/documents", map[string]any{"key": "other", "name": "Other"}, key); r.status != 409 || r.code != "idempotency_mismatch" {
		t.Errorf("same key, other body: %s", r)
	}
	// A key belongs to its caller: another token may use the same one.
	other, _ := m.mgmtToken(m.wsID("tokshop"), wsScopes...)
	if r := tcall(m.env, other, "POST", W+"/documents", map[string]any{"key": "terms2", "name": "Terms"}, key); r.status != 201 {
		t.Errorf("same key, other token: %s", r)
	}
	// A failed request is not stored; the key then works for the fixed one.
	gk := map[string]string{"Idempotency-Key": "gate-1"}
	if r := tcall(m.env, m.inst, "POST", W+"/gates", map[string]any{"key": "signup", "name": "Signup",
		"documents": []map[string]any{{"document_id": uuid.NewString(), "required": true}}}, gk); r.status < 400 || r.status >= 500 {
		t.Fatalf("gate with an unknown document: %s", r)
	}
	if r := tcall(m.env, m.inst, "POST", W+"/gates", map[string]any{"key": "signup", "name": "Signup", "documents": []any{}}, gk); r.status != 201 {
		t.Errorf("same key after a failure: %s", r)
	}
	// A secret is never stored; its replay names the key instead.
	kh := map[string]string{"Idempotency-Key": "key-1"}
	k := tcall(m.env, m.inst, "POST", W+"/keys", map[string]any{"name": "backend", "mode": "live"}, kh)
	if k.status != 201 {
		t.Fatalf("key: %s", k)
	}
	secret := k.json["secret"].(string)
	id := k.json["key"].(map[string]any)["id"].(string)
	if r := tcall(m.env, m.inst, "POST", W+"/keys", map[string]any{"name": "backend", "mode": "live"}, kh); r.status != 409 ||
		r.code != "secret_not_replayable" || r.json["error"].(map[string]any)["details"].(map[string]any)["id"] != id {
		t.Errorf("secret replay: %s", r)
	}
	// The same for a token created in the panel.
	th := map[string]string{"Idempotency-Key": "tok-1"}
	st1, g1 := m.root.doH("POST", "/api/v1/tokens", map[string]any{"name": "ci", "scopes": []string{"read"}}, th)
	st2, g2 := m.root.doH("POST", "/api/v1/tokens", map[string]any{"name": "ci", "scopes": []string{"read"}}, th)
	if st1 != 201 || st2 != 409 || g2["error"].(map[string]any)["code"] != "secret_not_replayable" ||
		g2["error"].(map[string]any)["details"].(map[string]any)["id"] != g1["token"].(map[string]any)["id"] {
		t.Errorf("token replay: %d %v / %d %v", st1, g1, st2, g2)
	}
	var stored string
	if err := m.st.Pool.QueryRow(ctx, `SELECT string_agg(response::text, ' ') FROM mgmt_requests`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, secret) || strings.Contains(stored, g1["secret"].(string)) || strings.Contains(stored, `\"secret\"`) {
		t.Errorf("a secret was stored: %s", stored)
	}
	if r := tcall(m.env, m.inst, "POST", W+"/documents", map[string]any{"key": "x", "name": "x"},
		map[string]string{"Idempotency-Key": strings.Repeat("k", 201)}); r.status != 400 {
		t.Errorf("long key: %s", r)
	}
	// Parallel requests with one key create one document; all get its answer.
	var wg sync.WaitGroup
	res := make([]tresp, 8)
	pk := map[string]string{"Idempotency-Key": "parallel"}
	for i := range res {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[i] = tcall(m.env, m.inst, "POST", W+"/documents", map[string]any{"key": "par", "name": "Parallel"}, pk)
		}()
	}
	wg.Wait()
	for _, r := range res {
		if r.status != 201 || !bytes.Equal(r.raw, res[0].raw) {
			t.Errorf("parallel: %s", r)
		}
	}
	var n int
	if err := m.st.Pool.QueryRow(ctx, `SELECT count(*) FROM documents WHERE key = 'par'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("parallel created %d documents: %v", n, err)
	}
	// A request that committed but whose answer was not stored.
	body := map[string]any{"key": "lost", "name": "Lost"}
	lk := map[string]string{"Idempotency-Key": "lost"}
	if r := tcall(m.env, m.inst, "POST", W+"/documents", body, lk); r.status != 201 {
		t.Fatal(r)
	}
	if _, err := m.st.Pool.Exec(ctx, `UPDATE mgmt_requests SET status = NULL, response = NULL WHERE actor = $1 AND key_hash = sha256('lost'::bytea)`, m.instTok.ID); err != nil {
		t.Fatal(err)
	}
	if r := tcall(m.env, m.inst, "POST", W+"/documents", body, lk); r.status != 409 || r.code != "idempotency_result_unknown" {
		t.Errorf("unknown result: %s", r)
	}
}

// TestMgmtMintQuota: a creator makes at most 20 keys and tokens per hour.
func TestMgmtMintQuota(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	W := "/api/v1/workspaces/tokshop"
	for i := 0; i < 20; i++ {
		if r := tcall(m.env, m.inst, "POST", W+"/keys", map[string]any{"name": fmt.Sprintf("k%d", i), "mode": "test"}, nil); r.status != 201 {
			t.Fatalf("key %d: %s", i, r)
		}
	}
	r := tcall(m.env, m.inst, "POST", W+"/keys", map[string]any{"name": "one too many", "mode": "test"}, nil)
	if r.status != 429 || r.code != "rate_limited" || r.header.Get("Retry-After") == "" {
		t.Fatalf("21st key: %s", r)
	}
	// Another token has its own quota.
	other, _ := m.mgmtToken(m.wsID("tokshop"), store.ScopeKeysWrite)
	if r := tcall(m.env, other, "POST", W+"/keys", map[string]any{"name": "other", "mode": "test"}, nil); r.status != 201 {
		t.Errorf("another token: %s", r)
	}
	// People are counted too, keys and tokens together.
	for i := 0; i < 10; i++ {
		m.root.must("POST", "/api/v1/workspaces/shop/keys", map[string]any{"name": fmt.Sprintf("k%d", i), "mode": "test"}, nil)
		m.root.must("POST", "/api/v1/workspaces/shop/tokens", map[string]any{"name": fmt.Sprintf("t%d", i), "scopes": []string{"read"}}, nil)
	}
	if st, g := m.root.do("POST", "/api/v1/tokens", map[string]any{"name": "one too many", "scopes": []string{"read"}}, nil); st != 429 {
		t.Errorf("21st by a person: %d %v", st, g)
	}
}

// TestMgmtRateLimits: the per-token write limit, and the per-address limit on
// unknown tokens.
func TestMgmtRateLimits(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	tok, _ := m.mgmtToken(m.wsID("tokshop"), store.ScopeSettingsWrite, store.ScopeRead)
	for i := 0; i < 60; i++ {
		if r := tcall(m.env, tok, "PATCH", "/api/v1/workspaces/tokshop/settings", `{"name":""}`, nil); r.status != 400 {
			t.Fatalf("write %d: %s", i, r)
		}
	}
	r := tcall(m.env, tok, "PATCH", "/api/v1/workspaces/tokshop/settings", `{"name":""}`, nil)
	if r.status != 429 || r.code != "rate_limited" || r.header.Get("Retry-After") != "60" {
		t.Fatalf("61st write: %s", r)
	}
	if r := tcall(m.env, tok, "GET", "/api/v1/workspaces/tokshop/settings", nil, nil); r.status != 200 {
		t.Errorf("reads go on: %s", r)
	}
	// Guessing: after 30 unknown tokens further guesses from the address are
	// refused for a while. Valid tokens from the same address (often a proxy
	// many clients share) go on, so guessing cannot lock automation out.
	for i := 0; i < 30; i++ {
		if r := tcall(m.env, "oc_mgmt_"+auth.RandomToken(32), "GET", "/api/v1/workspaces", nil, nil); r.status != 401 {
			t.Fatalf("guess %d: %s", i, r)
		}
	}
	if r := tcall(m.env, "oc_mgmt_"+auth.RandomToken(32), "GET", "/api/v1/workspaces", nil, nil); r.status != 429 || r.header.Get("Retry-After") == "" {
		t.Errorf("31st guess: %s", r)
	}
	if r := tcall(m.env, m.inst, "GET", "/api/v1/workspaces", nil, nil); r.status != 200 {
		t.Errorf("a valid token after 30 guesses from its address: %s", r)
	}
	m.root.must("GET", "/api/v1/workspaces", nil, nil) // the panel goes on
}

// TestMgmtBodyLimit: token writes take at most 64 KiB, draft text more.
func TestMgmtBodyLimit(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	W := "/api/v1/workspaces/tokshop"
	big := strings.Repeat("a", 70<<10)
	if r := tcall(m.env, m.inst, "POST", W+"/documents", map[string]any{"key": "x", "name": "x", "description": big}, nil); r.status != 413 {
		t.Errorf("70 KiB create: %s", r)
	}
	r := tcall(m.env, m.inst, "POST", W+"/documents", map[string]any{"key": "terms", "name": "Terms"}, nil)
	if r.status != 201 {
		t.Fatal(r)
	}
	D := W + "/documents/" + r.json["id"].(string)
	var doc struct {
		Versions []store.Version `json:"versions"`
	}
	_ = json.Unmarshal(tcall(m.env, m.inst, "GET", D, nil, nil).raw, &doc)
	html := "<p>" + strings.Repeat("Metin ", 30000) + "</p>"
	if r := tcall(m.env, m.inst, "PUT", D+"/draft", map[string]any{"revision": doc.Versions[0].Revision,
		"contents": []map[string]any{{"language": "tr", "title": "Koşullar", "body_html": html}}}, nil); r.status != 200 {
		t.Errorf("large draft: %d", r.status)
	}
}

// TestMgmtTokenCreation: who may create which token in the panel, what the
// list shows, and that a token outlives its creator but can be revoked.
func TestMgmtTokenCreation(t *testing.T) {
	s := newShop(t, nil)
	e := s.e
	admin := s.member("wa@example.com", "admin")
	editor := s.member("ed@example.com", "editor")
	var created struct {
		Token  store.MgmtToken `json:"token"`
		Secret string          `json:"secret"`
	}
	admin.must("POST", "/api/v1/workspaces/shop/tokens", map[string]any{"name": "deploy", "scopes": []string{"documents:publish", "read", "read"},
		"expires_at": time.Now().Add(90 * 24 * time.Hour).UTC().Format(time.RFC3339)}, &created)
	if !regexp.MustCompile(`^oc_mgmt_[A-Za-z0-9_-]{43}$`).MatchString(created.Secret) || created.Token.Prefix != created.Secret[:14] ||
		!slices.Equal(created.Token.Scopes, []string{"read", "documents:publish"}) || created.Token.ExpiresAt == nil {
		t.Fatalf("created: %+v", created.Token)
	}
	var hash []byte
	var raw int
	if err := e.st.Pool.QueryRow(context.Background(), `SELECT secret_hash, (SELECT count(*) FROM mgmt_tokens WHERE position($2::bytea IN secret_hash) > 0)
		FROM mgmt_tokens WHERE id = $1`, created.Token.ID, []byte(created.Secret)).Scan(&hash, &raw); err != nil ||
		!bytes.Equal(hash, auth.HashToken(created.Secret)) || raw != 0 {
		t.Fatalf("stored hash: %v", err)
	}
	if r := tcall(e, created.Secret, "GET", "/api/v1/workspaces/shop/documents", nil, nil); r.status != 200 {
		t.Errorf("use: %s", r)
	}
	for _, c := range []struct {
		who  *client
		path string
		body map[string]any
		want int
		code string
	}{
		{admin, "/api/v1/workspaces/shop/tokens", map[string]any{"name": "x", "scopes": []string{"workspaces:write"}}, 403, "scope_escalation"},
		{admin, "/api/v1/workspaces/shop/tokens", map[string]any{"name": "x", "scopes": []string{"tokens:write"}}, 400, "invalid_request"},
		{admin, "/api/v1/workspaces/shop/tokens", map[string]any{"name": "x", "scopes": []string{}}, 400, "invalid_request"},
		{admin, "/api/v1/workspaces/shop/tokens", map[string]any{"name": "", "scopes": []string{"read"}}, 400, "invalid_request"},
		{admin, "/api/v1/workspaces/shop/tokens", map[string]any{"name": "x", "scopes": []string{"read"}, "expires_at": "2020-01-01T00:00:00Z"}, 400, "invalid_request"},
		{admin, "/api/v1/tokens", map[string]any{"name": "x", "scopes": []string{"read"}}, 403, "forbidden"},
		{editor, "/api/v1/workspaces/shop/tokens", map[string]any{"name": "x", "scopes": []string{"read"}}, 403, "forbidden"},
	} {
		st, g := c.who.do("POST", c.path, c.body, nil)
		if code, _ := g["error"].(map[string]any)["code"].(string); st != c.want || code != c.code {
			t.Errorf("POST %s %v: %d %v", c.path, c.body, st, g)
		}
	}
	// The list shows who created each token and when it was last used.
	var list struct {
		Tokens []store.MgmtToken `json:"tokens"`
	}
	admin.must("GET", "/api/v1/workspaces/shop/tokens", nil, &list)
	if len(list.Tokens) != 1 || list.Tokens[0].CreatedByEmail != "wa@example.com" || list.Tokens[0].LastUsedAt == nil || list.Tokens[0].CreatedVia != "panel" {
		t.Errorf("list: %+v", list.Tokens)
	}
	// When its creator leaves, the review lists the token with their keys.
	var review struct {
		Tokens []store.MgmtToken `json:"tokens"`
	}
	s.admin.must("GET", "/api/v1/workspaces/shop/members/"+memberID(t, e, "wa@example.com")+"/created", nil, &review)
	if len(review.Tokens) != 1 || review.Tokens[0].ID != created.Token.ID {
		t.Errorf("tokens of a departing member: %+v", review.Tokens)
	}
	// The token outlives its creator's membership and stays revocable.
	s.admin.must("DELETE", "/api/v1/workspaces/shop/members/"+memberID(t, e, "wa@example.com"), nil, nil)
	if r := tcall(e, created.Secret, "GET", "/api/v1/workspaces/shop/documents", nil, nil); r.status != 200 {
		t.Errorf("after its creator left: %s", r)
	}
	s.admin.must("DELETE", "/api/v1/workspaces/shop/tokens/"+created.Token.ID.String(), nil, nil)
	if r := tcall(e, created.Secret, "GET", "/api/v1/workspaces/shop/documents", nil, nil); r.status != 401 {
		t.Errorf("after revocation: %s", r)
	}
	// The superadmin creates instance tokens with any scope.
	s.admin.must("POST", "/api/v1/tokens", map[string]any{"name": "provisioner", "scopes": []string{"workspaces:write", "read"}}, &created)
	if created.Token.WorkspaceID != nil {
		t.Errorf("instance token in a workspace")
	}
}

func memberID(t *testing.T, e *env, email string) string {
	t.Helper()
	u, err := e.st.UserByEmail(context.Background(), e.st.Pool, email)
	if err != nil {
		t.Fatal(err)
	}
	return u.ID.String()
}

// syncBuffer is a log sink the server may write to from many goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TestMgmtTokensNeverLogged: no management token appears in the server's log
// or in an error answer, whatever happens to it.
func TestMgmtTokensNeverLogged(t *testing.T) {
	var logs syncBuffer
	m := newMgmtEnv(t, newEnvLog(t, nil, &logs, "debug"))
	tokenRe := regexp.MustCompile(`oc_mgmt_[A-Za-z0-9_-]{43}`)
	var errorBodies []string
	call := func(tok, method, path string, body any) {
		r := tcall(m.env, tok, method, path, body, nil)
		if r.status >= 400 {
			errorBodies = append(errorBodies, string(r.raw))
		}
	}
	var created struct {
		Token  store.MgmtToken `json:"token"`
		Secret string          `json:"secret"`
	}
	m.root.must("POST", "/api/v1/workspaces/tokshop/tokens", map[string]any{"name": "logs", "scopes": []string{"read"}}, &created)
	tok := created.Secret
	call(tok, "GET", "/api/v1/workspaces/tokshop/documents", nil)
	call(tok, "POST", "/api/v1/workspaces/tokshop/documents", map[string]any{"key": "x", "name": "x"}) // insufficient scope
	call(tok, "GET", "/api/v1/users", nil)                                                             // cookie only
	call(tok, "GET", "/api/v1/workspaces/shop/documents", nil)                                         // another workspace
	call(tok, "GET", "/v1/documents", nil)                                                             // the other API
	call(tok, "GET", "/api/w/tokshop/documents", nil)                                                  // an old path
	call(tok+"x", "GET", "/api/v1/workspaces", nil)                                                    // malformed
	call("oc_mgmt_"+auth.RandomToken(32), "GET", "/api/v1/workspaces", nil)                            // unknown
	call(m.inst, "POST", "/api/v1/workspaces/tokshop/documents", strings.Repeat("{", 100))             // bad JSON
	call(m.inst, "POST", "/api/v1/workspaces/tokshop/documents?token="+tok, map[string]any{"key": tok[:40], "name": "q"})
	// A rotation answers with a new secret; it is logged by id and prefix only.
	var rot struct {
		Secret string `json:"secret"`
	}
	m.root.must("POST", "/api/v1/tokens/"+m.instTok.ID.String()+"/rotate", map[string]any{"overlap": "1h"}, &rot)
	call(rot.Secret, "GET", "/api/v1/workspaces/tokshop/documents", nil)
	call(m.inst, "POST", "/api/v1/tokens/"+m.instTok.ID.String()+"/rotate", map[string]any{}) // cookie only
	if !tokenRe.MatchString(rot.Secret) {
		t.Fatalf("rotation secret: %q", rot.Secret)
	}
	call(tok, "DELETE", "/api/v1/tokens/"+created.Token.ID.String(), nil)
	call(tok, "GET", "/api/v1/workspaces/tokshop/documents", nil) // revoked
	if len(errorBodies) < 8 {
		t.Fatalf("only %d error answers", len(errorBodies))
	}
	for _, b := range errorBodies {
		if tokenRe.MatchString(b) {
			t.Errorf("an error answer carries a token: %s", b)
		}
	}
	out := logs.String()
	if !strings.Contains(out, `"event":"mgmt_token.created"`) || !strings.Contains(out, `"event":"mgmt_token.rotated"`) ||
		!strings.Contains(out, `"token_id":"mt_`) {
		t.Fatalf("the log has no token events:\n%s", out)
	}
	if tokenRe.MatchString(out) {
		t.Errorf("the log carries a token:\n%s", out)
	}
}

// TestSettingsPatchKeepsUnsentFields: PATCH settings changes only the fields
// it is sent. Before, a body without allowed_origins wiped the list, and an
// unsent default language, languages or retention were reset.
func TestSettingsPatchKeepsUnsentFields(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	tok, _ := m.mgmtToken(m.wsID("tokshop"), store.ScopeSettingsWrite, store.ScopeRead)
	const path = "/api/v1/workspaces/tokshop/settings"
	ws := func(r tresp) map[string]any {
		t.Helper()
		if r.status != 200 {
			t.Fatalf("settings: %s", r)
		}
		return r.json["workspace"].(map[string]any)
	}
	full := map[string]any{"name": "Token shop", "default_language": "tr", "languages": []string{"tr", "en"},
		"allowed_origins": []string{"https://app.example.com"}, "network_retention_days": 30}
	ws(tcall(m.env, tok, "PATCH", path, full, nil))

	check := func(label string, w map[string]any, name, lang string, langs, origins []string, days any) {
		t.Helper()
		got := fmt.Sprint(w["name"], w["default_language"], w["languages"], w["allowed_origins"], w["network_retention_days"])
		want := fmt.Sprint(name, lang, toAny(langs), toAny(origins), days)
		if got != want {
			t.Errorf("%s: got %s, want %s", label, got, want)
		}
	}
	check("name only", ws(tcall(m.env, tok, "PATCH", path, map[string]any{"name": "Renamed"}, nil)),
		"Renamed", "tr", []string{"tr", "en"}, []string{"https://app.example.com"}, float64(30))
	check("empty body", ws(tcall(m.env, tok, "PATCH", path, "{}", nil)),
		"Renamed", "tr", []string{"tr", "en"}, []string{"https://app.example.com"}, float64(30))
	check("slug ignored", ws(tcall(m.env, tok, "PATCH", path, map[string]any{"slug": "other"}, nil)),
		"Renamed", "tr", []string{"tr", "en"}, []string{"https://app.example.com"}, float64(30))
	check("origins null clears", ws(tcall(m.env, tok, "PATCH", path, `{"allowed_origins":null}`, nil)),
		"Renamed", "tr", []string{"tr", "en"}, []string{}, float64(30))
	check("retention null keeps forever", ws(tcall(m.env, tok, "PATCH", path, `{"network_retention_days":null}`, nil)),
		"Renamed", "tr", []string{"tr", "en"}, []string{}, nil)
	if r := tcall(m.env, tok, "PATCH", path, map[string]any{"allowed_origins": []string{"not an origin"}}, nil); r.status != 400 {
		t.Errorf("a bad value is still refused: %s", r)
	}
	if got := ws(tcall(m.env, tok, "GET", path, nil, nil)); got["slug"] != "tokshop" {
		t.Errorf("slug changed: %v", got["slug"])
	}
}

func toAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}
