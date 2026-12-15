package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Event is one stored consent decision.
type Event struct {
	ID             uuid.UUID `json:"id"`
	WorkspaceID    uuid.UUID `json:"workspace_id"`
	Mode           Mode      `json:"mode"`
	Seq            int64     `json:"seq"`
	CustomerID     uuid.UUID `json:"customer_id"`
	ExternalID     string    `json:"customer"`
	DocumentID     uuid.UUID `json:"document_id"`
	DocumentKey    string    `json:"document"`
	VersionID      uuid.UUID `json:"version_id"`
	VersionNumber  int       `json:"version"`
	Language       string    `json:"language"`
	SHA256         string    `json:"sha256"`
	Action         string    `json:"action"`
	GateKey        string    `json:"gate"`
	Source         string    `json:"source"`
	IP             string    `json:"ip"`
	UserAgent      string    `json:"user_agent"`
	Metadata       string    `json:"-"`
	IdempotencyKey string    `json:"-"`
	OccurredAt     time.Time `json:"occurred_at"`
	RecordedAt     time.Time `json:"recorded_at"`
	PrevHash       string    `json:"prev_hash"`
	Hash           string    `json:"hash"`
	Canonical      string    `json:"canonical"`
}

// MetadataJSON exposes metadata as raw JSON.
func (e Event) MarshalJSON() ([]byte, error) {
	type alias Event
	md := json.RawMessage(e.Metadata)
	if len(md) == 0 {
		md = json.RawMessage(`{}`)
	}
	return json.Marshal(struct {
		alias
		Metadata json.RawMessage `json:"metadata"`
	}{alias(e), md})
}

// NewEvent is the input to AppendEvents.
type NewEvent struct {
	Customer       Customer
	DocumentID     uuid.UUID
	DocumentKey    string
	VersionID      uuid.UUID
	VersionNumber  int
	Language       string
	SHA256         []byte
	Action         string
	GateKey        string
	Source         string
	IP             string
	UserAgent      string
	Metadata       string
	IdempotencyKey string
	OccurredAt     time.Time // zero means now
}

// canonicalV1 fixes field order for hashing. Do not reorder.
type canonicalV1 struct {
	V          int    `json:"v"`
	ID         string `json:"id"`
	Workspace  string `json:"workspace"`
	Mode       string `json:"mode"`
	Seq        int64  `json:"seq"`
	Customer   string `json:"customer"`
	CustomerID string `json:"customer_id"`
	Document   string `json:"document"`
	DocumentID string `json:"document_id"`
	VersionID  string `json:"version_id"`
	Version    int    `json:"version"`
	Language   string `json:"language"`
	SHA256     string `json:"sha256"`
	Action     string `json:"action"`
	Gate       string `json:"gate"`
	Source     string `json:"source"`
	IP         string `json:"ip"`
	UserAgent  string `json:"user_agent"`
	Metadata   string `json:"metadata"`
	OccurredAt string `json:"occurred_at"`
	RecordedAt string `json:"recorded_at"`
	PrevHash   string `json:"prev_hash"`
}

const tsLayout = "2006-01-02T15:04:05.000000Z"

// Canonical returns the bytes hashed for an event.
func Canonical(e Event) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(canonicalV1{
		V: 1, ID: e.ID.String(), Workspace: e.WorkspaceID.String(), Mode: string(e.Mode), Seq: e.Seq,
		Customer: e.ExternalID, CustomerID: e.CustomerID.String(), Document: e.DocumentKey, DocumentID: e.DocumentID.String(),
		VersionID: e.VersionID.String(), Version: e.VersionNumber, Language: e.Language, SHA256: e.SHA256,
		Action: e.Action, Gate: e.GateKey, Source: e.Source, IP: e.IP, UserAgent: e.UserAgent, Metadata: e.Metadata,
		OccurredAt: e.OccurredAt.UTC().Format(tsLayout), RecordedAt: e.RecordedAt.UTC().Format(tsLayout), PrevHash: e.PrevHash,
	})
	return bytes.TrimRight(buf.Bytes(), "\n")
}

