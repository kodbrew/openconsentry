package store

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// User is a panel user.
type User struct {
	ID           uuid.UUID  `json:"id"`
	Email        string     `json:"email"`
	Name         string     `json:"name"`
	PasswordHash string     `json:"-"`
	HasPassword  bool       `json:"has_password"`
	IsSuperadmin bool       `json:"is_superadmin"`
	OIDCIssuer   string     `json:"-"`
	OIDCSubject  string     `json:"-"`
	SSO          bool       `json:"sso"`
	DisabledAt   *time.Time `json:"disabled_at"`
	LastLoginAt  *time.Time `json:"last_login_at"`
	CreatedAt    time.Time  `json:"created_at"`
	// PasswordViaWorkspace: the password was set through a workspace-issued link.
	PasswordViaWorkspace bool `json:"-"`
	// InvitedByWorkspace is the workspace whose admin created the account.
	InvitedByWorkspace *uuid.UUID `json:"-"`
	// AuthEpoch changes with every sign-in or rights change; sessions carry it.
	AuthEpoch int64 `json:"-"`
}

const userCols = `id, email, name, coalesce(password_hash, ''), is_superadmin,
	coalesce(oidc_issuer, ''), coalesce(oidc_subject, ''), disabled_at, last_login_at, created_at, password_via_workspace, invited_by_workspace, auth_epoch`

// userColsQ is userCols qualified with the alias u, for joins.
const userColsQ = `u.id, u.email, u.name, coalesce(u.password_hash, ''), u.is_superadmin,
	coalesce(u.oidc_issuer, ''), coalesce(u.oidc_subject, ''), u.disabled_at, u.last_login_at, u.created_at, u.password_via_workspace, u.invited_by_workspace, u.auth_epoch`

func scanUser(r pgx.Row) (User, error) {
	var u User
	err := r.Scan(&u.ID, &u.Email, &u.Name, &u.PasswordHash, &u.IsSuperadmin,
		&u.OIDCIssuer, &u.OIDCSubject, &u.DisabledAt, &u.LastLoginAt, &u.CreatedAt, &u.PasswordViaWorkspace, &u.InvitedByWorkspace, &u.AuthEpoch)
	u.HasPassword = u.PasswordHash != ""
	u.SSO = u.OIDCSubject != ""
	return u, err
}

// NormalizeEmail lowercases and trims an address.
func NormalizeEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

// CreateUser inserts a user. passwordHash may be empty.
func (s *Store) CreateUser(ctx context.Context, q Q, email, name, passwordHash string, superadmin bool) (User, error) {
	email = NormalizeEmail(email)
	if !strings.Contains(email, "@") {
		return User{}, apperr.Invalid("email is not valid")
	}
	var ph any
	if passwordHash != "" {
		ph = passwordHash
	}
	// Shared with every other user creation, exclusive for the first administrator (CreateFirstAdmin): a user created
	// in parallel by another path (single sign-on, say) is committed before the first-run check looks at the table.
	if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock_shared($1)`, firstAdminLockID); err != nil {
		return User{}, err
	}
	u, err := scanUser(q.QueryRow(ctx, `INSERT INTO users (email, name, password_hash, is_superadmin)
		VALUES ($1, $2, $3, $4) RETURNING `+userCols, email, strings.TrimSpace(name), ph, superadmin))
	if isUnique(err) {
		return User{}, apperr.Conflict("email_taken", "a user with this email already exists")
	}
	if isCheck(err) {
		return User{}, apperr.Invalid("email or name is not valid")
	}
	return u, err
}

// firstAdminLockID is the advisory lock key that serializes the creation of the first administrator.
const firstAdminLockID int64 = 0x6f635f6669727374 // "oc_first"

// HasUsers reports whether any user exists; none means the panel offers its first-run setup.
func (s *Store) HasUsers(ctx context.Context, q Q) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&exists)
	return exists, err
}

// HasActiveSuperadmin reports whether an instance administrator exists that is not disabled.
func (s *Store) HasActiveSuperadmin(ctx context.Context, q Q) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE is_superadmin AND disabled_at IS NULL)`).Scan(&exists)
	return exists, err
}

