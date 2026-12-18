package placeholder

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/htmlsafe"
)

// sample is a declaration with every type, as an API client would send it.
const sample = `{"format_version":1,"items":[
	{"name":"product","type":"text","required":true,"max_length":100,"example":"Pro"},
	{"name":"count","type":"integer","required":true,"example":3},
	{"name":"price","type":"money","required":true,"currencies":["TRY","USD","JPY"],"example":{"currency":"TRY","minor":14900}},
	{"name":"start","type":"date","required":true,"example":"2026-12-10"},
	{"name":"start_iso","type":"date","required":true,"display":"iso"},
	{"name":"period","type":"enum","required":true,"options":[
		{"key":"month_3","labels":{"tr":"her 3 ayda bir","en":"every 3 months"}},
		{"key":"year_1","labels":{"tr":"yılda bir","en":"once a year"}}],"example":"month_3"},
	{"name":"note","type":"text","personal":true},
	{"name":"plan","type":"enum","options":[{"key":"basic","labels":{"tr":"Temel","en":"Basic"}}]}
]}`

func decl(t *testing.T, s string) *Declaration {
	t.Helper()
	var d Declaration
	dec := json.NewDecoder(strings.NewReader(s))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		t.Fatal(err)
	}
	if err := d.Normalize(); err != nil {
		t.Fatal(err)
	}
	return &d
}

func code(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	if err == nil {
		return ""
	}
	return "error: " + err.Error()
}

func details(err error) map[string]any {
	if e, ok := apperr.As(err); ok {
		return e.Details
	}
	return nil
}

func TestNormalizeFillsDefaults(t *testing.T) {
	d := decl(t, sample)
	got, _ := json.Marshal(d)
	for _, want := range []string{
		`"name":"product","type":"text","required":true,"personal":false,"example":"Pro","max_length":100`,
		`"name":"count","type":"integer","required":true,"personal":false,"example":3}`,
		`"example":{"minor":14900,"currency":"TRY"},"currencies":["TRY","USD","JPY"],"display":"standard"`,
		`"name":"start","type":"date","required":true,"personal":false,"example":"2026-12-10","display":"long"`,
		`"name":"note","type":"text","required":false,"personal":true,"max_length":200}`,
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("normalized declaration lacks %s:\n%s", want, got)
		}
	}
}

