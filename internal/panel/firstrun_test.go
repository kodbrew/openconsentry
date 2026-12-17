package panel

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/config"
	"github.com/kodbrew/openconsentry/internal/obs"
	"github.com/kodbrew/openconsentry/internal/store"
	"github.com/kodbrew/openconsentry/internal/testdb"
)

const goodPassword = "a long enough password"

// syncBuffer is a log sink that handlers may write to while a test reads it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// firstRunEnv is a panel on a fresh database with a clock the test moves.
type firstRunEnv struct {
	t     *testing.T
	s     *Server
	mux   *http.ServeMux
	log   *syncBuffer
	start time.Time
	clock atomic.Int64 // offset from start, in nanoseconds
}

type firstRunOpts struct {
	usersAtStart int
	cfg          func(*config.Config)
}

func newFirstRunEnv(t *testing.T, o firstRunOpts) *firstRunEnv {
	t.Helper()
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := context.Background()
	for i := range o.usersAtStart {
		if _, err := st.CreateUser(ctx, pool, fmt.Sprintf("existing%d@example.org", i), "", auth.HashPassword(goodPassword), true); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Config{LocalAuth: true, SessionTTL: time.Hour}
	if o.cfg != nil {
		o.cfg(&cfg)
	}
	e := &firstRunEnv{t: t, log: &syncBuffer{}, start: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC), mux: http.NewServeMux()}
	e.s = &Server{Store: st, Log: obs.NewLogger(e.log, "info"), Cfg: cfg, Started: e.start, Now: e.now}
	e.s.Routes(e.mux)
	e.s.limiter.now = e.now
	if err := e.s.StartFirstRun(ctx); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *firstRunEnv) now() time.Time     { return e.start.Add(time.Duration(e.clock.Load())) }
func (e *firstRunEnv) at(d time.Duration) { e.clock.Store(int64(d)) }

// req describes one request to the first-run routes. The defaults are a browser at http://127.0.0.1:8080.
type req struct {
	host, origin, contentType, remote, userAgent string
	tls, emptyHost                               bool
	headers                                      map[string]string
}

func (e *firstRunEnv) do(method string, rq req, body any) (int, map[string]any, *http.Response) {
	e.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	} else {
		rd = bytes.NewReader(nil)
	}
	r := httptest.NewRequest(method, "/api/auth/first-run", rd)
	r.Host = "127.0.0.1:8080"
	if rq.host != "" || rq.emptyHost {
		r.Host = rq.host
	}
	scheme := "http://"
	if rq.tls {
		r.TLS = &tls.ConnectionState{}
		scheme = "https://"
	}
	if method == http.MethodPost {
		r.Header.Set("Origin", scheme+r.Host)
		r.Header.Set("Content-Type", "application/json")
	}
	if rq.origin != "" {
		r.Header.Set("Origin", rq.origin)
	}
	if rq.contentType != "" {
		r.Header.Set("Content-Type", rq.contentType)
	}
	r.RemoteAddr = "192.0.2.10:40000"
	if rq.remote != "" {
		r.RemoteAddr = rq.remote
	}
	r.Header.Set("User-Agent", "first-run-test/1.0")
	if rq.userAgent != "" {
		r.Header.Set("User-Agent", rq.userAgent)
	}
	for k, v := range rq.headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out, w.Result()
}

func (e *firstRunEnv) status(rq req) (int, map[string]any) {
	code, out, _ := e.do(http.MethodGet, rq, nil)
	return code, out
}

func (e *firstRunEnv) create(rq req, email, password string) (int, map[string]any, *http.Response) {
	return e.do(http.MethodPost, rq, map[string]any{"email": email, "name": "Owner", "password": password, "password_confirm": password})
}

func errCode(out map[string]any) string {
	if e, ok := out["error"].(map[string]any); ok {
		c, _ := e["code"].(string)
		return c
	}
	return ""
}

