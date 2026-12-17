// Package panel serves the administration panel: its JSON API under /api,
// the OIDC endpoints under /auth and the single-page application.
package panel

import (
	"bytes"
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/config"
	"github.com/kodbrew/openconsentry/internal/consent"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/obs"
	"github.com/kodbrew/openconsentry/internal/store"
	"github.com/kodbrew/openconsentry/internal/translate"
)

// Server is the panel backend.
type Server struct {
	Store   *store.Store
	Consent *consent.Service
	Log     *slog.Logger
	Cfg     config.Config
	OIDC    *auth.OIDC // nil when disabled
	// Translator holds the machine translation providers; nil or empty when none is configured.
	Translator *translate.Service
	// Started is when the first-run window opened (see StartFirstRun); zero means the process start.
	Started time.Time
	// Now returns the current time; nil means time.Now. Tests replace it.
	Now func() time.Time

	limiter         *limiter
	translateBudget *budget
	hasUsers        atomic.Bool // a user exists (kept once seen, for the life of the process)
	firstRunArmed   atomic.Bool // the users table was empty at start (StartFirstRun): the first-run window applies
}

type ctxKey int

const (
	userKey ctxKey = iota
	sessionKey
	wsKey
	roleKey
	needKey
)

type sessionInfo struct {
	hash []byte
	csrf string
}

type handler func(w http.ResponseWriter, r *http.Request) error

func (s *Server) serve(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			httpx.Error(w, r, s.Log, err)
		}
	}
}

