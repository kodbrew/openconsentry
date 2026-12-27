package store

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// DefaultEvidenceRetentionYears is the retention of a new document.
const DefaultEvidenceRetentionYears = 10

// DefaultEvidenceRetentionBasis is the basis of the default retention, and
// of existing documents when retention was introduced.
const DefaultEvidenceRetentionBasis = "Evidence of the decision"

// ExtendedHoldBasis is the basis an extension gives evidence that had no
// hold: every hold has a basis.
const ExtendedHoldBasis = "Hold extended through the API"

// MaxEvidenceRetentionYears bounds a document's retention and how far an
// extension may reach.
const MaxEvidenceRetentionYears = 100

// EvidenceRetention is how long the evidence of a decision on a document
// (the filled-in text, the values and the render key) is kept after its
// customer is erased, counted from the decision, and the basis for keeping
// it, which a retention always has. Years 0 is none (no basis): an erasure
// clears the evidence at once. In JSON it is "none" or {"years", "basis"}.
type EvidenceRetention struct {
	Years int
	Basis string
}

// MarshalJSON writes "none" or {"years", "basis"}.
func (r EvidenceRetention) MarshalJSON() ([]byte, error) {
	if r.Years == 0 {
		return []byte(`"none"`), nil
	}
	return json.Marshal(struct {
		Years int    `json:"years"`
		Basis string `json:"basis"`
	}{r.Years, r.Basis})
}