func (e *firstRunEnv) userCount() int {
	e.t.Helper()
	var n int
	if err := e.s.Store.Pool.QueryRow(context.Background(), `SELECT count(*) FROM users`).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestFirstRunCreatesTheFirstAdministratorInsideTheWindow(t *testing.T) {
	e := newFirstRunEnv(t, firstRunOpts{})
	if !strings.Contains(e.log.String(), `first-run setup open until 2026-12-17T09:15:00Z; anyone who can reach the panel can create the first administrator`) ||
		!strings.Contains(e.log.String(), `"level":"warn"`) {
		t.Fatalf("no WARN line with the deadline at start: %s", e.log.String())
	}

	code, out := e.status(req{})
	if code != 200 || out["state"] != "open" || out["closes_at"] != "2026-12-17T09:15:00Z" {
		t.Fatalf("status: %d %v", code, out)
	}

	e.at(FirstRunWindow - time.Second)
	code, out, resp := e.create(req{}, "Owner@Example.org", goodPassword)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	var cookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "oc_session" && c.Value != "" {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("the first administrator is not signed in")
	}
	u, err := e.s.Store.UserByEmail(context.Background(), e.s.Store.Pool, "owner@example.org")
	if err != nil || !u.IsSuperadmin || u.Name != "Owner" || !auth.VerifyPassword(u.PasswordHash, goodPassword) {
		t.Fatalf("user: %+v %v", u, err)
	}

	// The session works for /api/me.
	r := httptest.NewRequest("GET", "/api/me", nil)
	r.Host = "127.0.0.1:8080"
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"is_superadmin":true`) {
		t.Fatalf("me: %d %s", w.Code, w.Body.String())
	}

	// From now on: the sign-in, and the setup refuses.
	if code, out := e.status(req{}); code != 200 || out["state"] != "done" || out["closes_at"] != nil {
		t.Fatalf("status after setup: %d %v", code, out)
	}
	if code, out, _ := e.create(req{}, "second@example.org", goodPassword); code != http.StatusConflict || errCode(out) != "already_set_up" {
		t.Fatalf("second setup: %d %v", code, out)
	}
	if n := e.userCount(); n != 1 {
		t.Fatalf("%d users", n)
	}
}

func TestFirstRunTimesOut(t *testing.T) {
	e := newFirstRunEnv(t, firstRunOpts{})
	e.at(FirstRunWindow)
	code, out := e.status(req{})
	if code != 200 || out["state"] != "timed_out" || out["closes_at"] != nil {
		t.Fatalf("status: %d %v", code, out)
	}
	code, out, _ = e.create(req{}, "owner@example.org", goodPassword)
	if code != http.StatusGone || errCode(out) != "setup_timed_out" {
		t.Fatalf("create: %d %v", code, out)
	}
	if msg := out["error"].(map[string]any)["message"]; msg != "Setup timed out. Restart the container to open it again." {
		t.Fatalf("message: %v", msg)
	}
	if n := e.userCount(); n != 0 {
		t.Fatalf("%d users", n)
	}
}

// A process that started after the window (or without the start check) never opens it.
func TestFirstRunNeedsTheStartCheck(t *testing.T) {
	pool := testdb.New(t)
	s := &Server{Store: store.New(pool), Log: obs.NewLogger(&syncBuffer{}, "info"), Cfg: config.Config{LocalAuth: true, SessionTTL: time.Hour}}
	mux := http.NewServeMux()
	s.Routes(mux)
	e := &firstRunEnv{t: t, s: s, mux: mux, log: &syncBuffer{}}
	if code, out := e.status(req{}); code != 200 || out["state"] != "timed_out" {
		t.Fatalf("status without StartFirstRun: %d %v", code, out)
	}
	if code, out, _ := e.create(req{}, "owner@example.org", goodPassword); code != http.StatusGone || errCode(out) != "setup_timed_out" {
		t.Fatalf("create without StartFirstRun: %d %v", code, out)
	}
}

func TestFirstRunRefusedWhenUsersExist(t *testing.T) {
	// A user at start: the window never opens and nothing is logged about it.
	e := newFirstRunEnv(t, firstRunOpts{usersAtStart: 1})
	if strings.Contains(e.log.String(), "first-run setup open") {
		t.Fatalf("window opened with a user present: %s", e.log.String())
	}
	if code, out := e.status(req{}); code != 200 || out["state"] != "done" {
		t.Fatalf("status: %d %v", code, out)
	}
	if code, out, _ := e.create(req{}, "owner@example.org", goodPassword); code != http.StatusConflict || errCode(out) != "already_set_up" {
		t.Fatalf("create: %d %v", code, out)
	}

	// A user created by another path while the window is open closes it too.
	e = newFirstRunEnv(t, firstRunOpts{})
	if _, err := e.s.Store.CreateUser(context.Background(), e.s.Store.Pool, "sso@example.org", "", "", false); err != nil {
		t.Fatal(err)
	}
	if code, out := e.status(req{host: "evil.example"}); code != 200 || out["state"] != "done" {
		t.Fatalf("status after a user appeared (any host): %d %v", code, out)
	}
	if code, out, _ := e.create(req{}, "owner@example.org", goodPassword); code != http.StatusConflict || errCode(out) != "already_set_up" {
		t.Fatalf("create after a user appeared: %d %v", code, out)
	}
}

// A running instance never opens the setup again, even when every user is deleted.
func TestFirstRunDoesNotReopen(t *testing.T) {
	deleteUsers := func(e *firstRunEnv) {
		ctx := context.Background()
		// The audit log is append-only; its rows keep pointing at the deleted users here.
		for _, q := range []string{`ALTER TABLE audit_log DISABLE TRIGGER audit_log_append_only`, `DELETE FROM users`} {
			if _, err := e.s.Store.Pool.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Users at start, all deleted later.
	e := newFirstRunEnv(t, firstRunOpts{usersAtStart: 2})
	deleteUsers(e)
	if code, out := e.status(req{}); code != 200 || out["state"] != "done" {
		t.Fatalf("status: %d %v", code, out)
	}
	if code, out, _ := e.create(req{}, "owner@example.org", goodPassword); code != http.StatusConflict {
		t.Fatalf("create: %d %v", code, out)
	}

	// Set up inside the window, then every user deleted while the window would still be open.
	e = newFirstRunEnv(t, firstRunOpts{})
	if code, out, _ := e.create(req{}, "owner@example.org", goodPassword); code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	deleteUsers(e)
	e.at(time.Minute)
	if code, out := e.status(req{}); code != 200 || out["state"] != "done" {
		t.Fatalf("status after the users were deleted: %d %v", code, out)
	}
	if code, out, _ := e.create(req{remote: "192.0.2.99:1"}, "again@example.org", goodPassword); code != http.StatusConflict || errCode(out) != "already_set_up" {
		t.Fatalf("create after the users were deleted: %d %v", code, out)
	}
	if n := e.userCount(); n != 0 {
		t.Fatalf("%d users", n)
	}
}

func TestFirstRunConcurrentSetupsMakeOneAdministrator(t *testing.T) {
	e := newFirstRunEnv(t, firstRunOpts{})
	const n = 8
	codes := make([]int, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			codes[i], _, _ = e.create(req{remote: fmt.Sprintf("192.0.2.%d:1", 20+i)}, fmt.Sprintf("owner%d@example.org", i), goodPassword)
		}()
	}
	close(start)
	wg.Wait()
	created, refused := 0, 0
	for _, c := range codes {
		switch c {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
			refused++
		}
	}
	if created != 1 || refused != n-1 {
		t.Fatalf("codes %v", codes)
	}
	if c := e.userCount(); c != 1 {
		t.Fatalf("%d users", c)
	}
}

// The store's own guard: parallel transactions past the panel's checks still create one administrator.
func TestCreateFirstAdminUnderTheLock(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := context.Background()
	hash := auth.HashPassword(goodPassword)
	const n = 12
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = st.Tx(ctx, func(tx pgx.Tx) error {
				_, err := st.CreateFirstAdmin(ctx, tx, fmt.Sprintf("owner%d@example.org", i), "", hash)
				if err == nil {
					time.Sleep(20 * time.Millisecond) // hold the lock while the others queue
				}
				return err
			})
		}()
	}
	close(start)
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if err.Error() != store.ErrAlreadySetUp().Error() {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	var supers int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE is_superadmin`).Scan(&supers); err != nil {
		t.Fatal(err)
	}
	if ok != 1 || supers != 1 {
		t.Fatalf("%d succeeded, %d administrators", ok, supers)
	}
}

