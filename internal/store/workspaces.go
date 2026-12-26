package store

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// Workspace is an isolation boundary, usually one application.
type Workspace struct {
	ID              uuid.UUID `json:"id"`
	Slug            string    `json:"slug"`
	Name            string    `json:"name"`
	DefaultLanguage string    `json:"default_language"`
	Languages       []string  `json:"languages"`
	AllowedOrigins  []string  `json:"allowed_origins"`
	RetentionDays   *int      `json:"network_retention_days"`
	AITranslation   bool      `json:"ai_translation"`
	// Appearance is the theme of the SDKs' consent screens.
	Appearance Appearance `json:"appearance"`
	CreatedAt  time.Time  `json:"created_at"`
	ArchivedAt *time.Time `json:"archived_at"`
}

const wsCols = `id, slug, name, default_language, languages, allowed_origins, network_retention_days, ai_translation, appearance, created_at, archived_at`

func scanWS(r pgx.Row) (Workspace, error) {
	var w Workspace
	err := r.Scan(&w.ID, &w.Slug, &w.Name, &w.DefaultLanguage, &w.Languages, &w.AllowedOrigins, &w.RetentionDays, &w.AITranslation, &w.Appearance, &w.CreatedAt, &w.ArchivedAt)
	return w, err
}

var (
	slugRe   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)
	langRe   = regexp.MustCompile(`^[a-z]{2}$`)
	originRe = regexp.MustCompile(`^https?://[a-z0-9.-]+(:[0-9]{1,5})?$`)
)

// ReservedWorkspaceSlug reports whether slug cannot name a workspace:
// "assets" is the path of the public document pages' files, /doc/assets/.
func ReservedWorkspaceSlug(slug string) bool { return slug == "assets" }

// WorkspaceInput holds editable workspace fields.
type WorkspaceInput struct {
	Slug            string   `json:"slug"`
	Name            string   `json:"name"`
	DefaultLanguage string   `json:"default_language"`
	Languages       []string `json:"languages"`
	AllowedOrigins  []string `json:"allowed_origins"`
	RetentionDays   *int     `json:"network_retention_days"`
}

func (in *WorkspaceInput) normalize() error {
	in.Slug = strings.TrimSpace(strings.ToLower(in.Slug))
	in.Name = strings.TrimSpace(in.Name)
	in.DefaultLanguage = strings.TrimSpace(strings.ToLower(in.DefaultLanguage))
	if in.DefaultLanguage == "" {
		in.DefaultLanguage = "en"
	}
	if !slugRe.MatchString(in.Slug) {
		return apperr.Invalid("slug must be 1-40 lowercase letters, digits or dashes")
	}
	if ReservedWorkspaceSlug(in.Slug) {
		return apperr.Invalid("slug %q is reserved", in.Slug).With("field", "slug")
	}
	if in.Name == "" || len(in.Name) > 120 {
		return apperr.Invalid("name is required (max 120 characters)")
	}
	langs := []string{}
	seen := map[string]bool{}
	for _, l := range append([]string{in.DefaultLanguage}, in.Languages...) {
		l = strings.TrimSpace(strings.ToLower(l))
		if !langRe.MatchString(l) {
			return apperr.Invalid("language %q must be a two-letter code", l)
		}
		if !seen[l] {
			seen[l] = true
			langs = append(langs, l)
		}
	}
	in.Languages = langs
	origins := []string{}
	for _, o := range in.AllowedOrigins {
		o = strings.TrimRight(strings.TrimSpace(strings.ToLower(o)), "/")
		if o == "" {
			continue
		}
		if !originRe.MatchString(o) {
			return apperr.Invalid("origin %q must look like https://app.example.com", o)
		}
		origins = append(origins, o)
	}
	in.AllowedOrigins = origins
	if in.RetentionDays != nil && (*in.RetentionDays < 1 || *in.RetentionDays > 36500) {
		return apperr.Invalid("network retention must be between 1 and 36500 days")
	}
	return nil
}

