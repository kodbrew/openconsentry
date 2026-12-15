// Package store is the PostgreSQL data access layer.
package store

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// Q is satisfied by a pool, a connection and a transaction.
type Q interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Store wraps the pool.
type Store struct {
	Pool *pgxpool.Pool
	// Now returns the current time; tests may replace it.
	Now func() time.Time
	// TombstoneKey keys the tombstones that erased customers' imported
	// source ids leave (see ImportTombstone). It comes from the server's
	// configuration and is never stored in the database.
	TombstoneKey []byte
	// PublishLockTimeout bounds the wait for a document's lock when
	// publishing.
	PublishLockTimeout time.Duration
	// verifying holds the chains being verified; a full verification is costly,
	// so concurrent requests for the same chain are refused instead of stacked.
	verifying sync.Map
}

// New returns a Store.
func New(pool *pgxpool.Pool) *Store {
	return &Store{Pool: pool, Now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
		PublishLockTimeout: 5 * time.Second}
}

// Tx runs fn in a READ COMMITTED transaction. The isolation level is set
// explicitly: the locking in this package and the publication trigger rely on
// it, so a database or role default of REPEATABLE READ must not change it.
func (s *Store) Tx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, fn)
}

// Snapshot runs fn in a read-only transaction that sees one consistent
// snapshot of the database.
func (s *Store) Snapshot(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, fn)
}

// Mode is live or test.
type Mode string

const (
	Live Mode = "live"
	Test Mode = "test"
)

// Valid reports whether m is a known mode.
func (m Mode) Valid() bool { return m == Live || m == Test }

func notFound(err error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound(what)
	}
	return err
}

func isUnique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func isFK(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23503"
}

func isLockTimeout(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "55P03"
}

func isCheck(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code == "23514" || pe.Code == "22001")
}