// A user created by another path (single sign-on, say) in a transaction that has not committed yet holds the shared
// lock, so the first administrator waits for it and then sees the user: one user, and the setup answers 409.
func TestCreateFirstAdminWaitsForAnotherUserCreation(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := context.Background()
	// Hashed first: under the race detector hashing takes longer than the wait below.
	hash := auth.HashPassword(goodPassword)
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a no-op once committed
	if _, err := st.CreateUser(ctx, tx, "sso@example.org", "SSO user", "", false); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- st.Tx(ctx, func(tx pgx.Tx) error {
			_, err := st.CreateFirstAdmin(ctx, tx, "owner@example.org", "", hash)
			return err
		})
	}()
	time.Sleep(300 * time.Millisecond)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil || err.Error() != store.ErrAlreadySetUp().Error() {
		t.Fatalf("first administrator: %v, want already_set_up", err)
	}
	var users int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&users); err != nil {
		t.Fatal(err)
	}
	if users != 1 {
		t.Fatalf("%d users, want 1", users)
	}
}

func TestFirstRunRateLimit(t *testing.T) {
	e := newFirstRunEnv(t, firstRunOpts{})
	for i := range limitPerAccount {
		if code, out, _ := e.create(req{}, "owner@example.org", "too short"); code != http.StatusBadRequest {
			t.Fatalf("attempt %d: %d %v", i, code, out)
		}
	}
	code, out, _ := e.create(req{}, "owner@example.org", goodPassword)
	if code != http.StatusTooManyRequests || errCode(out) != "rate_limited" {
		t.Fatalf("over the limit: %d %v", code, out)
	}
	// Another address is not affected, and the limit ends with its window.
	if code, out, _ := e.create(req{remote: "198.51.100.7:1"}, "owner@example.org", "too short"); code != http.StatusBadRequest {
		t.Fatalf("other address: %d %v", code, out)
	}
	e.at(11 * time.Minute)
	if code, out, _ := e.create(req{}, "owner@example.org", "too short"); code != http.StatusBadRequest {
		t.Fatalf("after the limit's window: %d %v", code, out)
	}
	if n := e.userCount(); n != 0 {
		t.Fatalf("%d users", n)
	}
}

