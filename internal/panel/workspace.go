package panel

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/consent"
	"github.com/kodbrew/openconsentry/internal/htmlsafe"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/store"
)

func pathUUID(r *http.Request, name, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, apperr.NotFound(what)
	}
	return id, nil
}

func modeParam(r *http.Request) (store.Mode, error) {
	m := store.Mode(r.URL.Query().Get("mode"))
	if m == "" {
		return store.Live, nil
	}
	if !m.Valid() {
		return "", apperr.Invalid("mode must be live or test")
	}
	return m, nil
}

// ---- overview and settings ----

func (s *Server) overview(w http.ResponseWriter, r *http.Request) error {
	mode, err := modeParam(r)
	if err != nil {
		return err
	}
	st, err := s.Store.WorkspaceStats(r.Context(), s.Store.Pool, currentWS(r).ID, mode)
	if err != nil {
		return err
	}
	// Events carry customer data, which management tokens never see.
	if _, isToken := currentToken(r); isToken {
		httpx.JSON(w, 200, map[string]any{"stats": st, "role": currentRole(r)})
		return nil
	}
	evs, err := s.Store.ListEvents(r.Context(), s.Store.Pool, currentWS(r).ID, store.EventFilter{Mode: mode, Limit: 8})
	if err != nil {
		return err
	}
	if evs == nil {
		evs = []store.Event{}
	}
	httpx.JSON(w, 200, map[string]any{"stats": st, "recent_events": evs, "role": currentRole(r)})
	return nil
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) error {
	httpx.JSON(w, 200, map[string]any{"workspace": currentWS(r), "role": currentRole(r)})
	return nil
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) error {
	var in store.WorkspacePatch
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	var ws store.Workspace
	err := s.tx(r, func(tx pgx.Tx) error {
		var err error
		if ws, err = s.Store.PatchWorkspace(r.Context(), tx, currentWS(r).ID, in); err != nil {
			return err
		}
		return s.audit(r, tx, "workspace.updated", ws.Slug, map[string]any{
			"name": ws.Name, "languages": ws.Languages, "default_language": ws.DefaultLanguage, "allowed_origins": ws.AllowedOrigins})
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"workspace": ws})
	return nil
}

// getAppearance returns the theme of the SDKs' consent screens.
func (s *Server) getAppearance(w http.ResponseWriter, r *http.Request) error {
	httpx.JSON(w, 200, map[string]any{"appearance": currentWS(r).Appearance})
	return nil
}

// updateAppearance replaces the theme; every key is optional. Publishers and
// admins may change it, and each change is audited with the keys it changed.
func (s *Server) updateAppearance(w http.ResponseWriter, r *http.Request) error {
	var in store.Appearance
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	var after store.Appearance
	var changed []string
	err := s.tx(r, func(tx pgx.Tx) error {
		before, a, err := s.Store.SetWorkspaceAppearance(r.Context(), tx, currentWS(r).ID, in)
		if err != nil {
			return err
		}
		after, changed = a, store.ChangedKeys(before, a)
		if len(changed) == 0 {
			return nil
		}
		return s.audit(r, tx, "workspace.appearance_changed", currentWS(r).Slug, map[string]any{"changed": changed})
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"appearance": after, "changed": changed})
	return nil
}

// ---- documents ----

// evidenceRetentionWhat names the change that needs an admin in errors.
const evidenceRetentionWhat = "changing how long a document's evidence is kept after an erasure"

func (s *Server) listDocuments(w http.ResponseWriter, r *http.Request) error {
	docs, err := s.Store.ListDocuments(r.Context(), s.Store.Pool, currentWS(r).ID, r.URL.Query().Get("archived") == "1")
	if err != nil {
		return err
	}
	if docs == nil {
		docs = []store.DocumentSummary{}
	}
	base := s.Cfg.DocsURL() // never the request's origin: the link is for end users
	for i := range docs {
		docs[i].SetPublicURL(base, currentWS(r).Slug)
		for _, v := range []*store.Version{docs[i].Current, docs[i].Draft, docs[i].Scheduled} {
			if v != nil {
				redactVersion(r, v)
			}
		}
	}
	httpx.JSON(w, 200, map[string]any{"documents": docs})
	return nil
}

