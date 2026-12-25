package server_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/config"
	"github.com/kodbrew/openconsentry/internal/obs"
	"github.com/kodbrew/openconsentry/internal/server"
	"github.com/kodbrew/openconsentry/internal/store"
	"github.com/kodbrew/openconsentry/internal/testdb"
)

type env struct {
	t   *testing.T
	srv *httptest.Server
	st  *store.Store
}

func newEnv(t *testing.T) *env { return newEnvWith(t, nil) }

// newEnvWith lets a test adjust the configuration before the server starts.
func newEnvWith(t *testing.T, adjust func(*config.Config)) *env {
	return newEnvLog(t, adjust, io.Discard, "error")
}

// newEnvLog is newEnvWith with the server's log written to w at level.
func newEnvLog(t *testing.T, adjust func(*config.Config), w io.Writer, level string) *env {
	pool := testdb.New(t)
	st := store.New(pool)
	sum := sha256.Sum256([]byte("openconsentry-test-tombstone|" + t.Name()))
	st.TombstoneKey = []byte(hex.EncodeToString(sum[:]))
	e := &env{t: t, st: st}
	e.srv = httptest.NewUnstartedServer(nil)
	e.srv.Start()
	cfg := config.Config{PublicURL: e.srv.URL, LocalAuth: true, SessionTTL: time.Hour, ClientTokenTTL: time.Minute, LogLevel: "error"}
	if adjust != nil {
		adjust(&cfg)
	}
	e.srv.Config.Handler = server.New(cfg, pool, obs.NewLogger(w, level), st)
	t.Cleanup(e.srv.Close)
	return e
}

func (e *env) user(email, pw string, super bool) {
	e.t.Helper()
	if _, err := e.st.CreateUser(context.Background(), e.st.Pool, email, "", auth.HashPassword(pw), super); err != nil {
		e.t.Fatal(err)
	}
}

// client is a browser-like session.
type client struct {
	e    *env
	http *http.Client
	csrf string
}

func (e *env) login(email, pw string) *client {
	e.t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &client{e: e, http: &http.Client{Jar: jar}}
	st, _ := c.do("POST", "/api/auth/login", map[string]any{"email": email, "password": pw}, nil)
	if st != 200 {
		e.t.Fatalf("login %s: %d", email, st)
	}
	var me struct {
		CSRF string `json:"csrf_token"`
	}
	c.do("GET", "/api/me", nil, &me)
	c.csrf = me.CSRF
	return c
}

func (e *env) anon() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, http: &http.Client{Jar: jar}}
}

func (e *env) tryLogin(email, pw string) int {
	st, _ := e.anon().do("POST", "/api/auth/login", map[string]any{"email": email, "password": pw}, nil)
	return st
}

func (c *client) do(method, path string, body any, out any) (int, map[string]any) {
	c.e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.e.srv.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	req.Header.Set("Origin", c.e.srv.URL)
	resp, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var generic map[string]any
	_ = json.Unmarshal(raw, &generic)
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			c.e.t.Fatalf("%s %s: decode %v: %s", method, path, err, raw)
		}
	}
	return resp.StatusCode, generic
}

func (c *client) must(method, path string, body any, out any) {
	c.e.t.Helper()
	st, g := c.do(method, path, body, out)
	if st >= 300 {
		c.e.t.Fatalf("%s %s: %d %v", method, path, st, g)
	}
}

