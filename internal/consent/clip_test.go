package consent

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestClipTextCutsCharactersNotBytes(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		want string
	}{
		{"abc", 5, "abc"},
		{"abcdef", 3, "abc"},
		{"çğüşöı", 4, "çğüş"},
		{"日本語テキスト", 3, "日本語"},
		{"a\x00b", 5, "a�b"},
		{"a\xffb", 5, "a�b"},
		{"", 3, ""},
	}
	for _, c := range cases {
		got := clipText(c.in, c.n)
		if got != c.want || !utf8.ValidString(got) {
			t.Errorf("clipText(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
	// Cutting at a byte count split a two-byte letter whenever the text did
	// not start on an even byte, leaving invalid UTF-8 that PostgreSQL refused.
	long := strings.Repeat("ş", 600)
	if got := clipText(long, 512); utf8.RuneCountInString(got) != 512 || !utf8.ValidString(got) {
		t.Fatalf("long text: %d characters, valid=%v", utf8.RuneCountInString(got), utf8.ValidString(got))
	}
	odd := "x" + strings.Repeat("ş", 600)
	if got := clipText(odd, 64); utf8.RuneCountInString(got) != 64 || !utf8.ValidString(got) {
		t.Fatalf("odd offset: %q", got)
	}
}
