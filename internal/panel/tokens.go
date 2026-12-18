package panel

import (
	"bytes"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/store"
)

// Management tokens are created only in the panel (instance tokens by
// superadmins, workspace tokens by workspace admins) or with the server's
// command line; a token cannot create tokens, and so cannot rotate one
// either. A token can revoke itself.

type tokenInput struct {
	Name      string     `json:"name"`
	Scopes    []string   `json:"scopes"`
	ExpiresAt *time.Time `json:"expires_at"`
}

func (s *Server) listInstanceTokens(w http.ResponseWriter, r *http.Request) error {
	return s.listTokens(w, r, nil)
}

func (s *Server) listWorkspaceTokens(w http.ResponseWriter, r *http.Request) error {
	return s.listTokens(w, r, wsID(r))
}

// listTokens answers every token of a workspace (or the instance tokens),
// revoked ones last, with who created them and when each was last used.
func (s *Server) listTokens(w http.ResponseWriter, r *http.Request, ws *uuid.UUID) error {
	ts, err := s.Store.ListMgmtTokens(r.Context(), s.Store.Pool, ws)
	if err != nil {
		return err
	}
	if ts == nil {
		ts = []store.MgmtToken{}
	}
	httpx.JSON(w, 200, map[string]any{"tokens": ts})
	return nil
}

func (s *Server) createInstanceToken(w http.ResponseWriter, r *http.Request) error {
	var in tokenInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	scopes, err := store.NormalizeScopes(in.Scopes, store.RoleScopes("", true))
	if err != nil {
		return err
	}
	return s.createToken(w, r, nil, in, scopes)
}

// createWorkspaceToken: a workspace admin hands out at most the scopes of
// their own role.
func (s *Server) createWorkspaceToken(w http.ResponseWriter, r *http.Request) error {
	var in tokenInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	scopes, err := store.NormalizeScopes(in.Scopes, store.RoleScopes(currentRole(r), false))
	if err != nil {
		return err
	}
	return s.createToken(w, r, wsID(r), in, scopes)
}

func (s *Server) createToken(w http.ResponseWriter, r *http.Request, ws *uuid.UUID, in tokenInput, scopes []string) error {
	secret, prefix := auth.NewMgmtToken()
	var t store.MgmtToken
	err := s.tx(r, func(tx pgx.Tx) error {
		if err := s.mintQuota(w, r, tx); err != nil {
			return err
		}
		var err error
		if t, err = s.Store.CreateMgmtToken(r.Context(), tx, store.NewMgmtToken{WorkspaceID: ws, Name: in.Name, Scopes: scopes,
			ExpiresAt: in.ExpiresAt, Prefix: prefix, Hash: auth.HashToken(secret), By: actorOf(r)}); err != nil {
			return err
		}
		return s.Store.Audit(r.Context(), tx, ws, actorOf(r), "mgmt_token.created", t.Prefix, map[string]any{
			"token_id": t.ID.String(), "name": t.Name, "scopes": t.Scopes, "expires_at": t.ExpiresAt, "instance": ws == nil})
	})
	if err != nil {
		return err
	}
	s.Log.InfoContext(r.Context(), "management token created", "event", "mgmt_token.created",
		"token_id", tokenLogID(t.ID), "token_prefix", t.Prefix, "instance", ws == nil)
	httpx.JSON(w, http.StatusCreated, map[string]any{"token": t, "secret": secret})
	return nil
}

// revokeInstanceToken: a superadmin revokes an instance token; a token
// (instance or workspace) revokes itself.
func (s *Server) revokeInstanceToken(w http.ResponseWriter, r *http.Request) error {
	var ws *uuid.UUID
	if t, ok := currentToken(r); ok {
		ws = t.WorkspaceID
	}
	return s.revokeToken(w, r, ws)
}

// revokeWorkspaceToken: a workspace admin revokes a token of the workspace;
// a workspace token revokes itself.
func (s *Server) revokeWorkspaceToken(w http.ResponseWriter, r *http.Request) error {
	return s.revokeToken(w, r, wsID(r))
}