func (s *Server) createDocument(w http.ResponseWriter, r *http.Request) error {
	var in store.DocumentInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	var d store.Document
	err := s.tx(r, func(tx pgx.Tx) error {
		if in.Category != nil {
			if err := s.needRoleTx(r, tx, "publisher", store.ScopeDocumentsPublish, "setting a document's category"); err != nil {
				return err
			}
		}
		if in.ValuesFromServerOnly != nil {
			if err := s.needRoleTx(r, tx, "publisher", store.ScopeDocumentsPublish, "setting where a document's placeholder values come from"); err != nil {
				return err
			}
		}
		// The default needs no admin; anything else does.
		if in.EvidenceRetention != nil && in.EvidenceRetention.Years == store.DefaultEvidenceRetentionYears &&
			strings.TrimSpace(in.EvidenceRetention.Basis) == store.DefaultEvidenceRetentionBasis {
			in.EvidenceRetention = nil
		}
		if in.EvidenceRetention != nil {
			if err := s.needRoleTx(r, tx, "admin", store.ScopeSettingsWrite, evidenceRetentionWhat); err != nil {
				return err
			}
		}
		var err error
		if d, err = s.Store.CreateDocument(r.Context(), tx, currentWS(r), in, actorRef(r)); err != nil {
			return err
		}
		if err := s.audit(r, tx, "document.created", d.Key, map[string]any{"category": d.Category,
			"values_from_server_only": d.ValuesFromServerOnly, "evidence_retention": d.EvidenceRetention}); err != nil {
			return err
		}
		if in.Category != nil {
			return s.audit(r, tx, "document.category_changed", d.Key, map[string]any{"from": nil, "to": d.Category})
		}
		return nil
	})
	if err != nil {
		return err
	}
	d.SetPublicURL(s.Cfg.DocsURL(), currentWS(r).Slug)
	httpx.JSON(w, http.StatusCreated, d)
	return nil
}

type versionStats struct {
	VersionID uuid.UUID `json:"version_id"`
	Accepted  int       `json:"accepted"`
	Declined  int       `json:"declined"`
	Withdrawn int       `json:"withdrawn"`
	Standing  int       `json:"standing"`
}

func (s *Server) getDocument(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "document")
	if err != nil {
		return err
	}
	ws := currentWS(r)
	d, err := s.Store.DocumentByID(r.Context(), s.Store.Pool, ws.ID, id)
	if err != nil {
		return err
	}
	vs, err := s.Store.ListVersions(r.Context(), s.Store.Pool, d.ID)
	if err != nil {
		return err
	}
	cur, err := s.Store.CurrentVersion(r.Context(), s.Store.Pool, d.ID)
	var curID *uuid.UUID
	if err == nil {
		curID = &cur.ID
	} else if !apperr.Is(err, "not_found") {
		return err
	}
	gates, err := s.Store.ListGates(r.Context(), s.Store.Pool, ws.ID)
	if err != nil {
		return err
	}
	type gateUse struct {
		ID       uuid.UUID `json:"id"`
		Key      string    `json:"key"`
		Name     string    `json:"name"`
		Required bool      `json:"required"`
	}
	uses := []gateUse{}
	for _, g := range gates {
		for _, gd := range g.Documents {
			if gd.DocumentID == d.ID {
				uses = append(uses, gateUse{g.ID, g.Key, g.Name, gd.Required})
			}
		}
	}
	mode, err := modeParam(r)
	if err != nil {
		return err
	}
	rows, err := s.Store.Pool.Query(r.Context(), `SELECT v.id,
		(SELECT count(*) FROM consent_events e WHERE e.version_id = v.id AND e.mode = $2 AND e.action = 'accepted'),
		(SELECT count(*) FROM consent_events e WHERE e.version_id = v.id AND e.mode = $2 AND e.action = 'declined'),
		(SELECT count(*) FROM consent_events e WHERE e.version_id = v.id AND e.mode = $2 AND e.action = 'withdrawn'),
		(SELECT count(*) FROM customer_documents cd JOIN customers c ON c.id = cd.customer_id
			WHERE cd.version_id = v.id AND cd.action = 'accepted' AND c.mode = $2)
		FROM document_versions v WHERE v.document_id = $1`, d.ID, mode)
	if err != nil {
		return err
	}
	stats, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (versionStats, error) {
		var v versionStats
		err := r.Scan(&v.VersionID, &v.Accepted, &v.Declined, &v.Withdrawn, &v.Standing)
		return v, err
	})
	if err != nil {
		return err
	}
	if vs == nil {
		vs = []store.Version{}
	}
	for i := range vs {
		redactVersion(r, &vs[i])
	}
	d.SetPublicURL(s.Cfg.DocsURL(), currentWS(r).Slug)
	httpx.JSON(w, 200, map[string]any{"document": d, "versions": vs, "current_version_id": curID, "gates": uses,
		"stats": stats, "role": currentRole(r)})
	return nil
}