// UnmarshalJSON reads "none" or {"years", "basis"}; Validate checks it.
func (r *EvidenceRetention) UnmarshalJSON(b []byte) error {
	if string(bytes.TrimSpace(b)) == `"none"` {
		*r = EvidenceRetention{}
		return nil
	}
	var o struct {
		Years *int   `json:"years"`
		Basis string `json:"basis"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&o); err != nil || o.Years == nil {
		return apperr.Invalid(`evidence_retention must be "none" or {"years": 1-100, "basis": "why it is kept"}`)
	}
	if *o.Years < 1 {
		return apperr.Invalid(`evidence_retention years must be 1-100; use "none" for no retention`)
	}
	*r = EvidenceRetention{Years: *o.Years, Basis: o.Basis}
	return nil
}

// normalize trims the basis and checks the setting.
func (r *EvidenceRetention) normalize() error {
	r.Basis = strings.TrimSpace(r.Basis)
	if r.Years < 0 || r.Years > MaxEvidenceRetentionYears {
		return apperr.Invalid("evidence_retention years must be 1-100")
	}
	if r.Years == 0 {
		r.Basis = ""
	}
	if r.Years > 0 && r.Basis == "" {
		return apperr.Invalid("evidence_retention needs a basis: why the evidence is kept")
	}
	if utf8.RuneCountInString(r.Basis) > 200 || !utf8.ValidString(r.Basis) {
		return apperr.Invalid("evidence_retention basis must be valid text of at most 200 characters")
	}
	for _, c := range r.Basis {
		if c < 0x20 || c == 0x7f {
			return apperr.Invalid("evidence_retention basis contains control characters")
		}
	}
	return nil
}

// evidenceLookupKey derives the key of erased customers' evidence lookups
// for one workspace and mode from the server's tombstone key, under its own
// label, so a lookup and a tombstone of the same id are unrelated.
func (s *Store) evidenceLookupKey(workspaceID uuid.UUID, mode Mode) ([]byte, error) {
	if len(s.TombstoneKey) < MinTombstoneKeyLength {
		return nil, ErrNoTombstoneKey
	}
	m := hmac.New(sha256.New, s.TombstoneKey)
	m.Write([]byte("openconsentry.evidence-lookup.v1\x00" + workspaceID.String() + "\x00" + string(mode)))
	return m.Sum(nil), nil
}

// EvidenceLookup is the subject_lookup of a customer id: HMAC-SHA256 of the
// id under the workspace's derived lookup key. It is stored on the evidence
// a hold keeps after the customer is erased, and holds nothing else about
// the customer.
func (s *Store) EvidenceLookup(workspaceID uuid.UUID, mode Mode, externalID string) ([]byte, error) {
	k, err := s.evidenceLookupKey(workspaceID, mode)
	if err != nil {
		return nil, err
	}
	return PersonalHash(k, externalID), nil
}

// holdEvidence keeps the evidence of a customer's decisions whose hold has
// not ended, as the customer is erased (inside EraseCustomer, after the
// customer row is marked erased): customer_erased_at and subject_lookup are
// set, the text, values and key stay. It returns the number of rows kept.
// Without a tombstone key no lookup can be made, and the erasure fails.
func (s *Store) holdEvidence(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, customerID uuid.UUID, externalID string) (int64, error) {
	// Lock the rows first, in the order ExtendEvidence locks them, so an
	// extension running alongside is either seen or waits for the erasure.
	var held int64
	if err := q.QueryRow(ctx, `WITH locked AS (
			SELECT v.retain_until FROM event_evidence v JOIN consent_events e ON e.id = v.event_id
			WHERE e.customer_id = $1 AND v.erased_at IS NULL ORDER BY v.event_id FOR UPDATE OF v)
		SELECT count(*) FILTER (WHERE retain_until > now()) FROM locked`, customerID).Scan(&held); err != nil || held == 0 {
		return 0, err
	}
	lookup, err := s.EvidenceLookup(workspaceID, mode, externalID)
	if err != nil {
		return 0, err
	}
	tag, err := q.Exec(ctx, `UPDATE event_evidence v SET customer_erased_at = now(), subject_lookup = $2
		FROM consent_events e WHERE e.id = v.event_id AND e.customer_id = $1 AND v.erased_at IS NULL AND v.retain_until > now()`,
		customerID, lookup)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// CustomerEvidence is one decision's stored evidence, as GET /v1/evidence
// returns it. Everything comes from event_evidence and the event; the text
// is never filled in again.
type CustomerEvidence struct {
	EventID       uuid.UUID `json:"event_id"`
	Seq           int64     `json:"seq"`
	Document      string    `json:"document"`
	VersionID     uuid.UUID `json:"version_id"`
	VersionNumber int       `json:"version"`
	Language      string    `json:"language"`
	Action        string    `json:"action"`
	RecordedAt    time.Time `json:"recorded_at"`
	RenderedHTML  string    `json:"rendered_html"`
	// RenderedSHA256 is the lowercase hex SHA-256 of RenderedHTML, as a
	// render's rendered_sha256.
	RenderedSHA256    string          `json:"rendered_sha256"`
	PlaceholderValues json.RawMessage `json:"placeholder_values"`
	RetainUntil       *time.Time      `json:"retain_until"`
	RetentionBasis    *string         `json:"retention_basis"`
	// CustomerErasedAt is set when the customer was erased and the evidence
	// is kept by its hold.
	CustomerErasedAt *time.Time `json:"customer_erased_at"`
}

// customerEvidenceCols are the columns of a CustomerEvidence, of consent_events e and
// event_evidence v, as scanCustomerEvidence reads them; customer_erased_at follows.
const customerEvidenceCols = `e.id, e.seq, e.document_key, v.version_id, e.version_number, v.language, e.action, e.recorded_at,
	v.rendered_html, encode(sha256(convert_to(v.rendered_html, 'UTF8')), 'hex'), v.placeholder_values::text,
	v.retain_until, v.hold_basis`

func scanCustomerEvidence(r pgx.Row) (CustomerEvidence, error) {
	var x CustomerEvidence
	var vals string
	err := r.Scan(&x.EventID, &x.Seq, &x.Document, &x.VersionID, &x.VersionNumber, &x.Language, &x.Action, &x.RecordedAt,
		&x.RenderedHTML, &x.RenderedSHA256, &vals, &x.RetainUntil, &x.RetentionBasis, &x.CustomerErasedAt)
	x.PlaceholderValues = json.RawMessage(vals)
	return x, err
}

// EvidenceOfEvent returns the stored evidence of one decision of a workspace
// and mode, also after its customer was erased while a hold keeps it. An
// event that is unknown here, has no evidence, or whose evidence is erased is
// 404 evidence_not_found. It needs no tombstone key: the event id finds it.
//
// Whether the customer was erased is asked of the customer: a server older
// than the evidence table, still running during an upgrade, erases without
// marking the evidence, which the hourly job makes up for. Until then the
// answer is the one it will be: kept while its hold runs, else gone.
func (s *Store) EvidenceOfEvent(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, eventID uuid.UUID) (CustomerEvidence, error) {
	x, err := scanCustomerEvidence(q.QueryRow(ctx, `SELECT `+customerEvidenceCols+`, coalesce(v.customer_erased_at, c.erased_at)
		FROM event_evidence v JOIN consent_events e ON e.id = v.event_id JOIN customers c ON c.id = e.customer_id
		WHERE v.event_id = $1 AND e.workspace_id = $2 AND e.mode = $3 AND v.erased_at IS NULL
		AND (c.erased_at IS NULL OR v.retain_until > now())`, eventID, workspaceID, mode))
	if errors.Is(err, pgx.ErrNoRows) {
		return CustomerEvidence{}, ErrEvidenceNotFound()
	}
	return x, err
}

// ErrEvidenceNotFound is the answer about an event without evidence here.
func ErrEvidenceNotFound() error {
	return apperr.New(http.StatusNotFound, "evidence_not_found", "no evidence for this event in this workspace and mode")
}

// MaxEvidencePage bounds a page of CustomerEvidenceOf.
const MaxEvidencePage = 100

// CustomerEvidenceOf finds the evidence of a customer id in a workspace and
// mode, newest first: that of the customer with this id now, and that kept
// by a hold of customers with this id who were erased (by subject_lookup).
// Erased evidence has no text left and is not returned. before, when not 0,
// returns only events with a lower seq (the seq of the last entry of the
// previous page).
func (s *Store) CustomerEvidenceOf(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, externalID string, before int64, limit int) ([]CustomerEvidence, bool, error) {
	if err := ValidExternalID(externalID); err != nil {
		return nil, false, err
	}
	if limit <= 0 || limit > MaxEvidencePage {
		limit = 50
	}
	lookup, err := s.EvidenceLookup(workspaceID, mode, externalID)
	if err != nil {
		return nil, false, err
	}
	if before <= 0 {
		before = 1<<63 - 1
	}
	rows, err := q.Query(ctx, `SELECT * FROM (
		SELECT `+customerEvidenceCols+`, v.customer_erased_at FROM customers c JOIN consent_events e ON e.customer_id = c.id JOIN event_evidence v ON v.event_id = e.id
		WHERE c.workspace_id = $1 AND c.mode = $2 AND c.external_id = $3 AND e.seq < $5 AND v.erased_at IS NULL
		UNION ALL
		SELECT `+customerEvidenceCols+`, v.customer_erased_at FROM event_evidence v JOIN consent_events e ON e.id = v.event_id
		WHERE v.subject_lookup = $4 AND e.workspace_id = $1 AND e.mode = $2 AND e.seq < $5 AND v.erased_at IS NULL
	) x ORDER BY seq DESC LIMIT $6`, workspaceID, mode, externalID, lookup, before, limit+1)
	if err != nil {
		return nil, false, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (CustomerEvidence, error) { return scanCustomerEvidence(r) })
	if err != nil {
		return nil, false, err
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	return out, more, nil
}

// MaxEvidenceExtend bounds the events of one extension.
const MaxEvidenceExtend = 100

// EvidenceHold is an event's retain_until after an extension.
type EvidenceHold struct {
	EventID     uuid.UUID `json:"event_id"`
	RetainUntil time.Time `json:"retain_until"`
}

// ExtendEvidence moves the hold of the evidence of the given events of a
// workspace and mode to until, when that is later than it is: a hold is
// never shortened. Every event must have evidence that is not erased, or
// nothing changes: 404 evidence_not_found (with details.missing) or 409
// evidence_erased (with details.erased). It returns each event's hold.
func (s *Store) ExtendEvidence(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, mode Mode, ids []uuid.UUID, until time.Time) ([]EvidenceHold, error) {
	now := s.Now()
	if len(ids) == 0 || len(ids) > MaxEvidenceExtend {
		return nil, apperr.Invalid("event_ids must have 1-%d events", MaxEvidenceExtend)
	}
	if !until.After(now) {
		return nil, apperr.Invalid("retain_until must be in the future")
	}
	if until.After(now.AddDate(MaxEvidenceRetentionYears, 0, 0)) {
		return nil, apperr.Invalid("retain_until must be at most %d years from now", MaxEvidenceRetentionYears)
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if seen[id] {
			return nil, apperr.Invalid("event_ids lists %s twice", id)
		}
		seen[id] = true
	}
	// Lock in id order, so concurrent extensions of overlapping sets do not
	// deadlock.
	rows, err := tx.Query(ctx, `SELECT v.event_id, v.erased_at IS NOT NULL,
		v.customer_erased_at IS NOT NULL AND v.retain_until <= now()
		FROM event_evidence v JOIN consent_events e ON e.id = v.event_id
		WHERE v.event_id = ANY($1) AND e.workspace_id = $2 AND e.mode = $3 ORDER BY v.event_id FOR UPDATE OF v`, ids, workspaceID, mode)
	if err != nil {
		return nil, err
	}
	found := map[uuid.UUID]bool{}
	var erased, ended []string
	for rows.Next() {
		var id uuid.UUID
		var gone, over bool
		if err := rows.Scan(&id, &gone, &over); err != nil {
			rows.Close()
			return nil, err
		}
		found[id] = true
		switch {
		case gone:
			erased = append(erased, id.String())
		case over:
			ended = append(ended, id.String())
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var missing []string
	for _, id := range ids {
		if !found[id] {
			missing = append(missing, id.String())
		}
	}
	if len(missing) > 0 {
		return nil, apperr.New(http.StatusNotFound, "evidence_not_found", "no evidence for %d of the events in this workspace and mode", len(missing)).
			With("missing", missing)
	}
	if len(erased) > 0 {
		return nil, apperr.Conflict("evidence_erased", "the evidence of some events is already erased").With("erased", erased)
	}
	// The hold of an erased customer's evidence ended: the evidence is due
	// for erasure, and only waits for the hourly job.
	if len(ended) > 0 {
		return nil, apperr.Conflict("evidence_hold_ended",
			"the hold of some events' evidence has ended after their customer was erased; it can no longer be extended").With("ended", ended)
	}
	if _, err := tx.Exec(ctx, `UPDATE event_evidence SET retain_until = $2,
		hold_basis = CASE WHEN retain_until IS NULL THEN $3 ELSE hold_basis END
		WHERE event_id = ANY($1) AND (retain_until IS NULL OR retain_until < $2)`, ids, until, ExtendedHoldBasis); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT event_id, retain_until FROM event_evidence WHERE event_id = ANY($1) ORDER BY event_id`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[EvidenceHold])
}

