package server_test

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/kodbrew/openconsentry/internal/store"
)

// themeOf returns the "theme" of a response as compact JSON.
func themeOf(t *testing.T, res map[string]any) string {
	t.Helper()
	th, ok := res["theme"]
	if !ok {
		t.Fatalf("no theme in %v", res)
	}
	b, _ := json.Marshal(th)
	return string(b)
}

func TestAppearance(t *testing.T) {
	s := newShop(t, nil)
	terms := s.doc("terms", "Kullanım Koşulları", "contract")
	s.publish(terms, trTerms, nil)
	s.gate("signup", terms)
	origin := map[string]string{"Origin": "https://shop.example.com"}

	// Nothing set: theme is {} everywhere, and the gate does not ask for scrolling.
	ct := s.clientToken("c1")
	st, res := apiCall(t, s.e.srv.URL, ct, "POST", "/v1/client/gates/signup/check", map[string]any{}, origin)
	if st != 200 || themeOf(t, res) != `{}` || res["require_scroll_to_end"] != false {
		t.Fatalf("default check: %d %v", st, res)
	}
	st, res = apiCall(t, s.e.srv.URL, ct, "GET", "/v1/client/documents/terms", nil, origin)
	if st != 200 || themeOf(t, res) != `{}` {
		t.Fatalf("default document: %d %v", st, res)
	}

	// Validation: every field is checked, nothing is stored on a refusal.
	for name, body := range map[string]any{
		"short hex":         map[string]any{"light": map[string]any{"accent": "#FFF"}},
		"named colour":      map[string]any{"dark": map[string]any{"text": "white"}},
		"unknown token":     map[string]any{"light": map[string]any{"accentColor": "#2563EB"}},
		"camelCase token":   map[string]any{"light": map[string]any{"accentForeground": "#FFFFFF"}},
		"unknown key":       map[string]any{"sepia": map[string]any{}},
		"radius too large":  map[string]any{"corner_radius": 25},
		"negative radius":   map[string]any{"corner_radius": -1},
		"font with a quote": map[string]any{"font_family": "Inter'; color: red"},
		"font with a comma": map[string]any{"font_family": "Inter, sans-serif"},
		"font too long":     map[string]any{"font_family": strings.Repeat("a", 101)},
	} {
		if st, g := s.admin.do("PUT", "/api/v1/workspaces/shop/appearance", body, nil); st != 400 || errCode(g) != "invalid_request" {
			t.Fatalf("%s: %d %v", name, st, g)
		}
	}

	// A viewer may read it, not change it; a publisher may change it.
	viewer := s.member("viewer@example.com", "viewer")
	if st, g := viewer.do("PUT", "/api/v1/workspaces/shop/appearance", map[string]any{"corner_radius": 4}, nil); st != 403 {
		t.Fatalf("viewer put: %d %v", st, g)
	}
	publisher := s.member("publisher@example.com", "publisher")
	var put struct {
		Appearance store.Appearance `json:"appearance"`
		Changed    []string         `json:"changed"`
	}
	publisher.must("PUT", "/api/v1/workspaces/shop/appearance", map[string]any{
		"light":         map[string]any{"accent": "#2563eb", "text": ""},
		"dark":          map[string]any{},
		"corner_radius": 12, "font_family": " Inter ",
	}, &put)
	if put.Appearance.Light == nil || put.Appearance.Light.Accent != "#2563EB" || put.Appearance.Dark != nil ||
		put.Appearance.FontFamily != "Inter" || strings.Join(put.Changed, ",") != "light.accent,corner_radius,font_family" {
		t.Fatalf("put: %+v", put)
	}
	var got map[string]any
	viewer.must("GET", "/api/v1/workspaces/shop/appearance", nil, &got)
	want := `{"corner_radius":12,"font_family":"Inter","light":{"accent":"#2563EB"}}`
	if b, _ := json.Marshal(got["appearance"]); string(b) != want {
		t.Fatalf("get: %s", b)
	}
	// Saving the same again changes nothing and is not audited twice.
	publisher.must("PUT", "/api/v1/workspaces/shop/appearance", map[string]any{"light": map[string]any{"accent": "#2563EB"}, "corner_radius": 12,
		"font_family": "Inter"}, &put)
	if len(put.Changed) != 0 {
		t.Fatalf("unchanged put: %v", put.Changed)
	}
	var audits []string
	rows, err := s.e.st.Pool.Query(context.Background(), `SELECT details::text FROM audit_log WHERE action = 'workspace.appearance_changed' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			t.Fatal(err)
		}
		audits = append(audits, d)
	}
	rows.Close()
	if len(audits) != 1 || !strings.Contains(audits[0], `"changed": ["light.accent", "corner_radius", "font_family"]`) {
		t.Fatalf("audit: %v", audits)
	}

	// Clients and the server API now carry the set keys only.
	st, res = apiCall(t, s.e.srv.URL, ct, "POST", "/v1/client/gates/signup/check", map[string]any{}, origin)
	if st != 200 || themeOf(t, res) != want {
		t.Fatalf("themed check: %d %v", st, res)
	}
	st, res = apiCall(t, s.e.srv.URL, ct, "GET", "/v1/client/documents/terms", nil, origin)
	if st != 200 || themeOf(t, res) != want {
		t.Fatalf("themed document: %d %v", st, res)
	}
	if st, res = s.api("POST", "/v1/gates/signup/check", map[string]any{"customer": "c2"}); st != 200 || themeOf(t, res) != want {
		t.Fatalf("server check: %d %v", st, res)
	}
	if st, res = s.api("GET", "/v1/workspace", nil); st != 200 || themeOf(t, res) != want || res["workspace"] != "shop" {
		t.Fatalf("server workspace: %d %v", st, res)
	}
	if st, res = s.api("GET", "/v1/gates", nil); st != 200 || themeOf(t, res) != want ||
		res["gates"].([]any)[0].(map[string]any)["require_scroll_to_end"] != false {
		t.Fatalf("server gates: %d %v", st, res)
	}

	// Reset: an empty body clears everything.
	var reset map[string]any
	publisher.must("PUT", "/api/v1/workspaces/shop/appearance", map[string]any{}, &reset)
	if b, _ := json.Marshal(reset); string(b) != `{"appearance":{},"changed":["light.accent","corner_radius","font_family"]}` {
		t.Fatalf("reset: %s", b)
	}
}

func TestGateScrollSetting(t *testing.T) {
	s := newShop(t, nil)
	terms := s.doc("terms", "Kullanım Koşulları", "contract")
	s.publish(terms, trTerms, nil)
	s.gate("signup", terms)
	var list struct {
		Gates []store.Gate `json:"gates"`
	}
	s.admin.must("GET", "/api/v1/workspaces/shop/gates", nil, &list)
	g := list.Gates[0]
	if g.RequireScrollToEnd {
		t.Fatal("a new gate asks for scrolling")
	}
	docs := []map[string]any{{"document_id": terms.ID, "required": true}}
	path := "/api/v1/workspaces/shop/gates/" + g.ID.String()

	viewer := s.member("viewer@example.com", "viewer")
	if st, _ := viewer.do("PUT", path, map[string]any{"key": "signup", "name": "signup", "documents": docs, "require_scroll_to_end": true}, nil); st != 403 {
		t.Fatalf("viewer: %d", st)
	}
	publisher := s.member("publisher@example.com", "publisher")
	var out store.Gate
	publisher.must("PUT", path, map[string]any{"key": "signup", "name": "signup", "documents": docs, "require_scroll_to_end": true}, &out)
	if !out.RequireScrollToEnd {
		t.Fatalf("turned on: %+v", out)
	}
	// An update without the field keeps it.
	publisher.must("PUT", path, map[string]any{"key": "signup", "name": "Sign-up", "documents": docs}, &out)
	if !out.RequireScrollToEnd || out.Name != "Sign-up" {
		t.Fatalf("kept: %+v", out)
	}
	ct := s.clientToken("c1")
	st, res := apiCall(t, s.e.srv.URL, ct, "POST", "/v1/client/gates/signup/check", map[string]any{}, map[string]string{"Origin": "https://shop.example.com"})
	if st != 200 || res["require_scroll_to_end"] != true {
		t.Fatalf("client check: %d %v", st, res)
	}
	if st, res = s.api("GET", "/v1/gates", nil); st != 200 || res["gates"].([]any)[0].(map[string]any)["require_scroll_to_end"] != true {
		t.Fatalf("server gates: %d %v", st, res)
	}
	publisher.must("PUT", path, map[string]any{"key": "signup", "name": "Sign-up", "documents": docs, "require_scroll_to_end": false}, &out)
	if out.RequireScrollToEnd {
		t.Fatalf("turned off: %+v", out)
	}
	var details string
	if err := s.e.st.Pool.QueryRow(context.Background(), `SELECT string_agg(details::text, ' ' ORDER BY id) FROM audit_log
		WHERE action = 'gate.scroll_setting_changed'`).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if details != `{"to": true, "from": false} {"to": false, "from": true}` {
		t.Fatalf("audit: %s", details)
	}
	// Created with it on.
	var created store.Gate
	s.admin.must("POST", "/api/v1/workspaces/shop/gates", map[string]any{"key": "checkout", "name": "Checkout", "documents": docs, "require_scroll_to_end": true}, &created)
	if !created.RequireScrollToEnd {
		t.Fatalf("created: %+v", created)
	}
}

func TestScrollEvidence(t *testing.T) {
	s := newShop(t, nil)
	terms := s.doc("terms", "Kullanım Koşulları", "contract")
	privacy := s.doc("privacy", "Aydınlatma Metni", "notice")
	marketing := s.doc("marketing", "Ticari İleti İzni", "")
	for _, d := range []store.Document{terms, privacy, marketing} {
		s.publish(d, map[string][2]string{"tr": {d.Name, "<p>" + d.Name + ".</p>"}}, nil)
	}
	s.gate("signup", terms, privacy, marketing)
	pending := func(customer string) []any {
		t.Helper()
		st, res := s.api("POST", "/v1/gates/signup/check", map[string]any{"customer": customer})
		if st != 200 {
			t.Fatalf("check: %d %v", st, res)
		}
		var ds []any
		for _, p := range res["pending"].([]any) {
			p := p.(map[string]any)
			ds = append(ds, map[string]any{"document": p["document"], "version_id": p["version_id"], "sha256": p["sha256"], "action": "accept"})
		}
		return ds
	}
	origin := map[string]string{"Origin": "https://shop.example.com"}

	// The gate's explicit presentation: all opened, two read to the end, scrolling required.
	ct := s.clientToken("c1")
	body := map[string]any{"gate": "signup", "idempotency_key": "g-1", "decisions": pending("c1"),
		"presentation": map[string]any{"method": "explicit", "opened_documents": []string{"terms", "privacy", "marketing"},
			"scrolled_documents": []string{"terms", "marketing"}, "scroll_required": true}}
	st, rec := apiCall(t, s.e.srv.URL, ct, "POST", "/v1/client/consents", body, origin)
	if st != 201 {
		t.Fatalf("record: %d %v", st, rec)
	}
	byDoc := map[string]map[string]any{}
	for _, e := range rec["events"].([]any) {
		byDoc[e.(map[string]any)["document"].(string)] = e.(map[string]any)
	}
	for key, scrolled := range map[string]bool{"terms": true, "privacy": false, "marketing": true} {
		e := byDoc[key]
		if e["document_scrolled_to_end"] != scrolled || e["scroll_required"] != true || e["document_opened"] != true {
			t.Fatalf("%s event: %v", key, e)
		}
		if c := e["canonical"].(string); !strings.HasSuffix(c, `"document_opened":true,"document_scrolled_to_end":`+map[bool]string{true: "true", false: "false"}[scrolled]+`,"scroll_required":true}`) {
			t.Fatalf("%s canonical: %s", key, c)
		}
	}
	if got := byDoc["terms"]["presentation_text"]; got != "Explicit choice. Kullanım Koşulları opened, read to the end (required)." {
		t.Fatalf("presentation_text: %v", got)
	}
	if got := byDoc["privacy"]["presentation_text"]; got != "Explicit choice. Aydınlatma Metni opened, not read to the end (required)." {
		t.Fatalf("presentation_text: %v", got)
	}
	// [] is not the same request as a missing list.
	body2 := map[string]any{"gate": "signup", "idempotency_key": "g-1", "decisions": body["decisions"],
		"presentation": map[string]any{"method": "explicit", "opened_documents": []string{"terms", "privacy", "marketing"},
			"scroll_required": true}}
	if st, g := apiCall(t, s.e.srv.URL, ct, "POST", "/v1/client/consents", body2, origin); st != 409 || errCode(g) != "idempotency_mismatch" {
		t.Fatalf("other presentation, same key: %d %v", st, g)
	}

	// Only scroll_required: no document_scrolled_to_end.
	st, rec = s.api("POST", "/v1/consents", map[string]any{"customer": "c2", "gate": "signup", "idempotency_key": "g-2",
		"decisions": pending("c2"), "presentation": map[string]any{"method": "explicit", "opened_documents": []string{"terms"}, "scroll_required": false}})
	if st != 201 {
		t.Fatalf("record: %d %v", st, rec)
	}
	e := rec["events"].([]any)[0].(map[string]any)
	if _, ok := e["document_scrolled_to_end"]; ok || e["scroll_required"] != false || strings.Contains(e["canonical"].(string), "document_scrolled_to_end") ||
		!strings.HasSuffix(e["canonical"].(string), `"document_opened":true,"scroll_required":false}`) ||
		e["presentation_text"] != "Explicit choice. Kullanım Koşulları opened (reading to the end not required)." {
		t.Fatalf("scroll_required only: %v", e)
	}
	// An empty list: sent, so false on every event.
	st, rec = s.api("POST", "/v1/consents", map[string]any{"customer": "c3", "gate": "signup", "idempotency_key": "g-3",
		"decisions": pending("c3"), "presentation": map[string]any{"method": "explicit", "opened_documents": []string{}, "scrolled_documents": []string{}}})
	if st != 201 {
		t.Fatalf("record: %d %v", st, rec)
	}
	for _, x := range rec["events"].([]any) {
		e := x.(map[string]any)
		if e["document_scrolled_to_end"] != false || e["document_opened"] != false || e["scroll_required"] != nil ||
			!strings.HasSuffix(e["canonical"].(string), `"document_opened":false,"document_scrolled_to_end":false}`) {
			t.Fatalf("empty scrolled list: %v", e)
		}
	}

	// scrolled_documents must be a subset of opened_documents.
	for name, p := range map[string]map[string]any{
		"scrolled but not opened": {"method": "explicit", "opened_documents": []string{"terms"}, "scrolled_documents": []string{"privacy"}},
		"scrolled without opened": {"method": "explicit", "scrolled_documents": []string{"terms"}},
		"scrolled outside":        {"method": "explicit", "opened_documents": []string{"terms"}, "scrolled_documents": []string{"other"}},
		"scroll_required string":  {"method": "explicit", "scroll_required": "yes"},
	} {
		if st, g := s.api("POST", "/v1/consents", map[string]any{"customer": "c4", "gate": "signup", "idempotency_key": "bad-" + name,
			"decisions": pending("c4"), "presentation": p}); st != 400 || errCode(g) != "invalid_request" {
			t.Fatalf("%s: %d %v", name, st, g)
		}
	}

	// The chain verifies, the panel and the export carry the fields.
	var rep store.ChainReport
	s.admin.must("POST", "/api/v1/workspaces/shop/verify?mode=live", nil, &rep)
	if !rep.OK {
		t.Fatalf("verify: %+v", rep)
	}
	var ev store.Event
	s.admin.must("GET", "/api/v1/workspaces/shop/events/"+byDoc["terms"]["id"].(string), nil, &ev)
	if ev.DocumentScrolledToEnd == nil || !*ev.DocumentScrolledToEnd || ev.ScrollRequired == nil || !*ev.ScrollRequired {
		t.Fatalf("panel event: %+v", ev)
	}
	st, exp := s.api("GET", "/v1/customers/c1/export", nil)
	if st != 200 || exp["chain"].(map[string]any)["ok"] != true {
		t.Fatalf("export: %d %v", st, exp)
	}
	if b, _ := json.Marshal(exp); !strings.Contains(string(b), `"document_scrolled_to_end":true`) {
		t.Fatalf("export lacks the scroll fields")
	}
}

// TestThemeKeysSnakeCase pins the wire format of "theme": every key is
// snake_case, like every other API field. The SDKs map the keys to their own
// names; a camelCase key here would break every one of them.
func TestThemeKeysSnakeCase(t *testing.T) {
	s := newShop(t, nil)
	terms := s.doc("terms", "Kullanım Koşulları", "contract")
	s.publish(terms, trTerms, nil)
	s.gate("signup", terms)
	all := map[string]any{"accent": "#2563EB", "accent_foreground": "#FFFFFF", "background": "#F5F6F8",
		"surface": "#FFFFFF", "text": "#18203A", "secondary_text": "#596178", "border": "#7A8297", "error": "#B4233C"}
	s.admin.must("PUT", "/api/v1/workspaces/shop/appearance", map[string]any{
		"light": all, "dark": all, "corner_radius": 12, "font_family": "Inter",
	}, nil)

	snake := regexp.MustCompile(`^[a-z]+(_[a-z]+)*$`)
	var walk func(path string, v any, n *int)
	walk = func(path string, v any, n *int) {
		m, ok := v.(map[string]any)
		if !ok {
			return
		}
		for k, x := range m {
			*n++
			if !snake.MatchString(k) {
				t.Errorf("%s: key %q is not snake_case", path, k)
			}
			walk(path+"."+k, x, n)
		}
	}
	origin := map[string]string{"Origin": "https://shop.example.com"}
	ct := s.clientToken("c1")
	for _, c := range []struct{ method, path string }{
		{"POST", "/v1/client/gates/signup/check"},
		{"GET", "/v1/client/documents/terms"},
	} {
		var body any
		if c.method == "POST" {
			body = map[string]any{}
		}
		st, res := apiCall(t, s.e.srv.URL, ct, c.method, c.path, body, origin)
		if st != 200 {
			t.Fatalf("%s %s: %d %v", c.method, c.path, st, res)
		}
		n := 0
		walk(c.path+" theme", res["theme"], &n)
		if want := 2 + 2*len(all) + 2; n != want { // light, dark, their tokens, corner_radius, font_family
			t.Errorf("%s: %d theme keys, want %d: %s", c.path, n, want, themeOf(t, res))
		}
	}
}