func TestFirstRunAuditAndLog(t *testing.T) {
	e := newFirstRunEnv(t, firstRunOpts{cfg: func(c *config.Config) {
		c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("192.0.2.10/32")}
		c.ClientIPHeader = "x-forwarded-for"
	}})
	rq := req{userAgent: "Mozilla/5.0 (setup test)", headers: map[string]string{"X-Forwarded-For": "203.0.113.5"}}
	if code, out, _ := e.create(rq, "owner@example.org", goodPassword); code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	var (
		action, target string
		userID         *string
		details        map[string]any
	)
	err := e.s.Store.Pool.QueryRow(context.Background(), `SELECT action, target, user_id::text, details FROM audit_log
		WHERE workspace_id IS NULL ORDER BY id DESC LIMIT 1`).Scan(&action, &target, &userID, &details)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := e.s.Store.UserByEmail(context.Background(), e.s.Store.Pool, "owner@example.org")
	if action != "user.created" || target != "owner@example.org" || userID == nil || *userID != u.ID.String() ||
		details["ip"] != "203.0.113.5" || details["user_agent"] != "Mozilla/5.0 (setup test)" ||
		details["via"] != "first_run" || details["superadmin"] != true {
		t.Fatalf("audit: %s %s %v %v", action, target, userID, details)
	}

	var line map[string]any
	for _, l := range strings.Split(e.log.String(), "\n") {
		if strings.Contains(l, `"event":"auth.first_run"`) {
			_ = json.Unmarshal([]byte(l), &line)
		}
	}
	if line["level"] != "warn" || line["user_id"] != "u_"+u.ID.String() {
		t.Fatalf("creation log line: %v\n%s", line, e.log.String())
	}
	// The log stream gets the pseudonymous id only; the audit row keeps the rest.
	for _, secret := range []string{goodPassword, "owner@example.org", "203.0.113.5", "setup test"} {
		if strings.Contains(e.log.String(), secret) {
			t.Fatalf("%q reached the log:\n%s", secret, e.log.String())
		}
	}
}

