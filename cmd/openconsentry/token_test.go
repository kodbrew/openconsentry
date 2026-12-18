package main

import (
	"context"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/store"
	"github.com/kodbrew/openconsentry/internal/testdb"
)

// captureStdout runs fn and returns what it printed on standard output.
func captureStdout(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	err = fn()
	os.Stdout = orig
	w.Close()
	return <-done, err
}

// TestTokenRotateCommand: `openconsentry token rotate` works on the database
// like create and revoke: it prints the new secret once, moves the old
// token's workspaces, sets the overlap and audits with via "cli".
func TestTokenRotateCommand(t *testing.T) {
	pool := testdb.New(t)
	t.Setenv("OC_DATABASE_URL", pool.Config().ConnString())
	ctx := context.Background()
	st := store.New(pool)
	secret, prefix := auth.NewMgmtToken()
	old, err := st.CreateMgmtToken(ctx, pool, store.NewMgmtToken{Name: "provisioner", Scopes: []string{store.ScopeRead, store.ScopeWorkspacesWrite},
		Prefix: prefix, Hash: auth.HashToken(secret), By: store.Actor{Via: store.ViaCLI}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateWorkspace(ctx, pool, store.WorkspaceInput{Slug: "tokshop", Name: "Token shop"}, &store.Actor{TokenID: &old.ID, Via: store.ViaToken}); err != nil {
		t.Fatal(err)
	}

	out, err := captureStdout(t, func() error {
		return tokenCmd([]string{"rotate", old.ID.String(), "--overlap", "72h", "--name", "provisioner v2"})
	})
	if err != nil {
		t.Fatal(err)
	}
	newSecret := strings.TrimSpace(out)
	if !regexp.MustCompile(`^oc_mgmt_[A-Za-z0-9_-]{43}$`).MatchString(newSecret) {
		t.Fatalf("stdout: %q", out)
	}
	nt, err := st.MgmtTokenByHash(ctx, pool, auth.HashToken(newSecret))
	if err != nil || nt.Name != "provisioner v2" || nt.CreatedVia != "cli" || nt.WorkspaceID != nil || len(nt.Scopes) != 2 || nt.ExpiresAt != nil {
		t.Fatalf("new token: %+v %v", nt, err)
	}
	cur, err := st.MgmtTokenByID(ctx, pool, old.ID)
	if err != nil || cur.RotatedTo == nil || *cur.RotatedTo != nt.ID || cur.ExpiresAt == nil ||
		cur.ExpiresAt.Sub(time.Now().Add(72*time.Hour)).Abs() > time.Minute {
		t.Fatalf("old token: %+v %v", cur, err)
	}
	var owner string
	var via string
	var moved float64
	if err := pool.QueryRow(ctx, `SELECT w.created_by_token::text, a.via, (a.details->>'workspaces_moved')::float
		FROM workspaces w, audit_log a WHERE w.slug = 'tokshop' AND a.action = 'mgmt_token.rotated'`).Scan(&owner, &via, &moved); err != nil ||
		owner != nt.ID.String() || via != "cli" || moved != 1 {
		t.Fatalf("owner %s, audit via %s moved %v: %v", owner, via, moved, err)
	}

	// --id works too, and the defaults apply: 7 days and "<name> (rotated)".
	out, err = captureStdout(t, func() error { return tokenCmd([]string{"rotate", "--id", nt.ID.String()}) })
	if err != nil {
		t.Fatal(err)
	}
	nt2, err := st.MgmtTokenByHash(ctx, pool, auth.HashToken(strings.TrimSpace(out)))
	if err != nil || nt2.Name != "provisioner v2 (rotated)" {
		t.Fatalf("second rotation: %+v %v", nt2, err)
	}
	if cur, _ := st.MgmtTokenByID(ctx, pool, nt.ID); cur.ExpiresAt == nil || cur.ExpiresAt.Sub(time.Now().Add(7*24*time.Hour)).Abs() > time.Minute {
		t.Errorf("default overlap: %v", cur.ExpiresAt)
	}

	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"rotate", old.ID.String()}, "already rotated"},
		{[]string{"rotate", nt2.ID.String(), "--overlap", "91d"}, "at most 90d"},
		{[]string{"rotate"}, "give the id"},
		{[]string{"rotate", "not-an-id"}, "give the id"},
		{[]string{"rotate", nt2.ID.String(), "extra"}, "unexpected argument"},
	} {
		if _, err := captureStdout(t, func() error { return tokenCmd(c.args) }); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}
}