func TestNormalizeRefuses(t *testing.T) {
	item := func(s string) string { return `{"format_version":1,"items":[` + s + `]}` }
	many := make([]string, MaxItems+1)
	for i := range many {
		many[i] = fmt.Sprintf(`{"name":"v%d","type":"integer"}`, i)
	}
	for _, c := range []struct{ in, field string }{
		{`{"format_version":2,"items":[]}`, "format_version"},
		{`{"items":[]}`, "format_version"},
		{item(strings.Join(many, ",")), "items"},
		{item(`{"name":"Price","type":"integer"}`), "items[0].name"},
		{item(`{"name":"1price","type":"integer"}`), "items[0].name"},
		{item(`{"name":"` + strings.Repeat("a", 41) + `","type":"integer"}`), "items[0].name"},
		{item(`{"name":"a","type":"integer"},{"name":"a","type":"text"}`), "items[1].name"},
		{item(`{"name":"a","type":"float"}`), "items[0].type"},
		{item(`{"name":"a","type":"text","max_length":1001}`), "items[0].max_length"},
		{item(`{"name":"a","type":"text","max_length":-1}`), "items[0].max_length"},
		{item(`{"name":"a","type":"integer","max_length":10}`), "items[0].max_length"},
		{item(`{"name":"a","type":"money"}`), "items[0].currencies"},
		{item(`{"name":"a","type":"money","currencies":["XYZ"]}`), "items[0].currencies[0]"},
		{item(`{"name":"a","type":"money","currencies":["TRY","TRY"]}`), "items[0].currencies[1]"},
		{item(`{"name":"a","type":"money","currencies":["TRY"],"display":"long"}`), "items[0].display"},
		{item(`{"name":"a","type":"text","currencies":["TRY"]}`), "items[0].currencies"},
		{item(`{"name":"a","type":"date","display":"short"}`), "items[0].display"},
		{item(`{"name":"a","type":"enum"}`), "items[0].options"},
		{item(`{"name":"a","type":"enum","options":[{"key":"x","labels":{}}]}`), "items[0].options[0].labels"},
		{item(`{"name":"a","type":"enum","options":[{"key":"x","labels":{"de":"X"}}]}`), "items[0].options[0].labels"},
		{item(`{"name":"a","type":"enum","options":[{"key":"x","labels":{"en":" X"}}]}`), "items[0].options[0].labels.en"},
		{item(`{"name":"a","type":"enum","options":[{"key":"x","labels":{"en":"every \u202e3 months"}}]}`), "items[0].options[0].labels.en"},
		{item(`{"name":"a","type":"enum","options":[{"key":"X","labels":{"en":"X"}}]}`), "items[0].options[0].key"},
		{item(`{"name":"a","type":"enum","options":[{"key":"x","labels":{"en":"X"}},{"key":"x","labels":{"en":"Y"}}]}`), "items[0].options[1].key"},
		{item(`{"name":"a","type":"integer","options":[]}`), "items[0].options"},
		{item(`{"name":"a","type":"integer","example":"3"}`), "items[0].example"},
		{item(`{"name":"a","type":"integer","example":1.5}`), "items[0].example"},
		{item(`{"name":"a","type":"text","max_length":3,"example":"abcd"}`), "items[0].example"},
		{item(`{"name":"a","type":"money","currencies":["TRY"],"example":{"minor":1,"currency":"USD"}}`), "items[0].example"},
		{item(`{"name":"a","type":"date","example":"2026-02-30"}`), "items[0].example"},
		{item(`{"name":"a","type":"enum","options":[{"key":"x","labels":{"en":"X"}}],"example":"y"}`), "items[0].example"},
		// Labels of a placeholder: en and tr, up to 60 characters of plain text.
		{item(`{"name":"a","type":"integer","labels":{"de":"Preis"}}`), "items[0].labels"},
		{item(`{"name":"a","type":"integer","labels":{"en":"` + strings.Repeat("x", MaxItemLabelLength+1) + `"}}`), "items[0].labels.en"},
		{item(`{"name":"a","type":"integer","labels":{"tr":"Fiyat\u0007"}}`), "items[0].labels.tr"},
		{item(`{"name":"a","type":"integer","labels":{"tr":"Fi\u200byat"}}`), "items[0].labels.tr"},
		{item(`{"name":"a","type":"integer","labels":{"en":""}}`), "items[0].labels.en"},
		{item(`{"name":"a","type":"integer","labels":{"en":"Price {{a}}"}}`), "items[0].labels.en"},
	} {
		var d Declaration
		if err := json.Unmarshal([]byte(c.in), &d); err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		err := d.Normalize()
		if code(err) != "placeholder_declaration_invalid" || details(err)["field"] != c.field {
			t.Errorf("%s: got %v %v, want field %s", c.in, err, details(err), c.field)
		}
	}
}

