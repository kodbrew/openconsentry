// Package placeholder holds template variables ({{name}}) in document texts:
// the declaration a version carries, the syntax check of its texts, and the
// only code that fills them in (Render). Values are formatted from fixed
// tables keyed by the declaration's format_version, so a stored text can be
// rendered again to the same bytes years later.
package placeholder

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// FormatVersion1 is the only format version so far. Its tables never change;
// a new rule means a new format version.
const FormatVersion1 = 1

// Limits of a declaration.
const (
	// MaxItems is the most placeholders a version may declare.
	MaxItems = 30
	// DefaultMaxLength is a text's max_length when none is given.
	DefaultMaxLength = 200
	// MaxMaxLength is the highest max_length a text may have.
	MaxMaxLength = 1000
	// MaxOptions is the most options an enum may have.
	MaxOptions = 50
	// MaxLabelLength is the longest enum label, in characters.
	MaxLabelLength = 200
	// MaxItemLabelLength is the longest label of a placeholder, in characters.
	MaxItemLabelLength = 60
	// MaxCurrencies is the most currencies a money placeholder may allow.
	MaxCurrencies = 20
)

// Types of placeholders.
const (
	TypeText    = "text"
	TypeInteger = "integer"
	TypeMoney   = "money"
	TypeDate    = "date"
	TypeEnum    = "enum"
)

// Display styles.
const (
	DisplayStandard = "standard" // money
	DisplayLong     = "long"     // date: 10 December 2026
	DisplayISO      = "iso"      // date: 2026-12-10
)

