// Package db opens the PostgreSQL pool and applies embedded migrations.
package db

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// migrationLockID is the advisory lock key held while migrating.
const migrationLockID = 0x6f70656e636f6e // "opencon"

// Open connects to PostgreSQL and verifies the connection.
func Open(ctx context.Context, url, appName string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	if appName != "" {
		cfg.ConnConfig.RuntimeParams["application_name"] = appName
	}
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	// Times read from the database are in UTC whatever the server's own time
	// zone is, so every JSON response and export writes them with "Z".
	cfg.AfterConnect = func(_ context.Context, conn *pgx.Conn) error {
		conn.TypeMap().RegisterType(&pgtype.Type{Name: "timestamptz", OID: pgtype.TimestamptzOID,
			Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC}})
		return nil
	}
	// Spans for SQL statements; query parameters are never recorded.
	cfg.ConnConfig.Tracer = otelpgx.NewTracer()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return pool, nil
}

// Migration is one embedded SQL file.
type Migration struct {
	Version string
	SQL     string
}

// Checksum is the hex SHA-256 of the migration file, recorded when it is
// applied. A changed file of an applied migration stops the server.
func (m Migration) Checksum() string {
	h := sha256.Sum256([]byte(m.SQL))
	return hex.EncodeToString(h[:])
}

// checkApplied compares the recorded checksums of applied migrations with the
// embedded files and returns an error naming the first that differs.
func checkApplied(migs []Migration, applied map[string]*string) error {
	for _, m := range migs {
		sum, ok := applied[m.Version]
		if !ok {
			continue
		}
		if sum == nil {
			return fmt.Errorf("migration %s was applied without a recorded checksum; this database was created by an older build, recreate it or migrate it with that build", m.Version)
		}
		if *sum != m.Checksum() {
			return fmt.Errorf("migration %s has changed since it was applied to this database (checksum %s, file %s); the schema no longer matches the code, so the server will not start", m.Version, *sum, m.Checksum())
		}
	}
	return nil
}

// appliedMigrations reads schema_migrations (empty if it does not exist).
func appliedMigrations(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) (map[string]*string, error) {
	var exists, hasSum bool
	if err := q.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL,
		EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'schema_migrations' AND column_name = 'checksum'
			AND table_schema = current_schema())`).Scan(&exists, &hasSum); err != nil {
		return nil, err
	}
	out := map[string]*string{}
	if !exists {
		return out, nil
	}
	sql := `SELECT version, NULL::text FROM schema_migrations`
	if hasSum {
		sql = `SELECT version, checksum FROM schema_migrations`
	}
	rows, err := q.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		var sum *string
		if err := rows.Scan(&v, &sum); err != nil {
			return nil, err
		}
		out[v] = sum
	}
	return out, rows.Err()
}

// Migrations returns the embedded migrations in order.
func Migrations() ([]Migration, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, err
	}
	var out []Migration
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		b, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, Migration{Version: strings.TrimSuffix(e.Name(), ".sql"), SQL: string(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// Migrate applies pending migrations under an advisory lock. It returns the
// versions it applied.
func Migrate(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	migs, err := Migrations()
	if err != nil {
		return nil, err
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrationLockID); err != nil {
		return nil, fmt.Errorf("migration lock: %w", err)
	}
	defer conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, migrationLockID) //nolint:errcheck
	done, err := appliedMigrations(ctx, conn)
	if err != nil {
		return nil, err
	}
	if err := checkApplied(migs, done); err != nil {
		return nil, err
	}
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return nil, fmt.Errorf("create schema_migrations: %w", err)
	}
	var applied []string
	for _, m := range migs {
		if _, ok := done[m.Version]; ok {
			continue
		}
		err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, m.SQL); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2)`, m.Version, m.Checksum())
			return err
		})
		if err != nil {
			return applied, fmt.Errorf("migration %s: %w", m.Version, err)
		}
		applied = append(applied, m.Version)
	}
	return applied, nil
}

// Pending reports migrations that have not been applied yet. It fails when
// an applied migration's file has changed since it was applied.
func Pending(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	migs, err := Migrations()
	if err != nil {
		return nil, err
	}
	done, err := appliedMigrations(ctx, pool)
	if err != nil {
		return nil, err
	}
	if err := checkApplied(migs, done); err != nil {
		return nil, err
	}
	var out []string
	for _, m := range migs {
		if _, ok := done[m.Version]; !ok {
			out = append(out, m.Version)
		}
	}
	return out, nil
}