// Routes registers panel routes.
func (s *Server) Routes(mux *http.ServeMux) {
	s.limiter = newLimiter(10 * time.Minute)
	s.translateBudget = newBudget(translateSpan, translatePerSpan, limiterMaxKeys)

	mux.HandleFunc("GET /api/auth/config", s.serve(s.authConfig))
	mux.HandleFunc("POST /api/auth/login", s.serve(s.login))
	mux.HandleFunc("POST /api/auth/logout", s.serve(s.logout))
	mux.HandleFunc("POST /api/auth/setup/peek", s.serve(s.peekSetup))
	mux.HandleFunc("POST /api/auth/setup", s.serve(s.completeSetup))
	mux.HandleFunc("GET /api/auth/first-run", s.serve(s.firstRunStatus))
	mux.HandleFunc("POST /api/auth/first-run", s.serve(s.createFirstAdmin))
	mux.HandleFunc("GET /auth/oidc/start", s.oidcStart)
	mux.HandleFunc("GET /auth/oidc/callback", s.oidcCallback)

	u := s.user
	mux.Handle("GET /api/me", u(s.me))
	mux.Handle("PATCH /api/me", u(s.updateMe))
	mux.Handle("POST /api/me/password", u(s.changePassword))

	a := s.superadmin
	mux.Handle("GET /api/admin/workspaces", a(s.adminListWorkspaces))
	mux.Handle("POST /api/admin/workspaces", a(s.adminCreateWorkspace))
	mux.Handle("PATCH /api/admin/workspaces/{ws}", a(s.adminUpdateWorkspace))
	mux.Handle("POST /api/admin/workspaces/{ws}/archive", a(s.adminArchiveWorkspace))
	mux.Handle("GET /api/admin/users", a(s.adminListUsers))
	mux.Handle("POST /api/admin/users", a(s.adminCreateUser))
	mux.Handle("PATCH /api/admin/users/{id}", a(s.adminUpdateUser))
	mux.Handle("POST /api/admin/users/{id}/password-link", a(s.adminPasswordLink))

	w := func(role string, h handler) http.Handler { return s.workspace(role, h) }
	mux.Handle("GET /api/w/{ws}/overview", w("viewer", s.overview))
	mux.Handle("GET /api/w/{ws}/settings", w("viewer", s.getSettings))
	mux.Handle("PATCH /api/w/{ws}/settings", w("admin", s.updateSettings))
	mux.Handle("GET /api/w/{ws}/appearance", w("viewer", s.getAppearance))
	mux.Handle("PUT /api/w/{ws}/appearance", w("publisher", s.updateAppearance))

	mux.Handle("GET /api/w/{ws}/documents", w("viewer", s.listDocuments))
	mux.Handle("POST /api/w/{ws}/documents", w("editor", s.createDocument))
	mux.Handle("GET /api/w/{ws}/documents/{id}", w("viewer", s.getDocument))
	mux.Handle("PATCH /api/w/{ws}/documents/{id}", w("editor", s.updateDocument))
	mux.Handle("POST /api/w/{ws}/documents/{id}/archive", w("publisher", s.archiveDocument))
	mux.Handle("POST /api/w/{ws}/documents/{id}/restore", w("publisher", s.restoreDocument))
	mux.Handle("PUT /api/w/{ws}/documents/{id}/public-link", w("publisher", s.publicLink))
	mux.Handle("GET /api/w/{ws}/documents/{id}/versions/{n}", w("viewer", s.getVersion))
	mux.Handle("POST /api/w/{ws}/documents/{id}/draft", w("editor", s.startDraft))
	mux.Handle("PUT /api/w/{ws}/documents/{id}/draft", w("editor", s.saveDraft))
	mux.Handle("DELETE /api/w/{ws}/documents/{id}/draft", w("editor", s.discardDraft))
	mux.Handle("POST /api/w/{ws}/documents/{id}/draft/publish", w("publisher", s.publishDraft))
	mux.Handle("POST /api/w/{ws}/documents/{id}/translate", w("editor", s.translateDocument))
	mux.Handle("POST /api/w/{ws}/preview", w("editor", s.preview))

	mux.Handle("GET /api/w/{ws}/gates", w("viewer", s.listGates))
	mux.Handle("POST /api/w/{ws}/gates", w("publisher", s.createGate))
	mux.Handle("GET /api/w/{ws}/gates/{id}", w("viewer", s.getGate))
	mux.Handle("PUT /api/w/{ws}/gates/{id}", w("publisher", s.updateGate))
	mux.Handle("DELETE /api/w/{ws}/gates/{id}", w("publisher", s.deleteGate))
	mux.Handle("POST /api/w/{ws}/gates/{id}/preview", w("viewer", s.previewGate))

	mux.Handle("GET /api/w/{ws}/customers", w("viewer", s.listCustomers))
	mux.Handle("GET /api/w/{ws}/customers/{id}", w("viewer", s.getCustomer))
	mux.Handle("GET /api/w/{ws}/customers/{id}/export", w("viewer", s.exportCustomer))
	mux.Handle("POST /api/w/{ws}/customers/{id}/erase", w("admin", s.eraseCustomer))
	mux.Handle("GET /api/w/{ws}/events", w("viewer", s.listEvents))
	mux.Handle("GET /api/w/{ws}/events/{id}", w("viewer", s.getEvent))
	mux.Handle("POST /api/w/{ws}/verify", w("publisher", s.verifyChain))

	mux.Handle("GET /api/w/{ws}/keys", w("admin", s.listKeys))
	mux.Handle("POST /api/w/{ws}/keys", w("admin", s.createKey))
	mux.Handle("DELETE /api/w/{ws}/keys/{id}", w("admin", s.revokeKey))
	mux.Handle("GET /api/w/{ws}/members", w("viewer", s.listMembers))
	mux.Handle("POST /api/w/{ws}/members", w("admin", s.addMember))
	mux.Handle("PATCH /api/w/{ws}/members/{user}", w("admin", s.updateMember))
	mux.Handle("DELETE /api/w/{ws}/members/{user}", w("admin", s.removeMember))
	mux.Handle("POST /api/w/{ws}/members/{user}/password-link", w("admin", s.memberPasswordLink))
	mux.Handle("GET /api/w/{ws}/members/{user}/created", w("admin", s.membersCreatedBy))
	mux.Handle("GET /api/w/{ws}/audit", w("admin", s.listAudit))

	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.Error(w, r, s.Log, apperr.NotFound("route"))
	}))
}

// ---- middleware ----

func (s *Server) loadSession(r *http.Request) (store.User, sessionInfo, error) {
	c, err := r.Cookie(s.cookieName(r))
	if err != nil || c.Value == "" {
		return store.User{}, sessionInfo{}, apperr.Unauthorized("sign in required")
	}
	h := s.sessionHash(r, c.Value)
	sess, u, err := s.Store.SessionByHash(r.Context(), s.Store.Pool, h, s.Cfg.SessionTTL)
	if err != nil {
		return store.User{}, sessionInfo{}, apperr.Unauthorized("sign in required")
	}
	return u, sessionInfo{hash: h, csrf: sess.CSRFToken}, nil
}

