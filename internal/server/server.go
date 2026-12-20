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
		PublicURL: cfg.DocsURL()}).Routes(mux)
	ps := &panel.Server{Store: st, Consent: svc, Log: log, Cfg: cfg, OIDC: oidcClient, Translator: translate.New(cfg)}
	ps.Routes(mux)
	(&publicdoc.Handler{Store: st, Log: log, PublicURL: cfg.DocsURL(), Trusted: cfg.TrustedProxies}).Routes(mux)
	// The first-run setup (no user yet) opens only if the users table is empty now, for panel.FirstRunWindow from the
	// process's start. When the check fails it stays closed until a restart; the rest of the service runs on.
	fctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := ps.StartFirstRun(fctx); err != nil {
		log.Error("first-run check failed; the setup screen stays closed", "event", "auth.first_run_check_failed", obs.Err(err))
	}
	cancel()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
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
	})
	mux.Handle("/", panelHeaders(ui.Handler()))

	var h http.Handler = mux
	if cfg.PublicDocsURL != "" {
		h = docsHostOnly(cfg.PublicDocsURL, cfg.TrustedProxies, mux)
	}
	return obs.HTTP(httpx.SecurityHeaders(h), log, "/healthz", "/readyz", "/v1/health")
}

var draining atomic.Bool

// Drain makes /readyz answer 503 so a load balancer stops sending new
// requests while in-flight ones finish. /v1/health is not affected: it
// reports whether the service works, not whether this instance is leaving.
func Drain() { draining.Store(true) }

// docsHostOnly keeps the host of OC_PUBLIC_DOCS_URL to the public document pages and the health checks: the panel,
// its API and the public API answer 404 there. The host is the request's Host, or a trusted proxy's
// X-Forwarded-Host, as everywhere else; the port is ignored. Other hosts are served as before, /doc/ included, so
// links made before the setting keep working.
func docsHostOnly(docsURL string, trusted []netip.Prefix, next http.Handler) http.Handler {
	u, _ := url.Parse(docsURL) // validated by config.Load
	docsHost := strings.TrimSuffix(u.Hostname(), ".")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.TrimSuffix((&url.URL{Host: httpx.RequestHost(r, trusted)}).Hostname(), ".")
		if strings.EqualFold(host, docsHost) {
			p := r.URL.Path
			if !strings.HasPrefix(p, "/doc/") && p != "/healthz" && p != "/readyz" {
				http.NotFound(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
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
