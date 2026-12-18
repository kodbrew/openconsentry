package store

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// Rotating a management token replaces it with a new one of the same kind,
// workspace and scopes. The new token takes over the workspaces the old one
// owned; the old one keeps working until the end of an overlap and, while it
// does, reaches those workspaces through its rotated_to link. A rotated
// token cannot be rotated again and the new token is always a fresh one, so
// the links form chains without cycles. Only RotationDepth links are ever
// followed, so a long rotation history costs every request the same.

// RotationDepth is how many rotated_to links are followed from a token.
const RotationDepth = 3

// Overlaps of a rotation.
const (
	DefaultRotationOverlap = 7 * 24 * time.Hour
	MaxRotationOverlap     = 90 * 24 * time.Hour
)

// rotatedSuffix ends the default name of a rotated token.
const rotatedSuffix = " (rotated)"

// ParseRotationOverlap reads an overlap such as 7d, 72h, 30m or 0. Empty is
// the default of 7 days; more than 90 days is refused.
func ParseRotationOverlap(v string) (time.Duration, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return DefaultRotationOverlap, nil
	}
	bad := apperr.Invalid("overlap %q: use a duration such as 7d, 72h or 0 (at most 90d)", v).With("field", "overlap")
	var d time.Duration
	if n, ok := strings.CutSuffix(v, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil || days < 0 || days > int(MaxRotationOverlap/(24*time.Hour)) {
			return 0, bad
		}
		d = time.Duration(days) * 24 * time.Hour
	} else {
		var err error
		if d, err = time.ParseDuration(v); err != nil {
			return 0, bad
		}
	}
	if d < 0 || d > MaxRotationOverlap {
		return 0, bad
	}
	return d, nil
}

// MgmtTokenChain returns id followed by the tokens its rotated_to links
// reach, at most RotationDepth links, and whether the chain goes on beyond
// them. It is one query of a fixed number of primary key lookups.
func (s *Store) MgmtTokenChain(ctx context.Context, q Q, id uuid.UUID) ([]uuid.UUID, bool, error) {
	var hops [RotationDepth + 1]*uuid.UUID
	err := q.QueryRow(ctx, `SELECT t0.rotated_to, t1.rotated_to, t2.rotated_to, t3.rotated_to
		FROM mgmt_tokens t0
		LEFT JOIN mgmt_tokens t1 ON t1.id = t0.rotated_to
		LEFT JOIN mgmt_tokens t2 ON t2.id = t1.rotated_to
		LEFT JOIN mgmt_tokens t3 ON t3.id = t2.rotated_to
		WHERE t0.id = $1`, id).Scan(&hops[0], &hops[1], &hops[2], &hops[3])
	if err != nil {
		return nil, false, notFound(err, "token")
	}
	chain := []uuid.UUID{id}
	for _, h := range hops[:RotationDepth] {
		if h == nil {
			return chain, false, nil
		}
		chain = append(chain, *h)
	}
	return chain, hops[RotationDepth] != nil, nil
}

// workspaceOwner is the token that owns a workspace an instance token
// creates: the token itself, or the end of its rotation chain while it is in
// its overlap, so no workspace is left to a token on its way out. The end is
// share-locked, so a rotation of it waits for the creating transaction and
// then moves the new workspace along with the others.
func (s *Store) workspaceOwner(ctx context.Context, q Q, tokenID uuid.UUID) (uuid.UUID, error) {
	for range 3 {
		chain, more, err := s.MgmtTokenChain(ctx, q, tokenID)
		if err != nil {
			return uuid.Nil, err
		}
		if more {
			return uuid.Nil, errChainTooLong()
		}
		end := chain[len(chain)-1]
		var next *uuid.UUID
		if err := q.QueryRow(ctx, `SELECT rotated_to FROM mgmt_tokens WHERE id = $1 FOR SHARE`, end).Scan(&next); err != nil {
			return uuid.Nil, err
		}
		if next == nil {
			return end, nil
		}
		// The end was rotated while we looked; follow the new link.
	}
	return uuid.Nil, apperr.Conflict("concurrent_change", "the token was rotated at the same time; try again")
}

func errChainTooLong() error {
	return apperr.Conflict("rotation_chain_too_long",
		"this token was replaced more than %d rotations ago; use its current successor", RotationDepth)
}

// RotateMgmtToken is what rotating a token needs.
type RotateMgmtToken struct {
	ID uuid.UUID
	// WorkspaceID is the workspace whose token the caller rotates, nil for
	// an instance token. A token of another kind or workspace is not found.
	WorkspaceID *uuid.UUID
	// AnyKind lets the server's command line rotate any token.
	AnyKind bool
	// Allowed is the scope ceiling of the caller: a token with a scope
	// beyond it is refused.
	Allowed []string
	// Name of the new token; "" for "<old name> (rotated)".
	Name string
	// Overlap is how long the old token keeps working; 0 ends it now.
	Overlap time.Duration
	// ExpiresAt of the new token; nil for none.
	ExpiresAt *time.Time
	Prefix    string
	Hash      []byte
	By        Actor
}