func TestCheck(t *testing.T) {
	d := decl(t, sample)
	ok := func(body string) []string {
		t.Helper()
		used, err := Check(d, "en", "Title", htmlsafe.Sanitize(body))
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		return used
	}
	if got := ok(`<p>{{price}} for {{product}}, again {{price}}</p>`); !reflect.DeepEqual(got, []string{"price", "product"}) {
		t.Errorf("used %v", got)
	}
	if got := ok(`<p>No placeholders, { and } alone are fine.</p>`); got != nil {
		t.Errorf("used %v", got)
	}
	if got := ok(`<p><a href="https://example.test/">see {{product}}</a> <b>{{count}}</b></p>`); !reflect.DeepEqual(got, []string{"product", "count"}) {
		t.Errorf("used %v", got)
	}

	for _, c := range []struct{ title, body, name, reason string }{
		{"T", `<p>{{price}} {{total}}</p>`, "total", ReasonUndeclared},
		{"T", `<p>{{ price }}</p>`, " price ", ReasonBadName},
		{"T", `<p>{{Price}}</p>`, "Price", ReasonBadName},
		{"T", `<p>{{{price}}}</p>`, "{price", ReasonBadName},
		{"T", `<p>{{price</p>`, "price", ReasonUnclosed},
		{"T", `<p>{{price</p><p>{{count}}</p>`, "price", ReasonUnclosed},
		{"T", `<p>price}}</p>`, "", ReasonUnopened},
		{"T", `<p>{{price}} }}</p>`, "", ReasonUnopened},
		{"T", `<p>{{pro<b>duct</b>}}</p>`, "product", ReasonSplit},
		{"T", `<p>{{pri<em>c</em>e}}</p>`, "price", ReasonSplit},
		{"T", `<p><a href="https://example.test/?p={{price}}">x</a></p>`, "price", ReasonInAttribute},
		{"T", `<p><a href="https://example.test/{{price}}">x</a></p>`, "", ReasonInAttribute},
		{"Price {{price}}", `<p>{{price}}</p>`, "", ReasonInTitle},
		{"Price }}", `<p>x</p>`, "", ReasonInTitle},
	} {
		_, err := Check(d, "en", c.title, htmlsafe.Sanitize(c.body))
		det := details(err)
		if code(err) != "placeholder_malformed" || det["reason"] != c.reason || (c.name != "" && det["name"] != c.name) ||
			det["language"] != "en" {
			t.Errorf("%s | %s: got %v %v, want %s %q", c.title, c.body, err, det, c.reason, c.name)
		}
		if e, _ := apperr.As(err); e != nil && e.Status != 422 {
			t.Errorf("status %d", e.Status)
		}
	}

	// Without a declaration the text is never rendered and not checked:
	// braces are plain text, in the body and in the title.
	for _, body := range []string{`<p>{{price}}</p>`, `<p>}} alone</p>`, `<pre>{"a":{"b":1}}</pre>`, `<p>{{pro<b>duct</b>}}</p>`} {
		if used, err := Check(nil, "en", "T {{x}}", htmlsafe.Sanitize(body)); err != nil || used != nil {
			t.Errorf("no declaration, %s: %v %v", body, used, err)
		}
		if used, err := Check(&Declaration{FormatVersion: 1, Items: []Item{}}, "en", "T", htmlsafe.Sanitize(body)); err != nil || used != nil {
			t.Errorf("empty declaration, %s: %v %v", body, used, err)
		}
	}

	// At most MaxOccurrences placeholders per text, repeats included.
	if _, err := Check(d, "en", "T", "<p>"+strings.Repeat("{{count}} ", MaxOccurrences)+"</p>"); err != nil {
		t.Errorf("%d placeholders: %v", MaxOccurrences, err)
	}
	_, err := Check(d, "en", "T", "<p>"+strings.Repeat("{{count}} ", MaxOccurrences+1)+"</p>")
	if code(err) != "placeholder_malformed" || details(err)["reason"] != ReasonTooMany {
		t.Errorf("%d placeholders: %v %v", MaxOccurrences+1, err, details(err))
	}
}

func TestCheckLanguage(t *testing.T) {
	d := decl(t, `{"format_version":1,"items":[{"name":"a","type":"integer"},{"name":"b","type":"enum",
		"options":[{"key":"x","labels":{"tr":"X"}}]}]}`)
	if err := CheckLanguage(d, "tr", []string{"b", "a"}); err != nil {
		t.Errorf("complete: %v", err)
	}
	err := CheckLanguage(d, "tr", []string{"b"})
	if code(err) != "placeholder_language_mismatch" || details(err)["reason"] != ReasonMissing ||
		!reflect.DeepEqual(details(err)["missing"], []string{"a"}) {
		t.Errorf("missing: %v %v", err, details(err))
	}
	if err := CheckLanguage(d, "en", []string{"a", "b"}); code(err) != "placeholder_language_mismatch" ||
		details(err)["reason"] != ReasonMissingLabel || details(err)["name"] != "b" {
		t.Errorf("missing label: %v %v", err, details(err))
	}
	if err := CheckLanguage(d, "de", []string{"a", "b"}); code(err) != "placeholder_language_mismatch" ||
		details(err)["reason"] != ReasonUnsupportedLan {
		t.Errorf("unsupported: %v %v", err, details(err))
	}
	if err := CheckLanguage(nil, "de", nil); err != nil {
		t.Errorf("no declaration: %v", err)
	}
}

const goldenBody = `<p>Ürün: {{product}}, adet {{count}}, fiyat {{price}}, tarih {{start}} / {{start_iso}}, dönem {{period}}, not: {{note}}.</p>`

