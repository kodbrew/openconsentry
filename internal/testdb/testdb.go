// Package testdb gives each test a fresh, migrated PostgreSQL database.
//
// It needs OC_TEST_DATABASE_URL pointing at a server where the user may create
// databases (the docker-compose service works). Tests are skipped without it.
package testdb

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kodbrew/openconsentry/internal/db"
)

var (
	templateOnce sync.Once
	templateName string
	templateErr  error
)

func adminURL() string { return os.Getenv("OC_TEST_DATABASE_URL") }

func withDB(base, name string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	u.Path = "/" + name
	return u.String(), nil
}

func exec(ctx context.Context, sql string) error {
	conn, err := pgx.Connect(ctx, adminURL())
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, sql)
	return err
}

func randName(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// buildTemplate creates (or reuses) a template database named after the
// migration contents, so repeated runs do not leak databases.
func buildTemplate(ctx context.Context) (string, error) {
	migs, err := db.Migrations()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, m := range migs {
		h.Write([]byte(m.Version + "\x00" + m.SQL + "\x00"))
	}
	name := "oc_tpl_" + hex.EncodeToString(h.Sum(nil))[:16]
	conn, err := pgx.Connect(ctx, adminURL())
	if err != nil {
		return "", err
	}
	defer conn.Close(ctx)
	// Serialise template creation across parallel test binaries.
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(500112233)`); err != nil {
		return "", err
	}
	defer conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(500112233)`) //nolint:errcheck
	var exists bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		return "", err
	}
	if exists {
		return name, nil
	}
	if _, err := conn.Exec(ctx, fmt.Sprintf(`CREATE DATABASE %s`, name)); err != nil {
		return "", err
	}
	u, err := withDB(adminURL(), name)
	if err != nil {
		return "", err
	}
	pool, err := db.Open(ctx, u, "openconsentry-test")
	if err != nil {
		return "", err
	}
	defer pool.Close()
	if _, err := db.Migrate(ctx, pool); err != nil {
		return "", err
	}
	return name, nil
}

// New returns a pool to a fresh migrated database that is dropped when the
// test ends.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	if adminURL() == "" {
		t.Skip("OC_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	templateOnce.Do(func() { templateName, templateErr = buildTemplate(ctx) })
	if templateErr != nil {
		t.Fatalf("template database: %v", templateErr)
	}
	name := randName("oc_test_")
	if err := exec(ctx, fmt.Sprintf(`CREATE DATABASE %s TEMPLATE %s`, name, templateName)); err != nil {
		t.Fatalf("create database: %v", err)
	}
	u, err := withDB(adminURL(), name)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(ctx, u, "openconsentry-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_ = exec(context.Background(), fmt.Sprintf(`DROP DATABASE IF EXISTS %s WITH (FORCE)`, name))
	})
	return pool
}
