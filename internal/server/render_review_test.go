package server_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/placeholder"
	"github.com/kodbrew/openconsentry/internal/store"
)

// asSuperuser runs sql in a transaction with triggers off
// (session_replication_role = replica), as only a superuser can: the way
// someone with full database access could go past the guards.
func (s *shop) asSuperuser(sql string, args ...any) {
	s.t.Helper()
	ctx := context.Background()
	err := pgx.BeginFunc(ctx, s.e.st.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, sql, args...)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

type exportedEvidence struct {
	Events []struct {
		ID           string `json:"id"`
		RenderedHash string `json:"rendered_hash"`
		ValuesHash   string `json:"values_hash"`
	} `json:"events"`
	Evidence []struct {
		EventID           string          `json:"event_id"`
		VersionID         string          `json:"version_id"`
		Language          string          `json:"language"`
		RenderedHTML      string          `json:"rendered_html"`
		PlaceholderValues json.RawMessage `json:"placeholder_values"`
		RenderKey         string          `json:"render_key"`
		ErasedAt          *time.Time      `json:"erased_at"`
	} `json:"evidence"`
	Chain        store.ChainReport `json:"chain"`
	Verification []string          `json:"verification"`
}

// exportOf fetches a customer's export as it is sent, without a round trip
// through map[string]any, so the text and values keep their bytes.
func (s *shop) exportOf(customer string) exportedEvidence {
	s.t.Helper()
	req, _ := http.NewRequest("GET", s.e.srv.URL+"/v1/customers/"+customer+"/export", nil)
	req.Header.Set("Authorization", "Bearer "+s.key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		s.t.Fatalf("export: %d", resp.StatusCode)
	}
	var exp exportedEvidence
	if err := json.NewDecoder(resp.Body).Decode(&exp); err != nil {
		s.t.Fatal(err)
	}
	return exp
}

// The customer export carries what the customer was shown, byte for byte as
// the render call returned it, and enough to recompute rendered_hash and
// values_hash from the export alone.
func TestRenderExportEvidence(t *testing.T) {
	s := renderShop(t)
	sales := s.mustRender("sales", map[string]any{"values": salesValues, "language": "tr", "customer": "c1"})
	note := s.mustRender("note", map[string]any{"values": map[string]any{"buyer": "Ayşe & <Co>"}, "customer": "c1"})
	_, terms := s.api("GET", "/v1/documents/terms", nil)
	if st, g := s.record("c1", "k", accept("sales", sales), accept("note", note), map[string]any{"document": "terms",
		"version_id": terms["version_id"], "sha256": terms["sha256"], "action": "accept"}); st != 201 {
		t.Fatalf("record: %d %v", st, g)
	}
	exp := s.exportOf("c1")
	if !exp.Chain.OK || exp.Chain.EvidenceChecked != 2 || len(exp.Events) != 3 || len(exp.Evidence) != 2 {
		t.Fatalf("export: chain %+v, %d events, %d evidence", exp.Chain, len(exp.Events), len(exp.Evidence))
	}
	if !strings.Contains(strings.Join(exp.Verification, " "), "render_key") {
		t.Fatal("no verification step for the evidence")
	}
	shown := map[string]string{} // event id -> html the render call returned
	for _, e := range exp.Events {
		if e.RenderedHash == "" {
			continue
		}
		for _, ev := range exp.Evidence {
			if ev.EventID == e.ID {
				shown[e.ID] = ev.RenderedHTML
			}
		}
	}
	got := map[string]bool{}
	for _, ev := range exp.Evidence {
		got[ev.RenderedHTML] = true
	}
	if !got[sales["html"].(string)] || !got[note["html"].(string)] || len(shown) != 2 {
		t.Fatalf("evidence text differs from what the render returned: %v", got)
	}
	// Recompute both hashes from the export alone, with HMAC-SHA256.
	mac := func(key, msg []byte) string {
		m := hmac.New(sha256.New, key)
		m.Write(msg)
		return hex.EncodeToString(m.Sum(nil))
	}
	for _, e := range exp.Events {
		if e.RenderedHash == "" {
			continue
		}
		var found bool
		for _, ev := range exp.Evidence {
			if ev.EventID != e.ID {
				continue
			}
			found = true
			key, err := hex.DecodeString(ev.RenderKey)
			if err != nil || len(key) != 32 || ev.ErasedAt != nil {
				t.Fatalf("render key: %q %v", ev.RenderKey, err)
			}
			text := sha256.Sum256([]byte(ev.RenderedHTML))
			canon, err := placeholder.CanonicalValues(ev.PlaceholderValues)
			if err != nil {
				t.Fatal(err)
			}
			if mac(key, text[:]) != e.RenderedHash || mac(key, canon) != e.ValuesHash {
				t.Fatalf("hashes do not recompute from the export for %s", e.ID)
			}
		}
		if !found {
			t.Fatalf("no evidence for %s", e.ID)
		}
	}
	// The values are written without HTML escaping in the canonical form.
	for _, ev := range exp.Evidence {
		if strings.Contains(ev.RenderedHTML, "Ayşe") {
			if c, _ := placeholder.CanonicalValues(ev.PlaceholderValues); string(c) != `{"buyer":"Ayşe & <Co>"}` {
				t.Fatalf("canonical values: %s", c)
			}
		}
	}
	// An export whose evidence was changed behind the guard fails its check.
	s.asSuperuser(`UPDATE event_evidence SET rendered_html = rendered_html || ' '`)
	if exp := s.exportOf("c1"); exp.Chain.OK || exp.Chain.Problem != "evidence does not match its hashes" {
		t.Fatalf("tampered export: %+v", exp.Chain)
	}
}

// Evidence is erased only together with its customer: an erasure-shaped
// change to a live customer's evidence is refused, and one forced past the
// trigger is reported by verification.
func TestEvidenceErasedOnlyWithCustomer(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	rd := s.mustRender("sales", map[string]any{"values": salesValues, "customer": "c1"})
	if st, g := s.record("c1", "k", accept("sales", rd)); st != 201 {
		t.Fatalf("record: %d %v", st, g)
	}
	erase := `UPDATE event_evidence SET render_key = NULL, rendered_html = NULL, placeholder_values = NULL, erased_at = now()`
	if _, err := s.e.st.Pool.Exec(ctx, erase); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("erasure-shaped change on a live customer's evidence: %v", err)
	}
	if rep := s.verify(); !rep.OK || rep.EvidenceChecked != 1 {
		t.Fatalf("verify: %+v", rep)
	}
	s.asSuperuser(erase)
	if rep := s.verify(); rep.OK || rep.Problem != "evidence is erased but its customer is not" || rep.FirstBad != 1 {
		t.Fatalf("verify after a forced erasure: %+v", rep)
	}
	if exp := s.exportOf("c1"); exp.Chain.OK || exp.Chain.Problem != "evidence is erased but its customer is not" {
		t.Fatalf("export after a forced erasure: %+v", exp.Chain)
	}
}

