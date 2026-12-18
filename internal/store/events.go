package store

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/placeholder"
)

// Event is one stored consent decision. Personal fields (ExternalID, IP,
// UserAgent, Metadata) come from the erasable event_personal table; the chain
// only covers their HMACs.
type Event struct {
	ID             uuid.UUID  `json:"id"`
	WorkspaceID    uuid.UUID  `json:"workspace_id"`
	Mode           Mode       `json:"mode"`
	Seq            int64      `json:"seq"`
	CustomerID     uuid.UUID  `json:"customer_id"`
	ExternalID     string     `json:"customer"`
	DocumentID     uuid.UUID  `json:"document_id"`
	DocumentKey    string     `json:"document"`
	VersionID      uuid.UUID  `json:"version_id"`
	VersionNumber  int        `json:"version"`
	Language       string     `json:"language"`
	SHA256         string     `json:"sha256"`
	Action         string     `json:"action"`
	GateKey        string     `json:"gate"`
	Source         string     `json:"source"`
	IP             string     `json:"ip"`
	UserAgent      string     `json:"user_agent"`
	Metadata       string     `json:"-"`
	SubjectHash    string     `json:"subject_hash"`
	IPHash         string     `json:"ip_hash"`
	UAHash         string     `json:"ua_hash"`
	MetadataHash   string     `json:"metadata_hash"`
	NetworkKey     string     `json:"network_key,omitempty"`
	NetworkErased  *time.Time `json:"network_erased_at"`
	PersonalErased *time.Time `json:"personal_erased_at"`
	OccurredAt     time.Time  `json:"occurred_at"`
	RecordedAt     time.Time  `json:"recorded_at"`
	PrevHash       string     `json:"prev_hash"`
	Hash           string     `json:"hash"`
	Canonical      string     `json:"canonical"`
	// For imported decisions: the source system, and ImportRef, the HMAC of
	// the system and the decision's id there keyed with the customer's salt.
	ImportSystem string `json:"import_system,omitempty"`
	ImportRef    string `json:"import_ref,omitempty"`
	// ImportID is the decision's id in the source system, from the erasable
	// import_refs table; empty once the customer is erased. Not evidence.
	ImportID string `json:"import_id,omitempty"`
	// How the decision was presented, when the application said so with
	// the request; empty (and absent from the canonical form) otherwise.
	// PresentationMethod is explicit or clickwrap; ActionLabel is the label of
	// the button the customer used and Surface where it was; DocumentOpened
	// says whether the customer opened this event's document.
	// DocumentScrolledToEnd says whether they reached the end of its text
	// (only when the request listed scrolled_documents), and ScrollRequired
	// whether the screen asked for that (only when the request said).
	PresentationMethod    string `json:"presentation_method,omitempty"`
	ActionLabel           string `json:"action_label,omitempty"`
	Surface               string `json:"surface,omitempty"`
	DocumentOpened        *bool  `json:"document_opened,omitempty"`
	DocumentScrolledToEnd *bool  `json:"document_scrolled_to_end,omitempty"`
	ScrollRequired        *bool  `json:"scroll_required,omitempty"`
	// For a decision recorded with a server render of a version with
	// placeholders: HMAC-SHA256 with the event's render_key of the SHA-256 of
	// the filled-in text, and of the canonical JSON of the values. The text,
	// the values and the key are in event_evidence. Empty otherwise.
	RenderedHash string `json:"rendered_hash,omitempty"`
	ValuesHash   string `json:"values_hash,omitempty"`
	// Display names, current at read time; not evidence.
	DocumentName string `json:"document_name"`
	GateName     string `json:"gate_name"`
	// PresentationText says in plain words how the decision was presented,
	// from the fields above and the current document name; not evidence.
	PresentationText string `json:"presentation_text,omitempty"`
}

// Presentation methods.
const (
	PresentationExplicit  = "explicit"
	PresentationClickwrap = "clickwrap"
)

// Presentation is how one decision was presented, as stored with its event.
type Presentation struct {
	Method         string
	ActionLabel    string
	Surface        string
	DocumentOpened bool
	// DocumentScrolledToEnd and ScrollRequired are nil when the request did
	// not say.
	DocumentScrolledToEnd *bool
	ScrollRequired        *bool
}

// DescribePresentation says in plain words how an event's decision was
// presented, for example: Clickwrap: 'Satın al' on paywall. Terms of use
// opened. or: Explicit choice. Terms of use opened, read to the end
// (required). It is empty for events recorded without a presentation.
func DescribePresentation(e Event) string {
	if e.PresentationMethod == "" {
		return ""
	}
	var b strings.Builder
	if e.PresentationMethod == PresentationClickwrap {
		b.WriteString("Clickwrap")
	} else {
		b.WriteString("Explicit choice")
	}
	if e.ActionLabel != "" {
		b.WriteString(": '" + e.ActionLabel + "'")
	}
	if e.Surface != "" {
		b.WriteString(" on " + e.Surface)
	}
	b.WriteString(".")
	if e.DocumentOpened != nil {
		name := e.DocumentName
		if name == "" {
			name = e.DocumentKey
		}
		if *e.DocumentOpened {
			b.WriteString(" " + name + " opened")
		} else {
			b.WriteString(" " + name + " not opened")
		}
		if s := e.DocumentScrolledToEnd; s != nil && *e.DocumentOpened {
			if *s {
				b.WriteString(", read to the end")
			} else {
				b.WriteString(", not read to the end")
			}
		}
		if r := e.ScrollRequired; r != nil {
			switch {
			case e.DocumentScrolledToEnd != nil && *r:
				b.WriteString(" (required)")
			case e.DocumentScrolledToEnd != nil:
				b.WriteString(" (not required)")
			case *r:
				b.WriteString(" (reading to the end required)")
			default:
				b.WriteString(" (reading to the end not required)")
			}
		}
		b.WriteString(".")
	}
	return b.String()
}

// MarshalJSON exposes metadata as raw JSON (null once erased).
func (e Event) MarshalJSON() ([]byte, error) {
	type alias Event
	md := json.RawMessage(e.Metadata)
	if len(md) == 0 {
		md = json.RawMessage(`null`)
	}
	return json.Marshal(struct {
		alias
		Metadata json.RawMessage `json:"metadata"`
	}{alias(e), md})
}

