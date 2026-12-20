package server_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/store"
	openconsentry "github.com/kodbrew/openconsentry/sdk/go"
)

// publishPH saves a draft with placeholders and publishes it.
func (s *shop) publishPH(d store.Document, contents []map[string]any, decl map[string]any) store.Version {
	s.t.Helper()
	base := "/api/v1/workspaces/shop/documents/" + d.ID.String()
	var draft store.Version
	s.admin.must("POST", base+"/draft", nil, &draft)
	var saved struct {
		Version store.Version `json:"version"`
	}
	s.admin.must("PUT", base+"/draft", map[string]any{"revision": draft.Revision, "contents": contents, "placeholders": decl}, &saved)
	var v store.Version
	s.admin.must("POST", base+"/draft/publish", map[string]any{"revision": saved.Version.Revision}, &v)
	return v
}

var (
	salesValues = map[string]any{"price": map[string]any{"minor": 149000, "currency": "TRY"}, "period": "month_3"}
	salesTR     = `<p>Fiyat 1.490,00 TL, <b>her 3 ayda bir</b> ödenir.</p>`
	salesEN     = `<p>The price is TRY 1,490.00, paid every 3 months.</p>`
	salesCanon  = `{"period":"month_3","price":{"currency":"TRY","minor":149000}}`
	// noteDecl is a consent text whose values may come from a client token.
	noteDecl = map[string]any{"format_version": 1, "items": []map[string]any{
		{"name": "buyer", "type": "text", "required": true, "personal": true}}}
)

// renderShop is a shop with a contract with placeholders ("sales", values
// from the server only by default), a consent text with a placeholder in
// Turkish only ("note") and a plain text ("terms").
func renderShop(t *testing.T) *shop {
	s := newShop(t, nil)
	s.publishPH(s.doc("sales", "Sales contract", "contract"), contractTexts, contractDecl)
	s.publishPH(s.doc("note", "Note", ""), []map[string]any{
		{"language": "tr", "title": "Not", "body_html": "<p>Alıcı: {{buyer}}</p>"}}, noteDecl)
	s.publish(s.doc("terms", "Terms", ""), trTerms, nil)
	return s
}

func (s *shop) render(doc string, body map[string]any, idem string) (int, map[string]any) {
	s.t.Helper()
	var h map[string]string
	if idem != "" {
		h = map[string]string{"Idempotency-Key": idem}
	}
	return apiCall(s.t, s.e.srv.URL, s.key, "POST", "/v1/documents/"+doc+"/render", body, h)
}

func (s *shop) mustRender(doc string, body map[string]any) map[string]any {
	s.t.Helper()
	st, g := s.render(doc, body, "")
	if st != 201 {
		s.t.Fatalf("render %s: %d %v", doc, st, g)
	}
	return g
}

func (s *shop) record(customer, key string, decisions ...map[string]any) (int, map[string]any) {
	s.t.Helper()
	return s.api("POST", "/v1/consents", map[string]any{"customer": customer, "idempotency_key": key, "decisions": decisions})
}

func accept(doc string, rd map[string]any) map[string]any {
	return map[string]any{"document": doc, "render_id": rd["render_id"], "action": "accept"}
}

