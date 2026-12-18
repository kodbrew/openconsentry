package placeholder

import (
	"html"
	"strings"
)

// LabelClass is the class of the element Labels puts in place of a token.
const LabelClass = "oc-ph"

// Labels shows the placeholders of a version's text without filling them:
// every {{name}} becomes a visible label, <span class="oc-ph">[label]</span>,
// so a reader who sees the template (the public page, the panel's version
// view) never sees raw braces. The label is the placeholder's label in lang,
// or its name when it has none. It is not a fill: no value is read.
//
// The body is the sanitized HTML of a version whose syntax was checked
// (Check), so tokens are only in text nodes. The text is scanned once, left
// to right, and the inserted labels are never scanned again. A version
// without a declaration is returned unchanged: its braces are plain text.
// Something between braces that is not a name is left as it is.
func Labels(d *Declaration, bodyHTML, lang string) string {
	if d.Empty() || !strings.Contains(bodyHTML, "{{") {
		return bodyHTML
	}
	var b strings.Builder
	b.Grow(len(bodyHTML) + 32)
	rest := bodyHTML
	for {
		i := strings.Index(rest, "{{")
		if i < 0 {
			b.WriteString(rest)
			break
		}
		end := strings.Index(rest[i+2:], "}}")
		if end < 0 {
			b.WriteString(rest)
			break
		}
		name := rest[i+2 : i+2+end]
		if !ValidName(name) {
			// Not a token: keep the two braces and go on after them.
			b.WriteString(rest[:i+2])
			rest = rest[i+2:]
			continue
		}
		b.WriteString(rest[:i])
		b.WriteString(`<span class="` + LabelClass + `">[`)
		b.WriteString(html.EscapeString(d.Label(name, lang)))
		b.WriteString(`]</span>`)
		rest = rest[i+2+end+2:]
	}
	return b.String()
}

// Label is how a reader is shown the placeholder called name in lang: its
// label in lang, or else its name.
func (d *Declaration) Label(name, lang string) string {
	if it, ok := d.Item(name); ok {
		if l := it.Labels[lang]; l != "" {
			return l
		}
	}
	return name
}