// NewEvent is the input to AppendEvents.
type NewEvent struct {
	Customer    Customer
	DocumentID  uuid.UUID
	DocumentKey string
	// DocumentName is for display in the returned event only; it is not hashed.
	DocumentName  string
	VersionID     uuid.UUID
	VersionNumber int
	Language      string
	SHA256        []byte
	Action        string
	GateKey       string
	Source        string
	IP            string
	UserAgent     string
	Metadata      string
	OccurredAt    time.Time // zero means now
	// Imports only (Source "import").
	ImportSystem string
	ImportID     string
	// Presentation is how the decision was presented; nil when the request
	// did not say.
	Presentation *Presentation
	// Render is the server render the decision was made on, for a version
	// with placeholders; nil otherwise. The caller holds its row lock.
	Render *RenderUse
}

// RenderUse names the render a decision uses: its id, the SHA-256 of its
// text and its values in canonical JSON, as read under the row lock.
// AppendEvents copies the stored render into event_evidence and marks it used.
type RenderUse struct {
	ID     uuid.UUID
	SHA256 []byte
	Values []byte
}

// canonicalV1 fixes field order for hashing. Do not reorder.
type canonicalV1 struct {
	V            int    `json:"v"`
	ID           string `json:"id"`
	Workspace    string `json:"workspace"`
	Mode         string `json:"mode"`
	Seq          int64  `json:"seq"`
	CustomerID   string `json:"customer_id"`
	SubjectHash  string `json:"subject_hash"`
	Document     string `json:"document"`
	DocumentID   string `json:"document_id"`
	VersionID    string `json:"version_id"`
	Version      int    `json:"version"`
	Language     string `json:"language"`
	SHA256       string `json:"sha256"`
	Action       string `json:"action"`
	Gate         string `json:"gate"`
	Source       string `json:"source"`
	IPHash       string `json:"ip_hash"`
	UAHash       string `json:"ua_hash"`
	MetadataHash string `json:"metadata_hash"`
	OccurredAt   string `json:"occurred_at"`
	RecordedAt   string `json:"recorded_at"`
	PrevHash     string `json:"prev_hash"`
	// Present only on imported events, so other events hash as before.
	ImportSystem string `json:"import_system,omitempty"`
	ImportRef    string `json:"import_ref,omitempty"`
	// Present only on events recorded with a presentation, so other events
	// hash as before. document_opened is then always present, true or false.
	PresentationMethod string `json:"presentation_method,omitempty"`
	ActionLabel        string `json:"action_label,omitempty"`
	Surface            string `json:"surface,omitempty"`
	DocumentOpened     *bool  `json:"document_opened,omitempty"`
	// Present only when the request reported them, so events recorded
	// without them hash as before.
	DocumentScrolledToEnd *bool `json:"document_scrolled_to_end,omitempty"`
	ScrollRequired        *bool `json:"scroll_required,omitempty"`
	// Present only on events recorded with a server render, so other events
	// hash as before.
	RenderedHash string `json:"rendered_hash,omitempty"`
	ValuesHash   string `json:"values_hash,omitempty"`
}

const tsLayout = "2006-01-02T15:04:05.000000Z"

// Canonical returns the bytes hashed for an event.
func Canonical(e Event) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	c := canonicalV1{
		V: 1, ID: e.ID.String(), Workspace: e.WorkspaceID.String(), Mode: string(e.Mode), Seq: e.Seq,
		CustomerID: e.CustomerID.String(), SubjectHash: e.SubjectHash, Document: e.DocumentKey, DocumentID: e.DocumentID.String(),
		VersionID: e.VersionID.String(), Version: e.VersionNumber, Language: e.Language, SHA256: e.SHA256,
		Action: e.Action, Gate: e.GateKey, Source: e.Source, IPHash: e.IPHash, UAHash: e.UAHash, MetadataHash: e.MetadataHash,
		OccurredAt: e.OccurredAt.UTC().Format(tsLayout), RecordedAt: e.RecordedAt.UTC().Format(tsLayout), PrevHash: e.PrevHash,
		ImportSystem: e.ImportSystem, ImportRef: e.ImportRef, RenderedHash: e.RenderedHash, ValuesHash: e.ValuesHash,
	}
	if e.PresentationMethod != "" {
		c.PresentationMethod, c.ActionLabel, c.Surface = e.PresentationMethod, e.ActionLabel, e.Surface
		c.DocumentOpened = e.DocumentOpened
		c.DocumentScrolledToEnd, c.ScrollRequired = e.DocumentScrolledToEnd, e.ScrollRequired
	}
	_ = enc.Encode(c)
	return bytes.TrimRight(buf.Bytes(), "\n")
}

func copyBool(b *bool) *bool {
	if b == nil {
		return nil
	}
	v := *b
	return &v
}

// PersonalHash is HMAC-SHA256(salt, value) for a personal field.
func PersonalHash(salt []byte, value string) []byte {
	m := hmac.New(sha256.New, salt)
	m.Write([]byte(value))
	return m.Sum(nil)
}

// RenderHashes are the chain's rendered_hash and values_hash of a decision
// recorded with a render: HMAC-SHA256 keyed with the event's render_key of
// the raw SHA-256 of the filled-in text, and of the values in canonical JSON.
func RenderHashes(key, textSHA256, canonicalValues []byte) (rendered, values string) {
	return hex.EncodeToString(PersonalHash(key, string(textSHA256))), hex.EncodeToString(PersonalHash(key, string(canonicalValues)))
}

// ImportRef is the hex HMAC that stands in the chain for an imported
// decision's source id: keyed with the customer's salt over system, a zero
// byte and the id, so it links to nothing once the customer is erased.
func ImportRef(salt []byte, system, id string) string {
	return hex.EncodeToString(PersonalHash(salt, system+"\x00"+id))
}

var zeroHash = make([]byte, 32)

// AppendEvents appends events to the workspace/mode chain inside tx and updates customer state.
func (s *Store) AppendEvents(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, mode Mode, in []NewEvent) ([]Event, error) {
	return s.AppendEventsAt(ctx, tx, workspaceID, mode, s.Now(), in)
}