// ReasonBraces is why a placeholder label with {{ or }} is refused.
const ReasonBraces = "braces"

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// optionKeyRe is the shape of an enum option key, such as month_3.
var optionKeyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_]{0,39}$`)

// ValidName reports whether s is a placeholder name: a lowercase letter, then
// up to 39 lowercase letters, digits or underscores.
func ValidName(s string) bool { return nameRe.MatchString(s) }

// Declaration lists the placeholders of a version. It is part of the draft
// and freezes with the version when it is published.
type Declaration struct {
	FormatVersion int    `json:"format_version"`
	Items         []Item `json:"items"`
}

// Item declares one placeholder.
type Item struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Required values must be sent; an optional value left out renders as "".
	Required bool `json:"required"`
	// Personal marks a value that is personal data (a buyer's name).
	Personal bool `json:"personal"`
	// Example is a value of the placeholder's type, for previews.
	Example json.RawMessage `json:"example,omitempty"`
	// MaxLength is the longest text, in characters (text only).
	MaxLength int `json:"max_length,omitempty"`
	// Currencies lists the ISO 4217 codes a money value may use (money only).
	Currencies []string `json:"currencies,omitempty"`
	// Display is standard for money and long or iso for dates.
	Display string `json:"display,omitempty"`
	// Options are the keys an enum value may take, with a label per language.
	Options []Option `json:"options,omitempty"`
	// Labels name the placeholder for readers, per language ("Buyer name"):
	// a page that shows the template shows [label] instead of [name].
	// Optional; a language without one shows the name.
	Labels map[string]string `json:"labels,omitempty"`
}

// Option is one value of an enum placeholder.
type Option struct {
	Key    string            `json:"key"`
	Labels map[string]string `json:"labels"`
}

// Empty reports whether the declaration declares nothing. A nil declaration is empty.
func (d *Declaration) Empty() bool { return d == nil || len(d.Items) == 0 }

// Names returns the declared names in declaration order.
func (d *Declaration) Names() []string {
	if d == nil {
		return nil
	}
	out := make([]string, len(d.Items))
	for i, it := range d.Items {
		out[i] = it.Name
	}
	return out
}

// Item returns the declared placeholder called name.
func (d *Declaration) Item(name string) (Item, bool) {
	if d == nil {
		return Item{}, false
	}
	for _, it := range d.Items {
		if it.Name == name {
			return it, true
		}
	}
	return Item{}, false
}

// Supported reports whether format version 1 formats values in lang.
func Supported(lang string) bool { return lang == "tr" || lang == "en" }

// SupportedLanguages are the languages format version 1 formats values in.
var SupportedLanguages = []string{"en", "tr"}

func declErr(field, format string, args ...any) *apperr.Error {
	return apperr.New(http.StatusBadRequest, "placeholder_declaration_invalid", "placeholders: "+format, args...).
		With("field", field)
}

// Normalize validates the declaration and fills in defaults (max_length,
// display), so the stored declaration says everything rendering depends
// on. Examples are re-encoded in a compact form. Errors are 400
// placeholder_declaration_invalid with `field` (and `name` for an item).
func (d *Declaration) Normalize() error {
	if d.FormatVersion != FormatVersion1 {
		return declErr("format_version", "format_version must be %d", FormatVersion1)
	}
	if d.Items == nil {
		d.Items = []Item{}
	}
	if len(d.Items) > MaxItems {
		return declErr("items", "at most %d placeholders per version", MaxItems)
	}
	seen := map[string]bool{}
	for i := range d.Items {
		it := &d.Items[i]
		f := fmt.Sprintf("items[%d]", i)
		if !ValidName(it.Name) {
			return declErr(f+".name", "name must be a lowercase letter followed by up to 39 lowercase letters, digits or underscores")
		}
		if seen[it.Name] {
			return declErr(f+".name", "%q is declared twice", it.Name).With("name", it.Name)
		}
		seen[it.Name] = true
		if err := it.normalize(f); err != nil {
			return err.With("name", it.Name)
		}
	}
	return nil
}

func (it *Item) normalize(f string) *apperr.Error {
	if it.Type != TypeText && it.MaxLength != 0 {
		return declErr(f+".max_length", "max_length is for text placeholders")
	}
	if it.Type != TypeMoney && it.Currencies != nil {
		return declErr(f+".currencies", "currencies are for money placeholders")
	}
	if it.Type != TypeEnum && it.Options != nil {
		return declErr(f+".options", "options are for enum placeholders")
	}
	if it.Type != TypeMoney && it.Type != TypeDate && it.Display != "" {
		return declErr(f+".display", "display is for money and date placeholders")
	}
	switch it.Type {
	case TypeText:
		if it.MaxLength == 0 {
			it.MaxLength = DefaultMaxLength
		}
		if it.MaxLength < 1 || it.MaxLength > MaxMaxLength {
			return declErr(f+".max_length", "max_length must be between 1 and %d", MaxMaxLength)
		}
	case TypeInteger:
	case TypeMoney:
		if it.Display == "" {
			it.Display = DisplayStandard
		}
		if it.Display != DisplayStandard {
			return declErr(f+".display", "display of a money placeholder must be standard")
		}
		if len(it.Currencies) == 0 || len(it.Currencies) > MaxCurrencies {
			return declErr(f+".currencies", "list between 1 and %d currencies", MaxCurrencies)
		}
		for j, c := range it.Currencies {
			if _, ok := currencyDecimals[c]; !ok {
				return declErr(fmt.Sprintf("%s.currencies[%d]", f, j), "currency %q is not supported", c)
			}
			if slices.Contains(it.Currencies[:j], c) {
				return declErr(fmt.Sprintf("%s.currencies[%d]", f, j), "currency %q is listed twice", c)
			}
		}
	case TypeDate:
		if it.Display == "" {
			it.Display = DisplayLong
		}
		if it.Display != DisplayLong && it.Display != DisplayISO {
			return declErr(f+".display", "display of a date placeholder must be long or iso")
		}
	case TypeEnum:
		if len(it.Options) == 0 || len(it.Options) > MaxOptions {
			return declErr(f+".options", "list between 1 and %d options", MaxOptions)
		}
		keys := map[string]bool{}
		for j, o := range it.Options {
			of := fmt.Sprintf("%s.options[%d]", f, j)
			if !optionKeyRe.MatchString(o.Key) {
				return declErr(of+".key", "an option key is up to 40 lowercase letters, digits or underscores")
			}
			if keys[o.Key] {
				return declErr(of+".key", "option %q is listed twice", o.Key)
			}
			keys[o.Key] = true
			if len(o.Labels) == 0 {
				return declErr(of+".labels", "option %q needs a label per language", o.Key)
			}
			for _, lang := range slices.Sorted(maps.Keys(o.Labels)) {
				if !Supported(lang) {
					return declErr(of+".labels", "labels are for the languages %s", strings.Join(SupportedLanguages, " and ")).
						With("language", lang)
				}
				if reason := textProblem(o.Labels[lang], MaxLabelLength); reason != "" {
					return declErr(of+".labels."+lang, "the %s label of option %q is not valid (%s)", lang, o.Key, reason).
						With("reason", reason)
				}
			}
		}
	default:
		return declErr(f+".type", "type must be text, integer, money, date or enum")
	}
	if len(it.Labels) == 0 {
		it.Labels = nil
	}
	for _, lang := range slices.Sorted(maps.Keys(it.Labels)) {
		if !Supported(lang) {
			return declErr(f+".labels", "labels are for the languages %s", strings.Join(SupportedLanguages, " and ")).
				With("language", lang)
		}
		reason := textProblem(it.Labels[lang], MaxItemLabelLength)
		if reason == "" && (strings.Contains(it.Labels[lang], "{{") || strings.Contains(it.Labels[lang], "}}")) {
			// A label is shown where the placeholder stands: it must not look like one.
			reason = ReasonBraces
		}
		if reason != "" {
			return declErr(f+".labels."+lang, "the %s label of {{%s}} is not valid (%s)", lang, it.Name, reason).
				With("reason", reason).With("language", lang)
		}
	}
	if len(it.Example) > 0 && !bytes.Equal(bytes.TrimSpace(it.Example), []byte("null")) {
		v, reason := it.parse(it.Example)
		if reason != "" {
			return declErr(f+".example", "the example is not a valid %s value (%s)", it.Type, reason).With("reason", reason)
		}
		it.Example = v.json()
	} else {
		it.Example = nil
	}
	return nil
}

// CheckLabelLanguages reports a placeholder label in a language that is not
// one of langs (the workspace's languages) as 400
// placeholder_declaration_invalid. Normalize checks everything else.
func (d *Declaration) CheckLabelLanguages(langs []string) error {
	if d == nil {
		return nil
	}
	for i, it := range d.Items {
		for _, lang := range slices.Sorted(maps.Keys(it.Labels)) {
			if !slices.Contains(langs, lang) {
				return declErr(fmt.Sprintf("items[%d].labels", i), "%s is not a language of this workspace", lang).
					With("name", it.Name).With("language", lang)
			}
		}
	}
	return nil
}

// LabelsMissing returns the enum options of the declaration that have no
// label in lang, as name/key pairs.
func (d *Declaration) LabelsMissing(lang string) (name, key string, missing bool) {
	if d == nil {
		return "", "", false
	}
	for _, it := range d.Items {
		for _, o := range it.Options {
			if _, ok := o.Labels[lang]; !ok {
				return it.Name, o.Key, true
			}
		}
	}
	return "", "", false
}

// textProblem returns why s cannot be a text value or label of at most max
// characters, or "" when it can.
func textProblem(s string, max int) string {
	switch {
	case s == "":
		return ReasonEmpty
	case !utf8.ValidString(s):
		return ReasonNotText
	case strings.ContainsRune(s, utf8.RuneError):
		return ReasonReplacementCharacter
	case strings.IndexFunc(s, isControl) >= 0:
		return ReasonControlCharacter
	case strings.IndexFunc(s, isFormat) >= 0:
		return ReasonFormatCharacter
	case strings.TrimSpace(s) != s:
		return ReasonSurroundingSpace
	case utf8.RuneCountInString(s) > max:
		return ReasonTooLong
	}
	return ""
}

// isFormat covers the invisible format characters (Unicode category Cf):
// bidirectional controls such as U+202E, which can make a text read
// differently from its bytes, zero-width characters, the soft hyphen and
// U+FEFF.
func isFormat(r rune) bool { return unicode.Is(unicode.Cf, r) }

// isControl covers C0, DEL, C1 and the line and paragraph separators.
func isControl(r rune) bool {
	return unicode.IsControl(r) || r == ' ' || r == ' '
}