const goldenValues = `{"product":"Pro & \"Plus\"","count":1490,"price":{"minor":149000,"currency":"TRY"},
	"start":"2026-12-10","start_iso":"2026-12-10","period":"month_3"}`

// Golden renders: fixed inputs give these exact bytes and hashes, in both
// languages, for every type. They must never change for format version 1.
func TestRenderGolden(t *testing.T) {
	d := decl(t, sample)
	for _, c := range []struct{ lang, html, sha string }{
		{"tr", `<p>Ürün: Pro &amp; &#34;Plus&#34;, adet 1.490, fiyat 1.490,00 TL, tarih 10 Aralık 2026 / 2026-12-10, dönem her 3 ayda bir, not: .</p>`,
			"69ca464c6bb238158cd095e6978c47b039cd0601fcc352a7c830101daaaa0f66"},
		{"en", `<p>Ürün: Pro &amp; &#34;Plus&#34;, adet 1,490, fiyat TRY 1,490.00, tarih 10 December 2026 / 2026-12-10, dönem every 3 months, not: .</p>`,
			"03cea9e8dc46af9d74662790b7fbe548d9e6a6eaeb6ac8b8a605a8591949de5f"},
	} {
		r, err := Render([]byte(goldenBody), d, []byte(goldenValues), c.lang)
		if err != nil {
			t.Fatalf("%s: %v", c.lang, err)
		}
		if string(r.HTML) != c.html || r.SHA256 != c.sha {
			t.Errorf("%s:\n got %s %s\nwant %s %s", c.lang, r.HTML, r.SHA256, c.html, c.sha)
		}
	}
}

func TestFormatTables(t *testing.T) {
	d := decl(t, `{"format_version":1,"items":[
		{"name":"n","type":"integer"},
		{"name":"m","type":"money","currencies":["TRY","USD","JPY","KWD","EUR"]},
		{"name":"d","type":"date"},
		{"name":"i","type":"date","display":"iso"}]}`)
	for _, c := range []struct{ values, tr, en string }{
		{`{"n":0}`, "0", "0"},
		{`{"n":7}`, "7", "7"},
		{`{"n":999}`, "999", "999"},
		{`{"n":1000}`, "1.000", "1,000"},
		{`{"n":-1234567}`, "-1.234.567", "-1,234,567"},
		{`{"n":9007199254740992}`, "9.007.199.254.740.992", "9,007,199,254,740,992"},
		{`{"n":-9007199254740992}`, "-9.007.199.254.740.992", "-9,007,199,254,740,992"},
		{`{"m":{"minor":0,"currency":"TRY"}}`, "0,00 TL", "TRY 0.00"},
		{`{"m":{"minor":5,"currency":"USD"}}`, "0,05 USD", "USD 0.05"},
		{`{"m":{"minor":149000,"currency":"TRY"}}`, "1.490,00 TL", "TRY 1,490.00"},
		{`{"m":{"minor":123456789,"currency":"EUR"}}`, "1.234.567,89 EUR", "EUR 1,234,567.89"},
		{`{"m":{"minor":1490,"currency":"JPY"}}`, "1.490 JPY", "JPY 1,490"},
		{`{"m":{"minor":1234,"currency":"KWD"}}`, "1,234 KWD", "KWD 1.234"},
		{`{"d":"2026-01-01"}`, "1 Ocak 2026", "1 January 2026"},
		{`{"d":"2026-02-28"}`, "28 Şubat 2026", "28 February 2026"},
		{`{"d":"2028-02-29"}`, "29 Şubat 2028", "29 February 2028"},
		{`{"d":"2026-05-09"}`, "9 Mayıs 2026", "9 May 2026"},
		{`{"d":"2026-08-31"}`, "31 Ağustos 2026", "31 August 2026"},
		{`{"d":"2026-09-15"}`, "15 Eylül 2026", "15 September 2026"},
		{`{"d":"2026-12-10"}`, "10 Aralık 2026", "10 December 2026"},
		{`{"i":"2026-12-10"}`, "2026-12-10", "2026-12-10"},
	} {
		for lang, want := range map[string]string{"tr": c.tr, "en": c.en} {
			r, err := Render([]byte(`[{{n}}{{m}}{{d}}{{i}}]`), d, []byte(c.values), lang)
			if err != nil {
				t.Fatalf("%s %s: %v", c.values, lang, err)
			}
			if got := string(r.HTML); got != "["+want+"]" {
				t.Errorf("%s %s: got %s, want [%s]", c.values, lang, got, want)
			}
		}
	}
}

