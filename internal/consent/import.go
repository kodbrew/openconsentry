package consent

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/store"
)

// MaxImportBatch is the largest number of events one import request may carry.
const MaxImportBatch = 1000

// ImportInput carries decisions recorded by another system before OpenConsentry.
type ImportInput struct {
	// System names the source, e.g. "legacy-crm". With each event's id it
	// identifies the decision, so re-running an import never duplicates it.
	System string        `json:"system"`
	Events []ImportEvent `json:"events"`
}

// ImportEvent is one past decision.
type ImportEvent struct {
	ID         string          `json:"id"`
	Customer   string          `json:"customer"`
	Document   string          `json:"document"`
	Version    int             `json:"version"`
	Action     string          `json:"action"` // accepted | declined | withdrawn
	OccurredAt time.Time       `json:"occurred_at"`
	Language   string          `json:"language"`
	Gate       string          `json:"gate"`
	IP         string          `json:"ip"`
	UserAgent  string          `json:"user_agent"`
	Metadata   json.RawMessage `json:"metadata"`
}

// ImportResult reports what happened to each event, in request order.
type ImportResult struct {
	Imported int                `json:"imported"`
	Existing int                `json:"existing"`
	Events   []ImportedEventRef `json:"events"`
}

// ImportedEventRef links a source event to the stored one.
type ImportedEventRef struct {
	ID      string    `json:"id"`
	Status  string    `json:"status"` // imported | existing
	EventID uuid.UUID `json:"event_id"`
	Seq     int64     `json:"seq"`
}

// validImportID accepts 1-200 printable characters without spaces. Ids should
// be opaque (a row number or a random id) rather than an email or a name; the
// id is kept in the erasable import_refs table, and the chain holds only its
// HMAC.
func validImportID(id string) bool {
	if !utf8.ValidString(id) {
		return false
	}
	n := 0
	for _, r := range id {
		if r == ' ' || !unicode.IsPrint(r) {
			return false
		}
		n++
	}
	return n >= 1 && n <= 200
}

