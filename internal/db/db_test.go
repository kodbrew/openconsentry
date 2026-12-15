package db_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kodbrew/openconsentry/internal/db"
	"github.com/kodbrew/openconsentry/internal/testdb"
)

// Applied migrations are recorded with the checksum of their file; a changed
// or unrecorded file stops both the server's pending check and migrate.
func TestChangedMigrationIsRefused(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	if pending, err := db.Pending(ctx, pool); err != nil || len(pending) != 0 {
		t.Fatalf("fresh database: %v %v", pending, err)
	}
	migs, err := db.Migrations()
	if err != nil || len(migs) == 0 {
		t.Fatal(err)
	}
	var sum string
	if err := pool.QueryRow(ctx, `SELECT checksum FROM schema_migrations WHERE version = $1`, migs[0].Version).Scan(&sum); err != nil || sum != migs[0].Checksum() {
		t.Fatalf("recorded checksum %q, file %q, %v", sum, migs[0].Checksum(), err)
	}
	if _, err := pool.Exec(ctx, `UPDATE schema_migrations SET checksum = 'other' WHERE version = $1`, migs[0].Version); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pending(ctx, pool); err == nil || !strings.Contains(err.Error(), "has changed") {
		t.Fatalf("pending with a changed file: %v", err)
	}
	if _, err := db.Migrate(ctx, pool); err == nil || !strings.Contains(err.Error(), "has changed") {
		t.Fatalf("migrate with a changed file: %v", err)
	}
	// A database migrated before checksums were recorded is refused too.
	if _, err := pool.Exec(ctx, `ALTER TABLE schema_migrations DROP COLUMN checksum`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pending(ctx, pool); err == nil || !strings.Contains(err.Error(), "without a recorded checksum") {
		t.Fatalf("pending without checksums: %v", err)
	}
}

// Times read from the database are in UTC whatever the process's zone.
func TestTimesAreReadInUTC(t *testing.T) {
	pool := testdb.New(t)
	var now time.Time
	if err := pool.QueryRow(context.Background(), `SELECT now()`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	if now.Location() != time.UTC {
		t.Fatalf("location %v", now.Location())
	}
}
