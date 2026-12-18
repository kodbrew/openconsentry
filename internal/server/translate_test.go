package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/kodbrew/openconsentry/internal/config"
	"github.com/kodbrew/openconsentry/internal/store"
)

// fakeProviders imitates the DeepL and OpenAI APIs and records what reached them.
type fakeProviders struct {
	srv *httptest.Server

	mu      sync.Mutex
	fail    int    // answer every call with this status when set
	during  func() // runs while a translation request is at the provider
	deepl   []map[string]any
	deeplH  []http.Header
	openai  []map[string]any
	openaiH []http.Header
}

const leakedBody = "PROVIDER-SECRET-BODY"

func newFakeProviders(t *testing.T) *fakeProviders {
	f := &fakeProviders{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.fail != 0 {
			w.WriteHeader(f.fail)
			_, _ = io.WriteString(w, `{"message":"`+leakedBody+`"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/deepl/v3/languages":
			_, _ = io.WriteString(w, `[
				{"lang":"tr","usable_as_source":true,"usable_as_target":true},
				{"lang":"en","usable_as_source":true,"usable_as_target":false},
				{"lang":"en-GB","usable_as_source":false,"usable_as_target":true},
				{"lang":"en-US","usable_as_source":false,"usable_as_target":true},
				{"lang":"de","usable_as_source":true,"usable_as_target":true}]`)
		case "/deepl/v2/translate":
			if f.during != nil {
				f.during()
			}
			f.deepl = append(f.deepl, body)
			f.deeplH = append(f.deeplH, r.Header.Clone())
			var out []map[string]string
			for _, t := range body["text"].([]any) {
				s := t.(string)
				if strings.HasPrefix(s, "<") {
					s = "<p>Translated</p><script>alert(1)</script><p onclick=\"x()\">Second</p>"
				} else {
					s = "Terms &amp; conditions"
				}
				out = append(out, map[string]string{"detected_source_language": "TR", "text": s})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"translations": out})
		case "/openai/v1/responses":
			f.openai = append(f.openai, body)
			f.openaiH = append(f.openaiH, r.Header.Clone())
			text, _ := json.Marshal(map[string]string{"title": "Privacy notice", "html": "<h2>Notice</h2><script>steal()</script><p>Text</p>"})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "resp_1", "object": "response", "status": "completed",
				"output": []any{map[string]any{"type": "message", "role": "assistant", "status": "completed",
					"content": []any{map[string]any{"type": "output_text", "text": string(text), "annotations": []any{}}}}},
			})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeProviders) configure(c *config.Config) {
	c.TranslateDeepLKey = "deepl-test-key"
	c.TranslateDeepLURL = f.srv.URL + "/deepl"
	c.TranslateOpenAIKey = "sk-openai-test-key"
	c.TranslateOpenAIURL = f.srv.URL + "/openai/v1"
	c.TranslateOpenAIModel = "test-model"
	c.TranslateAllowInsecureURL = true // httptest serves plain http on loopback
}

func auditCount(t *testing.T, e *env, action string) int {
	t.Helper()
	var n int
	if err := e.st.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = $1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTranslation(t *testing.T) {
	f := newFakeProviders(t)
	e := newEnvWith(t, f.configure)
	e.user("root@example.com", "correct horse battery", true)
	e.user("ed@example.com", "editor password 1", false)
	e.user("vi@example.com", "viewer password 1", false)
	e.user("wa@example.com", "wsadmin password 1", false)
	root := e.login("root@example.com", "correct horse battery")
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "shop", "name": "Shop", "default_language": "tr", "languages": []string{"tr", "en", "ja"}}, nil)
	root.must("POST", "/api/v1/workspaces/shop/members", map[string]any{"email": "ed@example.com", "role": "editor"}, nil)
	root.must("POST", "/api/v1/workspaces/shop/members", map[string]any{"email": "vi@example.com", "role": "viewer"}, nil)
	root.must("POST", "/api/v1/workspaces/shop/members", map[string]any{"email": "wa@example.com", "role": "admin"}, nil)
	var doc store.Document
	root.must("POST", "/api/v1/workspaces/shop/documents", map[string]any{"key": "signup-agreement", "name": "Signup agreement"}, &doc)
	path := "/api/v1/workspaces/shop/documents/" + doc.ID.String() + "/translate"
	body := func(provider string) map[string]any {
		return map[string]any{"from": "tr", "to": "en", "provider": provider, "title": "Kullanım koşulları",
			"html": "<p>Merhaba <strong>dünya</strong></p>"}
	}

	ed := e.login("ed@example.com", "editor password 1")
	vi := e.login("vi@example.com", "viewer password 1")
	wa := e.login("wa@example.com", "wsadmin password 1")

	// The panel learns the provider names, never the keys.
	var me map[string]any
	ed.must("GET", "/api/me", nil, &me)
	raw, _ := json.Marshal(me)
	if strings.Contains(string(raw), "test-key") || !strings.Contains(string(raw), `"translation_providers":["deepl","openai"]`) {
		t.Fatalf("/api/me: %s", raw)
	}

	// Off by default.
	if st, g := ed.do("POST", path, body("deepl"), nil); st != 403 || errCode(g) != "translation_disabled" {
		t.Fatalf("disabled workspace: %d %v", st, g)
	}
	// Only an instance superadmin may turn it on, not even the workspace admin.
	for _, c := range []*client{ed, wa} {
		if st, _ := c.do("PATCH", "/api/v1/workspaces/shop", map[string]any{"ai_translation": true}, nil); st != 403 {
			t.Fatalf("non-superadmin toggled: %d", st)
		}
	}
	var upd struct {
		Workspace store.Workspace `json:"workspace"`
	}
	root.must("PATCH", "/api/v1/workspaces/shop", map[string]any{"ai_translation": true}, &upd)
	if !upd.Workspace.AITranslation {
		t.Fatal("not turned on")
	}
	root.must("PATCH", "/api/v1/workspaces/shop", map[string]any{"ai_translation": true}, nil) // no change, no entry
	if n := auditCount(t, e, "workspace.ai_translation_changed"); n != 1 {
		t.Fatalf("toggle audit entries: %d", n)
	}
	var settings struct {
		Workspace store.Workspace `json:"workspace"`
	}
	wa.must("GET", "/api/v1/workspaces/shop/settings", nil, &settings)
	if !settings.Workspace.AITranslation {
		t.Fatal("settings do not show the permission")
	}

	// Viewers cannot translate.
	if st, _ := vi.do("POST", path, body("deepl"), nil); st != 403 {
		t.Fatalf("viewer: %d", st)
	}

	// DeepL.
	var out struct {
		Title string `json:"title"`
		HTML  string `json:"html"`
	}
	ed.must("POST", path, body("deepl"), &out)
	if out.Title != "Terms & conditions" || out.HTML != "<p>Translated</p><p>Second</p>" {
		t.Fatalf("deepl result: %+v", out)
	}
	dr, dh := f.deepl[0], f.deeplH[0]
	if dh.Get("Authorization") != "DeepL-Auth-Key deepl-test-key" || dr["tag_handling"] != "html" ||
		dr["source_lang"] != "tr" || dr["target_lang"] != "en-GB" {
		t.Fatalf("deepl request: %v %v", dr, dh)
	}
	if texts := dr["text"].([]any); len(texts) != 2 || texts[1] != "<p>Merhaba <strong>dünya</strong></p>" {
		t.Fatalf("deepl texts: %v", texts)
	}

	// OpenAI.
	ed.must("POST", path, body("openai"), &out)
	if out.Title != "Privacy notice" || out.HTML != "<h2>Notice</h2><p>Text</p>" {
		t.Fatalf("openai result: %+v", out)
	}
	or, oh := f.openai[0], f.openaiH[0]
	format, _ := or["text"].(map[string]any)["format"].(map[string]any)
	if oh.Get("Authorization") != "Bearer sk-openai-test-key" || or["model"] != "test-model" || or["store"] != false ||
		format["type"] != "json_schema" || !strings.Contains(or["input"].(string), "Merhaba") ||
		!strings.Contains(or["instructions"].(string), `"tr"`) || !strings.Contains(or["instructions"].(string), `"en"`) {
		t.Fatalf("openai request: %v %v", or, oh)
	}
	// Only the fixed prompt and the text go out: no workspace or person.
	sent, _ := json.Marshal(or)
	for _, s := range []string{"Shop", "shop", "ed@example.com", "signup", "Signup", doc.ID.String()} {
		if strings.Contains(string(sent), s) {
			t.Fatalf("openai request carries %q: %s", s, sent)
		}
	}

	// A language the provider cannot handle is refused before sending.
	b := body("deepl")
	b["to"] = "ja"
	if st, g := ed.do("POST", path, b, nil); st != 400 || errCode(g) != "translation_language_unsupported" {
		t.Fatalf("unsupported: %d %v", st, g)
	}
	// Too large.
	b = body("deepl")
	b["html"] = "<p>" + strings.Repeat("a", 210<<10) + "</p>"
	if st, g := ed.do("POST", path, b, nil); st != 413 || errCode(g) != "translation_too_large" {
		t.Fatalf("oversize: %d %v", st, g)
	}
	// A language outside the workspace.
	b = body("deepl")
	b["to"] = "de"
	if st, _ := ed.do("POST", path, b, nil); st != 400 {
		t.Fatalf("foreign language: %d", st)
	}

	// Provider failure: 502, and nothing of its answer is passed on.
	f.mu.Lock()
	f.fail = 456
	f.mu.Unlock()
	st, g := ed.do("POST", path, body("deepl"), nil)
	if st != 502 || errCode(g) != "translation_failed" {
		t.Fatalf("provider error: %d %v", st, g)
	}
	if raw, _ := json.Marshal(g); strings.Contains(string(raw), leakedBody) || !strings.Contains(string(raw), `"reason":"quota"`) {
		t.Fatalf("provider error body: %s", raw)
	}

	// Every call that sent text is audited, without the text.
	if n := auditCount(t, e, "document.translated"); n != 3 {
		t.Fatalf("translation audit entries: %d", n)
	}
	var details string
	if err := e.st.Pool.QueryRow(context.Background(), `SELECT string_agg(details::text, ' ') FROM audit_log WHERE action = 'document.translated'`).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(details, "Merhaba") || strings.Contains(details, "Kullanım") || !strings.Contains(details, `"provider": "openai"`) {
		t.Fatalf("audit details: %s", details)
	}

	// Turned off again: refused at once.
	root.must("PATCH", "/api/v1/workspaces/shop", map[string]any{"ai_translation": false}, nil)
	if st, g := ed.do("POST", path, body("openai"), nil); st != 403 || errCode(g) != "translation_disabled" {
		t.Fatalf("after turning off: %d %v", st, g)
	}
	if n := auditCount(t, e, "workspace.ai_translation_changed"); n != 2 {
		t.Fatalf("toggle audit entries: %d", n)
	}
}

// Text that left the server is audited even when the caller loses the role
// that allowed it while the provider is still working.
func TestTranslationAuditedWhenRoleLostMidCall(t *testing.T) {
	f := newFakeProviders(t)
	e := newEnvWith(t, f.configure)
	e.user("root@example.com", "correct horse battery", true)
	e.user("ed@example.com", "editor password 1", false)
	root := e.login("root@example.com", "correct horse battery")
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "shop", "name": "Shop", "default_language": "tr", "languages": []string{"tr", "en"}}, nil)
	root.must("POST", "/api/v1/workspaces/shop/members", map[string]any{"email": "ed@example.com", "role": "editor"}, nil)
	root.must("PATCH", "/api/v1/workspaces/shop", map[string]any{"ai_translation": true}, nil)
	var doc store.Document
	root.must("POST", "/api/v1/workspaces/shop/documents", map[string]any{"key": "terms", "name": "Terms"}, &doc)
	ed := e.login("ed@example.com", "editor password 1")

	f.mu.Lock()
	f.during = func() {
		if _, err := e.st.Pool.Exec(context.Background(), `UPDATE workspace_members SET role = 'viewer'
			WHERE user_id = (SELECT id FROM users WHERE email = 'ed@example.com')`); err != nil {
			t.Error(err)
		}
	}
	f.mu.Unlock()
	ed.do("POST", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/translate",
		map[string]any{"from": "tr", "to": "en", "provider": "deepl", "title": "Başlık", "html": "<p>Metin</p>"}, nil)
	if len(f.deepl) != 1 {
		t.Fatalf("provider calls: %d", len(f.deepl))
	}
	if n := auditCount(t, e, "document.translated"); n != 1 {
		t.Fatalf("translation audit entries after losing the role: %d", n)
	}
}

func TestTranslationNotConfigured(t *testing.T) {
	e := newEnv(t)
	e.user("root@example.com", "correct horse battery", true)
	root := e.login("root@example.com", "correct horse battery")
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "shop", "name": "Shop", "default_language": "tr", "languages": []string{"tr", "en"}}, nil)
	root.must("PATCH", "/api/v1/workspaces/shop", map[string]any{"ai_translation": true}, nil)
	var doc store.Document
	root.must("POST", "/api/v1/workspaces/shop/documents", map[string]any{"key": "terms", "name": "Terms"}, &doc)
	st, g := root.do("POST", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/translate",
		map[string]any{"from": "tr", "to": "en", "provider": "deepl", "title": "Başlık", "html": "<p>Metin</p>"}, nil)
	if st != 409 || errCode(g) != "translation_not_configured" {
		t.Fatalf("no provider: %d %v", st, g)
	}
	var me map[string]any
	root.must("GET", "/api/me", nil, &me)
	if ps, ok := me["translation_providers"].([]any); !ok || len(ps) != 0 {
		t.Fatalf("providers: %v", me["translation_providers"])
	}
}

func errCode(g map[string]any) string {
	e, _ := g["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}
