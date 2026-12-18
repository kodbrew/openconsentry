package server_test

import (
	"strings"
	"testing"
	"time"
)

func TestClientDocument(t *testing.T) {
	s := newShop(t, nil)
	terms := s.doc("terms", "Kullanım Koşulları", "contract")
	s.publish(terms, map[string][2]string{"tr": {"Kullanım Koşulları", "<p>Bir.</p>"}, "en": {"Terms of Use", "<p>One.</p>"}}, nil)
	s.publish(terms, map[string][2]string{"tr": {"Kullanım Koşulları", "<p>İki.</p>"}}, nil)
	future := time.Now().Add(72 * time.Hour)
	s.publish(terms, map[string][2]string{"tr": {"Kullanım Koşulları", "<p>Üç.</p>"}}, &future)
	u := s.setLink(terms, true)

	// Another workspace with its own "terms" and a document "secret".
	s.admin.must("POST", "/api/v1/workspaces", map[string]any{"slug": "other", "name": "Other", "default_language": "en"}, nil)
	var other struct {
		ID string `json:"id"`
	}
	s.admin.must("POST", "/api/v1/workspaces/other/documents", map[string]any{"key": "secret", "name": "Secret"}, &other)

	ct := s.clientToken("user-1")
	get := func(path string) (int, map[string]any) {
		t.Helper()
		return apiCall(t, s.e.srv.URL, ct, "GET", path, nil, map[string]string{"Origin": "https://shop.example.com"})
	}
	st, d := get("/v1/client/documents/terms")
	if st != 200 {
		t.Fatalf("client document: %d %v", st, d)
	}
	if d["version"] != float64(2) || !strings.Contains(d["body_html"].(string), "İki") || d["category"] != "contract" ||
		d["public_url"] != *u || d["status"] != "missing" || d["required"] != false || d["sha256"] == "" {
		t.Fatalf("document: %v", d)
	}
	vs := d["versions"].([]any)
	if len(vs) != 2 || vs[0].(map[string]any)["version"] != float64(2) || vs[1].(map[string]any)["version"] != float64(1) {
		t.Fatalf("versions (no scheduled one): %v", vs)
	}
	if langs := vs[1].(map[string]any)["languages"].([]any); len(langs) != 2 {
		t.Fatalf("languages of v1: %v", langs)
	}
	if st, d := get("/v1/client/documents/terms?version=1&language=en"); st != 200 || d["version"] != float64(1) ||
		d["language"] != "en" || !strings.Contains(d["body_html"].(string), "One.") {
		t.Fatalf("v1 in English: %d %v", st, d)
	}
	if st, d := get("/v1/client/documents/terms?version=2&language=en"); st != 200 || d["language"] != "tr" {
		t.Fatalf("missing language falls back: %d %v", st, d)
	}
	for _, q := range []string{"?version=3", "?version=9"} {
		if st, g := get("/v1/client/documents/terms" + q); st != 404 {
			t.Fatalf("%s: %d %v", q, st, g)
		}
	}
	if st, _ := get("/v1/client/documents/terms?version=x"); st != 400 {
		t.Fatalf("malformed version: %d", st)
	}
	// Only the token's own workspace.
	if st, _ := get("/v1/client/documents/secret"); st != 404 {
		t.Fatalf("another workspace's document: %d", st)
	}
	// Archived documents and documents with nothing in effect are not found.
	draft := s.doc("draft", "Draft", "notice")
	if st, _ := get("/v1/client/documents/draft"); st != 404 {
		t.Fatalf("draft-only document: %d", st)
	}
	s.admin.must("POST", "/api/v1/workspaces/shop/documents/"+terms.ID.String()+"/archive", nil, nil)
	if st, _ := get("/v1/client/documents/terms"); st != 404 {
		t.Fatalf("archived document: %d", st)
	}
	s.admin.must("POST", "/api/v1/workspaces/shop/documents/"+terms.ID.String()+"/restore", nil, nil)
	_ = draft
	// A server key cannot use the client route, and a client token needs an allowed origin.
	if st, _ := s.api("GET", "/v1/client/documents/terms", nil); st != 401 {
		t.Fatalf("server key on the client route: %d", st)
	}
	if st, _ := apiCall(t, s.e.srv.URL, ct, "GET", "/v1/client/documents/terms", nil, map[string]string{"Origin": "https://evil.example"}); st != 403 {
		t.Fatalf("foreign origin: %d", st)
	}

	// The status follows the customer's decisions about the version in effect.
	st, g := apiCall(t, s.e.srv.URL, s.key, "POST", "/v1/gates/signup/check", map[string]any{"customer": "user-1"}, nil)
	if st != 404 {
		t.Fatalf("no gate yet: %d %v", st, g)
	}
	s.gate("signup", terms)
	_, chk := s.api("POST", "/v1/gates/signup/check", map[string]any{"customer": "user-1"})
	p := chk["pending"].([]any)[0].(map[string]any)
	if p["public_url"] != *u || p["category"] != "contract" {
		t.Fatalf("gate check document: %v", p)
	}
	if st, rec := s.api("POST", "/v1/consents", map[string]any{"customer": "user-1", "gate": "signup", "idempotency_key": "k1",
		"decisions": []map[string]any{{"document": "terms", "version_id": p["version_id"], "sha256": p["sha256"], "action": "accept"}}}); st != 201 ||
		rec["gate"].(map[string]any)["documents"].([]any)[0].(map[string]any)["public_url"] != *u {
		t.Fatalf("record: %d %v", st, rec)
	}
	if _, d := get("/v1/client/documents/terms"); d["status"] != "accepted" || d["accepted_version"] != float64(2) {
		t.Fatalf("after accepting: %v", d)
	}
	if _, d := get("/v1/client/documents/terms?version=1"); d["status"] != "accepted" || d["version"] != float64(1) {
		t.Fatalf("status is about the version in effect: %v", d)
	}

	// The server API carries category and public_url too; null when the link is off.
	if st, d := s.api("GET", "/v1/documents/terms", nil); st != 200 || d["public_url"] != *u || d["category"] != "contract" {
		t.Fatalf("server API document: %d %v", st, d)
	}
	if _, list := s.api("GET", "/v1/documents", nil); list["documents"].([]any)[0].(map[string]any)["public_url"] != *u {
		t.Fatalf("server API list: %v", list)
	}
	s.setLink(terms, false)
	if _, d := s.api("GET", "/v1/documents/terms/versions/1", nil); d["public_url"] != nil {
		t.Fatalf("public_url while off: %v", d["public_url"])
	}
	if _, d := get("/v1/client/documents/terms"); d["public_url"] != nil {
		t.Fatalf("client public_url while off: %v", d["public_url"])
	}
}
