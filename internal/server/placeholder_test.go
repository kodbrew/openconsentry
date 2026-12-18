package server_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/kodbrew/openconsentry/internal/store"
)

// contractDecl declares a price and a period, as a sales contract would.
var contractDecl = map[string]any{"format_version": 1, "items": []map[string]any{
	{"name": "price", "type": "money", "required": true, "currencies": []string{"TRY"},
		"example": map[string]any{"minor": 14900, "currency": "TRY"}},
	{"name": "period", "type": "enum", "required": true, "options": []map[string]any{
		{"key": "month_3", "labels": map[string]string{"tr": "her 3 ayda bir", "en": "every 3 months"}}}},
}}

var contractTexts = []map[string]any{
	{"language": "tr", "title": "Satış sözleşmesi", "body_html": "<p>Fiyat {{price}}, <b>{{period}}</b> ödenir.</p>"},
	{"language": "en", "title": "Sales contract", "body_html": "<p>The price is {{price}}, paid {{period}}.</p>"},
}

func errDetails(g map[string]any) map[string]any {
	e, _ := g["error"].(map[string]any)
	d, _ := e["details"].(map[string]any)
	return d
}

func TestPlaceholderDraftPublishAndRecord(t *testing.T) {
	s := newShop(t, nil)
	d := s.doc("sales", "Sales contract", "contract")
	base := "/api/v1/workspaces/shop/documents/" + d.ID.String()
	var draft store.Version
	s.admin.must("POST", base+"/draft", nil, &draft)
	if draft.Placeholders != nil {
		t.Fatalf("a new draft has no placeholders: %+v", draft.Placeholders)
	}
	rev := draft.Revision
	save := func(body map[string]any) (int, map[string]any) {
		t.Helper()
		body["revision"] = rev
		st, g := s.admin.do("PUT", base+"/draft", body, nil)
		if st == 200 {
			rev++
		}
		return st, g
	}

	// The declaration is checked on its own.
	bad := map[string]any{"format_version": 1, "items": []map[string]any{{"name": "price", "type": "money", "currencies": []string{"XXX"}}}}
	if st, g := save(map[string]any{"contents": contractTexts, "placeholders": bad}); st != 400 ||
		errCode(g) != "placeholder_declaration_invalid" || errDetails(g)["field"] != "items[0].currencies[0]" {
		t.Fatalf("bad declaration: %d %v", st, g)
	}
	// Texts are checked against it: undeclared, split by markup, in an attribute, in the title.
	for _, c := range []struct{ title, body, name, reason string }{
		{"T", "<p>{{price}} {{total}}</p>", "total", "undeclared"},
		{"T", "<p>{{pri<b>ce</b>}}</p>", "price", "split"},
		{"T", `<p><a href="https://shop.example.com/?p={{price}}">x</a></p>`, "price", "in_attribute"},
		{"T {{price}}", "<p>{{price}}</p>", "", "in_title"},
		{"T", "<p>{{price</p>", "price", "unclosed"},
	} {
		st, g := save(map[string]any{"placeholders": contractDecl,
			"contents": []map[string]any{{"language": "tr", "title": c.title, "body_html": c.body}}})
		if st != 422 || errCode(g) != "placeholder_malformed" || errDetails(g)["reason"] != c.reason ||
			(c.name != "" && errDetails(g)["name"] != c.name) {
			t.Errorf("%s: %d %v", c.body, st, g)
		}
	}

	// A good save returns the normalized declaration, and reading the version does too.
	var saved struct {
		Version  store.Version   `json:"version"`
		Contents []store.Content `json:"contents"`
	}
	st, g := save(map[string]any{"contents": contractTexts, "placeholders": contractDecl})
	if st != 200 {
		t.Fatalf("save: %d %v", st, g)
	}
	raw, _ := json.Marshal(g["version"].(map[string]any)["placeholders"])
	if !strings.Contains(string(raw), `"display":"standard"`) || !strings.Contains(string(raw), `"format_version":1`) {
		t.Fatalf("saved declaration: %s", raw)
	}
	s.admin.must("GET", base+"/versions/1", nil, &saved)
	if saved.Version.Placeholders == nil || len(saved.Version.Placeholders.Items) != 2 {
		t.Fatalf("read back: %+v", saved.Version)
	}

	// A save without "placeholders" keeps the declaration (the panel sends none).
	tronly := []map[string]any{contractTexts[0]}
	if st, g := save(map[string]any{"contents": tronly}); st != 200 {
		t.Fatalf("save keeping declaration: %d %v", st, g)
	}
	// Publishing needs every language to use every placeholder.
	enMissing := []map[string]any{contractTexts[0],
		{"language": "en", "title": "Sales contract", "body_html": "<p>The price is {{price}}.</p>"}}
	if st, g := save(map[string]any{"contents": enMissing}); st != 200 {
		t.Fatalf("save: %d %v", st, g)
	}
	st, g = s.admin.do("POST", base+"/draft/publish", map[string]any{"revision": rev}, nil)
	if st != 422 || errCode(g) != "placeholder_language_mismatch" || errDetails(g)["language"] != "en" ||
		errDetails(g)["name"] != "period" {
		t.Fatalf("publish with a missing placeholder: %d %v", st, g)
	}
	if st, g := save(map[string]any{"contents": contractTexts}); st != 200 {
		t.Fatalf("save: %d %v", st, g)
	}
	var v store.Version
	s.admin.must("POST", base+"/draft/publish", map[string]any{"revision": rev}, &v)
	if v.Status != "published" || v.Placeholders == nil {
		t.Fatalf("published: %+v", v)
	}

	// The published declaration is frozen, also against direct writes.
	if _, err := s.e.st.Pool.Exec(context.Background(), `UPDATE document_versions SET placeholders = '{}' WHERE id = $1`, v.ID); err == nil ||
		!strings.Contains(err.Error(), "immutable") {
		t.Fatalf("changing a published declaration: %v", err)
	}
	// A new draft starts from it.
	var next store.Version
	s.admin.must("POST", base+"/draft", nil, &next)
	if next.Number != 2 || next.Placeholders == nil || len(next.Placeholders.Items) != 2 {
		t.Fatalf("next draft: %+v", next)
	}

	// Read APIs carry the declaration and the template.
	st, doc := s.api("GET", "/v1/documents/sales?language=en", nil)
	if st != 200 || doc["body_html"] != "<p>The price is {{price}}, paid {{period}}.</p>" || doc["placeholders"] == nil {
		t.Fatalf("GET /v1/documents/sales: %d %v", st, doc)
	}
	s.gate("checkout", d)
	st, gate := s.api("POST", "/v1/gates/checkout/check", map[string]any{"customer": "c1", "language": "tr"})
	pending := gate["pending"].([]any)[0].(map[string]any)
	if st != 200 || pending["placeholders"] == nil || pending["body_html"] != "<p>Fiyat {{price}}, <b>{{period}}</b> ödenir.</p>" {
		t.Fatalf("gate check: %d %v", st, gate)
	}
	ct := s.clientToken("c1")
	origin := map[string]string{"Origin": "https://shop.example.com"}
	st, cdoc := apiCall(t, s.e.srv.URL, ct, "GET", "/v1/client/documents/sales", nil, origin)
	if st != 200 || cdoc["placeholders"] == nil {
		t.Fatalf("client document: %d %v", st, cdoc)
	}

	// Recording needs a render, which does not exist yet: every record is refused.
	decision := []map[string]any{{"document": "sales", "version_id": pending["version_id"], "sha256": pending["sha256"], "action": "accept"}}
	st, g = s.api("POST", "/v1/consents", map[string]any{"customer": "c1", "idempotency_key": "k1", "language": "tr", "decisions": decision})
	if st != 400 || errCode(g) != "render_required" || errDetails(g)["document"] != "sales" {
		t.Fatalf("record without render: %d %v", st, g)
	}
	st, g = apiCall(t, s.e.srv.URL, ct, "POST", "/v1/client/consents", map[string]any{"idempotency_key": "k2", "decisions": decision}, origin)
	if st != 400 || errCode(g) != "render_required" {
		t.Fatalf("client record without render: %d %v", st, g)
	}
	var n int
	if err := s.e.st.Pool.QueryRow(context.Background(), `SELECT count(*) FROM consent_events`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("events: %d %v", n, err)
	}

	// Imported decisions have no render either.
	var imp struct {
		Secret string `json:"secret"`
	}
	s.admin.must("POST", "/api/v1/workspaces/shop/keys", map[string]any{"name": "migration", "mode": "live", "purpose": "import"}, &imp)
	st, g = apiCall(t, s.e.srv.URL, imp.Secret, "POST", "/v1/import/events", map[string]any{"system": "legacy", "events": []map[string]any{{
		"id": "1", "customer": "u9", "document": "sales", "version": 1, "action": "accepted",
		"occurred_at": v.EffectiveAt.Format("2006-01-02T15:04:05.999999999Z07:00")}}}, nil)
	if st != 400 || errCode(g) != "render_required" {
		t.Fatalf("import: %d %v", st, g)
	}
}

