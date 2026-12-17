package store

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// Gate is a named point in an application where consent is checked.
type Gate struct {
	ID          uuid.UUID `json:"id"`
	WorkspaceID uuid.UUID `json:"workspace_id"`
	Key         string    `json:"key"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	// RequireScrollToEnd asks the gate's reader to unlock a document's
	// checkbox only once the customer reached the end of its text. The app
	// may override it per screen; the server records, it does not enforce.
	RequireScrollToEnd bool           `json:"require_scroll_to_end"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
	Documents          []GateDocument `json:"documents"`
}

// GateDocument links a document to a gate.
type GateDocument struct {
	DocumentID  uuid.UUID `json:"document_id"`
	DocumentKey string    `json:"document_key"`
	Name        string    `json:"name"`
	Required    bool      `json:"required"`
	Position    int       `json:"position"`
}

// GateInput holds editable gate fields.
type GateInput struct {
	Key         string             `json:"key"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Documents   []GateDocumentSpec `json:"documents"`
	// RequireScrollToEnd is false when a gate is created without it and
	// unchanged when an update leaves it out.
	RequireScrollToEnd *bool `json:"require_scroll_to_end,omitempty"`
}

// GateDocumentSpec selects a document for a gate.
type GateDocumentSpec struct {
	DocumentID uuid.UUID `json:"document_id"`
	Required   bool      `json:"required"`
}

const gateCols = `id, workspace_id, key, name, description, require_scroll_to_end, created_at, updated_at`

func scanGate(r pgx.Row) (Gate, error) {
	var g Gate
	err := r.Scan(&g.ID, &g.WorkspaceID, &g.Key, &g.Name, &g.Description, &g.RequireScrollToEnd, &g.CreatedAt, &g.UpdatedAt)
	return g, err
}

func (in *GateInput) normalize() error {
	in.Key = strings.TrimSpace(strings.ToLower(in.Key))
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if !ValidKey(in.Key) {
		return apperr.Invalid("key must be lowercase letters, digits, dashes or underscores")
	}
	if in.Name == "" || len(in.Name) > 160 || len(in.Description) > 1000 {
		return apperr.Invalid("name is required (max 160 characters)")
	}
	seen := map[uuid.UUID]bool{}
	for _, d := range in.Documents {
		if seen[d.DocumentID] {
			return apperr.Invalid("a document appears twice in the gate")
		}
		seen[d.DocumentID] = true
	}
	return nil
}

// CreateGate inserts a gate.
func (s *Store) CreateGate(ctx context.Context, q Q, workspaceID uuid.UUID, in GateInput) (Gate, error) {
	if err := in.normalize(); err != nil {
		return Gate{}, err
	}
	scroll := in.RequireScrollToEnd != nil && *in.RequireScrollToEnd
	g, err := scanGate(q.QueryRow(ctx, `INSERT INTO gates (workspace_id, key, name, description, require_scroll_to_end)
		VALUES ($1, $2, $3, $4, $5) RETURNING `+gateCols, workspaceID, in.Key, in.Name, in.Description, scroll))
	if isUnique(err) {
		return g, apperr.Conflict("key_taken", "a gate with this key already exists")
	}
	if err != nil {
		return g, err
	}
	if err := s.setGateDocuments(ctx, q, workspaceID, g.ID, in.Documents); err != nil {
		return g, err
	}
	return s.GateByID(ctx, q, workspaceID, g.ID)
}

// UpdateGate changes a gate's name, description, documents and, when given,
// its scroll setting. The key is immutable.
func (s *Store) UpdateGate(ctx context.Context, q Q, workspaceID, id uuid.UUID, in GateInput) (Gate, error) {
	cur, err := s.GateByID(ctx, q, workspaceID, id)
	if err != nil {
		return cur, err
	}
	in.Key = cur.Key
	if err := in.normalize(); err != nil {
		return cur, err
	}
	scroll := cur.RequireScrollToEnd
	if in.RequireScrollToEnd != nil {
		scroll = *in.RequireScrollToEnd
	}
	if _, err := q.Exec(ctx, `UPDATE gates SET name = $3, description = $4, require_scroll_to_end = $5, updated_at = now()
		WHERE workspace_id = $1 AND id = $2`, workspaceID, id, in.Name, in.Description, scroll); err != nil {
		return cur, err
	}
	if err := s.setGateDocuments(ctx, q, workspaceID, id, in.Documents); err != nil {
		return cur, err
	}
	return s.GateByID(ctx, q, workspaceID, id)
}

func (s *Store) setGateDocuments(ctx context.Context, q Q, workspaceID, gateID uuid.UUID, docs []GateDocumentSpec) error {
	if _, err := q.Exec(ctx, `DELETE FROM gate_documents WHERE gate_id = $1`, gateID); err != nil {
		return err
	}
	for i, d := range docs {
		doc, err := s.DocumentByID(ctx, q, workspaceID, d.DocumentID)
		if err != nil {
			return err
		}
		if doc.ArchivedAt != nil {
			return apperr.Conflict("document_archived", "document %q is archived", doc.Key)
		}
		if _, err := q.Exec(ctx, `INSERT INTO gate_documents (workspace_id, gate_id, document_id, required, position)
			VALUES ($1, $2, $3, $4, $5)`, workspaceID, gateID, d.DocumentID, d.Required, i); err != nil {
			return err
		}
	}
	return nil
}

// DeleteGate removes a gate. Evidence keeps the gate key as text.
func (s *Store) DeleteGate(ctx context.Context, q Q, workspaceID, id uuid.UUID) error {
	tag, err := q.Exec(ctx, `DELETE FROM gates WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	if err == nil && tag.RowsAffected() == 0 {
		return apperr.NotFound("gate")
	}
	return err
}