// CreateFirstAdmin creates the first user, an instance administrator, only while there is no user at all. It takes a
// transaction-scoped advisory lock and then checks that the users table is still empty, so of two parallel calls one
// creates the administrator and the other gets the already_set_up conflict. tx must be a READ COMMITTED transaction
// (Store.Tx): the check after the lock then sees a user the other call committed. The lock is held until tx ends, so
// what the caller writes with the user (its audit row, its session) commits before another call looks.
func (s *Store) CreateFirstAdmin(ctx context.Context, tx pgx.Tx, email, name, passwordHash string) (User, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, firstAdminLockID); err != nil {
		return User{}, err
	}
	// READ COMMITTED: this statement takes a fresh snapshot after the lock, so it sees a user the lock's previous
	// holder committed.
	exists, err := s.HasUsers(ctx, tx)
	if err != nil {
		return User{}, err
	}
	if exists {
		return User{}, ErrAlreadySetUp()
	}
	return s.CreateUser(ctx, tx, email, name, passwordHash, true)
}

// ErrAlreadySetUp is the answer to a first-run setup once a user exists.
func ErrAlreadySetUp() *apperr.Error {
	return apperr.Conflict("already_set_up", "the first administrator exists already; sign in")
}

// UserByID loads a user.
func (s *Store) UserByID(ctx context.Context, q Q, id uuid.UUID) (User, error) {
	u, err := scanUser(q.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id = $1`, id))
	return u, notFound(err, "user")
}

// UserByEmail loads a user by email.
func (s *Store) UserByEmail(ctx context.Context, q Q, email string) (User, error) {
	u, err := scanUser(q.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE email = $1`, NormalizeEmail(email)))
	return u, notFound(err, "user")
}

// UserByOIDC loads a user by issuer and subject.
func (s *Store) UserByOIDC(ctx context.Context, q Q, issuer, subject string) (User, error) {
	u, err := scanUser(q.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE oidc_issuer = $1 AND oidc_subject = $2`, issuer, subject))
	return u, notFound(err, "user")
}

// Link revocation policy:
//   - Any change to how a user authenticates (password set or cleared, SSO
//     linked, account disabled) revokes all of their password links.
//   - Granting superadmin revokes every link: a link handed out for a lesser
//     account must not become a key to the instance. The caller issues a fresh
//     instance link when the account still needs one.
//   - A new workspace membership revokes the links workspace admins issued;
//     instance links stay valid.
const revokeTokens = `, _revoke AS (DELETE FROM user_tokens WHERE user_id = $1)`

// LinkOIDC binds an OIDC identity to a user, refreshes its name and drops any password.
func (s *Store) LinkOIDC(ctx context.Context, q Q, id uuid.UUID, issuer, subject, name string) error {
	_, err := q.Exec(ctx, `WITH _u AS (UPDATE users SET oidc_issuer = $2, oidc_subject = $3, password_hash = NULL,
		password_via_workspace = false, auth_epoch = auth_epoch + 1, name = CASE WHEN $4 = '' THEN name ELSE $4 END WHERE id = $1 RETURNING 1)`+revokeTokens+`
		SELECT 1`, id, issuer, subject, strings.TrimSpace(name))
	return err
}

// SetSuperadmin sets the superadmin flag.
func (s *Store) SetSuperadmin(ctx context.Context, q Q, id uuid.UUID, v bool) error {
	revoke := ""
	if v {
		revoke = revokeTokens
	}
	_, err := q.Exec(ctx, `WITH _u AS (UPDATE users SET is_superadmin = $2, auth_epoch = auth_epoch + 1 WHERE id = $1 RETURNING 1)`+revoke+`
		SELECT 1`, id, v)
	return err
}

// SetPassword replaces a password hash chosen by the signed-in user.
func (s *Store) SetPassword(ctx context.Context, q Q, id uuid.UUID, hash string) error {
	_, err := q.Exec(ctx, `WITH _u AS (UPDATE users SET password_hash = $2, auth_epoch = auth_epoch + 1 WHERE id = $1 RETURNING 1)`+revokeTokens+`
		SELECT 1`, id, hash)
	return err
}

// SetPasswordFromLink sets a password through a one-time link and records who issued it.
func (s *Store) SetPasswordFromLink(ctx context.Context, q Q, id uuid.UUID, hash string, viaWorkspace bool) error {
	_, err := q.Exec(ctx, `WITH _u AS (UPDATE users SET password_hash = $2, password_via_workspace = $3,
		auth_epoch = auth_epoch + 1 WHERE id = $1 RETURNING 1)`+revokeTokens+` SELECT 1`, id, hash, viaWorkspace)
	return err
}

// ClearPassword removes a user's password and outstanding links.
func (s *Store) ClearPassword(ctx context.Context, q Q, id uuid.UUID) error {
	_, err := q.Exec(ctx, `WITH _u AS (UPDATE users SET password_hash = NULL, password_via_workspace = false,
		auth_epoch = auth_epoch + 1 WHERE id = $1 RETURNING 1)`+revokeTokens+` SELECT 1`, id)
	return err
}

// MembershipCount returns how many workspaces a user belongs to.
func (s *Store) MembershipCount(ctx context.Context, q Q, id uuid.UUID) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM workspace_members WHERE user_id = $1`, id).Scan(&n)
	return n, err
}