func (s *Server) revokeToken(w http.ResponseWriter, r *http.Request, ws *uuid.UUID) error {
	id, err := pathUUID(r, "id", "token")
	if err != nil {
		return err
	}
	var t store.MgmtToken
	err = s.tx(r, func(tx pgx.Tx) error {
		var err error
		if t, err = s.Store.RevokeMgmtToken(r.Context(), tx, ws, id, actorOf(r)); err != nil {
			return err
		}
		return s.Store.Audit(r.Context(), tx, t.WorkspaceID, actorOf(r), "mgmt_token.revoked", t.Prefix,
			map[string]any{"token_id": t.ID.String(), "name": t.Name})
	})
	if err != nil {
		return err
	}
	s.Log.InfoContext(r.Context(), "management token revoked", "event", "mgmt_token.revoked",
		"token_id", tokenLogID(t.ID), "token_prefix", t.Prefix)
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

// rotateInput is the optional body of a rotation.
type rotateInput struct {
	Name string `json:"name"`
	// Overlap is how long the old token keeps working: 7d, 72h, 0, ...
	Overlap   string     `json:"overlap"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// rotateInstanceToken: a superadmin rotates an instance token.
func (s *Server) rotateInstanceToken(w http.ResponseWriter, r *http.Request) error {
	return s.rotateToken(w, r, nil, store.RoleScopes("", true))
}

// rotateWorkspaceToken: a workspace admin rotates a token of the workspace
// whose scopes are within their role.
func (s *Server) rotateWorkspaceToken(w http.ResponseWriter, r *http.Request) error {
	return s.rotateToken(w, r, wsID(r), store.RoleScopes(currentRole(r), false))
}

// rotateToken replaces a token with a new one of the same kind and scopes,
// moves the old token's workspaces to it and lets the old one work on for
// the overlap. The new secret is shown once, as on creation.
func (s *Server) rotateToken(w http.ResponseWriter, r *http.Request, ws *uuid.UUID, allowed []string) error {
	id, err := pathUUID(r, "id", "token")
	if err != nil {
		return err
	}
	var in rotateInput
	if r.Body != nil {
		body, err := io.ReadAll(io.LimitReader(r.Body, httpx.MaxBody))
		if err != nil {
			return err
		}
		if len(bytes.TrimSpace(body)) > 0 {
			r.Body = io.NopCloser(bytes.NewReader(body))
			if err := httpx.Decode(r, &in); err != nil {
				return err
			}
		}
	}
	overlap, err := store.ParseRotationOverlap(in.Overlap)
	if err != nil {
		return err
	}
	secret, prefix := auth.NewMgmtToken()
	var res store.RotatedMgmtToken
	err = s.tx(r, func(tx pgx.Tx) error {
		if err := s.mintQuota(w, r, tx); err != nil {
			return err
		}
		var err error
		res, err = s.Store.RotateMgmtToken(r.Context(), tx, store.RotateMgmtToken{ID: id, WorkspaceID: ws, Allowed: allowed,
			Name: in.Name, Overlap: overlap, ExpiresAt: in.ExpiresAt, Prefix: prefix, Hash: auth.HashToken(secret), By: actorOf(r)})
		return err
	})
	if err != nil {
		return err
	}
	s.Log.InfoContext(r.Context(), "management token rotated", "event", "mgmt_token.rotated",
		"token_id", tokenLogID(res.Old.ID), "token_prefix", res.Old.Prefix, "new_token_id", tokenLogID(res.New.ID),
		"new_token_prefix", res.New.Prefix, "overlap", overlap.String(), "workspaces_moved", res.Moved, "instance", ws == nil)
	httpx.JSON(w, http.StatusCreated, map[string]any{"token": res.New, "secret": secret, "rotated_from": res.Old,
		"workspaces_moved": res.Moved})
	return nil
}

// tokenSelf answers what the calling token is (the CLI's whoami).
func (s *Server) tokenSelf(w http.ResponseWriter, r *http.Request) error {
	t, _ := currentToken(r)
	cur, err := s.Store.MgmtTokenByID(r.Context(), s.Store.Pool, t.ID)
	if err != nil {
		return err
	}
	redactToken(&cur)
	httpx.JSON(w, 200, map[string]any{"token": cur})
	return nil
}
