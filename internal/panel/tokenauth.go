package panel

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/store"
)

// Limits of management tokens. Like every other limit here they are kept in
// memory per instance, so with N replicas the effective limit is N times
// these; minting is counted in the database and exact.
const (
	tokenRequestsPerMinute = 300
	tokenWritesPerMinute   = 60
	// badBearerPerIP is how many unknown management tokens one client
	// address (IPv6 by /64) may present per badBearerSpan before every
	// bearer request from it is refused for a while.
	badBearerPerIP = 30
	badBearerSpan  = 10 * time.Minute
	// mintPerHour caps the /v1 keys and management tokens one creator (a
	// token or a person) makes per hour.
	mintPerHour = 20
	// touchEvery is how often last_used_at is written per token at most.
	touchEvery = time.Minute
)

// tokenLimits holds the in-memory counters of management token requests.
type tokenLimits struct {
	requests *budget
	writes   *budget
	bad      *failCounter
	mu       sync.Mutex
	touched  map[uuid.UUID]time.Time
}

func newTokenLimits() *tokenLimits {
	return &tokenLimits{
		requests: newBudget(time.Minute, tokenRequestsPerMinute, limiterMaxKeys),
		writes:   newBudget(time.Minute, tokenWritesPerMinute, limiterMaxKeys),
		bad:      newFailCounter(badBearerSpan, badBearerPerIP, limiterMaxKeys),
		touched:  map[uuid.UUID]time.Time{},
	}
}

// dueTouch reports whether last_used_at of id should be written now.
func (l *tokenLimits) dueTouch(id uuid.UUID, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t, ok := l.touched[id]; ok && now.Sub(t) < touchEvery {
		return false
	}
	if len(l.touched) >= limiterMaxKeys {
		clear(l.touched)
	}
	l.touched[id] = now
	return true
}

// failCounter counts failures per key in a sliding window; a key at its
// limit is blocked until old failures leave the window.
type failCounter struct {
	mu   sync.Mutex
	span time.Duration
	max  int
	win  *window
	now  func() time.Time
}

func newFailCounter(span time.Duration, max, keys int) *failCounter {
	return &failCounter{span: span, max: max, win: newWindow(keys), now: time.Now}
}

func (f *failCounter) blocked(key string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.win.count(key, f.now().Add(-f.span)) >= f.max
}

func (f *failCounter) fail(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.win.add(key, f.now())
}

func errTokenInvalid() error {
	return apperr.New(http.StatusUnauthorized, "token_invalid", "the management token is invalid or revoked")
}

func errRateLimited(w http.ResponseWriter, retry time.Duration, format string, args ...any) error {
	w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())))
	return apperr.New(http.StatusTooManyRequests, "rate_limited", format, args...)
}

// bearerToken returns the credential of an Authorization: Bearer header.
func bearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:]), true
	}
	return "", false
}

// authToken resolves the management token of a request. The token itself is
// never logged nor echoed.
func (s *Server) authToken(w http.ResponseWriter, r *http.Request) (store.MgmtToken, error) {
	tok, ok := bearerToken(r)
	if !ok || tok == "" {
		return store.MgmtToken{}, apperr.New(http.StatusUnauthorized, "token_invalid",
			"send the management token as Authorization: Bearer oc_mgmt_…")
	}
	for _, p := range []string{"oc_live_", "oc_test_", "oc_ct_"} {
		if strings.HasPrefix(tok, p) {
			return store.MgmtToken{}, apperr.New(http.StatusUnauthorized, "wrong_credential",
				"a /v1 key or client token cannot be used on the management API; use a management token (oc_mgmt_…)")
		}
	}
	if !strings.HasPrefix(tok, auth.MgmtTokenPrefix) {
		return store.MgmtToken{}, errTokenInvalid()
	}
	// The hash is looked up before the address limit: a blocked address
	// (often a proxy many clients share) still lets valid tokens through and
	// refuses only further guesses.
	t, err := s.Store.MgmtTokenByHash(r.Context(), s.Store.Pool, auth.HashToken(tok))
	if apperr.Is(err, "not_found") {
		ip := ipBucket(httpx.ClientIP(r, s.Cfg.ClientIP()))
		if s.tokens.bad.blocked(ip) {
			return store.MgmtToken{}, errRateLimited(w, badBearerSpan, "too many invalid management tokens from this address; try again later")
		}
		s.tokens.bad.fail(ip)
		s.Log.WarnContext(r.Context(), "unknown management token", "event", "mgmt_token.rejected", "reason", "unknown")
		return store.MgmtToken{}, errTokenInvalid()
	}
	if err != nil {
		return store.MgmtToken{}, err
	}
	if t.RevokedAt != nil {
		s.Log.WarnContext(r.Context(), "revoked management token used", "event", "mgmt_token.rejected", "reason", "revoked",
			"token_id", tokenLogID(t.ID), "token_prefix", t.Prefix)
		return store.MgmtToken{}, errTokenInvalid()
	}
	if t.Expired(s.now()) {
		s.Log.WarnContext(r.Context(), "expired management token used", "event", "mgmt_token.rejected", "reason", "expired",
			"token_id", tokenLogID(t.ID), "token_prefix", t.Prefix)
		return store.MgmtToken{}, apperr.New(http.StatusUnauthorized, "token_expired", "the management token has expired")
	}
	if s.tokens.dueTouch(t.ID, s.now()) {
		if err := s.Store.TouchMgmtToken(r.Context(), s.Store.Pool, t.ID); err != nil {
			return store.MgmtToken{}, err
		}
	}
	return t, nil
}

