package store

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// RenderTTL is how long a render can be used for a decision.
const RenderTTL = 24 * time.Hour

// RenderGrace is how long a render row is kept after it expired, used or not.
// A later version will accept decisions reported late within this window.
const RenderGrace = 72 * time.Hour

// Render sources.
const (
	RenderSourceAPI    = "api"
	RenderSourceClient = "client"
)

// Render is a stored server render of a version with placeholders.
type Render struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	Mode        Mode
	DocumentID  uuid.UUID
	VersionID   uuid.UUID
	Language    string
	// Values and HTML are empty once the render is used.
	Values []byte
	HTML   string
	// SHA256 is the lowercase hex SHA-256 of HTML.
	SHA256       string
	Source       string
	CreatedByKey *uuid.UUID
	CustomerID   *uuid.UUID
	CreatedAt    time.Time
	ExpiresAt    time.Time
	UsedBy       *uuid.UUID
	// requestHash is the stored request fingerprint of an Idempotency-Key.
	requestHash []byte
}

// NewRender is the input to CreateRender.
type NewRender struct {
	WorkspaceID  uuid.UUID
	Mode         Mode
	DocumentID   uuid.UUID
	VersionID    uuid.UUID
	Language     string
	Values       []byte
	HTML         []byte
	SHA256       string
	Source       string
	CreatedByKey *uuid.UUID
	CustomerID   *uuid.UUID
	// Idem is the request's Idempotency-Key, if it has one.
	Idem *RenderIdem
}

// RenderIdem is the Idempotency-Key of a render request: the scope it is
// unique in ("api", or "client:" and the customer id), the key and the
// fingerprint of the request.
type RenderIdem struct {
	Scope       string
	Key         string
	RequestHash []byte
}

func (i *RenderIdem) keyHash() []byte {
	h := sha256.Sum256([]byte(i.Scope + "\x00" + i.Key))
	return h[:]
}

const renderCols = `render_id, workspace_id, mode, document_id, version_id, language, coalesce(placeholder_values::text, ''),
	coalesce(rendered_html, ''), encode(rendered_sha256, 'hex'), source, created_by_key, customer_id, created_at, expires_at,
	used_by_event_id, request_hash`

func scanRender(r pgx.Row) (Render, error) {
	var x Render
	var vals string
	err := r.Scan(&x.ID, &x.WorkspaceID, &x.Mode, &x.DocumentID, &x.VersionID, &x.Language, &vals, &x.HTML, &x.SHA256,
		&x.Source, &x.CreatedByKey, &x.CustomerID, &x.CreatedAt, &x.ExpiresAt, &x.UsedBy, &x.requestHash)
	if vals != "" {
		x.Values = []byte(vals)
	}
	return x, err
}

