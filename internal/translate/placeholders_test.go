package translate

import (
	"context"
	"regexp"
	"strings"
	"testing"
)

// fakeProvider "translates" by upper-casing the text outside tags and
// rewriting the markers the way a provider might: other quotes, other
// attribute order, extra spaces.
type fakeProvider struct{ sent string }

func (f *fakeProvider) Name() string { return "fake" }

var textRe = regexp.MustCompile(`>[^<]*<`)

func (f *fakeProvider) Translate(_ context.Context, req Request) (Result, error) {
	f.sent = req.HTML
	out := strings.ReplaceAll(req.HTML, `<span translate="no" data-oc-ph="1">`, `<span data-oc-ph='1'  translate="no" >`)
	out = textRe.ReplaceAllStringFunc(out, func(s string) string {
		if strings.Contains(s, "{{") {
			return s // translate="no" content stays as it is
		}
		return strings.ToUpper(s)
	})
	return Result{Title: req.Title, HTML: out}, nil
}

func TestTranslateProtectsPlaceholders(t *testing.T) {
	f := &fakeProvider{}
	s := &Service{providers: map[string]Provider{"fake": f}}
	in := `<p>price {{price}} for <b>{{product}}</b>, again {{price}}; not {{ a }} or {{Bad}}</p>`
	res, err := s.Translate(context.Background(), "fake", Request{From: "en", To: "tr", Title: "T", HTML: in})
	if err != nil {
		t.Fatal(err)
	}
	wantSent := `<p>price <span translate="no" data-oc-ph="0">{{price}}</span> for <b><span translate="no" data-oc-ph="1">{{product}}</span></b>, ` +
		`again <span translate="no" data-oc-ph="2">{{price}}</span>; not {{ a }} or {{Bad}}</p>`
	if f.sent != wantSent {
		t.Errorf("sent\n %s\nwant\n %s", f.sent, wantSent)
	}
	want := `<p>PRICE {{price}} FOR <b>{{product}}</b>, AGAIN {{price}}; not {{ a }} or {{Bad}}</p>`
	if res.HTML != want {
		t.Errorf("got\n %s\nwant\n %s", res.HTML, want)
	}
}

func TestRestoreIgnoresUnknownMarkers(t *testing.T) {
	got := restorePlaceholders(`<span data-oc-ph="7">x</span> <span translate="no" data-oc-ph="0">y</span>`, []string{"{{a}}"})
	if got != `<span data-oc-ph="7">x</span> {{a}}` {
		t.Errorf("got %s", got)
	}
}

// Only text is rewritten: a {{name}} in a tag or an attribute stays as it is.
func TestProtectOnlyText(t *testing.T) {
	in := `<p><a href="https://example.test/?p={{price}}" rel="noreferrer noopener" target="_blank">{{price}}</a> &amp; {{count}}</p>`
	got, tokens := protectPlaceholders(in)
	want := `<p><a href="https://example.test/?p={{price}}" rel="noreferrer noopener" target="_blank">` +
		`<span translate="no" data-oc-ph="0">{{price}}</span></a> &amp; <span translate="no" data-oc-ph="1">{{count}}</span></p>`
	if got != want || len(tokens) != 2 {
		t.Errorf("got %s %v", got, tokens)
	}
	if back := restorePlaceholders(got, tokens); back != in {
		t.Errorf("round trip: %s", back)
	}
	if got, tokens := protectPlaceholders(`<p>plain</p>`); got != `<p>plain</p>` || tokens != nil {
		t.Errorf("plain: %s %v", got, tokens)
	}
}