// CreateWorkspace inserts a workspace. by records the management token that
// created it, if one did: an instance token reaches only its own workspaces.
// A token that was rotated and is in its overlap creates the workspace for
// the end of its rotation chain.
func (s *Store) CreateWorkspace(ctx context.Context, q Q, in WorkspaceInput, by *Actor) (Workspace, error) {
	if err := in.normalize(); err != nil {
		return Workspace{}, err
	}
	owner := by.token()
	if owner != nil {
		// A rotated token in its overlap creates for its successor.
		id, err := s.workspaceOwner(ctx, q, *owner)
		if err != nil {
			return Workspace{}, err
		}
		owner = &id
	}
	w, err := scanWS(q.QueryRow(ctx, `INSERT INTO workspaces (slug, name, default_language, languages, allowed_origins, network_retention_days, created_by_token)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING `+wsCols, in.Slug, in.Name, in.DefaultLanguage, in.Languages, in.AllowedOrigins, in.RetentionDays, owner))
	if isUnique(err) {
		return w, apperr.Conflict("slug_taken", "a workspace with this slug already exists")
	}
	return w, err
}

// UpdateWorkspace updates name, languages and origins. The slug is immutable.
func (s *Store) UpdateWorkspace(ctx context.Context, q Q, id uuid.UUID, in WorkspaceInput) (Workspace, error) {
	cur, err := s.WorkspaceByID(ctx, q, id)
	if err != nil {
		return cur, err
	}
	in.Slug = cur.Slug
	if err := in.normalize(); err != nil {
		return Workspace{}, err
	}
	w, err := scanWS(q.QueryRow(ctx, `UPDATE workspaces SET name = $2, default_language = $3, languages = $4, allowed_origins = $5,
		network_retention_days = $6 WHERE id = $1 RETURNING `+wsCols, id, in.Name, in.DefaultLanguage, in.Languages, in.AllowedOrigins, in.RetentionDays))
	return w, notFound(err, "workspace")
}

// Opt is a field of a partial update: Set is true when the field was sent,
// even as null, so "not sent" and "sent as null" can be told apart.
type Opt[T any] struct {
	Set bool
	V   T
}

