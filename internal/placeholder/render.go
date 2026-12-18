package placeholder

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net/http"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// Rendered is a filled-in text.
type Rendered struct {
	// HTML is the text as the reader is shown it, byte for byte.
	HTML []byte
	// SHA256 is the lowercase hex SHA-256 of HTML.
	SHA256 string
	// Values are the checked values the text was filled with, in canonical
	// JSON (see CanonicalValues): an object of the values sent, absent
	// optional ones left out.
	Values []byte
}

// Render fills the placeholders of a version's frozen, sanitized body in
// lang. It is the only place placeholders are filled.
//
// The values (a JSON object of at most MaxValuesBytes) are checked against
// the declaration; problems are 400 placeholder_missing, placeholder_unknown
// or placeholder_invalid, all reported together (see checkValues). An absent
// optional value renders as "". Each value is formatted for lang from the
// tables of the declaration's format version and HTML-escaped; then the
// {{name}} tokens are replaced left to right in one pass, and replaced text
// is never scanned again.
func Render(body []byte, d *Declaration, values []byte, lang string) (Rendered, error) {
	if !d.Empty() && d.FormatVersion != FormatVersion1 {
		return Rendered{}, fmt.Errorf("placeholder: format version %d is not known", d.FormatVersion)
	}
	if !d.Empty() && !Supported(lang) {
		return Rendered{}, apperr.New(http.StatusBadRequest, "invalid_request",
			"placeholders are formatted only in en and tr").With("language", lang)
	}
	vals, err := checkValues(d, values)
	if err != nil {
		return Rendered{}, err
	}
	canon, err := canonicalOf(vals)
	if err != nil {
		return Rendered{}, err
	}
	if d.Empty() {
		// Never checked for placeholders: braces are plain text.
		return Rendered{HTML: body, SHA256: hexSHA(body), Values: canon}, nil
	}
	filled, err := formatValues(d, vals, lang)
	if err != nil {
		return Rendered{}, err
	}
	for name, s := range filled {
		filled[name] = html.EscapeString(s)
	}
	// The size is known before anything is allocated.
	tooLarge := apperr.New(http.StatusBadRequest, "render_too_large",
		"the filled-in text would be larger than %d bytes", MaxOutputBytes).With("limit", MaxOutputBytes)
	size := len(body)
	for rest := body; ; {
		i := bytes.Index(rest, openB)
		if i < 0 {
			break
		}
		end := bytes.Index(rest[i+2:], closeB)
		if end < 0 {
			// A published body was checked: this is not a stored text.
			return Rendered{}, fmt.Errorf("placeholder: the text has an unclosed {{")
		}
		s, ok := filled[string(rest[i+2:i+2+end])]
		if !ok {
			return Rendered{}, fmt.Errorf("placeholder: the text uses an undeclared placeholder")
		}
		size += len(s) - (end + 4)
		rest = rest[i+2+end+2:]
	}
	if size > MaxOutputBytes {
		return Rendered{}, tooLarge
	}
	out := make([]byte, 0, size)
	rest := body
	for {
		i := bytes.Index(rest, openB)
		if i < 0 {
			out = append(out, rest...)
			break
		}
		end := bytes.Index(rest[i+2:], closeB)
		out = append(out, rest[:i]...)
		out = append(out, filled[string(rest[i+2:i+2+end])]...)
		rest = rest[i+2+end+2:]
	}
	return Rendered{HTML: out, SHA256: hexSHA(out), Values: canon}, nil
}

// canonicalOf is the canonical JSON of checked values.
func canonicalOf(vals map[string]value) ([]byte, error) {
	obj := make(map[string]json.RawMessage, len(vals))
	for k, v := range vals {
		obj[k] = v.json()
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	return CanonicalValues(b)
}

// CanonicalValues re-encodes a JSON object of values in the one form that
// values_hash covers: no insignificant space, object keys sorted (also inside
// a money value), numbers exactly as written, and strings escaped as
// encoding/json does with SetEscapeHTML(false). Stored values come back from
// PostgreSQL (jsonb) in another layout; this gives the same bytes for both.
func CanonicalValues(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v map[string]any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if v == nil {
		return nil, fmt.Errorf("placeholder: values are not a JSON object")
	}
	return marshalNoEscape(v)
}

// MaxOutputBytes is the largest text Render produces: 4 MiB. Larger is
// 400 render_too_large, decided before the text is built.
const MaxOutputBytes = 4 << 20

func hexSHA(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Formatted returns each placeholder's value as Render writes it into the
// text, before HTML escaping: the same checks and the same formatting, for
// showing the values next to a rendered text (the panel's preview). An
// absent optional value is "".
func Formatted(d *Declaration, values []byte, lang string) (map[string]string, error) {
	if d.Empty() {
		return map[string]string{}, nil
	}
	if d.FormatVersion != FormatVersion1 {
		return nil, fmt.Errorf("placeholder: format version %d is not known", d.FormatVersion)
	}
	if !Supported(lang) {
		return nil, apperr.New(http.StatusBadRequest, "invalid_request",
			"placeholders are formatted only in en and tr").With("language", lang)
	}
	vals, err := checkValues(d, values)
	if err != nil {
		return nil, err
	}
	return formatValues(d, vals, lang)
}

// formatValues writes each checked value for lang, unescaped. It is the one place
// a value becomes text.
func formatValues(d *Declaration, vals map[string]value, lang string) (map[string]string, error) {
	out := make(map[string]string, len(d.Items))
	for _, it := range d.Items {
		s := ""
		if v, ok := vals[it.Name]; ok {
			if it.Type == TypeEnum {
				if _, ok := v.label(it, lang); !ok {
					return nil, apperr.New(http.StatusBadRequest, "invalid_request",
						"option %q of {{%s}} has no %s label", v.s, it.Name, lang).With("name", it.Name).With("language", lang)
				}
			}
			s = v.format(it, lang)
		}
		out[it.Name] = s
	}
	return out, nil
}
