package server_test

import (
	"context"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/kodbrew/openconsentry/internal/store"
)

const previewPath = "/api/panel/workspaces/shop/placeholder-preview"

// previewDecl has one placeholder of each kind the preview must show, with
// examples, and a personal one.
var previewDecl = map[string]any{"format_version": 1, "items": []map[string]any{
	{"name": "price", "type": "money", "required": true, "currencies": []string{"TRY", "USD"},
		"example": map[string]any{"minor": 14900, "currency": "TRY"}},
	{"name": "period", "type": "enum", "required": true, "example": "month_3", "options": []map[string]any{
		{"key": "month_3", "labels": map[string]string{"tr": "her 3 ayda bir", "en": "every 3 months"}}}},
	{"name": "buyer", "type": "text", "required": true, "personal": true, "example": "Ayşe <Yılmaz>"},
	{"name": "start", "type": "date", "required": false, "example": "2026-12-10"},
}}

// dbState is what a preview must leave as it is.
func dbState(t *testing.T, s *shop) [4]int {
	t.Helper()
	var n [4]int
	err := s.e.st.Pool.QueryRow(context.Background(), `SELECT
		(SELECT count(*) FROM audit_log), (SELECT coalesce(sum(revision), 0) FROM document_versions),
		(SELECT count(*) FROM version_contents), (SELECT count(*) FROM consent_events)`).Scan(&n[0], &n[1], &n[2], &n[3])
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPlaceholderPreview(t *testing.T) {
	s := newShop(t, nil)
	d := s.doc("sales", "Sales contract", "contract")
	var draft store.Version
	s.admin.must("POST", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/draft", nil, &draft)
	viewer := s.member("viewer@example.com", "viewer")
	s.e.user("out@example.com", "outsider password", false)
	outsider := s.e.login("out@example.com", "outsider password")
	var tok struct {
		Secret string `json:"secret"`
	}
	s.admin.must("POST", "/api/v1/workspaces/shop/tokens", map[string]any{"name": "ci", "scopes": []string{store.ScopeRead}}, &tok)
	before := dbState(t, s)

	body := "<p>Fiyat {{price}}, {{period}} ödenir. Alıcı: {{buyer}}, başlangıç {{start}}.</p><script>x()</script>"
	req := func(lang string, decl any) map[string]any {
		return map[string]any{"language": lang, "title": "Satış", "body_html": body, "placeholders": decl}
	}

	// Filled with the examples by the server's renderer, escaped, in each language.
	var out struct {
		BodyHTML string            `json:"body_html"`
		Values   map[string]string `json:"values"`
	}
	s.admin.must("POST", previewPath, req("tr", previewDecl), &out)
	if want := "<p>Fiyat 149,00 TL, her 3 ayda bir ödenir. Alıcı: Ayşe &lt;Yılmaz&gt;, başlangıç 10 Aralık 2026.</p>"; out.BodyHTML != want {
		t.Fatalf("tr preview:\n got %s\nwant %s", out.BodyHTML, want)
	}
	// Each value as the renderer wrote it, unescaped, for the panel's list.
	if want := map[string]string{"price": "149,00 TL", "period": "her 3 ayda bir", "buyer": "Ayşe <Yılmaz>",
		"start": "10 Aralık 2026"}; !maps.Equal(out.Values, want) {
		t.Errorf("tr values: %v", out.Values)
	}
	s.admin.must("POST", previewPath, req("en", previewDecl), &out)
	if !strings.Contains(out.BodyHTML, "TRY 149.00") || !strings.Contains(out.BodyHTML, "every 3 months") ||
		!strings.Contains(out.BodyHTML, "10 December 2026") {
		t.Fatalf("en preview: %s", out.BodyHTML)
	}
	// Without a declaration the text is only sanitized, braces and all.
	out.Values = nil
	s.admin.must("POST", previewPath, req("tr", nil), &out)
	if out.BodyHTML != "<p>Fiyat {{price}}, {{period}} ödenir. Alıcı: {{buyer}}, başlangıç {{start}}.</p>" || out.Values == nil || len(out.Values) != 0 {
		t.Fatalf("no declaration: %s %v", out.BodyHTML, out.Values)
	}
	// A viewer may preview too: it writes nothing.
	if st, g := viewer.do("POST", previewPath, req("tr", previewDecl), nil); st != 200 {
		t.Fatalf("viewer: %d %v", st, g)
	}

	// The errors of a save, and of the renderer.
	badDecl := map[string]any{"format_version": 1, "items": []map[string]any{{"name": "price", "type": "money", "currencies": []string{"XXX"}}}}
	if st, g := s.admin.do("POST", previewPath, req("tr", badDecl), nil); st != 400 || errCode(g) != "placeholder_declaration_invalid" ||
		errDetails(g)["field"] != "items[0].currencies[0]" {
		t.Errorf("bad declaration: %d %v", st, g)
	}
	undeclared := map[string]any{"language": "tr", "title": "T", "body_html": "<p>{{price}} {{total}}</p>", "placeholders": previewDecl}
	if st, g := s.admin.do("POST", previewPath, undeclared, nil); st != 422 || errCode(g) != "placeholder_malformed" ||
		errDetails(g)["name"] != "total" || errDetails(g)["reason"] != "undeclared" || errDetails(g)["language"] != "tr" {
		t.Errorf("undeclared: %d %v", st, g)
	}
	inTitle := map[string]any{"language": "en", "title": "T {{price}}", "body_html": "<p>{{price}}</p>", "placeholders": previewDecl}
	if st, g := s.admin.do("POST", previewPath, inTitle, nil); st != 422 || errDetails(g)["reason"] != "in_title" {
		t.Errorf("in title: %d %v", st, g)
	}
	noExample := map[string]any{"format_version": 1, "items": []map[string]any{{"name": "price", "type": "integer", "required": true}}}
	if st, g := s.admin.do("POST", previewPath, map[string]any{"language": "tr", "title": "T", "body_html": "<p>{{price}}</p>",
		"placeholders": noExample}, nil); st != 400 || errCode(g) != "placeholder_missing" || errDetails(g)["name"] != "price" {
		t.Errorf("required without an example: %d %v", st, g)
	}
	if st, g := s.admin.do("POST", previewPath, req("de", previewDecl), nil); st != 400 || errDetails(g)["language"] != "de" {
		t.Errorf("unsupported language: %d %v", st, g)
	}

	// Session only: no session, no CSRF token, another origin, a management token, an outsider.
	if st, g := s.e.anon().do("POST", previewPath, req("tr", previewDecl), nil); st != 401 {
		t.Errorf("anonymous: %d %v", st, g)
	}
	for _, c := range []struct {
		name, csrf, origin string
		want               int
	}{{"without CSRF", "", "", 403}, {"cross-origin", s.admin.csrf, "https://evil.example", 403}} {
		if a := send(s.admin, "POST", previewPath, c.csrf, c.origin); a.status != c.want {
			t.Errorf("%s: %d %s", c.name, a.status, a.body)
		}
	}
	if st, g := apiCall(t, s.e.srv.URL, tok.Secret, "POST", previewPath, req("tr", previewDecl), nil); st != 401 ||
		errCode(g) != "wrong_credential" {
		t.Errorf("management token: %d %v", st, g)
	}
	if st, g := outsider.do("POST", previewPath, req("tr", previewDecl), nil); st != 404 {
		t.Errorf("outsider: %d %v", st, g)
	}

	// Nothing was written by any of it.
	if after := dbState(t, s); after != before {
		t.Errorf("a preview wrote to the database: before %v, after %v", before, after)
	}

	// Rate limited per person, like the other panel budgets.
	limited := false
	for i := 0; i < 130 && !limited; i++ {
		st, g := viewer.do("POST", previewPath, req("tr", previewDecl), nil)
		limited = st == http.StatusTooManyRequests && errCode(g) == "rate_limited"
	}
	if !limited {
		t.Error("previews are not rate limited")
	}
}

// The public page shows a declared version's placeholders as [name] labels,
// never raw braces and never a value.
func TestPublicPagePlaceholderLabels(t *testing.T) {
	s := newShop(t, nil)
	d := s.doc("sales", "Satış sözleşmesi", "contract")
	base := "/api/v1/workspaces/shop/documents/" + d.ID.String()
	var draft store.Version
	s.admin.must("POST", base+"/draft", nil, &draft)
	var saved struct {
		Version store.Version `json:"version"`
	}
	s.admin.must("PUT", base+"/draft", map[string]any{"revision": draft.Revision, "contents": contractTexts,
		"placeholders": contractDecl}, &saved)
	s.admin.must("POST", base+"/draft/publish", map[string]any{"revision": saved.Version.Revision}, nil)
	s.setLink(d, true)

	tr := fetch(t, "GET", s.e.srv.URL+"/doc/shop/sales", nil)
	if tr.status != 200 || !strings.Contains(tr.body, `<p>Fiyat <span class="oc-ph">[price]</span>, <b><span class="oc-ph">[period]</span></b> ödenir.</p>`) ||
		!strings.Contains(tr.body, `class="ph-note"`) {
		t.Fatalf("tr page: %d %s", tr.status, tr.body)
	}
	en := fetch(t, "GET", s.e.srv.URL+"/doc/shop/sales?lang=en", nil)
	if en.status != 200 || !strings.Contains(en.body, `The price is <span class="oc-ph">[price]</span>, paid <span class="oc-ph">[period]</span>.`) {
		t.Fatalf("en page: %d %s", en.status, en.body)
	}
	for _, p := range []page{tr, en} {
		if strings.Contains(p.body, "{{") || strings.Contains(p.body, "}}") || strings.Contains(p.body, "149") {
			t.Errorf("raw placeholder or a value on the page: %s", p.body)
		}
	}

	// Labels per language, escaped; a language without one shows the name.
	labelled := map[string]any{"format_version": 1, "items": []map[string]any{
		{"name": "price", "type": "integer", "labels": map[string]string{"tr": "Fiyat <TL>"}},
		{"name": "period", "type": "text", "labels": map[string]string{"tr": "Ödeme dönemi", "en": "Payment period"}},
	}}
	d3 := s.doc("plans", "Plans", "")
	b3 := "/api/v1/workspaces/shop/documents/" + d3.ID.String()
	s.admin.must("POST", b3+"/draft", nil, &draft)
	s.admin.must("PUT", b3+"/draft", map[string]any{"revision": draft.Revision, "contents": contractTexts,
		"placeholders": labelled}, &saved)
	s.admin.must("POST", b3+"/draft/publish", map[string]any{"revision": saved.Version.Revision}, nil)
	s.setLink(d3, true)
	tr3 := fetch(t, "GET", s.e.srv.URL+"/doc/shop/plans", nil)
	if !strings.Contains(tr3.body, `<p>Fiyat <span class="oc-ph">[Fiyat &lt;TL&gt;]</span>, <b><span class="oc-ph">[Ödeme dönemi]</span></b> ödenir.</p>`) {
		t.Errorf("tr labels: %s", tr3.body)
	}
	en3 := fetch(t, "GET", s.e.srv.URL+"/doc/shop/plans?lang=en", nil)
	if !strings.Contains(en3.body, `The price is <span class="oc-ph">[price]</span>, paid <span class="oc-ph">[Payment period]</span>.`) {
		t.Errorf("en labels: %s", en3.body)
	}

	// A version without a declaration keeps its braces and has no note.
	d2 := s.doc("terms", "Terms", "")
	s.publish(d2, map[string][2]string{"tr": {"Koşullar", "<p>{{x}} olduğu gibi.</p>"}}, nil)
	s.setLink(d2, true)
	p := fetch(t, "GET", s.e.srv.URL+"/doc/shop/terms", nil)
	if p.status != 200 || !strings.Contains(p.body, "<p>{{x}} olduğu gibi.</p>") || strings.Contains(p.body, "ph-note") {
		t.Fatalf("page without placeholders: %d %s", p.status, p.body)
	}
}

// A placeholder's labels are only for the workspace's languages, on save and
// in the preview.
func TestPlaceholderLabelsFollowTheWorkspace(t *testing.T) {
	s := newShop(t, nil)
	s.admin.must("POST", "/api/v1/workspaces", map[string]any{"slug": "solo", "name": "Solo", "default_language": "en",
		"languages": []string{"en"}}, nil)
	var d store.Document
	s.admin.must("POST", "/api/v1/workspaces/solo/documents", map[string]any{"key": "terms", "name": "Terms"}, &d)
	base := "/api/v1/workspaces/solo/documents/" + d.ID.String()
	var draft store.Version
	s.admin.must("POST", base+"/draft", nil, &draft)
	decl := func(labels map[string]string) map[string]any {
		return map[string]any{"format_version": 1, "items": []map[string]any{
			{"name": "price", "type": "integer", "example": 3, "labels": labels}}}
	}
	texts := []map[string]any{{"language": "en", "title": "Terms", "body_html": "<p>{{price}}</p>"}}
	for _, c := range []struct {
		labels      map[string]string
		field, lang string
	}{
		{map[string]string{"tr": "Fiyat"}, "items[0].labels", "tr"},
		{map[string]string{"en": strings.Repeat("x", 61)}, "items[0].labels.en", "en"},
		{map[string]string{"en": "Pri\u0000ce"}, "items[0].labels.en", "en"},
	} {
		if st, g := s.admin.do("PUT", base+"/draft", map[string]any{"revision": draft.Revision, "contents": texts,
			"placeholders": decl(c.labels)}, nil); st != 400 || errCode(g) != "placeholder_declaration_invalid" ||
			errDetails(g)["field"] != c.field || errDetails(g)["language"] != c.lang || errDetails(g)["name"] != "price" {
			t.Errorf("save %v: %d %v", c.labels, st, g)
		}
		if st, g := s.admin.do("POST", "/api/panel/workspaces/solo/placeholder-preview", map[string]any{"language": "en",
			"title": "Terms", "body_html": "<p>{{price}}</p>", "placeholders": decl(c.labels)}, nil); st != 400 ||
			errDetails(g)["field"] != c.field {
			t.Errorf("preview %v: %d %v", c.labels, st, g)
		}
	}
	var saved struct {
		Version store.Version `json:"version"`
	}
	s.admin.must("PUT", base+"/draft", map[string]any{"revision": draft.Revision, "contents": texts,
		"placeholders": decl(map[string]string{"en": "Price"})}, &saved)
	if it := saved.Version.Placeholders.Items[0]; it.Labels["en"] != "Price" {
		t.Errorf("saved labels: %v", it.Labels)
	}
}