// EvidenceRetentionBatch is how many rows ApplyEvidenceRetention clears in
// one statement.
const EvidenceRetentionBatch = 500

// EvidenceRetentionRun is what ApplyEvidenceRetention did.
type EvidenceRetentionRun struct {
	// Erased is the number of evidence rows cleared.
	Erased int64
	// Failed lists the rows that could not be cleared, with the reason;
	// the others were cleared all the same.
	Failed []EvidenceRetentionFailure
}

// EvidenceRetentionFailure is a row ApplyEvidenceRetention could not clear.
type EvidenceRetentionFailure struct {
	EventID uuid.UUID
	Err     error
}

// refused reports whether err is the database refusing a change (the evidence
// trigger or a check), not a failure to reach it.
func refused(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "42501" || pg.Code == "23514")
}

// ApplyEvidenceRetention is the hourly end of holds: the evidence kept for
// erased customers whose retain_until has passed (by the database clock) is
// cleared, as an erasure without a hold would have cleared it. It works in
// batches of EvidenceRetentionBatch rows in event_id order, each in its own
// statement. When a batch is refused, its rows are cleared one by one, and
// the rows refused are reported in Failed instead of stopping the rest.
func (s *Store) ApplyEvidenceRetention(ctx context.Context, q Q) (EvidenceRetentionRun, error) {
	var run EvidenceRetentionRun
	const clear = `UPDATE event_evidence SET render_key = NULL, rendered_html = NULL, placeholder_values = NULL,
		subject_lookup = NULL, erased_at = now()
		WHERE event_id = ANY($1) AND customer_erased_at IS NOT NULL AND erased_at IS NULL AND retain_until <= now()`
	after := uuid.Nil
	for {
		rows, err := q.Query(ctx, `SELECT event_id FROM event_evidence
			WHERE customer_erased_at IS NOT NULL AND erased_at IS NULL AND retain_until <= now() AND event_id > $1
			ORDER BY event_id LIMIT $2`, after, EvidenceRetentionBatch)
		if err != nil {
			return run, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil || len(ids) == 0 {
			return run, err
		}
		after = ids[len(ids)-1]
		tag, err := q.Exec(ctx, clear, ids)
		if err == nil {
			run.Erased += tag.RowsAffected()
		} else {
			if ctx.Err() != nil || !refused(err) {
				return run, err // the database is unavailable, say: try the whole run again next hour
			}
			for _, id := range ids {
				tag, err := q.Exec(ctx, clear, []uuid.UUID{id})
				if err != nil {
					if ctx.Err() != nil {
						return run, err
					}
					run.Failed = append(run.Failed, EvidenceRetentionFailure{EventID: id, Err: err})
					continue
				}
				run.Erased += tag.RowsAffected()
			}
		}
		if len(ids) < EvidenceRetentionBatch {
			return run, nil
		}
	}
}
