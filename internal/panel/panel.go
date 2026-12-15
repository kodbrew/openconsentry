// Package panel serves the administration panel: its JSON API under /api,
// the OIDC endpoints under /auth and the single-page application.
package panel

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/config"
	"github.com/kodbrew/openconsentry/internal/consent"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/obs"
	"github.com/kodbrew/openconsentry/internal/store"
)

// Server is the panel backend.
type Server struct {
	Store   *store.Store
	Consent *consent.Service
	Log     *slog.Logger
	Cfg     config.Config
	OIDC    *auth.OIDC // nil when disabled

	limiter *limiter
}

type ctxKey int

const (
	userKey ctxKey = iota
	sessionKey
	wsKey
	roleKey
)

type sessionInfo struct {
	hash []byte
	csrf string
}

func (s *Server) cookieName() string {
	if s.Cfg.SecureCookies {
		return "__Host-oc_session"
	}
	return "oc_session"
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

	mux.HandleFunc("GET /api/auth/config", s.serve(s.authConfig))
	mux.HandleFunc("POST /api/auth/login", s.serve(s.login))
	mux.HandleFunc("POST /api/auth/logout", s.serve(s.logout))
	mux.HandleFunc("GET /api/auth/setup/{token}", s.serve(s.peekSetup))
	mux.HandleFunc("POST /api/auth/setup", s.serve(s.completeSetup))
	mux.HandleFunc("GET /auth/oidc/start", s.oidcStart)
	mux.HandleFunc("GET /auth/oidc/callback", s.oidcCallback)

	u := s.user
	mux.Handle("GET /api/me", u(s.me))
	mux.Handle("PATCH /api/me", u(s.updateMe))
	mux.Handle("POST /api/me/password", u(s.changePassword))

	a := s.superadmin
	mux.Handle("GET /api/admin/workspaces", a(s.adminListWorkspaces))
	mux.Handle("POST /api/admin/workspaces", a(s.adminCreateWorkspace))
	mux.Handle("POST /api/admin/workspaces/{ws}/archive", a(s.adminArchiveWorkspace))
	mux.Handle("GET /api/admin/users", a(s.adminListUsers))
	mux.Handle("POST /api/admin/users", a(s.adminCreateUser))
	mux.Handle("PATCH /api/admin/users/{id}", a(s.adminUpdateUser))
	mux.Handle("POST /api/admin/users/{id}/password-link", a(s.adminPasswordLink))

	w := func(role string, h handler) http.Handler { return s.workspace(role, h) }
	mux.Handle("GET /api/w/{ws}/overview", w("viewer", s.overview))
	mux.Handle("GET /api/w/{ws}/settings", w("viewer", s.getSettings))
	mux.Handle("PATCH /api/w/{ws}/settings", w("admin", s.updateSettings))

	mux.Handle("GET /api/w/{ws}/documents", w("viewer", s.listDocuments))
	mux.Handle("POST /api/w/{ws}/documents", w("editor", s.createDocument))
	mux.Handle("GET /api/w/{ws}/documents/{id}", w("viewer", s.getDocument))
	mux.Handle("PATCH /api/w/{ws}/documents/{id}", w("editor", s.updateDocument))
	mux.Handle("POST /api/w/{ws}/documents/{id}/archive", w("publisher", s.archiveDocument))
	mux.Handle("POST /api/w/{ws}/documents/{id}/restore", w("publisher", s.restoreDocument))
	mux.Handle("GET /api/w/{ws}/documents/{id}/versions/{n}", w("viewer", s.getVersion))
	mux.Handle("POST /api/w/{ws}/documents/{id}/draft", w("editor", s.startDraft))
	mux.Handle("PUT /api/w/{ws}/documents/{id}/draft", w("editor", s.saveDraft))
	mux.Handle("DELETE /api/w/{ws}/documents/{id}/draft", w("editor", s.discardDraft))
	mux.Handle("POST /api/w/{ws}/documents/{id}/draft/publish", w("publisher", s.publishDraft))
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
	mux.Handle("POST /api/w/{ws}/verify", w("viewer", s.verifyChain))

	mux.Handle("GET /api/w/{ws}/keys", w("admin", s.listKeys))
	mux.Handle("POST /api/w/{ws}/keys", w("admin", s.createKey))
	mux.Handle("DELETE /api/w/{ws}/keys/{id}", w("admin", s.revokeKey))
	mux.Handle("GET /api/w/{ws}/members", w("viewer", s.listMembers))
	mux.Handle("POST /api/w/{ws}/members", w("admin", s.addMember))
	mux.Handle("PATCH /api/w/{ws}/members/{user}", w("admin", s.updateMember))
	mux.Handle("DELETE /api/w/{ws}/members/{user}", w("admin", s.removeMember))
	mux.Handle("POST /api/w/{ws}/members/{user}/password-link", w("admin", s.memberPasswordLink))
	mux.Handle("GET /api/w/{ws}/audit", w("admin", s.listAudit))

	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.Error(w, r, s.Log, apperr.NotFound("route"))
	}))
}

