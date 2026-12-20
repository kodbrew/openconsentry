package server_test

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kodbrew/openconsentry/internal/config"
	"github.com/kodbrew/openconsentry/internal/publicdoc"
	"github.com/kodbrew/openconsentry/internal/store"
)

type page struct {
	status int
	header http.Header
	body   string
}

func fetch(t *testing.T, method, url string, headers map[string]string) page {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return page{resp.StatusCode, resp.Header, string(b)}
}

// setLink turns a document's public link on or off and returns its public_url.
func (s *shop) setLink(d store.Document, on bool) *string {
	s.t.Helper()
	var out store.Document
	s.admin.must("PUT", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/public-link", map[string]any{"enabled": on}, &out)
	return out.PublicURL
}

// setSlug changes a document's public slug and returns the answer.
func (s *shop) setSlug(d store.Document, slug string) (int, map[string]any) {
	s.t.Helper()
	return s.admin.do("PUT", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/public-link", map[string]any{"slug": slug}, nil)
}

func (s *shop) panelDoc(d store.Document) store.Document {
	s.t.Helper()
	var out struct {
		Document store.Document `json:"document"`
	}
	s.admin.must("GET", "/api/v1/workspaces/shop/documents/"+d.ID.String(), nil, &out)
	return out.Document
}

func TestPublicPage(t *testing.T) {
	s := newShop(t, nil)
	d := s.doc("terms", "Kullanım Koşulları", "contract")
	s.publish(d, map[string][2]string{"tr": {"Kullanım Koşulları", "<p>Birinci sürüm.</p>"}, "en": {"Terms of Use", "<p>First version.</p>"}}, nil)
	s.publish(d, map[string][2]string{"tr": {"Kullanım Koşulları", "<p>İkinci sürüm <a href=\"https://example.com/x\">bağlantı</a>.</p>"}}, nil)
	future := time.Now().Add(48 * time.Hour)
	s.publish(d, map[string][2]string{"tr": {"Kullanım Koşulları", "<p>Üçüncü sürüm, ileride.</p>"}}, &future)

	if s.panelDoc(d).PublicURL != nil {
		t.Fatal("the public link must be off by default")
	}
	// Turned on, the slug comes from the key, under the workspace's slug.
	u := s.setLink(d, true)
	if u == nil || *u != s.e.srv.URL+"/doc/shop/terms" {
		t.Fatalf("public_url: %v", u)
	}
	if pd := s.panelDoc(d); !pd.PublicEnabled || pd.PublicSlug == nil || *pd.PublicSlug != "terms" {
		t.Fatalf("panel document: %+v", pd)
	}
	if again := s.setLink(d, true); *again != *u {
		t.Fatalf("turning an enabled link on again changed it: %s -> %s", *u, *again)
	}
	if n := auditCount(t, s.e, "document.public_link_enabled"); n != 1 {
		t.Fatalf("enabled audited %d times", n)
	}

	// The current version: the latest one in effect, not the scheduled one.
	p := fetch(t, "GET", *u, nil)
	if p.status != 200 || !strings.Contains(p.body, "İkinci sürüm") || strings.Contains(p.body, "Üçüncü") {
		t.Fatalf("current page: %d %s", p.status, p.body)
	}
	for _, want := range []string{"Örnek Mağaza", "Powered by OpenConsentry", `href="https://kodbrew.github.io/openconsentry/"`, "Sürüm geçmişi", `href="?v=2"`, `href="?v=1"`} {
		if !strings.Contains(p.body, want) {
			t.Fatalf("page lacks %q", want)
		}
	}
	if strings.Contains(p.body, "?v=3") || strings.Contains(p.body, "<script") {
		t.Fatal("the page links a scheduled version or carries a script")
	}
	// Version 2 has Turkish only, so there is no language switch.
	if strings.Contains(p.body, `class="langs"`) {
		t.Fatal("language switch on a version with one language")
	}
	if got := p.header.Get("Content-Security-Policy"); got != publicdoc.CSP ||
		!strings.Contains(got, "default-src 'none'") || strings.Contains(got, "frame-ancestors") {
		t.Fatalf("CSP: %q", got)
	}
	for k, want := range map[string]string{"X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer",
		"X-Robots-Tag": "noindex", "Cache-Control": "public, max-age=300", "X-Frame-Options": "",
		"Content-Type": "text/html; charset=utf-8"} {
		if got := p.header.Get(k); got != want {
			t.Fatalf("%s: %q, want %q", k, got, want)
		}
	}
	etag := p.header.Get("ETag")
	if !regexp.MustCompile(`^"[0-9a-f]{32}"$`).MatchString(etag) {
		t.Fatalf("strong ETag: %q", etag)
	}
	if nm := fetch(t, "GET", *u, map[string]string{"If-None-Match": etag}); nm.status != 304 || nm.body != "" {
		t.Fatalf("If-None-Match: %d", nm.status)
	}
	head := fetch(t, "HEAD", *u, nil)
	if head.status != 200 || head.body != "" || head.header.Get("ETag") != etag || head.header.Get("Content-Length") == "" ||
		head.header.Get("Content-Security-Policy") != publicdoc.CSP {
		t.Fatalf("HEAD: %d %v", head.status, head.header)
	}

	// A version-pinned address is cached for a day and says it is not current.
	v1 := fetch(t, "GET", *u+"?v=1", nil)
	if v1.status != 200 || !strings.Contains(v1.body, "Birinci sürüm") || !strings.Contains(v1.body, "önceki bir sürümünü") ||
		v1.header.Get("Cache-Control") != "public, max-age=86400, immutable" || v1.header.Get("ETag") == "" {
		t.Fatalf("pinned v1: %d %v", v1.status, v1.header)
	}
	if v2 := fetch(t, "GET", *u+"?v=2", nil); v2.status != 200 || v2.header.Get("ETag") != etag {
		t.Fatalf("pinned current version: %d %q", v2.status, v2.header.Get("ETag"))
	}
	// Version 1 has both languages: a switch, and English on request.
	if !strings.Contains(v1.body, `class="langs"`) || !strings.Contains(v1.body, `href="?lang=en&amp;v=1"`) {
		t.Fatalf("language switch on v1: %s", v1.body)
	}
	en := fetch(t, "GET", *u+"?v=1&lang=en", nil)
	if en.status != 200 || !strings.Contains(en.body, "First version.") || !strings.Contains(en.body, `<html lang="en"`) ||
		!strings.Contains(en.body, "Version history") {
		t.Fatalf("English v1: %d", en.status)
	}
	// A language the version does not have falls back to the default.
	if de := fetch(t, "GET", *u+"?v=1&lang=de", nil); de.status != 200 || !strings.Contains(de.body, "Birinci sürüm") {
		t.Fatalf("unknown language: %d", de.status)
	}
	// Scheduled, missing and malformed versions are the 404.
	unknown := fetch(t, "GET", s.e.srv.URL+"/doc/shop/nothing-here", nil)
	if unknown.status != 404 || unknown.header.Get("Cache-Control") != "no-store" || unknown.header.Get("Content-Security-Policy") != publicdoc.CSP {
		t.Fatalf("unknown slug: %d %v", unknown.status, unknown.header)
	}
	// The 404 is styled like the pages: it names the same stylesheet.
	if css := regexp.MustCompile(`href="(/doc/assets/[0-9a-f]{16}\.css)"`).FindStringSubmatch(unknown.body); css == nil ||
		!strings.Contains(p.body, css[1]) {
		t.Fatalf("404 stylesheet: %s", unknown.body)
	}
	same404 := func(what string, p page) {
		t.Helper()
		if p.status != 404 || p.body != unknown.body {
			t.Fatalf("%s: %d, same body %v", what, p.status, p.body == unknown.body)
		}
		for _, h := range []string{"Content-Type", "Content-Security-Policy", "Cache-Control", "Content-Length", "X-Robots-Tag", "ETag"} {
			if p.header.Get(h) != unknown.header.Get(h) {
				t.Fatalf("%s: header %s %q differs from %q", what, h, p.header.Get(h), unknown.header.Get(h))
			}
		}
	}
	for _, q := range []string{"?v=3", "?v=9", "?v=0", "?v=01", "?v=abc", "?v=", "?v=-1"} {
		same404("version "+q, fetch(t, "GET", *u+q, nil))
	}
	same404("unknown workspace", fetch(t, "GET", s.e.srv.URL+"/doc/nobody/terms", nil))
	same404("malformed slug", fetch(t, "GET", s.e.srv.URL+"/doc/shop/Terms", nil))
	same404("workspace only", fetch(t, "GET", s.e.srv.URL+"/doc/shop", nil))
	same404("nested path", fetch(t, "GET", *u+"/x", nil))
	if h := fetch(t, "HEAD", s.e.srv.URL+"/doc/shop/nothing-here", nil); h.status != 404 || h.body != "" {
		t.Fatalf("HEAD 404: %d", h.status)
	}

	// A new slug: the old address is the 404 at once, with no redirect.
	if st, g := s.setSlug(d, "kullanim-kosullari"); st != 200 || g["public_url"] != s.e.srv.URL+"/doc/shop/kullanim-kosullari" {
		t.Fatalf("new slug: %d %v", st, g)
	}
	moved := s.e.srv.URL + "/doc/shop/kullanim-kosullari"
	same404("old link after a slug change", fetch(t, "GET", *u, nil))
	same404("old pinned link after a slug change", fetch(t, "GET", *u+"?v=1", nil))
	if p := fetch(t, "GET", moved, nil); p.status != 200 {
		t.Fatalf("new link: %d", p.status)
	}
	for _, bad := range []string{"", "Kosullar", "-terms", "terms-", "a b", "kurallar_1", strings.Repeat("a", 41)} {
		if st, g := s.setSlug(d, bad); st != 400 || errCode(g) != "invalid_request" {
			t.Fatalf("slug %q: %d %v", bad, st, g)
		}
	}
	// Unique within the workspace.
	privacy := s.doc("privacy", "Gizlilik", "notice")
	s.publish(privacy, trTerms, nil)
	s.setLink(privacy, true)
	if st, g := s.setSlug(privacy, "kullanim-kosullari"); st != 409 || errCode(g) != "slug_taken" {
		t.Fatalf("a taken slug: %d %v", st, g)
	}
	// Saving the same slug again changes nothing and is not audited.
	if st, _ := s.setSlug(d, "kullanim-kosullari"); st != 200 {
		t.Fatalf("same slug: %d", st)
	}

	// Archived: the 404; restored: back. An archived document cannot be turned on.
	s.admin.must("POST", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/archive", nil, nil)
	same404("archived document", fetch(t, "GET", moved, nil))
	s.admin.must("POST", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/restore", nil, nil)
	if p := fetch(t, "GET", moved, nil); p.status != 200 {
		t.Fatalf("restored: %d", p.status)
	}

	// Off: the 404, and public_url is null. The slug is kept for the next time.
	if off := s.setLink(d, false); off != nil {
		t.Fatalf("public_url after off: %v", *off)
	}
	same404("disabled link", fetch(t, "GET", moved, nil))
	if pd := s.panelDoc(d); pd.PublicURL != nil || pd.PublicEnabled || pd.PublicSlug == nil || *pd.PublicSlug != "kullanim-kosullari" {
		t.Fatalf("after off: %+v", pd)
	}
	s.admin.must("POST", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/archive", nil, nil)
	if st, g := s.admin.do("PUT", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/public-link", map[string]any{"enabled": true}, nil); st != 409 ||
		errCode(g) != "document_archived" {
		t.Fatalf("turning on an archived document: %d %v", st, g)
	}
	s.admin.must("POST", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/restore", nil, nil)
	if on := s.setLink(d, true); on == nil || *on != moved {
		t.Fatalf("on again: %v", on)
	}
	if st, _ := s.admin.do("PUT", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/public-link", map[string]any{}, nil); st != 400 {
		t.Fatalf("an empty change: %d", st)
	}
	for action, want := range map[string]int{"document.public_link_enabled": 3, "document.public_slug_changed": 1, "document.public_link_disabled": 1} {
		if n := auditCount(t, s.e, action); n != want {
			t.Fatalf("%s audited %d times", action, n)
		}
	}

	// A document with no version in effect yet is the 404 too. Its default
	// slug avoids one that is taken: "draft_only" and "draft-only" both make "draft-only".
	draftOnly := s.doc("draft-only", "Draft only", "notice")
	du := s.setLink(draftOnly, true)
	same404("no version in effect", fetch(t, "GET", *du, nil))
	other := s.doc("draft_only", "Draft only 2", "notice")
	if ou := s.setLink(other, true); ou == nil || *ou != s.e.srv.URL+"/doc/shop/draft-only-2" {
		t.Fatalf("default slug next to a taken one: %v", ou)
	}

	// So is every page of an archived workspace.
	live := s.panelDoc(d).PublicURL
	s.admin.must("POST", "/api/v1/workspaces/shop/archive", map[string]any{"archived": true}, nil)
	same404("archived workspace", fetch(t, "GET", *live, nil))
}

func TestPublicLinkRolesAndAssets(t *testing.T) {
	s := newShop(t, nil)
	d := s.doc("terms", "Terms", "contract")
	s.publish(d, trTerms, nil)
	ed := s.member("ed@example.com", "editor")
	if st, _ := ed.do("PUT", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/public-link", map[string]any{"enabled": true}, nil); st != 403 {
		t.Fatalf("editor turned the link on: %d", st)
	}
	pub := s.member("pub@example.com", "publisher")
	pub.must("PUT", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/public-link", map[string]any{"enabled": true}, nil)
	if st, _ := ed.do("PUT", "/api/v1/workspaces/shop/documents/"+d.ID.String()+"/public-link", map[string]any{"slug": "other"}, nil); st != 403 {
		t.Fatalf("editor changed the slug: %d", st)
	}

	// "assets" is the files' path, so no workspace may have it as its slug.
	if st, g := s.admin.do("POST", "/api/v1/workspaces", map[string]any{"slug": "assets", "name": "Assets"}, nil); st != 400 ||
		errCode(g) != "invalid_request" {
		t.Fatalf("workspace slug assets: %d %v", st, g)
	}

	// The stylesheet and fonts are served from here, cached for good.
	p := fetch(t, "GET", *s.panelDoc(d).PublicURL, nil)
	css := regexp.MustCompile(`href="(/doc/assets/[0-9a-f]{16}\.css)"`).FindStringSubmatch(p.body)
	if css == nil {
		t.Fatalf("no stylesheet: %s", p.body)
	}
	a := fetch(t, "GET", s.e.srv.URL+css[1], nil)
	if a.status != 200 || a.header.Get("Content-Type") != "text/css; charset=utf-8" ||
		a.header.Get("Cache-Control") != "public, max-age=31536000, immutable" || !strings.Contains(a.body, "@media print") {
		t.Fatalf("stylesheet: %d %v", a.status, a.header)
	}
	font := regexp.MustCompile(`url\((/doc/assets/[0-9a-f]{16}\.woff2)\)`).FindStringSubmatch(a.body)
	if font == nil {
		t.Fatal("the stylesheet names no font")
	}
	if f := fetch(t, "HEAD", s.e.srv.URL+font[1], nil); f.status != 200 || f.header.Get("Content-Type") != "font/woff2" {
		t.Fatalf("font: %d %v", f.status, f.header)
	}
	if f := fetch(t, "GET", s.e.srv.URL+"/doc/assets/0000000000000000.css", nil); f.status != 404 {
		t.Fatalf("unknown asset: %d", f.status)
	}
}

// public_url is built from OC_PUBLIC_URL only. Without it public_url is null in
// panel, server API and client API responses even while the link is on, so an
// address the caller happened to use never reaches end users; the page itself
// is still served on any host.
func TestPublicURLBase(t *testing.T) {
	s := newShop(t, func(c *config.Config) { c.PublicURL = "https://consent.example.com" })
	d := s.doc("terms", "Terms", "contract")
	if u := s.setLink(d, true); u == nil || *u != "https://consent.example.com/doc/shop/terms" {
		t.Fatalf("with OC_PUBLIC_URL: %v", u)
	}

	s2 := newShop(t, func(c *config.Config) { c.PublicURL = "" })
	d2 := s2.doc("terms", "Terms", "contract")
	s2.publish(d2, trTerms, nil)
	if u := s2.setLink(d2, true); u != nil {
		t.Fatalf("panel public_url without OC_PUBLIC_URL: %v", *u)
	}
	if pd := s2.panelDoc(d2); !pd.PublicEnabled || pd.PublicURL != nil {
		t.Fatalf("panel document: enabled %v url %v", pd.PublicEnabled, pd.PublicURL)
	}
	if st, g := s2.api("GET", "/v1/documents/terms", nil); st != 200 || g["public_url"] != nil {
		t.Fatalf("server API public_url: %d %v", st, g["public_url"])
	}
	ct := s2.clientToken("user-1")
	st, g := apiCall(t, s2.e.srv.URL, ct, "GET", "/v1/client/documents/terms", nil, map[string]string{"Origin": "https://shop.example.com"})
	if st != 200 || g["public_url"] != nil {
		t.Fatalf("client API public_url: %d %v", st, g["public_url"])
	}
	if p := fetch(t, "GET", s2.e.srv.URL+"/doc/shop/terms", nil); p.status != 200 {
		t.Fatalf("page without OC_PUBLIC_URL: %d", p.status)
	}
}

// fetchAt is fetch with the request's Host set to host.
// http10NoHost sends GET path as HTTP/1.0 with no Host header and returns the status.
func http10NoHost(t *testing.T, base, path string) int {
	t.Helper()
	c, err := net.Dial("tcp", strings.TrimPrefix(base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := io.WriteString(c, "GET "+path+" HTTP/1.0\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func fetchAt(t *testing.T, base, host, method, path string, headers map[string]string) page {
	t.Helper()
	req, _ := http.NewRequest(method, base+path, nil)
	req.Host = host
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return page{resp.StatusCode, resp.Header, string(b)}
}

// With OC_PUBLIC_DOCS_URL, public links use its base everywhere, its host
// serves only /doc/ and the health checks, and the main host still serves
// /doc/ so links made before keep working.
func TestPublicDocsHost(t *testing.T) {
	s := newShop(t, func(c *config.Config) {
		c.PublicURL = "https://consent.example.com"
		c.PublicDocsURL = "https://legal.example.com"
	})
	d := s.doc("terms", "Terms", "contract")
	s.publish(d, trTerms, nil)
	const want = "https://legal.example.com/doc/shop/terms"
	if u := s.setLink(d, true); u == nil || *u != want {
		t.Fatalf("panel public_url: %v", u)
	}
	if pd := s.panelDoc(d); pd.PublicURL == nil || *pd.PublicURL != want {
		t.Fatalf("panel document: %v", pd.PublicURL)
	}
	if st, g := s.api("GET", "/v1/documents/terms", nil); st != 200 || g["public_url"] != want {
		t.Fatalf("server API public_url: %d %v", st, g["public_url"])
	}
	ct := s.clientToken("user-1")
	st, g := apiCall(t, s.e.srv.URL, ct, "GET", "/v1/client/documents/terms", nil, map[string]string{"Origin": "https://shop.example.com"})
	if st != 200 || g["public_url"] != want {
		t.Fatalf("client API public_url: %d %v", st, g["public_url"])
	}

	base := s.e.srv.URL
	for _, host := range []string{"legal.example.com", "LEGAL.example.com:443", "legal.example.com."} {
		p := fetchAt(t, base, host, "GET", "/doc/shop/terms", nil)
		if p.status != 200 || !strings.Contains(p.body, "Koşullar") || !strings.Contains(p.body, want+"?v=1") {
			t.Fatalf("%s: the page: %d", host, p.status)
		}
		css := regexp.MustCompile(`/doc/assets/[^"]+\.css`).FindString(p.body)
		if p := fetchAt(t, base, host, "GET", css, nil); css == "" || p.status != 200 {
			t.Fatalf("%s: the stylesheet %q: %d", host, css, p.status)
		}
		for _, path := range []string{"/healthz", "/readyz"} {
			if p := fetchAt(t, base, host, "GET", path, nil); p.status != 200 {
				t.Fatalf("%s %s: %d", host, path, p.status)
			}
		}
		for _, rq := range offDocsHost {
			if p := fetchAt(t, base, host, rq[0], rq[1], map[string]string{"Authorization": "Bearer " + s.key}); p.status != 404 {
				t.Fatalf("%s %s %s on the documents host: %d", host, rq[0], rq[1], p.status)
			}
		}
	}
	// Every route refused above exists on the main host, so the 404s are the documents host's doing. (Only the
	// panel's bundle has real files under /assets/; x.js stands for one.)
	for _, rq := range offDocsHost {
		if strings.Contains(rq[1], "assets") {
			continue
		}
		if p := fetchAt(t, base, "consent.example.com", rq[0], rq[1], map[string]string{"Authorization": "Bearer " + s.key}); p.status == 404 {
			t.Fatalf("%s %s on the main host: 404", rq[0], rq[1])
		}
	}
	// A Host that does not parse cleanly is refused, not served as the main host.
	for _, host := range []string{"legal.example.com..", "legal.example.com%2e", "legal.example.com:443:1", "legal.example.com:x"} {
		if p := fetchAt(t, base, host, "GET", "/v1/health", nil); p.status != 400 {
			t.Fatalf("Host %q: %d", host, p.status)
		}
	}
	// HTTP/1.0 without a Host header is served as the main host, as it is with the setting off.
	if st := http10NoHost(t, base, "/healthz"); st != 200 {
		t.Fatalf("HTTP/1.0 without Host: %d", st)
	}
	// The main host keeps serving everything, /doc/ included.
	if p := fetchAt(t, base, "consent.example.com", "GET", "/doc/shop/terms", nil); p.status != 200 {
		t.Fatalf("page on the main host: %d", p.status)
	}
	if st, _ := s.api("GET", "/v1/documents/terms", nil); st != 200 {
		t.Fatalf("API on the main host: %d", st)
	}
}

// offDocsHost are real routes of the panel, its API and the public API, and
// escaped paths that the main host's mux sends to the panel: all 404 on the
// documents host.
var offDocsHost = [][2]string{{"GET", "/"}, {"GET", "/login"}, {"GET", "/api/me"}, {"GET", "/api/auth/config"},
	{"POST", "/api/auth/login"}, {"GET", "/v1/health"}, {"GET", "/v1/documents/terms"}, {"POST", "/v1/client-tokens"},
	{"GET", "/doc%2fx"}, {"GET", "/doc%2f..%2fanything"}, {"GET", "/doc%2f..%2findex.html"}, {"GET", "/doc%2f..%2fassets/x.js"}}

// X-Forwarded-Host is the documents host only from a trusted proxy.
func TestPublicDocsHostForwarded(t *testing.T) {
	fwd := map[string]string{"X-Forwarded-Host": "legal.example.com"}
	for _, trusted := range []bool{false, true} {
		e := newEnvWith(t, func(c *config.Config) {
			c.PublicDocsURL = "https://legal.example.com"
			if trusted {
				c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}
			}
		})
		want := 200
		if trusted {
			want = 404
		}
		if p := fetch(t, "GET", e.srv.URL+"/v1/health", fwd); p.status != want {
			t.Fatalf("trusted %v: /v1/health with X-Forwarded-Host: %d, want %d", trusted, p.status, want)
		}
	}
}

// Without OC_PUBLIC_DOCS_URL nothing is restricted by host.
func TestNoPublicDocsHost(t *testing.T) {
	e := newEnv(t)
	if p := fetchAt(t, e.srv.URL, "legal.example.com", "GET", "/v1/health", nil); p.status != 200 {
		t.Fatalf("/v1/health on another host: %d", p.status)
	}
}