func (s *Server) updateDocument(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "document")
	if err != nil {
		return err
	}
	var in store.DocumentInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	var d store.Document
	err = s.tx(r, func(tx pgx.Tx) error {
		cur, err := s.Store.LockDocumentRow(r.Context(), tx, currentWS(r).ID, id)
		if err != nil {
			return err
		}
		// Saving the category it already has, once confirmed, changes nothing;
		// anything else decides whether the document may be accepted with
		// clickwrap, so it needs the role that publishes.
		if in.Category != nil && *in.Category == cur.Category && cur.CategoryConfirmedAt != nil {
			in.Category = nil
		}
		if in.Category != nil {
			if err := s.needRoleTx(r, tx, "publisher", store.ScopeDocumentsPublish, "changing a document's category"); err != nil {
				return err
			}
		}
		// Whether a client token may render the document is a security
		// setting: changing it needs the role that publishes. Saving the value
		// in effect changes nothing.
		if in.ValuesFromServerOnly != nil && *in.ValuesFromServerOnly == cur.ValuesFromServerOnly {
			in.ValuesFromServerOnly = nil
		}
		if in.ValuesFromServerOnly != nil {
			if err := s.needRoleTx(r, tx, "publisher", store.ScopeDocumentsPublish, "changing where a document's placeholder values come from"); err != nil {
				return err
			}
		}
		// How long evidence outlives an erasure is a workspace's legal
		// decision: changing it needs an admin. Saving the setting in effect
		// changes nothing.
		if in.EvidenceRetention != nil {
			want := *in.EvidenceRetention
			if want.Years == 0 {
				want.Basis = ""
			}
			want.Basis = strings.TrimSpace(want.Basis)
			if want == cur.EvidenceRetention {
				in.EvidenceRetention = nil
			}
		}
		if in.EvidenceRetention != nil {
			if err := s.needRoleTx(r, tx, "admin", store.ScopeSettingsWrite, evidenceRetentionWhat); err != nil {
				return err
			}
		}
		if d, err = s.Store.UpdateDocument(r.Context(), tx, currentWS(r).ID, id, in); err != nil {
			return err
		}
		if d.EvidenceRetention != cur.EvidenceRetention {
			if err := s.audit(r, tx, "document.evidence_retention_changed", d.Key, map[string]any{
				"from": cur.EvidenceRetention, "to": d.EvidenceRetention}); err != nil {
				return err
			}
		}
		if d.ValuesFromServerOnly != cur.ValuesFromServerOnly {
			if err := s.audit(r, tx, "document.values_source_changed", d.Key, map[string]any{
				"values_from_server_only": d.ValuesFromServerOnly}); err != nil {
				return err
			}
		}
		if err := s.audit(r, tx, "document.updated", d.Key, map[string]any{"name": d.Name, "kind": d.Kind}); err != nil {
			return err
		}
		if in.Category != nil {
			return s.audit(r, tx, "document.category_changed", d.Key, map[string]any{"from": cur.Category, "to": d.Category,
				"was_confirmed": cur.CategoryConfirmedAt != nil})
		}
		return nil
	})
	if err != nil {
		return err
	}
	d.SetPublicURL(s.Cfg.DocsURL(), currentWS(r).Slug)
	httpx.JSON(w, 200, d)
	return nil
}

// publicLink turns the public page on or off and sets its slug. A new slug
// replaces the old address, which stops working at once.
func (s *Server) publicLink(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "document")
	if err != nil {
		return err
	}
	var ch store.PublicLinkChange
	if err := httpx.Decode(r, &ch); err != nil {
		return err
	}
	var d store.Document
	err = s.tx(r, func(tx pgx.Tx) error {
		before, after, err := s.Store.SetPublicLink(r.Context(), tx, currentWS(r).ID, id, ch)
		if err != nil {
			return err
		}
		d = after
		if !before.PublicEnabled && after.PublicEnabled {
			if err := s.audit(r, tx, "document.public_link_enabled", d.Key, map[string]any{"slug": *after.PublicSlug}); err != nil {
				return err
			}
		}
		if before.PublicSlug != nil && after.PublicSlug != nil && *before.PublicSlug != *after.PublicSlug {
			if err := s.audit(r, tx, "document.public_slug_changed", d.Key,
				map[string]any{"from": *before.PublicSlug, "to": *after.PublicSlug, "enabled": after.PublicEnabled}); err != nil {
				return err
			}
		}
		if before.PublicEnabled && !after.PublicEnabled {
			return s.audit(r, tx, "document.public_link_disabled", d.Key, map[string]any{"slug": *after.PublicSlug})
		}
		return nil
	})
	if err != nil {
		return err
	}
	d.SetPublicURL(s.Cfg.DocsURL(), currentWS(r).Slug)
	httpx.JSON(w, 200, d)
	return nil
}

func (s *Server) setArchived(w http.ResponseWriter, r *http.Request, archived bool) error {
	id, err := pathUUID(r, "id", "document")
	if err != nil {
		return err
	}
	err = s.tx(r, func(tx pgx.Tx) error {
		d, err := s.Store.DocumentByID(r.Context(), tx, currentWS(r).ID, id)
		if err != nil {
			return err
		}
		if err := s.Store.SetDocumentArchived(r.Context(), tx, currentWS(r).ID, id, archived); err != nil {
			return err
		}
		action := "document.restored"
		if archived {
			action = "document.archived"
		}
		return s.audit(r, tx, action, d.Key, nil)
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) archiveDocument(w http.ResponseWriter, r *http.Request) error {
	return s.setArchived(w, r, true)
}
func (s *Server) restoreDocument(w http.ResponseWriter, r *http.Request) error {
	return s.setArchived(w, r, false)
}

func (s *Server) getVersion(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "document")
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		return apperr.NotFound("version")
	}
	d, err := s.Store.DocumentByID(r.Context(), s.Store.Pool, currentWS(r).ID, id)
	if err != nil {
		return err
	}
	v, err := s.Store.VersionByNumber(r.Context(), s.Store.Pool, d.ID, n)
	if err != nil {
		return err
	}
	cs, err := s.Store.Contents(r.Context(), s.Store.Pool, v.ID)
	if err != nil {
		return err
	}
	if cs == nil {
		cs = []store.Content{}
	}
	redactVersion(r, &v)
	httpx.JSON(w, 200, map[string]any{"version": v, "contents": cs})
	return nil
}

