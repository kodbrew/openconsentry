package consent

import (
	"context"
	"encoding/hex"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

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
	Chain        store.ChainReport     `json:"chain"`
	Verification []string              `json:"verification"`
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
	"Events of this customer are a subset of the workspace chain. chain.links has one entry per event: prev_event_hash is the stored hash of the chain event at seq-1 and must equal the event's prev_hash (64 zeros for seq 1); next_prev_hash is the stored prev_hash of the chain event at seq+1 and must equal the event's hash (absent only for the chain head). chain.head_seq and chain.head_hash are the latest event of the whole chain at generation time. chain.scope is \"customer\": the server checked this customer's events, their neighbours and the head, not the whole chain.",
	"Each version shows effective_at (from when the text applied, as the publisher stated it) and published_at (when it was published, by the server clock, which nobody can set). backdated is true when effective_at is more than one minute before published_at: the text of an earlier system, published so that imported decisions point at the text in force when they were made. A decision recorded in OpenConsentry (source api or client) names the version in effect at its recorded_at.",
}

// ExportCustomer builds the evidence package for one customer. Everything in
// it comes from one snapshot. Its chain check covers this customer's events
// and the chain head only; verifying the whole chain is a separate, costlier
// operation (VerifyChain) that an export does not wait for.
func (s *Service) ExportCustomer(ctx context.Context, sc Scope, customerID uuid.UUID) (Export, error) {
	var exp Export
	err := s.Store.Snapshot(ctx, func(tx pgx.Tx) error {
		var err error
		exp, err = s.exportCustomer(ctx, tx, sc, customerID)
		return err
	})
	return exp, err
}

func (s *Service) exportCustomer(ctx context.Context, q pgx.Tx, sc Scope, customerID uuid.UUID) (Export, error) {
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
	chain, err := s.Store.VerifyCustomerEvents(ctx, q, sc.Workspace.ID, c.Mode, c.Salt, evs)
	if err != nil {
		return Export{}, err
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
		Mode:      c.Mode, Customer: c, CustomerSalt: hex.EncodeToString(c.Salt), Current: cur, Events: evs, Versions: versions, Chain: chain,
		Verification: verificationSteps,
	}, nil
}
