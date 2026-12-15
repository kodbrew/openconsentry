// Package htmlsafe sanitizes document HTML to a small, safe subset.
package htmlsafe

import (
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
)

var policy = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "hr", "h1", "h2", "h3", "h4", "strong", "b", "em", "i", "u", "s",
		"ul", "ol", "li", "blockquote", "code", "pre", "sub", "sup", "mark",
		"table", "thead", "tbody", "tr", "th", "td")
	p.AllowAttrs("start").Matching(regexp.MustCompile(`^[0-9]{1,4}$`)).OnElements("ol")
	p.AllowAttrs("colspan", "rowspan").Matching(regexp.MustCompile(`^[0-9]{1,2}$`)).OnElements("td", "th")
	p.AllowAttrs("href").OnElements("a")
	p.AllowURLSchemes("https", "http", "mailto", "tel")
	p.RequireParseableURLs(true)
	p.RequireNoFollowOnLinks(false)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	p.RequireNoReferrerOnFullyQualifiedLinks(true)
	return p
}()

// Sanitize returns safe HTML with surrounding whitespace removed.
func Sanitize(in string) string {
	return strings.TrimSpace(policy.Sanitize(in))
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

// IsBlank reports whether the HTML has no visible text.
func IsBlank(html string) bool {
	t := tagRe.ReplaceAllString(html, "")
	t = strings.ReplaceAll(t, "&nbsp;", "")
	return strings.TrimSpace(t) == ""
}