func apiCall(t *testing.T, base, key, method, path string, body any, headers map[string]string) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, base+path, rd)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestEndToEnd(t *testing.T) {
	e := newEnv(t)
	e.user("root@example.com", "correct horse battery", true)
	admin := e.login("root@example.com", "correct horse battery")

	// CSRF and auth guards.
	noCSRF := *admin
	noCSRF.csrf = ""
	if st, _ := noCSRF.do("POST", "/api/v1/workspaces", map[string]any{"slug": "x", "name": "x"}, nil); st != 403 {
		t.Fatalf("missing CSRF must be rejected, got %d", st)
	}
	anon := &client{e: e, http: &http.Client{}}
	if st, _ := anon.do("GET", "/api/me", nil, nil); st != 401 {
		t.Fatalf("anonymous /api/me: %d", st)
	}

	var ws store.Workspace
	admin.must("POST", "/api/v1/workspaces", map[string]any{"slug": "shop", "name": "Shop", "default_language": "tr",
		"languages": []string{"en"}, "allowed_origins": []string{"https://shop.example.com"}}, &ws)

	var doc store.Document
	admin.must("POST", "/api/v1/workspaces/shop/documents", map[string]any{"key": "terms", "name": "Kullanım Koşulları", "kind": "terms"}, &doc)
	var draft store.Version
	admin.must("POST", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/draft", nil, &draft)
	var saved struct {
		Version store.Version `json:"version"`
	}
	admin.must("PUT", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/draft", map[string]any{
		"revision": draft.Revision, "change_summary": "ilk sürüm",
		"contents": []map[string]any{{"language": "tr", "title": "Kullanım Koşulları", "body_html": `<p>Metin <script>alert(1)</script><b>kalın</b></p>`}},
	}, &saved)
	// A stale revision is rejected.
	if st, _ := admin.do("PUT", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/draft", map[string]any{
		"revision": draft.Revision, "contents": []map[string]any{{"language": "tr", "title": "x", "body_html": "<p>x</p>"}}}, nil); st != 409 {
		t.Fatalf("stale revision: %d", st)
	}
	var ver struct {
		Contents []store.Content `json:"contents"`
	}
	admin.must("GET", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/versions/1", nil, &ver)
	if strings.Contains(ver.Contents[0].BodyHTML, "script") || !strings.Contains(ver.Contents[0].BodyHTML, "<b>kalın</b>") {
		t.Fatalf("not sanitized: %s", ver.Contents[0].BodyHTML)
	}
	admin.must("POST", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/draft/publish", map[string]any{"revision": saved.Version.Revision}, nil)

	var gate store.Gate
	admin.must("POST", "/api/v1/workspaces/shop/gates", map[string]any{"key": "signup", "name": "Kayıt",
		"documents": []map[string]any{{"document_id": doc.ID, "required": true}}}, &gate)

	var key struct {
		Secret string `json:"secret"`
	}
	admin.must("POST", "/api/v1/workspaces/shop/keys", map[string]any{"name": "backend", "mode": "live"}, &key)
	if !strings.HasPrefix(key.Secret, "oc_live_") {
		t.Fatalf("secret: %q", key.Secret)
	}

	base := e.srv.URL
	if st, _ := apiCall(t, base, "oc_live_wrong", "GET", "/v1/documents", nil, nil); st != 401 {
		t.Fatalf("bad key: %d", st)
	}
	st, res := apiCall(t, base, key.Secret, "POST", "/v1/gates/signup/check", map[string]any{"customer": "user-42", "language": "tr-TR"}, nil)
	if st != 200 || res["decision"] != "consent_required" {
		t.Fatalf("check: %d %v", st, res)
	}
	pending := res["pending"].([]any)[0].(map[string]any)

	// Browser flow with a client token.
	st, tok := apiCall(t, base, key.Secret, "POST", "/v1/client-tokens", map[string]any{"customer": "user-42"}, nil)
	if st != 201 {
		t.Fatalf("client token: %d %v", st, tok)
	}
	ct := tok["token"].(string)
	if st, _ := apiCall(t, base, ct, "POST", "/v1/client/gates/signup/check", map[string]any{}, map[string]string{"Origin": "https://evil.example"}); st != 403 {
		t.Fatalf("foreign origin must be rejected: %d", st)
	}
	if st, _ := apiCall(t, base, ct, "POST", "/v1/gates/signup/check", map[string]any{"customer": "x"}, nil); st != 401 {
		t.Fatalf("client token must not open server API: %d", st)
	}
	origin := map[string]string{"Origin": "https://shop.example.com", "User-Agent": "Mozilla/5.0 test"}
	st, rec := apiCall(t, base, ct, "POST", "/v1/client/consents", map[string]any{
		"gate": "signup", "language": "tr", "idempotency_key": "click-1",
		"decisions": []map[string]any{{"document": "terms", "version_id": pending["version_id"], "sha256": pending["sha256"], "action": "accept"}},
	}, origin)
	if st != 201 {
		t.Fatalf("client record: %d %v", st, rec)
	}
	ev := rec["events"].([]any)[0].(map[string]any)
	if ev["ip"] != "127.0.0.1" || ev["user_agent"] != "Mozilla/5.0 test" || ev["source"] != "client" {
		t.Fatalf("network evidence: %v", ev)
	}
	if rec["gate"].(map[string]any)["decision"] != "allow" {
		t.Fatalf("gate after record: %v", rec["gate"])
	}
	st, status := apiCall(t, base, key.Secret, "GET", "/v1/customers/user-42", nil, nil)
	if st != 200 || status["documents"].([]any)[0].(map[string]any)["is_current"] != true {
		t.Fatalf("status: %d %v", st, status)
	}
	if st, exp := apiCall(t, base, key.Secret, "GET", "/v1/customers/user-42/export", nil, nil); st != 200 || exp["chain"].(map[string]any)["ok"] != true {
		t.Fatalf("export: %d %v", st, exp)
	}

	// Panel views of the evidence.
	var custs struct {
		Customers []store.CustomerRow `json:"customers"`
	}
	admin.must("GET", "/api/v1/workspaces/shop/customers?q=user-4", nil, &custs)
	if len(custs.Customers) != 1 || custs.Customers[0].Accepted != 1 {
		t.Fatalf("customers: %+v", custs.Customers)
	}
	var rep store.ChainReport
	admin.must("POST", "/api/v1/workspaces/shop/verify?mode=live", nil, &rep)
	if !rep.OK || rep.Events != 1 {
		t.Fatalf("verify: %+v", rep)
	}
	// The overview cards open the evidence list filtered to the same window.
	var evs struct {
		Events []store.Event `json:"events"`
	}
	admin.must("GET", "/api/v1/workspaces/shop/events?mode=live&days=30", nil, &evs)
	if len(evs.Events) != 1 {
		t.Fatalf("events in 30 days: %d", len(evs.Events))
	}
	admin.must("GET", "/api/v1/workspaces/shop/events?mode=live&days=30&action=withdrawn", nil, &evs)
	if len(evs.Events) != 0 {
		t.Fatalf("withdrawn in 30 days: %d", len(evs.Events))
	}
	if st, _ := admin.do("GET", "/api/v1/workspaces/shop/events?mode=live&days=0", nil, nil); st != 400 {
		t.Fatalf("days=0 must be rejected: %d", st)
	}

	// Roles: a viewer can read but not publish; outsiders do not see the workspace.
	var added struct {
		PasswordLink string `json:"password_link"`
	}
	admin.must("POST", "/api/v1/workspaces/shop/members", map[string]any{"email": "viewer@example.com", "role": "viewer"}, &added)
	if !strings.Contains(added.PasswordLink, "/setup#") {
		t.Fatalf("setup link: %q", added.PasswordLink)
	}
	tokn := linkToken(added.PasswordLink)
	if st, _ := anon.do("POST", "/api/auth/setup", map[string]any{"token": tokn, "password": "short"}, nil); st != 400 {
		t.Fatalf("weak password accepted: %d", st)
	}
	anon.do("POST", "/api/auth/setup", map[string]any{"token": tokn, "password": "viewer password 1"}, nil)
	if st, _ := anon.do("POST", "/api/auth/setup", map[string]any{"token": tokn, "password": "viewer password 2"}, nil); st != 400 {
		t.Fatalf("setup link must be single use: %d", st)
	}
	viewer := e.login("viewer@example.com", "viewer password 1")
	viewer.must("GET", "/api/v1/workspaces/shop/documents", nil, nil)
	if st, _ := viewer.do("POST", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/draft", nil, nil); st != 403 {
		t.Fatalf("viewer must not edit: %d", st)
	}
}

func TestRoles(t *testing.T) {
	e := newEnv(t)
	e.user("root@example.com", "correct horse battery", true)
	e.user("ed@example.com", "editor password 1", false)
	e.user("out@example.com", "outsider password", false)
	admin := e.login("root@example.com", "correct horse battery")
	var ws store.Workspace
	admin.must("POST", "/api/v1/workspaces", map[string]any{"slug": "shop", "name": "Shop"}, &ws)
	admin.must("POST", "/api/v1/workspaces/shop/members", map[string]any{"email": "ed@example.com", "role": "editor"}, nil)
	var doc store.Document
	admin.must("POST", "/api/v1/workspaces/shop/documents", map[string]any{"key": "terms", "name": "Terms"}, &doc)

	ed := e.login("ed@example.com", "editor password 1")
	var draft store.Version
	ed.must("POST", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/draft", nil, &draft)
	if st, _ := ed.do("POST", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/draft/publish", map[string]any{"revision": draft.Revision}, nil); st != 403 {
		t.Fatalf("editor must not publish: %d", st)
	}
	if st, _ := ed.do("POST", "/api/v1/workspaces/shop/keys", map[string]any{"name": "k", "mode": "live"}, nil); st != 403 {
		t.Fatalf("editor must not create keys: %d", st)
	}
	if st, _ := ed.do("GET", "/api/v1/users", nil, nil); st != 403 {
		t.Fatalf("editor must not see instance admin: %d", st)
	}
	out := e.login("out@example.com", "outsider password")
	if st, _ := out.do("GET", "/api/v1/workspaces/shop/documents", nil, nil); st != 404 {
		t.Fatalf("outsider must get 404: %d", st)
	}
	var me struct {
		Workspaces []any `json:"workspaces"`
	}
	out.must("GET", "/api/me", nil, &me)
	if len(me.Workspaces) != 0 {
		t.Fatal("outsider sees workspaces")
	}
	// Last admin protection.
	var members struct {
		Members []store.Member `json:"members"`
	}
	admin.must("GET", "/api/v1/workspaces/shop/members", nil, &members)
	for _, m := range members.Members {
		if m.Role == "admin" {
			if st, _ := admin.do("PATCH", "/api/v1/workspaces/shop/members/"+m.User.ID.String(), map[string]any{"role": "viewer"}, nil); st != 409 {
				t.Fatalf("last admin demotion: %d", st)
			}
		}
	}
	// Wrong password and rate limit.
	jar, _ := cookiejar.New(nil)
	c := &client{e: e, http: &http.Client{Jar: jar}}
	codes := map[int]int{}
	for i := 0; i < 12; i++ {
		st, _ := c.do("POST", "/api/auth/login", map[string]any{"email": "ed@example.com", "password": "nope nope nope"}, nil)
		codes[st]++
	}
	if codes[401] != 10 || codes[429] != 2 {
		t.Fatalf("rate limit: %v", codes)
	}
}

// Publishing names the revision that was reviewed: an older one is refused and
// nothing is published, so nobody publishes a text that someone else changed.
func TestPublishRefusesAnOlderRevision(t *testing.T) {
	s := newShop(t, nil)
	d := s.doc("terms", "Terms", "contract")
	base := "/api/v1/workspaces/shop/documents/" + d.ID.String()
	var draft store.Version
	s.admin.must("POST", base+"/draft", nil, &draft)
	save := func(rev int, body string) (int, map[string]any) {
		return s.admin.do("PUT", base+"/draft", map[string]any{"revision": rev,
			"contents": []map[string]any{{"language": "tr", "title": "Terms", "body_html": body}}}, nil)
	}
	reviewed := draft.Revision
	if st, g := save(reviewed, "<p>First.</p>"); st != 200 {
		t.Fatalf("save: %d %v", st, g)
	}
	if st, g := save(reviewed, "<p>Second.</p>"); st != 409 || errCode(g) != "stale_revision" {
		t.Fatalf("save over someone else's change: %d %v", st, g)
	}
	st, g := s.admin.do("POST", base+"/draft/publish", map[string]any{"revision": reviewed}, nil)
	if st != 409 || errCode(g) != "stale_revision" {
		t.Fatalf("publish an older revision: %d %v", st, g)
	}
	var detail struct {
		Versions         []store.Version `json:"versions"`
		CurrentVersionID *string         `json:"current_version_id"`
	}
	s.admin.must("GET", base, nil, &detail)
	if len(detail.Versions) != 1 || detail.Versions[0].Status != "draft" || detail.CurrentVersionID != nil {
		t.Fatalf("something was published: %+v", detail)
	}
	s.admin.must("POST", base+"/draft/publish", map[string]any{"revision": detail.Versions[0].Revision}, nil)
}

func linkToken(link string) string { return link[strings.LastIndex(link, "#")+1:] }

// A workspace admin's setup links die once the account is set up, and the
// password they may know is voided before the account gains wider rights.
func TestWorkspaceLinksCannotOutliveAccountChanges(t *testing.T) {
	e := newEnv(t)
	e.user("root@example.com", "correct horse battery", true)
	e.user("wsadmin@example.com", "workspace admin pw", false)
	root := e.login("root@example.com", "correct horse battery")
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "w1", "name": "W1"}, nil)
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "w2", "name": "W2"}, nil)
	root.must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "wsadmin@example.com", "role": "admin"}, nil)
	root.must("POST", "/api/v1/workspaces/w2/members", map[string]any{"email": "wsadmin@example.com", "role": "admin"}, nil)
	wa := e.login("wsadmin@example.com", "workspace admin pw")

	var added struct {
		User         store.User `json:"user"`
		PasswordLink string     `json:"password_link"`
	}
	wa.must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "victim@example.com", "role": "viewer"}, &added)
	var again struct {
		PasswordLink string `json:"password_link"`
	}
	wa.must("POST", "/api/v1/workspaces/w1/members/"+added.User.ID.String()+"/password-link", nil, &again)
	anon := e.anon()
	anon.must("POST", "/api/auth/setup", map[string]any{"token": linkToken(added.PasswordLink), "password": "victim password 1"}, nil)
	if st, _ := anon.do("POST", "/api/auth/setup", map[string]any{"token": linkToken(again.PasswordLink), "password": "attacker password"}, nil); st != 400 {
		t.Fatalf("second link still valid after setup: %d", st)
	}
	// Joining a second workspace through a workspace admin is refused.
	if st, _ := wa.do("POST", "/api/v1/workspaces/w2/members", map[string]any{"email": "victim@example.com", "role": "viewer"}, nil); st != 409 {
		t.Fatalf("workspace-origin account added elsewhere: %d", st)
	}
	// Promotion by an instance admin voids the password and returns a fresh link.
	var upd struct {
		PasswordLink string `json:"password_link"`
	}
	root.must("PATCH", "/api/v1/users/"+added.User.ID.String(), map[string]any{"is_superadmin": true}, &upd)
	if upd.PasswordLink == "" {
		t.Fatal("promotion must return a fresh link")
	}
	if st := e.tryLogin("victim@example.com", "victim password 1"); st != 401 {
		t.Fatalf("old password survived promotion: %d", st)
	}
	anon.must("POST", "/api/auth/setup", map[string]any{"token": linkToken(upd.PasswordLink), "password": "victim password 2"}, nil)
	e.login("victim@example.com", "victim password 2").must("GET", "/api/v1/users", nil, nil)
}

