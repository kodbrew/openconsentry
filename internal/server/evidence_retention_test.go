package server_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kodbrew/openconsentry/internal/store"
)

// docByKey loads a document of the shop by key.
func (s *shop) docByKey(key string) store.Document {
	s.t.Helper()
	for _, d := range docList(s.t, s) {
		if d.Key == key {
			return d
		}
	}
	s.t.Fatalf("no document %s", key)
	return store.Document{}
}

// setRetention sets a document's evidence retention as the admin.
func (s *shop) setRetention(key string, retention any) store.Document {
	s.t.Helper()
	d := s.docByKey(key)
	var out store.Document
	s.admin.must("PATCH", "/api/v1/workspaces/shop/documents/"+d.ID.String(), map[string]any{"name": d.Name, "evidence_retention": retention}, &out)
	return out
}

type evidenceRow struct {
	html, basis      *string
	key, lookup      []byte
	retainUntil      *time.Time
	customerErasedAt *time.Time
	erasedAt         *time.Time
	recordedAt       time.Time
}

func (s *shop) evidenceRow(eventID any) evidenceRow {
	s.t.Helper()
	var r evidenceRow
	if err := s.e.st.Pool.QueryRow(context.Background(), `SELECT rendered_html, hold_basis, render_key, subject_lookup, retain_until,
		customer_erased_at, erased_at, recorded_at FROM event_evidence WHERE event_id = $1`, eventID).
		Scan(&r.html, &r.basis, &r.key, &r.lookup, &r.retainUntil, &r.customerErasedAt, &r.erasedAt, &r.recordedAt); err != nil {
		s.t.Fatal(err)
	}
	return r
}

// recordOne records one acceptance with a fresh render and returns the event id.
func (s *shop) recordOne(doc, customer string, values map[string]any) string {
	s.t.Helper()
	rd := s.mustRender(doc, map[string]any{"values": values, "customer": customer})
	st, g := s.record(customer, uuid.NewString(), accept(doc, rd))
	if st != 201 {
		s.t.Fatalf("record %s for %s: %d %v", doc, customer, st, g)
	}
	return g["events"].([]any)[0].(map[string]any)["id"].(string)
}

type evidenceList struct {
	Evidence []store.CustomerEvidence `json:"evidence"`
	HasMore  bool                     `json:"has_more"`
}

func (s *shop) evidenceOf(key, query string) (int, evidenceList, map[string]any) {
	s.t.Helper()
	r := tcall(s.e, key, "GET", "/v1/evidence?"+query, nil, nil)
	var out evidenceList
	_ = json.Unmarshal(r.raw, &out)
	return r.status, out, r.json
}

