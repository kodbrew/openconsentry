package server_test

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kodbrew/openconsentry/internal/store"
)

type createdKey struct {
	Secret string       `json:"secret"`
	Key    store.APIKey `json:"key"`
}

// scopedKey creates a limited key in a workspace.
func scopedKey(c *client, ws, mode string, scopes ...string) createdKey {
	c.e.t.Helper()
	var k createdKey
	c.must("POST", "/api/v1/workspaces/"+ws+"/keys", map[string]any{"name": "limited", "mode": mode, "scopes": scopes}, &k)
	return k
}

// v1Scopes says what each /v1 route asks of a limited key: a scope, "any"
// for every limited key, "closed" for none, "other" for routes that do not
// take an application key at all.
var v1Scopes = map[string]string{
	"GET /v1/health":                       "other",
	"POST /v1/import/events":               "closed",
	"GET /v1/documents":                    "documents:list",
	"GET /v1/documents/{key}":              "closed",
	"GET /v1/documents/{key}/versions/{n}": "closed",
	"POST /v1/documents/{key}/render":      "documents:render",
	"GET /v1/workspace":                    "any",
	"GET /v1/gates":                        "closed",
	"POST /v1/gates/{key}/check":           "closed",
	"POST /v1/consents":                    "consents:write",
	"POST /v1/consents/withdraw":           "closed",
	"GET /v1/customers/{id}":               "closed",
	"PUT /v1/customers/{id}":               "closed",
	"DELETE /v1/customers/{id}":            "customers:erase",
	"GET /v1/customers/{id}/events":        "evidence:read",
	"GET /v1/customers/{id}/export":        "closed",
	"GET /v1/evidence":                     "evidence:read",
	"GET /v1/evidence/{event_id}":          "evidence:read",
	"POST /v1/evidence/extend":             "evidence:extend",
	"POST /v1/client-tokens":               "closed",

	"OPTIONS /v1/client/":                    "other",
	"POST /v1/client/gates/{key}/check":      "other",
	"POST /v1/client/consents":               "other",
	"POST /v1/client/consents/withdraw":      "other",
	"GET /v1/client/status":                  "other",
	"GET /v1/client/documents/{key}":         "other",
	"POST /v1/client/documents/{key}/render": "other",
}

