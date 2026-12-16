package server_test

import (
	"io"
	"net/http"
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
	s.admin.must("PUT", "/api/w/shop/documents/"+d.ID.String()+"/public-link", map[string]any{"enabled": on}, &out)
	return out.PublicURL
}

func (s *shop) panelDoc(d store.Document) store.Document {
	s.t.Helper()
	var out struct {
		Document store.Document `json:"document"`
	}
	s.admin.must("GET", "/api/w/shop/documents/"+d.ID.String(), nil, &out)
	return out.Document
}

var publicURLRe = regexp.MustCompile(`^(.+)/doc/(d_[a-z2-7]{16})$`)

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
	u := s.setLink(d, true)
	if u == nil || !publicURLRe.MatchString(*u) || !strings.HasPrefix(*u, s.e.srv.URL+"/doc/") {
		t.Fatalf("public_url: %v", u)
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
	unknown := fetch(t, "GET", s.e.srv.URL+"/doc/d_aaaaaaaaaaaaaaaa", nil)
	if unknown.status != 404 || unknown.header.Get("Cache-Control") != "no-store" || unknown.header.Get("Content-Security-Policy") != publicdoc.CSP {
		t.Fatalf("unknown id: %d %v", unknown.status, unknown.header)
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
	same404("malformed id", fetch(t, "GET", s.e.srv.URL+"/doc/terms", nil))
	same404("nested path", fetch(t, "GET", *u+"/x", nil))
	if h := fetch(t, "HEAD", s.e.srv.URL+"/doc/d_aaaaaaaaaaaaaaaa", nil); h.status != 404 || h.body != "" {
		t.Fatalf("HEAD 404: %d", h.status)
	}

	// A new link: the old address is the 404 at once.
	var regen store.Document
	s.admin.must("POST", "/api/w/shop/documents/"+d.ID.String()+"/public-link/regenerate", nil, &regen)
	if regen.PublicURL == nil || *regen.PublicURL == *u {
		t.Fatalf("regenerated: %v", regen.PublicURL)
	}
	same404("old link after regenerate", fetch(t, "GET", *u, nil))
	same404("old pinned link after regenerate", fetch(t, "GET", *u+"?v=1", nil))
	if p := fetch(t, "GET", *regen.PublicURL, nil); p.status != 200 {
		t.Fatalf("new link: %d", p.status)
	}

	// Archived: the 404; restored: back.
	s.admin.must("POST", "/api/w/shop/documents/"+d.ID.String()+"/archive", nil, nil)
	same404("archived document", fetch(t, "GET", *regen.PublicURL, nil))
	if st, _ := s.admin.do("POST", "/api/w/shop/documents/"+d.ID.String()+"/public-link/regenerate", nil, nil); st != 409 {
		t.Fatalf("new link for an archived document: %d", st)
	}
	s.admin.must("POST", "/api/w/shop/documents/"+d.ID.String()+"/restore", nil, nil)
	if p := fetch(t, "GET", *regen.PublicURL, nil); p.status != 200 {
		t.Fatalf("restored: %d", p.status)
	}

	// Off: the 404, and public_url is null.
	if off := s.setLink(d, false); off != nil {
		t.Fatalf("public_url after off: %v", *off)
	}
	same404("disabled link", fetch(t, "GET", *regen.PublicURL, nil))
	if s.panelDoc(d).PublicURL != nil {
		t.Fatal("public_url after off")
	}
	if st, _ := s.admin.do("POST", "/api/w/shop/documents/"+d.ID.String()+"/public-link/regenerate", nil, nil); st != 409 {
		t.Fatalf("regenerate while off: %d", st)
	}
	for action, want := range map[string]int{"document.public_link_enabled": 1, "document.public_link_regenerated": 1, "document.public_link_disabled": 1} {
		if n := auditCount(t, s.e, action); n != want {
			t.Fatalf("%s audited %d times", action, n)
		}
	}

	// A document with no version in effect yet is the 404 too.
	draftOnly := s.doc("draft-only", "Draft only", "notice")
	du := s.setLink(draftOnly, true)
	same404("no version in effect", fetch(t, "GET", *du, nil))

	// So is every page of an archived workspace.
	s.setLink(d, true)
	live := s.panelDoc(d).PublicURL
	s.admin.must("POST", "/api/admin/workspaces/shop/archive", map[string]any{"archived": true}, nil)
	same404("archived workspace", fetch(t, "GET", *live, nil))
}

func TestPublicLinkRolesAndAssets(t *testing.T) {
	s := newShop(t, nil)
	d := s.doc("terms", "Terms", "contract")
	s.publish(d, trTerms, nil)
	ed := s.member("ed@example.com", "editor")
	if st, _ := ed.do("PUT", "/api/w/shop/documents/"+d.ID.String()+"/public-link", map[string]any{"enabled": true}, nil); st != 403 {
		t.Fatalf("editor turned the link on: %d", st)
	}
	pub := s.member("pub@example.com", "publisher")
	pub.must("PUT", "/api/w/shop/documents/"+d.ID.String()+"/public-link", map[string]any{"enabled": true}, nil)
	if st, _ := ed.do("POST", "/api/w/shop/documents/"+d.ID.String()+"/public-link/regenerate", nil, nil); st != 403 {
		t.Fatalf("editor made a new link: %d", st)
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

// public_url uses OC_PUBLIC_URL when it is set, else the request's origin.
func TestPublicURLBase(t *testing.T) {
	s := newShop(t, func(c *config.Config) { c.PublicURL = "https://consent.example.com" })
	d := s.doc("terms", "Terms", "contract")
	if u := s.setLink(d, true); u == nil || !strings.HasPrefix(*u, "https://consent.example.com/doc/d_") {
		t.Fatalf("with OC_PUBLIC_URL: %v", u)
	}
	s2 := newShop(t, func(c *config.Config) { c.PublicURL = "" })
	d2 := s2.doc("terms", "Terms", "contract")
	if u := s2.setLink(d2, true); u == nil || !strings.HasPrefix(*u, s2.e.srv.URL+"/doc/d_") {
		t.Fatalf("without OC_PUBLIC_URL: %v (server %s)", u, s2.e.srv.URL)
	}
}
