package store

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// Customer is an end user of a workspace's application.
type Customer struct {
	ID          uuid.UUID  `json:"id"`
	WorkspaceID uuid.UUID  `json:"workspace_id"`
	Mode        Mode       `json:"mode"`
	ExternalID  string     `json:"external_id"`
	DisplayName string     `json:"display_name"`
	Email       string     `json:"email"`
	Salt        []byte     `json:"-"`
	ErasedAt    *time.Time `json:"erased_at"`
	CreatedAt   time.Time  `json:"created_at"`
	LastSeenAt  time.Time  `json:"last_seen_at"`
}

const custCols = `id, workspace_id, mode, external_id, display_name, email, salt, erased_at, created_at, last_seen_at`

func scanCustomer(r pgx.Row) (Customer, error) {
	var c Customer
	err := r.Scan(&c.ID, &c.WorkspaceID, &c.Mode, &c.ExternalID, &c.DisplayName, &c.Email, &c.Salt, &c.ErasedAt, &c.CreatedAt, &c.LastSeenAt)
	return c, err
}

func newSalt() []byte {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

// ValidExternalID checks a customer id supplied by an application.
func ValidExternalID(id string) error {
	if strings.HasPrefix(id, "erased:") {
		return apperr.Invalid("customer ids starting with \"erased:\" are reserved")
	}
	if id == "" || len(id) > 200 || strings.TrimSpace(id) != id {
		return apperr.Invalid("customer must be 1-200 characters without surrounding spaces")
	}
	if !utf8.ValidString(id) {
		return apperr.Invalid("customer must be valid UTF-8")
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return apperr.Invalid("customer contains control characters")
		}
	}
	return nil
}

// EnsureCustomer returns the customer, creating it on first sight and refreshing last_seen_at.
func (s *Store) EnsureCustomer(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, externalID string) (Customer, error) {
	if err := ValidExternalID(externalID); err != nil {
		return Customer{}, err
	}
	c, err := scanCustomer(q.QueryRow(ctx, `INSERT INTO customers (workspace_id, mode, external_id, salt) VALUES ($1, $2, $3, $4)
		ON CONFLICT (workspace_id, mode, external_id) DO UPDATE SET last_seen_at = now()
		RETURNING `+custCols, workspaceID, mode, externalID, newSalt()))
	return c, err
}

// CustomerByExternalID loads a customer.
func (s *Store) CustomerByExternalID(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, externalID string) (Customer, error) {
	if reservedID(externalID) {
		return Customer{}, notFound(pgx.ErrNoRows, "customer")
	}
	c, err := scanCustomer(q.QueryRow(ctx, `SELECT `+custCols+` FROM customers WHERE workspace_id = $1 AND mode = $2 AND external_id = $3`,
		workspaceID, mode, externalID))
	return c, notFound(err, "customer")
}

// reservedID reports whether externalID is an erased customer's internal id
// ("erased:<random>"). Apps never sent it, so a lookup by it is not found: an
// erased customer's kept evidence is reached only through the evidence lookup.
func reservedID(externalID string) bool { return strings.HasPrefix(externalID, "erased:") }

// LockCustomerByExternalID loads and row-locks a customer until the transaction ends.
func (s *Store) LockCustomerByExternalID(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, externalID string) (Customer, error) {
	if reservedID(externalID) {
		return Customer{}, notFound(pgx.ErrNoRows, "customer")
	}
	c, err := scanCustomer(q.QueryRow(ctx, `SELECT `+custCols+` FROM customers WHERE workspace_id = $1 AND mode = $2 AND external_id = $3 FOR UPDATE`,
		workspaceID, mode, externalID))
	return c, notFound(err, "customer")
}

// CustomerByID loads a customer.
func (s *Store) CustomerByID(ctx context.Context, q Q, workspaceID uuid.UUID, id uuid.UUID) (Customer, error) {
	c, err := scanCustomer(q.QueryRow(ctx, `SELECT `+custCols+` FROM customers WHERE workspace_id = $1 AND id = $2`, workspaceID, id))
	return c, notFound(err, "customer")
}

// CustomerProfile holds optional display fields.
type CustomerProfile struct {
	DisplayName *string `json:"display_name"`
	Email       *string `json:"email"`
}

