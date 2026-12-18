package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// Through what an audited change came.
const (
	ViaPanel  = "panel"  // a signed-in person in the panel
	ViaToken  = "token"  // a management token
	ViaCLI    = "cli"    // the server's command line
	ViaAPI    = "api"    // an application key on /v1
	ViaSystem = "system" // the server itself (single sign-on group sync, for example)
)

// Actor is who made a change: a user, a management token, or neither.
type Actor struct {
	UserID  *uuid.UUID
	TokenID *uuid.UUID
	Via     string
}

// UserActor is a person acting in the panel; a nil id is nobody.
func UserActor(id *uuid.UUID) Actor { return Actor{UserID: id, Via: ViaPanel} }

// TokenActor is a management token.
func TokenActor(id uuid.UUID) Actor { return Actor{TokenID: &id, Via: ViaToken} }

func (a *Actor) user() *uuid.UUID {
	if a == nil {
		return nil
	}
	return a.UserID
}

func (a *Actor) token() *uuid.UUID {
	if a == nil {
		return nil
	}
	return a.TokenID
}

// Management token scopes. A token stores the expanded list, never a role.
const (
	ScopeRead             = "read"
	ScopeDocumentsWrite   = "documents:write"
	ScopeDocumentsPublish = "documents:publish"
	ScopeGatesWrite       = "gates:write"
	ScopeAppearanceWrite  = "appearance:write"
	ScopeEvidenceVerify   = "evidence:verify"
	ScopeKeysWrite        = "keys:write"
	ScopeSettingsWrite    = "settings:write"
	ScopeAuditRead        = "audit:read"
	// ScopeWorkspacesWrite creates, changes and archives workspaces; only
	// instance tokens carry it.
	ScopeWorkspacesWrite = "workspaces:write"
)

// scopeRoles maps each workspace scope to the lowest panel role that has it.
var scopeRoles = map[string]string{
	ScopeRead:             "viewer",
	ScopeDocumentsWrite:   "editor",
	ScopeDocumentsPublish: "publisher",
	ScopeGatesWrite:       "publisher",
	ScopeAppearanceWrite:  "publisher",
	ScopeEvidenceVerify:   "publisher",
	ScopeKeysWrite:        "admin",
	ScopeSettingsWrite:    "admin",
	ScopeAuditRead:        "admin",
}

// AllScopes lists every scope in a stable order.
var AllScopes = []string{ScopeRead, ScopeDocumentsWrite, ScopeDocumentsPublish, ScopeGatesWrite, ScopeAppearanceWrite,
	ScopeEvidenceVerify, ScopeKeysWrite, ScopeSettingsWrite, ScopeAuditRead, ScopeWorkspacesWrite}

// ScopeRole is the lowest workspace role that has scope, RoleSuperadmin
// ("superadmin") for workspaces:write, or "" for an unknown scope.
func ScopeRole(scope string) string {
	if scope == ScopeWorkspacesWrite {
		return "superadmin"
	}
	return scopeRoles[scope]
}

// RoleScopes is the set of scopes a panel role may hand to a token. A
// superadmin gets every scope.
func RoleScopes(role string, superadmin bool) []string {
	var out []string
	for _, sc := range AllScopes {
		if superadmin || (sc != ScopeWorkspacesWrite && RoleAtLeast(role, scopeRoles[sc])) {
			out = append(out, sc)
		}
	}
	return out
}