// A customer's client tokens can hold only so many unused renders; a server
// key's renders for the customer do not count.
func TestRenderClientCap(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	ct := s.clientToken("c1")
	origin := map[string]string{"Origin": "https://shop.example.com"}
	clientRender := func() (int, map[string]any) {
		return apiCall(t, s.e.srv.URL, ct, "POST", "/v1/client/documents/note/render",
			map[string]any{"values": map[string]any{"buyer": "B"}}, origin)
	}
	st, first := clientRender()
	if st != 201 {
		t.Fatalf("client render: %d %v", st, first)
	}
	// 49 more, as if rendered earlier (the rate limit would take minutes).
	if _, err := s.e.st.Pool.Exec(ctx, `INSERT INTO document_renders (render_id, workspace_id, mode, document_id, version_id, language,
		placeholder_values, rendered_html, rendered_sha256, source, created_by_key, customer_id, created_at, expires_at)
		SELECT gen_random_uuid(), workspace_id, mode, document_id, version_id, language, placeholder_values, rendered_html,
		rendered_sha256, source, created_by_key, customer_id, created_at, expires_at
		FROM document_renders, generate_series(1, 49) WHERE render_id = $1`, first["render_id"]); err != nil {
		t.Fatal(err)
	}
	st, g := clientRender()
	if st != http.StatusTooManyRequests || errCode(g) != "rate_limited" {
		t.Fatalf("51st client render: %d %v", st, g)
	}
	// The server still renders for the customer.
	s.mustRender("note", map[string]any{"values": map[string]any{"buyer": "B"}, "customer": "c1"})
	if st, g := clientRender(); st != http.StatusTooManyRequests {
		t.Fatalf("server render freed a client slot: %d %v", st, g)
	}
	// Using one frees a slot.
	if st, g := s.record("c1", "k", accept("note", first)); st != 201 {
		t.Fatalf("record: %d %v", st, g)
	}
	if st, g := clientRender(); st != 201 {
		t.Fatalf("after a use: %d %v", st, g)
	}
	// So does expiry.
	if st, _ := clientRender(); st != http.StatusTooManyRequests {
		t.Fatal("cap not reached again")
	}
	s.asSuperuser(`UPDATE document_renders SET created_at = now() - interval '2 days', expires_at = now() - interval '1 second'
		WHERE render_id = (SELECT render_id FROM document_renders WHERE source = 'client' AND used_by_event_id IS NULL LIMIT 1)`)
	if st, g := clientRender(); st != 201 {
		t.Fatalf("after an expiry: %d %v", st, g)
	}
}