// Import appends past decisions to the chain in request order. Each keeps its
// original time as occurred_at, is marked source "import" with the system and
// id it came from, and is hashed like any other event. An imported decision
// becomes a customer's current state only when the customer has no decision
// recorded here and it is the newest imported one, so an import never
// overrides a decision made in OpenConsentry.
// The batch is all or nothing.
func (s *Service) Import(ctx context.Context, sc Scope, in ImportInput) (ImportResult, error) {
	if !store.ValidKey(in.System) {
		return ImportResult{}, apperr.Invalid("system must be a key like legacy-crm (lowercase letters, digits, - and _)")
	}
	if len(in.Events) == 0 || len(in.Events) > MaxImportBatch {
		return ImportResult{}, apperr.Invalid("between 1 and %d events are required", MaxImportBatch)
	}
	// Without the tombstone key an erased customer's decisions could be
	// imported again unnoticed, so imports do not run at all.
	if len(s.Store.TombstoneKey) < store.MinTombstoneKeyLength {
		return ImportResult{}, store.ErrNoTombstoneKey
	}
	now := s.Store.Now()
	metas := make([]string, len(in.Events))
	seen := map[string]bool{}
	for i, e := range in.Events {
		bad := func(format string, args ...any) error {
			return apperr.Invalid("events[%d]: "+format, append([]any{i}, args...)...).With("index", i)
		}
		if !validImportID(e.ID) {
			return ImportResult{}, bad("id is required (1-200 printable characters, no spaces)")
		}
		if seen[e.ID] {
			return ImportResult{}, bad("id %q appears twice in this request", e.ID)
		}
		seen[e.ID] = true
		if err := store.ValidExternalID(e.Customer); err != nil {
			return ImportResult{}, bad("%s", err.Error())
		}
		if !store.ValidKey(e.Document) || e.Version < 1 {
			return ImportResult{}, bad("document and version are required")
		}
		if e.Action != "accepted" && e.Action != "declined" && e.Action != "withdrawn" {
			return ImportResult{}, bad("action must be accepted, declined or withdrawn")
		}
		if e.OccurredAt.IsZero() || e.OccurredAt.After(now) {
			return ImportResult{}, bad("occurred_at is required and cannot be in the future")
		}
		if e.Gate != "" && !store.ValidKey(e.Gate) {
			return ImportResult{}, bad("gate is not a valid key")
		}
		if !storableText(e.Language) || !storableText(e.IP) || !storableText(e.UserAgent) {
			return ImportResult{}, bad("language, ip and user_agent must be valid UTF-8 without NUL characters")
		}
		md, err := validateMetadata(e.Metadata)
		if err != nil {
			return ImportResult{}, bad("%s", err.Error())
		}
		metas[i] = md
	}

	var res ImportResult
	err := s.Store.Tx(ctx, func(tx pgx.Tx) error {
		res = ImportResult{Events: make([]ImportedEventRef, len(in.Events))}
		var news []store.NewEvent
		var newIdx []int
		var newVersion []int // the version number of each new event, for the placement check
		for i, e := range in.Events {
			occ := e.OccurredAt.UTC().Truncate(time.Microsecond)
			doc, err := s.Store.DocumentByKey(ctx, tx, sc.Workspace.ID, e.Document)
			if err != nil {
				return withIndex(err, i)
			}
			v, err := s.Store.VersionByNumber(ctx, tx, doc.ID, e.Version)
			if err != nil || v.Status != "published" {
				return apperr.Invalid("events[%d]: document %q has no published version %d", i, e.Document, e.Version).With("index", i)
			}
			// Nobody can have decided on a text before it took effect.
			if v.EffectiveAt == nil || v.EffectiveAt.After(now) {
				return apperr.Invalid("events[%d]: version %d of %q is not in effect yet", i, e.Version, e.Document).With("index", i)
			}
			// An imported decision carries no render of the filled-in text.
			if !v.Placeholders.Empty() {
				return withIndex(errRenderRequired(e.Document), i)
			}
			if occ.Before(*v.EffectiveAt) {
				return apperr.Invalid("events[%d]: occurred_at is before version %d of %q took effect (%s)", i, e.Version, e.Document,
					v.EffectiveAt.UTC().Format(time.RFC3339)).With("index", i).With("effective_at", v.EffectiveAt)
			}
			prev, found, err := s.importedEvent(ctx, tx, sc, in.System, e.ID)
			if err != nil {
				return err
			}
			if found {
				if prev.DocumentID != doc.ID || prev.VersionID != v.ID || prev.Action != e.Action || !prev.OccurredAt.Equal(occ) ||
					(prev.PersonalErased == nil && prev.ExternalID != e.Customer) {
					return apperr.Conflict("import_conflict", "events[%d]: %s/%s was already imported with different content", i, in.System, e.ID).
						With("index", i).With("event_id", prev.ID)
				}
				res.Existing++
				res.Events[i] = ImportedEventRef{ID: e.ID, Status: "existing", EventID: prev.ID, Seq: prev.Seq}
				continue
			}
			// The customer this decision belonged to was erased; importing it
			// again would bring them back.
			erased, err := s.Store.IsImportErased(ctx, tx, sc.Workspace.ID, sc.Mode, in.System, e.ID)
			if err != nil {
				return err
			}
			if erased {
				return apperr.Conflict("import_erased", "events[%d]: %s/%s belonged to a customer who was erased, so it cannot be imported again",
					i, in.System, e.ID).With("index", i)
			}
			cs, err := s.Store.Contents(ctx, tx, v.ID)
			if err != nil {
				return err
			}
			c, ok := store.PickContent(cs, NormalizeLanguage(sc.Workspace, e.Language), sc.Workspace.DefaultLanguage)
			if !ok {
				return apperr.Invalid("events[%d]: version %d of %q has no text", i, e.Version, e.Document).With("index", i)
			}
			cust, err := s.Store.EnsureCustomer(ctx, tx, sc.Workspace.ID, sc.Mode, e.Customer)
			if err != nil {
				return withIndex(err, i)
			}
			sum, _ := hex.DecodeString(c.SHA256)
			news = append(news, store.NewEvent{
				Customer: cust, DocumentID: doc.ID, DocumentKey: doc.Key, VersionID: v.ID, VersionNumber: v.Number,
				Language: c.Language, SHA256: sum, Action: e.Action, GateKey: e.Gate, Source: "import",
				IP: clipText(e.IP, 64), UserAgent: clipText(e.UserAgent, 512), Metadata: metas[i], OccurredAt: occ,
				ImportSystem: in.System, ImportID: e.ID,
			})
			newIdx = append(newIdx, i)
			newVersion = append(newVersion, v.Number)
		}
		if len(news) == 0 {
			return nil
		}
		if err := s.checkImportPlacement(ctx, tx, news, newIdx, newVersion); err != nil {
			return err
		}
		evs, err := s.Store.AppendEvents(ctx, tx, sc.Workspace.ID, sc.Mode, news)
		if err != nil {
			return err
		}
		for j, ev := range evs {
			i := newIdx[j]
			res.Imported++
			res.Events[i] = ImportedEventRef{ID: in.Events[i].ID, Status: "imported", EventID: ev.ID, Seq: ev.Seq}
		}
		var keyID *uuid.UUID
		if sc.APIKeyID != uuid.Nil {
			keyID = &sc.APIKeyID
		}
		target := ""
		if keyID != nil {
			target = keyID.String()
		}
		return s.Store.Audit(ctx, tx, &sc.Workspace.ID, store.Actor{Via: store.ViaAPI}, "events.imported", target, map[string]any{
			"system": in.System, "mode": sc.Mode, "imported": res.Imported, "existing": res.Existing,
			"first_seq": evs[0].Seq, "last_seq": evs[len(evs)-1].Seq,
		})
	})
	if err != nil {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "import_refs_pkey" {
			return ImportResult{}, apperr.Conflict("import_in_progress", "another request is importing the same events; retry to see them as existing")
		}
		return ImportResult{}, err
	}
	return res, nil
}