// MgmtToken is a management token (the secret itself is never stored).
type MgmtToken struct {
	ID             uuid.UUID  `json:"id"`
	WorkspaceID    *uuid.UUID `json:"workspace_id"`
	Name           string     `json:"name"`
	Prefix         string     `json:"prefix"`
	Scopes         []string   `json:"scopes"`
	CreatedByUser  *uuid.UUID `json:"created_by_user"`
	CreatedByEmail string     `json:"created_by_email"`
	CreatedVia     string     `json:"created_via"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      *time.Time `json:"expires_at"`
	LastUsedAt     *time.Time `json:"last_used_at"`
	RevokedAt      *time.Time `json:"revoked_at"`
	RevokedByUser  *uuid.UUID `json:"revoked_by_user"`
	RevokedByToken *uuid.UUID `json:"revoked_by_token"`
	// RotatedTo is the token that replaced this one; this one keeps working
	// until ExpiresAt (the overlap).
	RotatedTo     *uuid.UUID `json:"rotated_to"`
	RotatedAt     *time.Time `json:"rotated_at"`
	RotatedToName *string    `json:"rotated_to_name"`
}

// Has reports whether the token carries scope.
func (t MgmtToken) Has(scope string) bool { return slices.Contains(t.Scopes, scope) }

// Instance reports whether t is an instance token.
func (t MgmtToken) Instance() bool { return t.WorkspaceID == nil }

// Expired reports whether t has expired at now.
func (t MgmtToken) Expired(now time.Time) bool {
	return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}

const mgmtTokenCols = `t.id, t.workspace_id, t.name, t.prefix, t.scopes, t.created_by_user, coalesce(u.email, ''),
	t.created_via, t.created_at, t.expires_at, t.last_used_at, t.revoked_at, t.revoked_by_user, t.revoked_by_token,
	t.rotated_to, t.rotated_at, n.name`

const mgmtTokenFrom = ` FROM mgmt_tokens t LEFT JOIN users u ON u.id = t.created_by_user
	LEFT JOIN mgmt_tokens n ON n.id = t.rotated_to `

func scanMgmtToken(r pgx.Row) (MgmtToken, error) {
	var t MgmtToken
	err := r.Scan(&t.ID, &t.WorkspaceID, &t.Name, &t.Prefix, &t.Scopes, &t.CreatedByUser, &t.CreatedByEmail,
		&t.CreatedVia, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &t.RevokedAt, &t.RevokedByUser, &t.RevokedByToken,
		&t.RotatedTo, &t.RotatedAt, &t.RotatedToName)
	return t, err
}

// NewMgmtToken is what creating a token needs.
type NewMgmtToken struct {
	WorkspaceID *uuid.UUID // nil for an instance token
	Name        string
	Scopes      []string
	ExpiresAt   *time.Time
	Prefix      string
	Hash        []byte
	By          Actor
}

// NormalizeScopes checks scopes against allowed and returns them sorted in
// the order of AllScopes, without duplicates.
func NormalizeScopes(scopes, allowed []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, apperr.Invalid("scopes must list at least one scope").With("field", "scopes")
	}
	want := map[string]bool{}
	for _, sc := range scopes {
		sc = strings.TrimSpace(sc)
		if ScopeRole(sc) == "" {
			return nil, apperr.Invalid("unknown scope %q", sc).With("field", "scopes")
		}
		if !slices.Contains(allowed, sc) {
			return nil, apperr.New(403, "scope_escalation", "you cannot grant the %s scope", sc).With("scope", sc)
		}
		want[sc] = true
	}
	var out []string
	for _, sc := range AllScopes {
		if want[sc] {
			out = append(out, sc)
		}
	}
	return out, nil
}

// CreateMgmtToken stores a hashed management token. Scopes must already be
// checked with NormalizeScopes.
func (s *Store) CreateMgmtToken(ctx context.Context, q Q, in NewMgmtToken) (MgmtToken, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 80 {
		return MgmtToken{}, apperr.Invalid("token name is required (max 80 characters)").With("field", "name")
	}
	if in.WorkspaceID != nil && slices.Contains(in.Scopes, ScopeWorkspacesWrite) {
		return MgmtToken{}, apperr.Invalid("workspaces:write is for instance tokens only").With("field", "scopes")
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(s.Now()) {
		return MgmtToken{}, apperr.Invalid("expires_at must be in the future").With("field", "expires_at")
	}
	via := in.By.Via
	if via == "" {
		via = ViaPanel
	}
	var id uuid.UUID
	if err := q.QueryRow(ctx, `INSERT INTO mgmt_tokens (workspace_id, name, prefix, secret_hash, scopes, created_by_user,
		created_by_token, created_via, expires_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
		in.WorkspaceID, name, in.Prefix, in.Hash, in.Scopes, in.By.UserID, in.By.TokenID, via, in.ExpiresAt).Scan(&id); err != nil {
		return MgmtToken{}, err
	}
	return s.MgmtTokenByID(ctx, q, id)
}