func (s *Server) startDraft(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "document")
	if err != nil {
		return err
	}
	var v store.Version
	err = s.tx(r, func(tx pgx.Tx) error {
		var created bool
		var err error
		if v, created, err = s.Store.OpenDraft(r.Context(), tx, currentWS(r).ID, id, actorRef(r)); err != nil || !created {
			return err
		}
		d, err := s.Store.DocumentByID(r.Context(), tx, currentWS(r).ID, id)
		if err != nil {
			return err
		}
		return s.audit(r, tx, "draft.started", d.Key, map[string]any{"version": v.Number})
	})
	if err != nil {
		return err
	}
	redactVersion(r, &v)
	httpx.JSON(w, 200, v)
	return nil
}

func (s *Server) saveDraft(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "document")
	if err != nil {
		return err
	}
	var in store.DraftInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	var v store.Version
	var cs []store.Content
	err = s.tx(r, func(tx pgx.Tx) error {
		var err error
		if v, err = s.Store.SaveDraft(r.Context(), tx, currentWS(r), id, in, actorRef(r)); err != nil {
			return err
		}
		if cs, err = s.Store.Contents(r.Context(), tx, v.ID); err != nil {
			return err
		}
		d, err := s.Store.DocumentByID(r.Context(), tx, currentWS(r).ID, id)
		if err != nil {
			return err
		}
		return s.audit(r, tx, "draft.saved", d.Key, map[string]any{"version": v.Number, "revision": v.Revision,
			"languages": v.Languages})
	})
	if err != nil {
		return err
	}
	redactVersion(r, &v)
	httpx.JSON(w, 200, map[string]any{"version": v, "contents": cs})
	return nil
}

func (s *Server) discardDraft(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "document")
	if err != nil {
		return err
	}
	err = s.tx(r, func(tx pgx.Tx) error {
		d, err := s.Store.DocumentByID(r.Context(), tx, currentWS(r).ID, id)
		if err != nil {
			return err
		}
		if err := s.Store.DiscardDraft(r.Context(), tx, currentWS(r).ID, id); err != nil {
			return err
		}
		return s.audit(r, tx, "draft.discarded", d.Key, nil)
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) publishDraft(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "document")
	if err != nil {
		return err
	}
	var in store.PublishInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	var v store.Version
	err = s.tx(r, func(tx pgx.Tx) error {
		d, err := s.Store.DocumentByID(r.Context(), tx, currentWS(r).ID, id)
		if err != nil {
			return err
		}
		if v, err = s.Store.PublishDraft(r.Context(), tx, currentWS(r), id, in, actorRef(r)); err != nil {
			return err
		}
		return s.audit(r, tx, "version.published", d.Key, map[string]any{"version": v.Number, "effective_at": v.EffectiveAt,
			"published_at": v.PublishedAt, "backdated": v.Backdated})
	})
	if err != nil {
		return err
	}
	s.Log.InfoContext(r.Context(), "document version published", "event", "document.published",
		"workspace", currentWS(r).Slug, "version", v.Number)
	redactVersion(r, &v)
	httpx.JSON(w, 200, v)
	return nil
}

