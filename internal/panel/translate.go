package panel

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/htmlsafe"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/obs"
	"github.com/kodbrew/openconsentry/internal/store"
	"github.com/kodbrew/openconsentry/internal/translate"
)

// Machine translation limits.
const (
	maxTranslateHTML  = 200 << 10 // bytes of HTML per request
	maxTranslateTitle = 300       // the document title limit
	translateTimeout  = 2 * time.Minute
	translatePerSpan  = 30 // requests per workspace per translateSpan
	translateSpan     = 10 * time.Minute
)

func errTranslationDisabled() error {
	return apperr.New(http.StatusForbidden, "translation_disabled",
		"machine translation is not allowed in this workspace; an instance administrator can turn it on")
}

// translateDocument translates the posted title and HTML of a document from
// one workspace language into another. It saves nothing: the editor puts the
// answer into the draft, where a person reads it before it is saved.
func (s *Server) translateDocument(w http.ResponseWriter, r *http.Request) error {
	id, err := pathUUID(r, "id", "document")
	if err != nil {
		return err
	}
	var b struct {
		From     string `json:"from"`
		To       string `json:"to"`
		Provider string `json:"provider"`
		Title    string `json:"title"`
		HTML     string `json:"html"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	if len(s.Translator.Names()) == 0 {
		return apperr.Conflict("translation_not_configured", "no machine translation provider is configured on this server")
	}
	if !s.Translator.Has(b.Provider) {
		return apperr.Conflict("translation_not_configured", "this translation provider is not configured on this server")
	}
	ws := currentWS(r)
	if !ws.AITranslation {
		return errTranslationDisabled()
	}
	if len(b.HTML) > maxTranslateHTML || len(b.Title) > maxTranslateTitle*4 {
		return apperr.New(http.StatusRequestEntityTooLarge, "translation_too_large",
			"the text is too long to translate at once (at most %d KB of HTML)", maxTranslateHTML>>10)
	}
	from, to := strings.ToLower(strings.TrimSpace(b.From)), strings.ToLower(strings.TrimSpace(b.To))
	if !slices.Contains(ws.Languages, from) || !slices.Contains(ws.Languages, to) {
		return apperr.Invalid("from and to must be languages of this workspace")
	}
	if from == to {
		return apperr.Invalid("from and to must be different languages")
	}
	// Only the safe subset of the document goes out, the same one a draft keeps.
	in := htmlsafe.Sanitize(b.HTML)
	title := strings.TrimSpace(b.Title)
	if title == "" && htmlsafe.IsBlank(in) {
		return apperr.Invalid("there is no text to translate")
	}

	var doc store.Document
	err = s.tx(r, func(tx pgx.Tx) error {
		on, err := s.Store.LockWorkspaceAITranslation(r.Context(), tx, ws.ID)
		if err != nil {
			return err
		}
		if !on {
			return errTranslationDisabled()
		}
		doc, err = s.Store.DocumentByID(r.Context(), tx, ws.ID, id)
		return err
	})
	if err != nil {
		return err
	}
	if !s.translateBudget.take(ws.ID.String()) {
		return apperr.New(http.StatusTooManyRequests, "rate_limited", "too many translations in this workspace; try again in a few minutes")
	}

	// A long document can take a while; the server's write timeout is shorter.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(translateTimeout + 15*time.Second))
	ctx, cancel := context.WithTimeout(r.Context(), translateTimeout)
	defer cancel()
	start := time.Now()
	res, terr := s.Translator.Translate(ctx, b.Provider, translate.Request{From: from, To: to, Title: title, HTML: in})
	elapsed := time.Since(start).Milliseconds()

	var unsupported *translate.UnsupportedError
	if errors.As(terr, &unsupported) {
		// Refused before any text was sent.
		return apperr.New(http.StatusBadRequest, "translation_language_unsupported",
			"%s cannot translate this language pair", providerLabel(b.Provider)).With("language", unsupported.Language)
	}
	// The text may have left this server: record that, whether or not it
	// worked, even if the caller went away meanwhile and even if their rights
	// changed during the call, so the entry can't be skipped by cancelling the
	// request or by losing the role. Hence a plain transaction: the rights were
	// checked before anything was sent, and re-checking them here could only
	// lose the record.
	ar := r.WithContext(context.WithoutCancel(r.Context()))
	auditErr := s.Store.Tx(ar.Context(), func(tx pgx.Tx) error {
		return s.audit(ar, tx, "document.translated", doc.Key, map[string]any{
			"provider": b.Provider, "from": from, "to": to, "ok": terr == nil})
	})
	if terr != nil && r.Context().Err() != nil {
		return r.Context().Err()
	}
	if terr != nil {
		reason := translate.ReasonUnavailable
		status := 0
		var pe *translate.ProviderError
		if errors.As(terr, &pe) {
			reason, status = pe.Reason, pe.Status
		}
		s.Log.WarnContext(r.Context(), "translation failed", "event", "document.translate_failed",
			"provider", b.Provider, "reason", reason, "provider_status", status, "duration_ms", elapsed, obs.Err(terr))
		return apperr.New(http.StatusBadGateway, "translation_failed",
			"%s could not translate the text; try again later", providerLabel(b.Provider)).With("reason", reason)
	}
	if auditErr != nil {
		return auditErr
	}
	s.Log.InfoContext(r.Context(), "document translated", "event", "document.translated",
		"provider", b.Provider, "from", from, "to", to, "duration_ms", elapsed)
	outTitle := res.Title
	if len([]rune(outTitle)) > maxTranslateTitle {
		outTitle = string([]rune(outTitle)[:maxTranslateTitle])
	}
	httpx.JSON(w, 200, map[string]any{"title": outTitle, "html": htmlsafe.Sanitize(res.HTML)})
	return nil
}

func providerLabel(p string) string {
	switch p {
	case "deepl":
		return "DeepL"
	case "openai":
		return "OpenAI"
	}
	return "The provider"
}

// adminUpdateWorkspace changes instance-level workspace settings. Today that
// is only whether machine translation is allowed.
func (s *Server) adminUpdateWorkspace(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		AITranslation *bool `json:"ai_translation"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	if b.AITranslation == nil {
		return apperr.Invalid("ai_translation is required")
	}
	ws, err := s.Store.WorkspaceBySlug(r.Context(), s.Store.Pool, r.PathValue("ws"))
	if err != nil {
		return err
	}
	var out store.Workspace
	err = s.tx(r, func(tx pgx.Tx) error {
		var changed bool
		var err error
		if out, changed, err = s.Store.SetWorkspaceAITranslation(r.Context(), tx, ws.ID, *b.AITranslation); err != nil || !changed {
			return err
		}
		return s.Store.Audit(r.Context(), tx, &ws.ID, actorOf(r), "workspace.ai_translation_changed", ws.Slug,
			map[string]any{"enabled": *b.AITranslation})
	})
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"workspace": out})
	return nil
}
