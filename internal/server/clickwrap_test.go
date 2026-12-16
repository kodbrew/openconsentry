package server_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kodbrew/openconsentry/internal/store"
)

func TestClickwrap(t *testing.T) {
	s := newShop(t, nil)
	terms := s.doc("terms", "Kullanım Koşulları", "contract")
	privacy := s.doc("privacy", "Aydınlatma Metni", "notice")
	marketing := s.doc("marketing", "Ticari İleti İzni", "") // consent by default
	for _, d := range []store.Document{terms, privacy, marketing} {
		s.publish(d, map[string][2]string{"tr": {d.Name, "<p>" + d.Name + ".</p>"}}, nil)
	}
	s.gate("checkout", terms, privacy)
	s.gate("signup", terms, marketing)

	pending := func(gate, customer string) map[string]map[string]any {
		t.Helper()
		st, res := s.api("POST", "/v1/gates/"+gate+"/check", map[string]any{"customer": customer})
		if st != 200 {
			t.Fatalf("check: %d %v", st, res)
		}
		out := map[string]map[string]any{}
		for _, p := range res["pending"].([]any) {
			out[p.(map[string]any)["document"].(string)] = p.(map[string]any)
		}
		return out
	}
	decision := func(p map[string]any, action string) map[string]any {
		return map[string]any{"document": p["document"], "version_id": p["version_id"], "sha256": p["sha256"], "action": action}
	}

	// Recorded from the browser with the footer's flags.
	ct := s.clientToken("c1")
	p := pending("checkout", "c1")
	body := map[string]any{"gate": "checkout", "idempotency_key": "buy-1",
		"decisions": []any{decision(p["terms"], "accept"), decision(p["privacy"], "accept")},
		"presentation": map[string]any{"method": "clickwrap", "action_label": "Satın al", "surface": "paywall",
			"links_shown": true, "opened_documents": []string{"terms"}}}
	origin := map[string]string{"Origin": "https://shop.example.com"}
	st, rec := apiCall(t, s.e.srv.URL, ct, "POST", "/v1/client/consents", body, origin)
	if st != 201 || rec["gate"].(map[string]any)["decision"] != "allow" {
		t.Fatalf("clickwrap record: %d %v", st, rec)
	}
	byDoc := map[string]map[string]any{}
	for _, e := range rec["events"].([]any) {
		byDoc[e.(map[string]any)["document"].(string)] = e.(map[string]any)
	}
	for key, opened := range map[string]bool{"terms": true, "privacy": false} {
		e := byDoc[key]
		if e["presentation_method"] != "clickwrap" || e["action_label"] != "Satın al" || e["surface"] != "paywall" ||
			e["links_shown"] != true || e["document_opened"] != opened || e["action"] != "accepted" {
			t.Fatalf("%s event: %v", key, e)
		}
		var c map[string]any
		if err := json.Unmarshal([]byte(e["canonical"].(string)), &c); err != nil {
			t.Fatal(err)
		}
		if c["presentation_method"] != "clickwrap" || c["action_label"] != "Satın al" || c["surface"] != "paywall" ||
			c["links_shown"] != true || c["document_opened"] != opened {
			t.Fatalf("%s canonical: %s", key, e["canonical"])
		}
	}
	if got := byDoc["terms"]["presentation_text"]; got != "Clickwrap: 'Satın al' on paywall. Links shown. Kullanım Koşulları opened." {
		t.Fatalf("presentation_text: %v", got)
	}
	if got := byDoc["privacy"]["presentation_text"]; got != "Clickwrap: 'Satın al' on paywall. Links shown. Aydınlatma Metni not opened." {
		t.Fatalf("presentation_text: %v", got)
	}

	// The same key with another presentation is a different request; the same one replays.
	body2 := map[string]any{}
	for k, v := range body {
		body2[k] = v
	}
	body2["presentation"] = map[string]any{"method": "clickwrap", "action_label": "Öde", "surface": "paywall", "links_shown": true}
	if st, g := apiCall(t, s.e.srv.URL, ct, "POST", "/v1/client/consents", body2, origin); st != 409 || errCode(g) != "idempotency_mismatch" {
		t.Fatalf("changed presentation under the same key: %d %v", st, g)
	}
	if st, g := apiCall(t, s.e.srv.URL, ct, "POST", "/v1/client/consents", body, origin); st != 200 || g["replayed"] != true {
		t.Fatalf("replay: %d %v", st, g)
	}

	// links_shown defaults to false; the decision is still recorded and says so.
	p2 := pending("checkout", "c2")
	st, rec = s.api("POST", "/v1/consents", map[string]any{"customer": "c2", "gate": "checkout", "idempotency_key": "buy-2",
		"decisions":    []any{decision(p2["terms"], "accept"), decision(p2["privacy"], "accept")},
		"presentation": map[string]any{"method": "clickwrap", "action_label": "Buy"}})
	if st != 201 {
		t.Fatalf("clickwrap without links_shown: %d %v", st, rec)
	}
	for _, e := range rec["events"].([]any) {
		ev := e.(map[string]any)
		if ev["links_shown"] != false || ev["document_opened"] != false || ev["source"] != "api" ||
			!strings.Contains(ev["presentation_text"].(string), "Links not shown.") || !strings.Contains(ev["canonical"].(string), `"links_shown":false`) {
			t.Fatalf("defaults: %v", ev)
		}
	}

	// Consent is never clickwrap: 422 with the offending keys.
	p3 := pending("signup", "c3")
	clickwrap := map[string]any{"method": "clickwrap", "action_label": "Sign up", "links_shown": true}
	st, g := s.api("POST", "/v1/consents", map[string]any{"customer": "c3", "gate": "signup", "idempotency_key": "s-1",
		"decisions": []any{decision(p3["terms"], "accept"), decision(p3["marketing"], "accept")}, "presentation": clickwrap})
	if st != 422 || errCode(g) != "consent_requires_explicit" {
		t.Fatalf("clickwrap with a consent document: %d %v", st, g)
	}
	keys := g["error"].(map[string]any)["details"].(map[string]any)["documents"].([]any)
	if len(keys) != 1 || keys[0] != "marketing" {
		t.Fatalf("offending keys: %v", keys)
	}
	// Even once the category is confirmed as consent.
	s.admin.must("PATCH", "/api/w/shop/documents/"+marketing.ID.String(), map[string]any{"key": "marketing", "name": marketing.Name, "category": "consent"}, nil)
	ctc := s.clientToken("c3")
	if st, g := apiCall(t, s.e.srv.URL, ctc, "POST", "/v1/client/consents", map[string]any{"gate": "signup", "idempotency_key": "s-2",
		"decisions": []any{decision(p3["marketing"], "accept")}, "presentation": clickwrap}, origin); st != 422 || errCode(g) != "consent_requires_explicit" {
		t.Fatalf("client clickwrap with consent: %d %v", st, g)
	}
	// The same documents with an explicit presentation are fine.
	st, rec = s.api("POST", "/v1/consents", map[string]any{"customer": "c3", "gate": "signup", "idempotency_key": "s-3",
		"decisions":    []any{decision(p3["terms"], "accept"), decision(p3["marketing"], "decline")},
		"presentation": map[string]any{"method": "explicit", "surface": "signup", "links_shown": true, "opened_documents": []string{"marketing"}}})
	if st != 201 {
		t.Fatalf("explicit presentation: %d %v", st, rec)
	}
	if e := rec["events"].([]any)[1].(map[string]any); e["presentation_method"] != "explicit" || e["document_opened"] != true || e["action_label"] != nil {
		t.Fatalf("explicit event: %v", e)
	}

	// Other rules of the presentation.
	p4 := pending("checkout", "c4")
	both := []any{decision(p4["terms"], "accept"), decision(p4["privacy"], "accept")}
	for name, c := range map[string]struct {
		decisions    []any
		presentation map[string]any
	}{
		"decline under clickwrap": {[]any{decision(p4["terms"], "accept"), decision(p4["privacy"], "decline")},
			map[string]any{"method": "clickwrap", "action_label": "Buy"}},
		"opened document outside the request": {both, map[string]any{"method": "clickwrap", "action_label": "Buy", "opened_documents": []string{"marketing"}}},
		"unknown method":                      {both, map[string]any{"method": "browsewrap", "action_label": "Buy"}},
		"clickwrap without a label":           {both, map[string]any{"method": "clickwrap"}},
		"label too long":                      {both, map[string]any{"method": "clickwrap", "action_label": strings.Repeat("ş", 81)}},
		"label with a line break":             {both, map[string]any{"method": "clickwrap", "action_label": "Buy\nnow"}},
		"surface with capitals":               {both, map[string]any{"method": "clickwrap", "action_label": "Buy", "surface": "Pay Wall"}},
		"surface too long":                    {both, map[string]any{"method": "clickwrap", "action_label": "Buy", "surface": strings.Repeat("a", 41)}},
		"unknown field":                       {both, map[string]any{"method": "clickwrap", "action_label": "Buy", "shown": true}},
	} {
		st, g := s.api("POST", "/v1/consents", map[string]any{"customer": "c4", "gate": "checkout", "idempotency_key": "bad-" + name,
			"decisions": c.decisions, "presentation": c.presentation})
		if st != 400 || errCode(g) != "invalid_request" {
			t.Fatalf("%s: %d %v", name, st, g)
		}
	}
	// An 80-character label is fine.
	if st, g := s.api("POST", "/v1/consents", map[string]any{"customer": "c4", "gate": "checkout", "idempotency_key": "ok-80",
		"decisions": both, "presentation": map[string]any{"method": "clickwrap", "action_label": strings.Repeat("ş", 80)}}); st != 201 {
		t.Fatalf("80 characters: %d %v", st, g)
	}

	// Without a presentation nothing new is stored.
	p5 := pending("checkout", "c5")
	st, rec = s.api("POST", "/v1/consents", map[string]any{"customer": "c5", "gate": "checkout", "idempotency_key": "plain",
		"decisions": []any{decision(p5["terms"], "accept"), decision(p5["privacy"], "accept")}})
	if st != 201 {
		t.Fatalf("plain record: %d %v", st, rec)
	}
	for _, e := range rec["events"].([]any) {
		ev := e.(map[string]any)
		for _, k := range []string{"presentation_method", "action_label", "surface", "links_shown", "document_opened", "presentation_text"} {
			if _, ok := ev[k]; ok {
				t.Fatalf("plain event has %s: %v", k, ev)
			}
		}
		if strings.Contains(ev["canonical"].(string), "presentation") || strings.Contains(ev["canonical"].(string), "links_shown") {
			t.Fatalf("plain canonical: %s", ev["canonical"])
		}
	}

	// The chain still verifies, the panel shows the fields and the export carries them.
	var rep store.ChainReport
	s.admin.must("POST", "/api/w/shop/verify?mode=live", nil, &rep)
	if !rep.OK || rep.Events != 10 {
		t.Fatalf("verify: %+v", rep)
	}
	var ev store.Event
	s.admin.must("GET", "/api/w/shop/events/"+byDoc["terms"]["id"].(string), nil, &ev)
	if ev.PresentationMethod != "clickwrap" || ev.LinksShown == nil || !*ev.LinksShown || ev.DocumentOpened == nil || !*ev.DocumentOpened {
		t.Fatalf("panel event: %+v", ev)
	}
	st, exp := s.api("GET", "/v1/customers/c1/export", nil)
	if st != 200 || exp["chain"].(map[string]any)["ok"] != true {
		t.Fatalf("export: %d %v", st, exp)
	}
	found := 0
	for _, e := range exp["events"].([]any) {
		ev := e.(map[string]any)
		if ev["presentation_method"] == "clickwrap" && ev["action_label"] == "Satın al" && ev["links_shown"] == true &&
			strings.HasPrefix(ev["presentation_text"].(string), "Clickwrap: 'Satın al' on paywall. Links shown.") {
			found++
		}
	}
	raw, _ := json.Marshal(exp["verification"])
	if found != 2 || !strings.Contains(string(raw), "document_opened") {
		t.Fatalf("export events with the presentation: %d; verification: %s", found, raw)
	}
	var panelExp map[string]any
	var c1 struct {
		Customers []store.CustomerRow `json:"customers"`
	}
	s.admin.must("GET", "/api/w/shop/customers?q=c1", nil, &c1)
	s.admin.must("GET", "/api/w/shop/customers/"+c1.Customers[0].ID.String()+"/export", nil, &panelExp)
	if b, _ := json.Marshal(panelExp["events"]); !strings.Contains(string(b), `"presentation_text":"Clickwrap: 'Satın al' on paywall. Links shown. Kullanım Koşulları opened."`) {
		t.Fatalf("panel export: %s", b)
	}
}
