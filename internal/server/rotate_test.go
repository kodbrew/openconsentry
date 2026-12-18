package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/auth"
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
	// The new token keeps the old one's lifetime, from its original expiry
	// (not the overlap's end): created 10 days ago to live 90 days.
	_, life := m.mgmtToken(nil, store.ScopeRead)
	if _, err := m.st.Pool.Exec(ctx, `UPDATE mgmt_tokens SET created_at = now() - interval '10 days',
		expires_at = now() + interval '80 days' WHERE id = $1`, life.ID); err != nil {
		t.Fatal(err)
	}
	res = rotate(t, m.root, instRotate(life.ID), nil)
	if res.Token.ExpiresAt == nil || !near(*res.Token.ExpiresAt, time.Now().Add(90*24*time.Hour)) ||
		!near(*res.RotatedFrom.ExpiresAt, time.Now().Add(7*24*time.Hour)) {
		t.Errorf("kept lifetime: new %v, old %v", res.Token.ExpiresAt, res.RotatedFrom.ExpiresAt)
	}
	// The same through a second rotation of the successor.
	res = rotate(t, m.root, instRotate(res.Token.ID), nil)
	if res.Token.ExpiresAt == nil || !near(*res.Token.ExpiresAt, time.Now().Add(90*24*time.Hour)) {
		t.Errorf("kept lifetime after two rotations: %v", res.Token.ExpiresAt)
	}
	// An old token without expiry gives a new one without expiry (checked in
	// TestMgmtRotateMovesOwnership); expires_at sets another expiry.
	exp := time.Now().Add(30 * 24 * time.Hour).UTC().Truncate(time.Second)
	_, d := m.mgmtToken(nil, store.ScopeRead)
	if _, err := m.st.Pool.Exec(ctx, `UPDATE mgmt_tokens SET expires_at = now() + interval '365 days' WHERE id = $1`, d.ID); err != nil {
		t.Fatal(err)
	}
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

// waitForLock waits until a query matching like waits for a row lock.
func waitForLock(t *testing.T, e *env, like string) {
	t.Helper()
	for i := 0; i < 500; i++ {
		var n int
		if err := e.st.Pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()
			AND wait_event_type = 'Lock' AND query LIKE $1`, like).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("nothing waited for a lock (%s)", like)
}

// TestMgmtSuccessorRevokeRacesWrite: a write by an old token into a
// workspace it reaches through its successor, while the successor is being
// revoked, waits for the revocation and is then refused; it never commits
// after the revocation.
func TestMgmtSuccessorRevokeRacesWrite(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	ctx := context.Background()
	b := rotate(t, m.root, instRotate(m.instTok.ID), nil)
	// Use the old token once, so last_used_at is fresh and the write does not update it.
	if r := tcall(m.env, m.inst, "GET", "/api/v1/workspaces/tokshop/documents", nil, nil); r.status != 200 {
		t.Fatal(r)
	}
	tx, err := m.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `UPDATE mgmt_tokens SET revoked_at = now() WHERE id = $1`, b.Token.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan tresp, 1)
	go func() {
		done <- tcall(m.env, m.inst, "POST", "/api/v1/workspaces/tokshop/documents", map[string]any{"key": "raced", "name": "Raced"}, nil)
	}()
	// The middleware saw B active; the write's transaction waits for B's row.
	waitForLock(t, m.env, "%FROM mgmt_tokens WHERE id = ANY($1) FOR SHARE%")
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if r := <-done; r.status != 404 {
		t.Fatalf("write racing the successor's revocation: %s", r)
	}
	var n int
	if err := m.st.Pool.QueryRow(ctx, `SELECT count(*) FROM documents WHERE key = 'raced'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("document written: %d %v", n, err)
	}
	// The other order: a write that holds the lock finishes first, and the
	// revocation waits for it.
	m2 := newMgmtEnv(t, newEnv(t))
	b2 := rotate(t, m2.root, instRotate(m2.instTok.ID), nil)
	wtx, err := m2.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer wtx.Rollback(ctx) //nolint:errcheck
	if ok, err := m2.st.LockBorrowedReach(ctx, wtx, m2.instTok.ID, *m2.wsID("tokshop")); err != nil || !ok {
		t.Fatalf("borrowed reach: %v %v", ok, err)
	}
	revoked := make(chan struct{})
	go func() {
		_, _ = m2.st.Pool.Exec(ctx, `UPDATE mgmt_tokens SET revoked_at = now() WHERE id = $1`, b2.Token.ID)
		close(revoked)
	}()
	waitForLock(t, m2.env, "%UPDATE mgmt_tokens SET revoked_at%")
	select {
	case <-revoked:
		t.Fatal("the revocation did not wait for the write's lock")
	default:
	}
	if err := wtx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	<-revoked
}