// AppendEventsAt is AppendEvents with recorded_at set to now, the time the
// caller used to pick the versions in effect, so that the evidence names the
// version that was in effect at its recorded time.
func (s *Store) AppendEventsAt(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, mode Mode, now time.Time, in []NewEvent) ([]Event, error) {
	now = now.UTC().Truncate(time.Microsecond)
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
	out := make([]Event, 0, len(in))
	for _, n := range in {
		c := n.Customer
		if c.WorkspaceID != workspaceID || c.Mode != mode {
			return nil, fmt.Errorf("customer does not belong to chain")
		}
		if len(c.Salt) != 32 || c.ErasedAt != nil {
			return nil, fmt.Errorf("customer has been erased")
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
		netKey := make([]byte, 32)
		if _, err := rand.Read(netKey); err != nil {
			return nil, err
		}
		subj := PersonalHash(c.Salt, c.ExternalID)
		iph := PersonalHash(netKey, n.IP)
		uah := PersonalHash(netKey, n.UserAgent)
		mdh := PersonalHash(c.Salt, md)
		ref := ""
		if n.Source == "import" {
			ref = ImportRef(c.Salt, n.ImportSystem, n.ImportID)
		}
		e := Event{
			ID: uuid.Must(uuid.NewV7()), WorkspaceID: workspaceID, Mode: mode, Seq: seq,
			CustomerID: c.ID, ExternalID: c.ExternalID, DocumentID: n.DocumentID, DocumentKey: n.DocumentKey,
			VersionID: n.VersionID, VersionNumber: n.VersionNumber, Language: n.Language, SHA256: hex.EncodeToString(n.SHA256),
			Action: n.Action, GateKey: n.GateKey, Source: n.Source, IP: n.IP, UserAgent: n.UserAgent, Metadata: md,
			SubjectHash: hex.EncodeToString(subj), IPHash: hex.EncodeToString(iph), UAHash: hex.EncodeToString(uah),
			MetadataHash: hex.EncodeToString(mdh), NetworkKey: hex.EncodeToString(netKey),
			OccurredAt: occ.UTC().Truncate(time.Microsecond), RecordedAt: now, PrevHash: hex.EncodeToString(prev),
			ImportSystem: n.ImportSystem, ImportRef: ref, ImportID: n.ImportID, DocumentName: n.DocumentName,
		}
		var renderKey []byte
		if n.Render != nil {
			renderKey = make([]byte, 32)
			if _, err := rand.Read(renderKey); err != nil {
				return nil, err
			}
			e.RenderedHash, e.ValuesHash = RenderHashes(renderKey, n.Render.SHA256, n.Render.Values)
		}
		if p := n.Presentation; p != nil {
			opened := p.DocumentOpened
			e.PresentationMethod, e.ActionLabel, e.Surface, e.DocumentOpened = p.Method, p.ActionLabel, p.Surface, &opened
			e.DocumentScrolledToEnd, e.ScrollRequired = copyBool(p.DocumentScrolledToEnd), copyBool(p.ScrollRequired)
		}
		canon := Canonical(e)
		h := sha256.Sum256(canon)
		e.Hash = hex.EncodeToString(h[:])
		e.Canonical = string(canon)
		if _, err := tx.Exec(ctx, `INSERT INTO consent_events (id, workspace_id, mode, seq, customer_id, subject_hash,
			document_id, document_key, version_id, version_number, language, sha256, action, gate_key, source,
			ip_hash, ua_hash, metadata_hash, occurred_at, recorded_at, prev_hash, hash, canonical, import_system, import_ref,
			presentation_method, action_label, surface, document_opened, document_scrolled_to_end, scroll_required,
			rendered_hash, values_hash)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,
				decode(nullif($32, ''), 'hex'), decode(nullif($33, ''), 'hex'))`,
			e.ID, workspaceID, mode, seq, c.ID, subj, e.DocumentID, e.DocumentKey, e.VersionID, e.VersionNumber,
			e.Language, n.SHA256, e.Action, e.GateKey, e.Source, iph, uah, mdh,
			e.OccurredAt, e.RecordedAt, prev, h[:], e.Canonical, e.ImportSystem, e.ImportRef,
			e.PresentationMethod, e.ActionLabel, e.Surface, e.DocumentOpened, e.DocumentScrolledToEnd, e.ScrollRequired,
			e.RenderedHash, e.ValuesHash); err != nil {
			return nil, err
		}
		if n.Render != nil {
			if err := useRender(ctx, tx, e, n.Render, renderKey); err != nil {
				return nil, err
			}
		}
		if n.Source == "import" {
			// The primary key refuses a source id that a concurrent import stored first.
			if _, err := tx.Exec(ctx, `INSERT INTO import_refs (workspace_id, mode, system, import_id, event_id, customer_id)
				VALUES ($1, $2, $3, $4, $5, $6)`, workspaceID, mode, n.ImportSystem, n.ImportID, e.ID, c.ID); err != nil {
				return nil, err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO event_personal (event_id, customer_id, external_id, ip, user_agent, network_key, metadata, recorded_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, e.ID, c.ID, c.ExternalID, n.IP, n.UserAgent, netKey, md, now); err != nil {
			return nil, err
		}
		// The newest decision is the latest in chain order (we hold the chain lock).
		// An imported decision is appended now but happened elsewhere, earlier.
		// It may replace only a state that itself came from an import, and only
		// when newer in time: a decision recorded here always stands, so an
		// import key can never re-open a gate the customer closed.
		newer := `customer_documents.seq < EXCLUDED.seq`
		if n.Source == "import" {
			newer = `customer_documents.updated_at < EXCLUDED.updated_at AND
				(SELECT ce.source FROM consent_events ce WHERE ce.id = customer_documents.event_id) = 'import'`
		}
		if _, err := tx.Exec(ctx, `INSERT INTO customer_documents (customer_id, document_id, event_id, action, version_id, version_number, updated_at, seq)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (customer_id, document_id) DO UPDATE SET event_id = EXCLUDED.event_id, action = EXCLUDED.action,
				version_id = EXCLUDED.version_id, version_number = EXCLUDED.version_number, updated_at = EXCLUDED.updated_at,
				seq = EXCLUDED.seq
			WHERE `+newer,
			c.ID, e.DocumentID, e.ID, e.Action, e.VersionID, e.VersionNumber, e.OccurredAt, e.Seq); err != nil {
			return nil, err
		}
		prev = h[:]
		e.PresentationText = DescribePresentation(e)
		out = append(out, e)
	}
	if _, err := tx.Exec(ctx, `UPDATE chain_heads SET seq = $3, hash = $4 WHERE workspace_id = $1 AND mode = $2`,
		workspaceID, mode, seq, prev); err != nil {
		return nil, err
	}
	return out, nil
}

const eventCols = `e.id, e.workspace_id, e.mode, e.seq, e.customer_id, coalesce(p.external_id, ''), e.document_id,
	e.document_key, e.version_id, e.version_number, e.language, encode(e.sha256, 'hex'), e.action, e.gate_key, e.source,
	coalesce(p.ip, ''), coalesce(p.user_agent, ''), coalesce(encode(p.network_key, 'hex'), ''), coalesce(p.metadata, ''),
	encode(e.subject_hash, 'hex'), encode(e.ip_hash, 'hex'), encode(e.ua_hash, 'hex'), encode(e.metadata_hash, 'hex'),
	p.network_erased_at, p.erased_at,
	e.occurred_at, e.recorded_at, encode(e.prev_hash, 'hex'), encode(e.hash, 'hex'), e.canonical,
	e.import_system, e.import_ref, coalesce(ir.import_id, ''), coalesce(dn.name, ''), coalesce(gn.name, ''),
	e.presentation_method, e.action_label, e.surface, e.document_opened, e.document_scrolled_to_end, e.scroll_required,
	coalesce(encode(e.rendered_hash, 'hex'), ''), coalesce(encode(e.values_hash, 'hex'), '')`

// eventFrom also joins the current document and gate names for display; they
// are not part of the evidence and are not hashed.
const eventFrom = ` FROM consent_events e LEFT JOIN event_personal p ON p.event_id = e.id
	LEFT JOIN import_refs ir ON ir.event_id = e.id
	LEFT JOIN documents dn ON dn.id = e.document_id
	LEFT JOIN gates gn ON gn.workspace_id = e.workspace_id AND gn.key = e.gate_key `

// scanEvent scans eventCols, then any extra columns the query selects after
// them into extra.
func scanEvent(r pgx.Row, extra ...any) (Event, error) {
	var e Event
	dest := []any{&e.ID, &e.WorkspaceID, &e.Mode, &e.Seq, &e.CustomerID, &e.ExternalID, &e.DocumentID, &e.DocumentKey,
		&e.VersionID, &e.VersionNumber, &e.Language, &e.SHA256, &e.Action, &e.GateKey, &e.Source, &e.IP, &e.UserAgent,
		&e.NetworkKey, &e.Metadata, &e.SubjectHash, &e.IPHash, &e.UAHash, &e.MetadataHash, &e.NetworkErased, &e.PersonalErased,
		&e.OccurredAt, &e.RecordedAt, &e.PrevHash, &e.Hash, &e.Canonical, &e.ImportSystem, &e.ImportRef, &e.ImportID, &e.DocumentName, &e.GateName,
		&e.PresentationMethod, &e.ActionLabel, &e.Surface, &e.DocumentOpened, &e.DocumentScrolledToEnd, &e.ScrollRequired,
		&e.RenderedHash, &e.ValuesHash}
	err := r.Scan(append(dest, extra...)...)
	e.PresentationText = DescribePresentation(e)
	return e, err
}

// ImportedEvent finds an event imported from system with the given source id.
// Source ids of erased customers are gone, so they are not found.
func (s *Store) ImportedEvent(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, system, id string) (Event, error) {
	e, err := scanEvent(q.QueryRow(ctx, `SELECT `+eventCols+eventFrom+`
		WHERE ir.workspace_id = $1 AND ir.mode = $2 AND ir.system = $3 AND ir.import_id = $4`,
		workspaceID, mode, system, id))
	return e, notFound(err, "imported event")
}

// EventsByIDs loads events in the given order.
func (s *Store) EventsByIDs(ctx context.Context, q Q, workspaceID uuid.UUID, ids []uuid.UUID) ([]Event, error) {
	rows, err := q.Query(ctx, `SELECT `+eventCols+eventFrom+` WHERE e.workspace_id = $1 AND e.id = ANY($2) ORDER BY e.seq`, workspaceID, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Event, error) { return scanEvent(r) })
}

// EventByID loads one event of a workspace.
func (s *Store) EventByID(ctx context.Context, q Q, workspaceID, id uuid.UUID) (Event, error) {
	e, err := scanEvent(q.QueryRow(ctx, `SELECT `+eventCols+eventFrom+` WHERE e.workspace_id = $1 AND e.id = $2`, workspaceID, id))
	return e, notFound(err, "event")
}

// EventFilter narrows an event list.
type EventFilter struct {
	Mode       Mode
	CustomerID *uuid.UUID
	DocumentID *uuid.UUID
	Action     string
	// Since keeps events recorded after this moment, as the overview counts them.
	Since     *time.Time
	BeforeSeq int64
	Limit     int
}

// ListEvents returns events newest first.
func (s *Store) ListEvents(ctx context.Context, q Q, workspaceID uuid.UUID, f EventFilter) ([]Event, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 50
	}
	if f.BeforeSeq <= 0 {
		f.BeforeSeq = 1 << 62
	}
	rows, err := q.Query(ctx, `SELECT `+eventCols+eventFrom+`
		WHERE e.workspace_id = $1 AND e.mode = $2 AND e.seq < $3
		  AND ($4::uuid IS NULL OR e.customer_id = $4) AND ($5::uuid IS NULL OR e.document_id = $5)
		  AND ($6 = '' OR e.action = $6) AND ($8::timestamptz IS NULL OR e.recorded_at > $8)
		ORDER BY e.seq DESC LIMIT $7`, workspaceID, f.Mode, f.BeforeSeq, f.CustomerID, f.DocumentID, f.Action, f.Limit, f.Since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Event, error) { return scanEvent(r) })
}