// A workspace link dies when the pending account moves to another workspace.
func TestWorkspaceLinkDiesWhenAccountMoves(t *testing.T) {
	e := newEnv(t)
	e.user("root@example.com", "correct horse battery", true)
	e.user("wsadmin@example.com", "workspace admin pw", false)
	root := e.login("root@example.com", "correct horse battery")
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "w1", "name": "W1"}, nil)
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "w2", "name": "W2"}, nil)
	root.must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "wsadmin@example.com", "role": "admin"}, nil)
	wa := e.login("wsadmin@example.com", "workspace admin pw")
	var added struct {
		User         store.User `json:"user"`
		PasswordLink string     `json:"password_link"`
	}
	wa.must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "pending@example.com", "role": "viewer"}, &added)
	root.must("POST", "/api/v1/workspaces/w2/members", map[string]any{"email": "pending@example.com", "role": "admin"}, nil)
	root.must("DELETE", "/api/v1/workspaces/w1/members/"+added.User.ID.String(), nil, nil)
	if st, _ := e.anon().do("POST", "/api/auth/setup", map[string]any{"token": linkToken(added.PasswordLink), "password": "attacker password"}, nil); st != 400 {
		t.Fatalf("link survived the move to another workspace: %d", st)
	}
}

// Links handed back after a re-secure actually work; instance links survive
// promotion and new memberships; disabling an account kills its links.
func TestReturnedLinksWork(t *testing.T) {
	e := newEnv(t)
	e.user("root@example.com", "correct horse battery", true)
	e.user("wsadmin@example.com", "workspace admin pw", false)
	root := e.login("root@example.com", "correct horse battery")
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "w1", "name": "W1"}, nil)
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "w2", "name": "W2"}, nil)
	root.must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "wsadmin@example.com", "role": "admin"}, nil)
	wa := e.login("wsadmin@example.com", "workspace admin pw")
	anon := e.anon()
	type linkResp struct {
		User         store.User `json:"user"`
		PasswordLink string     `json:"password_link"`
	}

	// Superadmin adds a workspace-origin account elsewhere: old password void, new link works.
	var v linkResp
	wa.must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "v@example.com", "role": "viewer"}, &v)
	anon.must("POST", "/api/auth/setup", map[string]any{"token": linkToken(v.PasswordLink), "password": "v password 1111"}, nil)
	var moved linkResp
	root.must("POST", "/api/v1/workspaces/w2/members", map[string]any{"email": "v@example.com", "role": "viewer"}, &moved)
	if moved.PasswordLink == "" {
		t.Fatal("re-secure must return a link")
	}
	if st := e.tryLogin("v@example.com", "v password 1111"); st != 401 {
		t.Fatalf("old password survived: %d", st)
	}
	anon.must("POST", "/api/auth/setup", map[string]any{"token": linkToken(moved.PasswordLink), "password": "v password 2222"}, nil)

	// Promotion revokes the old invite and returns a fresh one; an instance invite
	// survives a new membership.
	var x linkResp
	root.must("POST", "/api/v1/users", map[string]any{"email": "x@example.com"}, &x)
	var promoted linkResp
	root.must("PATCH", "/api/v1/users/"+x.User.ID.String(), map[string]any{"is_superadmin": true}, &promoted)
	if st, _ := anon.do("POST", "/api/auth/setup/peek", map[string]any{"token": linkToken(x.PasswordLink)}, nil); st != 400 {
		t.Fatalf("pre-promotion invite survived: %d", st)
	}
	wa.must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "x@example.com", "role": "viewer"}, nil)
	anon.must("POST", "/api/auth/setup", map[string]any{"token": linkToken(promoted.PasswordLink), "password": "x password 1111"}, nil)

	// Disabling kills links; a disabled account cannot set a password.
	var y linkResp
	root.must("POST", "/api/v1/users", map[string]any{"email": "y@example.com"}, &y)
	root.must("PATCH", "/api/v1/users/"+y.User.ID.String(), map[string]any{"disabled": true}, nil)
	root.must("PATCH", "/api/v1/users/"+y.User.ID.String(), map[string]any{"disabled": false}, nil)
	if st, _ := anon.do("POST", "/api/auth/setup", map[string]any{"token": linkToken(y.PasswordLink), "password": "y password 1111"}, nil); st != 400 {
		t.Fatalf("link survived disabling: %d", st)
	}
}

