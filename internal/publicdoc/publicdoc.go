// Package publicdoc serves the public pages of documents whose public link is
// on: GET /doc/{workspace slug}/{document slug}, rendered on the server without
// JavaScript, and the static assets they use under /doc/assets/ ("assets" is
// reserved as a workspace slug).
//
// Every page that cannot be shown (an unknown workspace or document slug, a
// disabled page, an archived document or workspace, a version that is not in
// effect) answers with the same 404, so the page reveals nothing about why.
package publicdoc

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"html/template"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/obs"
	"github.com/kodbrew/openconsentry/internal/placeholder"
	"github.com/kodbrew/openconsentry/internal/store"
)

// Handler serves public document pages.
type Handler struct {
	Store *store.Store
	Log   *slog.Logger
	// PublicURL is the documents' link base, OC_PUBLIC_DOCS_URL or else
	// OC_PUBLIC_URL (config.DocsURL); when empty, links on the page use the
	// request's origin.
	PublicURL string
	Trusted   []netip.Prefix
}

// CSP is the Content-Security-Policy of the pages. There is no script at all;
// styles, fonts and the icon come from this server. Document HTML may hold no
// images (the sanitizer removes them), so images are limited to this server's
// own icon. Framing is allowed: the page has no actions.
const CSP = "default-src 'none'; style-src 'self'; font-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'"

// Routes registers the pages on mux.
func (h *Handler) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /doc/assets/{file}", serveAsset)
	mux.HandleFunc("GET /doc/{workspace}/{document}", h.page)
	// Anything else under /doc/ is the same 404 as an unknown document.
	mux.HandleFunc("/doc/", func(w http.ResponseWriter, r *http.Request) { h.notFound(w) })
}

var versionRe = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)

// pageHeaders sets the headers every public page carries, the 404 included.
func pageHeaders(w http.ResponseWriter) {
	hd := w.Header()
	hd.Set("Content-Type", "text/html; charset=utf-8")
	hd.Set("Content-Security-Policy", CSP)
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Referrer-Policy", "no-referrer")
	hd.Set("X-Robots-Tag", "noindex")
	// The server sets DENY for everything else; these pages may be framed.
	hd.Del("X-Frame-Options")
}

func (h *Handler) notFound(w http.ResponseWriter) {
	pageHeaders(w)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(notFoundPage)))
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write(notFoundPage)
}

func (h *Handler) page(w http.ResponseWriter, r *http.Request) {
	body, pinned, ok, err := h.render(r)
	if err != nil {
		h.Log.ErrorContext(r.Context(), "public document page failed", "event", "http.error", "http_route", r.Pattern, obs.Err(err))
		pageHeaders(w)
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !ok {
		h.notFound(w)
		return
	}
	pageHeaders(w)
	if pinned {
		w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=300")
	}
	sum := sha256.Sum256(body)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:16])+`"`)
	// ServeContent answers If-None-Match with 304 and HEAD without a body.
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}

// render builds the page. ok is false for every case that must look like an
// unknown document.
func (h *Handler) render(r *http.Request) (body []byte, pinned, ok bool, err error) {
	ctx := r.Context()
	wsSlug, docSlug := r.PathValue("workspace"), r.PathValue("document")
	if !store.ValidPublicSlug(wsSlug) || !store.ValidPublicSlug(docSlug) {
		return nil, false, false, nil
	}
	q := r.URL.Query()
	vParam, hasV := q.Get("v"), q.Has("v")
	if hasV && !versionRe.MatchString(vParam) {
		return nil, false, false, nil
	}
	ws, err := h.Store.WorkspaceBySlug(ctx, h.Store.Pool, wsSlug)
	if err != nil {
		return nil, false, false, ignoreNotFound(err)
	}
	if ws.ArchivedAt != nil {
		return nil, false, false, nil
	}
	d, err := h.Store.DocumentByPublicSlug(ctx, h.Store.Pool, ws.ID, docSlug)
	if err != nil {
		return nil, false, false, ignoreNotFound(err)
	}
	if !d.PublicEnabled || d.ArchivedAt != nil {
		return nil, false, false, nil
	}
	versions, err := h.Store.EffectiveVersions(ctx, h.Store.Pool, d.ID, h.Store.Now())
	if err != nil || len(versions) == 0 {
		return nil, false, false, err
	}
	shown := versions[0]
	if hasV {
		n, _ := strconv.Atoi(vParam)
		found := false
		for _, v := range versions {
			if v.Number == n {
				shown, found = v, true
			}
		}
		if !found {
			return nil, false, false, nil
		}
	}
	contents, err := h.Store.Contents(ctx, h.Store.Pool, shown.ID)
	if err != nil || len(contents) == 0 {
		return nil, false, false, err
	}
	langParam := strings.ToLower(q.Get("lang"))
	c, _ := store.PickContent(contents, langParam, ws.DefaultLanguage)
	base := httpx.PublicOrigin(h.PublicURL, r, h.Trusted) + store.PublicPath(ws.Slug, docSlug)
	data := buildPage(pageInput{
		base: base, pinned: hasV, explicitLang: langParam != "" && langParam == c.Language,
		doc: d, ws: ws, versions: versions, shown: shown, content: c, contents: contents,
	})
	var buf bytes.Buffer
	if err := pageTmpl.Execute(&buf, data); err != nil {
		return nil, false, false, err
	}
	return buf.Bytes(), hasV, true, nil
}