// TestMgmtRotateScopeEscalation: a caller cannot rotate a token with a scope
// beyond its own ceiling, and nothing changes.
func TestMgmtRotateScopeEscalation(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	ctx := context.Background()
	_, tk := m.mgmtToken(m.wsID("shop"), store.ScopeRead, store.ScopeKeysWrite)
	err := m.st.Tx(ctx, func(tx pgx.Tx) error {
		_, err := m.st.RotateMgmtToken(ctx, tx, store.RotateMgmtToken{ID: tk.ID, WorkspaceID: m.wsID("shop"),
			Allowed: store.RoleScopes("editor", false), Overlap: time.Hour, Prefix: "oc_mgmt_aaaaaa", Hash: []byte("not a hash"),
			By: store.Actor{Via: store.ViaCLI}})
		return err
	})
	if !apperr.Is(err, "scope_escalation") {
		t.Fatalf("rotate beyond the ceiling: %v", err)
	}
	cur, _ := m.st.MgmtTokenByID(ctx, m.st.Pool, tk.ID)
	var n int
	_ = m.st.Pool.QueryRow(ctx, `SELECT count(*) FROM mgmt_tokens WHERE workspace_id = $1`, *m.wsID("shop")).Scan(&n)
	if cur.RotatedTo != nil || cur.ExpiresAt != nil || n != 1 {
		t.Errorf("something changed: %+v, %d tokens", cur, n)
	}
}

// TestMgmtRotateRacesCreate: a workspace the old token creates while it is
// being rotated ends with the new token, whichever commits first.
func TestMgmtRotateRacesCreate(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	ctx := context.Background()
	// Use the old token once, so last_used_at is fresh and the create does not update it.
	if r := tcall(m.env, m.inst, "GET", "/api/v1/workspaces", nil, nil); r.status != 200 {
		t.Fatal(r)
	}
	// The rotation holds the old token's row while the create arrives.
	tx, err := m.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	secret, prefix := auth.NewMgmtToken()
	res, err := m.st.RotateMgmtToken(ctx, tx, store.RotateMgmtToken{ID: m.instTok.ID, Allowed: store.AllScopes, AnyKind: true,
		Overlap: time.Hour, Prefix: prefix, Hash: auth.HashToken(secret), By: store.Actor{Via: store.ViaCLI}})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan tresp, 1)
	go func() {
		done <- tcall(m.env, m.inst, "POST", "/api/v1/workspaces", map[string]any{"slug": "raced", "name": "Raced"}, nil)
	}()
	waitForLock(t, m.env, "%FROM mgmt_tokens WHERE id = $1 FOR SHARE%")
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if r := <-done; r.status != 201 {
		t.Fatalf("create during the rotation: %s", r)
	}
	if own := owners(t, m.env); own["raced"] != res.New.ID.String() || own["tokshop"] != res.New.ID.String() {
		t.Errorf("owners: %v", own)
	}
	// Many creates racing a rotation through the API: every workspace made
	// ends with the newest token.
	var wg sync.WaitGroup
	results := make([]tresp, 8)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = tcall(m.env, m.inst, "POST", "/api/v1/workspaces", map[string]any{"slug": fmt.Sprintf("par-%d", i), "name": "Par"}, nil)
		}()
	}
	next := rotate(t, m.root, instRotate(res.New.ID), nil)
	wg.Wait()
	own := owners(t, m.env)
	for i, r := range results {
		slug := fmt.Sprintf("par-%d", i)
		switch r.status {
		case 201:
			if own[slug] != next.Token.ID.String() {
				t.Errorf("%s owned by %s, want the newest token", slug, own[slug])
			}
		case 409:
			if r.code != "concurrent_change" {
				t.Errorf("%s: %s", slug, r)
			}
		default:
			t.Errorf("%s: %s", slug, r)
		}
	}
}