// The guard on document_renders: what a render is and what it returned never
// changes; only its use, the clearing of an expired one, the release of its
// Idempotency-Key and deletion are allowed.
func TestRenderGuard(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	st, rd := s.render("sales", map[string]any{"values": salesValues, "customer": "c1"}, "w1:sales")
	if st != 201 {
		t.Fatalf("render: %d %v", st, rd)
	}
	id := rd["render_id"]
	for _, sql := range []string{
		`UPDATE document_renders SET rendered_html = '<p>x</p>' WHERE render_id = $1`,
		`UPDATE document_renders SET rendered_html = '<p>x</p>', rendered_sha256 = sha256('<p>x</p>') WHERE render_id = $1`,
		`UPDATE document_renders SET rendered_sha256 = sha256('x') WHERE render_id = $1`,
		`UPDATE document_renders SET placeholder_values = '{"period":"month_1"}' WHERE render_id = $1`,
		`UPDATE document_renders SET rendered_html = NULL, placeholder_values = NULL WHERE render_id = $1`, // not expired
		`UPDATE document_renders SET expires_at = expires_at + interval '1 day' WHERE render_id = $1`,
		`UPDATE document_renders SET customer_id = NULL WHERE render_id = $1`,
		`UPDATE document_renders SET language = 'en' WHERE render_id = $1`,
		`UPDATE document_renders SET idem_key = sha256('other') WHERE render_id = $1`,
	} {
		if _, err := s.e.st.Pool.Exec(ctx, sql, id); err == nil {
			t.Fatalf("allowed: %s", sql)
		}
	}
	if _, err := s.e.st.Pool.Exec(ctx, `UPDATE document_renders SET idem_scope = NULL, idem_key = NULL, request_hash = NULL
		WHERE render_id = $1`, id); err != nil {
		t.Fatalf("releasing the key: %v", err)
	}
	s.ageRender(id, time.Now().Add(-time.Minute))
	if _, err := s.e.st.Pool.Exec(ctx, `UPDATE document_renders SET rendered_html = '<p>x</p>' WHERE render_id = $1`, id); err == nil {
		t.Fatal("an expired render's text changed")
	}
	if _, err := s.e.st.Pool.Exec(ctx, `UPDATE document_renders SET rendered_html = NULL, placeholder_values = NULL WHERE render_id = $1`, id); err != nil {
		t.Fatalf("clearing an expired render: %v", err)
	}
	if _, err := s.e.st.Pool.Exec(ctx, `DELETE FROM document_renders WHERE render_id = $1`, id); err != nil {
		t.Fatalf("deleting: %v", err)
	}
	// Use goes through the guard (TestRenderAndRecord checks the result).
	ok := s.mustRender("sales", map[string]any{"values": salesValues, "customer": "c1"})
	if st, g := s.record("c1", "k", accept("sales", ok)); st != 201 {
		t.Fatalf("record: %d %v", st, g)
	}
	if _, err := s.e.st.Pool.Exec(ctx, `UPDATE document_renders SET used_by_event_id = NULL, used_at = NULL WHERE render_id = $1`,
		ok["render_id"]); err == nil {
		t.Fatal("a used render became unused")
	}
}

