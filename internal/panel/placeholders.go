package panel

import (
	"bytes"
	"encoding/json"
	"net/http"
	"time"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/htmlsafe"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/placeholder"
)

// PlaceholderPreviewPattern is the panel's preview of a text with its
// placeholders filled in with the declaration's example values. It is a
// panel route, not part of the management API: it takes the session cookie
// only, writes nothing and is not under APIPrefix.
const PlaceholderPreviewPattern = http.MethodPost + " /api/panel/workspaces/{ws}/placeholder-preview"

// Preview limits: requests per person per minute. The editor asks again a
// moment after each change, so this is generous for a person and small for a script.
const (
	previewPerMinute = 120
	previewSpan      = time.Minute
)

// placeholderPreview fills a text (the draft being edited, or a published
// version) with the example values of its declaration, through
// placeholder.Render, the only code that fills placeholders. The text is
// sanitized and checked exactly as a save would, so what the panel shows is
// what a render of the saved text gives. The answer also has each value as
// it was written into the text ("values", by name, unescaped), for the
// panel's list of examples. Nothing is stored.
//
// Errors are those of a save (400 placeholder_declaration_invalid, 422
// placeholder_malformed) and of Render: 400 placeholder_missing when a
// required placeholder has no example.
func (s *Server) placeholderPreview(w http.ResponseWriter, r *http.Request) error {
	if !s.previewBudget.take(currentUser(r).ID.String()) {
		return apperr.New(http.StatusTooManyRequests, "rate_limited", "too many previews; try again in a minute")
	}
	var b struct {
		Language     string                   `json:"language"`
		Title        string                   `json:"title"`
		BodyHTML     string                   `json:"body_html"`
		Placeholders *placeholder.Declaration `json:"placeholders"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	clean := htmlsafe.Sanitize(b.BodyHTML)
	if len(clean) > 2_000_000 {
		return apperr.Invalid("document text is too long")
	}
	decl := b.Placeholders
	if decl == nil || decl.Empty() {
		// No placeholders: the text is shown as it is saved.
		httpx.JSON(w, 200, map[string]any{"body_html": clean, "values": map[string]string{}})
		return nil
	}
	if err := decl.Normalize(); err != nil {
		return err
	}
	if err := decl.CheckLabelLanguages(currentWS(r).Languages); err != nil {
		return err
	}
	if _, err := placeholder.Check(decl, b.Language, b.Title, clean); err != nil {
		return err
	}
	values, err := exampleValues(decl)
	if err != nil {
		return err
	}
	out, err := placeholder.Render([]byte(clean), decl, values, b.Language)
	if err != nil {
		return err
	}
	// Each value as Render wrote it into the text (before escaping), so the
	// panel can list them without formatting anything itself.
	formatted, err := placeholder.Formatted(decl, values, b.Language)
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"body_html": string(out.HTML), "values": formatted})
	return nil
}

// exampleValues is the values object made of each placeholder's example;
// a placeholder without one is left out (Render reports a required one).
func exampleValues(d *placeholder.Declaration) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	n := 0
	for _, it := range d.Items {
		if len(it.Example) == 0 {
			continue
		}
		if n > 0 {
			buf.WriteByte(',')
		}
		k, err := json.Marshal(it.Name)
		if err != nil {
			return nil, err
		}
		buf.Write(k)
		buf.WriteByte(':')
		buf.Write(it.Example)
		n++
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// panelOnly refuses a management token on a panel route: those routes take
// the session cookie only.
func (s *Server) panelOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := bearerToken(r); ok {
			httpx.Error(w, r, s.Log, apperr.New(http.StatusUnauthorized, "wrong_credential",
				"management tokens work only under %s", APIPrefix))
			return
		}
		h.ServeHTTP(w, r)
	})
}