// ---- middleware ----

func (s *Server) loadSession(r *http.Request) (store.User, sessionInfo, error) {
	c, err := r.Cookie(s.cookieName())
	if err != nil || c.Value == "" {
		return store.User{}, sessionInfo{}, apperr.Unauthorized("sign in required")
	}
	h := auth.HashToken(c.Value)
	sess, err := s.Store.SessionByHash(r.Context(), s.Store.Pool, h, s.Cfg.SessionTTL)
	if err != nil {
		return store.User{}, sessionInfo{}, apperr.Unauthorized("sign in required")
	}
	u, err := s.Store.UserByID(r.Context(), s.Store.Pool, sess.UserID)
	if err != nil || u.DisabledAt != nil {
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
	if o := r.Header.Get("Origin"); o != "" && !strings.EqualFold(o, s.Cfg.PublicURL) {
		return apperr.Forbidden("cross-origin request rejected")
	}
	if t := r.Header.Get("X-CSRF-Token"); t == "" || subtle.ConstantTimeCompare([]byte(t), []byte(si.csrf)) != 1 {
		return apperr.Forbidden("missing or invalid CSRF token")
	}
	return nil
}

func (s *Server) user(h handler) http.Handler {
	return s.serve(func(w http.ResponseWriter, r *http.Request) error {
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
		return h(w, r)
	})
}

func (s *Server) workspace(minRole string, h handler) http.Handler {
	return s.user(func(w http.ResponseWriter, r *http.Request) error {
		u := currentUser(r)
		ws, err := s.Store.WorkspaceBySlug(r.Context(), s.Store.Pool, r.PathValue("ws"))
		if err != nil {
			return apperr.NotFound("workspace")
		}
		role, err := s.Store.MemberRole(r.Context(), s.Store.Pool, ws.ID, u.ID)
		if err != nil {
			return err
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

func (s *Server) tx(r *http.Request, fn func(tx pgx.Tx) error) error {
	return s.Store.Tx(r.Context(), fn)
}

// ---- auth ----

func (s *Server) authConfig(w http.ResponseWriter, r *http.Request) error {
	httpx.JSON(w, 200, map[string]any{
		"local": s.Cfg.LocalAuth, "oidc": s.OIDC != nil, "oidc_label": s.Cfg.OIDCButtonLabel, "version": s.Cfg.Version,
	})
	return nil
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u store.User) error {
	tok := auth.RandomToken(32)
	if err := s.Store.CreateSession(r.Context(), s.Store.Pool, auth.HashToken(tok), u.ID, auth.RandomToken(24), s.Cfg.SessionTTL); err != nil {
		return err
	}
	_ = s.Store.TouchLogin(r.Context(), s.Store.Pool, u.ID)
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: tok, Path: "/", HttpOnly: true, Secure: s.Cfg.SecureCookies,
		SameSite: http.SameSiteLaxMode, MaxAge: int((30 * 24 * time.Hour).Seconds()),
	})
	s.Log.InfoContext(r.Context(), "user signed in", "event", "auth.login", "user_id", "u_"+u.ID.String())
	return nil
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	if !s.Cfg.LocalAuth {
		return apperr.Forbidden("password sign-in is disabled")
	}
	if o := r.Header.Get("Origin"); o != "" && !strings.EqualFold(o, s.Cfg.PublicURL) {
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
	// Per-account counters exist only for real accounts; unknown emails are covered by the IP counter.
	ipKey, emailKey := "ip:"+ipBucket(ip), "email:"+email
	limits := map[string]int{ipKey: 30}
	if err == nil {
		limits[emailKey] = 10
	}
	if !s.limiter.take(limits) {
		return apperr.New(http.StatusTooManyRequests, "rate_limited", "too many attempts; try again in a few minutes")
	}
	// Accounts linked to single sign-on belong to the identity provider: no password sign-in.
	ok := auth.VerifyPassword(u.PasswordHash, b.Password)
	if !ok || u.DisabledAt != nil || (u.SSO && s.OIDC != nil) {
		s.Log.WarnContext(r.Context(), "sign-in failed", "event", "auth.login_failed")
		return apperr.Unauthorized("email or password is incorrect")
	}
	s.limiter.forget(emailKey)
	s.limiter.release(ipKey)
	if err := s.startSession(w, r, u); err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(s.cookieName()); err == nil {
		_ = s.Store.DeleteSession(r.Context(), s.Store.Pool, auth.HashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
		Secure: s.Cfg.SecureCookies, SameSite: http.SameSiteLaxMode})
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) peekSetup(w http.ResponseWriter, r *http.Request) error {
	t, err := s.Store.PeekUserToken(r.Context(), s.Store.Pool, auth.HashToken(r.PathValue("token")))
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
	var u store.User
	err := s.Store.Tx(r.Context(), func(tx pgx.Tx) error {
		t, err := s.Store.ConsumeUserToken(r.Context(), tx, auth.HashToken(b.Token))
		if err != nil {
			return err
		}
		if cur, err := s.Store.UserByID(r.Context(), tx, t.UserID); err != nil {
			return err
		} else if cur.SSO {
			return apperr.Forbidden("this account signs in with single sign-on")
		}
		if err := s.Store.SetPassword(r.Context(), tx, t.UserID, auth.HashPassword(b.Password)); err != nil {
			return err
		}
		if strings.TrimSpace(b.Name) != "" {
			if err := s.Store.UpdateUserName(r.Context(), tx, t.UserID, b.Name); err != nil {
				return err
			}
		}
		if err := s.Store.DeleteUserSessions(r.Context(), tx, t.UserID); err != nil {
			return err
		}
		u, err = s.Store.UserByID(r.Context(), tx, t.UserID)
		return err
	})
	if err != nil {
		return err
	}
	if u.DisabledAt != nil {
		return apperr.Forbidden("this account is disabled")
	}
	if err := s.startSession(w, r, u); err != nil {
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
	if err := s.startSession(w, r, u); err != nil {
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
			if u.OIDCSubject != "" {
				return apperr.New(403, "sso_conflict", "this email is linked to another sign-in")
			}
			if err := s.Store.LinkOIDC(ctx, tx, u.ID, id.Issuer, id.Subject, id.Name); err != nil {
				return err
			}
			// From now on the identity provider owns the account: drop any password
			// (it may have been set by whoever held a setup link) and existing sessions.
			if err := s.Store.ClearPassword(ctx, tx, u.ID); err != nil {
				return err
			}
			if err := s.Store.DeleteUserSessions(ctx, tx, u.ID); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		// The admin group is authoritative for superadmin when configured.
		if s.Cfg.OIDCAdminGroup != "" && u.IsSuperadmin != isAdmin {
			if err := s.Store.SetSuperadmin(ctx, tx, u.ID, isAdmin); err != nil {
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
	httpx.JSON(w, 200, map[string]any{"user": u, "workspaces": wss, "csrf_token": si.csrf, "local_auth": s.Cfg.LocalAuth})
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
	si := r.Context().Value(sessionKey).(sessionInfo)
	err := s.Store.Tx(r.Context(), func(tx pgx.Tx) error {
		if err := s.Store.SetPassword(r.Context(), tx, u.ID, auth.HashPassword(b.New)); err != nil {
			return err
		}
		// Sign out other sessions.
		_, err := tx.Exec(r.Context(), `DELETE FROM sessions WHERE user_id = $1 AND id_hash <> $2`, u.ID, si.hash)
		return err
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ---- rate limiting ----

// limiter counts sign-in attempts per key in a sliding window. Memory is
// bounded: expired entries are swept at most once a minute and, if the map is
// still too large, the least recently used keys are evicted. It never refuses
// requests just because the map is full.
type limiter struct {
	mu        sync.Mutex
	window    time.Duration
	hits      map[string][]time.Time
	lastSweep time.Time
}

const limiterMaxKeys = 100000

func newLimiter(window time.Duration) *limiter {
	return &limiter{window: window, hits: map[string][]time.Time{}}
}

func (l *limiter) recent(key string, now time.Time) []time.Time {
	cut := now.Add(-l.window)
	hs := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cut) {
			hs = append(hs, t)
		}
	}
	if len(hs) == 0 {
		delete(l.hits, key)
	} else {
		l.hits[key] = hs
	}
	return hs
}

func (l *limiter) compact(now time.Time) {
	if len(l.hits) <= limiterMaxKeys || now.Sub(l.lastSweep) < time.Minute {
		return
	}
	l.lastSweep = now
	for k := range l.hits {
		l.recent(k, now)
	}
	if len(l.hits) <= limiterMaxKeys {
		return
	}
	type kv struct {
		k    string
		last time.Time
	}
	all := make([]kv, 0, len(l.hits))
	for k, hs := range l.hits {
		all = append(all, kv{k, hs[len(hs)-1]})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].last.Before(all[j].last) })
	for _, e := range all[:len(all)-limiterMaxKeys*9/10] {
		delete(l.hits, e.k)
	}
}

// take atomically records one attempt for every key if all are below their limits.
func (l *limiter) take(limits map[string]int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.compact(now)
	for k, max := range limits {
		if len(l.recent(k, now)) >= max {
			return false
		}
	}
	for k := range limits {
		l.hits[k] = append(l.hits[k], now)
	}
	return true
}

// release removes the most recent attempt of key (a successful sign-in).
func (l *limiter) release(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if hs := l.hits[key]; len(hs) > 0 {
		l.hits[key] = hs[:len(hs)-1]
	}
}

func (l *limiter) forget(key string) {
	l.mu.Lock()
	delete(l.hits, key)
	l.mu.Unlock()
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
