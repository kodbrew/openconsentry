package server_test

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kodbrew/openconsentry/internal/store"
)

// rotated is the answer to a rotation.
type rotated struct {
	Token           store.MgmtToken `json:"token"`
	Secret          string          `json:"secret"`
	RotatedFrom     store.MgmtToken `json:"rotated_from"`
	WorkspacesMoved int             `json:"workspaces_moved"`
}

// rotate rotates a token as c and fails the test unless it worked.
func rotate(t *testing.T, c *client, path string, body map[string]any) rotated {
	t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	var out rotated
	if st, g := c.do("POST", path, body, nil); st != 201 {
		t.Fatalf("rotate %s: %d %v", path, st, g)
	} else {
		raw, _ := json.Marshal(g)
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func instRotate(id uuid.UUID) string { return "/api/v1/tokens/" + id.String() + "/rotate" }

// owners maps workspace slugs to the token that owns them.
func owners(t *testing.T, e *env) map[string]string {
	t.Helper()
	rows, err := e.st.Pool.Query(context.Background(), `SELECT slug, coalesce(created_by_token::text, '') FROM workspaces`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var slug, by string
		if err := rows.Scan(&slug, &by); err != nil {
			t.Fatal(err)
		}
		out[slug] = by
	}
	return out
}

// slugsOf lists the workspaces a token sees.
func slugsOf(t *testing.T, e *env, tok string) []string {
	t.Helper()
	r := tcall(e, tok, "GET", "/api/v1/workspaces", nil, nil)
	ws, ok := r.json["workspaces"].([]any)
	if !ok {
		t.Fatalf("list: %s", r)
	}
	out := []string{}
	for _, w := range ws {
		out = append(out, w.(map[string]any)["slug"].(string))
	}
	slices.Sort(out)
	return out
}

func near(a time.Time, b time.Time) bool { d := a.Sub(b); return d < time.Minute && d > -time.Minute }

// TestMgmtRotateMovesOwnership: rotating an instance token moves its
// workspaces to the new token in one step and audits it; the old token keeps
// reading and writing them during the overlap, a workspace it creates then
// belongs to the new token, and once the old token is revoked or expired it
// reaches nothing.
func TestMgmtRotateMovesOwnership(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	ctx := context.Background()
	if r := tcall(m.env, m.inst, "POST", "/api/v1/workspaces", map[string]any{"slug": "tokshop2", "name": "Second"}, nil); r.status != 201 {
		t.Fatal(r)
	}
	res := rotate(t, m.root, instRotate(m.instTok.ID), nil)
	newTok := res.Token
	if !regexp.MustCompile(`^oc_mgmt_[A-Za-z0-9_-]{43}$`).MatchString(res.Secret) || newTok.Prefix != res.Secret[:14] {
		t.Fatalf("secret: %+v", newTok)
	}
	if newTok.Name != m.instTok.Name+" (rotated)" || !slices.Equal(newTok.Scopes, m.instTok.Scopes) || newTok.WorkspaceID != nil ||
		newTok.ExpiresAt != nil || newTok.RotatedTo != nil || newTok.ID == m.instTok.ID {
		t.Errorf("new token: %+v", newTok)
	}
	old := res.RotatedFrom
	if old.RotatedTo == nil || *old.RotatedTo != newTok.ID || old.RotatedAt == nil || old.RotatedToName == nil ||
		*old.RotatedToName != newTok.Name || old.ExpiresAt == nil || !near(*old.ExpiresAt, time.Now().Add(7*24*time.Hour)) {
		t.Errorf("old token: %+v", old)
	}
	if res.WorkspacesMoved != 2 {
		t.Errorf("moved %d", res.WorkspacesMoved)
	}
	own := owners(t, m.env)
	if own["tokshop"] != newTok.ID.String() || own["tokshop2"] != newTok.ID.String() || own["shop"] != "" {
		t.Errorf("owners after rotation: %v", own)
	}
	// The audit entry, by the superadmin in the panel.
	var details map[string]any
	var target, via string
	var userID, tokenID *uuid.UUID
	if err := m.st.Pool.QueryRow(ctx, `SELECT target, details, via, user_id, token_id FROM audit_log WHERE action = 'mgmt_token.rotated'`).
		Scan(&target, &details, &via, &userID, &tokenID); err != nil {
		t.Fatal(err)
	}
	if target != m.instTok.Prefix || via != "panel" || userID == nil || tokenID != nil || details["token_id"] != m.instTok.ID.String() ||
		details["new_token_id"] != newTok.ID.String() || details["new_prefix"] != newTok.Prefix ||
		details["workspaces_moved"] != float64(2) || details["overlap_seconds"] != float64(7*24*3600) {
		t.Errorf("audit: %s %s %v %v %v", target, via, userID, tokenID, details)
	}
	// The new secret works and reaches both.
	for _, tok := range []string{res.Secret, m.inst} {
		if got := slugsOf(t, m.env, tok); !slices.Equal(got, []string{"tokshop", "tokshop2"}) {
			t.Errorf("lists %v", got)
		}
		if r := tcall(m.env, tok, "GET", "/api/v1/workspaces/tokshop/settings", nil, nil); r.status != 200 {
			t.Errorf("read: %s", r)
		}
	}
	// The old token still writes during the overlap.
	if r := tcall(m.env, m.inst, "POST", "/api/v1/workspaces/tokshop/documents", map[string]any{"key": "terms", "name": "Terms"}, nil); r.status != 201 {
		t.Errorf("old token writes: %s", r)
	}
	if r := tcall(m.env, m.inst, "PATCH", "/api/v1/workspaces/tokshop2", map[string]any{"ai_translation": true}, nil); r.status != 200 {
		t.Errorf("old token changes a workspace: %s", r)
	}
	// A workspace the old token creates now belongs to the new one.
	if r := tcall(m.env, m.inst, "POST", "/api/v1/workspaces", map[string]any{"slug": "during", "name": "During"}, nil); r.status != 201 {
		t.Fatal(r)
	}
	if own := owners(t, m.env); own["during"] != newTok.ID.String() {
		t.Errorf("workspace made during the overlap is owned by %s", own["during"])
	}
	// Neither reaches a workspace made in the panel.
	for _, tok := range []string{res.Secret, m.inst} {
		if r := tcall(m.env, tok, "GET", "/api/v1/workspaces/shop/settings", nil, nil); r.status != 404 {
			t.Errorf("panel workspace: %s", r)
		}
	}
	// Revoked: 401, and the workspaces stay with the new token.
	m.root.must("DELETE", "/api/v1/tokens/"+m.instTok.ID.String(), nil, nil)
	for _, p := range []string{"/api/v1/workspaces/tokshop/settings", "/api/v1/workspaces/during/settings", "/api/v1/workspaces"} {
		if r := tcall(m.env, m.inst, "GET", p, nil, nil); r.status != 401 || r.code != "token_invalid" {
			t.Errorf("revoked old token on %s: %s", p, r)
		}
	}
	if got := slugsOf(t, m.env, res.Secret); !slices.Equal(got, []string{"during", "tokshop", "tokshop2"}) {
		t.Errorf("new token after the old one was revoked lists %v", got)
	}
}

// TestMgmtRotateOverlap: the default overlap is 7 days, the caller may set
// another (0 ends the old token at once), an earlier expiry is kept, and an
// old token whose overlap has passed gets 401.
func TestMgmtRotateOverlap(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	ctx := context.Background()
	_, a := m.mgmtToken(nil, store.ScopeRead)
	res := rotate(t, m.root, instRotate(a.ID), map[string]any{"overlap": "72h", "name": "reader v2"})
	if res.Token.Name != "reader v2" || res.RotatedFrom.ExpiresAt == nil || !near(*res.RotatedFrom.ExpiresAt, time.Now().Add(72*time.Hour)) {
		t.Errorf("72h: %+v", res.RotatedFrom)
	}
	_, b := m.mgmtToken(nil, store.ScopeRead)
	res = rotate(t, m.root, instRotate(b.ID), map[string]any{"overlap": "30d"})
	if !near(*res.RotatedFrom.ExpiresAt, time.Now().Add(30*24*time.Hour)) {
		t.Errorf("30d: %v", res.RotatedFrom.ExpiresAt)
	}
	// An earlier expiry stays.
	_, c := m.mgmtToken(nil, store.ScopeRead)
	soon := time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond)
	if _, err := m.st.Pool.Exec(ctx, `UPDATE mgmt_tokens SET expires_at = $2 WHERE id = $1`, c.ID, soon); err != nil {
		t.Fatal(err)
	}
	res = rotate(t, m.root, instRotate(c.ID), nil)
	if !res.RotatedFrom.ExpiresAt.Equal(soon) {
		t.Errorf("earlier expiry: %v, want %v", res.RotatedFrom.ExpiresAt, soon)
	}
	// The new token may get its own expiry; it has none by default.
	exp := time.Now().Add(90 * 24 * time.Hour).UTC().Truncate(time.Second)
	_, d := m.mgmtToken(nil, store.ScopeRead)
	res = rotate(t, m.root, instRotate(d.ID), map[string]any{"expires_at": exp.Format(time.RFC3339)})
	if res.Token.ExpiresAt == nil || !res.Token.ExpiresAt.Equal(exp) {
		t.Errorf("new token expiry: %v", res.Token.ExpiresAt)
	}
	// Overlap 0: the old token stops at once, the new one takes over.
	res = rotate(t, m.root, instRotate(m.instTok.ID), map[string]any{"overlap": "0"})
	if r := tcall(m.env, m.inst, "GET", "/api/v1/workspaces/tokshop/settings", nil, nil); r.status != 401 || r.code != "token_expired" {
		t.Errorf("old token after overlap 0: %s", r)
	}
	if r := tcall(m.env, res.Secret, "GET", "/api/v1/workspaces/tokshop/settings", nil, nil); r.status != 200 {
		t.Errorf("new token: %s", r)
	}
	// An overlap that has passed: 401, and the workspace is not reachable.
	next := rotate(t, m.root, instRotate(res.Token.ID), nil)
	if r := tcall(m.env, res.Secret, "POST", "/api/v1/workspaces/tokshop/documents", map[string]any{"key": "a", "name": "A"}, nil); r.status != 201 {
		t.Fatalf("during the overlap: %s", r)
	}
	if _, err := m.st.Pool.Exec(ctx, `UPDATE mgmt_tokens SET expires_at = now() - interval '1 second' WHERE id = $1`, res.Token.ID); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ method, path string }{{"GET", "/api/v1/workspaces/tokshop/settings"}, {"POST", "/api/v1/workspaces/tokshop/documents"}, {"GET", "/api/v1/workspaces"}} {
		if r := tcall(m.env, res.Secret, c.method, c.path, map[string]any{"key": "b", "name": "B"}, nil); r.status != 401 || r.code != "token_expired" {
			t.Errorf("expired old token %s %s: %s", c.method, c.path, r)
		}
	}
	if got := slugsOf(t, m.env, next.Secret); !slices.Equal(got, []string{"tokshop"}) {
		t.Errorf("successor lists %v", got)
	}
	// Bad overlaps.
	_, e := m.mgmtToken(nil, store.ScopeRead)
	for _, ov := range []string{"91d", "2161h", "-1h", "soon", "7 days"} {
		if st, g := m.root.do("POST", instRotate(e.ID), map[string]any{"overlap": ov}, nil); st != 400 || g["error"].(map[string]any)["code"] != "invalid_request" {
			t.Errorf("overlap %q: %d %v", ov, st, g)
		}
	}
	if st, g := m.root.do("POST", instRotate(e.ID), map[string]any{"overlap": "90d"}, nil); st != 201 {
		t.Errorf("overlap 90d: %d %v", st, g)
	}
}