// MgmtTokenByID loads a token, revoked or not.
func (s *Store) MgmtTokenByID(ctx context.Context, q Q, id uuid.UUID) (MgmtToken, error) {
	t, err := scanMgmtToken(q.QueryRow(ctx, `SELECT `+mgmtTokenCols+mgmtTokenFrom+`WHERE t.id = $1`, id))
	return t, notFound(err, "token")
}

// MgmtTokenByHash finds a token by the hash of its secret, revoked and
// expired ones included, so the caller can tell them apart.
func (s *Store) MgmtTokenByHash(ctx context.Context, q Q, hash []byte) (MgmtToken, error) {
	t, err := scanMgmtToken(q.QueryRow(ctx, `SELECT `+mgmtTokenCols+mgmtTokenFrom+`WHERE t.secret_hash = $1`, hash))
	return t, notFound(err, "token")
}

// LockMgmtToken share-locks a token row inside a write transaction and
// returns it. Revoking takes a row lock for update, so it waits for the
// caller or is seen by it.
func (s *Store) LockMgmtToken(ctx context.Context, q Q, id uuid.UUID) (MgmtToken, error) {
	var t MgmtToken
	err := q.QueryRow(ctx, `SELECT id, workspace_id, scopes, expires_at, revoked_at, rotated_to FROM mgmt_tokens WHERE id = $1 FOR SHARE`, id).
		Scan(&t.ID, &t.WorkspaceID, &t.Scopes, &t.ExpiresAt, &t.RevokedAt, &t.RotatedTo)
	return t, notFound(err, "token")
}

// ListMgmtTokens lists the tokens of a workspace, or the instance tokens when
// workspaceID is nil, active ones first.
func (s *Store) ListMgmtTokens(ctx context.Context, q Q, workspaceID *uuid.UUID) ([]MgmtToken, error) {
	rows, err := q.Query(ctx, `SELECT `+mgmtTokenCols+mgmtTokenFrom+`WHERE t.workspace_id IS NOT DISTINCT FROM $1
		ORDER BY t.revoked_at NULLS FIRST, t.created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (MgmtToken, error) { return scanMgmtToken(r) })
}

// ActiveMgmtTokensCreatedBy lists the unrevoked tokens a person created in a
// workspace, for review when they leave it.
func (s *Store) ActiveMgmtTokensCreatedBy(ctx context.Context, q Q, workspaceID, userID uuid.UUID) ([]MgmtToken, error) {
	rows, err := q.Query(ctx, `SELECT `+mgmtTokenCols+mgmtTokenFrom+`WHERE t.workspace_id = $1 AND t.created_by_user = $2
		AND t.revoked_at IS NULL ORDER BY t.created_at`, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (MgmtToken, error) { return scanMgmtToken(r) })
}

// RevokeMgmtToken revokes an active token of a workspace (or an instance
// token when workspaceID is nil) and returns it.
func (s *Store) RevokeMgmtToken(ctx context.Context, q Q, workspaceID *uuid.UUID, id uuid.UUID, by Actor) (MgmtToken, error) {
	tag, err := q.Exec(ctx, `UPDATE mgmt_tokens SET revoked_at = now(), revoked_by_user = $3, revoked_by_token = $4
		WHERE id = $1 AND workspace_id IS NOT DISTINCT FROM $2 AND revoked_at IS NULL`, id, workspaceID, by.UserID, by.TokenID)
	if err != nil {
		return MgmtToken{}, err
	}
	if tag.RowsAffected() == 0 {
		return MgmtToken{}, apperr.NotFound("token")
	}
	return s.MgmtTokenByID(ctx, q, id)
}

// RevokeMgmtTokenAny revokes an active token wherever it belongs (the server
// command line).
func (s *Store) RevokeMgmtTokenAny(ctx context.Context, q Q, id uuid.UUID, by Actor) (MgmtToken, error) {
	t, err := s.MgmtTokenByID(ctx, q, id)
	if err != nil {
		return t, err
	}
	return s.RevokeMgmtToken(ctx, q, t.WorkspaceID, id, by)
}

// TouchMgmtToken updates last_used_at at most once a minute.
func (s *Store) TouchMgmtToken(ctx context.Context, q Q, id uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE mgmt_tokens SET last_used_at = now()
		WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')`, id)
	return err
}