// LockRenderIdempotency serialises render requests sharing an
// Idempotency-Key until the transaction ends.
func (s *Store) LockRenderIdempotency(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, mode Mode, idem *RenderIdem) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`,
		"render|"+workspaceID.String()+"|"+string(mode)+"|"+hex.EncodeToString(idem.keyHash()))
	return err
}

// RenderByIdempotency returns the render an Idempotency-Key names while it
// can still be used, under lock (see LockRenderIdempotency). The same key with
// another request is 409 idempotency_mismatch. A render that was used or has
// expired releases its key, and ok is false: the request renders anew.
func (s *Store) RenderByIdempotency(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, mode Mode, idem *RenderIdem) (Render, bool, error) {
	x, err := scanRender(tx.QueryRow(ctx, `SELECT `+renderCols+` FROM document_renders
		WHERE workspace_id = $1 AND mode = $2 AND idem_scope = $3 AND idem_key = $4 FOR UPDATE`,
		workspaceID, mode, idem.Scope, idem.keyHash()))
	if errors.Is(err, pgx.ErrNoRows) {
		return Render{}, false, nil
	}
	if err != nil {
		return Render{}, false, err
	}
	if !hmac.Equal(x.requestHash, idem.RequestHash) {
		return Render{}, false, apperr.Conflict("idempotency_mismatch", "this Idempotency-Key was used with a different request")
	}
	if x.UsedBy == nil && s.Now().Before(x.ExpiresAt) {
		return x, true, nil
	}
	_, err = tx.Exec(ctx, `UPDATE document_renders SET idem_scope = NULL, idem_key = NULL, request_hash = NULL WHERE render_id = $1`, x.ID)
	return Render{}, false, err
}

// CreateRender stores a render. Its id is a random UUIDv4 and it expires
// after RenderTTL.
func (s *Store) CreateRender(ctx context.Context, q Q, in NewRender) (Render, error) {
	now := s.Now()
	var scope *string
	var key, rh []byte
	if in.Idem != nil {
		scope, key, rh = &in.Idem.Scope, in.Idem.keyHash(), in.Idem.RequestHash
	}
	sum, err := hex.DecodeString(in.SHA256)
	if err != nil || len(sum) != sha256.Size {
		return Render{}, errors.New("store: a render needs its SHA-256")
	}
	return scanRender(q.QueryRow(ctx, `INSERT INTO document_renders (render_id, workspace_id, mode, document_id, version_id, language,
		placeholder_values, rendered_html, rendered_sha256, source, created_by_key, customer_id, idem_scope, idem_key, request_hash,
		created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::text::jsonb, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17) RETURNING `+renderCols,
		uuid.New(), in.WorkspaceID, in.Mode, in.DocumentID, in.VersionID, in.Language, string(in.Values), string(in.HTML), sum,
		in.Source, in.CreatedByKey, in.CustomerID, scope, key, rh, now, now.Add(RenderTTL)))
}

// LockRender loads a render of the workspace and mode and locks its row
// until the transaction ends. A render of another workspace or mode is not
// found, like one that does not exist.
func (s *Store) LockRender(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, id uuid.UUID) (Render, error) {
	x, err := scanRender(q.QueryRow(ctx, `SELECT `+renderCols+` FROM document_renders
		WHERE render_id = $1 AND workspace_id = $2 AND mode = $3 FOR UPDATE`, id, workspaceID, mode))
	return x, notFound(err, "render")
}

// PurgeRenders deletes the renders that expired more than RenderGrace ago,
// used or not: the evidence of a used one is in event_evidence. It returns
// the number deleted.
func (s *Store) PurgeRenders(ctx context.Context, q Q) (int64, error) {
	tag, err := q.Exec(ctx, `DELETE FROM document_renders WHERE expires_at < $1`, s.Now().Add(-RenderGrace))
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// useRender copies a stored render into the event's evidence and marks it
// used, inside the recording transaction. The copy is made by the database
// from the stored row, and only if the row still holds the text and values
// the event's hashes were computed from (u, read under the caller's row
// lock): the evidence is the text that was returned, never a second fill.
func useRender(ctx context.Context, tx pgx.Tx, e Event, u *RenderUse, key []byte) error {
	tag, err := tx.Exec(ctx, `INSERT INTO event_evidence (event_id, version_id, language, render_key, rendered_html, placeholder_values, recorded_at)
		SELECT $1, version_id, language, $2, rendered_html, placeholder_values, $3 FROM document_renders
		WHERE render_id = $4 AND workspace_id = $5 AND mode = $6 AND version_id = $7 AND language = $8
		  AND used_by_event_id IS NULL AND rendered_sha256 = $9 AND placeholder_values = $10::text::jsonb`,
		e.ID, key, e.RecordedAt, u.ID, e.WorkspaceID, e.Mode, e.VersionID, e.Language, u.SHA256, string(u.Values))
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("store: the render changed while it was being used")
	}
	tag, err = tx.Exec(ctx, `UPDATE document_renders SET used_by_event_id = $2, used_at = $3, rendered_html = NULL,
		placeholder_values = NULL, idem_scope = NULL, idem_key = NULL, request_hash = NULL
		WHERE render_id = $1 AND used_by_event_id IS NULL`, u.ID, e.ID, e.RecordedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("store: the render changed while it was being used")
	}
	return nil
}