// A document's retention: 10 years by default, "none" or {years, basis},
// changed by admins only, and every change audited.
func TestEvidenceRetentionSetting(t *testing.T) {
	s := renderShop(t)
	sales := s.docByKey("sales")
	if sales.EvidenceRetention != (store.EvidenceRetention{Years: 10, Basis: store.DefaultEvidenceRetentionBasis}) {
		t.Fatalf("default retention: %+v", sales.EvidenceRetention)
	}
	var raw map[string]any
	s.admin.must("GET", "/api/v1/workspaces/shop/documents/"+sales.ID.String(), nil, &raw)
	if got := raw["document"].(map[string]any)["evidence_retention"]; fmt.Sprint(got) != "map[basis:Evidence of the decision years:10]" {
		t.Fatalf("retention in JSON: %v", got)
	}
	path := "/api/v1/workspaces/shop/documents/" + sales.ID.String()
	upd := s.setRetention("sales", map[string]any{"years": 3, "basis": "  Sözleşme delili "})
	if upd.EvidenceRetention != (store.EvidenceRetention{Years: 3, Basis: "Sözleşme delili"}) {
		t.Fatalf("set: %+v", upd.EvidenceRetention)
	}
	var none map[string]any
	s.admin.must("PATCH", path, map[string]any{"name": "Sales contract", "evidence_retention": "none"}, &none)
	if none["evidence_retention"] != "none" {
		t.Fatalf("none: %v", none["evidence_retention"])
	}
	var storedBasis *string
	if err := s.e.st.Pool.QueryRow(context.Background(), `SELECT evidence_retention_basis FROM documents WHERE key = 'sales'`).Scan(&storedBasis); err != nil ||
		storedBasis != nil {
		t.Fatalf("no retention stores no basis: %v %v", storedBasis, err)
	}
	if _, err := s.e.st.Pool.Exec(context.Background(), `UPDATE documents SET evidence_retention_years = 5 WHERE key = 'sales'`); err == nil {
		t.Fatal("a retention without a basis was stored")
	}
	for _, bad := range []any{
		map[string]any{"years": 0}, map[string]any{"years": 101}, map[string]any{"years": -1},
		map[string]any{"basis": "x"}, map[string]any{"years": 2, "until": "x"}, "forever", 10,
		map[string]any{"years": 2}, map[string]any{"years": 2, "basis": "  "},
		map[string]any{"years": 2, "basis": strings.Repeat("a", 201)}, map[string]any{"years": 2, "basis": "a\nb"},
	} {
		if st, g := s.admin.do("PATCH", path, map[string]any{"name": "Sales contract", "evidence_retention": bad}, nil); st != 400 {
			t.Fatalf("%v: %d %v", bad, st, g)
		}
	}
	// Publishers and editors cannot change it, but may save the setting in effect.
	s.setRetention("sales", map[string]any{"years": 5, "basis": "Dava zamanaşımı"})
	pub := s.member("pub@example.com", "publisher")
	if st, g := pub.do("PATCH", path, map[string]any{"name": "Sales contract", "evidence_retention": "none"}, nil); st != 403 {
		t.Fatalf("publisher changes it: %d %v", st, g)
	}
	if st, g := pub.do("PATCH", path, map[string]any{"name": "Sales contract",
		"evidence_retention": map[string]any{"years": 5, "basis": "Dava zamanaşımı "}}, nil); st != 200 {
		t.Fatalf("publisher saves the setting in effect: %d %v", st, g)
	}
	if st, g := pub.do("POST", "/api/v1/workspaces/shop/documents", map[string]any{"key": "x", "name": "X", "evidence_retention": "none"}, nil); st != 403 {
		t.Fatalf("publisher creates with a retention: %d %v", st, g)
	}
	if st, g := pub.do("POST", "/api/v1/workspaces/shop/documents", map[string]any{"key": "z", "name": "Z",
		"evidence_retention": map[string]any{"years": 10, "basis": store.DefaultEvidenceRetentionBasis}}, nil); st != 201 {
		t.Fatalf("publisher creates with the default: %d %v", st, g)
	}
	var created store.Document
	s.admin.must("POST", "/api/v1/workspaces/shop/documents", map[string]any{"key": "y", "name": "Y",
		"evidence_retention": map[string]any{"years": 2, "basis": "b"}}, &created)
	if created.EvidenceRetention != (store.EvidenceRetention{Years: 2, Basis: "b"}) {
		t.Fatalf("created: %+v", created.EvidenceRetention)
	}
	// A management token needs settings:write on top of documents:write.
	ws := s.e.wsID("shop")
	tok, _ := s.e.mgmtToken(ws, store.ScopeRead, store.ScopeDocumentsWrite)
	if r := tcall(s.e, tok, "PATCH", path, map[string]any{"name": "Sales contract", "evidence_retention": "none"}, nil); r.status != 403 ||
		r.code != "insufficient_scope" {
		t.Fatalf("token without settings:write: %s", r)
	}
	tok2, _ := s.e.mgmtToken(ws, store.ScopeRead, store.ScopeDocumentsWrite, store.ScopeSettingsWrite)
	if r := tcall(s.e, tok2, "PATCH", path, map[string]any{"name": "Sales contract", "evidence_retention": "none"}, nil); r.status != 200 {
		t.Fatalf("token with settings:write: %s", r)
	}
	var n int
	if err := s.e.st.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log
		WHERE action = 'document.evidence_retention_changed' AND target = 'sales'`).Scan(&n); err != nil || n != 4 {
		t.Fatalf("audit entries: %d %v", n, err)
	}
}

// A decision's hold is computed from the document's setting when it is
// recorded and frozen: a later change reaches only later decisions.
func TestEvidenceRetainUntilFrozen(t *testing.T) {
	s := renderShop(t)
	s.setRetention("sales", map[string]any{"years": 3, "basis": "Sözleşme delili"})
	first := s.evidenceRow(s.recordOne("sales", "c1", salesValues))
	if first.retainUntil == nil || !first.retainUntil.Equal(first.recordedAt.AddDate(3, 0, 0)) || first.basis == nil || *first.basis != "Sözleşme delili" {
		t.Fatalf("first hold: %v %v (recorded %v)", first.retainUntil, first.basis, first.recordedAt)
	}
	s.setRetention("sales", map[string]any{"years": 5, "basis": "Başka"})
	firstID := s.recordOne("sales", "c2", salesValues)
	second := s.evidenceRow(firstID)
	if !second.retainUntil.Equal(second.recordedAt.AddDate(5, 0, 0)) || *second.basis != "Başka" {
		t.Fatalf("second hold: %v %v", second.retainUntil, *second.basis)
	}
	s.setRetention("sales", "none")
	third := s.evidenceRow(s.recordOne("sales", "c3", salesValues))
	if third.retainUntil != nil || third.basis != nil {
		t.Fatalf("no retention: %v %v", third.retainUntil, third.basis)
	}
	var unchanged int
	if err := s.e.st.Pool.QueryRow(context.Background(), `SELECT count(*) FROM event_evidence WHERE retain_until = recorded_at + interval '3 years'
		AND hold_basis = 'Sözleşme delili'`).Scan(&unchanged); err != nil || unchanged != 1 {
		t.Fatalf("the first hold changed: %d %v", unchanged, err)
	}
}

// Erasing a customer keeps the evidence whose hold runs, findable by the
// customer's id through a keyed lookup, clears the rest as before, and the
// chain still verifies the kept evidence.
func TestEvidenceHeldOnErasure(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	s.setRetention("note", "none")
	salesID := s.recordOne("sales", "c1", salesValues)
	noteID := s.recordOne("note", "c1", map[string]any{"buyer": "Ayşe"})
	s.recordOne("sales", "c2", salesValues)

	st, list, g := s.evidenceOf(s.key, "customer=c1")
	if st != 200 || len(list.Evidence) != 2 || list.HasMore {
		t.Fatalf("evidence before erasure: %d %v", st, g)
	}
	if st, g := s.api("DELETE", "/v1/customers/c1", nil); st != 200 {
		t.Fatalf("erase: %d %v", st, g)
	}
	held := s.evidenceRow(salesID)
	lookup, _ := s.e.st.EvidenceLookup(*s.e.wsID("shop"), store.Live, "c1")
	if held.html == nil || *held.html != salesTR || len(held.key) != 32 || held.customerErasedAt == nil || held.erasedAt != nil ||
		!hmac.Equal(held.lookup, lookup) {
		t.Fatalf("held evidence: %+v", held)
	}
	gone := s.evidenceRow(noteID)
	if gone.html != nil || gone.key != nil || gone.erasedAt == nil || gone.lookup != nil {
		t.Fatalf("evidence without retention: %+v", gone)
	}
	// The personal data is gone as before.
	var personal, ext string
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT coalesce(p.external_id, ''), c.external_id FROM event_personal p JOIN customers c ON c.id = p.customer_id
		WHERE p.event_id = $1`, salesID).Scan(&personal, &ext); err != nil || personal != "" || !strings.HasPrefix(ext, "erased:") {
		t.Fatalf("personal data: %q %q %v", personal, ext, err)
	}
	// The erased customer's internal id is not an address: the kept evidence
	// is reached only through the evidence lookup.
	for _, c := range []struct{ method, path string }{{"GET", ""}, {"GET", "/events"}, {"GET", "/export"}, {"DELETE", ""}} {
		if st, g := s.api(c.method, "/v1/customers/"+ext+c.path, nil); st != 404 {
			t.Fatalf("%s %s%s: %d %v", c.method, ext, c.path, st, g)
		}
	}
	if st, g := s.api("PUT", "/v1/customers/"+ext, map[string]any{"display_name": "x"}); st != 400 {
		t.Fatalf("PUT %s: %d %v", ext, st, g)
	}
	var details string
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT details::text FROM audit_log WHERE action = 'customer.erased'`).Scan(&details); err != nil ||
		!strings.Contains(details, `"evidence_held": 1`) {
		t.Fatalf("audit: %s %v", details, err)
	}
	if rep := s.verify(); !rep.OK || rep.EvidenceChecked != 2 {
		t.Fatalf("verify: %+v", rep)
	}

	// The application finds it by the id it knows.
	st, list, g = s.evidenceOf(s.key, "customer=c1")
	if st != 200 || len(list.Evidence) != 1 {
		t.Fatalf("evidence after erasure: %d %v", st, g)
	}
	ev := list.Evidence[0]
	var vals map[string]any
	_ = json.Unmarshal(ev.PlaceholderValues, &vals)
	if ev.EventID.String() != salesID || ev.RenderedHTML != salesTR || ev.RenderedSHA256 != hexSHA(salesTR) || ev.Document != "sales" ||
		ev.Action != "accepted" || ev.Language != "tr" || ev.VersionNumber != 1 || ev.RetainUntil == nil || ev.CustomerErasedAt == nil ||
		vals["period"] != "month_3" {
		t.Fatalf("entry: %+v", ev)
	}
	// The same id signing up again is a new customer; both are found.
	newID := s.recordOne("sales", "c1", salesValues)
	if _, list, _ = s.evidenceOf(s.key, "customer=c1"); len(list.Evidence) != 2 || list.Evidence[0].EventID.String() != newID ||
		list.Evidence[0].CustomerErasedAt != nil || list.Evidence[1].EventID.String() != salesID {
		t.Fatalf("after signing up again: %+v", list)
	}
	// Pages, newest first.
	if _, list, _ = s.evidenceOf(s.key, "customer=c1&limit=1"); len(list.Evidence) != 1 || !list.HasMore {
		t.Fatalf("first page: %+v", list)
	}
	q := fmt.Sprintf("customer=c1&limit=1&before=%d", list.Evidence[0].Seq)
	if _, list, _ = s.evidenceOf(s.key, q); len(list.Evidence) != 1 || list.HasMore || list.Evidence[0].EventID.String() != salesID {
		t.Fatalf("second page: %+v", list)
	}
	// Another mode or workspace finds nothing; bad queries are refused.
	var testKey struct {
		Secret string `json:"secret"`
	}
	s.admin.must("POST", "/api/v1/workspaces/shop/keys", map[string]any{"name": "test", "mode": "test"}, &testKey)
	if st, list, g := s.evidenceOf(testKey.Secret, "customer=c1"); st != 200 || len(list.Evidence) != 0 {
		t.Fatalf("test mode: %d %v", st, g)
	}
	for _, q := range []string{"", "customer=", "customer=erased:x", "customer=c1&limit=0", "customer=c1&limit=101", "customer=c1&before=x"} {
		if st, _, g := s.evidenceOf(s.key, q); st != 400 {
			t.Fatalf("%q: %d %v", q, st, g)
		}
	}
	if r := tcall(s.e, s.clientToken("c2"), "GET", "/v1/evidence?customer=c2", nil, nil); r.status != 401 {
		t.Fatalf("client token: %s", r)
	}
	// The lookups that returned held evidence are audited (three above);
	// the one before the erasure, the page without it and the empty ones
	// are not.
	var reads int
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'evidence.read'
		AND details->>'through' = 'lookup' AND details->'event_ids' ? $1`, salesID).Scan(&reads); err != nil || reads != 3 {
		t.Fatalf("audited lookups: %d %v", reads, err)
	}
	// The panel's export of the erased customer: an admin sees the kept
	// evidence and its hold, and the read is audited; a viewer gets it
	// withheld.
	var custID uuid.UUID
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT customer_id FROM consent_events WHERE id = $1`, salesID).Scan(&custID); err != nil {
		t.Fatal(err)
	}
	type exported struct {
		Evidence []struct {
			EventID           string          `json:"event_id"`
			RenderedHTML      string          `json:"rendered_html"`
			PlaceholderValues json.RawMessage `json:"placeholder_values"`
			RenderKey         string          `json:"render_key"`
			RetainUntil       *time.Time      `json:"retain_until"`
			CustomerErasedAt  *time.Time      `json:"customer_erased_at"`
			Withheld          bool            `json:"withheld"`
		} `json:"evidence"`
		Versions []map[string]any  `json:"versions"`
		Chain    store.ChainReport `json:"chain"`
	}
	path := "/api/v1/workspaces/shop/customers/" + custID.String() + "/export"
	auditedReads := func() (n int) {
		t.Helper()
		if err := s.e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'evidence.read' AND target = $1
			AND details->>'through' = 'export'`, custID.String()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	var exp exported
	s.admin.must("GET", path, nil, &exp)
	if !exp.Chain.OK || len(exp.Evidence) != 2 || len(exp.Versions) != 2 {
		t.Fatalf("export: %+v", exp)
	}
	for _, x := range exp.Evidence {
		if x.EventID == salesID && (x.RenderedHTML != salesTR || x.RetainUntil == nil || x.CustomerErasedAt == nil || x.Withheld || len(x.RenderKey) != 64) {
			t.Fatalf("exported held evidence: %+v", x)
		}
	}
	for _, v := range exp.Versions {
		if _, ok := v["placeholders"]; ok {
			t.Fatalf("the export's versions carry no declaration: %v", v)
		}
	}
	if n := auditedReads(); n != 1 {
		t.Fatalf("admin export audits: %d", n)
	}
	viewer := s.member("viewer@example.com", "viewer")
	var vexp exported
	viewer.must("GET", path, nil, &vexp)
	if !vexp.Chain.OK || len(vexp.Evidence) != 2 {
		t.Fatalf("viewer export: %+v", vexp)
	}
	for _, x := range vexp.Evidence {
		if x.EventID == salesID && (!x.Withheld || x.RenderedHTML != "" || x.RenderKey != "" || string(x.PlaceholderValues) != "null" ||
			x.RetainUntil == nil || x.CustomerErasedAt == nil) {
			t.Fatalf("viewer sees held evidence: %+v", x)
		}
	}
	if n := auditedReads(); n != 1 {
		t.Fatalf("a withheld export was audited as a read: %d", n)
	}
	// A live customer's export by a viewer is complete, and no read is audited.
	var live exported
	var liveID uuid.UUID
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT customer_id FROM consent_events WHERE id = $1`, newID).Scan(&liveID); err != nil {
		t.Fatal(err)
	}
	viewer.must("GET", "/api/v1/workspaces/shop/customers/"+liveID.String()+"/export", nil, &live)
	if len(live.Evidence) != 1 || live.Evidence[0].RenderedHTML != salesTR || live.Evidence[0].Withheld {
		t.Fatalf("live export: %+v", live)
	}
}

// GET /v1/evidence returns what is stored, byte for byte: it never fills
// the text in again.
func TestEvidenceReadsStoredText(t *testing.T) {
	s := renderShop(t)
	id := s.recordOne("sales", "c1", salesValues)
	s.asSuperuser(`UPDATE event_evidence SET rendered_html = '<p>stored &amp; only</p>' WHERE event_id = $1`, id)
	if _, list, _ := s.evidenceOf(s.key, "customer=c1"); len(list.Evidence) != 1 || list.Evidence[0].RenderedHTML != "<p>stored &amp; only</p>" ||
		list.Evidence[0].RenderedSHA256 != hexSHA("<p>stored &amp; only</p>") {
		t.Fatalf("evidence: %+v", list)
	}
}

// Without a tombstone key no lookup can be made: an erasure that would keep
// evidence fails and changes nothing, and the lookup cannot run.
func TestEvidenceHoldNeedsTombstoneKey(t *testing.T) {
	s := renderShop(t)
	id := s.recordOne("sales", "c1", salesValues)
	key := s.e.st.TombstoneKey
	s.e.st.TombstoneKey = nil
	if st, g := s.api("DELETE", "/v1/customers/c1", nil); st != 503 || errCode(g) != "tombstone_key_missing" {
		t.Fatalf("erase: %d %v", st, g)
	}
	if st, _, g := s.evidenceOf(s.key, "customer=c1"); st != 503 {
		t.Fatalf("lookup: %d %v", st, g)
	}
	s.e.st.TombstoneKey = key
	if r := s.evidenceRow(id); r.customerErasedAt != nil || r.html == nil {
		t.Fatalf("evidence changed: %+v", r)
	}
	if st, g := s.api("GET", "/v1/customers/c1", nil); st != 200 {
		t.Fatalf("customer after the failed erasure: %d %v", st, g)
	}
}

// When the hold ends, the hourly job clears the kept evidence and its lookup.
func TestEvidenceHoldEnds(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	ended := s.recordOne("sales", "c1", salesValues)
	running := s.recordOne("sales", "c1", salesValues)
	live := s.recordOne("sales", "c2", salesValues)
	if st, g := s.api("DELETE", "/v1/customers/c1", nil); st != 200 {
		t.Fatalf("erase: %d %v", st, g)
	}
	// The job finds nothing while the holds run.
	if run, err := s.e.st.ApplyEvidenceRetention(ctx, s.e.st.Pool); err != nil || run.Erased != 0 || len(run.Failed) != 0 {
		t.Fatalf("early run: %+v %v", run, err)
	}
	s.asSuperuser(`UPDATE event_evidence SET retain_until = now() - interval '1 second' WHERE event_id IN ($1, $2)`, ended, live)
	if run, err := s.e.st.ApplyEvidenceRetention(ctx, s.e.st.Pool); err != nil || run.Erased != 1 || len(run.Failed) != 0 {
		t.Fatalf("run: %+v %v", run, err)
	}
	if r := s.evidenceRow(ended); r.html != nil || r.key != nil || r.lookup != nil || r.erasedAt == nil || r.customerErasedAt == nil || r.retainUntil == nil {
		t.Fatalf("ended hold: %+v", r)
	}
	if r := s.evidenceRow(running); r.html == nil || r.lookup == nil {
		t.Fatalf("running hold: %+v", r)
	}
	// A live customer's evidence stays after its date: the hold is about erasure.
	if r := s.evidenceRow(live); r.html == nil || r.erasedAt != nil {
		t.Fatalf("live customer's evidence: %+v", r)
	}
	if _, list, _ := s.evidenceOf(s.key, "customer=c1"); len(list.Evidence) != 1 || list.Evidence[0].EventID.String() != running {
		t.Fatalf("lookup after the job: %+v", list)
	}
	if rep := s.verify(); !rep.OK || rep.EvidenceChecked != 2 {
		t.Fatalf("verify: %+v", rep)
	}
	if run, err := s.e.st.ApplyEvidenceRetention(ctx, s.e.st.Pool); err != nil || run.Erased != 0 || len(run.Failed) != 0 {
		t.Fatalf("second run: %+v %v", run, err)
	}
}

// A hold can only be moved later, by events of the key's workspace and mode
// whose evidence is not erased; every extension is audited.
func TestEvidenceExtend(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	s.setRetention("note", "none")
	a := s.recordOne("sales", "c1", salesValues)
	b := s.recordOne("note", "c1", map[string]any{"buyer": "Ayşe"})
	gone := s.recordOne("note", "c2", map[string]any{"buyer": "Ali"})
	if st, g := s.api("DELETE", "/v1/customers/c2", nil); st != 200 {
		t.Fatalf("erase: %d %v", st, g)
	}
	before := s.evidenceRow(a).retainUntil
	until := time.Now().UTC().AddDate(20, 0, 0).Truncate(time.Second)
	extend := func(body map[string]any) (int, map[string]any) { return s.api("POST", "/v1/evidence/extend", body) }
	st, g := extend(map[string]any{"event_ids": []string{a, b}, "retain_until": until})
	if st != 200 {
		t.Fatalf("extend: %d %v", st, g)
	}
	if got := g["evidence"].([]any); len(got) != 2 {
		t.Fatalf("answer: %v", g)
	}
	if r := s.evidenceRow(a); !r.retainUntil.Equal(until) || !r.retainUntil.After(*before) {
		t.Fatalf("a: %v", r.retainUntil)
	}
	if r := s.evidenceRow(b); r.retainUntil == nil || !r.retainUntil.Equal(until) || r.basis == nil || *r.basis != store.ExtendedHoldBasis {
		t.Fatalf("b (had none): %+v", r)
	}
	// An earlier date never shortens a hold.
	st, g = extend(map[string]any{"event_ids": []string{a}, "retain_until": time.Now().AddDate(1, 0, 0)})
	if st != 200 || !s.evidenceRow(a).retainUntil.Equal(until) {
		t.Fatalf("shorter: %d %v", st, g)
	}
	if hold := g["evidence"].([]any)[0].(map[string]any)["retain_until"]; hold != until.Format(time.RFC3339) {
		t.Fatalf("answer after a shorter date: %v", hold)
	}
	ids := make([]string, 101)
	for i := range ids {
		ids[i] = uuid.NewString()
	}
	for name, c := range map[string]struct {
		body   map[string]any
		status int
		code   string
	}{
		"unknown":    {map[string]any{"event_ids": []string{a, uuid.NewString()}, "retain_until": until}, 404, "evidence_not_found"},
		"erased":     {map[string]any{"event_ids": []string{gone}, "retain_until": until}, 409, "evidence_erased"},
		"past":       {map[string]any{"event_ids": []string{a}, "retain_until": time.Now().Add(-time.Hour)}, 400, "invalid_request"},
		"too far":    {map[string]any{"event_ids": []string{a}, "retain_until": time.Now().AddDate(101, 0, 0)}, 400, "invalid_request"},
		"none":       {map[string]any{"event_ids": []string{}, "retain_until": until}, 400, "invalid_request"},
		"too many":   {map[string]any{"event_ids": ids, "retain_until": until}, 400, "invalid_request"},
		"twice":      {map[string]any{"event_ids": []string{a, a}, "retain_until": until}, 400, "invalid_request"},
		"no date":    {map[string]any{"event_ids": []string{a}}, 400, "invalid_request"},
		"not an id":  {map[string]any{"event_ids": []string{"x"}, "retain_until": until}, 400, "invalid_request"},
		"extra item": {map[string]any{"event_ids": []string{a}, "retain_until": until, "basis": "x"}, 400, "invalid_request"},
	} {
		if st, g := extend(c.body); st != c.status || errCode(g) != c.code {
			t.Fatalf("%s: %d %v", name, st, g)
		}
	}
	// Nothing changed by the refused request that named a known event.
	if !s.evidenceRow(a).retainUntil.Equal(until) {
		t.Fatal("a refused extension changed a hold")
	}
	var testKey struct {
		Secret string `json:"secret"`
	}
	s.admin.must("POST", "/api/v1/workspaces/shop/keys", map[string]any{"name": "test", "mode": "test"}, &testKey)
	if r := tcall(s.e, testKey.Secret, "POST", "/v1/evidence/extend", map[string]any{"event_ids": []string{a},
		"retain_until": until.AddDate(1, 0, 0)}, nil); r.status != 404 || r.code != "evidence_not_found" {
		t.Fatalf("other mode: %s", r)
	}
	var n int
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'evidence.extended'`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("audit: %d %v", n, err)
	}
	// An extension after the erasure keeps the evidence past the old date.
	if st, g := s.api("DELETE", "/v1/customers/c1", nil); st != 200 {
		t.Fatalf("erase c1: %d %v", st, g)
	}
	if run, err := s.e.st.ApplyEvidenceRetention(ctx, s.e.st.Pool); err != nil || run.Erased != 0 || len(run.Failed) != 0 {
		t.Fatalf("job: %+v %v", run, err)
	}
	if r := s.evidenceRow(b); r.html == nil || r.customerErasedAt == nil {
		t.Fatalf("extended evidence after erasure: %+v", r)
	}
}

