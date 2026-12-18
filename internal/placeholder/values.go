package placeholder

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// MaxValuesBytes is the largest values object, in bytes of JSON.
const MaxValuesBytes = 4096

// MaxInteger is the largest magnitude of an integer or a money amount: 2^53,
// so every value is exact in JavaScript too.
const MaxInteger = 1 << 53

// Reasons a value, an example or a label is refused.
const (
	ReasonEmpty               = "empty"
	ReasonNotText             = "not_text"
	ReasonControlCharacter    = "control_character"
	ReasonSurroundingSpace    = "surrounding_space"
	ReasonTooLong             = "too_long"
	ReasonNotInteger          = "not_integer"
	ReasonOutOfRange          = "out_of_range"
	ReasonNotMoney            = "not_money"
	ReasonCurrencyNotAllowed  = "currency_not_allowed"
	ReasonNotDate             = "not_date"
	ReasonNotOption           = "not_option"
	ReasonDuplicateKey        = "duplicate_key"
	ReasonUnsupportedLanguage = "unsupported_language"
)

// value is one checked value.
type value struct {
	typ      string
	s        string // text, the enum key, or the date as YYYY-MM-DD
	n        int64  // integer, or the money amount in minor units
	currency string
	date     time.Time
}

// json is the value in its compact JSON form.
func (v value) json() json.RawMessage {
	var b []byte
	switch v.typ {
	case TypeInteger:
		b = strconv.AppendInt(nil, v.n, 10)
	case TypeMoney:
		b, _ = json.Marshal(struct {
			Minor    int64  `json:"minor"`
			Currency string `json:"currency"`
		}{v.n, v.currency})
	default:
		b, _ = marshalNoEscape(v.s)
	}
	return b
}

func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// format writes the value for lang, before HTML escaping.
func (v value) format(it Item, lang string) string {
	switch v.typ {
	case TypeInteger:
		return formatInteger(v.n, lang)
	case TypeMoney:
		return formatMoney(v.n, v.currency, lang)
	case TypeDate:
		return formatDate(v.date.Year(), int(v.date.Month()), v.date.Day(), it.Display, lang)
	case TypeEnum:
		for _, o := range it.Options {
			if o.Key == v.s {
				return o.Labels[lang]
			}
		}
		return ""
	}
	return v.s
}

var integerRe = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

func parseInteger(raw json.RawMessage) (int64, string) {
	if !integerRe.Match(raw) {
		return 0, ReasonNotInteger
	}
	n, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil || n > MaxInteger || n < -MaxInteger {
		return 0, ReasonOutOfRange
	}
	return n, ""
}

// parse checks one value of the item's type. raw is a JSON value other than null.
func (it Item) parse(raw json.RawMessage) (value, string) {
	raw = bytes.TrimSpace(raw)
	v := value{typ: it.Type}
	switch it.Type {
	case TypeText, TypeDate, TypeEnum:
		if len(raw) == 0 || raw[0] != '"' {
			return v, map[string]string{TypeText: ReasonNotText, TypeDate: ReasonNotDate, TypeEnum: ReasonNotOption}[it.Type]
		}
		if err := json.Unmarshal(raw, &v.s); err != nil {
			return v, ReasonNotText
		}
	}
	switch it.Type {
	case TypeText:
		if reason := textProblem(v.s, it.MaxLength); reason != "" {
			return v, reason
		}
	case TypeInteger:
		n, reason := parseInteger(raw)
		if reason != "" {
			return v, reason
		}
		v.n = n
	case TypeMoney:
		var m map[string]json.RawMessage
		if len(raw) == 0 || raw[0] != '{' || json.Unmarshal(raw, &m) != nil || len(m) != 2 || m["minor"] == nil || m["currency"] == nil {
			return v, ReasonNotMoney
		}
		n, reason := parseInteger(bytes.TrimSpace(m["minor"]))
		if reason == ReasonNotInteger {
			return v, ReasonNotMoney
		}
		if reason != "" || n < 0 {
			return v, ReasonOutOfRange
		}
		var cur string
		if json.Unmarshal(m["currency"], &cur) != nil {
			return v, ReasonNotMoney
		}
		allowed := false
		for _, c := range it.Currencies {
			allowed = allowed || c == cur
		}
		if !allowed {
			return v, ReasonCurrencyNotAllowed
		}
		v.n, v.currency = n, cur
	case TypeDate:
		d, err := time.Parse("2006-01-02", v.s)
		if err != nil || len(v.s) != 10 || d.Year() < 1 {
			return v, ReasonNotDate
		}
		v.date = d
	case TypeEnum:
		found := false
		for _, o := range it.Options {
			found = found || o.Key == v.s
		}
		if !found {
			return v, ReasonNotOption
		}
	}
	return v, ""
}

// Invalid is one refused value.
type Invalid struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// checkValues parses the values object against the declaration and returns
// a value per declared name (absent optional values are left out). All the
// problems are reported in one error: its code is placeholder_missing when a
// required value is missing, else placeholder_unknown when a key is not
// declared, else placeholder_invalid. details carry missing, unknown and
// invalid, and name, the first offending name of the code's kind.
func checkValues(d *Declaration, raw []byte) (map[string]value, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) > MaxValuesBytes {
		return nil, apperr.Invalid("values must be at most %d bytes of JSON", MaxValuesBytes)
	}
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		raw = []byte("{}")
	}
	if !utf8.Valid(raw) {
		return nil, apperr.Invalid("values must be UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, apperr.Invalid("values must be a JSON object")
	}
	given := map[string]json.RawMessage{}
	var order []string
	missing, unknown := []string{}, []string{}
	invalid := []Invalid{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, apperr.Invalid("values must be a JSON object")
		}
		key := tok.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, apperr.Invalid("values must be a JSON object")
		}
		if _, dup := given[key]; dup {
			invalid = append(invalid, Invalid{key, ReasonDuplicateKey})
			continue
		}
		given[key] = v
		order = append(order, key)
	}
	if _, err := dec.Token(); err != nil {
		return nil, apperr.Invalid("values must be a JSON object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, apperr.Invalid("values must be a single JSON object")
	}
	for _, k := range order {
		if _, ok := d.Item(k); !ok {
			unknown = append(unknown, k)
		}
	}
	out := map[string]value{}
	if d != nil {
		for _, it := range d.Items {
			raw, ok := given[it.Name]
			if ok && bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
				ok = false
			}
			if ok && it.Type == TypeText && !it.Required && bytes.Equal(bytes.TrimSpace(raw), []byte(`""`)) {
				ok = false // an empty optional text is the same as none
			}
			if !ok {
				if it.Required {
					missing = append(missing, it.Name)
				}
				continue
			}
			v, reason := it.parse(raw)
			if reason != "" {
				invalid = append(invalid, Invalid{it.Name, reason})
				continue
			}
			out[it.Name] = v
		}
	}
	var e *apperr.Error
	switch {
	case len(missing) > 0:
		e = apperr.New(http.StatusBadRequest, "placeholder_missing", "a value is required for %q", missing[0]).With("name", missing[0])
	case len(unknown) > 0:
		e = apperr.New(http.StatusBadRequest, "placeholder_unknown", "%q is not a placeholder of this version", unknown[0]).With("name", unknown[0])
	case len(invalid) > 0:
		e = apperr.New(http.StatusBadRequest, "placeholder_invalid", "the value of %q is not valid (%s)", invalid[0].Name, invalid[0].Reason).
			With("name", invalid[0].Name)
	default:
		return out, nil
	}
	return nil, e.With("missing", missing).With("unknown", unknown).With("invalid", invalid)
}
