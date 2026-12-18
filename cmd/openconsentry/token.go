package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/store"
)

const tokenUsage = `usage:
  openconsentry token create (--instance | --workspace SLUG) --name N --scopes S1,S2 [--expires-in 90d]
  openconsentry token list [--workspace SLUG]
  openconsentry token revoke --id ID
  openconsentry token rotate ID [--overlap 7d] [--name N] [--expires-in 90d]

scopes: ` + "read, documents:write, documents:publish, gates:write, appearance:write, evidence:verify, keys:write, settings:write, audit:read, workspaces:write (instance tokens only)"

// tokenCmd manages management tokens straight in the database, so the first
// instance token can be made before anyone has a token. It runs with the
// server's own database access; every change is audited with via "cli".
func tokenCmd(args []string) error {
	if len(args) == 0 {
		return errors.New(tokenUsage)
	}
	switch args[0] {
	case "create":
		return tokenCreate(args[1:])
	case "list":
		return tokenList(args[1:])
	case "revoke":
		return tokenRevoke(args[1:])
	case "rotate":
		return tokenRotate(args[1:])
	}
	return errors.New(tokenUsage)
}

// withStore opens the database for one command.
func withStore(fn func(ctx context.Context, st *store.Store) error) error {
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
	return fn(ctx, store.New(pool))
}

// parseExpiresIn reads a duration such as 90d, 12h or 30m.
func parseExpiresIn(v string) (time.Duration, error) {
	if n, ok := strings.CutSuffix(v, "d"); ok {
		d, err := strconv.Atoi(n)
		if err != nil || d <= 0 {
			return 0, fmt.Errorf("--expires-in %q: use a positive number of days such as 90d", v)
		}
		return time.Duration(d) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("--expires-in %q: use a duration such as 90d or 12h", v)
	}
	return d, nil
}

func tokenCreate(args []string) error {
	fs := flag.NewFlagSet("token create", flag.ContinueOnError)
	instance := fs.Bool("instance", false, "an instance token (reaches the workspaces it creates)")
	slug := fs.String("workspace", "", "slug of the workspace of a workspace token")
	name := fs.String("name", "", "name of the token")
	scopes := fs.String("scopes", "", "comma-separated scopes")
	expiresIn := fs.String("expires-in", "", "lifetime such as 90d; none by default")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *instance == (*slug != "") {
		return errors.New("give exactly one of --instance and --workspace SLUG\n" + tokenUsage)
	}
	var list []string
	for _, s := range strings.Split(*scopes, ",") {
		if s = strings.TrimSpace(s); s != "" {
			list = append(list, s)
		}
	}
	allowed := store.RoleScopes("", true)
	if !*instance {
		allowed = store.RoleScopes("admin", false)
	}
	norm, err := store.NormalizeScopes(list, allowed)
	if err != nil {
		return err
	}
	var expires *time.Time
	if *expiresIn != "" {
		d, err := parseExpiresIn(*expiresIn)
		if err != nil {
			return err
		}
		t := time.Now().Add(d)
		expires = &t
	}
	return withStore(func(ctx context.Context, st *store.Store) error {
		var ws *uuid.UUID
		if *slug != "" {
			w, err := st.WorkspaceBySlug(ctx, st.Pool, *slug)
			if err != nil {
				return err
			}
			ws = &w.ID
		}
		secret, prefix := auth.NewMgmtToken()
		by := store.Actor{Via: store.ViaCLI}
		var t store.MgmtToken
		if err := st.Tx(ctx, func(tx pgx.Tx) error {
			var err error
			if t, err = st.CreateMgmtToken(ctx, tx, store.NewMgmtToken{WorkspaceID: ws, Name: *name, Scopes: norm,
				ExpiresAt: expires, Prefix: prefix, Hash: auth.HashToken(secret), By: by}); err != nil {
				return err
			}
			return st.Audit(ctx, tx, ws, by, "mgmt_token.created", t.Prefix, map[string]any{
				"token_id": t.ID.String(), "name": t.Name, "scopes": t.Scopes, "expires_at": t.ExpiresAt, "instance": ws == nil})
		}); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Created token %s (%s). It is shown once; store it now.\n", t.ID, t.Prefix)
		fmt.Println(secret)
		return nil
	})
}