func ignoreNotFound(err error) error {
	if apperr.Is(err, "not_found") {
		return nil
	}
	return err
}

type langLink struct {
	Code, Name, Href string
	Active           bool
}

type historyItem struct {
	Version  int
	Date     string
	ISO      string
	Href     string
	Active   bool
	Current  bool
	Backdate bool
}

type pageData struct {
	Lang, Dir   string
	L           labels
	Title       string
	DocName     string
	ShowDocName bool
	Publisher   string
	Version     int
	Effective   string
	EffectiveAt string
	ISO         string
	IsCurrent   bool
	CurrentHref string
	Body        template.HTML
	Languages   []langLink
	History     []historyItem
	PrintURL    string
	CSS         string
	Icon        string
	SiteURL     string

	// Placeholders is true when the text has {{name}} placeholders, shown as [name] labels.
	Placeholders bool
}

type pageInput struct {
	base         string
	pinned       bool
	explicitLang bool
	doc          store.Document
	ws           store.Workspace
	versions     []store.Version
	shown        store.Version
	content      store.Content
	contents     []store.Content
}

// href builds a link to this page with the given version (0: current) and
// language ("" : the default).
func href(v int, lang string) string {
	q := url.Values{}
	if v > 0 {
		q.Set("v", strconv.Itoa(v))
	}
	if lang != "" {
		q.Set("lang", lang)
	}
	if len(q) == 0 {
		return "?"
	}
	return "?" + q.Encode()
}

func buildPage(in pageInput) pageData {
	lang := in.content.Language
	l := labelsFor(lang)
	keepLang := ""
	if in.explicitLang {
		keepLang = lang
	}
	pinnedV := 0
	if in.pinned {
		pinnedV = in.shown.Number
	}
	eff := in.shown.EffectiveAt.UTC()
	d := pageData{
		Lang: lang, Dir: dir(lang), L: l,
		Title: in.content.Title, DocName: in.doc.Name, ShowDocName: !strings.EqualFold(strings.TrimSpace(in.doc.Name), strings.TrimSpace(in.content.Title)),
		Publisher: in.ws.Name, Version: in.shown.Number,
		Effective: l.date(eff), EffectiveAt: eff.Format("2006-01-02 15:04") + " UTC", ISO: eff.Format(time.RFC3339),
		IsCurrent:   in.shown.ID == in.versions[0].ID,
		CurrentHref: href(0, keepLang),
		Body:        template.HTML(placeholder.Labels(in.shown.Placeholders, in.content.BodyHTML, lang)), // sanitized when saved; placeholders are [label] labels
		CSS:         assetPath("doc.css"), Icon: assetPath("mark.svg"),
		SiteURL:  siteURL,
		PrintURL: in.base + href(in.shown.Number, keepLang),
	}
	d.Placeholders = !in.shown.Placeholders.Empty()
	for _, c := range store.SortLanguages(languagesOf(in.contents), in.ws.DefaultLanguage) {
		d.Languages = append(d.Languages, langLink{Code: c, Name: languageName(c), Href: href(pinnedV, c), Active: c == lang})
	}
	for i, v := range in.versions {
		t := v.EffectiveAt.UTC()
		d.History = append(d.History, historyItem{
			Version: v.Number, Date: l.date(t), ISO: t.Format(time.RFC3339), Href: href(v.Number, keepLang),
			Active: v.ID == in.shown.ID, Current: i == 0,
		})
	}
	return d
}

func languagesOf(cs []store.Content) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Language)
	}
	return out
}

func dir(lang string) string {
	switch lang {
	case "ar", "fa", "he", "ur":
		return "rtl"
	}
	return "ltr"
}

//go:embed templates/*.html
var templateFS embed.FS

var pageTmpl = template.Must(template.New("page.html").ParseFS(templateFS, "templates/page.html"))

// notFoundPage is rendered once, when the assets are loaded (init in
// assets.go): every 404 is byte for byte the same.
var notFoundPage []byte

func renderNotFound() []byte {
	t := template.Must(template.New("notfound.html").ParseFS(templateFS, "templates/notfound.html"))
	var buf bytes.Buffer
	if err := t.Execute(&buf, map[string]string{"CSS": assetPath("doc.css"), "Icon": assetPath("mark.svg"),
		"SiteURL": siteURL}); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// siteURL is where "Powered by OpenConsentry" points.
const siteURL = "https://kodbrew.github.io/openconsentry/"