// UpdateCustomerProfile sets display fields, creating the customer if needed.
func (s *Store) UpdateCustomerProfile(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, externalID string, p CustomerProfile) (Customer, error) {
	c, err := s.EnsureCustomer(ctx, q, workspaceID, mode, externalID)
	if err != nil {
		return c, err
	}
	name, email := c.DisplayName, c.Email
	if p.DisplayName != nil {
		name = strings.TrimSpace(*p.DisplayName)
	}
	if p.Email != nil {
		email = NormalizeEmail(*p.Email)
	}
	c, err = scanCustomer(q.QueryRow(ctx, `UPDATE customers SET display_name = $2, email = $3 WHERE id = $1 AND erased_at IS NULL RETURNING `+custCols, c.ID, name, email))
	if isCheck(err) {
		return c, apperr.Invalid("display name or email is too long")
	}
	return c, err
}

// CustomerFilter narrows a customer list.
type CustomerFilter struct {
	Mode       Mode
	Search     string
	Status     string // "", "outdated", "current"
	DocumentID *uuid.UUID
	DocStatus  string // with DocumentID: "accepted", "outdated", "declined", "withdrawn", "none"
	Before     *time.Time
	Limit      int
}

// CustomerRow is a list row.
type CustomerRow struct {
	Customer
	Accepted int `json:"accepted"`
	Outdated int `json:"outdated"`
	Declined int `json:"declined"`
}

// current_versions yields the current version id per document of a workspace.
const currentVersionsCTE = `cur AS (
	SELECT DISTINCT ON (v.document_id) v.document_id, v.id AS version_id, v.number
	FROM document_versions v
	WHERE v.workspace_id = $1 AND v.status = 'published' AND v.effective_at <= now()
	ORDER BY v.document_id, v.number DESC)`

// ListCustomers lists customers with a status summary, newest activity first.
func (s *Store) ListCustomers(ctx context.Context, q Q, workspaceID uuid.UUID, f CustomerFilter) ([]CustomerRow, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	args := []any{workspaceID, f.Mode, f.Limit}
	where := []string{"c.workspace_id = $1", "c.mode = $2"}
	if s := strings.TrimSpace(f.Search); s != "" {
		args = append(args, "%"+escapeLike(strings.ToLower(s))+"%")
		n := len(args)
		where = append(where, "(lower(c.external_id) LIKE $"+itoa(n)+" OR lower(c.email) LIKE $"+itoa(n)+" OR lower(c.display_name) LIKE $"+itoa(n)+")")
	}
	if f.Before != nil {
		args = append(args, *f.Before)
		where = append(where, "c.last_seen_at < $"+itoa(len(args)))
	}
	switch f.Status {
	case "outdated":
		where = append(where, "st.outdated > 0")
	case "current":
		where = append(where, "st.outdated = 0")
	}
	if f.DocumentID != nil {
		args = append(args, *f.DocumentID)
		n := itoa(len(args))
		switch f.DocStatus {
		case "accepted":
			where = append(where, "EXISTS (SELECT 1 FROM customer_documents cd JOIN cur ON cur.document_id = cd.document_id AND cur.version_id = cd.version_id WHERE cd.customer_id = c.id AND cd.document_id = $"+n+" AND cd.action = 'accepted')")
		case "outdated":
			where = append(where, "EXISTS (SELECT 1 FROM customer_documents cd JOIN cur ON cur.document_id = cd.document_id AND cur.version_id <> cd.version_id WHERE cd.customer_id = c.id AND cd.document_id = $"+n+" AND cd.action = 'accepted')")
		case "declined", "withdrawn":
			where = append(where, "EXISTS (SELECT 1 FROM customer_documents cd WHERE cd.customer_id = c.id AND cd.document_id = $"+n+" AND cd.action = '"+f.DocStatus+"')")
		case "none":
			where = append(where, "NOT EXISTS (SELECT 1 FROM customer_documents cd WHERE cd.customer_id = c.id AND cd.document_id = $"+n+")")
		default:
			where = append(where, "EXISTS (SELECT 1 FROM customer_documents cd WHERE cd.customer_id = c.id AND cd.document_id = $"+n+")")
		}
	}
	sql := `WITH ` + currentVersionsCTE + `
	SELECT c.id, c.workspace_id, c.mode, c.external_id, c.display_name, c.email, c.erased_at, c.created_at, c.last_seen_at,
		st.accepted, st.outdated, st.declined
	FROM customers c
	CROSS JOIN LATERAL (
		SELECT
			count(*) FILTER (WHERE cd.action = 'accepted' AND cur.version_id = cd.version_id) AS accepted,
			count(*) FILTER (WHERE cd.action = 'accepted' AND cur.version_id IS DISTINCT FROM cd.version_id) AS outdated,
			count(*) FILTER (WHERE cd.action IN ('declined', 'withdrawn')) AS declined
		FROM customer_documents cd LEFT JOIN cur ON cur.document_id = cd.document_id
		WHERE cd.customer_id = c.id) st
	WHERE ` + strings.Join(where, " AND ") + `
	ORDER BY c.last_seen_at DESC, c.id LIMIT $3`
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (CustomerRow, error) {
		var c CustomerRow
		err := r.Scan(&c.ID, &c.WorkspaceID, &c.Mode, &c.ExternalID, &c.DisplayName, &c.Email, &c.ErasedAt, &c.CreatedAt, &c.LastSeenAt,
			&c.Accepted, &c.Outdated, &c.Declined)
		return c, err
	})
}