// checkImportPlacement makes sure each new imported decision happened while
// its version was the one in effect: before the next version of the document
// took effect. The documents are share-locked first (after the customers,
// before the chain head, as recording does), so a concurrent publication is
// ordered before or after the check; publishing in turn refuses an effective
// time at or before an imported decision of an earlier version.
func (s *Service) checkImportPlacement(ctx context.Context, tx pgx.Tx, news []store.NewEvent, idx, numbers []int) error {
	var docs []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, n := range news {
		if !seen[n.DocumentID] {
			seen[n.DocumentID] = true
			docs = append(docs, n.DocumentID)
		}
	}
	sort.Slice(docs, func(a, b int) bool { return bytes.Compare(docs[a][:], docs[b][:]) < 0 })
	for _, d := range docs {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM documents WHERE id = $1 FOR SHARE`, d); err != nil {
			return err
		}
	}
	for j, n := range news {
		var next int
		var nextEff time.Time
		err := tx.QueryRow(ctx, `SELECT number, effective_at FROM document_versions
			WHERE document_id = $1 AND status = 'published' AND number > $2 ORDER BY number LIMIT 1`,
			n.DocumentID, numbers[j]).Scan(&next, &nextEff)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if !n.OccurredAt.Before(nextEff) {
			i := idx[j]
			return apperr.Invalid("events[%d]: occurred_at is not before version %d of %q took effect (%s), so the customer saw that version, not version %d",
				i, next, n.DocumentKey, nextEff.UTC().Format(time.RFC3339), numbers[j]).
				With("index", i).With("next_version", next).With("next_effective_at", nextEff)
		}
	}
	return nil
}

func (s *Service) importedEvent(ctx context.Context, q store.Q, sc Scope, system, id string) (store.Event, bool, error) {
	e, err := s.Store.ImportedEvent(ctx, q, sc.Workspace.ID, sc.Mode, system, id)
	if apperr.Is(err, "not_found") {
		return store.Event{}, false, nil
	}
	return e, err == nil, err
}

func withIndex(err error, i int) error {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.With("index", i)
	}
	return err
}
