package consent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/placeholder"
	"github.com/kodbrew/openconsentry/internal/store"
)

// ExportVersion is the exact published text referenced by events.
type ExportVersion struct {
	VersionID  uuid.UUID `json:"version_id"`
	Document   string    `json:"document"`
	DocumentID uuid.UUID `json:"document_id"`
	Name       string    `json:"name"`
	Version    int       `json:"version"`
	// EffectiveAt is the time from which the text applied, as the publisher
	// stated it; PublishedAt is when it was published here (server clock).
	EffectiveAt *time.Time `json:"effective_at"`
	PublishedAt *time.Time `json:"published_at"`
	// Backdated is true when the version took effect more than a minute
	// before it was published: a text an earlier system showed.
	Backdated bool            `json:"backdated"`
	Contents  []store.Content `json:"contents"`
}

// Export is a self-contained evidence package for one customer.
type Export struct {
	Format       string                `json:"format"`
	GeneratedAt  time.Time             `json:"generated_at"`
	Workspace    ExportWorkspace       `json:"workspace"`
	Mode         store.Mode            `json:"mode"`
	Customer     store.Customer        `json:"customer"`
	CustomerSalt string                `json:"customer_salt"`
	Current      []store.DocumentState `json:"current_state"`
	Events       []store.Event         `json:"events"`
	Versions     []ExportVersion       `json:"versions"`
	// History lists every published version of the documents the events
	// are about, so the version in effect at any time can be worked out.
	History []VersionTimes `json:"version_history"`
	// Evidence is the filled-in text each decision recorded with a render
	// was about, as stored when it was recorded: one entry per such event.
	Evidence     []ExportEvidence  `json:"evidence"`
	Chain        store.ChainReport `json:"chain"`
	Verification []string          `json:"verification"`
}

// ExportEvidence is the stored evidence of one decision recorded with a
// render: the text the customer was shown, byte for byte, the values it was
// filled in with, and the event's render key. RenderedHTML, PlaceholderValues
// and RenderKey are empty once erased: with the customer, or when the legal
// hold that kept them after the customer's erasure ended.
type ExportEvidence struct {
	EventID           uuid.UUID       `json:"event_id"`
	VersionID         uuid.UUID       `json:"version_id"`
	Language          string          `json:"language"`
	RenderedHTML      string          `json:"rendered_html"`
	PlaceholderValues json.RawMessage `json:"placeholder_values"`
	RenderKey         string          `json:"render_key"`
	ErasedAt          *time.Time      `json:"erased_at"`
	// RetainUntil and RetentionBasis are the legal hold frozen when the
	// decision was recorded (null for none); CustomerErasedAt is set when
	// the customer was erased and the hold kept this evidence.
	RetainUntil      *time.Time `json:"retain_until"`
	RetentionBasis   *string    `json:"retention_basis"`
	CustomerErasedAt *time.Time `json:"customer_erased_at"`
	// Withheld is true when the evidence is kept by its hold after the
	// customer's erasure, but the reader may not see it (only admins may):
	// RenderedHTML, PlaceholderValues and RenderKey are then left out. The
	// server checked them against the chain all the same.
	Withheld bool `json:"withheld,omitempty"`
}

// held reports whether the entry is evidence an erased customer's hold keeps.
func (x ExportEvidence) held() bool { return x.CustomerErasedAt != nil && x.ErasedAt == nil }

// HeldShown counts the entries of an erased customer's held evidence whose
// text and values the export shows. Each such read is audited by the caller.
func (e Export) HeldShown() int {
	n := 0
	for _, x := range e.Evidence {
		if x.held() && !x.Withheld {
			n++
		}
	}
	return n
}

// VersionTimes is one published version of a document involved in an export.
type VersionTimes struct {
	Document    string    `json:"document"`
	DocumentID  uuid.UUID `json:"document_id"`
	VersionID   uuid.UUID `json:"version_id"`
	Version     int       `json:"version"`
	EffectiveAt time.Time `json:"effective_at"`
	PublishedAt time.Time `json:"published_at"`
	Backdated   bool      `json:"backdated"`
}