func tokenList(args []string) error {
	fs := flag.NewFlagSet("token list", flag.ContinueOnError)
	slug := fs.String("workspace", "", "list a workspace's tokens instead of the instance tokens")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return withStore(func(ctx context.Context, st *store.Store) error {
		var ws *uuid.UUID
		if *slug != "" {
			w, err := st.WorkspaceBySlug(ctx, st.Pool, *slug)
			if err != nil {
				return err
			}
			ws = &w.ID
		}
		ts, err := st.ListMgmtTokens(ctx, st.Pool, ws)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tPREFIX\tNAME\tSCOPES\tCREATED BY\tLAST USED\tEXPIRES\tSTATE")
		when := func(t *time.Time) string {
			if t == nil {
				return "-"
			}
			return t.UTC().Format(time.RFC3339)
		}
		for _, t := range ts {
			by := t.CreatedByEmail
			if by == "" {
				by = t.CreatedVia
			}
			state := "active"
			switch {
			case t.RevokedAt != nil:
				state = "revoked"
			case t.Expired(time.Now()):
				state = "expired"
			case t.RotatedTo != nil:
				state = "rotated to " + t.RotatedTo.String()
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.Prefix, t.Name, strings.Join(t.Scopes, ","), by,
				when(t.LastUsedAt), when(t.ExpiresAt), state)
		}
		return tw.Flush()
	})
}

func tokenRevoke(args []string) error {
	fs := flag.NewFlagSet("token revoke", flag.ContinueOnError)
	idArg := fs.String("id", "", "id of the token")
	if err := fs.Parse(args); err != nil {
		return err
	}
	id, err := uuid.Parse(*idArg)
	if err != nil {
		return errors.New("--id must be a token id (see openconsentry token list)")
	}
	return withStore(func(ctx context.Context, st *store.Store) error {
		by := store.Actor{Via: store.ViaCLI}
		return st.Tx(ctx, func(tx pgx.Tx) error {
			t, err := st.RevokeMgmtTokenAny(ctx, tx, id, by)
			if err != nil {
				return err
			}
			if err := st.Audit(ctx, tx, t.WorkspaceID, by, "mgmt_token.revoked", t.Prefix,
				map[string]any{"token_id": t.ID.String(), "name": t.Name}); err != nil {
				return err
			}
			fmt.Printf("Revoked token %s (%s).\n", t.ID, t.Prefix)
			return nil
		})
	})
}

// tokenRotate replaces a token with a new one of the same kind, workspace and
// scopes. The new one takes over the old one's workspaces; the old one keeps
// working for the overlap (7 days by default, 0 ends it at once).
func tokenRotate(args []string) error {
	fs := flag.NewFlagSet("token rotate", flag.ContinueOnError)
	idArg := fs.String("id", "", "id of the token (or give it as the first argument)")
	overlap := fs.String("overlap", "7d", "how long the old token keeps working, such as 7d, 72h or 0 (at most 90d)")
	name := fs.String("name", "", `name of the new token; "<old name> (rotated)" by default`)
	expiresIn := fs.String("expires-in", "", "lifetime of the new token such as 90d; by default the old token's lifetime (none if it had none)")
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		*idArg, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q\n%s", fs.Arg(0), tokenUsage)
	}
	id, err := uuid.Parse(*idArg)
	if err != nil {
		return errors.New("give the id of the token to rotate (see openconsentry token list)\n" + tokenUsage)
	}
	ov, err := store.ParseRotationOverlap(*overlap)
	if err != nil {
		return err
	}
	var expires *time.Time
	if *expiresIn != "" {
		d, err := parseExpiresIn(*expiresIn)
		if err != nil {
			return err
		}
		t := time.Now().Add(d)
		expires = &t
	}
	return withStore(func(ctx context.Context, st *store.Store) error {
		secret, prefix := auth.NewMgmtToken()
		var res store.RotatedMgmtToken
		if err := st.Tx(ctx, func(tx pgx.Tx) error {
			var err error
			res, err = st.RotateMgmtToken(ctx, tx, store.RotateMgmtToken{ID: id, AnyKind: true, Allowed: store.AllScopes,
				Name: *name, Overlap: ov, ExpiresAt: expires, Prefix: prefix, Hash: auth.HashToken(secret),
				By: store.Actor{Via: store.ViaCLI}})
			return err
		}); err != nil {
			return err
		}
		until := "now"
		if res.Old.ExpiresAt != nil {
			until = res.Old.ExpiresAt.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(os.Stderr, "Rotated token %s (%s) to %s (%s); %d workspace(s) moved. The old token works until %s.\n",
			res.Old.ID, res.Old.Prefix, res.New.ID, res.New.Prefix, res.Moved, until)
		fmt.Fprintln(os.Stderr, "The new token is shown once; store it now.")
		fmt.Println(secret)
		return nil
	})
}