// RotatedMgmtToken is the result of a rotation.
type RotatedMgmtToken struct {
	Old   MgmtToken // after the rotation: rotated_to set, expires_at at the overlap's end
	New   MgmtToken
	Moved int // workspaces whose ownership moved to New
}

// rotatedName is the default name of the successor of a token named name.
func rotatedName(name string) string {
	if strings.HasSuffix(name, rotatedSuffix) {
		return name
	}
	for len(name)+len(rotatedSuffix) > 80 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return strings.TrimSpace(name) + rotatedSuffix
}

// RotateMgmtToken replaces an active token inside q's transaction: it
// creates the successor, moves the workspaces the old token owns to it,
// links the old token to it, ends the old token after the overlap (or keeps
// an earlier expiry) and writes the mgmt_token.rotated audit entry.
func (s *Store) RotateMgmtToken(ctx context.Context, q Q, in RotateMgmtToken) (RotatedMgmtToken, error) {
	if in.Overlap < 0 || in.Overlap > MaxRotationOverlap {
		return RotatedMgmtToken{}, apperr.Invalid("overlap must be between 0 and 90 days").With("field", "overlap")
	}
	// NO KEY UPDATE: a second rotation or a revocation waits; requests made
	// with the old token (which share-lock it) wait or are seen.
	var cur MgmtToken
	err := q.QueryRow(ctx, `SELECT id, workspace_id, name, scopes, expires_at, revoked_at, rotated_to
		FROM mgmt_tokens WHERE id = $1 FOR NO KEY UPDATE`, in.ID).
		Scan(&cur.ID, &cur.WorkspaceID, &cur.Name, &cur.Scopes, &cur.ExpiresAt, &cur.RevokedAt, &cur.RotatedTo)
	if err != nil {
		return RotatedMgmtToken{}, notFound(err, "token")
	}
	if !in.AnyKind && !sameWorkspace(cur.WorkspaceID, in.WorkspaceID) {
		return RotatedMgmtToken{}, apperr.NotFound("token")
	}
	now := s.Now()
	switch {
	case cur.RotatedTo != nil:
		return RotatedMgmtToken{}, apperr.Conflict("already_rotated",
			"this token was already rotated; rotate its successor instead").With("rotated_to", cur.RotatedTo.String())
	case cur.RevokedAt != nil:
		return RotatedMgmtToken{}, apperr.Conflict("token_inactive", "a revoked token cannot be rotated")
	case cur.Expired(now):
		return RotatedMgmtToken{}, apperr.Conflict("token_inactive", "an expired token cannot be rotated")
	}
	for _, sc := range cur.Scopes {
		if !slices.Contains(in.Allowed, sc) {
			return RotatedMgmtToken{}, apperr.New(403, "scope_escalation",
				"you cannot rotate a token with the %s scope", sc).With("scope", sc)
		}
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = rotatedName(cur.Name)
	}
	nt, err := s.CreateMgmtToken(ctx, q, NewMgmtToken{WorkspaceID: cur.WorkspaceID, Name: name, Scopes: cur.Scopes,
		ExpiresAt: in.ExpiresAt, Prefix: in.Prefix, Hash: in.Hash, By: in.By})
	if err != nil {
		return RotatedMgmtToken{}, err
	}
	tag, err := q.Exec(ctx, `UPDATE workspaces SET created_by_token = $2 WHERE created_by_token = $1`, cur.ID, nt.ID)
	if err != nil {
		return RotatedMgmtToken{}, err
	}
	end := now.Add(in.Overlap)
	if _, err := q.Exec(ctx, `UPDATE mgmt_tokens SET rotated_to = $2, rotated_at = $3,
		expires_at = CASE WHEN expires_at IS NOT NULL AND expires_at < $4 THEN expires_at ELSE $4 END
		WHERE id = $1`, cur.ID, nt.ID, now, end); err != nil {
		return RotatedMgmtToken{}, err
	}
	old, err := s.MgmtTokenByID(ctx, q, cur.ID)
	if err != nil {
		return RotatedMgmtToken{}, err
	}
	out := RotatedMgmtToken{Old: old, New: nt, Moved: int(tag.RowsAffected())}
	err = s.Audit(ctx, q, cur.WorkspaceID, in.By, "mgmt_token.rotated", old.Prefix, map[string]any{
		"token_id": old.ID.String(), "name": old.Name, "new_token_id": nt.ID.String(), "new_prefix": nt.Prefix,
		"new_name": nt.Name, "scopes": nt.Scopes, "new_expires_at": nt.ExpiresAt, "overlap": in.Overlap.String(),
		"overlap_seconds": int64(in.Overlap / time.Second), "old_expires_at": old.ExpiresAt,
		"workspaces_moved": out.Moved, "instance": cur.WorkspaceID == nil})
	return out, err
}

func sameWorkspace(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
