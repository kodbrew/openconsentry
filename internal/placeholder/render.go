package placeholder

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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
	filled := map[string]string{}
	if d != nil {
		for _, it := range d.Items {
			s := ""
			if v, ok := vals[it.Name]; ok {
				s = v.format(it, lang)
			}
			filled[it.Name] = html.EscapeString(s)
		}
	}
	out := make([]byte, 0, len(body)+len(body)/4)
	rest := body
	for {
		i := bytes.Index(rest, openB)
		if i < 0 {
			out = append(out, rest...)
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
		out = append(out, rest[:i]...)
		out = append(out, s...)
		rest = rest[i+2+end+2:]
	}
	sum := sha256.Sum256(out)
	return Rendered{HTML: out, SHA256: hex.EncodeToString(sum[:])}, nil
}