// SetUserDisabled enables or disables a user and drops their sessions.
func (s *Store) SetUserDisabled(ctx context.Context, q Q, id uuid.UUID, disabled bool) error {
	if _, err := q.Exec(ctx, `UPDATE users SET disabled_at = CASE WHEN $2 THEN now() ELSE NULL END,
		auth_epoch = auth_epoch + 1 WHERE id = $1`, id, disabled); err != nil {
		return err
	}
	if disabled {
		if _, err := q.Exec(ctx, `DELETE FROM user_tokens WHERE user_id = $1`, id); err != nil {
			return err
		}
		_, err := q.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id)
		return err
	}
	return nil
}

// UpdateUserName changes the display name.
func (s *Store) UpdateUserName(ctx context.Context, q Q, id uuid.UUID, name string) error {
	_, err := q.Exec(ctx, `UPDATE users SET name = $2 WHERE id = $1`, id, strings.TrimSpace(name))
	if isCheck(err) {
		return apperr.Invalid("name is too long")
	}
	return err
}

// TouchLogin records a successful login.
func (s *Store) TouchLogin(ctx context.Context, q Q, id uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE users SET last_login_at = now() WHERE id = $1`, id)
	return err
}

// ListUsers returns all users.
func (s *Store) ListUsers(ctx context.Context, q Q) ([]User, error) {
	rows, err := q.Query(ctx, `SELECT `+userCols+` FROM users ORDER BY email`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (User, error) { return scanUser(r) })
}

// CountUsers returns the number of users.
func (s *Store) CountUsers(ctx context.Context, q Q) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

// UserToken is a one-time password link.
type UserToken struct {
	UserID  uuid.UUID
	Purpose string
	Scope   string
	// WorkspaceID is the issuing workspace of a 'workspace' link.
	WorkspaceID *uuid.UUID
	ExpiresAt   time.Time
	UsedAt      *time.Time
}

// CreateUserToken stores a hashed one-time token.
// workspaceID is set for links issued by a workspace admin and nil for instance links.
func (s *Store) CreateUserToken(ctx context.Context, q Q, hash []byte, userID uuid.UUID, purpose string, workspaceID *uuid.UUID, ttl time.Duration) error {
	scope := "instance"
	if workspaceID != nil {
		scope = "workspace"
	}
	_, err := q.Exec(ctx, `INSERT INTO user_tokens (token_hash, user_id, purpose, scope, workspace_id, expires_at) VALUES ($1, $2, $3, $4, $5, $6)`,
		hash, userID, purpose, scope, workspaceID, s.Now().Add(ttl))
	return err
}

// ConsumeUserToken marks a valid token used and returns it.
func (s *Store) ConsumeUserToken(ctx context.Context, q Q, hash []byte) (UserToken, error) {
	var t UserToken
	err := q.QueryRow(ctx, `UPDATE user_tokens SET used_at = now()
		WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now()
		RETURNING user_id, purpose, scope, workspace_id, expires_at, used_at`, hash).Scan(&t.UserID, &t.Purpose, &t.Scope, &t.WorkspaceID, &t.ExpiresAt, &t.UsedAt)
	if err == pgx.ErrNoRows {
		return t, apperr.New(400, "invalid_token", "this link is invalid or has expired")
	}
	return t, err
}

// PeekUserToken returns a valid token without consuming it.
func (s *Store) PeekUserToken(ctx context.Context, q Q, hash []byte) (UserToken, error) {
	var t UserToken
	err := q.QueryRow(ctx, `SELECT user_id, purpose, scope, workspace_id, expires_at, used_at FROM user_tokens
		WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now()`, hash).Scan(&t.UserID, &t.Purpose, &t.Scope, &t.WorkspaceID, &t.ExpiresAt, &t.UsedAt)
	if err == pgx.ErrNoRows {
		return t, apperr.New(400, "invalid_token", "this link is invalid or has expired")
	}
	return t, err
}

// Session is a panel login session.
type Session struct {
	UserID    uuid.UUID
	CSRFToken string
	ExpiresAt time.Time
}

// CreateSession stores a hashed session id, but only if the account is enabled and
// still in the auth epoch the caller verified the credentials against. A sign-in
// racing a password reset or a rights change therefore gets no session.
func (s *Store) CreateSession(ctx context.Context, q Q, idHash []byte, u User, csrf string, ttl time.Duration) error {
	tag, err := q.Exec(ctx, `INSERT INTO sessions (id_hash, user_id, csrf_token, auth_epoch, expires_at)
		SELECT $1, id, $3, auth_epoch, $5 FROM users WHERE id = $2 AND auth_epoch = $4 AND disabled_at IS NULL`,
		idHash, u.ID, csrf, u.AuthEpoch, s.Now().Add(ttl))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.New(409, "account_changed", "the account changed while signing in; sign in again")
	}
	return nil
}

// LockUser loads a user and row-locks it until the transaction ends. Every
// decision about a user's sign-in or rights is taken under this lock.
func (s *Store) LockUser(ctx context.Context, q Q, id uuid.UUID) (User, error) {
	u, err := scanUser(q.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id = $1 FOR UPDATE`, id))
	return u, notFound(err, "user")
}