// CustomerEvents returns all events of a customer in chain order.
func (s *Store) CustomerEvents(ctx context.Context, q Q, workspaceID, customerID uuid.UUID) ([]Event, error) {
	rows, err := q.Query(ctx, `SELECT `+eventCols+eventFrom+` WHERE e.workspace_id = $1 AND e.customer_id = $2 ORDER BY e.seq`,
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

// RequestKey derives the stored form of an idempotency key: scoped to the customer
// and keyed with its salt, so it is unlinkable once the customer is erased.
func RequestKey(c Customer, key string) []byte { return PersonalHash(c.Salt, "idempotency|"+key) }

// LookupRequest returns a previous result for a customer's idempotency key, if any.
func (s *Store) LookupRequest(ctx context.Context, q Q, customerID uuid.UUID, keyHash []byte) (*IdempotentResult, error) {
	var r IdempotentResult
	err := q.QueryRow(ctx, `SELECT request_hash, event_ids FROM consent_requests WHERE customer_id = $1 AND key_hash = $2`,
		customerID, keyHash).Scan(&r.RequestHash, &r.EventIDs)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &r, err
}

// SaveRequest stores an idempotent request result.
func (s *Store) SaveRequest(ctx context.Context, q Q, c Customer, keyHash, reqHash []byte, ids []uuid.UUID) error {
	_, err := q.Exec(ctx, `INSERT INTO consent_requests (workspace_id, mode, customer_id, key_hash, request_hash, event_ids)
		VALUES ($1, $2, $3, $4, $5, $6)`, c.WorkspaceID, c.Mode, c.ID, keyHash, reqHash, ids)
	return err
}

// LockIdempotencyKey serialises requests sharing a customer's key until the transaction ends.
func (s *Store) LockIdempotencyKey(ctx context.Context, tx pgx.Tx, customerID uuid.UUID, keyHash []byte) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, customerID.String()+"|"+hex.EncodeToString(keyHash))
	return err
}