func (s *Server) preview(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		BodyHTML string `json:"body_html"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	clean := htmlsafe.Sanitize(b.BodyHTML)
	httpx.JSON(w, 200, map[string]any{"body_html": clean, "sha256": store.HexSHA(store.HashHTML(clean))})
	return nil
}

// ---- gates ----

func (s *Server) listGates(w http.ResponseWriter, r *http.Request) error {
	gs, err := s.Store.ListGates(r.Context(), s.Store.Pool, currentWS(r).ID)
	if err != nil {
		return err
	}
	if gs == nil {
		gs = []store.Gate{}
	}
	httpx.JSON(w, 200, map[string]any{"gates": gs})
	return nil
}

func (s *Server) createGate(w http.ResponseWriter, r *http.Request) error {
	var in store.GateInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	var g store.Gate
	err := s.tx(r, func(tx pgx.Tx) error {
		var err error
		if g, err = s.Store.CreateGate(r.Context(), tx, currentWS(r).ID, in); err != nil {
			return err
		}
		if err := s.audit(r, tx, "gate.created", g.Key, gateDetails(g)); err != nil {
			return err
		}
		if g.RequireScrollToEnd {
			return s.audit(r, tx, "gate.scroll_setting_changed", g.Key, map[string]any{"from": false, "to": true})
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, g)
	return nil
}

func gateDetails(g store.Gate) map[string]any {
	docs := []map[string]any{}
	for _, d := range g.Documents {
		docs = append(docs, map[string]any{"document": d.DocumentKey, "required": d.Required})
	}
	return map[string]any{"documents": docs}
}

func (s *Server) getGate(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "gate")
	if err != nil {
		return err
	}
	g, err := s.Store.GateByID(r.Context(), s.Store.Pool, currentWS(r).ID, id)
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, g)
	return nil
}

func (s *Server) updateGate(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "gate")
	if err != nil {
		return err
	}
	var in store.GateInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	var g store.Gate
	err = s.tx(r, func(tx pgx.Tx) error {
		cur, err := s.Store.LockGateByID(r.Context(), tx, currentWS(r).ID, id)
		if err != nil {
			return err
		}
		if g, err = s.Store.UpdateGate(r.Context(), tx, currentWS(r).ID, id, in); err != nil {
			return err
		}
		if err := s.audit(r, tx, "gate.updated", g.Key, gateDetails(g)); err != nil {
			return err
		}
		if cur.RequireScrollToEnd != g.RequireScrollToEnd {
			return s.audit(r, tx, "gate.scroll_setting_changed", g.Key,
				map[string]any{"from": cur.RequireScrollToEnd, "to": g.RequireScrollToEnd})
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, g)
	return nil
}

func (s *Server) deleteGate(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "gate")
	if err != nil {
		return err
	}
	err = s.tx(r, func(tx pgx.Tx) error {
		g, err := s.Store.GateByID(r.Context(), tx, currentWS(r).ID, id)
		if err != nil {
			return err
		}
		if err := s.Store.DeleteGate(r.Context(), tx, currentWS(r).ID, id); err != nil {
			return err
		}
		return s.audit(r, tx, "gate.deleted", g.Key, nil)
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

// previewGate evaluates the gate for a customer without creating them.
func (s *Server) previewGate(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "gate")
	if err != nil {
		return err
	}
	var b struct {
		Customer string     `json:"customer"`
		Mode     store.Mode `json:"mode"`
		Language string     `json:"language"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	if b.Mode == "" {
		b.Mode = store.Live
	}
	if !b.Mode.Valid() {
		return apperr.Invalid("mode must be live or test")
	}
	// A named customer's decisions are customer data: panel only.
	if _, isToken := currentToken(r); isToken && b.Customer != "" {
		return errCookieOnly("previewing a gate for a customer")
	}
	g, err := s.Store.GateByID(r.Context(), s.Store.Pool, currentWS(r).ID, id)
	if err != nil {
		return err
	}
	anonymous := b.Customer == ""
	if anonymous {
		b.Customer = "preview-" + uuid.NewString() // a fresh customer inside a rolled-back transaction
	}
	var res consent.GateResult
	// Run in a transaction that is always rolled back so preview has no side effects.
	err = s.tx(r, func(tx pgx.Tx) error {
		var err error
		res, err = s.Consent.CheckGateTx(r.Context(), tx, consent.Scope{Workspace: currentWS(r), Mode: b.Mode}, g.Key, b.Customer, b.Language)
		if err != nil {
			return err
		}
		return errRollback
	})
	if err != nil && err != errRollback {
		return err
	}
	if anonymous {
		res.Customer = ""
	}
	res.SetPublicURLs(s.Cfg.DocsURL(), currentWS(r).Slug)
	httpx.JSON(w, 200, res)
	return nil
}

type rollback struct{}

func (rollback) Error() string { return "rollback" }

var errRollback error = rollback{}

// ---- customers and evidence ----

func (s *Server) listCustomers(w http.ResponseWriter, r *http.Request) error {
	mode, err := modeParam(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	f := store.CustomerFilter{Mode: mode, Search: q.Get("q"), Status: q.Get("status"), DocStatus: q.Get("doc_status"),
		Limit: httpx.QueryInt(r, "limit", 50)}
	if v := q.Get("document"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return apperr.Invalid("document must be an id")
		}
		f.DocumentID = &id
	}
	if v := q.Get("before"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			return apperr.Invalid("before must be a timestamp")
		}
		f.Before = &t
	}
	cs, err := s.Store.ListCustomers(r.Context(), s.Store.Pool, currentWS(r).ID, f)
	if err != nil {
		return err
	}
	if cs == nil {
		cs = []store.CustomerRow{}
	}
	httpx.JSON(w, 200, map[string]any{"customers": cs})
	return nil
}

func (s *Server) getCustomer(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "customer")
	if err != nil {
		return err
	}
	ws := currentWS(r)
	c, err := s.Store.CustomerByID(r.Context(), s.Store.Pool, ws.ID, id)
	if err != nil {
		return err
	}
	docs, err := s.Store.CustomerDocuments(r.Context(), s.Store.Pool, ws.ID, c.ID)
	if err != nil {
		return err
	}
	evs, err := s.Store.CustomerEvents(r.Context(), s.Store.Pool, ws.ID, c.ID)
	if err != nil {
		return err
	}
	if evs == nil {
		evs = []store.Event{}
	}
	// Newest first for display.
	for i, j := 0, len(evs)-1; i < j; i, j = i+1, j-1 {
		evs[i], evs[j] = evs[j], evs[i]
	}
	httpx.JSON(w, 200, map[string]any{"customer": c, "documents": docs, "events": evs})
	return nil
}