// DocumentState is a customer's latest decision on a document.
type DocumentState struct {
	DocumentID     uuid.UUID  `json:"document_id"`
	DocumentKey    string     `json:"document_key"`
	DocumentName   string     `json:"document_name"`
	Action         string     `json:"action"` // accepted, declined, withdrawn, "" (never decided)
	VersionID      *uuid.UUID `json:"version_id"`
	VersionNumber  *int       `json:"version_number"`
	CurrentVersion *int       `json:"current_version"`
	IsCurrent      bool       `json:"is_current"`
	EventID        *uuid.UUID `json:"event_id"`
	DecidedAt      *time.Time `json:"decided_at"`
}

// CustomerDocuments returns the customer's state for every non-archived document plus archived ones they decided on.
func (s *Store) CustomerDocuments(ctx context.Context, q Q, workspaceID, customerID uuid.UUID) ([]DocumentState, error) {
	rows, err := q.Query(ctx, `WITH `+currentVersionsCTE+`
	SELECT d.id, d.key, d.name, coalesce(cd.action, ''), cd.version_id, cd.version_number, cur.number,
		cd.event_id, cd.updated_at
	FROM documents d
	LEFT JOIN customer_documents cd ON cd.document_id = d.id AND cd.customer_id = $2
	LEFT JOIN cur ON cur.document_id = d.id
	WHERE d.workspace_id = $1 AND (d.archived_at IS NULL OR cd.customer_id IS NOT NULL)
	ORDER BY d.name`, workspaceID, customerID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (DocumentState, error) {
		var d DocumentState
		err := r.Scan(&d.DocumentID, &d.DocumentKey, &d.DocumentName, &d.Action, &d.VersionID, &d.VersionNumber,
			&d.CurrentVersion, &d.EventID, &d.DecidedAt)
		d.IsCurrent = d.VersionNumber != nil && d.CurrentVersion != nil && *d.VersionNumber == *d.CurrentVersion
		return d, err
	})
}