// ChainReport is the result of verifying a chain, or, in an export, one
// customer's events in it.
type ChainReport struct {
	// Scope is "chain" for a full verification and "customer" for the check
	// of one customer's events in an export.
	Scope    string `json:"scope"`
	Mode     Mode   `json:"mode"`
	Events   int64  `json:"events"`
	HeadSeq  int64  `json:"head_seq"`
	HeadHash string `json:"head_hash"`
	OK       bool   `json:"ok"`
	FirstBad int64  `json:"first_bad_seq,omitempty"`
	// PersonalChecked counts events whose raw personal values were checked against their HMACs.
	PersonalChecked int64 `json:"personal_checked"`
	// EvidenceChecked counts decisions recorded with a render whose stored
	// text and values were checked against rendered_hash and values_hash.
	EvidenceChecked int64  `json:"evidence_checked"`
	Problem         string `json:"problem,omitempty"`
	// StateCustomerID and StateDocument name the first customer and document
	// whose stored current state differs from what the chain's events give.
	StateCustomerID string `json:"state_customer_id,omitempty"`
	StateDocument   string `json:"state_document,omitempty"`
	CheckedAt       string `json:"checked_at"`
	// Links holds, in a customer export, the neighbours of each of the
	// customer's events in the chain, so both links can be checked without
	// the rest of the chain.
	Links []ChainLink `json:"links,omitempty"`
	// Neighbours holds, in a customer export, the chain events next to the
	// customer's events (and the head) that are not the customer's own: only
	// their position and hash. Their canonical text is checked by the server
	// but not exported, since it describes other customers' decisions.
	Neighbours []NeighbourEvent `json:"neighbours,omitempty"`
}

// NeighbourEvent is another customer's event next to one of the exported
// customer's events: its position and hash, nothing about its content.
type NeighbourEvent struct {
	Seq  int64  `json:"seq"`
	Hash string `json:"hash"`
}

// ChainLink ties one event to its neighbours in the chain.
type ChainLink struct {
	Seq int64 `json:"seq"`
	// PrevEventHash is the stored hash of the event at seq-1 (64 zeros for
	// the first event); it must equal this event's prev_hash.
	PrevEventHash string `json:"prev_event_hash"`
	// NextPrevHash is the prev_hash in the verified canonical text of the
	// event at seq+1; it must equal this event's hash. Empty when this event
	// is the chain head.
	NextPrevHash string `json:"next_prev_hash,omitempty"`
}

// publishedVersion is what VerifyChain needs to know of a published version.
type publishedVersion struct {
	id           uuid.UUID
	number       int
	effectiveAt  time.Time
	placeholders bool
}

// versionInEffectProblem checks that a decision recorded here (not imported)
// names a version that was in effect at its recorded_at: the highest-numbered
// published version of the document whose effective_at is at or before it.
// BackdateGrace allows for clocks of app servers and the database that differ
// slightly. A withdrawal names the version that was accepted, which may be
// older, so it only has to have taken effect.
func versionInEffectProblem(e Event, versions map[uuid.UUID][]publishedVersion) string {
	if e.Source == "import" {
		return ""
	}
	vs := versions[e.DocumentID]
	var own *publishedVersion
	for i := range vs {
		if vs[i].id == e.VersionID {
			own = &vs[i]
		}
	}
	if own == nil {
		return "event names a version that is not published"
	}
	if own.effectiveAt.After(e.RecordedAt.Add(BackdateGrace)) {
		return "version was not in effect when the decision was recorded"
	}
	if e.Action == "withdrawn" {
		return ""
	}
	for _, v := range vs {
		if v.number > own.number && !v.effectiveAt.After(e.RecordedAt.Add(-BackdateGrace)) {
			return "a newer version was in effect when the decision was recorded"
		}
	}
	return ""
}

// eventEvidence is what verification reads of an event_evidence row.
type eventEvidence struct {
	versionID uuid.UUID
	language  string
	// key is nil, and textSHA and values are empty, once erased.
	key     []byte
	textSHA []byte // SHA-256 of rendered_html, computed by the database
	values  []byte
	erased  bool
}

// evidenceCols selects an event's evidence row (alias v, possibly from a
// LEFT JOIN) for scanEvidence.
const evidenceCols = `v.event_id IS NOT NULL, coalesce(v.version_id, '00000000-0000-0000-0000-000000000000'), coalesce(v.language, ''),
	v.render_key, sha256(convert_to(v.rendered_html, 'UTF8')), coalesce(v.placeholder_values::text, ''), v.erased_at IS NOT NULL`

// evidenceScan holds the scan destinations of evidenceCols.
type evidenceScan struct {
	has  bool
	ev   eventEvidence
	vals string
}

func (x *evidenceScan) dest() []any {
	return []any{&x.has, &x.ev.versionID, &x.ev.language, &x.ev.key, &x.ev.textSHA, &x.vals, &x.ev.erased}
}

// get returns the scanned evidence row, or nil when there is none.
func (x *evidenceScan) get() *eventEvidence {
	if !x.has {
		return nil
	}
	ev := x.ev
	ev.values = []byte(x.vals)
	return &ev
}