// The trigger allows only the changes of the hold's life: an extension, the
// hold at erasure and the erasure once the hold ended.
func TestEvidenceRetentionGuard(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	id := s.recordOne("sales", "c1", salesValues)
	refused := func(what, sql string) {
		t.Helper()
		if _, err := s.e.st.Pool.Exec(ctx, sql, id); err == nil || !strings.Contains(err.Error(), "not allowed") {
			t.Fatalf("%s: %v", what, err)
		}
	}
	refused("shorten", `UPDATE event_evidence SET retain_until = retain_until - interval '1 day' WHERE event_id = $1`)
	refused("remove the hold", `UPDATE event_evidence SET retain_until = NULL WHERE event_id = $1`)
	refused("change the basis", `UPDATE event_evidence SET hold_basis = 'x' WHERE event_id = $1`)
	refused("extend and change the text", `UPDATE event_evidence SET retain_until = retain_until + interval '1 day', rendered_html = 'x' WHERE event_id = $1`)
	refused("hold a live customer's evidence", `UPDATE event_evidence SET customer_erased_at = now() WHERE event_id = $1`)
	refused("delete", `DELETE FROM event_evidence WHERE event_id = $1`)
	if _, err := s.e.st.Pool.Exec(ctx, `UPDATE event_evidence SET retain_until = retain_until + interval '1 day' WHERE event_id = $1`, id); err != nil {
		t.Fatalf("extend: %v", err)
	}
	if st, g := s.api("DELETE", "/v1/customers/c1", nil); st != 200 {
		t.Fatalf("erase: %d %v", st, g)
	}
	refused("erase while the hold runs", `UPDATE event_evidence SET render_key = NULL, rendered_html = NULL, placeholder_values = NULL,
		subject_lookup = NULL, erased_at = now() WHERE event_id = $1`)
	refused("drop the lookup", `UPDATE event_evidence SET subject_lookup = NULL WHERE event_id = $1`)
	refused("change the lookup", `UPDATE event_evidence SET subject_lookup = sha256('x') WHERE event_id = $1`)
	refused("unhold", `UPDATE event_evidence SET customer_erased_at = NULL, subject_lookup = NULL WHERE event_id = $1`)
	s.asSuperuser(`UPDATE event_evidence SET retain_until = now() - interval '1 second' WHERE event_id = $1`, id)
	refused("erase but keep the lookup", `UPDATE event_evidence SET render_key = NULL, rendered_html = NULL, placeholder_values = NULL,
		erased_at = now() WHERE event_id = $1`)
	if _, err := s.e.st.Pool.Exec(ctx, `UPDATE event_evidence SET render_key = NULL, rendered_html = NULL, placeholder_values = NULL,
		subject_lookup = NULL, erased_at = now() WHERE event_id = $1`, id); err != nil {
		t.Fatalf("erase after the hold: %v", err)
	}
	refused("extend erased evidence", `UPDATE event_evidence SET retain_until = now() + interval '1 year' WHERE event_id = $1`)
}