// Every /v1 route is in v1Scopes, so a route added later needs a decision
// about limited keys, and every route answers each limited key accordingly.
func TestScopedKeyRoutes(t *testing.T) {
	files, err := filepath.Glob("../api/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	var inCode []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		registered := strings.Count(string(src), ".Handle(") + strings.Count(string(src), ".HandleFunc(")
		found := regexp.MustCompile(`\.Handle(?:Func)?\("([^"]*)"`).FindAllStringSubmatch(string(src), -1)
		if len(found) != registered {
			t.Fatalf("%s registers a route whose pattern is not a literal", f)
		}
		for _, m := range found {
			if m[1] != "/v1/" { // the 404 for everything else
				inCode = append(inCode, m[1])
			}
		}
	}
	slices.Sort(inCode)
	if want := slices.Sorted(maps.Keys(v1Scopes)); !slices.Equal(inCode, want) {
		t.Fatalf("routes in api.go and in v1Scopes differ:\n%v\n%v", inCode, want)
	}

	s := renderShop(t)
	keys := map[string]string{}
	for _, sc := range store.AllKeyScopes {
		keys[sc] = scopedKey(s.admin, "shop", "live", sc).Secret
	}
	keys["all"] = scopedKey(s.admin, "shop", "live", store.AllKeyScopes...).Secret
	// Writes that would succeed with a full key are refused before the
	// handler, and leave nothing behind.
	valid := map[string]any{"PUT /v1/customers/squat": map[string]any{"display_name": "x"}, "POST /v1/client-tokens": map[string]any{"customer": "squat"}}
	for route, body := range valid {
		method, p, _ := strings.Cut(route, " ")
		if r := tcall(s.e, keys["all"], method, p, body, nil); r.status != 403 {
			t.Errorf("%s: %s", route, r)
		}
	}
	var n int
	if err := s.e.st.Pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM customers) + (SELECT count(*) FROM client_tokens)`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("refused writes left %d rows (%v)", n, err)
	}
	for route, body := range valid {
		method, p, _ := strings.Cut(route, " ")
		if r := tcall(s.e, s.key, method, p, body, nil); r.status >= 300 {
			t.Errorf("full key, %s: %s", route, r)
		}
	}
	// Ids that do not exist, and empty bodies: past the scope check a
	// request ends in a 200, 400 or 404, and nothing is written.
	path := strings.NewReplacer("{key}", "sales", "{n}", "1", "{id}", "nobody", "{event_id}", uuid.NewString())
	for route, want := range v1Scopes {
		method, p, _ := strings.Cut(route, " ")
		p = path.Replace(p)
		var body any
		if method == "POST" || method == "PUT" {
			body = map[string]any{}
		}
		for name, key := range keys {
			r := tcall(s.e, key, method, p, body, nil)
			allowed := want == "any" || (want != "closed" && want != "other" && (name == "all" || name == want))
			switch {
			case want == "other":
				if strings.HasPrefix(p, "/v1/client/") && method != "OPTIONS" && r.status != 401 {
					t.Errorf("%s with %s: %s", route, name, r)
				}
			case allowed:
				if r.status == 401 || r.status == 403 || r.status >= 500 {
					t.Errorf("%s with %s should pass: %s", route, name, r)
				}
			default:
				if r.status != 403 || r.code != "insufficient_scope" {
					t.Errorf("%s with %s should be refused: %s", route, name, r)
					continue
				}
				d, _ := r.json["error"].(map[string]any)["details"].(map[string]any)
				if want != "closed" && d["required"] != want || want == "closed" && d["required"] != nil {
					t.Errorf("%s with %s: details %v", route, name, d)
				}
			}
		}
		// A full application key reaches all of them but import, as before.
		if want != "other" && route != "POST /v1/import/events" {
			if r := tcall(s.e, s.key, method, p, body, nil); r.status == 401 || r.status == 403 || r.status >= 500 {
				t.Errorf("%s with a full key: %s", route, r)
			}
		}
	}
	if r := tcall(s.e, s.key, "POST", "/v1/import/events", map[string]any{}, nil); r.status != 403 || r.code != "forbidden" {
		t.Errorf("a full key importing: %s", r)
	}
	// A limited key is not a management credential either.
	if r := tcall(s.e, keys["all"], "GET", "/api/v1/workspaces/shop/documents", nil, nil); r.status != 401 {
		t.Fatalf("limited key on the management API: %s", r)
	}
}

// Creating limited keys: the list is checked, ordered and stored; keys
// without one are what they were.
func TestCreateScopedKey(t *testing.T) {
	s := newShop(t, nil)
	ctx := context.Background()
	const keysPath = "/api/v1/workspaces/shop/keys"
	k := scopedKey(s.admin, "shop", "test", "consents:write", "documents:list", "consents:write")
	if k.Key.Purpose != "scoped" || !slices.Equal(k.Key.Scopes, []string{"documents:list", "consents:write"}) {
		t.Fatalf("created: %+v", k.Key)
	}
	var full, imp createdKey
	s.admin.must("POST", keysPath, map[string]any{"name": "a", "mode": "live"}, &full)
	s.admin.must("POST", keysPath, map[string]any{"name": "b", "mode": "live", "purpose": "import"}, &imp)
	if full.Key.Purpose != "app" || full.Key.Scopes != nil || imp.Key.Purpose != "import" || imp.Key.Scopes != nil {
		t.Fatalf("other keys: %+v %+v", full.Key, imp.Key)
	}
	count := func() (n int) {
		if err := s.e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM api_keys`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	for _, bad := range []map[string]any{
		{"scopes": []string{}}, {"scopes": nil}, {"scopes": "documents:list"}, {"scopes": []string{"documents:write"}},
		{"scopes": []string{"documents:list", "*"}}, {"scopes": []string{""}}, {"scopes": []any{nil}}, {"purpose": "scoped"},
		{"purpose": "scoped", "scopes": []string{}}, {"purpose": "app", "scopes": []string{"documents:list"}},
		{"purpose": "app", "scopes": []string{}}, {"purpose": "import", "scopes": []string{"documents:list"}}, {"purpose": "root"},
	} {
		body := map[string]any{"name": "x", "mode": "live"}
		maps.Copy(body, bad)
		if st, g := s.admin.do("POST", keysPath, body, nil); st != 400 {
			t.Errorf("%v: %d %v", bad, st, g)
		}
	}
	if n := count(); n != before {
		t.Fatalf("a refused request made a key: %d -> %d", before, n)
	}
	// The database refuses what the server would never write.
	for _, set := range []string{`scopes = NULL`, `purpose = 'app'`, `scopes = '{}'`, `scopes = '{gates:write}'`, `scopes = ARRAY[NULL]::text[]`} {
		if _, err := s.e.st.Pool.Exec(ctx, `UPDATE api_keys SET `+set+` WHERE id = $1`, k.Key.ID); err == nil {
			t.Errorf("stored: %s", set)
		}
	}
	// Tokens may create limited keys; the creation is in the audit log.
	tok, _ := s.e.mgmtToken(s.e.wsID("shop"), store.ScopeKeysWrite)
	if r := tcall(s.e, tok, "POST", keysPath, map[string]any{"name": "pay", "mode": "live", "purpose": "scoped",
		"scopes": []string{"evidence:read"}}, nil); r.status != 201 {
		t.Fatalf("token: %s", r)
	}
	var audited string
	if err := s.e.st.Pool.QueryRow(ctx, `SELECT details->>'scopes' FROM audit_log WHERE action = 'api_key.created'
		AND details->>'name' = 'pay'`).Scan(&audited); err != nil || audited != `["evidence:read"]` {
		t.Fatalf("audit: %q %v", audited, err)
	}
	// Each key learns its mode and scopes from GET /v1/workspace.
	for _, c := range []struct {
		key, want string
	}{{k.Secret, "test [documents:list consents:write]"}, {full.Secret, "live <nil>"}} {
		r := tcall(s.e, c.key, "GET", "/v1/workspace", nil, nil)
		if got := fmt.Sprint(r.json["mode"], " ", r.json["scopes"]); r.status != 200 || got != c.want || r.json["workspace"] != "shop" {
			t.Errorf("workspace: %s, want %s", r, c.want)
		}
	}
	if !strings.Contains(string(tcall(s.e, full.Secret, "GET", "/v1/workspace", nil, nil).raw), `"scopes":null`) {
		t.Error("a full key's scopes are not null")
	}
	// Revoked is 401, as for every key.
	if st, g := s.admin.do("DELETE", keysPath+"/"+k.Key.ID.String(), nil, nil); st != 200 {
		t.Fatalf("revoke: %d %v", st, g)
	}
	if r := tcall(s.e, k.Secret, "GET", "/v1/workspace", nil, nil); r.status != 401 {
		t.Fatalf("revoked: %s", r)
	}
}

// The three keys of a payment system: the checkout renders and records, one
// reads evidence, one erases and extends, and none can do another's work.
func TestScopedKeysPaymentFlow(t *testing.T) {
	s := renderShop(t)
	s.gate("signup", s.docByKey("sales"))
	pay := scopedKey(s.admin, "shop", "live", "documents:list", "documents:render", "consents:write").Secret
	read := scopedKey(s.admin, "shop", "live", "documents:list", "evidence:read").Secret
	erase := scopedKey(s.admin, "shop", "live", "customers:erase", "evidence:extend").Secret
	call := func(key, method, path string, body any, want int) tresp {
		t.Helper()
		r := tcall(s.e, key, method, path, body, nil)
		if r.status != want {
			t.Fatalf("%s %s: %s, want %d", method, path, r, want)
		}
		return r
	}
	rd := call(pay, "POST", "/v1/documents/sales/render", map[string]any{"values": salesValues, "customer": "c1"}, 201).json
	body := map[string]any{"customer": "c1", "idempotency_key": "w1", "decisions": []any{accept("sales", rd)},
		"ip": "203.0.113.7", "user_agent": "Secret/1"}
	// A gate would bring the customer's standing in the receipt.
	withGate := maps.Clone(body)
	withGate["gate"] = "signup"
	if r := call(pay, "POST", "/v1/consents", withGate, 403); r.code != "insufficient_scope" {
		t.Fatalf("gate: %s", r)
	}
	r := call(pay, "POST", "/v1/consents", body, 201)
	if _, has := r.json["gate"]; has {
		t.Fatalf("the receipt has a gate: %s", r)
	}
	id := r.json["events"].([]any)[0].(map[string]any)["id"].(string)
	// Whoever repeats the request without knowing the IP and user agent is not
	// told them; a full key is, as before.
	guess := maps.Clone(body)
	delete(guess, "ip")
	delete(guess, "user_agent")
	r = call(pay, "POST", "/v1/consents", guess, 200)
	ev0 := r.json["events"].([]any)[0].(map[string]any)
	if r.json["replayed"] != true || ev0["id"] != id || strings.Contains(string(r.raw), "203.0.113.7") || strings.Contains(string(r.raw), "Secret/1") ||
		ev0["network_key"] != nil {
		t.Fatalf("replay: %s", r)
	}
	if r := call(s.key, "POST", "/v1/consents", guess, 200); !strings.Contains(string(r.raw), "203.0.113.7") {
		t.Fatalf("replay with a full key: %s", r)
	}
	s.api("PUT", "/v1/customers/c1", map[string]any{"display_name": "Ayşe Yılmaz", "email": "ayse@example.com"})
	// A full key still gets the gate.
	rd2 := s.mustRender("sales", map[string]any{"values": salesValues, "customer": "c9"})
	full := map[string]any{"customer": "c9", "idempotency_key": "w9", "gate": "signup", "decisions": []any{accept("sales", rd2)}}
	if r := call(s.key, "POST", "/v1/consents", full, 201); r.json["gate"] == nil {
		t.Fatalf("full key with a gate: %s", r)
	}

	// The checkout key reads and erases nothing.
	for _, c := range [][2]string{{"GET", "/v1/evidence?customer=c1"}, {"GET", "/v1/evidence/" + id}, {"GET", "/v1/customers/c1"},
		{"GET", "/v1/customers/c1/events"}, {"GET", "/v1/customers/c1/export"}, {"DELETE", "/v1/customers/c1"}} {
		if r := call(pay, c[0], c[1], nil, 403); r.code != "insufficient_scope" || strings.Contains(string(r.raw), "1.490") {
			t.Fatalf("checkout key: %s", r)
		}
	}
	if ev := call(read, "GET", "/v1/evidence/"+id, nil, 200); ev.json["rendered_html"] != salesTR {
		t.Fatalf("evidence: %s", ev)
	}
	evs := string(call(read, "GET", "/v1/customers/c1/events", nil, 200).raw)
	if !strings.Contains(evs, id) || !strings.Contains(evs, "203.0.113.7") || strings.Contains(evs, "Yılmaz") || strings.Contains(evs, "ayse@") {
		t.Fatalf("events for evidence:read: %s", evs)
	}
	if evs := string(call(s.key, "GET", "/v1/customers/c1/events", nil, 200).raw); !strings.Contains(evs, "ayse@example.com") {
		t.Fatalf("events for a full key: %s", evs)
	}
	call(read, "DELETE", "/v1/customers/c1", nil, 403)
	call(erase, "GET", "/v1/evidence/"+id, nil, 403)
	until := time.Now().AddDate(20, 0, 0).UTC().Truncate(time.Second).Format(time.RFC3339)
	call(read, "POST", "/v1/evidence/extend", map[string]any{"event_ids": []string{id}, "retain_until": until}, 403)
	call(erase, "DELETE", "/v1/customers/c1", nil, 200)
	call(erase, "POST", "/v1/evidence/extend", map[string]any{"event_ids": []string{id}, "retain_until": until}, 200)
	if ev := call(read, "GET", "/v1/evidence/"+id, nil, 200); ev.json["rendered_html"] != salesTR || ev.json["retain_until"] != until {
		t.Fatalf("kept evidence: %s", ev)
	}
}

// A limited key sees and erases only its own workspace and mode; anything
// else looks as if it did not exist.
func TestScopedKeyStaysInItsWorkspaceAndMode(t *testing.T) {
	s := renderShop(t)
	id := s.recordOne("sales", "c1", salesValues)
	s.admin.must("POST", "/api/v1/workspaces", map[string]any{"slug": "other", "name": "Other"}, nil)
	until := time.Now().AddDate(20, 0, 0).UTC().Format(time.RFC3339)
	retained := *s.evidenceRow(id).retainUntil
	for name, key := range map[string]string{
		"another workspace": scopedKey(s.admin, "other", "live", store.AllKeyScopes...).Secret,
		"another mode":      scopedKey(s.admin, "shop", "test", store.AllKeyScopes...).Secret,
	} {
		nobody := uuid.NewString()
		same := func(method, known, unknown string, body, unknownBody any, status int) {
			t.Helper()
			a, b := tcall(s.e, key, method, known, body, nil), tcall(s.e, key, method, unknown, unknownBody, nil)
			norm := func(r tresp) string { return strings.NewReplacer(id, "ID", nobody, "ID").Replace(string(r.raw)) }
			if a.status != status || b.status != status || norm(a) != norm(b) {
				t.Errorf("%s: %s %s tells a known id from an unknown one: %s / %s", name, method, known, a, b)
			}
		}
		same("GET", "/v1/evidence?customer=c1", "/v1/evidence?customer=nobody", nil, nil, 200)
		same("GET", "/v1/evidence/"+id, "/v1/evidence/"+nobody, nil, nil, 404)
		same("GET", "/v1/customers/c1/events", "/v1/customers/nobody/events", nil, nil, 404)
		same("DELETE", "/v1/customers/c1", "/v1/customers/nobody", nil, nil, 404)
		same("POST", "/v1/evidence/extend", "/v1/evidence/extend", map[string]any{"event_ids": []string{id}, "retain_until": until},
			map[string]any{"event_ids": []string{nobody}, "retain_until": until}, 404)
		if _, list, _ := s.evidenceOf(key, "customer=c1"); len(list.Evidence) != 0 {
			t.Errorf("%s reads evidence: %+v", name, list)
		}
	}
	if row := s.evidenceRow(id); row.html == nil || row.erasedAt != nil || !row.retainUntil.Equal(retained) {
		t.Fatalf("the evidence changed: %+v", row)
	}
	if st, g := s.api("GET", "/v1/customers/c1", nil); st != 200 {
		t.Fatalf("the customer is gone: %d %v", st, g)
	}
}

// Evidence by event id: as in the list, also after the erasure, when the
// read is audited, and without the tombstone key.
func TestEvidenceByEventID(t *testing.T) {
	s := renderShop(t)
	ctx := context.Background()
	s.setRetention("note", "none")
	id := s.recordOne("sales", "c1", salesValues)
	noteID := s.recordOne("note", "c1", map[string]any{"buyer": "Ayşe"})
	var terms map[string]any
	_, docs := s.api("GET", "/v1/documents/terms", nil)
	terms = docs
	st, g := s.record("c1", "plain", map[string]any{"document": "terms", "version_id": terms["version_id"], "sha256": terms["sha256"], "action": "accept"})
	if st != 201 {
		t.Fatalf("record terms: %d %v", st, g)
	}
	plainID := g["events"].([]any)[0].(map[string]any)["id"].(string)
	get := func(id string) tresp { return tcall(s.e, s.key, "GET", "/v1/evidence/"+id, nil, nil) }
	audited := func() (n int) {
		t.Helper()
		if err := s.e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'evidence.read' AND details->>'through' = 'event'
			AND details->'event_ids' ? $1 AND target = ''`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	r := get(id)
	_, _, list := s.evidenceOf(s.key, "customer=c1")
	if r.status != 200 || r.header.Get("Cache-Control") != "no-store" || r.json["rendered_html"] != salesTR || r.json["customer_erased_at"] != nil {
		t.Fatalf("before the erasure: %s", r)
	}
	entries := list["evidence"].([]any)
	if last := entries[len(entries)-1]; fmt.Sprint(last) != fmt.Sprint(r.json) {
		t.Fatalf("not the list's entry:\n%v\n%v", last, r.json)
	}
	if n := audited(); n != 0 {
		t.Fatalf("a read before the erasure is audited: %d", n)
	}
	// No evidence, unknown, not an id.
	for _, bad := range []string{plainID, uuid.NewString(), "x", "extend"} {
		if r := get(bad); r.status != 404 || r.code != "evidence_not_found" {
			t.Errorf("%s: %s", bad, r)
		}
	}
	if st, g := s.api("DELETE", "/v1/customers/c1", nil); st != 200 {
		t.Fatalf("erase: %d %v", st, g)
	}
	s.e.st.TombstoneKey = nil
	if r := get(id); r.status != 200 || r.json["rendered_html"] != salesTR || r.json["rendered_sha256"] != hexSHA(salesTR) ||
		r.json["customer_erased_at"] == nil || strings.Contains(string(r.raw), "c1\"") {
		t.Fatalf("after the erasure: %s", r)
	}
	if n := audited(); n != 1 {
		t.Fatalf("the read of kept evidence is audited %d times", n)
	}
	if r := get(noteID); r.status != 404 || r.code != "evidence_not_found" {
		t.Fatalf("erased evidence: %s", r)
	}
	// A read that cannot be audited gives nothing away.
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.e.st.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE FUNCTION no_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'audit is down'; END $$`)
	exec(`CREATE TRIGGER no_audit BEFORE INSERT ON audit_log FOR EACH ROW EXECUTE FUNCTION no_audit()`)
	if r := get(id); r.status != 500 || strings.Contains(string(r.raw), "1.490") {
		t.Fatalf("unaudited read: %s", r)
	}
	exec(`DROP TRIGGER no_audit ON audit_log`)

	// A server older than the evidence table erases the customer and leaves
	// the evidence as it is until the hourly job.
	kept := s.recordOne("sales", "c2", salesValues)
	due := s.recordOne("note", "c2", map[string]any{"buyer": "Ayşe"})
	exec(`UPDATE customers SET erased_at = now(), salt = NULL, external_id = 'erased:x' WHERE external_id = 'c2'`)
	id = kept
	if r := get(kept); r.status != 200 || r.json["customer_erased_at"] == nil || audited() != 1 {
		t.Fatalf("erased by an old server: %s, audited %d times", r, audited())
	}
	if r := get(due); r.status != 404 {
		t.Fatalf("erased by an old server, nothing keeps it: %s", r)
	}
	if r := tcall(s.e, "", "GET", "/v1/evidence/"+id, nil, nil); r.status != 401 {
		t.Fatalf("no key: %s", r)
	}
}
