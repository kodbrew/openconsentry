// Command openconsentry runs the OpenConsentry server and its maintenance commands.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/config"
	"github.com/kodbrew/openconsentry/internal/db"
	"github.com/kodbrew/openconsentry/internal/mgmtcli"
	"github.com/kodbrew/openconsentry/internal/obs"
	"github.com/kodbrew/openconsentry/internal/server"
	"github.com/kodbrew/openconsentry/internal/store"
)

// version is set at build time with -ldflags "-X main.version=…".
var version = "dev"

const usage = `OpenConsentry — consent and legal document service

Usage:
  openconsentry serve                     run the HTTP server
  openconsentry migrate                   apply database migrations
  openconsentry user password-link --email E   print a one-time password link (recovery)
  openconsentry verify --workspace SLUG [--mode live|test]
  openconsentry token create (--instance | --workspace SLUG) --name N --scopes S1,S2 [--expires-in 90d]
  openconsentry token list [--workspace SLUG]
  openconsentry token revoke --id ID
  openconsentry tombstone-key replace --confirm
  openconsentry healthcheck [--url http://127.0.0.1:8080/readyz]
  openconsentry version

Configuration is read from environment variables (see docs/reference/configuration.md).
The commands above work on the server's database.

Management API commands call a running server over HTTP instead. They need
OC_API_URL (the server's address) and OC_MGMT_TOKEN (a management token) in
the environment; the token is never taken as a flag. See
docs/reference/management-api.md.

`

func fullUsage() string { return usage + mgmtcli.Usage() }

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, fullUsage())
		os.Exit(2)
	}
	var err error
	switch cmd := os.Args[1]; {
	case mgmtcli.Is(cmd):
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		err = mgmtcli.Run(ctx, mgmtcli.StdIO(version), os.Args[1:])
		stop()
	default:
		err = dbCommand(cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// dbCommand runs the server's own commands, which work on its database.
func dbCommand(cmd string) error {
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "migrate":
		err = migrate()
	case "user":
		err = userCmd(os.Args[2:])
	case "verify":
		err = verifyCmd(os.Args[2:])
	case "token":
		err = tokenCmd(os.Args[2:])
	case "tombstone-key":
		err = tombstoneKeyCmd(os.Args[2:])
	case "healthcheck":
		err = healthcheck(os.Args[2:])
	case "version":
		fmt.Println(version)
	case "help", "-h", "--help":
		fmt.Print(fullUsage())
	default:
		fmt.Fprint(os.Stderr, fullUsage())
		os.Exit(2)
	}
	return err
}

func loadConfig() (config.Config, error) {
	cfg, err := config.Load()
	cfg.Version = version
	return cfg, err
}

func openDB(ctx context.Context, cfg config.Config) (*pgxpool.Pool, error) {
	return db.Open(ctx, cfg.DatabaseURL, "openconsentry")
}

func migrate() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	applied, err := db.Migrate(ctx, pool)
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		fmt.Println("database is up to date")
	}
	for _, v := range applied {
		fmt.Println("applied", v)
	}
	return nil
}