// A document without placeholders reads and records as before: no
// placeholders field anywhere, and its events are recorded.
func TestNoPlaceholdersUnchanged(t *testing.T) {
	s := newShop(t, nil)
	d := s.doc("terms", "Terms", "")
	v := s.publish(d, trTerms, nil)
	if v.Placeholders != nil {
		t.Fatalf("version: %+v", v.Placeholders)
	}
	st, doc := s.api("GET", "/v1/documents/terms", nil)
	if _, has := doc["placeholders"]; st != 200 || has {
		t.Fatalf("GET /v1/documents/terms: %d %v", st, doc)
	}
	var got struct {
		Version map[string]any `json:"version"`
	}
	s.admin.must("GET", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/versions/1", nil, &got)
	if _, has := got.Version["placeholders"]; has {
		t.Fatalf("management version: %v", got.Version)
	}
	st, rec := s.api("POST", "/v1/consents", map[string]any{"customer": "c1", "idempotency_key": "k1",
		"decisions": []map[string]any{{"document": "terms", "version_id": doc["version_id"], "sha256": doc["sha256"], "action": "accept"}}})
	if st != 201 {
		t.Fatalf("record: %d %v", st, rec)
	}
	ev := rec["events"].([]any)[0].(map[string]any)
	keys := []string{}
	for k := range ev {
		keys = append(keys, k)
	}
	for _, k := range keys {
		if strings.Contains(k, "render") || strings.Contains(k, "placeholder") {
			t.Errorf("event has %s", k)
		}
	}
	// Without a declaration, braces are plain text: such a version is never
	// rendered, so it saves and publishes as before.
	braces := map[string][2]string{"tr": {"Terms {{x}}", `<p>{{x}} and a lone }}</p><pre>{"a":{"b":1}}</pre>`}}
	v2 := s.publish(d, braces, nil)
	if v2.Number != 2 || v2.Placeholders != nil {
		t.Fatalf("published with braces: %+v", v2)
	}
	st, doc = s.api("GET", "/v1/documents/terms", nil)
	if _, has := doc["placeholders"]; st != 200 || has || !strings.Contains(doc["body_html"].(string), "{{x}}") {
		t.Fatalf("braces read back: %d %v", st, doc)
	}
	if !reflect.DeepEqual(doc["version"], float64(2)) {
		t.Fatalf("version: %v", doc["version"])
	}
}
