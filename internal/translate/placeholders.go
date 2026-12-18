package translate

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Placeholders ({{name}}) must reach the translation unchanged. Before the
// text is sent, each one becomes an opaque marker that both providers leave
// alone: an element marked translate="no" (DeepL honours it with HTML tag
// handling; the OpenAI prompt keeps tags and attributes) that carries the
// token's index and, as its content, the token itself. On the way back each
// marker is replaced with the token of its index. A marker the provider
// dropped or mangled is not guessed at: publishing checks that every
// language uses exactly the declared placeholders, and the span itself is
// removed by sanitizing.

var tokenRe = regexp.MustCompile(`\{\{[a-z][a-z0-9_]{0,39}\}\}`)

// markerRe finds a marker whatever the provider did to its attribute order,
// quotes or spacing.
var markerRe = regexp.MustCompile(`<span\b[^>]*\bdata-oc-ph\s*=\s*["']?([0-9]{1,4})["']?[^>]*>[^<]*</span\s*>`)

// protectPlaceholders swaps every {{name}} in the text of html for a marker
// and returns the tokens in order of their index. Tags and attributes are
// copied as they are: a placeholder is only ever text.
func protectPlaceholders(in string) (string, []string) {
	if !strings.Contains(in, "{{") {
		return in, nil
	}
	var tokens []string
	var b strings.Builder
	z := html.NewTokenizer(strings.NewReader(in))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break // io.EOF: the tokenizer reads from a string
		}
		raw := string(z.Raw())
		if tt != html.TextToken {
			b.WriteString(raw)
			continue
		}
		b.WriteString(tokenRe.ReplaceAllStringFunc(raw, func(tok string) string {
			n := len(tokens)
			tokens = append(tokens, tok)
			return `<span translate="no" data-oc-ph="` + strconv.Itoa(n) + `">` + tok + `</span>`
		}))
	}
	return b.String(), tokens
}

// restorePlaceholders swaps the markers back for their tokens.
func restorePlaceholders(html string, tokens []string) string {
	if len(tokens) == 0 {
		return html
	}
	return markerRe.ReplaceAllStringFunc(html, func(m string) string {
		sub := markerRe.FindStringSubmatch(m)
		n, err := strconv.Atoi(sub[1])
		if err != nil || n >= len(tokens) {
			return m
		}
		return tokens[n]
	})
}
