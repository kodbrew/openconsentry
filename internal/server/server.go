// Package server assembles the HTTP handler.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kodbrew/openconsentry/internal/api"
	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/config"
	"github.com/kodbrew/openconsentry/internal/consent"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/obs"
	"github.com/kodbrew/openconsentry/internal/panel"
	"github.com/kodbrew/openconsentry/internal/panel/ui"
	"github.com/kodbrew/openconsentry/internal/publicdoc"
	"github.com/kodbrew/openconsentry/internal/store"
	"github.com/kodbrew/openconsentry/internal/translate"
)

// New returns the complete handler.
func New(cfg config.Config, pool *pgxpool.Pool, log *slog.Logger, st *store.Store) http.Handler {
	svc := &consent.Service{Store: st}
	var oidcClient *auth.OIDC
	if cfg.OIDCEnabled() {
		oidcClient = auth.NewOIDC(auth.OIDCConfig{
			Issuer: cfg.OIDCIssuer, ClientID: cfg.OIDCClientID, ClientSecret: cfg.OIDCClientSecret,
			RedirectURL: cfg.PublicURL + "/auth/oidc/callback", Scopes: cfg.OIDCScopes, GroupsClaim: cfg.OIDCGroupsClaim,
			SecureCookie: strings.HasPrefix(cfg.PublicURL, "https://"),
		})
	}
	mux := http.NewServeMux()
	(&api.Server{Store: st, Consent: svc, Log: log, ClientIP: cfg.ClientIP(), ClientTokenTTL: cfg.ClientTokenTTL,
		PublicURL: cfg.DocsURL(), KeyRate: api.Rate(cfg.RateKey), IPRate: api.Rate(cfg.RateIP)}).Routes(mux)
	ps := &panel.Server{Store: st, Consent: svc, Log: log, Cfg: cfg, OIDC: oidcClient, Translator: translate.New(cfg)}
	ps.Routes(mux)
	docs := &publicdoc.Handler{Store: st, Log: log, PublicURL: cfg.DocsURL(), Trusted: cfg.TrustedProxies}
	docs.Routes(mux)
	// The first-run setup (no user yet) opens only if the users table is empty now, for panel.FirstRunWindow from the
	// process's start. When the check fails it stays closed until a restart; the rest of the service runs on.
	fctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := ps.StartFirstRun(fctx); err != nil {
		log.Error("first-run check failed; the setup screen stays closed", "event", "auth.first_run_check_failed", obs.Err(err))
	}
	cancel()
	healthz := func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) }
	readyz := func(w http.ResponseWriter, r *http.Request) {
		if draining.Load() {
			http.Error(w, "draining", http.StatusServiceUnavailable)
			return
		}
		c, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := pool.Ping(c); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}
	mux.HandleFunc("GET /healthz", healthz)
	mux.HandleFunc("GET /readyz", readyz)
	mux.Handle("/", panelHeaders(ui.Handler()))

	var h http.Handler = mux
	if cfg.PublicDocsURL != "" {
		// The documents host gets a mux of its own holding only the public pages and the health checks, so nothing
		// else can match there, however the path is spelled.
		docsMux := http.NewServeMux()
		docs.Routes(docsMux)
		docsMux.HandleFunc("GET /healthz", healthz)
		docsMux.HandleFunc("GET /readyz", readyz)
		h = byHost(cfg.PublicDocsURL, cfg.TrustedProxies, docsMux, mux)
	}
	h = httpx.WarnUntrustedProxy(httpx.SecurityHeaders(h), cfg.TrustedProxies, log)
	return obs.HTTP(h, log, "/healthz", "/readyz", "/v1/health")
}

var draining atomic.Bool

// Drain makes /readyz answer 503 so a load balancer stops sending new
// requests while in-flight ones finish. /v1/health is not affected: it
// reports whether the service works, not whether this instance is leaving.
func Drain() { draining.Store(true) }

// byHost sends requests for the host of OC_PUBLIC_DOCS_URL to docs and all others to main. The host is the request's
// Host, or a trusted proxy's X-Forwarded-Host, as everywhere else, compared with httpx.NormalizeHost (no port, no
// trailing dot). A host that does not parse cleanly is refused with 400 rather than served as the main host. Other
// hosts are served as before, /doc/ included, so links made before the setting keep working.
func byHost(docsURL string, trusted []netip.Prefix, docs, main http.Handler) http.Handler {
	u, _ := url.Parse(docsURL) // validated by config.Load
	docsHost, _ := httpx.NormalizeHost(u.Host)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := httpx.RequestHost(r, trusted)
		host, ok := httpx.NormalizeHost(raw)
		switch {
		case raw == "":
			// HTTP/1.0 without a Host header (old probes): not the documents host, so served as with the
			// setting off.
			main.ServeHTTP(w, r)
		case !ok:
			http.Error(w, "bad host", http.StatusBadRequest)
		case host == docsHost:
			docs.ServeHTTP(w, r)
		default:
			main.ServeHTTP(w, r)
		}
	})
}

func panelHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
			"img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}