func TestFirstRunPasswordRules(t *testing.T) {
	e := newFirstRunEnv(t, firstRunOpts{})
	post := func(body map[string]any) (int, string, string) {
		code, out, _ := e.do(http.MethodPost, req{}, body)
		msg := ""
		if er, ok := out["error"].(map[string]any); ok {
			msg, _ = er["message"].(string)
		}
		return code, errCode(out), msg
	}
	eleven := strings.Repeat("x", 11)
	long := strings.Repeat("x", 257)
	cases := []struct {
		name string
		body map[string]any
		code string
		msg  string
	}{
		{"11 characters", map[string]any{"email": "a@example.org", "password": eleven, "password_confirm": eleven}, "invalid_request", "at least 12"},
		{"too long", map[string]any{"email": "a@example.org", "password": long, "password_confirm": long}, "invalid_request", "too long"},
		{"mismatch", map[string]any{"email": "a@example.org", "password": goodPassword, "password_confirm": goodPassword + "!"}, "password_mismatch", ""},
		{"no confirmation", map[string]any{"email": "a@example.org", "password": goodPassword}, "password_mismatch", ""},
		{"bad email", map[string]any{"email": "not-an-email", "password": goodPassword, "password_confirm": goodPassword}, "invalid_request", "email"},
		{"long name", map[string]any{"email": "a@example.org", "name": strings.Repeat("n", 201), "password": goodPassword, "password_confirm": goodPassword}, "invalid_request", "name"},
		{"unknown field", map[string]any{"email": "a@example.org", "password": goodPassword, "password_confirm": goodPassword, "superadmin": false}, "invalid_request", ""},
	}
	for _, c := range cases {
		code, ec, msg := post(c.body)
		if code != http.StatusBadRequest || ec != c.code || !strings.Contains(msg, c.msg) {
			t.Errorf("%s: %d %s %q", c.name, code, ec, msg)
		}
	}
	// Twelve characters are enough.
	twelve := strings.Repeat("y", 12)
	if code, ec, _ := post(map[string]any{"email": "a@example.org", "password": twelve, "password_confirm": twelve}); code != http.StatusCreated {
		t.Fatalf("12 characters: %d %s", code, ec)
	}
}

func TestFirstRunOriginAndCSRF(t *testing.T) {
	e := newFirstRunEnv(t, firstRunOpts{})
	cases := []struct {
		name string
		rq   req
		code int
	}{
		{"another origin", req{origin: "http://evil.example"}, http.StatusForbidden},
		{"another port", req{origin: "http://127.0.0.1:9999"}, http.StatusForbidden},
		{"opaque origin", req{origin: "null"}, http.StatusForbidden},
		{"form post", req{contentType: "application/x-www-form-urlencoded"}, http.StatusUnsupportedMediaType},
		{"text/plain", req{contentType: "text/plain"}, http.StatusUnsupportedMediaType},
	}
	for _, c := range cases {
		if code, out, _ := e.create(c.rq, "owner@example.org", goodPassword); code != c.code {
			t.Errorf("%s: %d %v", c.name, code, out)
		}
	}
	// Without a Content-Type header at all (a no-cors fetch of a bare Blob).
	r := httptest.NewRequest("POST", "/api/auth/first-run", strings.NewReader(
		`{"email":"owner@example.org","password":"`+goodPassword+`","password_confirm":"`+goodPassword+`"}`))
	r.Host = "127.0.0.1:8080"
	r.Header.Set("Origin", "http://127.0.0.1:8080")
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, r)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("no content type: %d %s", w.Code, w.Body.String())
	}
	if n := e.userCount(); n != 0 {
		t.Fatalf("%d users", n)
	}
	// A plain same-origin request works.
	if code, out, _ := e.create(req{}, "owner@example.org", goodPassword); code != http.StatusCreated {
		t.Fatalf("same origin: %d %v", code, out)
	}
}