// A value is escaped and never scanned for placeholders: markup and a
// {{name}} inside a value come out as text.
func TestRenderEscapesAndDoesNotRescan(t *testing.T) {
	d := decl(t, `{"format_version":1,"items":[{"name":"a","type":"text"},{"name":"b","type":"text"}]}`)
	r, err := Render([]byte(`<p>{{a}}|{{b}}</p>`), d, []byte(`{"a":"<script>alert('x')</script>{{b}}","b":"B"}`), "en")
	if err != nil {
		t.Fatal(err)
	}
	want := `<p>&lt;script&gt;alert(&#39;x&#39;)&lt;/script&gt;{{b}}|B</p>`
	if string(r.HTML) != want {
		t.Errorf("got %s, want %s", r.HTML, want)
	}
	// Enum labels are escaped too.
	d = decl(t, `{"format_version":1,"items":[{"name":"e","type":"enum","options":[{"key":"x","labels":{"en":"<b>&</b>"}}]}]}`)
	r, err = Render([]byte(`{{e}}`), d, []byte(`{"e":"x"}`), "en")
	if err != nil || string(r.HTML) != `&lt;b&gt;&amp;&lt;/b&gt;` {
		t.Errorf("enum label: %s %v", r.HTML, err)
	}
}

// Optional values left out, null or (for text) empty render as "".
func TestRenderOptionalAbsent(t *testing.T) {
	d := decl(t, sample)
	body := []byte(`[{{note}}][{{plan}}]`)
	for _, extra := range []string{``, `,"note":null,"plan":null`, `,"note":""`} {
		vals := strings.TrimSuffix(goldenValues, "}") + extra + "}"
		r, err := Render(body, d, []byte(vals), "tr")
		if err != nil || string(r.HTML) != `[][]` {
			t.Errorf("%s: %s %v", extra, r.HTML, err)
		}
	}
	r, err := Render(body, d, []byte(strings.TrimSuffix(goldenValues, "}")+`,"note":"Not","plan":"basic"}`), "en")
	if err != nil || string(r.HTML) != `[Not][Basic]` {
		t.Errorf("given: %s %v", r.HTML, err)
	}
}

