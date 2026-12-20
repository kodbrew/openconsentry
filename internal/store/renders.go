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
	if x.UsedBy == nil && x.Values != nil && s.Now().Before(x.ExpiresAt) {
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

// RenderPurge counts what PurgeRenders did.
type RenderPurge struct {
	// Cleared is the number of unused renders whose text and values were
	// cleared because they expired.
	Cleared int64
	// Deleted is the number of renders deleted RenderGrace after they
	// expired.
	Deleted int64
	// Erased is the number of evidence rows cleared and renders deleted of
	// customers who are erased (normally none: EraseCustomer does it).
	Erased int64
	// Held is the number of evidence rows of such customers that their
	// hold keeps (marked held instead of cleared).
	Held int64
}

// PurgeRenders is the hourly clean-up of renders. It clears the text and
// values of unused renders that have expired, keeping the row as a marker so
// a late use is refused as expired, and deletes every render RenderGrace
// after it expired, used or not: the evidence of a used one is in
// event_evidence. It also erases what EraseCustomer would have of customers
// erased in the last 7 days, in case one was erased by a server that did not
// know about renders: an older version during a rolling upgrade, which takes
// minutes, not days. Evidence whose hold has not ended is kept and marked
// held instead (see EraseCustomer). Customers erased earlier are not looked
// at again.
func (s *Store) PurgeRenders(ctx context.Context, q Q) (RenderPurge, error) {
	var p RenderPurge
	now := s.Now()
	// least(): the database clock decides that a render has expired (see
	// oc_guard_render), so a server clock ahead of it clears nothing early.
	tag, err := q.Exec(ctx, `UPDATE document_renders SET rendered_html = NULL, placeholder_values = NULL,
		idem_scope = NULL, idem_key = NULL, request_hash = NULL
		WHERE used_by_event_id IS NULL AND rendered_html IS NOT NULL AND expires_at <= least($1::timestamptz, now())`, now)
	if err != nil {
		return p, err
	}
	p.Cleared = tag.RowsAffected()
	tag, err = q.Exec(ctx, `DELETE FROM document_renders WHERE expires_at < $1`, now.Add(-RenderGrace))
	if err != nil {
		return p, err
	}
	p.Deleted = tag.RowsAffected()
	// Evidence whose hold has not ended is kept (marked held, without a
	// lookup: the customer's id is already gone); the rest is cleared.
	tag, err = q.Exec(ctx, `UPDATE event_evidence v SET customer_erased_at = c.erased_at
		FROM customers c JOIN consent_events e ON e.customer_id = c.id
		WHERE c.erased_at > now() - interval '7 days' AND c.salt IS NULL AND e.id = v.event_id AND v.erased_at IS NULL
		  AND v.customer_erased_at IS NULL AND v.retain_until > now()`)
	if err != nil {
		return p, err
	}
	p.Held = tag.RowsAffected()
	tag, err = q.Exec(ctx, `UPDATE event_evidence v SET render_key = NULL, rendered_html = NULL, placeholder_values = NULL, erased_at = now()
		FROM customers c JOIN consent_events e ON e.customer_id = c.id
		WHERE c.erased_at > now() - interval '7 days' AND c.salt IS NULL AND e.id = v.event_id AND v.erased_at IS NULL
		  AND v.customer_erased_at IS NULL AND (v.retain_until IS NULL OR v.retain_until <= now())`)
	if err != nil {
		return p, err
	}
	p.Erased = tag.RowsAffected()
	tag, err = q.Exec(ctx, `DELETE FROM document_renders r USING customers c
		WHERE c.id = r.customer_id AND c.erased_at > now() - interval '7 days'`)
	if err != nil {
		return p, err
	}
	p.Erased += tag.RowsAffected()
	tag, err = q.Exec(ctx, `DELETE FROM document_renders r USING consent_events e, customers c
		WHERE e.id = r.used_by_event_id AND c.id = e.customer_id AND c.erased_at > now() - interval '7 days'`)
	if err != nil {
		return p, err
	}
	p.Erased += tag.RowsAffected()
	return p, nil
}

// ClientRenders is what the caps on a customer's client renders look at:
// the renders the customer's client tokens made in the last 24 hours, and
// those of them still unused and unexpired, each with the time the oldest
// one stops counting.
type ClientRenders struct {
	Day        int
	DayFreeAt  time.Time
	Live       int
	LiveFreeAt time.Time
}

// CountClientRenders counts a customer's client renders for the caps. A
// render expires RenderTTL after it was made, so every live one is also one
// of the day's.
func (s *Store) CountClientRenders(ctx context.Context, q Q, customerID uuid.UUID) (ClientRenders, error) {
	var c ClientRenders
	var dayOldest, liveFirst *time.Time
	now := s.Now()
	err := q.QueryRow(ctx, `SELECT count(*), min(created_at),
		count(*) FILTER (WHERE used_by_event_id IS NULL AND expires_at > $2),
		min(expires_at) FILTER (WHERE used_by_event_id IS NULL AND expires_at > $2)
		FROM document_renders WHERE customer_id = $1 AND source = 'client' AND created_at > $3`,
		customerID, now, now.Add(-24*time.Hour)).Scan(&c.Day, &dayOldest, &c.Live, &liveFirst)
	if dayOldest != nil {
		c.DayFreeAt = dayOldest.Add(24 * time.Hour)
	}
	if liveFirst != nil {
		c.LiveFreeAt = *liveFirst
	}
	return c, err
}

// Evidence is the stored evidence of a decision recorded with a render.
type Evidence struct {
	EventID   uuid.UUID
	VersionID uuid.UUID
	Language  string
	// RenderKey, HTML and Values are empty once erased.
	RenderKey []byte
	HTML      string
	Values    []byte
	ErasedAt  *time.Time
	// RetainUntil and HoldBasis are the hold frozen when the decision was
	// recorded (nil for none); CustomerErasedAt is set when the customer
	// was erased while it ran.
	RetainUntil      *time.Time
	HoldBasis        *string
	CustomerErasedAt *time.Time
}

// EvidenceOf reads the evidence rows of the given events, as stored.
func (s *Store) EvidenceOf(ctx context.Context, q Q, eventIDs []uuid.UUID) (map[uuid.UUID]Evidence, error) {
	rows, err := q.Query(ctx, `SELECT event_id, version_id, language, render_key, coalesce(rendered_html, ''),
		coalesce(placeholder_values::text, ''), erased_at, retain_until, hold_basis, customer_erased_at
		FROM event_evidence WHERE event_id = ANY($1)`, eventIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]Evidence{}
	for rows.Next() {
		var ev Evidence
		var vals string
		if err := rows.Scan(&ev.EventID, &ev.VersionID, &ev.Language, &ev.RenderKey, &ev.HTML, &vals, &ev.ErasedAt,
			&ev.RetainUntil, &ev.HoldBasis, &ev.CustomerErasedAt); err != nil {
			return nil, err
		}
		if vals != "" {
			ev.Values = []byte(vals)
		}
		out[ev.EventID] = ev
	}
	return out, rows.Err()
}

// useRender copies a stored render into the event's evidence and marks it
// used, inside the recording transaction. The copy is made by the database
// from the stored row, and only if the row still holds the text and values
// the event's hashes were computed from (u, read under the caller's row
// lock): the evidence is the text that was returned, never a second fill.
func useRender(ctx context.Context, tx pgx.Tx, e Event, u *RenderUse, key []byte) error {
	// The hold is the document's retention at this moment, counted from the
	// decision, and is frozen on the row: a later change of the setting does
	// not reach it.
	tag, err := tx.Exec(ctx, `INSERT INTO event_evidence (event_id, version_id, language, render_key, rendered_html, placeholder_values, recorded_at,
		retain_until, hold_basis)
		SELECT $1, r.version_id, r.language, $2, r.rendered_html, r.placeholder_values, $3,
			CASE WHEN d.evidence_retention_years > 0 THEN $3::timestamptz + make_interval(years => d.evidence_retention_years) END,
			CASE WHEN d.evidence_retention_years > 0 THEN d.evidence_retention_basis END
		FROM document_renders r JOIN documents d ON d.id = r.document_id
		WHERE r.render_id = $4 AND r.workspace_id = $5 AND r.mode = $6 AND r.version_id = $7 AND r.language = $8
		  AND r.used_by_event_id IS NULL AND r.rendered_sha256 = $9 AND r.placeholder_values = $10::text::jsonb`,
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