func TestFirstRunHostRule(t *testing.T) {
	proxy := netip.MustParsePrefix("192.0.2.1/32")
	e := newFirstRunEnv(t, firstRunOpts{cfg: func(c *config.Config) { c.TrustedProxies = []netip.Prefix{proxy} }})
	fwdHTTPS := map[string]string{"X-Forwarded-Proto": "https"}
	cases := []struct {
		name    string
		rq      req
		allowed bool
	}{
		{"domain over http", req{host: "evil.example"}, false},
		{"domain with a port over http", req{host: "evil.example:8080"}, false},
		{"localhost-like domain", req{host: "localhost.evil.example"}, false},
		{"localhost.evil.com", req{host: "localhost.evil.com"}, false},
		{"empty Host", req{emptyHost: true}, false},
		{"IPv4 loopback", req{host: "127.0.0.1:8080"}, true},
		{"IPv6 loopback", req{host: "[::1]:8080"}, true},
		{"IPv6 without a port", req{host: "[::1]"}, true},
		{"localhost", req{host: "localhost:8080"}, true},
		{"LAN address", req{host: "10.0.0.5"}, true},
		{"domain over TLS", req{host: "consent.example.com", tls: true}, true},
		{"domain over https through a trusted proxy", req{host: "consent.example.com", remote: "192.0.2.1:5000", headers: fwdHTTPS}, true},
		{"forwarded https from an untrusted peer", req{host: "consent.example.com", remote: "198.51.100.9:5000", headers: fwdHTTPS}, false},
		{"forwarded host and proto from an untrusted peer are ignored", req{host: "10.0.0.5", remote: "198.51.100.9:5000",
			headers: map[string]string{"X-Forwarded-Host": "evil.example", "X-Forwarded-Proto": "http"}}, true},
		{"IP literal forwarded as a domain by a trusted proxy", req{host: "10.0.0.5", remote: "192.0.2.1:5000",
			headers: map[string]string{"X-Forwarded-Host": "evil.example"}}, false},
	}
	for _, c := range cases {
		code, out := e.status(c.rq)
		if c.allowed && (code != 200 || out["state"] != "open") {
			t.Errorf("%s: status %d %v", c.name, code, out)
		}
		if !c.allowed && (code != http.StatusForbidden || errCode(out) != "first_run_host_not_allowed") {
			t.Errorf("%s: status %d %v", c.name, code, out)
		}
		if !c.allowed {
			// The POST is refused as well, with an Origin that matches the Host (what a rebinding page sends).
			rq := c.rq
			rq.origin = "http://" + rq.host
			if rq.emptyHost {
				rq.origin = ""
			}
			if xfh := rq.headers["X-Forwarded-Host"]; xfh != "" {
				rq.origin = "http://" + xfh
			}
			if code, out, _ := e.create(rq, "owner@example.org", goodPassword); code != http.StatusForbidden || errCode(out) != "first_run_host_not_allowed" {
				t.Errorf("%s: create %d %v", c.name, code, out)
			}
		}
	}
	if msg := func() any {
		_, out := e.status(req{host: "evil.example"})
		return out["error"].(map[string]any)["message"]
	}(); msg != "For the first setup, open the panel by its IP address or over https." {
		t.Fatalf("message: %v", msg)
	}
	if n := e.userCount(); n != 0 {
		t.Fatalf("%d users", n)
	}
	// Anyone can send these: they are not logged at INFO or above.
	if strings.Contains(e.log.String(), "host_not_allowed") {
		t.Fatalf("host refusals logged:\n%s", e.log.String())
	}
	// Over https by name the setup works end to end.
	if code, out, _ := e.create(req{host: "consent.example.com", tls: true}, "owner@example.org", goodPassword); code != http.StatusCreated {
		t.Fatalf("create over TLS: %d %v", code, out)
	}
}