func (s *Server) exportCustomer(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "customer")
	if err != nil {
		return err
	}
	ws := currentWS(r)
	// The evidence a hold keeps after an erasure links the erased customer's
	// decisions to their name and values: only admins read it.
	showHeld := store.RoleAtLeast(currentRole(r), "admin")
	exp, err := s.Consent.ExportCustomerFor(r.Context(), consent.Scope{Workspace: ws, Mode: store.Live}, id, showHeld)
	if err != nil {
		return err
	}
	if err := s.audit(r, s.Store.Pool, "customer.exported", exp.Customer.ID.String(), map[string]any{"mode": exp.Mode}); err != nil {
		return err
	}
	if n := exp.HeldShown(); n > 0 {
		if err := s.audit(r, s.Store.Pool, "evidence.read", exp.Customer.ID.String(), map[string]any{"mode": exp.Mode, "held": n,
			"through": "export"}); err != nil {
			return err
		}
	}
	w.Header().Set("Content-Disposition", `attachment; filename="openconsentry-`+ws.Slug+`-`+exp.Customer.ID.String()+`.json"`)
	httpx.JSON(w, 200, exp)
	return nil
}

func (s *Server) eraseCustomer(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "customer")
	if err != nil {
		return err
	}
	var b struct {
		Confirm string `json:"confirm"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	if b.Confirm != "erase" {
		return apperr.Invalid(`send {"confirm":"erase"} to erase this customer's personal data`)
	}
	if err := s.tx(r, func(tx pgx.Tx) error {
		return s.Consent.EraseTx(r.Context(), tx, consent.Scope{Workspace: currentWS(r)}, id, userID(r), "panel")
	}); err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"erased": true})
	return nil
}

func (s *Server) listEvents(w http.ResponseWriter, r *http.Request) error {
	mode, err := modeParam(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	f := store.EventFilter{Mode: mode, Action: q.Get("action"), Limit: httpx.QueryInt(r, "limit", 50)}
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return apperr.Invalid("before must be a sequence number")
		}
		f.BeforeSeq = n
	}
	if v := q.Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 3650 {
			return apperr.Invalid("days must be a number from 1 to 3650")
		}
		since := time.Now().Add(-time.Duration(n) * 24 * time.Hour)
		f.Since = &since
	}
	for name, dst := range map[string]**uuid.UUID{"document": &f.DocumentID, "customer": &f.CustomerID} {
		if v := q.Get(name); v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				return apperr.Invalid("%s must be an id", name)
			}
			*dst = &id
		}
	}
	switch f.Action {
	case "", "accepted", "declined", "withdrawn":
	default:
		return apperr.Invalid("unknown action")
	}
	evs, err := s.Store.ListEvents(r.Context(), s.Store.Pool, currentWS(r).ID, f)
	if err != nil {
		return err
	}
	if evs == nil {
		evs = []store.Event{}
	}
	httpx.JSON(w, 200, map[string]any{"events": evs})
	return nil
}

func (s *Server) getEvent(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "event")
	if err != nil {
		return err
	}
	e, err := s.Store.EventByID(r.Context(), s.Store.Pool, currentWS(r).ID, id)
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, e)
	return nil
}

func (s *Server) verifyChain(w http.ResponseWriter, r *http.Request) error {
	mode, err := modeParam(r)
	if err != nil {
		return err
	}
	rep, err := s.Store.VerifyChain(r.Context(), currentWS(r).ID, mode)
	if err != nil {
		return err
	}
	if !rep.OK {
		s.Log.ErrorContext(r.Context(), "evidence chain verification failed", "event", "evidence.chain_broken",
			"workspace", currentWS(r).Slug, "mode", string(mode), "first_bad_seq", rep.FirstBad)
	}
	httpx.JSON(w, 200, rep)
	return nil
}

// ---- keys ----

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request) error {
	ks, err := s.Store.ListAPIKeys(r.Context(), s.Store.Pool, currentWS(r).ID)
	if err != nil {
		return err
	}
	if ks == nil {
		ks = []store.APIKey{}
	}
	if _, isToken := currentToken(r); isToken {
		for i := range ks {
			ks[i].CreatedBy = nil // people's ids are not for tokens
		}
	}
	httpx.JSON(w, 200, map[string]any{"keys": ks})
	return nil
}