// TestMgmtRotateRules: who may rotate what, once; tokens may not rotate at
// all; and the secret is not replayed.
func TestMgmtRotateRules(t *testing.T) {
	s := newShop(t, nil)
	e := s.e
	m := withTokenShop(t, e, s.admin)
	admin := s.member("wa@example.com", "admin")
	editor := s.member("ed@example.com", "editor")
	wsSecret, wsTok := e.mgmtToken(e.wsID("shop"), store.ScopeRead, store.ScopeDocumentsWrite)
	W := "/api/v1/workspaces/shop/tokens/"

	// A bearer token cannot rotate, not even itself, on either route.
	for _, c := range []struct{ tok, path string }{
		{m.inst, instRotate(m.instTok.ID)},
		{wsSecret, W + wsTok.ID.String() + "/rotate"},
		{wsSecret, instRotate(wsTok.ID)},
	} {
		if r := tcall(e, c.tok, "POST", c.path, map[string]any{}, nil); r.status != 403 || r.code != "cookie_only" {
			t.Errorf("bearer rotate %s: %s", c.path, r)
		}
	}
	// A workspace admin cannot rotate an instance token, by either path.
	if st, g := admin.do("POST", instRotate(m.instTok.ID), map[string]any{}, nil); st != 403 {
		t.Errorf("workspace admin, instance route: %d %v", st, g)
	}
	if st, g := admin.do("POST", W+m.instTok.ID.String()+"/rotate", map[string]any{}, nil); st != 404 {
		t.Errorf("workspace admin, instance token on the workspace route: %d %v", st, g)
	}
	// A token of another workspace is not found; nor a workspace token on the
	// instance route.
	_, other := e.mgmtToken(e.wsID("tokshop"), store.ScopeRead)
	if st, _ := admin.do("POST", W+other.ID.String()+"/rotate", map[string]any{}, nil); st != 404 {
		t.Errorf("token of another workspace: %d", st)
	}
	if st, _ := s.admin.do("POST", instRotate(wsTok.ID), map[string]any{}, nil); st != 404 {
		t.Errorf("workspace token on the instance route: %d", st)
	}
	if st, _ := editor.do("POST", W+wsTok.ID.String()+"/rotate", map[string]any{}, nil); st != 403 {
		t.Errorf("editor: %d", st)
	}
	// The workspace admin rotates the workspace token: same workspace and
	// scopes, nothing to move, and the old one works for the overlap.
	key := map[string]string{"Idempotency-Key": "rotate-1"}
	st, g := admin.doH("POST", W+wsTok.ID.String()+"/rotate", map[string]any{"overlap": "1d"}, key)
	if st != 201 {
		t.Fatalf("workspace rotate: %d %v", st, g)
	}
	raw, _ := json.Marshal(g)
	var res rotated
	_ = json.Unmarshal(raw, &res)
	if res.Token.WorkspaceID == nil || *res.Token.WorkspaceID != *e.wsID("shop") || !slices.Equal(res.Token.Scopes, wsTok.Scopes) ||
		res.WorkspacesMoved != 0 || res.Token.CreatedByEmail != "wa@example.com" {
		t.Errorf("workspace rotate: %+v", res)
	}
	for _, tok := range []string{wsSecret, res.Secret} {
		if r := tcall(e, tok, "GET", "/api/v1/workspaces/shop/documents", nil, nil); r.status != 200 {
			t.Errorf("after workspace rotate: %s", r)
		}
	}
	// Replaying the same Idempotency-Key does not show the secret again.
	st, g = admin.doH("POST", W+wsTok.ID.String()+"/rotate", map[string]any{"overlap": "1d"}, key)
	if st != 409 || g["error"].(map[string]any)["code"] != "secret_not_replayable" ||
		g["error"].(map[string]any)["details"].(map[string]any)["id"] != res.Token.ID.String() {
		t.Errorf("replay: %d %v", st, g)
	}
	var stored string
	if err := e.st.Pool.QueryRow(context.Background(), `SELECT string_agg(response::text, ' ') FROM mgmt_requests`).Scan(&stored); err != nil ||
		regexp.MustCompile(regexp.QuoteMeta(res.Secret)).MatchString(stored) {
		t.Errorf("the secret was stored: %v", err)
	}
	// Once rotated, a token cannot be rotated again.
	st, g = admin.do("POST", W+wsTok.ID.String()+"/rotate", map[string]any{}, nil)
	if st != 409 || g["error"].(map[string]any)["code"] != "already_rotated" ||
		g["error"].(map[string]any)["details"].(map[string]any)["rotated_to"] != res.Token.ID.String() {
		t.Errorf("second rotation: %d %v", st, g)
	}
	// A revoked or expired token cannot be rotated.
	_, rv := e.mgmtToken(nil, store.ScopeRead)
	s.admin.must("DELETE", "/api/v1/tokens/"+rv.ID.String(), nil, nil)
	_, ex := e.mgmtToken(nil, store.ScopeRead)
	if _, err := e.st.Pool.Exec(context.Background(), `UPDATE mgmt_tokens SET expires_at = now() - interval '1 second' WHERE id = $1`, ex.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{rv.ID, ex.ID} {
		if st, g := s.admin.do("POST", instRotate(id), map[string]any{}, nil); st != 409 || g["error"].(map[string]any)["code"] != "token_inactive" {
			t.Errorf("inactive token: %d %v", st, g)
		}
	}
	if st, _ := s.admin.do("POST", instRotate(uuid.New()), map[string]any{}, nil); st != 404 {
		t.Errorf("unknown token: %d", st)
	}
	if st, _ := s.admin.do("POST", "/api/v1/tokens/nope/rotate", map[string]any{}, nil); st != 404 {
		t.Errorf("bad id: %d", st)
	}
	// Unknown fields are refused; an empty body takes the defaults.
	_, f := e.mgmtToken(nil, store.ScopeRead)
	if st, _ := s.admin.do("POST", instRotate(f.ID), map[string]any{"scopes": []string{"keys:write"}}, nil); st != 400 {
		t.Errorf("scopes in a rotation: %d", st)
	}
	if st, g := s.admin.do("POST", instRotate(f.ID), nil, nil); st != 201 {
		t.Errorf("empty body: %d %v", st, g)
	}
	// Parallel rotations of one token: one wins, the others see it rotated.
	_, p := e.mgmtToken(nil, store.ScopeRead)
	var wg sync.WaitGroup
	codes := make([]int, 6)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = s.admin.do("POST", instRotate(p.ID), map[string]any{}, nil)
		}()
	}
	wg.Wait()
	slices.Sort(codes)
	if !slices.Equal(codes, []int{201, 409, 409, 409, 409, 409}) {
		t.Errorf("parallel rotations: %v", codes)
	}
	var n int
	if err := e.st.Pool.QueryRow(context.Background(), `SELECT count(*) FROM mgmt_tokens WHERE id = $1 AND rotated_to IS NOT NULL`, p.ID).Scan(&n); err != nil || n != 1 {
		t.Errorf("rotated %d %v", n, err)
	}
}