func hexSHA(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func (s *shop) verify() store.ChainReport {
	s.t.Helper()
	var rep store.ChainReport
	s.admin.must("POST", "/api/v1/workspaces/shop/verify?mode=live", nil, &rep)
	return rep
}

// The server fills the text in, stores it and returns it; the decision copies
// the stored render into its evidence, byte for byte, and the chain carries
// the render hashes.
func TestRenderAndRecord(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()

	rd := s.mustRender("sales", map[string]any{"values": salesValues, "language": "tr-TR", "customer": "c1"})
	if rd["html"] != salesTR || rd["rendered_sha256"] != hexSHA(salesTR) || rd["language"] != "tr" ||
		rd["version"] != float64(1) || rd["document"] != "sales" {
		t.Fatalf("render: %v", rd)
	}
	id := uuid.MustParse(rd["render_id"].(string))
	if id.Version() != 4 {
		t.Fatalf("render id is not a random UUID: %s", id)
	}
	exp, _ := time.Parse(time.RFC3339Nano, rd["expires_at"].(string))
	if d := time.Until(exp); d < 23*time.Hour || d > 25*time.Hour {
		t.Fatalf("expires_at: %v", exp)
	}
	en := s.mustRender("sales", map[string]any{"values": salesValues, "language": "en", "customer": "c1"})
	if en["html"] != salesEN || en["language"] != "en" {
		t.Fatalf("render in English: %v", en)
	}

	st, rec := s.record("c1", "k1", accept("sales", rd))
	if st != 201 {
		t.Fatalf("record: %d %v", st, rec)
	}
	ev := rec["events"].([]any)[0].(map[string]any)
	if ev["language"] != "tr" || ev["version"] != float64(1) || ev["rendered_hash"] == nil || ev["values_hash"] == nil ||
		!strings.Contains(ev["canonical"].(string), `"rendered_hash":"`+ev["rendered_hash"].(string)+`"`) {
		t.Fatalf("event: %v", ev)
	}
	// sha256 is the template's (the static hash of the version's text).
	_, doc := s.api("GET", "/v1/documents/sales?language=tr", nil)
	if ev["sha256"] != doc["sha256"] {
		t.Fatalf("event sha256 %v, template %v", ev["sha256"], doc["sha256"])
	}

	// The evidence row is the stored render, byte for byte.
	var html, vals, lang string
	var vid uuid.UUID
	var key []byte
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT rendered_html, placeholder_values::text, language, version_id, render_key
		FROM event_evidence WHERE event_id = $1`, ev["id"]).Scan(&html, &vals, &lang, &vid, &key); err != nil {
		t.Fatal(err)
	}
	// Ensar's rule: what the person was shown is the evidence, never a second fill.
	if html != rd["html"] || hexSHA(html) != rd["rendered_sha256"] || !sameJSON(vals, salesCanon) || lang != "tr" || vid.String() != ev["version_id"] || len(key) != 32 {
		t.Fatalf("evidence: %q %s %s %v", html, lang, vid, len(key))
	}
	if r, v := store.RenderHashes(key, mustHex(t, rd["rendered_sha256"].(string)), []byte(salesCanon)); r != ev["rendered_hash"] || v != ev["values_hash"] {
		t.Fatalf("hashes do not match the evidence: %s %s", r, v)
	}
	// The used render keeps no copy of the text or values.
	var used *uuid.UUID
	var left *string
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT used_by_event_id, rendered_html FROM document_renders WHERE render_id = $1`, id).
		Scan(&used, &left); err != nil || used == nil || used.String() != ev["id"] || left != nil {
		t.Fatalf("used render: %v %v %v", used, left, err)
	}

	// A replay returns the same events, not render_used.
	st, again := s.record("c1", "k1", accept("sales", rd))
	if st != 200 || again["replayed"] != true || again["events"].([]any)[0].(map[string]any)["id"] != ev["id"] {
		t.Fatalf("replay: %d %v", st, again)
	}
	// The same key with another request is refused.
	if st, g := s.record("c1", "k1", accept("sales", en)); st != 409 || errCode(g) != "idempotency_mismatch" {
		t.Fatalf("other request, same key: %d %v", st, g)
	}
	// A render is good for one decision.
	if st, g := s.record("c1", "k2", accept("sales", rd)); st != 409 || errCode(g) != "render_used" {
		t.Fatalf("second use: %d %v", st, g)
	}
	// The Idempotency-Key header works for recording too.
	st, g := apiCall(t, s.e.srv.URL, s.key, "POST", "/v1/consents", map[string]any{"customer": "c1",
		"decisions": []map[string]any{accept("sales", en)}}, map[string]string{"Idempotency-Key": "window-1"})
	if st != 201 || g["events"].([]any)[0].(map[string]any)["language"] != "en" {
		t.Fatalf("record with header: %d %v", st, g)
	}
	st, g = apiCall(t, s.e.srv.URL, s.key, "POST", "/v1/consents", map[string]any{"customer": "c1", "idempotency_key": "other",
		"decisions": []map[string]any{accept("sales", en)}}, map[string]string{"Idempotency-Key": "window-1"})
	if st != 400 {
		t.Fatalf("differing keys: %d %v", st, g)
	}

	// Plain and rendered decisions verify together, and the evidence is checked.
	_, terms := s.api("GET", "/v1/documents/terms", nil)
	if st, g := s.record("c2", "k1", map[string]any{"document": "terms", "version_id": terms["version_id"],
		"sha256": terms["sha256"], "action": "accept"}); st != 201 {
		t.Fatalf("plain record: %d %v", st, g)
	}
	if rep := s.verify(); !rep.OK || rep.Events != 3 || rep.EvidenceChecked != 2 {
		t.Fatalf("verify: %+v", rep)
	}
	st, export := s.api("GET", "/v1/customers/c1/export", nil)
	if st != 200 || export["chain"].(map[string]any)["ok"] != true || export["chain"].(map[string]any)["evidence_checked"] != float64(2) {
		t.Fatalf("export: %d %v", st, export["chain"])
	}

	// Evidence rows are never deleted or changed, except by erasure.
	if _, err := s.e.st.Pool.Exec(ctx, `DELETE FROM event_evidence`); err == nil {
		t.Fatal("evidence deleted")
	}
	if _, err := s.e.st.Pool.Exec(ctx, `UPDATE event_evidence SET rendered_html = '<p>x</p>'`); err == nil {
		t.Fatal("evidence changed")
	}
	if _, err := s.e.st.Pool.Exec(ctx, `TRUNCATE event_evidence`); err == nil {
		t.Fatal("evidence truncated")
	}
	// A changed evidence text breaks the verification.
	if _, err := s.e.st.Pool.Exec(ctx, `ALTER TABLE event_evidence DISABLE TRIGGER event_evidence_guard;
		UPDATE event_evidence SET rendered_html = rendered_html || ' ' WHERE event_id = '`+ev["id"].(string)+`';
		ALTER TABLE event_evidence ENABLE TRIGGER event_evidence_guard`); err != nil {
		t.Fatal(err)
	}
	if rep := s.verify(); rep.OK || rep.Problem != "evidence does not match its hashes" || rep.FirstBad != 1 {
		t.Fatalf("tampered evidence: %+v", rep)
	}
}

