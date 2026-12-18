package panel

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/store"
)

const passwordLinkTTL = 7 * 24 * time.Hour

// passwordLink creates a one-time link to set a password. scope is "instance" for
// links from instance administrators and "workspace" for links a workspace admin sees.
// The token sits in the URL fragment so it never reaches server logs or traces.
func (s *Server) passwordLink(r *http.Request, q store.Q, u store.User, purpose, scope string) (string, error) {
	if !s.Cfg.LocalAuth {
		return "", nil
	}
	var issuer *uuid.UUID
	if scope == "workspace" {
		issuer = wsID(r)
	}
	tok := auth.RandomToken(32)
	if err := s.Store.CreateUserToken(r.Context(), q, auth.HashToken(tok), u.ID, purpose, issuer, passwordLinkTTL); err != nil {
		return "", err
	}
	return s.panelOrigin(r) + "/setup#" + tok, nil
}

// resetWorkspacePassword voids a password that a workspace admin may know before the
// account gains wider rights, and returns a fresh instance link for the real owner.
// u must have been read under LockUser in the same transaction.
func (s *Server) resetWorkspacePassword(r *http.Request, tx pgx.Tx, u store.User) (string, error) {
	if !u.PasswordViaWorkspace {
		return "", nil
	}
	if err := s.Store.ClearPassword(r.Context(), tx, u.ID); err != nil {
		return "", err
	}
	if err := s.Store.DeleteUserSessions(r.Context(), tx, u.ID); err != nil {
		return "", err
	}
	return s.passwordLink(r, tx, u, "reset", "instance")
}

// adminListWorkspaces lists every workspace to a superadmin. An instance
// token sees the workspaces it reaches (see tokenReaches), a workspace token
// its own.
func (s *Server) adminListWorkspaces(w http.ResponseWriter, r *http.Request) error {
	var wss []store.WorkspaceWithRole
	var err error
	if t, ok := currentToken(r); !ok {
		wss, err = s.Store.ListWorkspaces(r.Context(), s.Store.Pool)
	} else if t.WorkspaceID == nil {
		var chain []uuid.UUID
		if chain, err = s.tokenChain(r, t); err == nil {
			wss, err = s.Store.WorkspacesOwnedByTokens(r.Context(), s.Store.Pool, chain)
		}
	} else {
		var ws store.Workspace
		if ws, err = s.Store.WorkspaceByID(r.Context(), s.Store.Pool, *t.WorkspaceID); err == nil {
			wss = []store.WorkspaceWithRole{{Workspace: ws}}
		}
	}
	if err != nil {
		return err
	}
	if wss == nil {
		wss = []store.WorkspaceWithRole{}
	}
	httpx.JSON(w, 200, map[string]any{"workspaces": wss})
	return nil
}

