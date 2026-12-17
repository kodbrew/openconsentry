package store

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAppearanceNormalize(t *testing.T) {
	r := 6.5
	a := Appearance{Light: &ThemeColors{Accent: " #0e7a6d ", Text: ""}, Dark: &ThemeColors{}, CornerRadius: &r, FontFamily: "  IBM Plex Sans "}
	if err := a.Normalize(); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(a)
	if string(b) != `{"light":{"accent":"#0E7A6D"},"corner_radius":6.5,"font_family":"IBM Plex Sans"}` {
		t.Fatalf("normalized: %s", b)
	}
	if b, _ := json.Marshal(Appearance{}); string(b) != `{}` {
		t.Fatalf("empty: %s", b)
	}
	for _, f := range []string{"Noto Sans JP", "SF Pro Text", "Roboto_Flex", "Source Serif 4", "İnter", "Font.Regular-1"} {
		a := Appearance{FontFamily: f}
		if err := a.Normalize(); err != nil {
			t.Fatalf("%q refused: %v", f, err)
		}
	}
	zero, max, over := 0.0, 24.0, 24.01
	for name, a := range map[string]Appearance{
		"bad hex":        {Dark: &ThemeColors{Error: "#12345G"}},
		"eight digits":   {Light: &ThemeColors{Border: "#11223344"}},
		"radius over":    {CornerRadius: &over},
		"font quote":     {FontFamily: `Inter"`},
		"font slash":     {FontFamily: `Inter/Bold`},
		"font brace":     {FontFamily: `x}body{color:red`},
		"font dash lead": {FontFamily: `-apple-system`},
		"font too long":  {FontFamily: strings.Repeat("ş", 101)},
	} {
		if err := a.Normalize(); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	for _, r := range []*float64{&zero, &max} {
		if err := (&Appearance{CornerRadius: r}).Normalize(); err != nil {
			t.Fatalf("radius %v refused", *r)
		}
	}
	if err := (&Appearance{FontFamily: strings.Repeat("ş", 100)}).Normalize(); err != nil {
		t.Fatalf("100 characters refused: %v", err)
	}
}

func TestChangedKeys(t *testing.T) {
	r8, r12 := 8.0, 12.0
	before := Appearance{Light: &ThemeColors{Accent: "#0E7A6D"}, CornerRadius: &r8}
	after := Appearance{Light: &ThemeColors{Accent: "#0E7A6D", Surface: "#FFFFFF"}, Dark: &ThemeColors{Accent: "#3FB9A7"}, CornerRadius: &r12, FontFamily: "Inter"}
	if got := strings.Join(ChangedKeys(before, after), ","); got != "light.surface,dark.accent,corner_radius,font_family" {
		t.Fatalf("changed: %s", got)
	}
	if got := ChangedKeys(after, after); len(got) != 0 {
		t.Fatalf("same: %v", got)
	}
	if got := strings.Join(ChangedKeys(before, Appearance{}), ","); got != "light.accent,corner_radius" {
		t.Fatalf("reset: %s", got)
	}
}
