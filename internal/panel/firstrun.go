package panel

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/store"
)

// First-run setup: while the users table is empty, the panel shows "Create the first administrator" instead of the
// sign-in. It accepts the first administrator only within FirstRunWindow of this process's start, and only when the
// table was already empty when the process started (StartFirstRun): a running instance whose users all went away never
// offers it again. After the window the screen tells the operator to restart the container, which opens it again.
// Nothing is printed or has to be copied; until the first administrator exists, anyone who reaches the panel can
// create it, so the start-up log says so at WARN and the creation is logged at WARN as well as audited. Each replica
// counts from its own start.

// FirstRunWindow is how long after the process starts the first administrator can be created.
const FirstRunWindow = 15 * time.Minute

// FirstAdminMinPassword is the shortest password the first administrator may choose.
const FirstAdminMinPassword = auth.MinPasswordLength

// processStart is when this process started (package initialization); the first-run window counts from it.
var processStart = time.Now()

// The first-run states GET /api/auth/first-run reports.
const (
	firstRunOpen     = "open"      // no user yet, the window is open: the setup screen
	firstRunTimedOut = "timed_out" // no user yet, the window is over (or never opened): restart the container
	firstRunDone     = "done"      // a user exists: the sign-in page
	firstRunSSO      = "sso"       // no user, password sign-in is off: the first administrator comes from single sign-on
)

// maxUserAgent caps the user agent kept in the audit row and the log.
const maxUserAgent = 512

func errFirstRunHost() *apperr.Error {
	return apperr.New(http.StatusForbidden, "first_run_host_not_allowed",
		"For the first setup, open the panel by its IP address or over https.")
}