// checkCSRF requires the session CSRF token header and a same-origin Origin on unsafe methods.
func (s *Server) checkCSRF(r *http.Request, si sessionInfo) error {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return nil
	}
	if !s.sameOrigin(r) {
		return apperr.Forbidden("cross-origin request rejected")
	}
	if t := r.Header.Get("X-CSRF-Token"); t == "" || subtle.ConstantTimeCompare([]byte(t), []byte(si.csrf)) != 1 {
		return apperr.Forbidden("missing or invalid CSRF token")
	}
	return nil
}

func (s *Server) user(h handler) http.Handler {
	return s.serve(func(w http.ResponseWriter, r *http.Request) error {
		// Read the whole body before checking rights, so a client cannot pass
		// the check and then hold the request open while its rights change.
		if r.Body != nil && r.Method != http.MethodGet && r.Method != http.MethodHead {
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, httpx.MaxBody))
			if err != nil {
				return apperr.New(http.StatusRequestEntityTooLarge, "body_too_large", "request body is too large or incomplete")
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		u, si, err := s.loadSession(r)
		if err != nil {
			return err
		}
		if err := s.checkCSRF(r, si); err != nil {
			return err
		}
		ctx := context.WithValue(r.Context(), userKey, u)
		ctx = context.WithValue(ctx, sessionKey, si)
		return h(w, r.WithContext(ctx))
	})
}

func (s *Server) superadmin(h handler) http.Handler {
	return s.user(func(w http.ResponseWriter, r *http.Request) error {
		if !currentUser(r).IsSuperadmin {
			return apperr.Forbidden("instance administrators only")
		}
		return h(w, r.WithContext(context.WithValue(r.Context(), needKey, need{superadmin: true})))
	})
}

func (s *Server) workspace(minRole string, h handler) http.Handler {
	return s.user(func(w http.ResponseWriter, r *http.Request) error {
		u := currentUser(r)
		ws, err := s.Store.WorkspaceBySlug(r.Context(), s.Store.Pool, r.PathValue("ws"))
		if err != nil {
			return apperr.NotFound("workspace")
		}
		// Read the role with the epoch the session was checked against, so a
		// rights change committed in between cannot widen this request.
		role, superadmin, ok, err := s.Store.SessionRole(r.Context(), s.Store.Pool, ws.ID, u.ID, u.AuthEpoch)
		if err != nil {
			return err
		}
		if !ok || superadmin != u.IsSuperadmin {
			return apperr.Unauthorized("sign in required")
		}
		if u.IsSuperadmin {
			role = "admin"
		}
		if role == "" {
			return apperr.NotFound("workspace") // do not reveal existence
		}
		if !store.RoleAtLeast(role, minRole) {
			return apperr.Forbidden("this action needs the %s role", minRole)
		}
		if ws.ArchivedAt != nil && r.Method != http.MethodGet {
			return apperr.Conflict("workspace_archived", "the workspace is archived")
		}
		ctx := context.WithValue(r.Context(), wsKey, ws)
		ctx = context.WithValue(ctx, roleKey, role)
		ctx = context.WithValue(ctx, needKey, need{minRole: minRole})
		return h(w, r.WithContext(ctx))
	})
}

func currentUser(r *http.Request) store.User    { return r.Context().Value(userKey).(store.User) }
func currentWS(r *http.Request) store.Workspace { return r.Context().Value(wsKey).(store.Workspace) }
func currentRole(r *http.Request) string        { return r.Context().Value(roleKey).(string) }
func userID(r *http.Request) *uuid.UUID         { id := currentUser(r).ID; return &id }
func wsID(r *http.Request) *uuid.UUID           { id := currentWS(r).ID; return &id }

func (s *Server) audit(r *http.Request, q store.Q, action, target string, details map[string]any) error {
	var ws *uuid.UUID
	if v, ok := r.Context().Value(wsKey).(store.Workspace); ok {
		ws = &v.ID
	}
	return s.Store.Audit(r.Context(), q, ws, userID(r), action, target, details)
}

// need is what the route required of the caller, checked again inside each
// write transaction.
type need struct {
	superadmin bool
	minRole    string
}