// LockMinting takes a transaction-scoped lock for by's key and token
// creation and returns how many keys and tokens by created since since.
// Holding the lock until commit makes the count exact across replicas.
func (s *Store) LockMinting(ctx context.Context, tx pgx.Tx, by Actor, since time.Time) (int, error) {
	var id uuid.UUID
	var col, tokCol string
	switch {
	case by.TokenID != nil:
		id, col, tokCol = *by.TokenID, "created_by_token", "created_by_token"
	case by.UserID != nil:
		id, col, tokCol = *by.UserID, "created_by", "created_by_user"
	default:
		return 0, nil
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "oc_mint:"+id.String()); err != nil {
		return 0, err
	}
	var n int
	err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM api_keys WHERE `+col+` = $1 AND created_at > $2)
		+ (SELECT count(*) FROM mgmt_tokens WHERE `+tokCol+` = $1 AND created_at > $2)`, id, since).Scan(&n)
	return n, err
}

// WorkspacesOwnedByTokens lists the workspaces owned by any of tokenIDs (an
// instance token and the tokens its rotation chain reaches, see
// MgmtTokenChain).
func (s *Store) WorkspacesOwnedByTokens(ctx context.Context, q Q, tokenIDs []uuid.UUID) ([]WorkspaceWithRole, error) {
	rows, err := q.Query(ctx, `SELECT `+wsCols+`, 'admin' FROM workspaces WHERE created_by_token = ANY($1) ORDER BY name`, tokenIDs)
	if err != nil {
		return nil, err
	}
	return collectWSRole(rows)
}

// WorkspaceCreator returns the token that owns a workspace, if one does: the
// instance token that created it, or the token it was rotated to.
func (s *Store) WorkspaceCreator(ctx context.Context, q Q, id uuid.UUID) (*uuid.UUID, error) {
	var by *uuid.UUID
	err := q.QueryRow(ctx, `SELECT created_by_token FROM workspaces WHERE id = $1`, id).Scan(&by)
	return by, notFound(err, "workspace")
}

// IdemRecord is a stored Idempotency-Key request.
type IdemRecord struct {
	Route       string
	RequestHash []byte
	Status      *int
	Response    []byte
}

// IdemRecordFor loads the record of an idempotency key, if any.
func (s *Store) IdemRecordFor(ctx context.Context, q Q, actor uuid.UUID, keyHash []byte) (IdemRecord, bool, error) {
	var r IdemRecord
	err := q.QueryRow(ctx, `SELECT route, request_hash, status, response FROM mgmt_requests WHERE actor = $1 AND key_hash = $2`,
		actor, keyHash).Scan(&r.Route, &r.RequestHash, &r.Status, &r.Response)
	if err == pgx.ErrNoRows {
		return r, false, nil
	}
	return r, err == nil, err
}

// ClaimIdemKey inserts the record of an idempotency key inside the request's
// transaction. When another request already holds the key it waits for that
// one to finish and returns its record with claimed false.
func (s *Store) ClaimIdemKey(ctx context.Context, q Q, actor uuid.UUID, keyHash []byte, route string, requestHash []byte) (IdemRecord, bool, error) {
	tag, err := q.Exec(ctx, `INSERT INTO mgmt_requests (actor, key_hash, route, request_hash) VALUES ($1, $2, $3, $4)
		ON CONFLICT (actor, key_hash) DO NOTHING`, actor, keyHash, route, requestHash)
	if err != nil {
		return IdemRecord{}, false, err
	}
	if tag.RowsAffected() == 1 {
		return IdemRecord{}, true, nil
	}
	r, ok, err := s.IdemRecordFor(ctx, q, actor, keyHash)
	if err == nil && !ok {
		// The other request rolled back after our insert waited; the caller retries.
		return r, false, apperr.Conflict("concurrent_change", "another request with this Idempotency-Key ran at the same time; try again")
	}
	return r, false, err
}

// FinishIdemKey stores the response of a committed request.
func (s *Store) FinishIdemKey(ctx context.Context, q Q, actor uuid.UUID, keyHash []byte, status int, response []byte) error {
	_, err := q.Exec(ctx, `UPDATE mgmt_requests SET status = $3, response = $4 WHERE actor = $1 AND key_hash = $2`,
		actor, keyHash, status, response)
	return err
}
