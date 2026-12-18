package placeholder

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	"golang.org/x/net/html"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// Reasons a text's placeholder syntax is refused (placeholder_malformed).
const (
	ReasonUndeclared     = "undeclared"    // {{name}} is not in the declaration
	ReasonBadName        = "bad_name"      // what is between {{ and }} is not a name
	ReasonUnclosed       = "unclosed"      // {{ without }}
	ReasonUnopened       = "unopened"      // }} without {{
	ReasonSplit          = "split"         // markup inside a placeholder: {{pro<b>duct</b>}}
	ReasonInAttribute    = "in_attribute"  // in a tag or an attribute such as href
	ReasonInTitle        = "in_title"      // in the document title
	ReasonTooMany        = "too_many"      // more than MaxOccurrences placeholders in one text
	ReasonMissing        = "missing"       // a declared placeholder the text does not use
	ReasonMissingLabel   = "missing_label" // an enum option without a label in the language
	ReasonUnsupportedLan = "unsupported_language"
)

// MaxOccurrences is the most placeholders one language's text may contain,
// counting repeats, so a short values object cannot blow up into a huge text.
const MaxOccurrences = 200

var (
	openB  = []byte("{{")
	closeB = []byte("}}")
)

// malformed builds the 422 placeholder_malformed error.
func malformed(lang, name, reason, format string, args ...any) error {
	e := apperr.New(http.StatusUnprocessableEntity, "placeholder_malformed", "the %s text: "+format,
		append([]any{lang}, args...)...).With("reason", reason).With("language", lang)
	if name != "" {
		e = e.With("name", name)
	}
	return e
}

// shortName is what is shown of a broken name: at most 40 bytes, cut at a
// character boundary.
func shortName(b []byte) string {
	s := strings.ToValidUTF8(string(b), "")
	if len(s) > 40 {
		s = s[:40]
		s = strings.ToValidUTF8(s, "")
	}
	return s
}

// Check verifies the placeholder syntax of one language of a version: the
// title has no {{ or }}, and in the sanitized HTML every {{ opens a
// declared {{name}} that closes inside the same text node, never inside a
// tag or an attribute. It returns the names the body uses, in order of first
// use. Errors are 422 placeholder_malformed with `name` (when there is one),
// `reason` and `language`.
//
// A version without a declaration is never rendered, so its text is not
// checked at all: braces in it are plain text, as they always were.
func Check(d *Declaration, lang, title, bodyHTML string) ([]string, error) {
	if d.Empty() {
		return nil, nil
	}
	if strings.Contains(title, "{{") || strings.Contains(title, "}}") {
		return nil, malformed(lang, "", ReasonInTitle, "placeholders cannot be used in the title")
	}
	var used []string
	seen := map[string]bool{}
	count := 0
	z := html.NewTokenizer(strings.NewReader(bodyHTML))
	// pending is the text after an unclosed {{, carried over the following
	// tags to name a placeholder split by markup.
	var pending []byte
	inPending := false
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			if z.Err() != io.EOF {
				return nil, z.Err()
			}
			break
		}
		raw := z.Raw()
		if tt != html.TextToken {
			// A URL attribute keeps {{ in a query but percent-encodes it in a path.
			if bytes.Contains(raw, openB) || bytes.Contains(raw, closeB) || bytes.Contains(bytes.ToLower(raw), []byte("%7b%7b")) {
				name := ""
				if i := bytes.Index(raw, openB); i >= 0 {
					if j := bytes.Index(raw[i+2:], closeB); j >= 0 && ValidName(string(raw[i+2:i+2+j])) {
						name = string(raw[i+2 : i+2+j])
					}
				}
				return nil, malformed(lang, name, ReasonInAttribute, "placeholders cannot be used inside a tag or an attribute")
			}
			continue
		}
		text := raw
		if inPending {
			j := bytes.Index(text, closeB)
			k := bytes.Index(text, openB)
			if j >= 0 && (k < 0 || j < k) {
				name := shortName(append(pending, text[:j]...))
				return nil, malformed(lang, name, ReasonSplit,
					"{{%s}} is split by formatting; a placeholder must be in one piece of text", name)
			}
			if k < 0 {
				pending = append(pending, text...)
				continue
			}
			return nil, malformed(lang, shortName(pending), ReasonUnclosed, "{{ is not closed with }}")
		}
		for len(text) > 0 {
			i := bytes.Index(text, openB)
			j := bytes.Index(text, closeB)
			if j >= 0 && (i < 0 || j < i) {
				return nil, malformed(lang, "", ReasonUnopened, "}} without a {{ before it")
			}
			if i < 0 {
				break
			}
			rest := text[i+2:]
			end := bytes.Index(rest, closeB)
			if end < 0 {
				pending, inPending = append([]byte(nil), rest...), true
				break
			}
			name := string(rest[:end])
			if !ValidName(name) {
				return nil, malformed(lang, shortName(rest[:end]), ReasonBadName,
					"{{%s}} is not a placeholder name: a lowercase letter followed by up to 39 lowercase letters, digits or underscores",
					shortName(rest[:end]))
			}
			if _, ok := d.Item(name); !ok {
				return nil, malformed(lang, name, ReasonUndeclared, "{{%s}} is not declared", name)
			}
			if count++; count > MaxOccurrences {
				return nil, malformed(lang, name, ReasonTooMany, "at most %d placeholders per text", MaxOccurrences)
			}
			if !seen[name] {
				seen[name] = true
				used = append(used, name)
			}
			text = rest[end+2:]
		}
	}
	if inPending {
		return nil, malformed(lang, shortName(pending), ReasonUnclosed, "{{ is not closed with }}")
	}
	return used, nil
}

// CheckLanguage is the publication rule for one language: the text uses
// every declared placeholder, the language is one format version 1 writes
// values in, and every enum option has a label in it. used is what Check
// returned. Errors are 422 placeholder_language_mismatch.
func CheckLanguage(d *Declaration, lang string, used []string) error {
	if d.Empty() {
		return nil
	}
	mismatch := func(name, reason, format string, args ...any) error {
		e := apperr.New(http.StatusUnprocessableEntity, "placeholder_language_mismatch", "the %s text: "+format,
			append([]any{lang}, args...)...).With("reason", reason).With("language", lang)
		if name != "" {
			e = e.With("name", name)
		}
		return e
	}
	if !Supported(lang) {
		return mismatch("", ReasonUnsupportedLan, "placeholders are formatted only in %s",
			strings.Join(SupportedLanguages, " and "))
	}
	in := map[string]bool{}
	for _, n := range used {
		in[n] = true
	}
	var missing []string
	for _, n := range d.Names() {
		if !in[n] {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		return apperr.New(http.StatusUnprocessableEntity, "placeholder_language_mismatch",
			"the %s text does not use every declared placeholder: %s missing", lang, "{{"+strings.Join(missing, "}}, {{")+"}}").
			With("reason", ReasonMissing).With("language", lang).With("name", missing[0]).With("missing", missing)
	}
	if name, key, ok := d.LabelsMissing(lang); ok {
		return mismatch(name, ReasonMissingLabel, "option %q of {{%s}} has no %s label", key, name, lang)
	}
	return nil
}