func (s *Server) createKey(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Name    string     `json:"name"`
		Mode    store.Mode `json:"mode"`
		Purpose string     `json:"purpose"`
		// Kept raw: an explicit null must not pass for "left out", which
		// would make a full key.
		Scopes json.RawMessage `json:"scopes"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	if !b.Mode.Valid() {
		return apperr.Invalid("mode must be live or test")
	}
	var scopes []string
	if b.Scopes != nil {
		if err := json.Unmarshal(b.Scopes, &scopes); err != nil || len(scopes) == 0 {
			return apperr.Invalid("scopes must list at least one scope").With("field", "scopes")
		}
	}
	// An import key writes decisions into the evidence chain; only a person
	// in the panel may create one.
	if _, isToken := currentToken(r); isToken && b.Purpose == store.KeyImport {
		return errCookieOnly("creating an import key")
	}
	secret, prefix := auth.NewAPIKey(string(b.Mode))
	var k store.APIKey
	err := s.tx(r, func(tx pgx.Tx) error {
		if err := s.mintQuota(w, r, tx); err != nil {
			return err
		}
		var err error
		if k, err = s.Store.CreateAPIKey(r.Context(), tx, currentWS(r).ID, b.Mode, b.Name, b.Purpose, scopes, prefix, auth.HashToken(secret), actorRef(r)); err != nil {
			return err
		}
		d := map[string]any{"name": k.Name, "mode": k.Mode, "purpose": k.Purpose}
		if k.Scopes != nil {
			d["scopes"] = k.Scopes
		}
		return s.audit(r, tx, "api_key.created", k.Prefix, d)
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"key": k, "secret": secret})
	return nil
}

func (s *Server) revokeKey(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "api key")
	if err != nil {
		return err
	}
	err = s.tx(r, func(tx pgx.Tx) error {
		if err := s.Store.RevokeAPIKey(r.Context(), tx, currentWS(r).ID, id); err != nil {
			return err
		}
		return s.audit(r, tx, "api_key.revoked", id.String(), nil)
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ---- members ----

func (s *Server) listMembers(w http.ResponseWriter, r *http.Request) error {
	ms, err := s.Store.ListMembers(r.Context(), s.Store.Pool, currentWS(r).ID)
	if err != nil {
		return err
	}
	if ms == nil {
		ms = []store.Member{}
	}
	httpx.JSON(w, 200, map[string]any{"members": ms, "role": currentRole(r), "local_auth": s.Cfg.LocalAuth, "oidc": s.OIDC != nil})
	return nil
}

func (s *Server) addMember(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Email string `json:"email"`
		Name  string `json:"name"`
		Role  string `json:"role"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	if !store.ValidRole(b.Role) {
		return apperr.Invalid("role must be viewer, editor, publisher or admin")
	}
	ws := currentWS(r)
	var link string
	var u store.User
	err := s.tx(r, func(tx pgx.Tx) error {
		var err error
		u, err = s.Store.UserByEmail(r.Context(), tx, b.Email)
		created := false
		if apperr.Is(err, "not_found") {
			u, err = s.Store.CreateUser(r.Context(), tx, b.Email, b.Name, "", false)
			created = true
			if err == nil && !currentUser(r).IsSuperadmin {
				err = s.Store.SetInvitedBy(r.Context(), tx, u.ID, ws.ID)
			}
		} else if err == nil {
			// Decide on the locked, current state of an existing account.
			u, err = s.Store.LockUser(r.Context(), tx, u.ID)
		}
		if err != nil {
			return err
		}
		existing, err := s.Store.MemberRole(r.Context(), tx, ws.ID, u.ID)
		if err != nil {
			return err
		}
		if existing != "" {
			return apperr.Conflict("already_member", "%s is already a member", u.Email)
		}
		// An account whose password came from another workspace admin's link must be
		// re-secured before it joins a second workspace.
		if !created && u.PasswordViaWorkspace && !currentUser(r).IsSuperadmin {
			return apperr.Conflict("needs_instance_admin", "ask an instance administrator to add %s", u.Email)
		}
		if err := s.Store.SetMember(r.Context(), tx, ws.ID, u.ID, b.Role); err != nil {
			return err
		}
		// Issue the fresh link only after every change that revokes links.
		if !created && u.PasswordViaWorkspace {
			if link, err = s.resetWorkspacePassword(r, tx, u); err != nil {
				return err
			}
		}
		pending := !u.HasPassword && !u.SSO && u.DisabledAt == nil
		switch {
		case created && pending:
			scope := "workspace"
			if currentUser(r).IsSuperadmin {
				scope = "instance"
			}
			if link, err = s.passwordLink(r, tx, u, "setup", scope); err != nil {
				return err
			}
		case !created && pending && currentUser(r).IsSuperadmin:
			// SetMember voided any workspace-issued invite; hand over a fresh one.
			if link, err = s.passwordLink(r, tx, u, "setup", "instance"); err != nil {
				return err
			}
		}
		return s.audit(r, tx, "member.added", u.Email, map[string]any{"role": b.Role, "created": created, "user_id": u.ID.String()})
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"user": u, "role": b.Role, "password_link": link})
	return nil
}