// LatestDecision returns a customer's latest decision on one document (zero value if none).
func (s *Store) LatestDecision(ctx context.Context, q Q, customerID, documentID uuid.UUID) (action string, versionID uuid.UUID, eventID uuid.UUID, err error) {
	err = q.QueryRow(ctx, `SELECT action, version_id, event_id FROM customer_documents WHERE customer_id = $1 AND document_id = $2`,
		customerID, documentID).Scan(&action, &versionID, &eventID)
	if err == pgx.ErrNoRows {
		return "", uuid.Nil, uuid.Nil, nil
	}
	return
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// ClientToken is a short-lived browser token bound to one customer.
type ClientToken struct {
	WorkspaceID uuid.UUID
	Mode        Mode
	CustomerID  uuid.UUID
	// APIKeyID is the server key that issued the token.
	APIKeyID  uuid.UUID
	ExpiresAt time.Time
}

// CreateClientToken stores a hashed client token.
func (s *Store) CreateClientToken(ctx context.Context, q Q, hash []byte, c Customer, apiKeyID uuid.UUID, ttl time.Duration) (time.Time, error) {
	exp := s.Now().Add(ttl)
	_, err := q.Exec(ctx, `INSERT INTO client_tokens (token_hash, workspace_id, mode, customer_id, api_key_id, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)`, hash, c.WorkspaceID, c.Mode, c.ID, apiKeyID, exp)
	return exp, err
}

// ClientTokenByHash resolves a live token of a non-archived workspace.
func (s *Store) ClientTokenByHash(ctx context.Context, q Q, hash []byte) (ClientToken, error) {
	var t ClientToken
	err := q.QueryRow(ctx, `SELECT t.workspace_id, t.mode, t.customer_id, t.api_key_id, t.expires_at
		FROM client_tokens t JOIN workspaces w ON w.id = t.workspace_id JOIN api_keys k ON k.id = t.api_key_id
		WHERE t.token_hash = $1 AND t.expires_at > now() AND w.archived_at IS NULL AND k.revoked_at IS NULL`, hash).
		Scan(&t.WorkspaceID, &t.Mode, &t.CustomerID, &t.APIKeyID, &t.ExpiresAt)
	return t, notFound(err, "client token")
}

// EraseCustomer removes a customer's personal data: their id, profile, salt,
// the raw values of their events, the source ids of their imported events,
// their renders, and the text, values and key of their decisions' evidence.
// Decisions and the chain remain, unlinkable.
//
// Evidence whose legal hold (retain_until, frozen from the document's
// evidence retention when the decision was recorded) has not ended is kept
// instead: it is marked held and gets a keyed lookup of the customer's id
// (see EvidenceLookup), so the application can still find it. The hourly
// ApplyEvidenceRetention clears it when the hold ends. It returns the number
// of evidence rows kept.
//
// Each imported source id leaves a tombstone (see ImportTombstone), so that
// importing the same decision again cannot bring the person back. Erasing a
// customer with imported decisions, or with evidence on hold, fails without
// a tombstone key.
func (s *Store) EraseCustomer(ctx context.Context, q Q, workspaceID, customerID uuid.UUID) (int64, error) {
	var mode Mode
	var externalID string
	err := q.QueryRow(ctx, `UPDATE customers c SET external_id = 'erased:' || c.id::text, display_name = '', email = '',
		salt = NULL, erased_at = now()
		FROM (SELECT id, external_id FROM customers WHERE workspace_id = $1 AND id = $2 AND erased_at IS NULL FOR UPDATE) old
		WHERE c.id = old.id RETURNING c.mode, old.external_id`,
		workspaceID, customerID).Scan(&mode, &externalID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, apperr.NotFound("customer")
	}
	if err != nil {
		return 0, err
	}
	if err := s.tombstoneImports(ctx, q, workspaceID, mode, customerID); err != nil {
		return 0, err
	}
	if _, err := q.Exec(ctx, `UPDATE event_personal SET external_id = NULL, ip = NULL, user_agent = NULL, network_key = NULL, metadata = NULL,
		erased_at = now(), network_erased_at = coalesce(network_erased_at, now()) WHERE customer_id = $1`, customerID); err != nil {
		return 0, err
	}
	held, err := s.holdEvidence(ctx, q, workspaceID, mode, customerID, externalID)
	if err != nil {
		return 0, err
	}
	// The text and values of the customer's other filled-in decisions, and
	// their render keys: without the key, rendered_hash and values_hash in
	// the chain cannot be tested against guessed values.
	if _, err := q.Exec(ctx, `UPDATE event_evidence v SET render_key = NULL, rendered_html = NULL, placeholder_values = NULL,
		erased_at = now() FROM consent_events e WHERE e.id = v.event_id AND e.customer_id = $1 AND v.erased_at IS NULL
		AND v.customer_erased_at IS NULL`, customerID); err != nil {
		return 0, err
	}
	// Renders made for the customer, and those their decisions used.
	if _, err := q.Exec(ctx, `DELETE FROM document_renders WHERE customer_id = $1
		OR used_by_event_id IN (SELECT id FROM consent_events WHERE customer_id = $1)`, customerID); err != nil {
		return 0, err
	}
	// Source ids of imported decisions may be personal too; the chain keeps
	// only their HMAC, which links to nothing once the salt is gone.
	if _, err := q.Exec(ctx, `DELETE FROM import_refs WHERE customer_id = $1`, customerID); err != nil {
		return 0, err
	}
	_, err = q.Exec(ctx, `DELETE FROM client_tokens WHERE customer_id = $1`, customerID)
	return held, err
}

// ApplyNetworkRetention clears raw IP and User-Agent values older than each
// workspace's network_retention_days. It returns the number of events changed.
func (s *Store) ApplyNetworkRetention(ctx context.Context, q Q) (int64, error) {
	tag, err := q.Exec(ctx, `UPDATE event_personal p SET ip = NULL, user_agent = NULL, network_key = NULL, network_erased_at = now()
		FROM consent_events e JOIN workspaces w ON w.id = e.workspace_id
		WHERE p.event_id = e.id AND p.network_erased_at IS NULL AND w.network_retention_days IS NOT NULL
		  AND p.recorded_at < now() - make_interval(days => w.network_retention_days)`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