// The hourly job's catch-up for customers an older server erased keeps
// evidence whose hold runs (without a lookup: the id is gone) and clears
// the rest.
func TestRenderPurgeErasedCustomerHolds(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	s.setRetention("note", "none")
	sales := s.recordOne("sales", "c1", salesValues)
	note := s.recordOne("note", "c1", map[string]any{"buyer": "Ayşe"})
	if _, err := s.e.st.Pool.Exec(ctx, `UPDATE customers SET external_id = 'erased:' || id::text, display_name = '', email = '',
		salt = NULL, erased_at = now() WHERE external_id = 'c1' AND mode = 'live'`); err != nil {
		t.Fatal(err)
	}
	p, err := s.e.st.PurgeRenders(ctx, s.e.st.Pool)
	if err != nil || p.Held != 1 || p.Erased != 3 { // note's evidence and the two used renders
		t.Fatalf("purge: %+v %v", p, err)
	}
	if r := s.evidenceRow(sales); r.html == nil || r.customerErasedAt == nil || r.lookup != nil {
		t.Fatalf("held: %+v", r)
	}
	if r := s.evidenceRow(note); r.html != nil || r.erasedAt == nil {
		t.Fatalf("cleared: %+v", r)
	}
	if p, err := s.e.st.PurgeRenders(ctx, s.e.st.Pool); err != nil || p != (store.RenderPurge{}) {
		t.Fatalf("second purge: %+v %v", p, err)
	}
	if rep := s.verify(); !rep.OK || rep.EvidenceChecked != 1 {
		t.Fatalf("verify: %+v", rep)
	}
}

