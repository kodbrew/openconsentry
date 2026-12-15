package translate

import (
	"context"
	"html"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// DeepL's API (v2 translate, v3 languages). The key goes in the
// "Authorization: DeepL-Auth-Key …" header. Free keys end in ":fx" and use
// api-free.deepl.com (see config).
type deepL struct {
	key, base string
	hc        *http.Client

	mu        sync.Mutex
	langs     []deepLLang
	fetchedAt time.Time
	failedAt  time.Time
}

type deepLLang struct {
	Lang   string `json:"lang"`
	Source bool   `json:"usable_as_source"`
	Target bool   `json:"usable_as_target"`
}

func newDeepL(key, base string, hc *http.Client) *deepL {
	return &deepL{key: key, base: base, hc: hc}
}

func (d *deepL) Name() string { return "deepl" }

func (d *deepL) header() http.Header {
	h := http.Header{}
	h.Set("Authorization", "DeepL-Auth-Key "+d.key)
	return h
}

// DeepL translates into regional variants of some languages only. These are
// the variants used for a plain two-letter target code.
var deepLTargetVariant = map[string]string{
	"en": "en-GB", // British English
	"pt": "pt-PT", // European Portuguese
	"zh": "zh-Hans",
}

// Workspace codes that DeepL knows under another name.
var deepLAlias = map[string]string{"no": "nb"}

// languages returns DeepL's language list, cached for a day. It returns nil
// when the list cannot be fetched; DeepL then judges the codes itself.
func (d *deepL) languages(ctx context.Context) []deepLLang {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.langs != nil && time.Since(d.fetchedAt) < 24*time.Hour {
		return d.langs
	}
	if time.Since(d.failedAt) < 5*time.Minute {
		return d.langs
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.base+"/v3/languages?resource=translate_text", nil)
	if err != nil {
		return d.langs
	}
	req.Header = d.header()
	var out []deepLLang
	if err := doJSON(d.hc, req, &out); err != nil || len(out) == 0 {
		d.failedAt = time.Now()
		return d.langs
	}
	d.langs, d.fetchedAt = out, time.Now()
	return d.langs
}

// codes maps workspace language codes to DeepL source and target codes.
func (d *deepL) codes(ctx context.Context, from, to string) (string, string, error) {
	if a, ok := deepLAlias[from]; ok {
		from = a
	}
	if a, ok := deepLAlias[to]; ok {
		to = a
	}
	langs := d.languages(ctx)
	if langs == nil {
		tgt := to
		if v, ok := deepLTargetVariant[to]; ok {
			tgt = v
		}
		return strings.ToUpper(from), strings.ToUpper(tgt), nil
	}
	src := ""
	for _, l := range langs {
		if l.Source && strings.EqualFold(l.Lang, from) {
			src = l.Lang
		}
	}
	if src == "" {
		return "", "", &UnsupportedError{Provider: d.Name(), Language: from}
	}
	target := func(code string) string {
		for _, l := range langs {
			if l.Target && strings.EqualFold(l.Lang, code) {
				return l.Lang
			}
		}
		return ""
	}
	tgt := ""
	if v, ok := deepLTargetVariant[to]; ok {
		tgt = target(v)
	}
	if tgt == "" {
		tgt = target(to)
	}
	if tgt == "" {
		var variants []string
		for _, l := range langs {
			if l.Target && strings.HasPrefix(strings.ToLower(l.Lang), to+"-") {
				variants = append(variants, l.Lang)
			}
		}
		sort.Strings(variants)
		if len(variants) > 0 {
			tgt = variants[0]
		}
	}
	if tgt == "" {
		return "", "", &UnsupportedError{Provider: d.Name(), Language: to}
	}
	return src, tgt, nil
}

func (d *deepL) Translate(ctx context.Context, req Request) (Result, error) {
	src, tgt, err := d.codes(ctx, req.From, req.To)
	if err != nil {
		return Result{}, err
	}
	// Both texts go in one call with HTML tag handling; the title is escaped
	// so it reads as plain text and comes back as plain text.
	var texts []string
	titleAt, htmlAt := -1, -1
	if strings.TrimSpace(req.Title) != "" {
		titleAt = len(texts)
		texts = append(texts, html.EscapeString(req.Title))
	}
	if strings.TrimSpace(req.HTML) != "" {
		htmlAt = len(texts)
		texts = append(texts, req.HTML)
	}
	if len(texts) == 0 {
		return Result{}, nil
	}
	body := map[string]any{
		"text":                 texts,
		"source_lang":          src,
		"target_lang":          tgt,
		"tag_handling":         "html",
		"tag_handling_version": "v2",
	}
	var out struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := postJSON(ctx, d.hc, d.Name(), d.base+"/v2/translate", d.header(), body, &out); err != nil {
		return Result{}, err
	}
	if len(out.Translations) != len(texts) {
		return Result{}, &ProviderError{Provider: d.Name(), Status: http.StatusOK, Reason: ReasonBadResponse}
	}
	var res Result
	if titleAt >= 0 {
		res.Title = PlainText(out.Translations[titleAt].Text)
	}
	if htmlAt >= 0 {
		res.HTML = out.Translations[htmlAt].Text
	}
	return res, nil
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

// PlainText turns a short HTML-escaped string back into plain text, dropping
// any tags.
func PlainText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tagRe.ReplaceAllString(s, ""))), " ")
}