func serve() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if err := cfg.CheckTombstoneKey(); err != nil {
		return err
	}
	log := obs.NewLogger(os.Stdout, cfg.LogLevel)
	slog.SetDefault(log)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	sigc := make(chan os.Signal, 1)
	signal.Notify(sigc, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigc)
	var got os.Signal
	go func() {
		select {
		case got = <-sigc:
			stop()
		case <-ctx.Done():
		}
	}()

	shutdownTracing, err := obs.SetupTracing(ctx, "openconsentry", version)
	if err != nil {
		return fmt.Errorf("tracing: %w", err)
	}
	defer func() { _ = shutdownTracing(context.WithoutCancel(ctx)) }()

	pool, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	if cfg.AutoMigrate {
		if applied, err := db.Migrate(ctx, pool); err != nil {
			return err
		} else if len(applied) > 0 {
			log.Info("migrations applied", "event", "db.migrated", "count", len(applied))
		}
	}
	if pending, err := db.Pending(ctx, pool); err != nil {
		return err
	} else if len(pending) > 0 {
		return fmt.Errorf("database has %d pending migrations; run `openconsentry migrate`", len(pending))
	}

	st := store.New(pool)
	st.TombstoneKey = []byte(cfg.TombstoneKey)
	if err := st.CheckTombstoneKey(ctx, pool); err != nil {
		return err
	}
	handler := server.New(cfg, pool, log, st)
	srv := &http.Server{
		Addr: cfg.ListenAddr, Handler: handler,
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second,
	}

	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := st.PurgeExpired(ctx, pool); err != nil && ctx.Err() == nil {
					log.Warn("purge of expired sessions failed", "event", "job.purge_failed", obs.Err(err))
				}
				start := time.Now()
				if n, err := st.ApplyNetworkRetention(ctx, pool); err != nil && ctx.Err() == nil {
					log.Warn("network data retention failed", "event", "job.retention_failed", "job", "retention", obs.Err(err))
				} else if n > 0 {
					log.Info("network data erased by retention", "event", "job.finished", "job", "retention",
						"count", n, "duration_ms", time.Since(start).Milliseconds())
				}
				start = time.Now()
				if p, err := st.PurgeRenders(ctx, pool); err != nil && ctx.Err() == nil {
					log.Warn("purge of old renders failed", "event", "job.render_purge_failed", "job", "render_purge", obs.Err(err))
				} else if p.Cleared+p.Deleted+p.Erased+p.Held > 0 {
					log.Info("old renders cleared and deleted", "event", "job.finished", "job", "render_purge",
						"count", p.Cleared+p.Deleted+p.Erased+p.Held, "duration_ms", time.Since(start).Milliseconds())
				}
				start = time.Now()
				run, err := st.ApplyEvidenceRetention(ctx, pool)
				for _, f := range run.Failed {
					log.Warn("held evidence could not be erased", "event", "job.evidence_retention_failed", "job", "evidence_retention",
						"evidence_event_id", f.EventID.String(), obs.Err(f.Err))
				}
				if err != nil && ctx.Err() == nil {
					log.Warn("evidence retention failed", "event", "job.evidence_retention_failed", "job", "evidence_retention", obs.Err(err))
				} else if run.Erased > 0 {
					log.Info("held evidence erased after its retention", "event", "job.finished", "job", "evidence_retention",
						"count", run.Erased, "duration_ms", time.Since(start).Milliseconds())
				}
				// Anchor: chain heads in the log stream let a later audit detect a
				// chain rewritten by someone with database write access.
				if heads, err := st.ChainHeads(ctx, pool); err != nil && ctx.Err() == nil {
					log.Warn("reading chain heads failed", "event", "job.anchor_failed", obs.Err(err))
				} else {
					for _, h := range heads {
						log.Info("chain head", "event", "chain.anchor", "workspace_id", h.WorkspaceID.String(),
							"mode", string(h.Mode), "seq", h.Seq, "head_hash", h.Hash)
					}
				}
			}
		}
	}()

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("server started", "event", "server.started", "version", version, "addr", cfg.ListenAddr,
		"public_url", cfg.PublicURL, "public_docs_url", cfg.PublicDocsURL, "local_auth", cfg.LocalAuth, "oidc", cfg.OIDCEnabled(),
		"translation_providers", strings.Join(cfg.TranslationProviders(), ","))
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	// Drain: report not-ready first so the proxy stops routing here, then let
	// in-flight requests finish. Ctrl-C in a terminal skips the wait.
	server.Drain()
	delay := cfg.ShutdownDelay
	if got == os.Interrupt {
		delay = 0
	}
	log.Info("server draining", "event", "server.stopping", "delay_ms", delay.Milliseconds())
	time.Sleep(delay)
	sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return srv.Shutdown(sctx)
}

// userCmd holds the recovery command: a one-time password link for an existing user, for an instance whose only
// administrator is locked out. The first administrator is created on the panel's first-run setup screen, not here.
func userCmd(args []string) error {
	if len(args) == 0 || args[0] != "password-link" {
		return errors.New("usage: openconsentry user password-link --email E")
	}
	fs := flag.NewFlagSet("user password-link", flag.ContinueOnError)
	email := fs.String("email", "", "email address of the user")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *email == "" {
		return errors.New("--email is required")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	st := store.New(pool)
	return st.Tx(ctx, func(tx pgx.Tx) error {
		u, err := st.UserByEmail(ctx, tx, *email)
		if err != nil {
			return err
		}
		tok := auth.RandomToken(32)
		if err := st.CreateUserToken(ctx, tx, auth.HashToken(tok), u.ID, "reset", nil, 7*24*time.Hour); err != nil {
			return err
		}
		if cfg.PublicURL != "" {
			fmt.Printf("One-time link (valid 7 days): %s/setup#%s\n", cfg.PublicURL, tok)
		} else {
			fmt.Printf("One-time link (valid 7 days): open <your panel address>/setup#%s\n", tok)
		}
		return nil
	})
}

func verifyCmd(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	slug := fs.String("workspace", "", "workspace slug")
	mode := fs.String("mode", "live", "live or test")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	st := store.New(pool)
	ws, err := st.WorkspaceBySlug(ctx, pool, *slug)
	if err != nil {
		return err
	}
	rep, err := st.VerifyChain(ctx, ws.ID, store.Mode(*mode))
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(rep)
	if !rep.OK {
		return errors.New("evidence chain verification failed")
	}
	return nil
}

func healthcheck(args []string) error {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	url := fs.String("url", "http://127.0.0.1:8080/readyz", "URL to probe")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get(*url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}

// tombstoneKeyCmd makes OC_TOMBSTONE_KEY the database's tombstone key, on
// purpose: tombstones made with the previous key stop being recognized.
func tombstoneKeyCmd(args []string) error {
	if len(args) == 0 || args[0] != "replace" {
		return errors.New("usage: openconsentry tombstone-key replace --confirm")
	}
	fs := flag.NewFlagSet("tombstone-key replace", flag.ContinueOnError)
	confirm := fs.Bool("confirm", false, "confirm that existing tombstones stop being recognized")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if err := cfg.CheckTombstoneKey(); err != nil {
		return err
	}
	if !*confirm {
		return errors.New("replacing the tombstone key makes every existing tombstone ineffective: decisions of customers erased so far could be imported again. Run again with --confirm to go ahead")
	}
	ctx := context.Background()
	pool, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	st := store.New(pool)
	st.TombstoneKey = []byte(cfg.TombstoneKey)
	var n int64
	if err := st.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		n, err = st.ReplaceTombstoneKey(ctx, tx)
		return err
	}); err != nil {
		return err
	}
	fmt.Printf("The tombstone key was replaced. %d existing tombstones are no longer recognized.\n", n)
	return nil
}