// TestMgmtRotateRacesRevoke: a rotation waits for a revocation of the same
// token that is being committed, then refuses; and the other way round, a
// revocation after a rotation revokes the old token only.
func TestMgmtRotateRacesRevoke(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	ctx := context.Background()
	_, tk := m.mgmtToken(nil, store.ScopeRead)
	tx, err := m.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `UPDATE mgmt_tokens SET revoked_at = now() WHERE id = $1`, tk.ID); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		st int
		g  map[string]any
	}
	done := make(chan answer, 1)
	go func() {
		st, g := m.root.do("POST", instRotate(tk.ID), map[string]any{}, nil)
		done <- answer{st, g}
	}()
	waitForLock(t, m.env, "%FOR NO KEY UPDATE%")
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if a := <-done; a.st != 409 || a.g["error"].(map[string]any)["code"] != "token_inactive" {
		t.Fatalf("rotation racing a revocation: %d %v", a.st, a.g)
	}
	var n int
	if err := m.st.Pool.QueryRow(ctx, `SELECT count(*) FROM mgmt_tokens WHERE name LIKE '% (rotated)'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("a successor was created: %d %v", n, err)
	}
	// Parallel rotate and revoke of one token: either order leaves a
	// consistent state.
	_, p := m.mgmtToken(nil, store.ScopeRead)
	var wg sync.WaitGroup
	var rotSt, revSt int
	wg.Add(2)
	go func() { defer wg.Done(); rotSt, _ = m.root.do("POST", instRotate(p.ID), map[string]any{}, nil) }()
	go func() { defer wg.Done(); revSt, _ = m.root.do("DELETE", "/api/v1/tokens/"+p.ID.String(), nil, nil) }()
	wg.Wait()
	cur, _ := m.st.MgmtTokenByID(ctx, m.st.Pool, p.ID)
	if revSt != 200 || cur.RevokedAt == nil {
		t.Errorf("revoke: %d %+v", revSt, cur)
	}
	switch rotSt {
	case 201:
		if cur.RotatedTo == nil {
			t.Errorf("rotated but no link: %+v", cur)
		}
	case 409:
		if cur.RotatedTo != nil {
			t.Errorf("refused but linked: %+v", cur)
		}
	default:
		t.Errorf("rotate: %d", rotSt)
	}
}

// TestMgmtRotatedTokenStaysOwnedOnly: a rotated token and its successor
// reach their own workspaces only, never those of another instance token.
func TestMgmtRotatedTokenStaysOwnedOnly(t *testing.T) {
	m := newMgmtEnv(t, newEnv(t))
	other, _ := m.mgmtToken(nil, store.AllScopes...)
	if r := tcall(m.env, other, "POST", "/api/v1/workspaces", map[string]any{"slug": "othershop", "name": "Other"}, nil); r.status != 201 {
		t.Fatal(r)
	}
	b := rotate(t, m.root, instRotate(m.instTok.ID), nil)
	for _, tok := range []string{m.inst, b.Secret} {
		for _, c := range []struct{ method, path string }{
			{"GET", "/api/v1/workspaces/othershop/settings"},
			{"POST", "/api/v1/workspaces/othershop/documents"},
			{"PATCH", "/api/v1/workspaces/othershop"},
		} {
			if r := tcall(m.env, tok, c.method, c.path, map[string]any{"key": "x", "name": "x"}, nil); r.status != 404 {
				t.Errorf("%s %s: %s", c.method, c.path, r)
			}
		}
		if got := slugsOf(t, m.env, tok); !slices.Equal(got, []string{"tokshop"}) {
			t.Errorf("lists %v", got)
		}
	}
	if got := slugsOf(t, m.env, other); !slices.Equal(got, []string{"othershop"}) {
		t.Errorf("the other token lists %v", got)
	}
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