func TestAccountsCreatedByAdmin(t *testing.T) {
	e := newEnv(t)
	e.user("root@example.com", "correct horse battery", true)
	e.user("wsadmin@example.com", "workspace admin pw", false)
	root := e.login("root@example.com", "correct horse battery")
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "w1", "name": "W1"}, nil)
	var m struct {
		User store.User `json:"user"`
	}
	root.must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "wsadmin@example.com", "role": "admin"}, &m)
	wa := e.login("wsadmin@example.com", "workspace admin pw")
	wa.must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "made@example.com", "role": "viewer"}, nil)
	var out struct {
		Accounts []store.CreatedAccount `json:"accounts"`
	}
	root.must("GET", "/api/v1/workspaces/w1/members/"+m.User.ID.String()+"/created", nil, &out)
	if len(out.Accounts) != 1 || out.Accounts[0].Email != "made@example.com" || !out.Accounts[0].StillMember {
		t.Fatalf("created accounts: %+v", out.Accounts)
	}
}

// Sessions are bound to the account's auth epoch: a sign-in racing a rights or
// password change gets no session, and promotion ends existing sessions.
func TestSessionsFollowAuthEpoch(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.user("root@example.com", "correct horse battery", true)
	e.user("x@example.com", "x password 1111", false)
	root := e.login("root@example.com", "correct horse battery")
	x := e.login("x@example.com", "x password 1111")
	xu, err := e.st.UserByEmail(ctx, e.st.Pool, "x@example.com")
	if err != nil {
		t.Fatal(err)
	}
	// A credential check done before the change cannot mint a session after it.
	stale := xu
	root.must("PATCH", "/api/v1/users/"+xu.ID.String(), map[string]any{"is_superadmin": true}, nil)
	if err := e.st.CreateSession(ctx, e.st.Pool, []byte("racing-session-hash-000000000000"), stale, "csrf", time.Hour); err == nil {
		t.Fatal("stale sign-in got a session")
	}
	if st, _ := x.do("GET", "/api/me", nil, nil); st != 401 {
		t.Fatalf("session survived promotion: %d", st)
	}
	// Changing your own password keeps this browser signed in, ends the others.
	a := e.login("x@example.com", "x password 1111")
	b := e.login("x@example.com", "x password 1111")
	a.must("POST", "/api/me/password", map[string]any{"current": "x password 1111", "new": "x password 2222"}, nil)
	if st, _ := a.do("GET", "/api/me", nil, nil); st != 200 {
		t.Fatalf("own session lost after password change: %d", st)
	}
	if st, _ := b.do("GET", "/api/me", nil, nil); st != 401 {
		t.Fatalf("other session survived password change: %d", st)
	}
}

