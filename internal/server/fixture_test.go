package server_test

import (
	"testing"
	"time"

	"github.com/kodbrew/openconsentry/internal/config"
	"github.com/kodbrew/openconsentry/internal/store"
)

// shop is a workspace "shop" (Turkish by default, English too) with a signed-in
// instance administrator and a live application key.
type shop struct {
	t     *testing.T
	e     *env
	admin *client
	key   string
}

func newShop(t *testing.T, adjust func(*config.Config)) *shop {
	t.Helper()
	e := newEnvWith(t, adjust)
	e.user("root@example.com", "correct horse battery", true)
	admin := e.login("root@example.com", "correct horse battery")
	admin.must("POST", "/api/v1/workspaces", map[string]any{"slug": "shop", "name": "Örnek Mağaza", "default_language": "tr",
		"languages": []string{"tr", "en"}, "allowed_origins": []string{"https://shop.example.com"}}, nil)
	var key struct {
		Secret string `json:"secret"`
	}
	admin.must("POST", "/api/v1/workspaces/shop/keys", map[string]any{"name": "backend", "mode": "live"}, &key)
	return &shop{t: t, e: e, admin: admin, key: key.Secret}
}

// doc creates a document; category "" leaves the default.
func (s *shop) doc(key, name, category string) store.Document {
	s.t.Helper()
	body := map[string]any{"key": key, "name": name}
	if category != "" {
		body["category"] = category
	}
	var d store.Document
	s.admin.must("POST", "/api/v1/workspaces/shop/documents", body, &d)
	return d
}

// publish writes a draft with the given texts (language to title and body)
// and publishes it, effective now or at eff.
func (s *shop) publish(d store.Document, texts map[string][2]string, eff *time.Time) store.Version {
	s.t.Helper()
	var draft store.Version
	s.admin.must("POST", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/draft", nil, &draft)
	var contents []map[string]any
	for lang, tb := range texts {
		contents = append(contents, map[string]any{"language": lang, "title": tb[0], "body_html": tb[1]})
	}
	var saved struct {
		Version store.Version `json:"version"`
	}
	s.admin.must("PUT", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/draft", map[string]any{"revision": draft.Revision, "contents": contents}, &saved)
	body := map[string]any{"revision": saved.Version.Revision}
	if eff != nil {
		body["effective_at"] = eff.UTC().Format(time.RFC3339Nano)
	}
	var v store.Version
	s.admin.must("POST", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/draft/publish", body, &v)
	return v
}

// gate creates a gate with the given documents, all required.
func (s *shop) gate(key string, docs ...store.Document) {
	s.t.Helper()
	var ds []map[string]any
	for _, d := range docs {
		ds = append(ds, map[string]any{"document_id": d.ID, "required": true})
	}
	s.admin.must("POST", "/api/v1/workspaces/shop/gates", map[string]any{"key": key, "name": key, "documents": ds}, nil)
}

// clientToken returns a client token for a customer.
func (s *shop) clientToken(customer string) string {
	s.t.Helper()
	st, tok := apiCall(s.t, s.e.srv.URL, s.key, "POST", "/v1/client-tokens", map[string]any{"customer": customer}, nil)
	if st != 201 {
		s.t.Fatalf("client token: %d %v", st, tok)
	}
	return tok["token"].(string)
}

// api calls the server API with the live key.
func (s *shop) api(method, path string, body any) (int, map[string]any) {
	s.t.Helper()
	return apiCall(s.t, s.e.srv.URL, s.key, method, path, body, nil)
}

// member adds a workspace member with a password and signs them in.
func (s *shop) member(email, role string) *client {
	s.t.Helper()
	s.e.user(email, "member password 1", false)
	s.admin.must("POST", "/api/v1/workspaces/shop/members", map[string]any{"email": email, "role": role}, nil)
	return s.e.login(email, "member password 1")
}

var trTerms = map[string][2]string{"tr": {"Kullanım Koşulları", "<p>Koşullar.</p>"}}