// ageRender moves a render's times back, as if it had been made earlier. It
// goes past the guard trigger, which refuses such a change, as a superuser.
func (s *shop) ageRender(id any, expiresAt time.Time) {
	s.t.Helper()
	ctx := context.Background()
	err := pgx.BeginFunc(ctx, s.e.st.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE document_renders SET created_at = $2::timestamptz - interval '1 day', expires_at = $2
			WHERE render_id = $1`, id, expiresAt)
		if err == nil && tag.RowsAffected() != 1 {
			err = fmt.Errorf("render %v not found", id)
		}
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The render route: errors, the language fallback, idempotency and the
// client route's limits.
func TestRenderRoutes(t *testing.T) {
	s := renderShop(t)
	origin := map[string]string{"Origin": "https://shop.example.com"}

	for _, c := range []struct {
		doc    string
		body   map[string]any
		status int
		code   string
	}{
		{"sales", map[string]any{"values": map[string]any{"period": "month_3"}}, 400, "placeholder_missing"},
		{"sales", map[string]any{"values": map[string]any{"price": salesValues["price"], "period": "month_3", "x": 1}}, 400, "placeholder_unknown"},
		{"sales", map[string]any{"values": map[string]any{"price": map[string]any{"minor": 1, "currency": "USD"}, "period": "month_3"}}, 400, "placeholder_invalid"},
		{"terms", map[string]any{"values": map[string]any{}}, 400, "placeholder_unknown"},
		{"nope", map[string]any{"values": map[string]any{}}, 404, "not_found"},
		{"sales", map[string]any{"values": salesValues, "version": 2}, 404, "not_found"},
		{"sales", map[string]any{"values": salesValues, "customer": ""}, 201, ""},
		{"sales", map[string]any{"values": salesValues, "extra": true}, 400, "invalid_request"},
	} {
		st, g := s.render(c.doc, c.body, "")
		if st != c.status || errCode(g) != c.code {
			t.Errorf("%s %v: %d %v", c.doc, c.body, st, g)
		}
	}
	// The content language follows the document reads' fallback; the text is
	// filled in that language and the answer says which.
	for _, asked := range []string{"en", "de", ""} {
		rd := s.mustRender("note", map[string]any{"values": map[string]any{"buyer": "Ayşe <Y>"}, "language": asked})
		if rd["language"] != "tr" || rd["html"] != "<p>Alıcı: Ayşe &lt;Y&gt;</p>" {
			t.Fatalf("fallback from %q: %v", asked, rd)
		}
	}
	if rd := s.mustRender("sales", map[string]any{"values": salesValues, "language": "de"}); rd["language"] != "tr" || rd["html"] != salesTR {
		t.Fatalf("fallback to the default: %v", rd)
	}

	// Idempotency: the same key and body give the same render.
	body := map[string]any{"values": salesValues, "language": "tr", "customer": "c1"}
	st, a := s.render("sales", body, "w1:sales")
	if st != 201 {
		t.Fatalf("first: %d %v", st, a)
	}
	st, b := s.render("sales", body, "w1:sales")
	if st != 200 || b["render_id"] != a["render_id"] || b["html"] != a["html"] {
		t.Fatalf("replay: %d %v", st, b)
	}
	other := map[string]any{"values": salesValues, "language": "en", "customer": "c1"}
	if st, g := s.render("sales", other, "w1:sales"); st != 409 || errCode(g) != "idempotency_mismatch" {
		t.Fatalf("other body: %d %v", st, g)
	}
	// Once used, the key renders anew (an integration re-renders after render_used or render_expired).
	if st, g := s.record("c1", "k1", accept("sales", a)); st != 201 {
		t.Fatalf("record: %d %v", st, g)
	}
	st, c := s.render("sales", body, "w1:sales")
	if st != 201 || c["render_id"] == a["render_id"] {
		t.Fatalf("after use: %d %v", st, c)
	}
	// Expired, too.
	s.ageRender(c["render_id"], time.Now().Add(-24*time.Hour))
	if st, d := s.render("sales", body, "w1:sales"); st != 201 || d["render_id"] == c["render_id"] {
		t.Fatalf("after expiry: %d %v", st, d)
	}

	// Client tokens: never for a contract; for other documents, bound to the token's customer.
	ct := s.clientToken("c9")
	crender := func(doc string, body map[string]any) (int, map[string]any) {
		return apiCall(t, s.e.srv.URL, ct, "POST", "/v1/client/documents/"+doc+"/render", body, origin)
	}
	if st, g := crender("sales", map[string]any{"values": salesValues}); st != 403 || errCode(g) != "values_server_only" {
		t.Fatalf("client render of a contract: %d %v", st, g)
	}
	if st, g := crender("note", map[string]any{"values": map[string]any{"buyer": "B"}, "customer": "c1"}); st != 400 {
		t.Fatalf("client render naming a customer: %d %v", st, g)
	}
	st, cr := crender("note", map[string]any{"values": map[string]any{"buyer": "B"}, "language": "tr"})
	if st != 201 || cr["html"] != "<p>Alıcı: B</p>" {
		t.Fatalf("client render: %d %v", st, cr)
	}
	var cust uuid.UUID
	var source string
	if err := s.e.st.Pool.QueryRow(context.Background(), `SELECT r.source, r.customer_id FROM document_renders r
		JOIN customers c ON c.id = r.customer_id WHERE r.render_id = $1 AND c.external_id = 'c9'`, cr["render_id"]).Scan(&source, &cust); err != nil ||
		source != "client" {
		t.Fatalf("client render row: %s %v", source, err)
	}
	// A contract set to take values from clients can be rendered by them,
	// and the setting needs a publisher.
	var sales store.Document
	for _, d := range docList(t, s) {
		if d.Key == "sales" {
			sales = d
		}
	}
	if !sales.ValuesFromServerOnly {
		t.Fatalf("a contract takes values from the server by default: %+v", sales)
	}
	editor := s.member("editor@example.com", "editor")
	if st, g := editor.do("PATCH", "/api/v1/workspaces/shop/documents/"+sales.ID.String(),
		map[string]any{"name": "Sales contract", "values_from_server_only": false}, nil); st != 403 {
		t.Fatalf("editor turns it off: %d %v", st, g)
	}
	// Saving the value in effect needs no publisher.
	if st, g := editor.do("PATCH", "/api/v1/workspaces/shop/documents/"+sales.ID.String(),
		map[string]any{"name": "Sales contract", "values_from_server_only": true}, nil); st != 200 {
		t.Fatalf("editor saves the value in effect: %d %v", st, g)
	}
	var upd store.Document
	s.admin.must("PATCH", "/api/v1/workspaces/shop/documents/"+sales.ID.String(),
		map[string]any{"name": "Sales contract", "values_from_server_only": false}, &upd)
	if upd.ValuesFromServerOnly {
		t.Fatalf("setting not saved: %+v", upd)
	}
	if st, g := crender("sales", map[string]any{"values": salesValues}); st != 201 {
		t.Fatalf("client render once allowed: %d %v", st, g)
	}
}

func docList(t *testing.T, s *shop) []store.Document {
	t.Helper()
	var out struct {
		Documents []store.Document `json:"documents"`
	}
	s.admin.must("GET", "/api/v1/workspaces/shop/documents", nil, &out)
	return out.Documents
}

// Every rule that binds a decision to a render.
func TestRenderBindingRules(t *testing.T) {
	s := renderShop(t)
	origin := map[string]string{"Origin": "https://shop.example.com"}
	val := map[string]any{"values": salesValues, "customer": "c1"}

	// Not found: unknown, malformed, another document's, another mode's, another workspace's.
	rd := s.mustRender("sales", val)
	note := s.mustRender("note", map[string]any{"values": map[string]any{"buyer": "B"}})
	var testKey struct {
		Secret string `json:"secret"`
	}
	s.admin.must("POST", "/api/v1/workspaces/shop/keys", map[string]any{"name": "test", "mode": "test"}, &testKey)
	st, testRender := apiCall(t, s.e.srv.URL, testKey.Secret, "POST", "/v1/documents/sales/render", val, nil)
	if st != 201 {
		t.Fatalf("test-mode render: %d %v", st, testRender)
	}
	s.admin.must("POST", "/api/v1/workspaces", map[string]any{"slug": "other", "name": "Other", "default_language": "tr",
		"languages": []string{"tr", "en"}}, nil)
	var otherKey struct {
		Secret string `json:"secret"`
	}
	s.admin.must("POST", "/api/v1/workspaces/other/keys", map[string]any{"name": "b", "mode": "live"}, &otherKey)
	var od store.Document
	s.admin.must("POST", "/api/v1/workspaces/other/documents", map[string]any{"key": "sales", "name": "S", "category": "contract"}, &od)
	ob := "/api/v1/workspaces/other/documents/" + od.ID.String()
	var draft store.Version
	s.admin.must("POST", ob+"/draft", nil, &draft)
	var saved struct {
		Version store.Version `json:"version"`
	}
	s.admin.must("PUT", ob+"/draft", map[string]any{"revision": draft.Revision, "contents": contractTexts, "placeholders": contractDecl}, &saved)
	s.admin.must("POST", ob+"/draft/publish", map[string]any{"revision": saved.Version.Revision}, nil)
	st, otherRender := apiCall(t, s.e.srv.URL, otherKey.Secret, "POST", "/v1/documents/sales/render", val, nil)
	if st != 201 {
		t.Fatalf("other workspace render: %d %v", st, otherRender)
	}
	for name, id := range map[string]any{"unknown": uuid.NewString(), "malformed": "x", "urn form": "urn:uuid:" + rd["render_id"].(string),
		"other document": note["render_id"], "test mode": testRender["render_id"], "other workspace": otherRender["render_id"]} {
		st, g := s.record("c1", "nf-"+name, map[string]any{"document": "sales", "render_id": id, "action": "accept"})
		if st != 404 || errCode(g) != "render_not_found" {
			t.Errorf("%s: %d %v", name, st, g)
		}
		if strings.Contains(g["error"].(map[string]any)["message"].(string), "workspace") {
			t.Errorf("%s: the message says too much: %v", name, g)
		}
	}

	// A render on a document without placeholders.
	if st, g := s.record("c1", "pu", map[string]any{"document": "terms", "render_id": rd["render_id"], "action": "accept"}); st != 400 ||
		errCode(g) != "placeholder_unknown" {
		t.Fatalf("render on a plain document: %d %v", st, g)
	}
	// A document with placeholders without a render.
	_, doc := s.api("GET", "/v1/documents/sales", nil)
	if st, g := s.record("c1", "rr", map[string]any{"document": "sales", "version_id": doc["version_id"], "sha256": doc["sha256"],
		"action": "accept"}); st != 400 || errCode(g) != "render_required" {
		t.Fatalf("no render: %d %v", st, g)
	}
	// Another customer's render.
	if st, g := s.record("c2", "cm", accept("sales", rd)); st != 409 || errCode(g) != "render_customer_mismatch" {
		t.Fatalf("other customer: %d %v", st, g)
	}
	// version_id and sha256 sent with a render must be the render's.
	for name, d := range map[string]map[string]any{
		"template sha256": {"document": "sales", "render_id": rd["render_id"], "sha256": doc["sha256"], "action": "accept"},
		"other version":   {"document": "sales", "render_id": rd["render_id"], "version_id": uuid.NewString(), "action": "accept"},
	} {
		if st, g := s.record("c1", "vm-"+name, d); st != 409 || errCode(g) != "version_mismatch" {
			t.Errorf("%s: %d %v", name, st, g)
		}
	}
	// Sent and matching, they are accepted.
	if st, g := s.record("c1", "ok", map[string]any{"document": "sales", "render_id": rd["render_id"], "version_id": rd["version_id"],
		"sha256": rd["rendered_sha256"], "action": "accept"}); st != 201 {
		t.Fatalf("matching version and sha256: %d %v", st, g)
	}
	// Expired.
	ex := s.mustRender("sales", val)
	s.ageRender(ex["render_id"], time.Now().Add(-time.Second))
	if st, g := s.record("c1", "ex", accept("sales", ex)); st != 410 || errCode(g) != "render_expired" {
		t.Fatalf("expired: %d %v", st, g)
	}
	// A contract's values come from a server render made for the customer:
	// one without a customer is refused, even on the server route.
	anon := s.mustRender("sales", map[string]any{"values": salesValues})
	if st, g := s.record("c1", "anon", accept("sales", anon)); st != 403 || errCode(g) != "values_server_only" {
		t.Fatalf("contract render without a customer: %d %v", st, g)
	}
	// The record itself may come through the client path, for the render's customer only.
	srv := s.mustRender("sales", val)
	ct2 := s.clientToken("c2")
	st, g := apiCall(t, s.e.srv.URL, ct2, "POST", "/v1/client/consents", map[string]any{"idempotency_key": "x",
		"decisions": []map[string]any{accept("sales", srv)}}, origin)
	if st != 409 || errCode(g) != "render_customer_mismatch" {
		t.Fatalf("client binding another customer's render: %d %v", st, g)
	}
	ct1 := s.clientToken("c1")
	st, g = apiCall(t, s.e.srv.URL, ct1, "POST", "/v1/client/consents", map[string]any{"idempotency_key": "x",
		"decisions": []map[string]any{accept("sales", srv)}}, origin)
	if st != 201 || g["events"].([]any)[0].(map[string]any)["source"] != "client" {
		t.Fatalf("client recording a server render: %d %v", st, g)
	}
	// A client render of a document that later takes values from the server only is refused.
	var cr map[string]any
	st, cr = apiCall(t, s.e.srv.URL, ct1, "POST", "/v1/client/documents/note/render", map[string]any{"values": map[string]any{"buyer": "B"}}, origin)
	if st != 201 {
		t.Fatalf("client render: %d %v", st, cr)
	}
	var noteDoc store.Document
	for _, d := range docList(t, s) {
		if d.Key == "note" {
			noteDoc = d
		}
	}
	s.admin.must("PATCH", "/api/v1/workspaces/shop/documents/"+noteDoc.ID.String(), map[string]any{"name": "Note", "values_from_server_only": true}, nil)
	st, g = apiCall(t, s.e.srv.URL, ct1, "POST", "/v1/client/consents", map[string]any{"idempotency_key": "y",
		"decisions": []map[string]any{accept("note", cr)}}, origin)
	if st != 403 || errCode(g) != "values_server_only" {
		t.Fatalf("client render of a server-only document: %d %v", st, g)
	}
	// A render of a version no longer in effect.
	old := s.mustRender("sales", val)
	var sales store.Document
	for _, d := range docList(t, s) {
		if d.Key == "sales" {
			sales = d
		}
	}
	s.publishPH(sales, contractTexts, contractDecl)
	if st, g := s.record("c1", "old", accept("sales", old)); st != 409 || errCode(g) != "version_mismatch" {
		t.Fatalf("old version: %d %v", st, g)
	}
	// An older version that has taken effect can still be rendered by number.
	if st, g := s.render("sales", map[string]any{"values": salesValues, "version": 1}, ""); st != 201 || g["version"] != float64(1) {
		t.Fatalf("render of version 1: %d %v", st, g)
	}
	if rep := s.verify(); !rep.OK {
		t.Fatalf("verify: %+v", rep)
	}
}

// Concurrent decisions naming the same render: exactly one is recorded.
func TestRenderConcurrentUse(t *testing.T) {
	s := renderShop(t)
	rd := s.mustRender("sales", map[string]any{"values": salesValues, "customer": "c1"})
	const n = 8
	var wg sync.WaitGroup
	codes := make([]int, n)
	errs := make([]string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			st, g := apiCall(t, s.e.srv.URL, s.key, "POST", "/v1/consents", map[string]any{"customer": "c1",
				"idempotency_key": "k" + string(rune('a'+i)), "decisions": []map[string]any{accept("sales", rd)}}, nil)
			codes[i], errs[i] = st, errCode(g)
		}(i)
	}
	wg.Wait()
	won := 0
	for i := range codes {
		switch {
		case codes[i] == 201:
			won++
		case codes[i] == 409 && errs[i] == "render_used":
		default:
			t.Errorf("request %d: %d %s", i, codes[i], errs[i])
		}
	}
	var events int
	if err := s.e.st.Pool.QueryRow(context.Background(), `SELECT count(*) FROM consent_events`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if won != 1 || events != 1 {
		t.Fatalf("%d recorded, %d events", won, events)
	}
	if rep := s.verify(); !rep.OK || rep.EvidenceChecked != 1 {
		t.Fatalf("verify: %+v", rep)
	}
}

// The hourly purge deletes renders 72 hours after they expired, used or not;
// the evidence stays.
func TestRenderPurge(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	fresh := s.mustRender("sales", map[string]any{"values": salesValues, "customer": "c1"})
	old := s.mustRender("sales", map[string]any{"values": salesValues, "customer": "c1"})
	usedOld := s.mustRender("sales", map[string]any{"values": salesValues, "customer": "c1"})
	recent := s.mustRender("sales", map[string]any{"values": salesValues, "customer": "c1"})
	if st, g := s.record("c1", "k", accept("sales", usedOld)); st != 201 {
		t.Fatalf("record: %d %v", st, g)
	}
	s.ageRender(old["render_id"], time.Now().Add(-73*time.Hour))
	s.ageRender(usedOld["render_id"], time.Now().Add(-73*time.Hour))
	s.ageRender(recent["render_id"], time.Now().Add(-71*time.Hour)) // expired, still in the window
	p, err := s.e.st.PurgeRenders(ctx, s.e.st.Pool)
	// Cleared: old and recent (unused, expired); deleted: old and usedOld.
	if err != nil || p != (store.RenderPurge{Cleared: 2, Deleted: 2}) {
		t.Fatalf("purged %+v: %v", p, err)
	}
	left := map[string]bool{}
	rows, _ := s.e.st.Pool.Query(ctx, `SELECT render_id::text FROM document_renders`)
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		left[id] = true
	}
	rows.Close()
	if !left[fresh["render_id"].(string)] || !left[recent["render_id"].(string)] || len(left) != 2 {
		t.Fatalf("left: %v", left)
	}
	// The expired render is only a marker now; the fresh one is untouched.
	var recentText, freshText *string
	var recentIdem *[]byte
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT rendered_html, idem_key FROM document_renders WHERE render_id = $1 AND placeholder_values IS NULL`,
		recent["render_id"]).Scan(&recentText, &recentIdem); err != nil || recentText != nil || recentIdem != nil {
		t.Fatalf("expired render kept its text: %v %v", recentText, err)
	}
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT rendered_html FROM document_renders WHERE render_id = $1 AND placeholder_values IS NOT NULL`,
		fresh["render_id"]).Scan(&freshText); err != nil || freshText == nil || *freshText != fresh["html"] {
		t.Fatalf("fresh render: %v %v", freshText, err)
	}
	if st, g := s.record("c1", "late", accept("sales", recent)); st != 410 || errCode(g) != "render_expired" {
		t.Fatalf("cleared render: %d %v", st, g)
	}
	// A second run finds nothing to do.
	if p, err := s.e.st.PurgeRenders(ctx, s.e.st.Pool); err != nil || p != (store.RenderPurge{}) {
		t.Fatalf("second purge %+v: %v", p, err)
	}
	var evidence int
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM event_evidence WHERE rendered_html IS NOT NULL`).Scan(&evidence); err != nil || evidence != 1 {
		t.Fatalf("evidence after purge: %d %v", evidence, err)
	}
	if rep := s.verify(); !rep.OK || rep.EvidenceChecked != 1 {
		t.Fatalf("verify: %+v", rep)
	}
}