// ExportWorkspace identifies the workspace.
type ExportWorkspace struct {
	ID   uuid.UUID `json:"id"`
	Slug string    `json:"slug"`
	Name string    `json:"name"`
}

var verificationSteps = []string{
	"For each version content, SHA-256 of the UTF-8 bytes of body_html equals its sha256.",
	"For each event, sha256 equals the sha256 of the referenced version content in the event language.",
	"For each event, SHA-256 of the UTF-8 bytes of canonical equals hash, and canonical contains prev_hash.",
	"The canonical JSON fields equal the event fields (id, seq, customer_id, document, version_id, action, timestamps and the *_hash fields).",
	"Personal values are not in the chain. HMAC-SHA256 keyed with customer_salt (hex-decoded) over the UTF-8 bytes of customer and metadata equals subject_hash and metadata_hash; keyed with the event's network_key over ip and user_agent it equals ip_hash and ua_hash. Erased values and their keys are gone and cannot be checked.",
	"For an imported event, HMAC-SHA256 keyed with customer_salt over the UTF-8 bytes of import_system, one zero byte and import_id equals import_ref (lowercase hex). The import_id is erased with the customer.",
	"Events of this customer are a subset of the workspace chain. chain.links has one entry per event: prev_event_hash is the hash of the chain event at seq-1 (64 zeros for seq 1) and must equal the event's prev_hash; next_prev_hash is the prev_hash of the chain event at seq+1 and must equal the event's hash (absent only for the chain head). chain.neighbours lists the other chain events next to this customer's events (and the chain head) by seq and hash only: this export does not describe other customers' decisions. The server read those neighbours in full and checked that SHA-256 of each one's canonical text equals its hash and that the links above come from that text. An independent check of the neighbours needs a full-chain verification by the operator (openconsentry verify). Within this export, prev_event_hash equals the hash of the event at seq-1 when that event is this customer's own or listed in chain.neighbours. chain.head_seq and chain.head_hash are the latest event of the whole chain at generation time. chain.scope is \"customer\": the server checked this customer's events, their neighbours and the head, not the whole chain.",
	"An event recorded with a presentation (how the application presented the decision) has presentation_method (explicit or clickwrap), action_label (the button the customer pressed), surface (where it was) and document_opened (whether the customer opened this event's document). They are in its canonical JSON after the other fields, document_opened always as true or false; events recorded without a presentation have none of them, so their hashes are as they always were. When the application reported scrolling, the canonical JSON also has document_scrolled_to_end (whether the customer reached the end of this event's document in the reader) and scroll_required (whether the screen asked for that), each only when it was reported. presentation_text says the same in plain words and is not part of the evidence. A clickwrap decision is always an acceptance of a contract or a notice, never of consent.",
	"An event recorded with a filled-in text (a version with placeholders) has rendered_hash and values_hash, and an entry in evidence with the same event_id. Its rendered_html is the text the customer was shown, byte for byte, as the server returned it when it was filled in; it is the stored copy and is never filled in again. With render_key hex-decoded as the HMAC key: HMAC-SHA256 over the 32 bytes of SHA-256 of the UTF-8 bytes of rendered_html equals rendered_hash, and HMAC-SHA256 over the canonical JSON of placeholder_values (object keys sorted at every level, no spaces, no HTML escaping, numbers as they appear in placeholder_values) equals values_hash. The event's sha256 is the hash of the version text before it was filled in, as for any event. retain_until is the legal hold of the evidence, fixed when the decision was recorded (null for none), and retention_basis the reason given for it. Once the customer is erased, rendered_html, placeholder_values and render_key are gone, erased_at is set, and the two hashes cannot be checked; while a hold runs they stay, customer_erased_at says when the customer was erased, and they are erased when retain_until has passed. An export made for someone who may not read an erased customer's held evidence has withheld set on those entries and leaves out their rendered_html, placeholder_values and render_key; the server checked them.",
	"Each version shows effective_at (from when the text applied, as the publisher stated it) and published_at (when it was published, by the server clock, which nobody can set). backdated is true when effective_at is more than one minute before published_at: the text of an earlier system, published so that imported decisions point at the text in force when they were made. version_history lists every published version of the documents involved. A decision recorded in OpenConsentry (source api or client, action accepted or declined) names the version in effect at its recorded_at: the highest-numbered version in version_history whose effective_at is at or before recorded_at, allowing one minute for clock differences. A withdrawal names the version that was accepted, which must have taken effect by its recorded_at.",
}