// LockActor share-locks the acting user's row and reports whether they are a
// superadmin. ok is false when the account changed since the session was read
// (epoch moved) or was disabled. Rights changes lock the row for update, so
// they wait for the caller's transaction or are seen by it.
func (s *Store) LockActor(ctx context.Context, q Q, id uuid.UUID, epoch int64) (superadmin, ok bool, err error) {
	err = q.QueryRow(ctx, `SELECT is_superadmin FROM users
		WHERE id = $1 AND auth_epoch = $2 AND disabled_at IS NULL FOR SHARE`, id, epoch).Scan(&superadmin)
	if err == pgx.ErrNoRows {
		return false, false, nil
	}
	return superadmin, err == nil, err
}

// SetInvitedBy records the workspace whose admin created the account.
func (s *Store) SetInvitedBy(ctx context.Context, q Q, id, workspaceID uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE users SET invited_by_workspace = $2 WHERE id = $1`, id, workspaceID)
	return err
}

// SessionByHash loads a live session together with its user and slides its
// expiry. One statement reads both, so the user's rights match the epoch the
// session was checked against; a disabled user has no session.
func (s *Store) SessionByHash(ctx context.Context, q Q, idHash []byte, idle time.Duration) (Session, User, error) {
	var ss Session
	var u User
	err := q.QueryRow(ctx, `UPDATE sessions SET last_seen_at = now(),
			expires_at = LEAST(sessions.created_at + interval '30 days', now() + make_interval(secs => $2))
		FROM users u
		WHERE sessions.id_hash = $1 AND sessions.expires_at > now()
			AND u.id = sessions.user_id AND sessions.auth_epoch = u.auth_epoch AND u.disabled_at IS NULL
		RETURNING sessions.csrf_token, sessions.expires_at, `+userColsQ, idHash, idle.Seconds()).Scan(
		&ss.CSRFToken, &ss.ExpiresAt,
		&u.ID, &u.Email, &u.Name, &u.PasswordHash, &u.IsSuperadmin,
		&u.OIDCIssuer, &u.OIDCSubject, &u.DisabledAt, &u.LastLoginAt, &u.CreatedAt, &u.PasswordViaWorkspace, &u.InvitedByWorkspace, &u.AuthEpoch)
	if err != nil {
		return ss, u, notFound(err, "session")
	}
	ss.UserID = u.ID
	u.HasPassword = u.PasswordHash != ""
	u.SSO = u.OIDCSubject != ""
	return ss, u, nil
}

// DeleteSession removes a session.
func (s *Store) DeleteSession(ctx context.Context, q Q, idHash []byte) error {
	_, err := q.Exec(ctx, `DELETE FROM sessions WHERE id_hash = $1`, idHash)
	return err
}

// DeleteUserSessions removes all sessions of a user.
func (s *Store) DeleteUserSessions(ctx context.Context, q Q, userID uuid.UUID) error {
	_, err := q.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID)
	return err
}

// PurgeExpired deletes expired sessions, tokens and client tokens, and
// Idempotency-Key records older than a day.
func (s *Store) PurgeExpired(ctx context.Context, q Q) error {
	for _, sql := range []string{
		`DELETE FROM sessions WHERE expires_at < now()`,
		`DELETE FROM user_tokens WHERE expires_at < now() - interval '1 day'`,
		`DELETE FROM client_tokens WHERE expires_at < now()`,
		`DELETE FROM mgmt_requests WHERE created_at < now() - interval '1 day'`,
	} {
		if _, err := q.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}