// Erasing a customer deletes their renders at once and clears the text,
// values and key of their evidence when the document keeps none (see
// TestEvidenceHeldOnErasure for a retention); the chain still verifies.
func TestRenderErasure(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	s.setRetention("sales", "none")
	used := s.mustRender("sales", map[string]any{"values": salesValues, "customer": "c1"})
	s.mustRender("sales", map[string]any{"values": salesValues, "customer": "c1"})
	keep := s.mustRender("sales", map[string]any{"values": salesValues, "customer": "c2"})
	if st, g := s.record("c1", "k", accept("sales", used)); st != 201 {
		t.Fatalf("record: %d %v", st, g)
	}
	ct := s.clientToken("c1")
	st, cr := apiCall(t, s.e.srv.URL, ct, "POST", "/v1/client/documents/note/render",
		map[string]any{"values": map[string]any{"buyer": "Ayşe"}}, map[string]string{"Origin": "https://shop.example.com"})
	if st != 201 {
		t.Fatalf("client render: %d %v", st, cr)
	}
	if st, g := s.api("DELETE", "/v1/customers/c1", nil); st != 200 {
		t.Fatalf("erase: %d %v", st, g)
	}
	var renders int
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM document_renders`).Scan(&renders); err != nil || renders != 1 {
		t.Fatalf("renders left: %d %v", renders, err)
	}
	var html, key *string
	var erased *time.Time
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT rendered_html, encode(render_key, 'hex'), erased_at FROM event_evidence`).Scan(&html, &key, &erased); err != nil ||
		html != nil || key != nil || erased == nil {
		t.Fatalf("evidence after erasure: %v %v %v %v", html, key, erased, err)
	}
	if rep := s.verify(); !rep.OK || rep.EvidenceChecked != 0 || rep.Events != 1 {
		t.Fatalf("verify: %+v", rep)
	}
	// Another customer's render is untouched and still usable.
	if st, g := s.record("c2", "k", accept("sales", keep)); st != 201 {
		t.Fatalf("other customer's render: %d %v", st, g)
	}
}