func tokenLogID(id uuid.UUID) string { return "mt_" + id.String() }

// tokenReaches reports whether t may act in ws: a workspace token in its own
// workspace, an instance token in the workspaces it owns. A rotated instance
// token, until it expires, also reaches the workspaces of the tokens its
// rotated_to links lead to: at most store.RotationDepth links, and only
// through successors that are still active.
func (s *Server) tokenReaches(r *http.Request, t store.MgmtToken, ws store.Workspace) (bool, error) {
	if t.WorkspaceID != nil {
		return *t.WorkspaceID == ws.ID, nil
	}
	by, err := s.Store.WorkspaceCreator(r.Context(), s.Store.Pool, ws.ID)
	if err != nil || by == nil {
		return false, err
	}
	chain, err := s.tokenChain(r, t)
	if err != nil {
		return false, err
	}
	return slices.Contains(chain, *by), nil
}

// tokenChain is t and the active tokens it was rotated to, as far as
// store.RotationDepth links. A token that was never rotated costs no query.
func (s *Server) tokenChain(r *http.Request, t store.MgmtToken) ([]uuid.UUID, error) {
	if t.RotatedTo == nil {
		return []uuid.UUID{t.ID}, nil
	}
	chain, _, err := s.Store.MgmtTokenChain(r.Context(), s.Store.Pool, t.ID)
	return chain, err
}