// The lookup is HMAC-SHA256 of the id under a key derived per workspace and
// mode from the tombstone key, unrelated to the import tombstones.
func TestEvidenceLookupKey(t *testing.T) {
	s := newShop(t, nil)
	ws := *s.e.wsID("shop")
	a, _ := s.e.st.EvidenceLookup(ws, store.Live, "c1")
	b, _ := s.e.st.EvidenceLookup(ws, store.Test, "c1")
	c, _ := s.e.st.EvidenceLookup(uuid.New(), store.Live, "c1")
	tomb, _ := s.e.st.ImportTombstone(ws, store.Live, "", "c1")
	m := hmac.New(sha256.New, s.e.st.TombstoneKey)
	m.Write([]byte("openconsentry.evidence-lookup.v1\x00" + ws.String() + "\x00live"))
	want := hmac.New(sha256.New, m.Sum(nil))
	want.Write([]byte("c1"))
	if hex.EncodeToString(a) != hex.EncodeToString(want.Sum(nil)) || hmac.Equal(a, b) || hmac.Equal(a, c) || hmac.Equal(a, tomb) {
		t.Fatalf("lookups: %x %x %x %x", a, b, c, tomb)
	}
}

// Replacing the tombstone key audits how many evidence lookups it leaves
// unrecognizable.
func TestTombstoneKeyReplaceCountsLookups(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	s.recordOne("sales", "c1", salesValues)
	if st, g := s.api("DELETE", "/v1/customers/c1", nil); st != 200 {
		t.Fatalf("erase: %d %v", st, g)
	}
	other := store.New(s.e.st.Pool)
	sum := sha256.Sum256([]byte("another tombstone key"))
	other.TombstoneKey = []byte(hex.EncodeToString(sum[:]))
	if _, err := other.ReplaceTombstoneKey(ctx, s.e.st.Pool); err != nil {
		t.Fatal(err)
	}
	var details string
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT details::text FROM audit_log WHERE action = 'tombstone_key.replaced'`).Scan(&details); err != nil ||
		!strings.Contains(details, `"evidence_lookups_no_longer_recognized": 1`) {
		t.Fatalf("audit: %s %v", details, err)
	}
}

// The hold of an erased customer's evidence that has ended cannot be
// extended: the evidence only waits for the hourly job.
func TestEvidenceExtendAfterHoldEnded(t *testing.T) {
	s := renderShop(t)
	id := s.recordOne("sales", "c1", salesValues)
	if st, g := s.api("DELETE", "/v1/customers/c1", nil); st != 200 {
		t.Fatalf("erase: %d %v", st, g)
	}
	s.asSuperuser(`UPDATE event_evidence SET retain_until = now() - interval '1 second' WHERE event_id = $1`, id)
	st, g := s.api("POST", "/v1/evidence/extend", map[string]any{"event_ids": []string{id}, "retain_until": time.Now().AddDate(1, 0, 0)})
	if st != 409 || errCode(g) != "evidence_hold_ended" {
		t.Fatalf("extend an ended hold: %d %v", st, g)
	}
}

// A row the hourly job cannot clear is reported, and the others are cleared.
func TestEvidenceRetentionSkipsRefusedRow(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	a := s.recordOne("sales", "c1", salesValues)
	b := s.recordOne("sales", "c1", salesValues)
	live := s.recordOne("sales", "c2", salesValues)
	if st, g := s.api("DELETE", "/v1/customers/c1", nil); st != 200 {
		t.Fatalf("erase: %d %v", st, g)
	}
	// A broken row: held although its customer is not erased, so the trigger
	// refuses to clear it.
	s.asSuperuser(`UPDATE event_evidence SET customer_erased_at = now() WHERE event_id = $1`, live)
	s.asSuperuser(`UPDATE event_evidence SET retain_until = now() - interval '1 second' WHERE event_id IN ($1, $2, $3)`, a, b, live)
	run, err := s.e.st.ApplyEvidenceRetention(ctx, s.e.st.Pool)
	if err != nil || run.Erased != 2 || len(run.Failed) != 1 || run.Failed[0].EventID.String() != live ||
		!strings.Contains(run.Failed[0].Err.Error(), "not allowed") {
		t.Fatalf("run: %+v %v", run, err)
	}
	for _, id := range []string{a, b} {
		if r := s.evidenceRow(id); r.html != nil || r.erasedAt == nil {
			t.Fatalf("%s not cleared: %+v", id, r)
		}
	}
	if r := s.evidenceRow(live); r.html == nil {
		t.Fatalf("refused row changed: %+v", r)
	}
}