// ExportCustomer builds the evidence package for one customer. Everything in
// it comes from one snapshot. Its chain check covers this customer's events
// and the chain head only; verifying the whole chain is a separate, costlier
// operation (VerifyChain) that an export does not wait for.
func (s *Service) ExportCustomer(ctx context.Context, sc Scope, customerID uuid.UUID) (Export, error) {
	return s.ExportCustomerFor(ctx, sc, customerID, true)
}

// ExportCustomerFor is ExportCustomer for a reader who may or may not see
// the evidence an erased customer's hold keeps: without showHeld its text,
// values and key are left out (Withheld). Callers audit what is shown
// (Export.HeldShown).
func (s *Service) ExportCustomerFor(ctx context.Context, sc Scope, customerID uuid.UUID, showHeld bool) (Export, error) {
	var exp Export
	err := s.Store.Snapshot(ctx, func(tx pgx.Tx) error {
		var err error
		exp, err = s.exportCustomer(ctx, tx, sc, customerID, showHeld)
		return err
	})
	return exp, err
}

func (s *Service) exportCustomer(ctx context.Context, q pgx.Tx, sc Scope, customerID uuid.UUID, showHeld bool) (Export, error) {
	c, err := s.Store.CustomerByID(ctx, q, sc.Workspace.ID, customerID)
	if err != nil {
		return Export{}, err
	}
	evs, err := s.Store.CustomerEvents(ctx, q, sc.Workspace.ID, c.ID)
	if err != nil {
		return Export{}, err
	}
	cur, err := s.Store.CustomerDocuments(ctx, q, sc.Workspace.ID, c.ID)
	if err != nil {
		return Export{}, err
	}
	seen := map[uuid.UUID]bool{}
	var versions []ExportVersion
	for _, e := range evs {
		if seen[e.VersionID] {
			continue
		}
		seen[e.VersionID] = true
		doc, err := s.Store.DocumentByID(ctx, q, sc.Workspace.ID, e.DocumentID)
		if err != nil {
			return Export{}, err
		}
		v, err := s.Store.VersionByID(ctx, q, e.DocumentID, e.VersionID)
		if err != nil {
			return Export{}, err
		}
		cs, err := s.Store.Contents(ctx, q, v.ID)
		if err != nil {
			return Export{}, err
		}
		versions = append(versions, ExportVersion{
			VersionID: v.ID, Document: doc.Key, DocumentID: doc.ID, Name: doc.Name, Version: v.Number,
			EffectiveAt: v.EffectiveAt, PublishedAt: v.PublishedAt, Backdated: v.Backdated, Contents: cs,
		})
	}
	history := []VersionTimes{}
	seenDoc := map[uuid.UUID]bool{}
	for _, e := range evs {
		if seenDoc[e.DocumentID] {
			continue
		}
		seenDoc[e.DocumentID] = true
		vs, err := s.Store.ListVersions(ctx, q, e.DocumentID)
		if err != nil {
			return Export{}, err
		}
		for i := len(vs) - 1; i >= 0; i-- {
			v := vs[i]
			if v.Status != "published" {
				continue
			}
			history = append(history, VersionTimes{Document: e.DocumentKey, DocumentID: e.DocumentID, VersionID: v.ID, Version: v.Number,
				EffectiveAt: *v.EffectiveAt, PublishedAt: *v.PublishedAt, Backdated: v.Backdated})
		}
	}
	chain, err := s.Store.VerifyCustomerEvents(ctx, q, sc.Workspace.ID, c.Mode, c.Salt, evs)
	if err != nil {
		return Export{}, err
	}
	evidence, err := s.exportEvidence(ctx, q, evs, &chain)
	if err != nil {
		return Export{}, err
	}
	if !showHeld {
		for i, x := range evidence {
			if x.held() {
				evidence[i].RenderedHTML, evidence[i].PlaceholderValues, evidence[i].RenderKey = "", json.RawMessage("null"), ""
				evidence[i].Withheld = true
			}
		}
	}
	if evs == nil {
		evs = []store.Event{}
	}
	if versions == nil {
		versions = []ExportVersion{}
	}
	return Export{
		Format: "openconsentry.export.v1", GeneratedAt: s.Store.Now(),
		Workspace: ExportWorkspace{ID: sc.Workspace.ID, Slug: sc.Workspace.Slug, Name: sc.Workspace.Name},
		Mode:      c.Mode, Customer: c, CustomerSalt: hex.EncodeToString(c.Salt), Current: cur, Events: evs, Versions: versions, History: history,
		Evidence: evidence, Chain: chain,
		Verification: verificationSteps,
	}, nil
}