// Renders are rate limited per key, with Retry-After.
func TestRenderRateLimited(t *testing.T) {
	s := renderShop(t)
	ct := s.clientToken("c1")
	origin := map[string]string{"Origin": "https://shop.example.com"}
	limited := 0
	for i := 0; i < 25; i++ {
		req := map[string]any{"values": map[string]any{"buyer": "B"}}
		st, g := apiCall(t, s.e.srv.URL, ct, "POST", "/v1/client/documents/note/render", req, origin)
		if st == http.StatusTooManyRequests {
			if errCode(g) != "rate_limited" {
				t.Fatalf("429: %v", g)
			}
			limited++
		}
	}
	if limited == 0 {
		t.Fatal("a client token's renders are not limited")
	}
}

// The Go SDK renders, shows and records a contract as a payment integration
// would; expired and used renders come back as their codes.
func TestGoSDKRender(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	oc := openconsentry.New(s.e.srv.URL, s.key)
	r, err := oc.Render(ctx, "sales", map[string]any{"price": openconsentry.Money{Minor: 149000, Currency: "TRY"}, "period": "month_3"},
		"tr", &openconsentry.RenderOptions{Customer: "c1", IdempotencyKey: "window-1:sales"})
	if err != nil || r.HTML != salesTR || r.RenderedSHA256 != hexSHA(salesTR) || r.Document != "sales" {
		t.Fatalf("render: %+v %v", r, err)
	}
	again, err := oc.Render(ctx, "sales", map[string]any{"price": openconsentry.Money{Minor: 149000, Currency: "TRY"}, "period": "month_3"},
		"tr", &openconsentry.RenderOptions{Customer: "c1", IdempotencyKey: "window-1:sales"})
	if err != nil || again.RenderID != r.RenderID {
		t.Fatalf("idempotent render: %+v %v", again, err)
	}
	rec, err := oc.Record(ctx, openconsentry.RecordInput{Customer: "c1", IdempotencyKey: "window-1",
		Decisions: []openconsentry.Decision{openconsentry.AcceptingRender(r)}})
	if err != nil || len(rec.Events) != 1 || rec.Events[0].RenderedHash == "" || rec.Events[0].ValuesHash == "" {
		t.Fatalf("record: %+v %v", rec, err)
	}
	_, err = oc.Record(ctx, openconsentry.RecordInput{Customer: "c1", IdempotencyKey: "window-2",
		Decisions: []openconsentry.Decision{openconsentry.AcceptingRender(r)}})
	if !openconsentry.IsCode(err, "render_used") {
		t.Fatalf("second use: %v", err)
	}
	if _, err := oc.Render(ctx, "terms", nil, "tr", nil); !openconsentry.IsCode(err, "placeholder_unknown") {
		t.Fatalf("plain document: %v", err)
	}
}

// sameJSON reports whether two JSON texts hold the same value; jsonb output
// spaces its text differently from the canonical form.
func sameJSON(a, b string) bool {
	var x, y any
	return json.Unmarshal([]byte(a), &x) == nil && json.Unmarshal([]byte(b), &y) == nil && reflect.DeepEqual(x, y)
}