// A workspace admin cannot take over a pending account an instance admin created.
func TestWorkspaceAdminCannotClaimInstanceInvite(t *testing.T) {
	e := newEnv(t)
	e.user("root@example.com", "correct horse battery", true)
	e.user("wsadmin@example.com", "workspace admin pw", false)
	root := e.login("root@example.com", "correct horse battery")
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "w1", "name": "W1"}, nil)
	root.must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "wsadmin@example.com", "role": "admin"}, nil)
	var owner struct {
		User         store.User `json:"user"`
		PasswordLink string     `json:"password_link"`
	}
	root.must("POST", "/api/v1/users", map[string]any{"email": "owner@example.com"}, &owner)
	root.must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "owner@example.com", "role": "viewer"}, nil)
	wa := e.login("wsadmin@example.com", "workspace admin pw")
	if st, _ := wa.do("POST", "/api/v1/workspaces/w1/members/"+owner.User.ID.String()+"/password-link", nil, nil); st != 403 {
		t.Fatalf("workspace admin got a link for an instance invite: %d", st)
	}
	e.anon().must("POST", "/api/auth/setup", map[string]any{"token": linkToken(owner.PasswordLink), "password": "owner password 1"}, nil)
}

// waitLockWaiters blocks until n backends wait on a row lock.
func waitLockWaiters(t *testing.T, e *env, n int) {
	t.Helper()
	for i := 0; i < 500; i++ {
		var c int
		if err := e.st.Pool.QueryRow(context.Background(),
			`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&c); err != nil {
			t.Fatal(err)
		}
		if c >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected %d lock waiters", n)
}

// A password change already past its credential check cannot land after the
// account was promoted: it would hand the old session holder a superadmin.
func TestPasswordChangeLosesRaceWithPromotion(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.user("root@example.com", "correct horse battery", true)
	e.user("x@example.com", "x password 1111", false)
	root := e.login("root@example.com", "correct horse battery")
	x := e.login("x@example.com", "x password 1111")
	xu, err := e.st.UserByEmail(ctx, e.st.Pool, "x@example.com")
	if err != nil {
		t.Fatal(err)
	}
	hold, err := e.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.LockUser(ctx, hold, xu.ID); err != nil {
		t.Fatal(err)
	}
	promoted := make(chan int, 1)
	go func() {
		st, _ := root.do("PATCH", "/api/v1/users/"+xu.ID.String(), map[string]any{"is_superadmin": true}, nil)
		promoted <- st
	}()
	waitLockWaiters(t, e, 1)
	changed := make(chan int, 1)
	go func() {
		st, _ := x.do("POST", "/api/me/password", map[string]any{"current": "x password 1111", "new": "x password 2222"}, nil)
		changed <- st
	}()
	waitLockWaiters(t, e, 2)
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if st := <-promoted; st != 200 {
		t.Fatalf("promotion: %d", st)
	}
	if st := <-changed; st != 409 {
		t.Fatalf("stale password change: %d, want 409", st)
	}
	if st := e.tryLogin("x@example.com", "x password 2222"); st == 200 {
		t.Fatal("stale password change set a password")
	}
}

// A request that passed the rights check and then stalls its body must not act
// with rights the caller lost meanwhile.
func TestStalledRequestDoesNotOutliveRemoval(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.user("root@example.com", "correct horse battery", true)
	e.user("a@example.com", "admin a password", false)
	root := e.login("root@example.com", "correct horse battery")
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "w1", "name": "W1"}, nil)
	root.must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "a@example.com", "role": "admin"}, nil)
	a := e.login("a@example.com", "admin a password")
	au, err := e.st.UserByEmail(ctx, e.st.Pool, "a@example.com")
	if err != nil {
		t.Fatal(err)
	}
	pr, pw := io.Pipe()
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/workspaces/w1/members", pr)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", a.csrf)
	req.Header.Set("Origin", e.srv.URL)
	done := make(chan int, 1)
	go func() {
		resp, err := a.http.Do(req)
		if err != nil {
			done <- -1
			return
		}
		resp.Body.Close()
		done <- resp.StatusCode
	}()
	if _, err := pw.Write([]byte(`{"email":"puppet@example.com",`)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // the server is now waiting for the rest
	root.must("DELETE", "/api/v1/workspaces/w1/members/"+au.ID.String(), nil, nil)
	if _, err := pw.Write([]byte(`"role":"admin"}`)); err != nil {
		t.Fatal(err)
	}
	pw.Close()
	if st := <-done; st == 201 {
		t.Fatal("removed admin added a member through a stalled request")
	}
	if _, err := e.st.UserByEmail(ctx, e.st.Pool, "puppet@example.com"); err == nil {
		t.Fatal("puppet account was created")
	}
}

// A removal cannot slip in between an admin's erase passing the rights check and
// the erase committing: the erase holds a share lock on the admin's membership.
func TestRemovalWaitsForInFlightErase(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.user("root@example.com", "correct horse battery", true)
	e.user("a@example.com", "admin a password", false)
	root := e.login("root@example.com", "correct horse battery")
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "w1", "name": "W1"}, nil)
	root.must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "a@example.com", "role": "admin"}, nil)
	a := e.login("a@example.com", "admin a password")
	au, _ := e.st.UserByEmail(ctx, e.st.Pool, "a@example.com")
	ws, err := e.st.WorkspaceBySlug(ctx, e.st.Pool, "w1")
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.st.EnsureCustomer(ctx, e.st.Pool, ws.ID, store.Live, "cust-1")
	if err != nil {
		t.Fatal(err)
	}
	hold, err := e.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.LockCustomerByExternalID(ctx, hold, ws.ID, store.Live, "cust-1"); err != nil {
		t.Fatal(err)
	}
	erased := make(chan int, 1)
	go func() {
		st, _ := a.do("POST", "/api/v1/workspaces/w1/customers/"+c.ID.String()+"/erase", map[string]any{"confirm": "erase"}, nil)
		erased <- st
	}()
	waitLockWaiters(t, e, 1)
	removed := make(chan int, 1)
	go func() {
		st, _ := root.do("DELETE", "/api/v1/workspaces/w1/members/"+au.ID.String(), nil, nil)
		removed <- st
	}()
	waitLockWaiters(t, e, 2) // the removal waits for the erase
	select {
	case st := <-removed:
		t.Fatalf("removal finished while the erase was in flight: %d", st)
	default:
	}
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if st := <-erased; st != 200 {
		t.Fatalf("erase: %d", st)
	}
	if st := <-removed; st != 200 {
		t.Fatalf("removal: %d", st)
	}
}

func TestHealth(t *testing.T) {
	e := newEnv(t)
	if code, body := apiCall(t, e.srv.URL, "", "GET", "/v1/health", nil, nil); code != 200 || body["status"] != "ok" {
		t.Fatalf("want 200 ok without a key, got %d %v", code, body)
	}
	e.st.Pool.Close()
	if code, body := apiCall(t, e.srv.URL, "", "GET", "/v1/health", nil, nil); code != 503 || body["status"] != "unavailable" {
		t.Fatalf("want 503 when the database is gone, got %d %v", code, body)
	}
}

func TestImportKeys(t *testing.T) {
	e := newEnv(t)
	e.user("root@example.com", "correct horse battery", true)
	admin := e.login("root@example.com", "correct horse battery")
	admin.must("POST", "/api/v1/workspaces", map[string]any{"slug": "shop", "name": "Shop", "default_language": "tr"}, nil)
	var doc store.Document
	admin.must("POST", "/api/v1/workspaces/shop/documents", map[string]any{"key": "terms", "name": "Terms", "kind": "terms"}, &doc)
	var draft store.Version
	admin.must("POST", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/draft", nil, &draft)
	var saved struct {
		Version store.Version `json:"version"`
	}
	admin.must("PUT", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/draft", map[string]any{
		"revision": draft.Revision, "contents": []map[string]any{{"language": "tr", "title": "Terms", "body_html": "<p>old</p>"}}}, &saved)
	// The text was in effect in the earlier system since 2024.
	admin.must("POST", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/draft/publish",
		map[string]any{"revision": saved.Version.Revision, "effective_at": "2024-01-01T00:00:00Z"}, nil)
	admin.must("POST", "/api/v1/workspaces/shop/gates", map[string]any{"key": "signup", "name": "Signup",
		"documents": []map[string]any{{"document_id": doc.ID, "required": true}}}, nil)

	var app, imp struct {
		Secret string       `json:"secret"`
		Key    store.APIKey `json:"key"`
	}
	admin.must("POST", "/api/v1/workspaces/shop/keys", map[string]any{"name": "backend", "mode": "live"}, &app)
	admin.must("POST", "/api/v1/workspaces/shop/keys", map[string]any{"name": "migration", "mode": "live", "purpose": "import"}, &imp)
	if app.Key.Purpose != "app" || imp.Key.Purpose != "import" {
		t.Fatalf("purposes: %q %q", app.Key.Purpose, imp.Key.Purpose)
	}
	if st, _ := admin.do("POST", "/api/v1/workspaces/shop/keys", map[string]any{"name": "x", "mode": "live", "purpose": "root"}, nil); st != 400 {
		t.Fatalf("unknown purpose: %d", st)
	}

	base := e.srv.URL
	batch := map[string]any{"system": "legacy", "events": []map[string]any{{
		"id": "1", "customer": "u9", "document": "terms", "version": 1, "action": "accepted", "occurred_at": "2024-05-01T10:00:00Z"}}}

	// An import key can do nothing else; other credentials cannot import.
	if st, _ := apiCall(t, base, imp.Secret, "POST", "/v1/gates/signup/check", map[string]any{"customer": "u9"}, nil); st != 403 {
		t.Fatalf("import key on check: %d", st)
	}
	if st, _ := apiCall(t, base, imp.Secret, "POST", "/v1/client-tokens", map[string]any{"customer": "u9"}, nil); st != 403 {
		t.Fatalf("import key minting client tokens: %d", st)
	}
	if st, _ := apiCall(t, base, app.Secret, "POST", "/v1/import/events", batch, nil); st != 403 {
		t.Fatalf("app key importing: %d", st)
	}
	var tok struct {
		Token string `json:"token"`
	}
	st, body := apiCall(t, base, app.Secret, "POST", "/v1/client-tokens", map[string]any{"customer": "u9"}, nil)
	if st != 201 {
		t.Fatalf("client token: %d %v", st, body)
	}
	tok.Token = body["token"].(string)
	if st, _ := apiCall(t, base, tok.Token, "POST", "/v1/import/events", batch, nil); st != 401 {
		t.Fatalf("client token importing: %d", st)
	}
	// The source cannot be chosen by the caller.
	forged := map[string]any{"system": "legacy", "source": "api", "events": batch["events"]}
	if st, _ := apiCall(t, base, imp.Secret, "POST", "/v1/import/events", forged, nil); st != 400 {
		t.Fatalf("unknown field must be rejected: %d", st)
	}

	if st, body := apiCall(t, base, imp.Secret, "POST", "/v1/import/events", batch, nil); st != 201 || body["imported"].(float64) != 1 {
		t.Fatalf("import: %d %v", st, body)
	}
	if st, body := apiCall(t, base, imp.Secret, "POST", "/v1/import/events", batch, nil); st != 200 || body["existing"].(float64) != 1 {
		t.Fatalf("re-run: %d %v", st, body)
	}

	st, body = apiCall(t, base, app.Secret, "GET", "/v1/customers/u9/events", nil, nil)
	evs, _ := body["events"].([]any)
	if st != 200 || len(evs) != 1 {
		t.Fatalf("events: %d %v", st, body)
	}
	ev := evs[0].(map[string]any)
	occ, _ := time.Parse(time.RFC3339, ev["occurred_at"].(string))
	if ev["source"] != "import" || ev["import_system"] != "legacy" || ev["import_id"] != "1" || !occ.Equal(time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("imported event: %v", ev)
	}
	if st, body := apiCall(t, base, app.Secret, "POST", "/v1/gates/signup/check", map[string]any{"customer": "u9"}, nil); st != 200 || body["decision"] != "allow" {
		t.Fatalf("check after import: %d %v", st, body)
	}
	// The document shows when it was published as well as the earlier date
	// it took effect, and that it is backdated.
	st, body = apiCall(t, base, app.Secret, "GET", "/v1/documents/terms", nil, nil)
	pub, _ := time.Parse(time.RFC3339Nano, fmt.Sprint(body["published_at"]))
	// Times are always written in UTC, whatever the server's time zone.
	if st != 200 || body["backdated"] != true || body["effective_at"] != "2024-01-01T00:00:00Z" || !strings.HasSuffix(fmt.Sprint(body["published_at"]), "Z") ||
		time.Since(pub) > time.Hour || time.Since(pub) < -time.Hour {
		t.Fatalf("document: %d %v", st, body)
	}
	var details string
	if err := e.st.Pool.QueryRow(context.Background(), `SELECT details::text FROM audit_log WHERE action = 'version.published'`).Scan(&details); err != nil ||
		!strings.Contains(details, `"backdated": true`) || !strings.Contains(details, `"published_at"`) || !strings.Contains(details, `"effective_at": "2024-01-01T00:00:00Z"`) {
		t.Fatalf("audit of the publication: %s %v", details, err)
	}
	// A browser's User-Agent header may hold any bytes. It is stored cut to
	// 512 characters and as valid UTF-8, never failing the request.
	st, chk := apiCall(t, base, app.Secret, "POST", "/v1/gates/signup/check", map[string]any{"customer": "u7"}, nil)
	if st != 200 {
		t.Fatalf("gate check: %d %v", st, chk)
	}
	pend := chk["pending"].([]any)[0].(map[string]any)
	st, body = apiCall(t, base, app.Secret, "POST", "/v1/client-tokens", map[string]any{"customer": "u7"}, nil)
	if st != 201 {
		t.Fatalf("client token: %d %v", st, body)
	}
	ua := "Mozilla/5.0 \xff" + strings.Repeat("ş", 600)
	st, body = apiCall(t, base, body["token"].(string), "POST", "/v1/client/consents", map[string]any{"gate": "signup",
		"decisions":       []map[string]any{{"document": "terms", "version_id": pend["version_id"], "sha256": pend["sha256"], "action": "accept"}},
		"idempotency_key": "k1"}, map[string]string{"User-Agent": ua})
	if st != 201 {
		t.Fatalf("client record with a raw user agent: %d %v", st, body)
	}
	stored := body["events"].([]any)[0].(map[string]any)["user_agent"].(string)
	if !utf8.ValidString(stored) || utf8.RuneCountInString(stored) != 512 || !strings.HasPrefix(stored, "Mozilla/5.0 \uFFFD") {
		t.Fatalf("stored user agent: %q", stored)
	}

	// The chain holds only an HMAC of the source id.
	if ref, _ := ev["import_ref"].(string); len(ref) != 64 || strings.Contains(ev["canonical"].(string), `"1"`) {
		t.Fatalf("import_ref: %v", ev)
	}

	// Bad events are refused with 400 and the index of the event.
	for name, bad := range map[string]map[string]any{
		"before the version took effect": {"id": "2", "customer": "u8", "document": "terms", "version": 1, "action": "accepted", "occurred_at": "2023-12-31T23:00:00Z"},
		"NUL in the user agent":          {"id": "3", "customer": "u8", "document": "terms", "version": 1, "action": "accepted", "occurred_at": "2024-05-01T10:00:00Z", "user_agent": "ua\u0000"},
	} {
		ok := map[string]any{"id": "4", "customer": "u8", "document": "terms", "version": 1, "action": "accepted", "occurred_at": "2024-05-01T10:00:00Z"}
		st, body := apiCall(t, base, imp.Secret, "POST", "/v1/import/events", map[string]any{"system": "legacy", "events": []map[string]any{ok, bad}}, nil)
		details, _ := body["error"].(map[string]any)["details"].(map[string]any)
		if st != 400 || details["index"] != float64(1) {
			t.Errorf("%s: %d %v", name, st, body)
		}
	}

	// Erasing the customer leaves a tombstone: the same decision cannot be
	// imported again.
	if st, body := apiCall(t, base, app.Secret, "DELETE", "/v1/customers/u9", nil, nil); st >= 300 {
		t.Fatalf("erase: %d %v", st, body)
	}
	st, body = apiCall(t, base, imp.Secret, "POST", "/v1/import/events", batch, nil)
	if apiErr, _ := body["error"].(map[string]any); st != 409 || apiErr["code"] != "import_erased" || apiErr["details"].(map[string]any)["index"] != float64(0) {
		t.Fatalf("re-import after erasure: %d %v", st, body)
	}
}

// Every change to how an account signs in or what it may do leaves an entry.
func TestAccountChangesAreAudited(t *testing.T) {
	e := newEnv(t)
	e.user("root@example.com", "correct horse battery", true)
	root := e.login("root@example.com", "correct horse battery")
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "w1", "name": "W1"}, nil)
	var created struct {
		User         store.User `json:"user"`
		PasswordLink string     `json:"password_link"`
	}
	root.must("POST", "/api/v1/users", map[string]any{"email": "x@example.com"}, &created)
	e.anon().must("POST", "/api/auth/setup", map[string]any{"token": linkToken(created.PasswordLink), "password": "x password 1111"}, nil)
	x := e.login("x@example.com", "x password 1111")
	x.must("POST", "/api/me/password", map[string]any{"current": "x password 1111", "new": "x password 2222"}, nil)
	root.must("PATCH", "/api/v1/users/"+created.User.ID.String(), map[string]any{"is_superadmin": true}, nil)
	root.must("PATCH", "/api/v1/users/"+created.User.ID.String(), map[string]any{"is_superadmin": false}, nil)

	// A workspace admin's invite is logged in that workspace.
	var m struct {
		PasswordLink string `json:"password_link"`
	}
	e.user("wsadmin@example.com", "workspace admin pw", false)
	root.must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "wsadmin@example.com", "role": "admin"}, nil)
	e.login("wsadmin@example.com", "workspace admin pw").must("POST", "/api/v1/workspaces/w1/members", map[string]any{"email": "v@example.com", "role": "viewer"}, &m)
	e.anon().must("POST", "/api/auth/setup", map[string]any{"token": linkToken(m.PasswordLink), "password": "v password 1111"}, nil)

	for action, want := range map[string]int{"user.setup_completed": 2, "user.password_changed": 1, "user.superadmin_changed": 2} {
		if n := auditCount(t, e, action); n != want {
			t.Errorf("%s: %d entries, want %d", action, n, want)
		}
	}
	var details string
	if err := e.st.Pool.QueryRow(context.Background(), `SELECT string_agg(details::text, ' ' ORDER BY id) FROM audit_log
		WHERE action = 'user.superadmin_changed'`).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(details, `"superadmin": true`) || !strings.Contains(details, `"superadmin": false`) {
		t.Fatalf("superadmin details: %s", details)
	}
	var inWorkspace int
	if err := e.st.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log a JOIN workspaces w ON w.id = a.workspace_id
		WHERE a.action = 'user.setup_completed' AND w.slug = 'w1'`).Scan(&inWorkspace); err != nil {
		t.Fatal(err)
	}
	if inWorkspace != 1 {
		t.Fatalf("workspace invite completion logged in the workspace: %d", inWorkspace)
	}
	if strings.Contains(details, "password 1111") {
		t.Fatal("password in audit details")
	}
}
