package store

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// MinTombstoneKeyLength is the shortest tombstone key accepted, in bytes.
const MinTombstoneKeyLength = 32

// ErrNoTombstoneKey is returned by erasure and import when the server has no
// tombstone key. Without it an erasure could not stop a later import from
// bringing the person back, so neither runs.
var ErrNoTombstoneKey error = apperr.New(http.StatusServiceUnavailable, "tombstone_key_missing",
	"the server has no tombstone key (OC_TOMBSTONE_KEY), so it cannot erase customers with imported decisions or import")

// tombstoneKey derives the key for one workspace and mode from the server's
// tombstone key, so equal source ids in different workspaces give unrelated
// tombstones.
func (s *Store) tombstoneKey(workspaceID uuid.UUID, mode Mode) ([]byte, error) {
	if len(s.TombstoneKey) < MinTombstoneKeyLength {
		return nil, ErrNoTombstoneKey
	}
	m := hmac.New(sha256.New, s.TombstoneKey)
	m.Write([]byte("openconsentry.import-tombstone.v1\x00" + workspaceID.String() + "\x00" + string(mode)))
	return m.Sum(nil), nil
}

// ImportTombstone is the stored fingerprint of an erased customer's imported
// source id: HMAC-SHA256 of system, a zero byte and the id, under the
// workspace's derived tombstone key. It contains nothing about the customer.
func (s *Store) ImportTombstone(workspaceID uuid.UUID, mode Mode, system, id string) ([]byte, error) {
	k, err := s.tombstoneKey(workspaceID, mode)
	if err != nil {
		return nil, err
	}
	return PersonalHash(k, system+"\x00"+id), nil
}

// IsImportErased reports whether a source id belonged to an erased customer.
func (s *Store) IsImportErased(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, system, id string) (bool, error) {
	ref, err := s.ImportTombstone(workspaceID, mode, system, id)
	if err != nil {
		return false, err
	}
	var found bool
	err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM import_tombstones WHERE workspace_id = $1 AND mode = $2 AND ref = $3)`,
		workspaceID, mode, ref).Scan(&found)
	return found, err
}

// tombstoneImports stores a tombstone for each imported source id of a
// customer, before erasure deletes the ids.
func (s *Store) tombstoneImports(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, customerID uuid.UUID) error {
	rows, err := q.Query(ctx, `SELECT system, import_id FROM import_refs WHERE customer_id = $1`, customerID)
	if err != nil {
		return err
	}
	type ref struct{ system, id string }
	var refs []ref
	for rows.Next() {
		var r ref
		if err := rows.Scan(&r.system, &r.id); err != nil {
			rows.Close()
			return err
		}
		refs = append(refs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range refs {
		t, err := s.ImportTombstone(workspaceID, mode, r.system, r.id)
		if err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `INSERT INTO import_tombstones (workspace_id, mode, ref) VALUES ($1, $2, $3)
			ON CONFLICT DO NOTHING`, workspaceID, mode, t); err != nil {
			return err
		}
	}
	return nil
}

// tombstoneKeyFingerprint identifies the tombstone key without revealing it.
func (s *Store) tombstoneKeyFingerprint() ([]byte, error) {
	if len(s.TombstoneKey) < MinTombstoneKeyLength {
		return nil, ErrNoTombstoneKey
	}
	m := hmac.New(sha256.New, s.TombstoneKey)
	m.Write([]byte("openconsentry.tombstone-key-check.v1"))
	return m.Sum(nil), nil
}

// ErrTombstoneKeyChanged means the server was started with a tombstone key
// other than the one the database's tombstones were made with.
var ErrTombstoneKeyChanged = errors.New("OC_TOMBSTONE_KEY is not the key this database was used with. " +
	"With another key, tombstones of erased customers are no longer recognized and their decisions could be imported again, " +
	"so the server does not start. Restore the previous key; to change it on purpose, run `openconsentry tombstone-key replace --confirm` " +
	"(see the configuration docs)")

// CheckTombstoneKey records the tombstone key's fingerprint on first use and
// afterwards refuses a different key.
func (s *Store) CheckTombstoneKey(ctx context.Context, q Q) error {
	fp, err := s.tombstoneKeyFingerprint()
	if err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `INSERT INTO tombstone_key_check (fingerprint) VALUES ($1) ON CONFLICT (id) DO NOTHING`, fp); err != nil {
		return fmt.Errorf("record tombstone key fingerprint: %w", err)
	}
	var stored []byte
	if err := q.QueryRow(ctx, `SELECT fingerprint FROM tombstone_key_check`).Scan(&stored); err != nil {
		return err
	}
	if !hmac.Equal(stored, fp) {
		return ErrTombstoneKeyChanged
	}
	return nil
}

// ReplaceTombstoneKey makes the current key the database's tombstone key.
// Existing tombstones, made with the previous key, stop being recognized,
// and so do the lookups of erased customers' held evidence (see
// EvidenceLookup): that evidence stays, but GET /v1/evidence no longer finds
// it by customer id. It returns the number of tombstones affected and writes
// an audit entry, which also counts the lookups.
func (s *Store) ReplaceTombstoneKey(ctx context.Context, q Q) (int64, error) {
	fp, err := s.tombstoneKeyFingerprint()
	if err != nil {
		return 0, err
	}
	var n, lookups int64
	if err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM import_tombstones),
		(SELECT count(*) FROM event_evidence WHERE subject_lookup IS NOT NULL)`).Scan(&n, &lookups); err != nil {
		return 0, err
	}
	if _, err := q.Exec(ctx, `INSERT INTO tombstone_key_check (fingerprint) VALUES ($1)
		ON CONFLICT (id) DO UPDATE SET fingerprint = EXCLUDED.fingerprint, set_at = now()`, fp); err != nil {
		return 0, err
	}
	return n, s.Audit(ctx, q, nil, Actor{Via: ViaCLI}, "tombstone_key.replaced", "", map[string]any{"tombstones_no_longer_recognized": n,
		"evidence_lookups_no_longer_recognized": lookups})
}
