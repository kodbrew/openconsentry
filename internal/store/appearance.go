package store

import (
	"context"
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// ThemeColors are the colour tokens of one mode (light or dark) of the SDKs'
// consent screens, each "#RRGGBB". An empty value is unset: the SDK uses its
// default. The JSON names are snake_case like every other API field; each
// SDK maps them to its own names (accentForeground in TypeScript, and so on).
type ThemeColors struct {
	Accent           string `json:"accent,omitempty"`
	AccentForeground string `json:"accent_foreground,omitempty"`
	Background       string `json:"background,omitempty"`
	Surface          string `json:"surface,omitempty"`
	Text             string `json:"text,omitempty"`
	SecondaryText    string `json:"secondary_text,omitempty"`
	Border           string `json:"border,omitempty"`
	Error            string `json:"error,omitempty"`
}

// fields lists the tokens in a fixed order with their JSON names.
func (c *ThemeColors) fields() []struct {
	name string
	v    *string
} {
	return []struct {
		name string
		v    *string
	}{
		{"accent", &c.Accent}, {"accent_foreground", &c.AccentForeground}, {"background", &c.Background},
		{"surface", &c.Surface}, {"text", &c.Text}, {"secondary_text", &c.SecondaryText}, {"border", &c.Border},
		{"error", &c.Error},
	}
}

func (c *ThemeColors) empty() bool {
	return c == nil || *c == ThemeColors{}
}

// Appearance is a workspace's theme for the SDKs' consent screens, as the
// client API returns it in "theme". Only the keys that are set appear; with
// nothing set it is {}. The SDKs merge it per token: a value set in the app's
// code wins, then this, then the SDK's default.
type Appearance struct {
	Light *ThemeColors `json:"light,omitempty"`
	Dark  *ThemeColors `json:"dark,omitempty"`
	// CornerRadius is in dp, pt or px: 0 to 24.
	CornerRadius *float64 `json:"corner_radius,omitempty"`
	// FontFamily names a font the app already has; it is never downloaded.
	FontFamily string `json:"font_family,omitempty"`
}

var (
	hexColorRe = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	// A font family name: letters, digits, spaces, dots, dashes and
	// underscores, so it is safe inside CSS and native font lookups.
	fontFamilyRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._-]*$`)
)

// Normalize validates an appearance and puts it in its stored form: colours
// in upper case, empty modes dropped, the font name trimmed.
func (a *Appearance) Normalize() error {
	for _, m := range []struct {
		name string
		c    **ThemeColors
	}{{"light", &a.Light}, {"dark", &a.Dark}} {
		c := *m.c
		if c == nil {
			continue
		}
		for _, f := range c.fields() {
			*f.v = strings.TrimSpace(*f.v)
			if *f.v == "" {
				continue
			}
			if !hexColorRe.MatchString(*f.v) {
				return apperr.Invalid("%s.%s must be a colour like #0E7A6D", m.name, f.name).With("field", m.name+"."+f.name)
			}
			*f.v = strings.ToUpper(*f.v)
		}
		if c.empty() {
			*m.c = nil
		}
	}
	if r := a.CornerRadius; r != nil && (math.IsNaN(*r) || *r < 0 || *r > 24) {
		return apperr.Invalid("corner_radius must be between 0 and 24").With("field", "corner_radius")
	}
	a.FontFamily = strings.TrimSpace(a.FontFamily)
	if a.FontFamily != "" && (utf8.RuneCountInString(a.FontFamily) > 100 || !fontFamilyRe.MatchString(a.FontFamily)) {
		return apperr.Invalid("font_family must be a font name of at most 100 letters, digits, spaces, dots, dashes or underscores").
			With("field", "font_family")
	}
	return nil
}

// flat lists every key of an appearance with its value ("" when unset), in a
// fixed order: light.*, dark.*, corner_radius, font_family.
func (a Appearance) flat() [][2]string {
	var out [][2]string
	for _, m := range []struct {
		name string
		c    *ThemeColors
	}{{"light", a.Light}, {"dark", a.Dark}} {
		c := m.c
		if c == nil {
			c = &ThemeColors{}
		}
		for _, f := range c.fields() {
			out = append(out, [2]string{m.name + "." + f.name, *f.v})
		}
	}
	r := ""
	if a.CornerRadius != nil {
		b, _ := json.Marshal(*a.CornerRadius)
		r = string(b)
	}
	return append(out, [2]string{"corner_radius", r}, [2]string{"font_family", a.FontFamily})
}

// ChangedKeys names the keys whose values differ between two appearances,
// such as "light.accent" or "corner_radius".
func ChangedKeys(before, after Appearance) []string {
	b, a := before.flat(), after.flat()
	changed := []string{}
	for i := range b {
		if b[i][1] != a[i][1] {
			changed = append(changed, b[i][0])
		}
	}
	return changed
}

// SetWorkspaceAppearance replaces a workspace's appearance and returns the
// one it had before.
func (s *Store) SetWorkspaceAppearance(ctx context.Context, q Q, id uuid.UUID, a Appearance) (before, after Appearance, err error) {
	if err := a.Normalize(); err != nil {
		return before, after, err
	}
	if err := q.QueryRow(ctx, `SELECT appearance FROM workspaces WHERE id = $1 FOR UPDATE`, id).Scan(&before); err != nil {
		return before, after, notFound(err, "workspace")
	}
	raw, err := json.Marshal(a)
	if err != nil {
		return before, after, err
	}
	if _, err := q.Exec(ctx, `UPDATE workspaces SET appearance = $2::jsonb WHERE id = $1`, id, string(raw)); err != nil {
		return before, after, err
	}
	return before, a, nil
}