func errSetupTimedOut() *apperr.Error {
	return apperr.New(http.StatusGone, "setup_timed_out", "Setup timed out. Restart the container to open it again.")
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// started is when the first-run window opened: Started, or the process start.
func (s *Server) started() time.Time {
	if s.Started.IsZero() {
		return processStart
	}
	return s.Started
}

// firstRunCloses is when this process stops accepting the first administrator.
func (s *Server) firstRunCloses() time.Time { return s.started().Add(FirstRunWindow) }

// StartFirstRun arms the first-run setup when the users table is empty now, at start; call it once before the panel
// serves. Without it, or with a user present, the setup screen never opens in this process. When it arms, it logs the
// deadline at WARN.
func (s *Server) StartFirstRun(ctx context.Context) error {
	exists, err := s.Store.HasUsers(ctx, s.Store.Pool)
	if err != nil {
		return err
	}
	if exists {
		s.hasUsers.Store(true)
	}
	if !s.Cfg.LocalAuth && s.Cfg.OIDCAdminGroup == "" {
		// Single sign-on only, and nothing maps an identity to an administrator: unless one exists already (made
		// before password sign-in was turned off), nobody can ever become one. Not a start-up error: an existing
		// installation with an administrator is valid this way.
		admin, err := s.Store.HasActiveSuperadmin(ctx, s.Store.Pool)
		if err != nil {
			return err
		}
		if !admin {
			s.Log.ErrorContext(ctx, "no instance administrator can ever exist: password sign-in is off (OC_AUTH_LOCAL=false) "+
				"and OC_OIDC_ADMIN_GROUP is not set; either set OC_OIDC_ADMIN_GROUP and sign in as a member of that group, or "+
				"turn password sign-in on (OC_AUTH_LOCAL=true), restart, and create the administrator on the first-run screen",
				slog.String("event", "auth.no_admin_possible"))
		}
	}
	if exists || !s.Cfg.LocalAuth {
		return nil
	}
	// Compared as it is, so that the monotonic reading is kept; UTC only for the log.
	closes := s.firstRunCloses()
	if !s.now().Before(closes) {
		return nil
	}
	s.firstRunArmed.Store(true)
	closesUTC := closes.UTC()
	s.Log.WarnContext(ctx, "first-run setup open until "+closesUTC.Format(time.RFC3339)+
		"; anyone who can reach the panel can create the first administrator",
		slog.String("event", "auth.first_run_open"), slog.Time("closes_at", closesUTC))
	return nil
}

// firstRunState is where the panel stands. Once a user exists the answer is kept for the life of the process.
func (s *Server) firstRunState(ctx context.Context) (string, error) {
	if s.hasUsers.Load() {
		return firstRunDone, nil
	}
	exists, err := s.Store.HasUsers(ctx, s.Store.Pool)
	if err != nil {
		return "", err
	}
	switch {
	case exists:
		s.hasUsers.Store(true)
		return firstRunDone, nil
	case !s.Cfg.LocalAuth:
		return firstRunSSO, nil
	case !s.firstRunArmed.Load() || !s.now().Before(s.firstRunCloses()):
		return firstRunTimedOut, nil
	}
	return firstRunOpen, nil
}

// firstRunHostAllowed guards the first-run setup against DNS rebinding: a page the operator visits during the window
// could re-point its own name to the server's address and post to the setup with an Origin that matches its Host. The
// setup is therefore served only over https (directly or through a trusted proxy, decided as for the session cookie:
// a rebinding page cannot show a valid certificate for the panel's name) or to a Host that is an IP literal or
// "localhost", which no other site's page can be served under.
func (s *Server) firstRunHostAllowed(r *http.Request) bool {
	if s.secure(r) {
		return true
	}
	host := strings.TrimPrefix(s.requestOrigin(r), "http://")
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if host == "localhost" {
		return true
	}
	_, err := netip.ParseAddr(host)
	return err == nil
}

// firstRunStatus tells the panel which screen to show: the setup form (with when it closes), the timed-out note, or
// the sign-in.
func (s *Server) firstRunStatus(w http.ResponseWriter, r *http.Request) error {
	state, err := s.firstRunState(r.Context())
	if err != nil {
		return err
	}
	// The guard applies only while the screen is (or was) offered. Once a user exists the answer is the sign-in on any
	// host, and an instance with single sign-on only must still show its sign-in by name.
	if (state == firstRunOpen || state == firstRunTimedOut) && !s.firstRunHostAllowed(r) {
		return errFirstRunHost()
	}
	resp := map[string]any{"state": state, "min_password": FirstAdminMinPassword}
	if state == firstRunOpen {
		resp["closes_at"] = s.firstRunCloses().UTC()
	}
	httpx.JSON(w, http.StatusOK, resp)
	return nil
}

// createFirstAdmin creates the first administrator and signs it in. It is a public route, so it gets the checks the
// sign-in gets, in this order:
//   - a same-origin Origin and a JSON body (a cross-site form cannot send one without a preflight this panel never
//     answers);
//   - once any user exists, 409 already_set_up at once, before anything is counted or logged, so that requests after
//     the setup cost nothing and fill no log;
//   - the per-client rate limit, shared with the sign-in (429 rate_limited, not logged, as for the sign-in);
//   - against DNS rebinding, https or an IP-literal / localhost Host (403 first_run_host_not_allowed, logged at DEBUG
//     only: anyone can send such requests);
//   - the window (410 setup_timed_out, logged at DEBUG: the state lasts until a restart) and the password sign-in
//     switch;
//   - the fields.
func (s *Server) createFirstAdmin(w http.ResponseWriter, r *http.Request) error {
	if !s.sameOrigin(r) {
		return apperr.Forbidden("cross-origin request rejected")
	}
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		return apperr.New(http.StatusUnsupportedMediaType, "unsupported_media_type", "use application/json")
	}
	ctx := r.Context()
	state, err := s.firstRunState(ctx)
	if err != nil {
		return err
	}
	if state == firstRunDone {
		return store.ErrAlreadySetUp()
	}
	ip := httpx.ClientIP(r, s.Cfg.ClientIP())
	ipKey, key := ipBucket(ip), "first_run:"+ipBucket(ip)
	if !s.limiter.take(ipKey, key, false) {
		// Not logged, as for the sign-in: in the timed-out and single sign-on states, which last, it would be unbounded.
		return apperr.New(http.StatusTooManyRequests, "rate_limited", "too many attempts; try again in a few minutes")
	}
	if !s.firstRunHostAllowed(r) {
		s.firstRunRefused(r, slog.LevelDebug, "host_not_allowed")
		return errFirstRunHost()
	}
	switch state {
	case firstRunSSO:
		return apperr.Forbidden("password sign-in is disabled")
	case firstRunTimedOut:
		s.firstRunRefused(r, slog.LevelDebug, "timed_out")
		return errSetupTimedOut()
	}
	var b struct {
		Email           string `json:"email"`
		Name            string `json:"name"`
		Password        string `json:"password"`
		PasswordConfirm string `json:"password_confirm"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	email, name := store.NormalizeEmail(b.Email), strings.TrimSpace(b.Name)
	if !strings.Contains(email, "@") || len(email) < 3 || len(email) > 254 {
		return apperr.Invalid("email is not valid")
	}
	if utf8.RuneCountInString(name) > 200 {
		return apperr.Invalid("name is longer than 200 characters")
	}
	if utf8.RuneCountInString(b.Password) < FirstAdminMinPassword {
		return apperr.Invalid("password must be at least %d characters", FirstAdminMinPassword)
	}
	if err := auth.CheckPasswordPolicy(b.Password); err != nil {
		return apperr.Invalid("%s", err.Error())
	}
	if b.PasswordConfirm != b.Password {
		return apperr.New(http.StatusBadRequest, "password_mismatch", "the two passwords differ")
	}
	hash := auth.HashPassword(b.Password) // outside the transaction: hashing may queue
	ua := r.UserAgent()
	if len(ua) > maxUserAgent {
		ua = strings.ToValidUTF8(ua[:maxUserAgent], "")
	}
	var u store.User
	err = s.Store.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if u, err = s.Store.CreateFirstAdmin(ctx, tx, email, name, hash); err != nil {
			return err
		}
		// The email, IP and user agent are kept here, in the audit log, and not in the log stream.
		if err := s.Store.Audit(ctx, tx, nil, store.UserActor(&u.ID), "user.created", u.Email, map[string]any{"superadmin": true,
			"via": "first_run", "ip": ip, "user_agent": ua}); err != nil {
			return err
		}
		return s.startSession(w, r, tx, u)
	})
	if apperr.Is(err, "already_set_up") {
		s.hasUsers.Store(true)
		s.firstRunRefused(r, slog.LevelWarn, "already_set_up")
		return err
	}
	if err != nil {
		return err
	}
	s.hasUsers.Store(true)
	s.limiter.succeeded(ipKey, key, false)
	// WARN, not INFO: whoever reached the panel first now owns the instance, so an operator must be able to see it in
	// the log without reading the audit table (which has the email, IP and user agent).
	s.Log.WarnContext(ctx, "first administrator created on the first-run screen", slog.String("event", "auth.first_run"),
		slog.String("user_id", "u_"+u.ID.String()))
	httpx.JSON(w, http.StatusCreated, map[string]any{"ok": true})
	return nil
}

// firstRunRefused logs a refused setup attempt at level.
func (s *Server) firstRunRefused(r *http.Request, level slog.Level, reason string) {
	s.Log.Log(r.Context(), level, "first-run setup refused", slog.String("event", "auth.first_run_refused"),
		slog.String("reason", reason))
}