// UnmarshalJSON marks the field as sent and decodes its value; null leaves
// the zero value.
func (o *Opt[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	return json.Unmarshal(b, &o.V)
}

// WorkspacePatch is a partial update of a workspace's settings. A field that
// is not sent keeps its current value; a slug that is sent is ignored.
type WorkspacePatch struct {
	Slug            json.RawMessage `json:"slug"`
	Name            Opt[string]     `json:"name"`
	DefaultLanguage Opt[string]     `json:"default_language"`
	Languages       Opt[[]string]   `json:"languages"`
	AllowedOrigins  Opt[[]string]   `json:"allowed_origins"`
	RetentionDays   Opt[*int]       `json:"network_retention_days"`
}

// PatchWorkspace changes only the settings p sends. The row is locked while
// the new values are worked out, so two partial updates never undo each other.
func (s *Store) PatchWorkspace(ctx context.Context, q Q, id uuid.UUID, p WorkspacePatch) (Workspace, error) {
	cur, err := scanWS(q.QueryRow(ctx, `SELECT `+wsCols+` FROM workspaces WHERE id = $1 FOR UPDATE`, id))
	if err != nil {
		return cur, notFound(err, "workspace")
	}
	in := WorkspaceInput{Name: cur.Name, DefaultLanguage: cur.DefaultLanguage, Languages: cur.Languages,
		AllowedOrigins: cur.AllowedOrigins, RetentionDays: cur.RetentionDays}
	if p.Name.Set {
		in.Name = p.Name.V
	}
	if p.DefaultLanguage.Set {
		in.DefaultLanguage = p.DefaultLanguage.V
	}
	if p.Languages.Set {
		in.Languages = p.Languages.V
	}
	if p.AllowedOrigins.Set {
		in.AllowedOrigins = p.AllowedOrigins.V
	}
	if p.RetentionDays.Set {
		in.RetentionDays = p.RetentionDays.V
	}
	return s.UpdateWorkspace(ctx, q, id, in)
}

// SetWorkspaceArchived archives or restores a workspace.
func (s *Store) SetWorkspaceArchived(ctx context.Context, q Q, id uuid.UUID, archived bool) error {
	_, err := q.Exec(ctx, `UPDATE workspaces SET archived_at = CASE WHEN $2 THEN now() ELSE NULL END WHERE id = $1`, id, archived)
	return err
}

// SetWorkspaceAITranslation turns machine translation on or off for a
// workspace and reports whether the value changed.
func (s *Store) SetWorkspaceAITranslation(ctx context.Context, q Q, id uuid.UUID, on bool) (Workspace, bool, error) {
	var before bool
	if err := q.QueryRow(ctx, `SELECT ai_translation FROM workspaces WHERE id = $1 FOR UPDATE`, id).Scan(&before); err != nil {
		return Workspace{}, false, notFound(err, "workspace")
	}
	w, err := scanWS(q.QueryRow(ctx, `UPDATE workspaces SET ai_translation = $2 WHERE id = $1 RETURNING `+wsCols, id, on))
	return w, before != on, notFound(err, "workspace")
}

// LockWorkspaceAITranslation share-locks a workspace row and returns whether
// machine translation is allowed there. Turning it off waits for the caller.
func (s *Store) LockWorkspaceAITranslation(ctx context.Context, q Q, id uuid.UUID) (bool, error) {
	var on bool
	err := q.QueryRow(ctx, `SELECT ai_translation FROM workspaces WHERE id = $1 FOR SHARE`, id).Scan(&on)
	return on, notFound(err, "workspace")
}

// WorkspaceByID loads a workspace.
func (s *Store) WorkspaceByID(ctx context.Context, q Q, id uuid.UUID) (Workspace, error) {
	w, err := scanWS(q.QueryRow(ctx, `SELECT `+wsCols+` FROM workspaces WHERE id = $1`, id))
	return w, notFound(err, "workspace")
}

// WorkspaceBySlug loads a workspace.
func (s *Store) WorkspaceBySlug(ctx context.Context, q Q, slug string) (Workspace, error) {
	w, err := scanWS(q.QueryRow(ctx, `SELECT `+wsCols+` FROM workspaces WHERE slug = $1`, slug))
	return w, notFound(err, "workspace")
}

// WorkspaceWithRole is a workspace plus the viewer's role in it.
type WorkspaceWithRole struct {
	Workspace
	Role string `json:"role"`
}

// ListWorkspaces returns all workspaces (for superadmins) with role "admin".
func (s *Store) ListWorkspaces(ctx context.Context, q Q) ([]WorkspaceWithRole, error) {
	rows, err := q.Query(ctx, `SELECT `+wsCols+`, 'admin' FROM workspaces ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return collectWSRole(rows)
}

// ListUserWorkspaces returns the workspaces a user belongs to.
func (s *Store) ListUserWorkspaces(ctx context.Context, q Q, userID uuid.UUID) ([]WorkspaceWithRole, error) {
	rows, err := q.Query(ctx, `SELECT w.id, w.slug, w.name, w.default_language, w.languages, w.allowed_origins,
		w.network_retention_days, w.ai_translation, w.appearance, w.created_at, w.archived_at, m.role
		FROM workspaces w JOIN workspace_members m ON m.workspace_id = w.id
		WHERE m.user_id = $1 ORDER BY w.name`, userID)
	if err != nil {
		return nil, err
	}
	return collectWSRole(rows)
}

func collectWSRole(rows pgx.Rows) ([]WorkspaceWithRole, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (WorkspaceWithRole, error) {
		var w WorkspaceWithRole
		err := r.Scan(&w.ID, &w.Slug, &w.Name, &w.DefaultLanguage, &w.Languages, &w.AllowedOrigins, &w.RetentionDays, &w.AITranslation, &w.Appearance, &w.CreatedAt, &w.ArchivedAt, &w.Role)
		return w, err
	})
}

// Roles in ascending order of power.
var roleRank = map[string]int{"viewer": 1, "editor": 2, "publisher": 3, "admin": 4}

// ValidRole reports whether r is a workspace role.
func ValidRole(r string) bool { _, ok := roleRank[r]; return ok }

// RoleAtLeast reports whether have grants want.
func RoleAtLeast(have, want string) bool {
	return roleRank[have] >= roleRank[want] && roleRank[want] > 0
}

// MemberRole returns a user's role in a workspace or "".
func (s *Store) MemberRole(ctx context.Context, q Q, workspaceID, userID uuid.UUID) (string, error) {
	var role string
	err := q.QueryRow(ctx, `SELECT role FROM workspace_members WHERE workspace_id = $1 AND user_id = $2`, workspaceID, userID).Scan(&role)
	if err == pgx.ErrNoRows {
		return "", nil
	}
	return role, err
}

// LockMemberRole share-locks a membership row and returns its role ("" when
// absent). Removing or changing the membership waits for the caller.
func (s *Store) LockMemberRole(ctx context.Context, q Q, workspaceID, userID uuid.UUID) (string, error) {
	var role string
	err := q.QueryRow(ctx, `SELECT role FROM workspace_members WHERE workspace_id = $1 AND user_id = $2 FOR SHARE`, workspaceID, userID).Scan(&role)
	if err == pgx.ErrNoRows {
		return "", nil
	}
	return role, err
}

// SessionRole reads a user's role in a workspace and whether they are a
// superadmin, in one statement that also requires the user's epoch to still be
// epoch. ok is false when the account changed since the session was loaded.
func (s *Store) SessionRole(ctx context.Context, q Q, workspaceID, userID uuid.UUID, epoch int64) (role string, superadmin, ok bool, err error) {
	err = q.QueryRow(ctx, `SELECT coalesce(m.role, ''), u.is_superadmin FROM users u
		LEFT JOIN workspace_members m ON m.user_id = u.id AND m.workspace_id = $1
		WHERE u.id = $2 AND u.auth_epoch = $3 AND u.disabled_at IS NULL`, workspaceID, userID, epoch).Scan(&role, &superadmin)
	if err == pgx.ErrNoRows {
		return "", false, false, nil
	}
	return role, superadmin, err == nil, err
}

// Member is a user's membership.
type Member struct {
	User      User      `json:"user"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

// ListMembers returns a workspace's members.
func (s *Store) ListMembers(ctx context.Context, q Q, workspaceID uuid.UUID) ([]Member, error) {
	rows, err := q.Query(ctx, `SELECT u.id, u.email, u.name, coalesce(u.password_hash, ''), u.is_superadmin,
		coalesce(u.oidc_issuer, ''), coalesce(u.oidc_subject, ''), u.disabled_at, u.last_login_at, u.created_at,
		m.role, m.created_at
		FROM workspace_members m JOIN users u ON u.id = m.user_id
		WHERE m.workspace_id = $1 ORDER BY u.email`, workspaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Member, error) {
		var m Member
		u := &m.User
		err := r.Scan(&u.ID, &u.Email, &u.Name, &u.PasswordHash, &u.IsSuperadmin, &u.OIDCIssuer, &u.OIDCSubject,
			&u.DisabledAt, &u.LastLoginAt, &u.CreatedAt, &m.Role, &m.CreatedAt)
		u.HasPassword = u.PasswordHash != ""
		u.SSO = u.OIDCSubject != ""
		return m, err
	})
}

// SetMember adds a member or changes their role.
func (s *Store) SetMember(ctx context.Context, q Q, workspaceID, userID uuid.UUID, role string) error {
	if !ValidRole(role) {
		return apperr.Invalid("role must be viewer, editor, publisher or admin")
	}
	var inserted bool
	err := q.QueryRow(ctx, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, $3)
		ON CONFLICT (workspace_id, user_id) DO UPDATE SET role = EXCLUDED.role RETURNING (xmax = 0)`,
		workspaceID, userID, role).Scan(&inserted)
	if err != nil || !inserted {
		return err
	}
	// A new membership widens the account: links from workspace admins are void.
	_, err = q.Exec(ctx, `DELETE FROM user_tokens WHERE user_id = $1 AND scope = 'workspace'`, userID)
	return err
}

// RemoveMember removes a membership.
func (s *Store) RemoveMember(ctx context.Context, q Q, workspaceID, userID uuid.UUID) error {
	if _, err := q.Exec(ctx, `DELETE FROM workspace_members WHERE workspace_id = $1 AND user_id = $2`, workspaceID, userID); err != nil {
		return err
	}
	// Links that this workspace's admins issued die with the membership.
	_, err := q.Exec(ctx, `DELETE FROM user_tokens WHERE user_id = $1 AND workspace_id = $2`, userID, workspaceID)
	return err
}

// CountAdmins counts admin members of a workspace.
func (s *Store) CountAdmins(ctx context.Context, q Q, workspaceID uuid.UUID) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM workspace_members WHERE workspace_id = $1 AND role = 'admin'`, workspaceID).Scan(&n)
	return n, err
}

// APIKey is a workspace secret key (the secret itself is never stored).
type APIKey struct {
	ID          uuid.UUID `json:"id"`
	WorkspaceID uuid.UUID `json:"workspace_id"`
	Mode        Mode      `json:"mode"`
	Name        string    `json:"name"`
	Purpose     string    `json:"purpose"` // app | import | scoped
	// Scopes is what a scoped key may do; nil for the other purposes.
	Scopes    []string   `json:"scopes"`
	Prefix    string     `json:"prefix"`
	CreatedBy *uuid.UUID `json:"created_by"`
	// CreatedByToken is the management token that created the key, if one did.
	CreatedByToken *uuid.UUID `json:"created_by_token"`
	CreatedAt      time.Time  `json:"created_at"`
	LastUsedAt     *time.Time `json:"last_used_at"`
	RevokedAt      *time.Time `json:"revoked_at"`
}

const keyCols = `id, workspace_id, mode, name, purpose, scopes, prefix, created_by, created_by_token, created_at, last_used_at, revoked_at`

func scanKey(r pgx.Row) (APIKey, error) {
	var k APIKey
	err := r.Scan(&k.ID, &k.WorkspaceID, &k.Mode, &k.Name, &k.Purpose, &k.Scopes, &k.Prefix, &k.CreatedBy, &k.CreatedByToken, &k.CreatedAt, &k.LastUsedAt, &k.RevokedAt)
	return k, err
}

// Key purposes.
const (
	KeyApp    = "app"    // applications: checks, decisions, customers, client tokens
	KeyImport = "import" // only POST /v1/import/events
	KeyScoped = "scoped" // only what its scopes open
)

// CreateAPIKey stores a hashed key. scopes is for a scoped key only, and
// giving it without a purpose makes one.
func (s *Store) CreateAPIKey(ctx context.Context, q Q, workspaceID uuid.UUID, mode Mode, name, purpose string, scopes []string, prefix string, hash []byte, by *Actor) (APIKey, error) {
	if purpose == "" {
		purpose = KeyApp
		if scopes != nil {
			purpose = KeyScoped
		}
	}
	switch purpose {
	case KeyApp, KeyImport:
		if scopes != nil {
			return APIKey{}, apperr.Invalid("scopes are for a scoped key; leave them out for purpose %s", purpose).With("field", "scopes")
		}
	case KeyScoped:
		var err error
		if scopes, err = normalizeKeyScopes(scopes); err != nil {
			return APIKey{}, err
		}
	default:
		return APIKey{}, apperr.Invalid("purpose must be app, import or scoped")
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return APIKey{}, apperr.Invalid("key name is required (max 80 characters)")
	}
	if !mode.Valid() {
		return APIKey{}, apperr.Invalid("mode must be live or test")
	}
	return scanKey(q.QueryRow(ctx, `INSERT INTO api_keys (workspace_id, mode, name, purpose, scopes, prefix, secret_hash, created_by, created_by_token)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING `+keyCols, workspaceID, mode, name, purpose, scopes, prefix, hash, by.user(), by.token()))
}

// ListAPIKeys returns a workspace's keys.
func (s *Store) ListAPIKeys(ctx context.Context, q Q, workspaceID uuid.UUID) ([]APIKey, error) {
	rows, err := q.Query(ctx, `SELECT `+keyCols+` FROM api_keys WHERE workspace_id = $1 ORDER BY revoked_at NULLS FIRST, created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (APIKey, error) { return scanKey(r) })
}

// ActiveAPIKeysCreatedBy lists unrevoked keys a user created in a workspace.
func (s *Store) ActiveAPIKeysCreatedBy(ctx context.Context, q Q, workspaceID, userID uuid.UUID) ([]APIKey, error) {
	rows, err := q.Query(ctx, `SELECT `+keyCols+` FROM api_keys WHERE workspace_id = $1 AND created_by = $2 AND revoked_at IS NULL ORDER BY created_at`, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (APIKey, error) { return scanKey(r) })
}

// RevokeAPIKey revokes a key.
func (s *Store) RevokeAPIKey(ctx context.Context, q Q, workspaceID, id uuid.UUID) error {
	tag, err := q.Exec(ctx, `UPDATE api_keys SET revoked_at = now() WHERE workspace_id = $1 AND id = $2 AND revoked_at IS NULL`, workspaceID, id)
	if err == nil && tag.RowsAffected() == 0 {
		return apperr.NotFound("api key")
	}
	return err
}

// APIKeyByHash resolves an active key and its (non-archived) workspace.
func (s *Store) APIKeyByHash(ctx context.Context, q Q, hash []byte) (APIKey, error) {
	k, err := scanKey(q.QueryRow(ctx, `SELECT k.id, k.workspace_id, k.mode, k.name, k.purpose, k.scopes, k.prefix, k.created_by, k.created_by_token, k.created_at, k.last_used_at, k.revoked_at
		FROM api_keys k JOIN workspaces w ON w.id = k.workspace_id
		WHERE k.secret_hash = $1 AND k.revoked_at IS NULL AND w.archived_at IS NULL`, hash))
	return k, notFound(err, "api key")
}

// TouchAPIKey updates last_used_at at most once a minute.
func (s *Store) TouchAPIKey(ctx context.Context, q Q, id uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE api_keys SET last_used_at = now()
		WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')`, id)
	return err
}

// Audit writes an audit log entry for the change by made.
func (s *Store) Audit(ctx context.Context, q Q, workspaceID *uuid.UUID, by Actor, action, target string, details map[string]any) error {
	if details == nil {
		details = map[string]any{}
	}
	via := by.Via
	if via == "" {
		via = ViaSystem
	}
	_, err := q.Exec(ctx, `INSERT INTO audit_log (workspace_id, user_id, token_id, via, action, target, details) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		workspaceID, by.UserID, by.TokenID, via, action, target, details)
	return err
}

// AuditActor is who made an audited change.
type AuditActor struct {
	Type        string     `json:"type"` // user, token or system
	Email       string     `json:"email,omitempty"`
	TokenID     *uuid.UUID `json:"token_id,omitempty"`
	TokenName   string     `json:"token_name,omitempty"`
	TokenPrefix string     `json:"token_prefix,omitempty"`
}

// AuditEntry is one audit log row.
type AuditEntry struct {
	ID        int64          `json:"id"`
	UserEmail string         `json:"user_email"`
	Actor     AuditActor     `json:"actor"`
	Via       string         `json:"via,omitempty"`
	Action    string         `json:"action"`
	Target    string         `json:"target"`
	Details   map[string]any `json:"details"`
	CreatedAt time.Time      `json:"created_at"`
}

// ListAudit returns recent audit entries of a workspace.
func (s *Store) ListAudit(ctx context.Context, q Q, workspaceID uuid.UUID, before int64, limit int) ([]AuditEntry, error) {
	if before <= 0 {
		before = 1 << 62
	}
	rows, err := q.Query(ctx, `SELECT a.id, coalesce(u.email, ''), a.token_id, coalesce(t.name, ''), coalesce(t.prefix, ''),
		coalesce(a.via, ''), a.action, a.target, a.details, a.created_at
		FROM audit_log a LEFT JOIN users u ON u.id = a.user_id LEFT JOIN mgmt_tokens t ON t.id = a.token_id
		WHERE a.workspace_id = $1 AND a.id < $2 ORDER BY a.id DESC LIMIT $3`, workspaceID, before, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AuditEntry, error) {
		var a AuditEntry
		err := r.Scan(&a.ID, &a.UserEmail, &a.Actor.TokenID, &a.Actor.TokenName, &a.Actor.TokenPrefix, &a.Via,
			&a.Action, &a.Target, &a.Details, &a.CreatedAt)
		switch {
		case a.Actor.TokenID != nil:
			a.Actor.Type = "token"
		case a.UserEmail != "":
			a.Actor.Type, a.Actor.Email = "user", a.UserEmail
		default:
			a.Actor.Type = "system"
		}
		return a, err
	})
}

// LockWorkspace row-locks a workspace until the transaction ends, serialising
// membership changes that must keep at least one admin.
// NO KEY UPDATE serializes membership changes without blocking the foreign-key
// checks other writes in the workspace make (they take KEY SHARE).
func (s *Store) LockWorkspace(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM workspaces WHERE id = $1 FOR NO KEY UPDATE`, id)
	return err
}

// CreatedAccount is an account a member created through the panel.
type CreatedAccount struct {
	ID          uuid.UUID  `json:"id"`
	Email       string     `json:"email"`
	Name        string     `json:"name"`
	CreatedAt   time.Time  `json:"created_at"`
	LastLoginAt *time.Time `json:"last_login_at"`
	StillMember bool       `json:"still_member"`
}

// AccountsCreatedBy lists the accounts creatorID created in a workspace, from the audit log.
func (s *Store) AccountsCreatedBy(ctx context.Context, q Q, workspaceID, creatorID uuid.UUID) ([]CreatedAccount, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (u.id) u.id, u.email, u.name, u.created_at, u.last_login_at,
			EXISTS (SELECT 1 FROM workspace_members m WHERE m.workspace_id = $1 AND m.user_id = u.id)
		FROM audit_log a JOIN users u ON u.id = (a.details->>'user_id')::uuid
		WHERE a.workspace_id = $1 AND a.user_id = $2 AND a.action = 'member.added' AND a.details->>'created' = 'true'
		ORDER BY u.id`, workspaceID, creatorID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (CreatedAccount, error) {
		var c CreatedAccount
		err := r.Scan(&c.ID, &c.Email, &c.Name, &c.CreatedAt, &c.LastLoginAt, &c.StillMember)
		return c, err
	})
}