func (s *Server) updateMember(w http.ResponseWriter, r *http.Request) error {
	uid, err := pathUUID(r, "user", "member")
	if err != nil {
		return err
	}
	var b struct {
		Role string `json:"role"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	if !store.ValidRole(b.Role) {
		return apperr.Invalid("role must be viewer, editor, publisher or admin")
	}
	ws := currentWS(r)
	err = s.tx(r, func(tx pgx.Tx) error {
		if err := s.Store.LockWorkspace(r.Context(), tx, ws.ID); err != nil {
			return err
		}
		cur, err := s.Store.MemberRole(r.Context(), tx, ws.ID, uid)
		if err != nil {
			return err
		}
		if cur == "" {
			return apperr.NotFound("member")
		}
		if cur == "admin" && b.Role != "admin" {
			if n, err := s.Store.CountAdmins(r.Context(), tx, ws.ID); err != nil {
				return err
			} else if n <= 1 {
				return apperr.Conflict("last_admin", "a workspace needs at least one admin")
			}
		}
		if err := s.Store.SetMember(r.Context(), tx, ws.ID, uid, b.Role); err != nil {
			return err
		}
		u, err := s.Store.UserByID(r.Context(), tx, uid)
		if err != nil {
			return err
		}
		return s.audit(r, tx, "member.role_changed", u.Email, map[string]any{"from": cur, "to": b.Role})
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) removeMember(w http.ResponseWriter, r *http.Request) error {
	uid, err := pathUUID(r, "user", "member")
	if err != nil {
		return err
	}
	ws := currentWS(r)
	err = s.tx(r, func(tx pgx.Tx) error {
		if err := s.Store.LockWorkspace(r.Context(), tx, ws.ID); err != nil {
			return err
		}
		cur, err := s.Store.MemberRole(r.Context(), tx, ws.ID, uid)
		if err != nil {
			return err
		}
		if cur == "" {
			return apperr.NotFound("member")
		}
		if cur == "admin" {
			if n, err := s.Store.CountAdmins(r.Context(), tx, ws.ID); err != nil {
				return err
			} else if n <= 1 {
				return apperr.Conflict("last_admin", "a workspace needs at least one admin")
			}
		}
		// Lock the account before deleting its links, in the same order as setup.
		u, err := s.Store.LockUser(r.Context(), tx, uid)
		if err != nil {
			return err
		}
		if err := s.Store.RemoveMember(r.Context(), tx, ws.ID, uid); err != nil {
			return err
		}
		return s.audit(r, tx, "member.removed", u.Email, nil)
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
	return nil
}

// memberPasswordLink lets a workspace admin re-issue a setup link for a member who has never signed in.
func (s *Server) memberPasswordLink(w http.ResponseWriter, r *http.Request) error {
	uid, err := pathUUID(r, "user", "member")
	if err != nil {
		return err
	}
	if !s.Cfg.LocalAuth {
		return apperr.Conflict("local_auth_disabled", "password sign-in is disabled")
	}
	ws := currentWS(r)
	var link string
	err = s.tx(r, func(tx pgx.Tx) error {
		role, err := s.Store.MemberRole(r.Context(), tx, ws.ID, uid)
		if err != nil {
			return err
		}
		if role == "" {
			return apperr.NotFound("member")
		}
		u, err := s.Store.LockUser(r.Context(), tx, uid)
		if err != nil {
			return err
		}
		// Only for pending accounts this workspace invited and that exist solely for
		// it. Anything else (accounts an instance admin created, other memberships,
		// instance administrators, SSO, any past sign-in) is an instance-admin action,
		// so a workspace admin cannot take over an account that is not theirs.
		n, err := s.Store.MembershipCount(r.Context(), tx, u.ID)
		if err != nil {
			return err
		}
		invitedHere := u.InvitedByWorkspace != nil && *u.InvitedByWorkspace == ws.ID
		if !invitedHere || u.HasPassword || u.LastLoginAt != nil || u.SSO || u.IsSuperadmin || u.DisabledAt != nil || n != 1 {
			return apperr.Forbidden("ask an instance administrator to send this person a sign-in link")
		}
		if link, err = s.passwordLink(r, tx, u, "setup", "workspace"); err != nil {
			return err
		}
		return s.audit(r, tx, "member.password_link", u.Email, nil)
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"password_link": link})
	return nil
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) error {
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	es, err := s.Store.ListAudit(r.Context(), s.Store.Pool, currentWS(r).ID, before, 50)
	if err != nil {
		return err
	}
	if es == nil {
		es = []store.AuditEntry{}
	}
	if _, isToken := currentToken(r); isToken {
		for i := range es {
			redactAudit(&es[i])
		}
	}
	httpx.JSON(w, 200, map[string]any{"entries": es})
	return nil
}

// membersCreatedBy lists accounts that a member created in this workspace, so the
// remaining admins can review them when that member leaves or loses admin rights.
func (s *Server) membersCreatedBy(w http.ResponseWriter, r *http.Request) error {
	uid, err := pathUUID(r, "user", "member")
	if err != nil {
		return err
	}
	us, err := s.Store.AccountsCreatedBy(r.Context(), s.Store.Pool, currentWS(r).ID, uid)
	if err != nil {
		return err
	}
	if us == nil {
		us = []store.CreatedAccount{}
	}
	// Secret keys are shown once, to whoever created them; a departing admin
	// may still hold them. Remaining admins decide whether to rotate.
	keys, err := s.Store.ActiveAPIKeysCreatedBy(r.Context(), s.Store.Pool, currentWS(r).ID, uid)
	if err != nil {
		return err
	}
	if keys == nil {
		keys = []store.APIKey{}
	}
	// Management tokens survive their creator; offer them for review too.
	tokens, err := s.Store.ActiveMgmtTokensCreatedBy(r.Context(), s.Store.Pool, currentWS(r).ID, uid)
	if err != nil {
		return err
	}
	if tokens == nil {
		tokens = []store.MgmtToken{}
	}
	httpx.JSON(w, 200, map[string]any{"accounts": us, "keys": keys, "tokens": tokens})
	return nil
}