// Every problem with the values is reported at once; the code is the most
// important kind and name the first of it.
func TestRenderReportsAllValueProblems(t *testing.T) {
	d := decl(t, sample)
	_, err := Render([]byte(goldenBody), d, []byte(`{"product":" x","count":1.5,"extra":1,"price":{"minor":1,"currency":"EUR"},
		"start":"2026-13-01","period":"month_4","other":2}`), "en")
	e, ok := apperr.As(err)
	if !ok || e.Code != "placeholder_missing" || e.Status != 400 || e.Details["name"] != "start_iso" {
		t.Fatalf("got %v %v", err, details(err))
	}
	if !reflect.DeepEqual(e.Details["missing"], []string{"start_iso"}) ||
		!reflect.DeepEqual(e.Details["unknown"], []string{"extra", "other"}) ||
		!reflect.DeepEqual(e.Details["invalid"], []Invalid{{"product", ReasonSurroundingSpace}, {"count", ReasonNotInteger},
			{"price", ReasonCurrencyNotAllowed}, {"start", ReasonNotDate}, {"period", ReasonNotOption}}) {
		t.Errorf("details %#v", e.Details)
	}

	full := strings.TrimSuffix(goldenValues, "}")
	_, err = Render([]byte(goldenBody), d, []byte(full+`,"extra":1,"count":"x"}`), "en")
	if code(err) != "placeholder_unknown" || details(err)["name"] != "extra" {
		t.Errorf("unknown first: %v %v", err, details(err))
	}

	for _, c := range []struct{ name, raw, reason string }{
		{"product", `"a\u0007b"`, ReasonControlCharacter},
		{"product", `"a\u0085b"`, ReasonControlCharacter},
		{"product", `"a\u2028b"`, ReasonControlCharacter},
		{"product", `"Pro \u202eanuf"`, ReasonFormatCharacter},
		{"product", `"Pro\u2066x\u2069"`, ReasonFormatCharacter},
		{"product", `"Pro\u200bPlus"`, ReasonFormatCharacter},
		{"product", `"Pro\u00adPlus"`, ReasonFormatCharacter},
		{"product", `"\ufeffPro"`, ReasonFormatCharacter},
		{"product", `"Pro\ud800"`, ReasonReplacementCharacter},
		{"product", `"Pro \ufffd"`, ReasonReplacementCharacter},
		{"price", `{"minor":1,"currency":"TRY","minor":2}`, ReasonDuplicateKey},
		{"price", `{"minor":1,"minor":2}`, ReasonDuplicateKey},
		{"product", `"x "`, ReasonSurroundingSpace},
		{"product", `""`, ReasonEmpty},
		{"product", `"` + strings.Repeat("ğ", 101) + `"`, ReasonTooLong},
		{"product", `5`, ReasonNotText},
		{"count", `9007199254740993`, ReasonOutOfRange},
		{"count", `-9007199254740993`, ReasonOutOfRange},
		{"count", `1e3`, ReasonNotInteger},
		{"count", `"3"`, ReasonNotInteger},
		{"price", `149000`, ReasonNotMoney},
		{"price", `{"minor":1}`, ReasonNotMoney},
		{"price", `{"minor":1,"currency":"TRY","x":1}`, ReasonNotMoney},
		{"price", `{"minor":-1,"currency":"TRY"}`, ReasonOutOfRange},
		{"price", `{"minor":1.5,"currency":"TRY"}`, ReasonNotMoney},
		{"start", `"2026-2-1"`, ReasonNotDate},
		{"start", `"2026-02-29"`, ReasonNotDate},
		{"start", `"2026-12-10T00:00:00Z"`, ReasonNotDate},
		{"period", `"Month_3"`, ReasonNotOption},
	} {
		var m map[string]json.RawMessage
		_ = json.Unmarshal([]byte(goldenValues), &m)
		m[c.name] = json.RawMessage(c.raw)
		b, _ := json.Marshal(m)
		_, err := Render([]byte(goldenBody), d, b, "en")
		inv, _ := details(err)["invalid"].([]Invalid)
		if code(err) != "placeholder_invalid" || details(err)["name"] != c.name || len(inv) != 1 || inv[0].Reason != c.reason {
			t.Errorf("%s=%s: got %v %v, want %s", c.name, c.raw, err, details(err), c.reason)
		}
	}

	_, err = Render([]byte(goldenBody), d, []byte(full+`,"count":2}`), "en")
	if code(err) != "placeholder_invalid" || details(err)["name"] != "count" {
		t.Errorf("duplicate key: %v %v", err, details(err))
	}
}

func TestRenderRefusesBadValuesObject(t *testing.T) {
	d := decl(t, sample)
	for _, raw := range []string{`[]`, `"x"`, `{"a":1} {}`, `{`, "{\"product\":\"\xff\"}",
		`{"note":"` + strings.Repeat("a", MaxValuesBytes) + `"}`} {
		if _, err := Render([]byte(goldenBody), d, []byte(raw), "en"); code(err) != "invalid_request" {
			t.Errorf("%.40q: %v", raw, err)
		}
	}
	if _, err := Render([]byte(goldenBody), d, []byte(goldenValues), "de"); code(err) != "invalid_request" {
		t.Errorf("language: %v", err)
	}
}

// A version without placeholders renders to its own bytes, braces included.
func TestRenderWithoutPlaceholders(t *testing.T) {
	body := []byte(`<p>Plain &amp; {{simple}} }}</p>`)
	r, err := Render(body, nil, nil, "de")
	if err != nil || string(r.HTML) != string(body) {
		t.Fatalf("%s %v", r.HTML, err)
	}
	if _, err := Render(body, nil, []byte(`{"a":1}`), "en"); code(err) != "placeholder_unknown" {
		t.Errorf("value for a version without placeholders: %v", err)
	}
}