// tokenGuard is the management token path of a route.
func (s *Server) tokenGuard(rt Route, h handler) http.Handler {
	return s.serve(func(w http.ResponseWriter, r *http.Request) error {
		// Read the whole body before checking rights, as on the cookie path.
		if r.Body != nil && r.Method != http.MethodGet && r.Method != http.MethodHead {
			limit := int64(maxTokenBody)
			if rt.LargeBody {
				limit = httpx.MaxBody
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
			if err != nil {
				return apperr.New(http.StatusRequestEntityTooLarge, "body_too_large",
					"request body is too large or incomplete (at most %d KiB)", limit>>10)
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		t, err := s.authToken(w, r)
		if err != nil {
			return err
		}
		if rt.CookieOnly() {
			return apperr.New(http.StatusForbidden, "cookie_only",
				"this route is not available to management tokens; use the panel")
		}
		if !s.tokens.requests.take(t.ID.String()) {
			return errRateLimited(w, time.Minute, "too many requests with this token; try again in a minute")
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !s.tokens.writes.take(t.ID.String()) {
			return errRateLimited(w, time.Minute, "too many changes with this token; try again in a minute")
		}
		switch rt.Scope {
		case ScopeAnyToken:
		case ScopeSelf:
			if r.PathValue("id") != t.ID.String() {
				return apperr.New(http.StatusForbidden, "insufficient_scope", "a management token can revoke only itself")
			}
		default:
			if !t.Has(rt.Scope) {
				return apperr.New(http.StatusForbidden, "insufficient_scope", "this route needs the %s scope", rt.Scope).
					With("required", rt.Scope)
			}
		}
		ctx := context.WithValue(r.Context(), tokenKey, t)
		ctx = context.WithValue(ctx, needKey, need{token: true, scope: rt.Scope})
		if slug := r.PathValue("ws"); slug != "" {
			ws, err := s.Store.WorkspaceBySlug(r.Context(), s.Store.Pool, slug)
			if err != nil {
				return apperr.NotFound("workspace")
			}
			ok, err := s.tokenReaches(r, t, ws)
			if err != nil {
				return err
			}
			if !ok {
				return apperr.NotFound("workspace") // do not reveal existence
			}
			// Instance routes on a workspace (archive, restore, settings of the
			// instance) work on archived workspaces, as on the cookie path.
			if rt.MinRole != RoleSuperadmin {
				if ws.ArchivedAt != nil && r.Method != http.MethodGet {
					return apperr.Conflict("workspace_archived", "the workspace is archived")
				}
				ctx = context.WithValue(ctx, wsKey, ws)
				ctx = context.WithValue(ctx, roleKey, "")
			}
		}
		return h(w, r.WithContext(ctx))
	})
}

func currentToken(r *http.Request) (store.MgmtToken, bool) {
	t, ok := r.Context().Value(tokenKey).(store.MgmtToken)
	return t, ok
}

// actorOf is who makes the request: its management token or its user.
func actorOf(r *http.Request) store.Actor {
	if t, ok := currentToken(r); ok {
		return store.TokenActor(t.ID)
	}
	if u, ok := r.Context().Value(userKey).(store.User); ok {
		id := u.ID
		return store.UserActor(&id)
	}
	return store.Actor{Via: store.ViaSystem}
}

// actorRef is actorOf for the store calls that record who wrote a row.
func actorRef(r *http.Request) *store.Actor {
	a := actorOf(r)
	return &a
}

// actorKey is the id requests of the caller are keyed by: its token or its user.
func actorKey(r *http.Request) uuid.UUID {
	a := actorOf(r)
	if a.TokenID != nil {
		return *a.TokenID
	}
	if a.UserID != nil {
		return *a.UserID
	}
	return uuid.Nil
}

// recheckToken re-reads the request's token under a share lock: a revocation
// or expiry committed since the request arrived refuses it, and a revocation
// that comes later waits for this transaction. For a rotated token it also
// locks the successors that its access to the workspace goes through.
func (s *Server) recheckToken(r *http.Request, tx pgx.Tx, scope string) error {
	t, _ := currentToken(r)
	cur, err := s.Store.LockMgmtToken(r.Context(), tx, t.ID)
	if apperr.Is(err, "not_found") {
		return errTokenInvalid()
	}
	if err != nil {
		return err
	}
	if cur.RevokedAt != nil {
		return errTokenInvalid()
	}
	if cur.Expired(s.now()) {
		return apperr.New(http.StatusUnauthorized, "token_expired", "the management token has expired")
	}
	if scope != "" && scope != ScopeSelf && scope != ScopeAnyToken && !cur.Has(scope) {
		return apperr.New(http.StatusForbidden, "insufficient_scope", "this needs the %s scope", scope).With("required", scope)
	}
	// A rotated instance token acting in a workspace it reaches through its
	// rotation chain: check that again here, with the successors locked, so
	// revoking one of them cannot let a write through after it commits.
	if slug := r.PathValue("ws"); slug != "" && cur.WorkspaceID == nil && cur.RotatedTo != nil {
		ws, err := s.Store.WorkspaceBySlug(r.Context(), tx, slug)
		if err != nil {
			return apperr.NotFound("workspace")
		}
		ok, err := s.Store.LockBorrowedReach(r.Context(), tx, t.ID, ws.ID)
		if err != nil {
			return err
		}
		if !ok {
			return apperr.NotFound("workspace")
		}
	}
	return nil
}

// mintQuota refuses a key or token creation past mintPerHour for the caller.
// It runs inside the creating transaction and holds a lock until commit, so
// parallel requests on any replica are counted exactly.
func (s *Server) mintQuota(w http.ResponseWriter, r *http.Request, tx pgx.Tx) error {
	n, err := s.Store.LockMinting(r.Context(), tx, actorOf(r), s.now().Add(-time.Hour))
	if err != nil {
		return err
	}
	if n >= mintPerHour {
		return errRateLimited(w, time.Hour, "at most %d keys and tokens can be created per hour", mintPerHour)
	}
	return nil
}

func errCookieOnly(what string) error {
	return apperr.New(http.StatusForbidden, "cookie_only", "%s is not available to management tokens; use the panel", what)
}

// redactVersion removes people's email addresses from a version shown to a
// management token. Work done by a token keeps its "token: name".
func redactVersion(r *http.Request, v *store.Version) {
	if _, isToken := currentToken(r); !isToken {
		return
	}
	for _, by := range []*string{&v.PublishedBy, &v.UpdatedBy} {
		if !strings.HasPrefix(*by, "token: ") {
			*by = ""
		}
	}
}

// redactAudit removes personal data from an audit entry shown to a
// management token: people's email addresses, and the targets and personal
// details of entries about members, users and customers.
func redactAudit(a *store.AuditEntry) {
	a.UserEmail, a.Actor.Email = "", ""
	for _, p := range []string{"member.", "user.", "customer."} {
		if strings.HasPrefix(a.Action, p) {
			a.Target = ""
		}
	}
	for _, k := range []string{"email", "user_id", "ip", "user_agent", "customer"} {
		delete(a.Details, k)
	}
}

// redactToken removes people's ids and addresses from a token shown to a
// management token, as redactAudit does for audit entries.
func redactToken(t *store.MgmtToken) {
	t.CreatedByUser, t.CreatedByEmail, t.RevokedByUser = nil, "", nil
}