func TestFirstRunWithoutPasswordSignIn(t *testing.T) {
	e := newFirstRunEnv(t, firstRunOpts{cfg: func(c *config.Config) { c.LocalAuth = false }})
	if strings.Contains(e.log.String(), "first-run setup open") {
		t.Fatal("window opened without password sign-in")
	}
	if code, out := e.status(req{}); code != 200 || out["state"] != "sso" {
		t.Fatalf("status: %d %v", code, out)
	}
	// By name over plain http too: the sign-in page must still show the single sign-on button.
	if code, out := e.status(req{host: "consent.example.com"}); code != 200 || out["state"] != "sso" {
		t.Fatalf("status by name: %d %v", code, out)
	}
	if code, out, _ := e.create(req{}, "owner@example.org", goodPassword); code != http.StatusForbidden {
		t.Fatalf("create: %d %v", code, out)
	}
	// Nothing maps an identity to an administrator and none exists: said at start, at ERROR.
	if !strings.Contains(e.log.String(), `"event":"auth.no_admin_possible"`) || !strings.Contains(e.log.String(), `"level":"error"`) {
		t.Fatalf("no error about the missing administrator:\n%s", e.log.String())
	}
}

// Single sign-on only is fine when the admin group is set, or when an administrator exists already.
func TestSSOOnlyWithAWayToAnAdministrator(t *testing.T) {
	e := newFirstRunEnv(t, firstRunOpts{cfg: func(c *config.Config) { c.LocalAuth = false; c.OIDCAdminGroup = "consent-admins" }})
	if strings.Contains(e.log.String(), "auth.no_admin_possible") {
		t.Fatalf("error with an admin group:\n%s", e.log.String())
	}
	e = newFirstRunEnv(t, firstRunOpts{usersAtStart: 1, cfg: func(c *config.Config) { c.LocalAuth = false }})
	if strings.Contains(e.log.String(), "auth.no_admin_possible") {
		t.Fatalf("error with an administrator present:\n%s", e.log.String())
	}
}

// Once set up, the setup POST answers 409 before counting or logging anything, from any host.
func TestFirstRunAfterSetupIsCheap(t *testing.T) {
	e := newFirstRunEnv(t, firstRunOpts{})
	if code, out, _ := e.create(req{}, "owner@example.org", goodPassword); code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	before := e.log.String()
	for range limitPerAccount + 5 {
		if code, out, _ := e.create(req{host: "evil.example"}, "x@example.org", goodPassword); code != http.StatusConflict || errCode(out) != "already_set_up" {
			t.Fatalf("after setup: %d %v", code, out)
		}
	}
	if after := e.log.String(); after != before {
		t.Fatalf("requests after the setup were logged:\n%s", strings.TrimPrefix(after, before))
	}
	// Not counted either: the same address can still sign in.
	for i := range limitPerIP {
		if !e.s.limiter.take(ipBucket("192.0.2.10"), fmt.Sprintf("probe%d", i), false) {
			t.Fatalf("requests after the setup used the address's budget (refused at %d)", i)
		}
	}
}

// Refusals in the states that last (timed out, single sign-on only) do not fill the log: the timed-out refusal is at
// DEBUG and a rate-limited one is not logged, as for the sign-in.
func TestFirstRunRefusalsDoNotFloodTheLog(t *testing.T) {
	for _, tc := range []struct {
		name  string
		opts  firstRunOpts
		first int
	}{
		{"timed out", firstRunOpts{}, http.StatusGone},
		{"single sign-on only", firstRunOpts{cfg: func(c *config.Config) { c.LocalAuth = false; c.OIDCAdminGroup = "consent-admins" }}, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newFirstRunEnv(t, tc.opts)
			e.at(FirstRunWindow)
			before := e.log.String()
			limited := 0
			for i := range 50 {
				code, out, _ := e.create(req{}, "owner@example.org", goodPassword)
				switch {
				case code == http.StatusTooManyRequests && errCode(out) == "rate_limited":
					limited++
				case code != tc.first || limited > 0:
					t.Fatalf("attempt %d: %d %v", i, code, out)
				}
			}
			if limited == 0 {
				t.Fatal("no attempt was rate-limited")
			}
			added := strings.TrimPrefix(e.log.String(), before)
			if strings.Contains(added, `"level":"warn"`) || strings.Contains(added, `"level":"error"`) {
				t.Fatalf("refusals logged at WARN or above:\n%s", added)
			}
		})
	}
}