// tx runs fn in a transaction that first re-checks the caller's rights under
// share locks. The middleware checked them when the request arrived; a
// removal, demotion or account change committed since then must not let this
// request through.
func (s *Server) tx(r *http.Request, fn func(tx pgx.Tx) error) error {
	err := s.Store.Tx(r.Context(), func(tx pgx.Tx) error {
		if err := s.recheckActor(r, tx); err != nil {
			return err
		}
		return fn(tx)
	})
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "40P01" {
		return apperr.Conflict("concurrent_change", "another change ran at the same time; try again")
	}
	return err
}

func (s *Server) recheckActor(r *http.Request, tx pgx.Tx) error {
	u, ok := r.Context().Value(userKey).(store.User)
	if !ok {
		return nil
	}
	super, ok, err := s.Store.LockActor(r.Context(), tx, u.ID, u.AuthEpoch)
	if err != nil {
		return err
	}
	if !ok {
		return apperr.Unauthorized("sign in required")
	}
	n, _ := r.Context().Value(needKey).(need)
	if n.superadmin && !super {
		return apperr.Forbidden("instance administrators only")
	}
	if n.minRole == "" || super {
		return nil
	}
	role, err := s.Store.LockMemberRole(r.Context(), tx, currentWS(r).ID, u.ID)
	if err != nil {
		return err
	}
	if role == "" {
		return apperr.NotFound("workspace")
	}
	if !store.RoleAtLeast(role, n.minRole) {
		return apperr.Forbidden("this action needs the %s role", n.minRole)
	}
	return nil
}

// needRoleTx checks, under the same share locks as recheckActor, that the
// caller has at least role in the current workspace: for a step of a request
// that needs more than the route's own minimum.
func (s *Server) needRoleTx(r *http.Request, tx pgx.Tx, role, what string) error {
	u := currentUser(r)
	super, ok, err := s.Store.LockActor(r.Context(), tx, u.ID, u.AuthEpoch)
	if err != nil {
		return err
	}
	if !ok {
		return apperr.Unauthorized("sign in required")
	}
	if super {
		return nil
	}
	have, err := s.Store.LockMemberRole(r.Context(), tx, currentWS(r).ID, u.ID)
	if err != nil {
		return err
	}
	if !store.RoleAtLeast(have, role) {
		return apperr.Forbidden("%s needs the %s role", what, role)
	}
	return nil
}

// ---- auth ----

func (s *Server) authConfig(w http.ResponseWriter, r *http.Request) error {
	httpx.JSON(w, 200, map[string]any{
		"local": s.Cfg.LocalAuth, "oidc": s.OIDC != nil, "oidc_label": s.Cfg.OIDCButtonLabel, "version": s.Cfg.Version,
	})
	return nil
}