// LockGateByID loads a gate with its documents after locking its row FOR
// UPDATE, so the caller sees the values a following UpdateGate changes.
func (s *Store) LockGateByID(ctx context.Context, q Q, workspaceID, id uuid.UUID) (Gate, error) {
	g, err := scanGate(q.QueryRow(ctx, `SELECT `+gateCols+` FROM gates WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, workspaceID, id))
	if err != nil {
		return g, notFound(err, "gate")
	}
	g.Documents, err = s.gateDocuments(ctx, q, g.ID)
	return g, err
}

// GateByID loads a gate with its documents.
func (s *Store) GateByID(ctx context.Context, q Q, workspaceID, id uuid.UUID) (Gate, error) {
	g, err := scanGate(q.QueryRow(ctx, `SELECT `+gateCols+` FROM gates WHERE workspace_id = $1 AND id = $2`, workspaceID, id))
	if err != nil {
		return g, notFound(err, "gate")
	}
	g.Documents, err = s.gateDocuments(ctx, q, g.ID)
	return g, err
}

// GateByKey loads a gate with its documents.
func (s *Store) GateByKey(ctx context.Context, q Q, workspaceID uuid.UUID, key string) (Gate, error) {
	g, err := scanGate(q.QueryRow(ctx, `SELECT `+gateCols+` FROM gates WHERE workspace_id = $1 AND key = $2`, workspaceID, key))
	if err != nil {
		return g, notFound(err, "gate")
	}
	g.Documents, err = s.gateDocuments(ctx, q, g.ID)
	return g, err
}

// ShareLockGateByKey loads a gate with its documents after locking its row
// FOR SHARE, so its membership cannot change until the transaction ends:
// UpdateGate and DeleteGate write the gate row before its documents.
func (s *Store) ShareLockGateByKey(ctx context.Context, q Q, workspaceID uuid.UUID, key string) (Gate, error) {
	g, err := scanGate(q.QueryRow(ctx, `SELECT `+gateCols+` FROM gates WHERE workspace_id = $1 AND key = $2 FOR SHARE`, workspaceID, key))
	if err != nil {
		return g, notFound(err, "gate")
	}
	g.Documents, err = s.gateDocuments(ctx, q, g.ID)
	return g, err
}

func (s *Store) gateDocuments(ctx context.Context, q Q, gateID uuid.UUID) ([]GateDocument, error) {
	rows, err := q.Query(ctx, `SELECT d.id, d.key, d.name, gd.required, gd.position
		FROM gate_documents gd JOIN documents d ON d.id = gd.document_id
		WHERE gd.gate_id = $1 ORDER BY gd.position, d.key`, gateID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (GateDocument, error) {
		var d GateDocument
		err := r.Scan(&d.DocumentID, &d.DocumentKey, &d.Name, &d.Required, &d.Position)
		return d, err
	})
}

// ListGates returns all gates of a workspace with their documents.
func (s *Store) ListGates(ctx context.Context, q Q, workspaceID uuid.UUID) ([]Gate, error) {
	rows, err := q.Query(ctx, `SELECT `+gateCols+` FROM gates WHERE workspace_id = $1 ORDER BY name`, workspaceID)
	if err != nil {
		return nil, err
	}
	gs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Gate, error) { return scanGate(r) })
	if err != nil {
		return nil, err
	}
	for i := range gs {
		if gs[i].Documents, err = s.gateDocuments(ctx, q, gs[i].ID); err != nil {
			return nil, err
		}
	}
	return gs, nil
}
