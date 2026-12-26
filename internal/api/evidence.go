package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/store"
)

// listEvidence finds the stored evidence of a customer id, also after the
// customer was erased while a legal hold kept it: GET /v1/evidence?customer=.
// It reads event_evidence only; nothing is filled in again.
func (s *Server) listEvidence(w http.ResponseWriter, r *http.Request) error {
	sc := scopeFrom(r.Context())
	q := r.URL.Query()
	customer := q.Get("customer")
	if customer == "" {
		return apperr.Invalid("customer is required")
	}
	var before int64
	if b := q.Get("before"); b != "" {
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n < 1 {
			return apperr.Invalid("before must be the seq of an event")
		}
		before = n
	}
	limit := 50
	if l := q.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > store.MaxEvidencePage {
			return apperr.Invalid("limit must be 1-%d", store.MaxEvidencePage)
		}
		limit = n
	}
	evs, more, err := s.Store.CustomerEvidenceOf(r.Context(), s.Store.Pool, sc.Workspace.ID, sc.Mode, customer, before, limit)
	if err != nil {
		return err
	}
	if evs == nil {
		evs = []store.CustomerEvidence{}
	}
	var held []uuid.UUID
	for _, e := range evs {
		if e.CustomerErasedAt != nil {
			held = append(held, e.EventID)
		}
	}
	if err := s.auditHeldRead(r, "", len(held), "lookup", held); err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"evidence": evs, "has_more": more})
	return nil
}

// getEvidence returns the stored evidence of one decision by its event id,
// also after the customer was erased while a legal hold keeps it:
// GET /v1/evidence/{event_id}.
func (s *Server) getEvidence(w http.ResponseWriter, r *http.Request) error {
	sc := scopeFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("event_id"))
	if err != nil {
		return store.ErrEvidenceNotFound()
	}
	ev, err := s.Store.EvidenceOfEvent(r.Context(), s.Store.Pool, sc.Workspace.ID, sc.Mode, id)
	if err != nil {
		return err
	}
	if ev.CustomerErasedAt != nil {
		if err := s.auditHeldRead(r, "", 1, "event", []uuid.UUID{ev.EventID}); err != nil {
			return err
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, ev)
	return nil
}

// extendEvidence moves the legal hold of decisions' evidence later; it never
// shortens one: POST /v1/evidence/extend.
func (s *Server) extendEvidence(w http.ResponseWriter, r *http.Request) error {
	sc := scopeFrom(r.Context())
	var in struct {
		EventIDs    []uuid.UUID `json:"event_ids"`
		RetainUntil *time.Time  `json:"retain_until"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if in.RetainUntil == nil {
		return apperr.Invalid("retain_until is required")
	}
	until := in.RetainUntil.UTC().Truncate(time.Microsecond)
	var holds []store.EvidenceHold
	err := s.Store.Tx(r.Context(), func(tx pgx.Tx) error {
		var err error
		if holds, err = s.Store.ExtendEvidence(r.Context(), tx, sc.Workspace.ID, sc.Mode, in.EventIDs, until); err != nil {
			return err
		}
		return s.Store.Audit(r.Context(), tx, &sc.Workspace.ID, store.Actor{Via: store.ViaAPI}, "evidence.extended", "",
			map[string]any{"mode": sc.Mode, "api_key": sc.APIKeyID, "event_ids": in.EventIDs, "retain_until": until})
	})
	if err != nil {
		return err
	}
	s.Log.InfoContext(r.Context(), "evidence hold extended", "event", "evidence.extended", "workspace", sc.Workspace.Slug,
		"mode", string(sc.Mode), "count", len(holds))
	httpx.JSON(w, http.StatusOK, map[string]any{"evidence": holds})
	return nil
}

// auditHeldRead writes evidence.read when a request reads n rows of evidence
// that a hold keeps after the customer's erasure. target is the customer
// row's id when known; the customer id the caller sent is never stored.
func (s *Server) auditHeldRead(r *http.Request, target string, n int, through string, events []uuid.UUID) error {
	if n == 0 {
		return nil
	}
	sc := scopeFrom(r.Context())
	d := map[string]any{"mode": sc.Mode, "api_key": sc.APIKeyID, "held": n, "through": through}
	if events != nil {
		d["event_ids"] = events
	}
	return s.Store.Audit(r.Context(), s.Store.Pool, &sc.Workspace.ID, store.Actor{Via: store.ViaAPI}, "evidence.read", target, d)
}