// loadEvidence reads the evidence rows of the given events.
func loadEvidence(ctx context.Context, q Q, ids []uuid.UUID) (map[uuid.UUID]eventEvidence, error) {
	rows, err := q.Query(ctx, `SELECT v.event_id, `+evidenceCols+` FROM event_evidence v WHERE v.event_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]eventEvidence{}
	for rows.Next() {
		var id uuid.UUID
		var x evidenceScan
		if err := rows.Scan(append([]any{&id}, x.dest()...)...); err != nil {
			return nil, err
		}
		out[id] = *x.get()
	}
	return out, rows.Err()
}

// evidenceProblem checks the evidence of a decision recorded with a render:
// the evidence row exists and names the event's version and language, and,
// until it is erased, its text and values match rendered_hash and
// values_hash under its render_key. A decision recorded here (not imported,
// not a withdrawal) on a version with placeholders must have one. It
// returns a problem or "". ev is the event's evidence row, nil if it has
// none; salted says whether the customer still has a salt: evidence is only
// erased with the customer, so erased evidence of a customer who was not
// erased is a problem.
func evidenceProblem(e Event, ev *eventEvidence, salted bool, versions map[uuid.UUID][]publishedVersion, checked *int64) string {
	if e.RenderedHash == "" && e.ValuesHash == "" {
		if ev != nil {
			return "event has evidence of a render but no render hashes"
		}
		if e.Source == "import" || e.Action == "withdrawn" {
			return ""
		}
		for _, v := range versions[e.DocumentID] {
			if v.id == e.VersionID && v.placeholders {
				return "decision on a version with placeholders has no render"
			}
		}
		return ""
	}
	if ev == nil {
		return "evidence of the filled-in text is missing"
	}
	if ev.versionID != e.VersionID || ev.language != e.Language {
		return "evidence names another version or language"
	}
	if ev.erased {
		if salted {
			return "evidence is erased but its customer is not"
		}
		return ""
	}
	canon, err := placeholder.CanonicalValues(ev.values)
	if err != nil {
		return "evidence values are not a JSON object"
	}
	r, v := RenderHashes(ev.key, ev.textSHA, canon)
	if r != e.RenderedHash || v != e.ValuesHash {
		return "evidence does not match its hashes"
	}
	*checked++
	return ""
}

// personalMatches reports whether an event's raw personal values, which exist
// while the customer's salt does, still match the HMACs in the chain.
func personalMatches(e Event, salt []byte) bool {
	ph := func(key []byte, v string) string { return hex.EncodeToString(PersonalHash(key, v)) }
	if ph(salt, e.ExternalID) != e.SubjectHash || ph(salt, e.Metadata) != e.MetadataHash {
		return false
	}
	if e.NetworkErased == nil {
		nk, _ := hex.DecodeString(e.NetworkKey)
		if ph(nk, e.IP) != e.IPHash || ph(nk, e.UserAgent) != e.UAHash {
			return false
		}
	}
	if e.Source == "import" && ImportRef(salt, e.ImportSystem, e.ImportID) != e.ImportRef {
		return false
	}
	return true
}

// checkEvent checks what can be checked of one event on its own: the hash of
// its stored canonical form, that the stored fields match it, and its
// personal HMACs while the salt exists. It returns a problem or "".
func checkEvent(e Event, salt []byte, personal *int64) string {
	problem := ""
	if string(Canonical(e)) != e.Canonical {
		problem = "stored fields do not match canonical form"
	}
	h := sha256.Sum256([]byte(e.Canonical))
	if hex.EncodeToString(h[:]) != e.Hash && problem == "" {
		problem = "hash does not match"
	}
	if salt != nil && e.PersonalErased == nil {
		if !personalMatches(e, salt) && problem == "" {
			problem = "personal data does not match its hash"
		}
		*personal++
	}
	return problem
}

// docState is a customer's current decision on one document as the recording
// code keeps it in customer_documents.
type docState struct {
	eventID       uuid.UUID
	action        string
	versionID     uuid.UUID
	versionNumber int
	seq           int64
	updatedAt     time.Time
	source        string
	documentKey   string
}

type docStateKey struct{ customer, document uuid.UUID }

// applyState replays one event onto the current-state map with exactly the
// rule AppendEvents applies: a decision recorded here replaces the state when
// newer in chain order; an import replaces only a state that itself came from
// an import and is older in time, and never one recorded here. Accepted,
// declined and withdrawn are all stored the same way.
func applyState(state map[docStateKey]docState, e Event) {
	k := docStateKey{e.CustomerID, e.DocumentID}
	cur, ok := state[k]
	if ok {
		if e.Source == "import" {
			if cur.source != "import" || !cur.updatedAt.Before(e.OccurredAt) {
				return
			}
		} else if cur.seq >= e.Seq {
			return
		}
	}
	state[k] = docState{eventID: e.ID, action: e.Action, versionID: e.VersionID, versionNumber: e.VersionNumber,
		seq: e.Seq, updatedAt: e.OccurredAt, source: e.Source, documentKey: e.DocumentKey}
}

// compareState compares the replayed state with customer_documents for the
// chain's customers and returns the first difference, ordered by customer and
// document id.
func compareState(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, mode Mode, want map[docStateKey]docState) (cust uuid.UUID, doc, problem string, err error) {
	rows, err := tx.Query(ctx, `SELECT cd.customer_id, cd.document_id, coalesce(d.key, ''), cd.event_id, cd.action,
		cd.version_id, cd.version_number, cd.seq, cd.updated_at
		FROM customer_documents cd JOIN customers c ON c.id = cd.customer_id
		LEFT JOIN documents d ON d.id = cd.document_id
		WHERE c.workspace_id = $1 AND c.mode = $2`, workspaceID, mode)
	if err != nil {
		return uuid.Nil, "", "", err
	}
	type found struct {
		k       docStateKey
		key     string
		problem string
	}
	var diffs []found
	seen := map[docStateKey]bool{}
	for rows.Next() {
		var k docStateKey
		var got docState
		if err := rows.Scan(&k.customer, &k.document, &got.documentKey, &got.eventID, &got.action, &got.versionID,
			&got.versionNumber, &got.seq, &got.updatedAt); err != nil {
			rows.Close()
			return uuid.Nil, "", "", err
		}
		seen[k] = true
		w, ok := want[k]
		switch {
		case !ok:
			diffs = append(diffs, found{k, got.documentKey, "current state has a row no event explains"})
		case w.eventID != got.eventID || w.action != got.action || w.versionID != got.versionID ||
			w.versionNumber != got.versionNumber || w.seq != got.seq || !w.updatedAt.Equal(got.updatedAt):
			diffs = append(diffs, found{k, got.documentKey, "current state does not match the latest event"})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return uuid.Nil, "", "", err
	}
	for k, w := range want {
		if !seen[k] {
			diffs = append(diffs, found{k, w.documentKey, "current state is missing a decision"})
		}
	}
	if len(diffs) == 0 {
		return uuid.Nil, "", "", nil
	}
	first := diffs[0]
	for _, d := range diffs[1:] {
		if c := bytes.Compare(d.k.customer[:], first.k.customer[:]); c < 0 ||
			(c == 0 && bytes.Compare(d.k.document[:], first.k.document[:]) < 0) {
			first = d
		}
	}
	return first.k.customer, first.key, first.problem, nil
}

// VerifyChain recomputes every hash of a workspace/mode chain in one snapshot,
// and checks that the current-state table matches what the events give.
func (s *Store) VerifyChain(ctx context.Context, workspaceID uuid.UUID, mode Mode) (ChainReport, error) {
	rep := ChainReport{Scope: "chain", Mode: mode, CheckedAt: s.Now().Format(time.RFC3339)}
	slot := workspaceID.String() + "|" + string(mode)
	if _, busy := s.verifying.LoadOrStore(slot, true); busy {
		return rep, apperr.New(429, "verification_running", "this chain is being verified; try again shortly")
	}
	defer s.verifying.Delete(slot)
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
		salts := map[uuid.UUID][]byte{}
		srows, err := tx.Query(ctx, `SELECT id, salt FROM customers WHERE workspace_id = $1 AND mode = $2 AND salt IS NOT NULL`, workspaceID, mode)
		if err != nil {
			return err
		}
		for srows.Next() {
			var id uuid.UUID
			var salt []byte
			if err := srows.Scan(&id, &salt); err != nil {
				srows.Close()
				return err
			}
			salts[id] = salt
		}
		srows.Close()
		if err := srows.Err(); err != nil {
			return err
		}
		versions := map[uuid.UUID][]publishedVersion{}
		vrows, err := tx.Query(ctx, `SELECT document_id, id, number, effective_at, placeholders <> '{}' FROM document_versions
			WHERE workspace_id = $1 AND status = 'published'`, workspaceID)
		if err != nil {
			return err
		}
		for vrows.Next() {
			var doc uuid.UUID
			var v publishedVersion
			if err := vrows.Scan(&doc, &v.id, &v.number, &v.effectiveAt, &v.placeholders); err != nil {
				vrows.Close()
				return err
			}
			versions[doc] = append(versions[doc], v)
		}
		vrows.Close()
		if err := vrows.Err(); err != nil {
			return err
		}
		// The evidence comes with each event, so memory stays flat however
		// long the chain is.
		rows, err := tx.Query(ctx, `SELECT `+eventCols+`, `+evidenceCols+eventFrom+`LEFT JOIN event_evidence v ON v.event_id = e.id
			WHERE e.workspace_id = $1 AND e.mode = $2 ORDER BY e.seq`, workspaceID, mode)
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
		state := map[docStateKey]docState{}
		for rows.Next() {
			var x evidenceScan
			e, err := scanEvent(rows, x.dest()...)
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
			if p := checkEvent(e, salts[e.CustomerID], &rep.PersonalChecked); p != "" {
				fail(e.Seq, p)
			}
			if p := versionInEffectProblem(e, versions); p != "" {
				fail(e.Seq, p)
			}
			_, salted := salts[e.CustomerID]
			if p := evidenceProblem(e, x.get(), salted, versions, &rep.EvidenceChecked); p != "" {
				fail(e.Seq, p)
			}
			applyState(state, e)
			prev = e.Hash
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		rep.Events = n
		if n != headSeq {
			fail(n, "chain head count differs")
		}
		if prev != rep.HeadHash {
			fail(n, "chain head hash differs")
		}
		cust, doc, problem, err := compareState(ctx, tx, workspaceID, mode, state)
		if err != nil {
			return err
		}
		if problem != "" && rep.Problem == "" {
			rep.Problem = problem + ": customer " + cust.String() + ", document " + doc
			rep.StateCustomerID, rep.StateDocument = cust.String(), doc
		}
		return nil
	})
	rep.OK = err == nil && rep.Problem == ""
	return rep, err
}

// VerifyCustomerEvents checks one customer's events inside q, which should be
// a repeatable-read snapshot: each event's hash and canonical form, its
// personal HMACs while the salt exists, that it names the version in effect
// when it was recorded (see versionInEffectProblem), and its place in the
// chain: its prev_hash is the hash of the event before it, and the event after
// it (unless it is the head) names its hash as prev_hash. Neighbours are read
// in full and checked like any event (hash and canonical form, without
// personal values), so their links come from their hashed canonical text, not
// from a column alone. Only the neighbours' positions and hashes are returned
// in Neighbours, with the links in Links: an export must not describe other
// customers' decisions, so checking the neighbours independently needs a full
// chain verification. It
// also checks that the chain head names the stored hash of the event at its
// position. It does not walk the whole chain and does not wait for a running
// VerifyChain.
func (s *Store) VerifyCustomerEvents(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, salt []byte, evs []Event) (ChainReport, error) {
	rep := ChainReport{Scope: "customer", Mode: mode, CheckedAt: s.Now().Format(time.RFC3339), HeadHash: hex.EncodeToString(zeroHash)}
	var headHash []byte
	err := q.QueryRow(ctx, `SELECT seq, hash FROM chain_heads WHERE workspace_id = $1 AND mode = $2`, workspaceID, mode).Scan(&rep.HeadSeq, &headHash)
	if err != nil && err != pgx.ErrNoRows {
		return rep, err
	}
	if err == nil {
		rep.HeadHash = hex.EncodeToString(headHash)
	}
	fail := func(seq int64, p string) {
		if rep.Problem == "" {
			rep.FirstBad, rep.Problem = seq, p
		}
	}
	// The events just before and after each of the customer's, and the head.
	own := map[int64]bool{}
	for _, e := range evs {
		own[e.Seq] = true
	}
	var seqs []int64
	if rep.HeadSeq > 0 && !own[rep.HeadSeq] {
		seqs = append(seqs, rep.HeadSeq)
	}
	for _, e := range evs {
		if e.Seq > 1 && !own[e.Seq-1] {
			seqs = append(seqs, e.Seq-1)
		}
		if e.Seq < rep.HeadSeq && !own[e.Seq+1] {
			seqs = append(seqs, e.Seq+1)
		}
	}
	hashes := map[int64]string{0: hex.EncodeToString(zeroHash)}
	prevHashes := map[int64]string{}
	for _, e := range evs {
		hashes[e.Seq], prevHashes[e.Seq] = e.Hash, e.PrevHash
	}
	rep.Neighbours = []NeighbourEvent{}
	if len(seqs) > 0 {
		rows, err := q.Query(ctx, `SELECT `+eventCols+eventFrom+` WHERE e.workspace_id = $1 AND e.mode = $2 AND e.seq = ANY($3) ORDER BY e.seq`,
			workspaceID, mode, seqs)
		if err != nil {
			return rep, err
		}
		var ns []Event
		for rows.Next() {
			n, err := scanEvent(rows)
			if err != nil {
				rows.Close()
				return rep, err
			}
			ns = append(ns, n)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return rep, err
		}
		var unused int64
		for _, n := range ns {
			if p := checkEvent(n, nil, &unused); p != "" {
				fail(n.Seq, "neighbouring event: "+p)
				continue
			}
			hashes[n.Seq], prevHashes[n.Seq] = n.Hash, n.PrevHash
			rep.Neighbours = append(rep.Neighbours, NeighbourEvent{Seq: n.Seq, Hash: n.Hash})
		}
	}
	if h, ok := hashes[rep.HeadSeq]; !ok || h != rep.HeadHash {
		fail(rep.HeadSeq, "chain head hash differs")
	}
	versions, err := s.publishedVersionsOf(ctx, q, evs)
	if err != nil {
		return rep, err
	}
	ids := make([]uuid.UUID, len(evs))
	for i, e := range evs {
		ids[i] = e.ID
	}
	evidence, err := loadEvidence(ctx, q, ids)
	if err != nil {
		return rep, err
	}
	rep.Links = []ChainLink{}
	for _, e := range evs {
		rep.Events++
		if e.Mode != mode || e.WorkspaceID != workspaceID {
			fail(e.Seq, "event belongs to another chain")
		}
		if e.Seq > rep.HeadSeq {
			fail(e.Seq, "event is beyond the chain head")
		}
		link := ChainLink{Seq: e.Seq}
		if p, ok := hashes[e.Seq-1]; !ok {
			fail(e.Seq, "previous event is missing")
		} else {
			link.PrevEventHash = p
			if p != e.PrevHash {
				fail(e.Seq, "previous hash does not match")
			}
		}
		if e.Seq < rep.HeadSeq {
			if p, ok := prevHashes[e.Seq+1]; !ok {
				fail(e.Seq, "next event is missing")
			} else {
				link.NextPrevHash = p
				if p != e.Hash {
					fail(e.Seq, "next event does not link to this one")
				}
			}
		}
		rep.Links = append(rep.Links, link)
		if p := checkEvent(e, salt, &rep.PersonalChecked); p != "" {
			fail(e.Seq, p)
		}
		if p := versionInEffectProblem(e, versions); p != "" {
			fail(e.Seq, p)
		}
		var ev *eventEvidence
		if x, ok := evidence[e.ID]; ok {
			ev = &x
		}
		if p := evidenceProblem(e, ev, salt != nil, versions, &rep.EvidenceChecked); p != "" {
			fail(e.Seq, p)
		}
	}
	rep.OK = rep.Problem == ""
	return rep, nil
}

// publishedVersionsOf loads the published versions of the documents the
// events are about.
func (s *Store) publishedVersionsOf(ctx context.Context, q Q, evs []Event) (map[uuid.UUID][]publishedVersion, error) {
	out := map[uuid.UUID][]publishedVersion{}
	var docs []uuid.UUID
	for _, e := range evs {
		if _, ok := out[e.DocumentID]; !ok {
			out[e.DocumentID] = nil
			docs = append(docs, e.DocumentID)
		}
	}
	if len(docs) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT document_id, id, number, effective_at, placeholders <> '{}' FROM document_versions
		WHERE document_id = ANY($1) AND status = 'published'`, docs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var doc uuid.UUID
		var v publishedVersion
		if err := rows.Scan(&doc, &v.id, &v.number, &v.effectiveAt, &v.placeholders); err != nil {
			return nil, err
		}
		out[doc] = append(out[doc], v)
	}
	return out, rows.Err()
}