// The hourly job erases what an older server left of an erased customer: the
// evidence of their decisions and their renders, including one made without a
// customer that their decision used. (The documents keep no evidence after
// an erasure here; see TestRenderPurgeErasedCustomerHolds.)
func TestRenderPurgeErasedCustomer(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	s.setRetention("sales", "none")
	s.setRetention("note", "none")
	sales := s.mustRender("sales", map[string]any{"values": salesValues, "customer": "c1"})
	note := s.mustRender("note", map[string]any{"values": map[string]any{"buyer": "Ayşe"}}) // bound to nobody
	s.mustRender("sales", map[string]any{"values": salesValues, "customer": "c1"})          // unused
	keep := s.mustRender("sales", map[string]any{"values": salesValues, "customer": "c2"})
	if st, g := s.record("c1", "k", accept("sales", sales), accept("note", note)); st != 201 {
		t.Fatalf("record: %d %v", st, g)
	}
	// An erasure as a server without renders did it.
	if _, err := s.e.st.Pool.Exec(ctx, `WITH c AS (UPDATE customers SET external_id = 'erased:' || id::text, display_name = '', email = '',
		salt = NULL, erased_at = now() WHERE external_id = 'c1' AND mode = 'live' RETURNING id)
		UPDATE event_personal SET external_id = NULL, ip = NULL, user_agent = NULL, network_key = NULL, metadata = NULL,
		erased_at = now(), network_erased_at = coalesce(network_erased_at, now()) WHERE customer_id IN (SELECT id FROM c)`); err != nil {
		t.Fatal(err)
	}
	p, err := s.e.st.PurgeRenders(ctx, s.e.st.Pool)
	// Erased: two evidence rows, the two renders made for c1, and the one
	// without a customer that c1's decision used.
	if err != nil || p != (store.RenderPurge{Erased: 5}) {
		t.Fatalf("purge: %+v %v", p, err)
	}
	var live, left int
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE erased_at IS NULL) FROM event_evidence`).Scan(&live); err != nil || live != 0 {
		t.Fatalf("live evidence: %d %v", live, err)
	}
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM document_renders`).Scan(&left); err != nil || left != 1 {
		t.Fatalf("renders left: %d %v", left, err)
	}
	if rep := s.verify(); !rep.OK || rep.Events != 2 || rep.EvidenceChecked != 0 {
		t.Fatalf("verify: %+v", rep)
	}
	if p, err := s.e.st.PurgeRenders(ctx, s.e.st.Pool); err != nil || p != (store.RenderPurge{}) {
		t.Fatalf("second purge: %+v %v", p, err)
	}
	if st, g := s.record("c2", "k", accept("sales", keep)); st != 201 {
		t.Fatalf("other customer's render: %d %v", st, g)
	}
}

// A customer's client tokens can make only so many renders a day, used or
// not: using a render frees a slot under the unused cap but leaves evidence
// that is kept. Server-key renders are not capped.
func TestRenderClientDailyCap(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	ct := s.clientToken("c1")
	clientRender := func() (int, string, map[string]any) {
		b, _ := json.Marshal(map[string]any{"values": map[string]any{"buyer": "B"}})
		req, _ := http.NewRequest("POST", s.e.srv.URL+"/v1/client/documents/note/render", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+ct)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://shop.example.com")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, resp.Header.Get("Retry-After"), out
	}
	st, _, first := clientRender()
	if st != 201 {
		t.Fatalf("client render: %d %v", st, first)
	}
	// 199 more made 23 hours ago, expired and unused: they count for the
	// day but not as unused.
	if _, err := s.e.st.Pool.Exec(ctx, `INSERT INTO document_renders (render_id, workspace_id, mode, document_id, version_id, language,
		placeholder_values, rendered_html, rendered_sha256, source, created_by_key, customer_id, created_at, expires_at)
		SELECT gen_random_uuid(), workspace_id, mode, document_id, version_id, language, placeholder_values, rendered_html,
		rendered_sha256, source, created_by_key, customer_id, now() - interval '23 hours', now() - interval '1 minute'
		FROM document_renders, generate_series(1, 199) WHERE render_id = $1`, first["render_id"]); err != nil {
		t.Fatal(err)
	}
	st, retry, g := clientRender()
	if st != http.StatusTooManyRequests || errCode(g) != "rate_limited" {
		t.Fatalf("201st client render in a day: %d %v", st, g)
	}
	// The oldest counted render stops counting in about an hour.
	if secs, err := strconv.Atoi(retry); err != nil || secs < 3500 || secs > 3700 {
		t.Fatalf("Retry-After: %q", retry)
	}
	// Server renders for the customer are not capped.
	s.mustRender("note", map[string]any{"values": map[string]any{"buyer": "B"}, "customer": "c1"})
	// Once the old ones are a day old, the client renders again.
	s.asSuperuser(`UPDATE document_renders SET created_at = now() - interval '25 hours', expires_at = now() - interval '1 hour'
		WHERE created_at < now() - interval '1 hour'`)
	if st, _, g := clientRender(); st != 201 {
		t.Fatalf("after a day: %d %v", st, g)
	}
}