func (s *Server) adminCreateWorkspace(w http.ResponseWriter, r *http.Request) error {
	var in store.WorkspaceInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	var ws store.Workspace
	err := s.tx(r, func(tx pgx.Tx) error {
		var err error
		if ws, err = s.Store.CreateWorkspace(r.Context(), tx, in, actorRef(r)); err != nil {
			return err
		}
		// A person who creates a workspace becomes its admin. A token gets no
		// membership: an instance token reaches the workspaces it created.
		if _, isToken := currentToken(r); !isToken {
			if err := s.Store.SetMember(r.Context(), tx, ws.ID, currentUser(r).ID, "admin"); err != nil {
				return err
			}
		}
		return s.Store.Audit(r.Context(), tx, &ws.ID, actorOf(r), "workspace.created", ws.Slug, nil)
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, ws)
	return nil
}

func (s *Server) adminArchiveWorkspace(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Archived bool `json:"archived"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	ws, err := s.Store.WorkspaceBySlug(r.Context(), s.Store.Pool, r.PathValue("ws"))
	if err != nil {
		return err
	}
	err = s.tx(r, func(tx pgx.Tx) error {
		if err := s.Store.SetWorkspaceArchived(r.Context(), tx, ws.ID, b.Archived); err != nil {
			return err
		}
		action := "workspace.restored"
		if b.Archived {
			action = "workspace.archived"
		}
		return s.Store.Audit(r.Context(), tx, &ws.ID, actorOf(r), action, ws.Slug, nil)
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) adminListUsers(w http.ResponseWriter, r *http.Request) error {
	us, err := s.Store.ListUsers(r.Context(), s.Store.Pool)
	if err != nil {
		return err
	}
	if us == nil {
		us = []store.User{}
	}
	httpx.JSON(w, 200, map[string]any{"users": us})
	return nil
}

func (s *Server) adminCreateUser(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Email      string `json:"email"`
		Name       string `json:"name"`
		Superadmin bool   `json:"is_superadmin"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	var u store.User
	var link string
	err := s.tx(r, func(tx pgx.Tx) error {
		var err error
		if u, err = s.Store.CreateUser(r.Context(), tx, b.Email, b.Name, "", b.Superadmin); err != nil {
			return err
		}
		if link, err = s.passwordLink(r, tx, u, "setup", "instance"); err != nil {
			return err
		}
		return s.Store.Audit(r.Context(), tx, nil, actorOf(r), "user.created", u.Email, map[string]any{"superadmin": b.Superadmin})
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"user": u, "password_link": link})
	return nil
}

func (s *Server) adminUpdateUser(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return apperr.NotFound("user")
	}
	var b struct {
		Superadmin *bool `json:"is_superadmin"`
		Disabled   *bool `json:"disabled"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	if id == currentUser(r).ID && ((b.Superadmin != nil && !*b.Superadmin) || (b.Disabled != nil && *b.Disabled)) {
		return apperr.Conflict("self_lockout", "you cannot remove your own administrator access")
	}
	var link string
	err = s.tx(r, func(tx pgx.Tx) error {
		u, err := s.Store.LockUser(r.Context(), tx, id)
		if err != nil {
			return err
		}
		// Disabling first: it revokes links, and a disabled account gets none.
		if b.Disabled != nil && *b.Disabled != (u.DisabledAt != nil) {
			if err := s.Store.SetUserDisabled(r.Context(), tx, id, *b.Disabled); err != nil {
				return err
			}
		}
		disabled := u.DisabledAt != nil
		if b.Disabled != nil {
			disabled = *b.Disabled
		}
		if b.Superadmin != nil && *b.Superadmin != u.IsSuperadmin {
			// SetSuperadmin revokes outstanding links, so issue the fresh one afterwards.
			if err := s.Store.SetSuperadmin(r.Context(), tx, id, *b.Superadmin); err != nil {
				return err
			}
			if err := s.Store.Audit(r.Context(), tx, nil, actorOf(r), "user.superadmin_changed", u.Email,
				map[string]any{"superadmin": *b.Superadmin, "via": "panel"}); err != nil {
				return err
			}
			if *b.Superadmin {
				if link, err = s.resetWorkspacePassword(r, tx, u); err != nil {
					return err
				}
				// A pending account's invite was revoked: hand out a fresh one.
				if link == "" && !u.HasPassword && !u.SSO && !disabled {
					if link, err = s.passwordLink(r, tx, u, "setup", "instance"); err != nil {
						return err
					}
				}
			}
		}
		if disabled && link != "" {
			if err := s.Store.SetUserDisabled(r.Context(), tx, id, true); err != nil { // revokes the link again
				return err
			}
			link = ""
		}
		return s.Store.Audit(r.Context(), tx, nil, actorOf(r), "user.updated", u.Email,
			map[string]any{"superadmin": b.Superadmin, "disabled": b.Disabled})
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "password_link": link})
	return nil
}

func (s *Server) adminPasswordLink(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return apperr.NotFound("user")
	}
	if !s.Cfg.LocalAuth {
		return apperr.Conflict("local_auth_disabled", "password sign-in is disabled")
	}
	var link string
	err = s.tx(r, func(tx pgx.Tx) error {
		u, err := s.Store.LockUser(r.Context(), tx, id)
		if err != nil {
			return err
		}
		if u.DisabledAt != nil {
			return apperr.Conflict("user_disabled", "enable the account before issuing a link")
		}
		if link, err = s.passwordLink(r, tx, u, "reset", "instance"); err != nil {
			return err
		}
		return s.Store.Audit(r.Context(), tx, nil, actorOf(r), "user.password_link", u.Email, nil)
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"password_link": link})
	return nil
}