// An enum value without a label in the language is an error, never "".
func TestRenderEnumWithoutLabel(t *testing.T) {
	d := decl(t, `{"format_version":1,"items":[{"name":"e","type":"enum","options":[{"key":"x","labels":{"tr":"X"}}]}]}`)
	if r, err := Render([]byte(`{{e}}`), d, []byte(`{"e":"x"}`), "tr"); err != nil || string(r.HTML) != "X" {
		t.Fatalf("tr: %s %v", r.HTML, err)
	}
	if _, err := Render([]byte(`{{e}}`), d, []byte(`{"e":"x"}`), "en"); code(err) != "invalid_request" || details(err)["name"] != "e" {
		t.Errorf("en: %v %v", err, details(err))
	}
	// Left out, an optional enum is "" in any language.
	if r, err := Render([]byte(`[{{e}}]`), d, nil, "en"); err != nil || string(r.HTML) != "[]" {
		t.Errorf("absent: %s %v", r.HTML, err)
	}
}

// The output size is checked before the text is built.
func TestRenderOutputLimit(t *testing.T) {
	d := decl(t, `{"format_version":1,"items":[{"name":"a","type":"text","max_length":1000}]}`)
	value := []byte(`{"a":"` + strings.Repeat("&", 100) + `"}`) // escapes to 500 bytes
	pad := func(n int) []byte { return []byte(strings.Repeat("x", n) + "{{a}}") }
	// Exactly at the limit: body without the token plus the escaped value.
	r, err := Render(pad(MaxOutputBytes-500), d, value, "en")
	if err != nil || len(r.HTML) != MaxOutputBytes {
		t.Fatalf("at the limit: %d %v", len(r.HTML), err)
	}
	_, err = Render(pad(MaxOutputBytes-499), d, value, "en")
	if e, ok := apperr.As(err); !ok || e.Code != "render_too_large" || e.Status != 400 {
		t.Errorf("over the limit: %v", err)
	}
}