// exportEvidence reads the stored evidence of the events recorded with a
// render, from event_evidence only: the text is never filled in again. It
// checks each entry the way the verification steps tell a reader to, from
// the exported fields alone, and reports a mismatch in chain.
func (s *Service) exportEvidence(ctx context.Context, q pgx.Tx, evs []store.Event, chain *store.ChainReport) ([]ExportEvidence, error) {
	out := []ExportEvidence{}
	var ids []uuid.UUID
	for _, e := range evs {
		if e.RenderedHash != "" || e.ValuesHash != "" {
			ids = append(ids, e.ID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	stored, err := s.Store.EvidenceOf(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	fail := func(seq int64, p string) {
		if chain.Problem == "" {
			chain.FirstBad, chain.Problem, chain.OK = seq, p, false
		}
	}
	for _, e := range evs {
		if e.RenderedHash == "" && e.ValuesHash == "" {
			continue
		}
		ev, ok := stored[e.ID]
		if !ok {
			fail(e.Seq, "evidence of the filled-in text is missing")
			continue
		}
		x := ExportEvidence{EventID: ev.EventID, VersionID: ev.VersionID, Language: ev.Language, RenderedHTML: ev.HTML,
			RenderKey: hex.EncodeToString(ev.RenderKey), ErasedAt: ev.ErasedAt,
			RetainUntil: ev.RetainUntil, RetentionBasis: ev.HoldBasis, CustomerErasedAt: ev.CustomerErasedAt}
		if ev.Values != nil {
			x.PlaceholderValues = json.RawMessage(ev.Values)
		} else {
			x.PlaceholderValues = json.RawMessage("null")
		}
		out = append(out, x)
		if ev.ErasedAt != nil {
			continue
		}
		if p := exportEvidenceProblem(e, x); p != "" {
			fail(e.Seq, p)
		}
	}
	return out, nil
}

// exportEvidenceProblem recomputes an event's rendered_hash and values_hash
// from an export's evidence entry, as the verification steps describe.
func exportEvidenceProblem(e store.Event, x ExportEvidence) string {
	if x.VersionID != e.VersionID || x.Language != e.Language {
		return "evidence names another version or language"
	}
	key, err := hex.DecodeString(x.RenderKey)
	if err != nil || len(key) == 0 {
		return "evidence has no render key"
	}
	canon, err := placeholder.CanonicalValues(x.PlaceholderValues)
	if err != nil {
		return "evidence values are not a JSON object"
	}
	text := sha256.Sum256([]byte(x.RenderedHTML))
	r, v := store.RenderHashes(key, text[:], canon)
	if r != e.RenderedHash || v != e.ValuesHash {
		return "evidence does not match its hashes"
	}
	return ""
}