// TestMgmtRotationChainDepth: an old token reaches its successors'
// workspaces through at most three rotated_to links; one more link and it
// reaches nothing and cannot create a workspace. The chain is read with a
// fixed number of lookups, so even a cycle written straight into the
// database ends.
func TestMgmtRotationChainDepth(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	ctx := context.Background()
	secrets := []string{m.inst}
	ids := []uuid.UUID{m.instTok.ID}
	for i := 0; i < 3; i++ { // inst -> a -> b -> c
		res := rotate(t, m.root, instRotate(ids[len(ids)-1]), nil)
		secrets, ids = append(secrets, res.Secret), append(ids, res.Token.ID)
	}
	if own := owners(t, m.env); own["tokshop"] != ids[3].String() {
		t.Fatalf("owner after three rotations: %s", own["tokshop"])
	}
	for i, tok := range secrets { // inst is three links away
		if r := tcall(m.env, tok, "GET", "/api/v1/workspaces/tokshop/settings", nil, nil); r.status != 200 {
			t.Errorf("token %d of the chain: %s", i, r)
		}
	}
	if r := tcall(m.env, m.inst, "POST", "/api/v1/workspaces", map[string]any{"slug": "deep3", "name": "Deep"}, nil); r.status != 201 {
		t.Errorf("create three links down: %s", r)
	}
	if own := owners(t, m.env); own["deep3"] != ids[3].String() {
		t.Errorf("deep3 owned by %s", own["deep3"])
	}
	// c -> d: inst is now four links away.
	res := rotate(t, m.root, instRotate(ids[3]), nil)
	secrets, ids = append(secrets, res.Secret), append(ids, res.Token.ID)
	if r := tcall(m.env, m.inst, "GET", "/api/v1/workspaces/tokshop/settings", nil, nil); r.status != 404 || r.code != "not_found" {
		t.Errorf("four links down: %s", r)
	}
	if got := slugsOf(t, m.env, m.inst); len(got) != 0 {
		t.Errorf("four links down lists %v", got)
	}
	if r := tcall(m.env, m.inst, "POST", "/api/v1/workspaces", map[string]any{"slug": "deep4", "name": "Deep"}, nil); r.status != 409 || r.code != "rotation_chain_too_long" {
		t.Errorf("create four links down: %s", r)
	}
	for i, tok := range secrets[1:] { // a is three links from d
		if r := tcall(m.env, tok, "GET", "/api/v1/workspaces/tokshop/settings", nil, nil); r.status != 200 {
			t.Errorf("token %d of the chain: %s", i+1, r)
		}
	}
	// A rotated token cannot be rotated again, so the store never makes a
	// cycle; the database refuses a self-link and a second predecessor.
	if _, err := m.st.Pool.Exec(ctx, `UPDATE mgmt_tokens SET rotated_to = id, rotated_at = now() WHERE id = $1`, ids[4]); err == nil {
		t.Error("a token rotated to itself")
	}
	if _, err := m.st.Pool.Exec(ctx, `UPDATE mgmt_tokens SET rotated_to = $2, rotated_at = now() WHERE id = $1`, ids[4], ids[1]); err == nil {
		t.Error("a token with two predecessors")
	}
	// Even a cycle and a long history written by hand are read in one
	// bounded query.
	secret, cycTok := m.mgmtToken(nil, store.ScopeRead, store.ScopeWorkspacesWrite)
	cyc := []uuid.UUID{cycTok.ID}
	for i := 0; i < 39; i++ {
		_, tk := m.mgmtToken(nil, store.ScopeRead)
		cyc = append(cyc, tk.ID)
	}
	for i, id := range cyc {
		if _, err := m.st.Pool.Exec(ctx, `UPDATE mgmt_tokens SET rotated_to = $2, rotated_at = now() WHERE id = $1`, id, cyc[(i+1)%len(cyc)]); err != nil {
			t.Fatal(err)
		}
	}
	chain, stop, err := m.st.MgmtTokenChain(ctx, m.st.Pool, cyc[0])
	if err != nil || len(chain) != store.RotationDepth+1 || stop != store.ChainTooLong || !slices.Equal(chain, cyc[:4]) {
		t.Errorf("chain of a cycle: %v %v %v", chain, stop, err)
	}
	done := make(chan tresp, 1)
	go func() { done <- tcall(m.env, secret, "GET", "/api/v1/workspaces/tokshop/settings", nil, nil) }()
	select {
	case r := <-done:
		if r.status != 404 {
			t.Errorf("token into a cycle: %s", r)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a cycle hung the request")
	}
	if r := tcall(m.env, secret, "POST", "/api/v1/workspaces", map[string]any{"slug": "cyc", "name": "Cycle"}, nil); r.status != 409 || r.code != "rotation_chain_too_long" {
		t.Errorf("create into a cycle: %s", r)
	}
}

// TestMgmtRotateInactiveSuccessor: access is borrowed only through active
// successors. Once the token an old one was rotated to is revoked or has
// expired, the old one reaches nothing through it, even within its own
// overlap, and cannot create workspaces.
func TestMgmtRotateInactiveSuccessor(t *testing.T) {
	ctx := context.Background()
	reaches := func(m *mgmtEnv, tok string) int {
		t.Helper()
		return tcall(m.env, tok, "GET", "/api/v1/workspaces/tokshop/settings", nil, nil).status
	}
	create := func(m *mgmtEnv, tok, slug string) tresp {
		t.Helper()
		return tcall(m.env, tok, "POST", "/api/v1/workspaces", map[string]any{"slug": slug, "name": slug}, nil)
	}

	t.Run("revoked", func(t *testing.T) {
		m := newMgmtEnv(t, newEnv(t))
		b := rotate(t, m.root, instRotate(m.instTok.ID), nil)
		if reaches(m, m.inst) != 200 {
			t.Fatal("A before B is revoked")
		}
		m.root.must("DELETE", "/api/v1/tokens/"+b.Token.ID.String(), nil, nil)
		if st := reaches(m, m.inst); st != 404 {
			t.Errorf("A after B was revoked: %d", st)
		}
		if got := slugsOf(t, m.env, m.inst); len(got) != 0 {
			t.Errorf("A lists %v", got)
		}
		if r := create(m, m.inst, "after-revoke"); r.status != 409 || r.code != "rotation_successor_inactive" {
			t.Errorf("A creates: %s", r)
		}
		// A itself is still valid: its own routes work.
		if r := tcall(m.env, m.inst, "GET", "/api/v1/tokens/self", nil, nil); r.status != 200 {
			t.Errorf("A self: %s", r)
		}
	})

	t.Run("expired", func(t *testing.T) {
		m := newMgmtEnv(t, newEnv(t))
		b := rotate(t, m.root, instRotate(m.instTok.ID), nil)
		if _, err := m.st.Pool.Exec(ctx, `UPDATE mgmt_tokens SET expires_at = now() - interval '1 second' WHERE id = $1`, b.Token.ID); err != nil {
			t.Fatal(err)
		}
		if st := reaches(m, m.inst); st != 404 {
			t.Errorf("A after B expired: %d", st)
		}
		if r := tcall(m.env, m.inst, "POST", "/api/v1/workspaces/tokshop/documents", map[string]any{"key": "x", "name": "x"}, nil); r.status != 404 {
			t.Errorf("A writes after B expired: %s", r)
		}
		if r := create(m, m.inst, "after-expiry"); r.status != 409 || r.code != "rotation_successor_inactive" {
			t.Errorf("A creates: %s", r)
		}
	})

	t.Run("revoked in the middle", func(t *testing.T) {
		m := newMgmtEnv(t, newEnv(t))
		b := rotate(t, m.root, instRotate(m.instTok.ID), nil)
		c := rotate(t, m.root, instRotate(b.Token.ID), nil)
		if reaches(m, m.inst) != 200 || reaches(m, b.Secret) != 200 || reaches(m, c.Secret) != 200 {
			t.Fatal("A, B and C before B is revoked")
		}
		m.root.must("DELETE", "/api/v1/tokens/"+b.Token.ID.String(), nil, nil)
		if st := reaches(m, m.inst); st != 404 {
			t.Errorf("A after B was revoked: %d", st)
		}
		if st := reaches(m, c.Secret); st != 200 {
			t.Errorf("C after B was revoked: %d", st)
		}
		if r := create(m, m.inst, "via-revoked"); r.status != 409 || r.code != "rotation_successor_inactive" {
			t.Errorf("A creates: %s", r)
		}
		chain, stop, err := m.st.MgmtTokenChain(ctx, m.st.Pool, m.instTok.ID)
		if err != nil || len(chain) != 1 || stop != store.ChainInactive {
			t.Errorf("chain: %v %v %v", chain, stop, err)
		}
	})
}

// TestMgmtRotateAuditedFromWorkspace: a workspace token's rotation is
// audited in its workspace, with the old and the new token.
func TestMgmtRotateAuditedFromWorkspace(t *testing.T) {
	s := newShop(t, nil)
	_, wt := s.e.mgmtToken(s.e.wsID("shop"), store.ScopeRead)
	res := rotate(t, s.admin, "/api/v1/workspaces/shop/tokens/"+wt.ID.String()+"/rotate", map[string]any{"overlap": "0"})
	var entries struct {
		Entries []store.AuditEntry `json:"entries"`
	}
	s.admin.must("GET", "/api/v1/workspaces/shop/audit", nil, &entries)
	found := false
	for _, a := range entries.Entries {
		if a.Action == "mgmt_token.rotated" {
			found = a.Target == wt.Prefix && a.Details["new_token_id"] == res.Token.ID.String() && a.Details["overlap_seconds"] == float64(0)
		}
	}
	if !found {
		t.Errorf("no workspace audit entry: %+v", entries.Entries)
	}
}
