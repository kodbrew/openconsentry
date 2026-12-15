package store_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/kodbrew/openconsentry/internal/store"
	"github.com/kodbrew/openconsentry/internal/testdb"
)

func keyFor(name string) []byte {
	sum := sha256.Sum256([]byte("openconsentry-test-tombstone|" + name))
	return []byte(hex.EncodeToString(sum[:]))
}

// The first start records the key's fingerprint; a later start with another
// key is refused until the key is replaced on purpose.
func TestTombstoneKeyFingerprint(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	st := store.New(pool)
	st.TombstoneKey = keyFor("first")
	if err := st.CheckTombstoneKey(ctx, pool); err != nil {
		t.Fatalf("first start: %v", err)
	}
	if err := st.CheckTombstoneKey(ctx, pool); err != nil {
		t.Fatalf("same key again: %v", err)
	}
	var stored []byte
	if err := pool.QueryRow(ctx, `SELECT fingerprint FROM tombstone_key_check`).Scan(&stored); err != nil || len(stored) != 32 {
		t.Fatalf("fingerprint: %x %v", stored, err)
	}
	other := store.New(pool)
	other.TombstoneKey = keyFor("second")
	if err := other.CheckTombstoneKey(ctx, pool); !errors.Is(err, store.ErrTombstoneKeyChanged) {
		t.Fatalf("another key: want ErrTombstoneKeyChanged, got %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO workspaces (slug, name) VALUES ('w', 'W')`); err != nil {
		t.Fatal(err)
	}
	n, err := other.ReplaceTombstoneKey(ctx, pool)
	if err != nil || n != 0 {
		t.Fatalf("replace: %d %v", n, err)
	}
	if err := other.CheckTombstoneKey(ctx, pool); err != nil {
		t.Fatalf("replaced key: %v", err)
	}
	if err := st.CheckTombstoneKey(ctx, pool); !errors.Is(err, store.ErrTombstoneKeyChanged) {
		t.Fatalf("the previous key after a replacement: %v", err)
	}
	var audited int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'tombstone_key.replaced'`).Scan(&audited); err != nil || audited != 1 {
		t.Fatalf("audit: %d %v", audited, err)
	}
}

// Tombstones cannot be changed or removed, except with their workspace.
func TestTombstonesAreProtected(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	var ws uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (slug, name) VALUES ('w', 'W') RETURNING id`).Scan(&ws); err != nil {
		t.Fatal(err)
	}
	ref := sha256.Sum256([]byte("ref"))
	if _, err := pool.Exec(ctx, `INSERT INTO import_tombstones (workspace_id, mode, ref) VALUES ($1, 'live', $2)`, ws, ref[:]); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`UPDATE import_tombstones SET mode = 'test'`,
		`DELETE FROM import_tombstones`,
		`TRUNCATE import_tombstones`,
	} {
		if _, err := pool.Exec(ctx, sql); err == nil {
			t.Errorf("%s must fail", sql)
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM workspaces WHERE id = $1`, ws); err != nil {
		t.Fatalf("deleting the workspace removes its tombstones: %v", err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM import_tombstones`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("tombstones left: %d %v", left, err)
	}
}