// Stats is a workspace overview.
type Stats struct {
	Documents      int          `json:"documents"`
	PublishedDocs  int          `json:"published_documents"`
	Drafts         int          `json:"drafts"`
	Gates          int          `json:"gates"`
	Customers      int          `json:"customers"`
	OutdatedCusts  int          `json:"customers_outdated"`
	Events30d      int          `json:"events_30d"`
	Accepted30d    int          `json:"accepted_30d"`
	Declined30d    int          `json:"declined_30d"`
	Withdrawn30d   int          `json:"withdrawn_30d"`
	MisconfigGates int          `json:"misconfigured_gates"`
	Daily          []DailyCount `json:"daily"`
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
		(SELECT count(*) FROM gates g WHERE g.workspace_id = $1 AND (
			NOT EXISTS (SELECT 1 FROM gate_documents gd WHERE gd.gate_id = g.id)
			OR EXISTS (SELECT 1 FROM gate_documents gd WHERE gd.gate_id = g.id AND gd.required
				AND NOT EXISTS (SELECT 1 FROM cur WHERE cur.document_id = gd.document_id))))`,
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

// ChainHead is the latest position of one chain.
type ChainHead struct {
	WorkspaceID uuid.UUID
	Mode        Mode
	Seq         int64
	Hash        string
}

// ChainHeads lists the head of every chain.
func (s *Store) ChainHeads(ctx context.Context, q Q) ([]ChainHead, error) {
	rows, err := q.Query(ctx, `SELECT workspace_id, mode, seq, encode(hash, 'hex') FROM chain_heads ORDER BY workspace_id, mode`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ChainHead, error) {
		var h ChainHead
		err := r.Scan(&h.WorkspaceID, &h.Mode, &h.Seq, &h.Hash)
		return h, err
	})
}