// startSession signs u in. u must be the state the credentials were checked
// against: the session is refused if the account changed since.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, q store.Q, u store.User) error {
	tok := auth.RandomToken(32)
	if err := s.Store.CreateSession(r.Context(), q, s.sessionHash(r, tok), u, auth.RandomToken(24), s.Cfg.SessionTTL); err != nil {
		return err
	}
	_ = s.Store.TouchLogin(r.Context(), q, u.ID)
	http.SetCookie(w, s.sessionCookie(r, tok, 30*24*time.Hour))
	s.Log.InfoContext(r.Context(), "user signed in", "event", "auth.login", "user_id", "u_"+u.ID.String())
	return nil
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	if !s.Cfg.LocalAuth {
		return apperr.Forbidden("password sign-in is disabled")
	}
	if !s.sameOrigin(r) {
		return apperr.Forbidden("cross-origin request rejected")
	}
	var b struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	ip := httpx.ClientIP(r, s.Cfg.ClientIP())
	email := store.NormalizeEmail(b.Email)
	u, err := s.Store.UserByEmail(r.Context(), s.Store.Pool, email)
	if err != nil && !apperr.Is(err, "not_found") {
		return err
	}
	// Count the attempt before checking the password so parallel guesses cannot exceed the limit.
	// Known and unknown emails get the same per-account limit so a 429 reveals nothing; counters of
	// real accounts are keyed by user id and never evicted, so floods cannot reset them.
	ipKey, acctKey := ipBucket(ip), "email:"+email
	if err == nil {
		acctKey = "user:" + u.ID.String()
	}
	if !s.limiter.take(ipKey, acctKey, err == nil) {
		return apperr.New(http.StatusTooManyRequests, "rate_limited", "too many attempts; try again in a few minutes")
	}
	// Accounts linked to single sign-on belong to the identity provider: no password sign-in.
	ok := auth.VerifyPassword(u.PasswordHash, b.Password)
	if !ok || u.DisabledAt != nil || (u.SSO && s.OIDC != nil) {
		s.Log.WarnContext(r.Context(), "sign-in failed", "event", "auth.login_failed")
		return apperr.Unauthorized("email or password is incorrect")
	}
	s.limiter.succeeded(ipKey, acctKey, true)
	if err := s.startSession(w, r, s.Store.Pool, u); err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(s.cookieName(r)); err == nil {
		_ = s.Store.DeleteSession(r.Context(), s.Store.Pool, s.sessionHash(r, c.Value))
	}
	http.SetCookie(w, s.sessionCookie(r, "", -1))
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) peekSetup(w http.ResponseWriter, r *http.Request) error {
	// The token travels in the body (and in the URL fragment on the page), never in a
	// request path, so it stays out of access logs and traces.
	var b struct {
		Token string `json:"token"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	t, err := s.Store.PeekUserToken(r.Context(), s.Store.Pool, auth.HashToken(b.Token))
	if err != nil {
		return err
	}
	u, err := s.Store.UserByID(r.Context(), s.Store.Pool, t.UserID)
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"email": u.Email, "name": u.Name, "purpose": t.Purpose})
	return nil
}

func (s *Server) completeSetup(w http.ResponseWriter, r *http.Request) error {
	if !s.Cfg.LocalAuth {
		return apperr.Forbidden("password sign-in is disabled")
	}
	var b struct {
		Token    string `json:"token"`
		Password string `json:"password"`
		Name     string `json:"name"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	if err := auth.CheckPasswordPolicy(b.Password); err != nil {
		return apperr.Invalid("%s", err.Error())
	}
	hash := auth.HashPassword(b.Password) // outside the transaction: hashing may queue
	peek, err := s.Store.PeekUserToken(r.Context(), s.Store.Pool, auth.HashToken(b.Token))
	if err != nil {
		return err
	}
	// Lock order everywhere: user row first, then its tokens.
	err = s.Store.Tx(r.Context(), func(tx pgx.Tx) error {
		cur, err := s.Store.LockUser(r.Context(), tx, peek.UserID)
		if err != nil {
			return err
		}
		t, err := s.Store.ConsumeUserToken(r.Context(), tx, auth.HashToken(b.Token))
		if err != nil {
			return err
		}
		if t.UserID != cur.ID {
			return apperr.New(400, "invalid_token", "this link is invalid or has expired")
		}
		if cur.SSO {
			return apperr.Forbidden("this account signs in with single sign-on")
		}
		if cur.DisabledAt != nil {
			return apperr.Forbidden("this account is disabled")
		}
		// A link from a workspace admin is only good for the pending account it was
		// issued for; if the account has since gained a password, a sign-in or wider
		// rights, it is void.
		if t.Scope == "workspace" {
			n, err := s.Store.MembershipCount(r.Context(), tx, cur.ID)
			if err != nil {
				return err
			}
			role := ""
			if t.WorkspaceID != nil {
				if role, err = s.Store.MemberRole(r.Context(), tx, *t.WorkspaceID, cur.ID); err != nil {
					return err
				}
			}
			if cur.HasPassword || cur.LastLoginAt != nil || cur.IsSuperadmin || n != 1 || role == "" {
				return apperr.New(400, "invalid_token", "this link is invalid or has expired")
			}
		}
		if err := s.Store.SetPasswordFromLink(r.Context(), tx, cur.ID, hash, t.Scope == "workspace"); err != nil {
			return err
		}
		// A workspace link shows up in that workspace's log, where its admin issued it.
		if err := s.Store.Audit(r.Context(), tx, t.WorkspaceID, &cur.ID, "user.setup_completed", cur.Email,
			map[string]any{"purpose": t.Purpose, "scope": t.Scope}); err != nil {
			return err
		}
		if strings.TrimSpace(b.Name) != "" {
			if err := s.Store.UpdateUserName(r.Context(), tx, cur.ID, b.Name); err != nil {
				return err
			}
		}
		if err := s.Store.DeleteUserSessions(r.Context(), tx, cur.ID); err != nil {
			return err
		}
		u, err := s.Store.UserByID(r.Context(), tx, cur.ID)
		if err != nil {
			return err
		}
		return s.startSession(w, r, tx, u)
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

func safeReturn(ret string) string {
	if ret == "" || !strings.HasPrefix(ret, "/") || strings.HasPrefix(ret, "//") || strings.HasPrefix(ret, "/\\") {
		return "/"
	}
	if u, err := url.Parse(ret); err != nil || u.Host != "" || u.Scheme != "" {
		return "/"
	}
	return ret
}

func (s *Server) oidcStart(w http.ResponseWriter, r *http.Request) {
	if s.OIDC == nil {
		http.Redirect(w, r, "/login?error=sso_disabled", http.StatusFound)
		return
	}
	if err := s.OIDC.Start(w, r, safeReturn(r.URL.Query().Get("return"))); err != nil {
		s.Log.ErrorContext(r.Context(), "oidc start failed", "event", "auth.oidc_error", obs.Err(err))
		http.Redirect(w, r, "/login?error=sso_unavailable", http.StatusFound)
	}
}

func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	fail := func(code string, err error) {
		if err != nil {
			s.Log.WarnContext(r.Context(), "oidc sign-in failed", "event", "auth.oidc_failed", "reason", code, obs.Err(err))
		}
		http.Redirect(w, r, "/login?error="+code, http.StatusFound)
	}
	if s.OIDC == nil {
		fail("sso_disabled", nil)
		return
	}
	id, err := s.OIDC.Finish(w, r)
	if err != nil {
		if errors.Is(err, auth.ErrFlow) {
			fail("sso_expired", err)
		} else {
			fail("sso_failed", err)
		}
		return
	}
	u, err := s.resolveOIDCUser(r, id)
	if err != nil {
		if e, ok := apperr.As(err); ok {
			fail(e.Code, nil)
		} else {
			fail("sso_failed", err)
		}
		return
	}
	if err := s.startSession(w, r, s.Store.Pool, u); err != nil {
		fail("sso_failed", err)
		return
	}
	http.Redirect(w, r, safeReturn(id.Return), http.StatusFound)
}

// resolveOIDCUser maps an identity to a user: by issuer+subject, then by verified email, then auto-creation.
func (s *Server) resolveOIDCUser(r *http.Request, id auth.Identity) (store.User, error) {
	ctx := r.Context()
	isAdmin := false
	if s.Cfg.OIDCAdminGroup != "" {
		for _, g := range id.Groups {
			if g == s.Cfg.OIDCAdminGroup {
				isAdmin = true
			}
		}
	}
	var u store.User
	err := s.Store.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		u, err = s.Store.UserByOIDC(ctx, tx, id.Issuer, id.Subject)
		if apperr.Is(err, "not_found") {
			if id.Email == "" || !id.EmailVerified {
				return apperr.New(403, "sso_email_unverified", "your identity provider did not send a verified email")
			}
			u, err = s.Store.UserByEmail(ctx, tx, id.Email)
			if apperr.Is(err, "not_found") {
				if !s.Cfg.OIDCAutoCreate && !isAdmin {
					return apperr.New(403, "sso_not_invited", "ask an administrator to invite you")
				}
				u, err = s.Store.CreateUser(ctx, tx, id.Email, id.Name, "", false)
			}
			if err != nil {
				return err
			}
			if u, err = s.Store.LockUser(ctx, tx, u.ID); err != nil {
				return err
			}
			if u.OIDCSubject != "" {
				return apperr.New(403, "sso_conflict", "this email is linked to another sign-in")
			}
			// Matching by email is only as strong as the provider's email verification.
			// By default it claims only accounts nobody has used yet (pending invites, or
			// accounts created for single sign-on); taking over an account that already
			// has a password or a sign-in needs OC_OIDC_LINK_EXISTING.
			if (u.HasPassword || u.LastLoginAt != nil) && !s.Cfg.OIDCLinkExisting {
				return apperr.New(403, "sso_link_refused", "this account already signs in with a password")
			}
			if err := s.Store.LinkOIDC(ctx, tx, u.ID, id.Issuer, id.Subject, id.Name); err != nil {
				return err
			}
			// From now on the identity provider owns the account. LinkOIDC drops any
			// password (it may have been set by whoever held a setup link); drop sessions too.
			if err := s.Store.DeleteUserSessions(ctx, tx, u.ID); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		// Decide on the locked, current row like every other rights change.
		if u, err = s.Store.LockUser(ctx, tx, u.ID); err != nil {
			return err
		}
		// The admin group is authoritative for superadmin when configured.
		if s.Cfg.OIDCAdminGroup != "" && u.IsSuperadmin != isAdmin {
			if err := s.Store.SetSuperadmin(ctx, tx, u.ID, isAdmin); err != nil {
				return err
			}
			if err := s.Store.Audit(ctx, tx, nil, nil, "user.superadmin_changed", u.Email,
				map[string]any{"superadmin": isAdmin, "via": "oidc_group"}); err != nil {
				return err
			}
		}
		u, err = s.Store.UserByID(ctx, tx, u.ID)
		return err
	})
	if err != nil {
		return u, err
	}
	if u.DisabledAt != nil {
		return u, apperr.New(403, "account_disabled", "this account is disabled")
	}
	return u, nil
}

// ---- me ----

func (s *Server) me(w http.ResponseWriter, r *http.Request) error {
	u := currentUser(r)
	var wss []store.WorkspaceWithRole
	var err error
	if u.IsSuperadmin {
		wss, err = s.Store.ListWorkspaces(r.Context(), s.Store.Pool)
	} else {
		wss, err = s.Store.ListUserWorkspaces(r.Context(), s.Store.Pool, u.ID)
	}
	if err != nil {
		return err
	}
	if wss == nil {
		wss = []store.WorkspaceWithRole{}
	}
	si := r.Context().Value(sessionKey).(sessionInfo)
	// Provider names only, never keys or addresses.
	httpx.JSON(w, 200, map[string]any{"user": u, "workspaces": wss, "csrf_token": si.csrf, "local_auth": s.Cfg.LocalAuth,
		"translation_providers": s.Translator.Names()})
	return nil
}

func (s *Server) updateMe(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Name string `json:"name"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	if err := s.Store.UpdateUserName(r.Context(), s.Store.Pool, currentUser(r).ID, b.Name); err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) error {
	if !s.Cfg.LocalAuth {
		return apperr.Forbidden("password sign-in is disabled")
	}
	var b struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	u := currentUser(r)
	if u.SSO {
		return apperr.Forbidden("this account signs in with single sign-on; change the password at your identity provider")
	}
	if !u.HasPassword || !auth.VerifyPassword(u.PasswordHash, b.Current) {
		return apperr.New(400, "wrong_password", "current password is incorrect")
	}
	if err := auth.CheckPasswordPolicy(b.New); err != nil {
		return apperr.Invalid("%s", err.Error())
	}
	hash := auth.HashPassword(b.New) // outside the transaction: hashing may queue
	err := s.Store.Tx(r.Context(), func(tx pgx.Tx) error {
		locked, err := s.Store.LockUser(r.Context(), tx, u.ID)
		if err != nil {
			return err
		}
		// The current password was checked against the row this request
		// started with. Every change that matters (password, SSO link,
		// disable, rights) bumps the epoch, so an unchanged epoch and hash
		// mean that check still holds under the lock.
		if locked.AuthEpoch != u.AuthEpoch || locked.PasswordHash != u.PasswordHash ||
			locked.SSO || locked.DisabledAt != nil {
			return apperr.New(409, "account_changed", "the account changed; sign in again")
		}
		if err := s.Store.SetPassword(r.Context(), tx, u.ID, hash); err != nil {
			return err
		}
		if err := s.Store.Audit(r.Context(), tx, nil, &u.ID, "user.password_changed", u.Email, nil); err != nil {
			return err
		}
		// The new epoch ends every session; sign this browser in again.
		if err := s.Store.DeleteUserSessions(r.Context(), tx, u.ID); err != nil {
			return err
		}
		fresh, err := s.Store.UserByID(r.Context(), tx, u.ID)
		if err != nil {
			return err
		}
		return s.startSession(w, r, tx, fresh)
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ipBucket groups IPv6 addresses by /64 so one host cannot mint unlimited keys.
func ipBucket(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil || a.Is4() {
		return ip
	}
	p, _ := a.Prefix(64)
	return p.String()
}