var zeroHash = make([]byte, 32)

// AppendEvents appends events to the workspace/mode chain inside tx and updates customer state.
func (s *Store) AppendEvents(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, mode Mode, in []NewEvent) ([]Event, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO chain_heads (workspace_id, mode, seq, hash) VALUES ($1, $2, 0, $3)
		ON CONFLICT DO NOTHING`, workspaceID, mode, zeroHash); err != nil {
		return nil, err
	}
	var seq int64
	var prev []byte
	if err := tx.QueryRow(ctx, `SELECT seq, hash FROM chain_heads WHERE workspace_id = $1 AND mode = $2 FOR UPDATE`,
		workspaceID, mode).Scan(&seq, &prev); err != nil {
		return nil, err
	}
	now := s.Now()
	out := make([]Event, 0, len(in))
	for _, n := range in {
		if n.Customer.WorkspaceID != workspaceID || n.Customer.Mode != mode {
			return nil, fmt.Errorf("customer does not belong to chain")
		}
		seq++
		occ := n.OccurredAt
		if occ.IsZero() {
			occ = now
		}
		md := n.Metadata
		if md == "" {
			md = "{}"
		}
		e := Event{
			ID: uuid.Must(uuid.NewV7()), WorkspaceID: workspaceID, Mode: mode, Seq: seq,
			CustomerID: n.Customer.ID, ExternalID: n.Customer.ExternalID, DocumentID: n.DocumentID, DocumentKey: n.DocumentKey,
			VersionID: n.VersionID, VersionNumber: n.VersionNumber, Language: n.Language, SHA256: hex.EncodeToString(n.SHA256),
			Action: n.Action, GateKey: n.GateKey, Source: n.Source, IP: n.IP, UserAgent: n.UserAgent, Metadata: md,
			IdempotencyKey: n.IdempotencyKey,
			OccurredAt: occ.UTC().Truncate(time.Microsecond), RecordedAt: now, PrevHash: hex.EncodeToString(prev),
		}
		canon := Canonical(e)
		h := sha256.Sum256(canon)
		e.Hash = hex.EncodeToString(h[:])
		e.Canonical = string(canon)
		if _, err := tx.Exec(ctx, `INSERT INTO consent_events (id, workspace_id, mode, seq, customer_id, external_id,
			document_id, document_key, version_id, version_number, language, sha256, action, gate_key, source, ip, user_agent,
			metadata, idempotency_key, occurred_at, recorded_at, prev_hash, hash, canonical)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24)`,
			e.ID, workspaceID, mode, seq, e.CustomerID, e.ExternalID, e.DocumentID, e.DocumentKey, e.VersionID, e.VersionNumber,
			e.Language, n.SHA256, e.Action, e.GateKey, e.Source, e.IP, e.UserAgent, e.Metadata, e.IdempotencyKey,
			e.OccurredAt, e.RecordedAt, prev, h[:], e.Canonical); err != nil {
			return nil, err
		}
		// Imported history may be older than what we already know; keep the newest decision.
		if _, err := tx.Exec(ctx, `INSERT INTO customer_documents (customer_id, document_id, event_id, action, version_id, version_number, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (customer_id, document_id) DO UPDATE SET event_id = EXCLUDED.event_id, action = EXCLUDED.action,
				version_id = EXCLUDED.version_id, version_number = EXCLUDED.version_number, updated_at = EXCLUDED.updated_at
			WHERE customer_documents.updated_at <= EXCLUDED.updated_at`,
			e.CustomerID, e.DocumentID, e.ID, e.Action, e.VersionID, e.VersionNumber, e.OccurredAt); err != nil {
			return nil, err
		}
		prev = h[:]
		out = append(out, e)
	}
	if _, err := tx.Exec(ctx, `UPDATE chain_heads SET seq = $3, hash = $4 WHERE workspace_id = $1 AND mode = $2`,
		workspaceID, mode, seq, prev); err != nil {
		return nil, err
	}
	return out, nil
}

const eventCols = `id, workspace_id, mode, seq, customer_id, external_id, document_id, document_key, version_id,
	version_number, language, encode(sha256, 'hex'), action, gate_key, source, ip, user_agent, metadata, idempotency_key,
	occurred_at, recorded_at, encode(prev_hash, 'hex'), encode(hash, 'hex'), canonical`

func scanEvent(r pgx.Row) (Event, error) {
	var e Event
	err := r.Scan(&e.ID, &e.WorkspaceID, &e.Mode, &e.Seq, &e.CustomerID, &e.ExternalID, &e.DocumentID, &e.DocumentKey,
		&e.VersionID, &e.VersionNumber, &e.Language, &e.SHA256, &e.Action, &e.GateKey, &e.Source, &e.IP, &e.UserAgent,
		&e.Metadata, &e.IdempotencyKey, &e.OccurredAt, &e.RecordedAt, &e.PrevHash, &e.Hash, &e.Canonical)
	return e, err
}

// EventsByIDs loads events in the given order.
func (s *Store) EventsByIDs(ctx context.Context, q Q, workspaceID uuid.UUID, ids []uuid.UUID) ([]Event, error) {
	rows, err := q.Query(ctx, `SELECT `+eventCols+` FROM consent_events WHERE workspace_id = $1 AND id = ANY($2) ORDER BY seq`, workspaceID, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Event, error) { return scanEvent(r) })
}

// EventByID loads one event of a workspace.
func (s *Store) EventByID(ctx context.Context, q Q, workspaceID, id uuid.UUID) (Event, error) {
	e, err := scanEvent(q.QueryRow(ctx, `SELECT `+eventCols+` FROM consent_events WHERE workspace_id = $1 AND id = $2`, workspaceID, id))
	return e, notFound(err, "event")
}

// EventFilter narrows an event list.
type EventFilter struct {
	Mode       Mode
	CustomerID *uuid.UUID
	DocumentID *uuid.UUID
	Action     string
	BeforeSeq  int64
	Limit      int
}

// ListEvents returns events newest first.
func (s *Store) ListEvents(ctx context.Context, q Q, workspaceID uuid.UUID, f EventFilter) ([]Event, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 50
	}
	if f.BeforeSeq <= 0 {
		f.BeforeSeq = 1 << 62
	}
	rows, err := q.Query(ctx, `SELECT `+eventCols+` FROM consent_events
		WHERE workspace_id = $1 AND mode = $2 AND seq < $3
		  AND ($4::uuid IS NULL OR customer_id = $4) AND ($5::uuid IS NULL OR document_id = $5)
		  AND ($6 = '' OR action = $6)
		ORDER BY seq DESC LIMIT $7`, workspaceID, f.Mode, f.BeforeSeq, f.CustomerID, f.DocumentID, f.Action, f.Limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Event, error) { return scanEvent(r) })
}

// CustomerEvents returns all events of a customer in chain order.
func (s *Store) CustomerEvents(ctx context.Context, q Q, workspaceID, customerID uuid.UUID) ([]Event, error) {
	rows, err := q.Query(ctx, `SELECT `+eventCols+` FROM consent_events WHERE workspace_id = $1 AND customer_id = $2 ORDER BY seq`,
		workspaceID, customerID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Event, error) { return scanEvent(r) })
}

// IdempotentResult is a stored consent request result.
type IdempotentResult struct {
	RequestHash []byte
	EventIDs    []uuid.UUID
}

// LookupRequest returns a previous result for an idempotency key, if any.
func (s *Store) LookupRequest(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, key string) (*IdempotentResult, error) {
	var r IdempotentResult
	err := q.QueryRow(ctx, `SELECT request_hash, event_ids FROM consent_requests WHERE workspace_id = $1 AND mode = $2 AND idempotency_key = $3`,
		workspaceID, mode, key).Scan(&r.RequestHash, &r.EventIDs)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &r, err
}

// SaveRequest stores an idempotent request result.
func (s *Store) SaveRequest(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, key string, hash []byte, ids []uuid.UUID) error {
	_, err := q.Exec(ctx, `INSERT INTO consent_requests (workspace_id, mode, idempotency_key, request_hash, event_ids) VALUES ($1, $2, $3, $4, $5)`,
		workspaceID, mode, key, hash, ids)
	return err
}

// LockIdempotencyKey serialises requests sharing a key until the transaction ends.
func (s *Store) LockIdempotencyKey(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, mode Mode, key string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, workspaceID.String()+"|"+string(mode)+"|"+key)
	return err
}

// ChainReport is the result of verifying a chain.
type ChainReport struct {
	Mode      Mode   `json:"mode"`
	Events    int64  `json:"events"`
	HeadSeq   int64  `json:"head_seq"`
	HeadHash  string `json:"head_hash"`
	OK        bool   `json:"ok"`
	FirstBad  int64  `json:"first_bad_seq,omitempty"`
	Problem   string `json:"problem,omitempty"`
	CheckedAt string `json:"checked_at"`
}

// VerifyChain recomputes every hash of a workspace/mode chain in one snapshot.
func (s *Store) VerifyChain(ctx context.Context, workspaceID uuid.UUID, mode Mode) (ChainReport, error) {
	rep := ChainReport{Mode: mode, CheckedAt: s.Now().Format(time.RFC3339)}
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var headSeq int64
		var headHash []byte
		err := tx.QueryRow(ctx, `SELECT seq, hash FROM chain_heads WHERE workspace_id = $1 AND mode = $2`, workspaceID, mode).Scan(&headSeq, &headHash)
		if err == pgx.ErrNoRows {
			headHash = zeroHash
		} else if err != nil {
			return err
		}
		rep.HeadSeq = headSeq
		rep.HeadHash = hex.EncodeToString(headHash)
		rows, err := tx.Query(ctx, `SELECT `+eventCols+` FROM consent_events WHERE workspace_id = $1 AND mode = $2 ORDER BY seq`, workspaceID, mode)
		if err != nil {
			return err
		}
		defer rows.Close()
		prev := hex.EncodeToString(zeroHash)
		var n int64
		fail := func(seq int64, p string) {
			if rep.Problem == "" {
				rep.FirstBad, rep.Problem = seq, p
			}
		}
		for rows.Next() {
			e, err := scanEvent(rows)
			if err != nil {
				return err
			}
			n++
			if e.Seq != n {
				fail(e.Seq, "sequence gap")
			}
			if e.PrevHash != prev {
				fail(e.Seq, "previous hash does not match")
			}
			canon := Canonical(e)
			if string(canon) != e.Canonical {
				fail(e.Seq, "stored fields do not match canonical form")
			}
			h := sha256.Sum256([]byte(e.Canonical))
			if hex.EncodeToString(h[:]) != e.Hash {
				fail(e.Seq, "hash does not match")
			}
			prev = e.Hash
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rep.Events = n
		if n != headSeq {
			fail(n, "chain head count differs")
		}
		if prev != rep.HeadHash {
			fail(n, "chain head hash differs")
		}
		return nil
	})
	rep.OK = err == nil && rep.Problem == ""
	return rep, err
}

// Stats is a workspace overview.
type Stats struct {
	Documents       int `json:"documents"`
	PublishedDocs   int `json:"published_documents"`
	Drafts          int `json:"drafts"`
	Gates           int `json:"gates"`
	Customers       int `json:"customers"`
	OutdatedCusts   int `json:"customers_outdated"`
	Events30d       int `json:"events_30d"`
	Accepted30d     int `json:"accepted_30d"`
	Declined30d     int `json:"declined_30d"`
	Withdrawn30d    int `json:"withdrawn_30d"`
	MisconfigGates  int `json:"misconfigured_gates"`
	Daily           []DailyCount `json:"daily"`
}

// DailyCount is events per day.
type DailyCount struct {
	Day      string `json:"day"`
	Accepted int    `json:"accepted"`
	Declined int    `json:"declined"`
}

// WorkspaceStats computes overview numbers for a mode.
func (s *Store) WorkspaceStats(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode) (Stats, error) {
	var st Stats
	err := q.QueryRow(ctx, `WITH `+currentVersionsCTE+`
	SELECT
		(SELECT count(*) FROM documents WHERE workspace_id = $1 AND archived_at IS NULL),
		(SELECT count(*) FROM documents d WHERE d.workspace_id = $1 AND d.archived_at IS NULL AND EXISTS (SELECT 1 FROM cur WHERE cur.document_id = d.id)),
		(SELECT count(*) FROM document_versions WHERE workspace_id = $1 AND status = 'draft'),
		(SELECT count(*) FROM gates WHERE workspace_id = $1),
		(SELECT count(*) FROM customers WHERE workspace_id = $1 AND mode = $2),
		(SELECT count(DISTINCT cd.customer_id) FROM customer_documents cd JOIN customers c ON c.id = cd.customer_id
			JOIN cur ON cur.document_id = cd.document_id
			WHERE c.workspace_id = $1 AND c.mode = $2 AND cd.action = 'accepted' AND cd.version_id <> cur.version_id),
		(SELECT count(*) FROM consent_events WHERE workspace_id = $1 AND mode = $2 AND recorded_at > now() - interval '30 days'),
		(SELECT count(*) FROM consent_events WHERE workspace_id = $1 AND mode = $2 AND recorded_at > now() - interval '30 days' AND action = 'accepted'),
		(SELECT count(*) FROM consent_events WHERE workspace_id = $1 AND mode = $2 AND recorded_at > now() - interval '30 days' AND action = 'declined'),
		(SELECT count(*) FROM consent_events WHERE workspace_id = $1 AND mode = $2 AND recorded_at > now() - interval '30 days' AND action = 'withdrawn'),
		(SELECT count(DISTINCT gd.gate_id) FROM gate_documents gd WHERE gd.workspace_id = $1 AND gd.required
			AND NOT EXISTS (SELECT 1 FROM cur WHERE cur.document_id = gd.document_id))`,
		workspaceID, mode).Scan(&st.Documents, &st.PublishedDocs, &st.Drafts, &st.Gates, &st.Customers, &st.OutdatedCusts,
		&st.Events30d, &st.Accepted30d, &st.Declined30d, &st.Withdrawn30d, &st.MisconfigGates)
	if err != nil {
		return st, err
	}
	rows, err := q.Query(ctx, `SELECT to_char(d, 'YYYY-MM-DD'),
		(SELECT count(*) FROM consent_events e WHERE e.workspace_id = $1 AND e.mode = $2 AND e.action = 'accepted'
			AND e.recorded_at >= d AND e.recorded_at < d + interval '1 day'),
		(SELECT count(*) FROM consent_events e WHERE e.workspace_id = $1 AND e.mode = $2 AND e.action IN ('declined', 'withdrawn')
			AND e.recorded_at >= d AND e.recorded_at < d + interval '1 day')
		FROM generate_series(date_trunc('day', now()) - interval '29 days', date_trunc('day', now()), interval '1 day') d
		ORDER BY d`, workspaceID, mode)
	if err != nil {
		return st, err
	}
	st.Daily, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (DailyCount, error) {
		var d DailyCount
		err := r.Scan(&d.Day, &d.Accepted, &d.Declined)
		return d, err
	})
	return st, err
}