// Render returns the checked values in canonical JSON: keys sorted, money
// re-encoded, absent optional values left out, nothing HTML-escaped. The
// same values in another layout (as PostgreSQL returns jsonb) give the same
// bytes.
func TestRenderValuesCanonical(t *testing.T) {
	d := decl(t, sample)
	vals := strings.TrimSuffix(goldenValues, "}") + `,"note":"a <b> & \"c\"","plan":null}`
	r, err := Render([]byte(goldenBody), d, []byte(vals), "tr")
	if err != nil {
		t.Fatal(err)
	}
	want := `{"count":1490,"note":"a <b> & \"c\"","period":"month_3","price":{"currency":"TRY","minor":149000},` +
		`"product":"Pro & \"Plus\"","start":"2026-12-10","start_iso":"2026-12-10"}`
	if string(r.Values) != want {
		t.Fatalf("values:\n got %s\nwant %s", r.Values, want)
	}
	again, err := CanonicalValues([]byte(`{"start": "2026-12-10", "price": {"minor": 149000, "currency": "TRY"}, "note": "a <b> & \"c\"",
		"count": 1490, "period": "month_3", "product": "Pro & \"Plus\"", "start_iso": "2026-12-10"}`))
	if err != nil || string(again) != want {
		t.Fatalf("re-encoded: %s %v", again, err)
	}
	for _, bad := range []string{`[]`, `null`, `"x"`, `{`} {
		if _, err := CanonicalValues([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
}

func TestLabels(t *testing.T) {
	d := &Declaration{FormatVersion: 1, Items: []Item{{Name: "price", Type: TypeInteger}, {Name: "period", Type: TypeText}}}
	for _, c := range []struct{ in, want string }{
		{`<p>{{price}}, <b>{{period}}</b> {{price}}</p>`,
			`<p><span class="oc-ph">[price]</span>, <b><span class="oc-ph">[period]</span></b> <span class="oc-ph">[price]</span></p>`},
		// A label is never scanned again, and what is not a name stays as it is.
		{`<p>{{a}}{{price}}}</p>`, `<p><span class="oc-ph">[a]</span><span class="oc-ph">[price]</span>}</p>`},
		{`<p>{{ x }} {{price}}</p>`, `<p>{{ x }} <span class="oc-ph">[price]</span></p>`},
		{`<p>{{price</p>`, `<p>{{price</p>`},
		{`<p>no tokens</p>`, `<p>no tokens</p>`},
	} {
		if got := Labels(d, c.in, "en"); got != c.want {
			t.Errorf("Labels(%s)\n got %s\nwant %s", c.in, got, c.want)
		}
	}
	// Without a declaration, braces are plain text.
	if got := Labels(nil, `<p>{{price}}</p>`, "en"); got != `<p>{{price}}</p>` {
		t.Errorf("no declaration: %s", got)
	}
	if got := Labels(&Declaration{FormatVersion: 1}, `<p>{{price}}</p>`, "en"); got != `<p>{{price}}</p>` {
		t.Errorf("empty declaration: %s", got)
	}
}

func TestLabelsUseTheLabelOfTheLanguage(t *testing.T) {
	d := decl(t, `{"format_version":1,"items":[
		{"name":"buyer","type":"text","labels":{"tr":"Alıcı adı","en":"Buyer <name> & {price}"}},
		{"name":"price","type":"integer","labels":{"tr":"Fiyat"}}]}`)
	body := `<p>{{buyer}} pays {{price}}.</p>`
	for lang, want := range map[string]string{
		"tr": `<p><span class="oc-ph">[Alıcı adı]</span> pays <span class="oc-ph">[Fiyat]</span>.</p>`,
		// Escaped, and the name when the language has no label.
		"en": `<p><span class="oc-ph">[Buyer &lt;name&gt; &amp; {price}]</span> pays <span class="oc-ph">[price]</span>.</p>`,
		"de": `<p><span class="oc-ph">[buyer]</span> pays <span class="oc-ph">[price]</span>.</p>`,
	} {
		if got := Labels(d, body, lang); got != want {
			t.Errorf("%s:\n got %s\nwant %s", lang, got, want)
		}
	}
}

func TestLabelsAreOptional(t *testing.T) {
	// A declaration from before labels, and one with an empty map, stay valid.
	for _, s := range []string{
		`{"format_version":1,"items":[{"name":"price","type":"integer"}]}`,
		`{"format_version":1,"items":[{"name":"price","type":"integer","labels":{}}]}`,
	} {
		d := decl(t, s)
		if got, _ := json.Marshal(d); strings.Contains(string(got), "labels") {
			t.Errorf("%s normalized to %s", s, got)
		}
	}
}

func TestCheckLabelLanguages(t *testing.T) {
	d := decl(t, `{"format_version":1,"items":[{"name":"price","type":"integer"},{"name":"buyer","type":"text","labels":{"tr":"Alıcı","en":"Buyer"}}]}`)
	if err := d.CheckLabelLanguages([]string{"tr", "en"}); err != nil {
		t.Fatal(err)
	}
	err := d.CheckLabelLanguages([]string{"tr"})
	if code(err) != "placeholder_declaration_invalid" || details(err)["field"] != "items[1].labels" ||
		details(err)["language"] != "en" || details(err)["name"] != "buyer" {
		t.Errorf("got %v %v", err, details(err))
	}
	if err := (*Declaration)(nil).CheckLabelLanguages(nil); err != nil {
		t.Error(err)
	}
}

func TestFormatted(t *testing.T) {
	d := decl(t, sample)
	values := []byte(`{"product":"Pro <b>","count":3,"price":{"currency":"TRY","minor":149000},"start":"2027-01-15",` +
		`"start_iso":"2027-01-15","period":"month_3"}`)
	got, err := Formatted(d, values, "tr")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Render([]byte(`<p>{{price}}</p>`), d, values, "tr")
	if err != nil {
		t.Fatal(err)
	}
	if want := "<p>" + got["price"] + "</p>"; string(r.HTML) != want {
		t.Errorf("Render gives %s, Formatted %s", r.HTML, want)
	}
	for name, want := range map[string]string{
		"product": "Pro <b>", "count": "3", "start": "15 Ocak 2027", "start_iso": "2027-01-15",
		"period": "her 3 ayda bir", "note": "", "plan": "",
	} {
		if got[name] != want {
			t.Errorf("%s: got %q, want %q", name, got[name], want)
		}
	}
	if _, err := Formatted(d, []byte(`{}`), "tr"); code(err) != "placeholder_missing" {
		t.Errorf("missing: %v", err)
	}
	if _, err := Formatted(d, values, "de"); code(err) != "invalid_request" {
		t.Errorf("de: %v", err)
	}
	if got, err := Formatted(nil, nil, "de"); err != nil || len(got) != 0 {
		t.Errorf("no declaration: %v %v", got, err)
	}
}
