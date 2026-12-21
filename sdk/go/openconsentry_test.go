package openconsentry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestRetryOnceThenFailClosed(t *testing.T) {
	var mu sync.Mutex
	var calls int
	var keys []string
	fail := 1 // the number of 503 answers before success
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		if k, ok := b["idempotency_key"].(string); ok {
			keys = append(keys, k)
		}
		if calls <= fail {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("<html>busy</html>"))
			return
		}
		switch r.URL.Path {
		case "/v1/gates/signup/check":
			_, _ = w.Write([]byte(`{"decision":"allow","pending":[],"optional_pending":[],"documents":[]}`))
		case "/v1/consents":
			_, _ = w.Write([]byte(`{"events":[],"replayed":false}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"x"}}`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "oc_test_x")
	ctx := context.Background()

	res, err := c.CheckGate(ctx, "signup", CheckInput{Customer: "u1"})
	if !res.Allowed(err) || calls != 2 {
		t.Fatalf("want allow after one retry, got err=%v calls=%d", err, calls)
	}

	// The retry of a write reuses its idempotency key.
	calls, fail = 0, 1
	if _, err := c.Record(ctx, RecordInput{Customer: "u1", Decisions: []Decision{{Document: "terms", Action: "accept"}}}); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] {
		t.Fatalf("retry must reuse the idempotency key, got %q", keys)
	}

	// Two failures: closed, no third attempt.
	calls, fail = 0, 2
	res, err = c.CheckGate(ctx, "signup", CheckInput{Customer: "u1"})
	if res.Allowed(err) || calls != 2 || !IsCode(err, "http_error") {
		t.Fatalf("want closed after two attempts, got err=%v calls=%d", err, calls)
	}

	// A client error is not retried.
	calls, fail = 0, 0
	if _, err := c.Document(ctx, "nope", ""); !IsCode(err, "not_found") || calls != 1 {
		t.Fatalf("want one attempt with not_found, got err=%v calls=%d", err, calls)
	}
}

// A document carries when it was published and whether it is backdated.
func TestDocumentDecodesPublicationTimes(t *testing.T) {
	var d Document
	if err := json.Unmarshal([]byte(`{"document":"terms","version":1,"effective_at":"2023-01-01T00:00:00Z",
		"published_at":"2026-01-01T09:30:00Z","backdated":true}`), &d); err != nil {
		t.Fatal(err)
	}
	if !d.Backdated || d.PublishedAt == nil || d.PublishedAt.Year() != 2026 || d.EffectiveAt == nil || d.EffectiveAt.Year() != 2023 {
		t.Fatalf("decoded: %+v", d)
	}
}

// Document decodes the version's placeholder declaration, every field of
// every type, from the server's answer.
func TestDocumentDecodesPlaceholders(t *testing.T) {
	c, rec := stub(t, 200, `{"document":"sales","version":3,"category":"contract","body_html":"<p>{{price}}</p>",
"placeholders":{"format_version":1,"items":[
{"name":"buyer_name","type":"text","required":true,"personal":true,"labels":{"en":"Buyer name","tr":"Alıcı adı"},"example":"Ada","max_length":120},
{"name":"price","type":"money","required":true,"personal":false,"example":{"minor":149000,"currency":"TRY"},"currencies":["TRY","EUR"],"display":"standard"},
{"name":"start","type":"date","required":false,"personal":false,"display":"iso"},
{"name":"seats","type":"integer","required":false,"personal":false,"example":5},
{"name":"period","type":"enum","required":true,"personal":false,"options":[
{"key":"month_1","labels":{"en":"1 month","tr":"1 ay"}},{"key":"month_3","labels":{"en":"3 months","tr":"3 ay"}}]}]}}`)
	d, err := c.Document(context.Background(), "sales", "en")
	if err != nil {
		t.Fatal(err)
	}
	if rec.method != http.MethodGet || rec.path != "/v1/documents/sales" {
		t.Fatalf("request: %s %s", rec.method, rec.path)
	}
	p := d.Placeholders
	if p == nil || p.FormatVersion != 1 || len(p.Items) != 5 {
		t.Fatalf("declaration: %+v", p)
	}
	name, price, start, seats, period := p.Items[0], p.Items[1], p.Items[2], p.Items[3], p.Items[4]
	if name.Name != "buyer_name" || name.Type != PlaceholderText || !name.Required || !name.Personal ||
		name.Labels["en"] != "Buyer name" || name.Labels["tr"] != "Alıcı adı" || string(name.Example) != `"Ada"` || name.MaxLength != 120 {
		t.Errorf("text item: %+v", name)
	}
	var m Money
	if err := json.Unmarshal(price.Example, &m); err != nil || m != (Money{Minor: 149000, Currency: "TRY"}) {
		t.Errorf("money example: %s %v", price.Example, err)
	}
	if price.Type != PlaceholderMoney || price.Personal || len(price.Currencies) != 2 || price.Currencies[1] != "EUR" || price.Display != "standard" {
		t.Errorf("money item: %+v", price)
	}
	if start.Type != PlaceholderDate || start.Required || start.Display != "iso" || start.Example != nil || start.Labels != nil {
		t.Errorf("date item: %+v", start)
	}
	if seats.Type != PlaceholderInteger || string(seats.Example) != "5" {
		t.Errorf("integer item: %+v", seats)
	}
	if period.Type != PlaceholderEnum || len(period.Options) != 2 || period.Options[1].Key != "month_3" ||
		period.Options[1].Labels["tr"] != "3 ay" || period.Options[0].Labels["en"] != "1 month" {
		t.Errorf("enum item: %+v", period)
	}
}

// A document without placeholders leaves Placeholders nil.
func TestDocumentWithoutPlaceholders(t *testing.T) {
	c, _ := stub(t, 200, `{"document":"terms","version":1,"body_html":"<p>Terms</p>"}`)
	d, err := c.Document(context.Background(), "terms", "")
	if err != nil {
		t.Fatal(err)
	}
	if d.Placeholders != nil {
		t.Fatalf("want nil, got %+v", d.Placeholders)
	}
}

// Render sends the values, the options and an Idempotency-Key that a retry
// reuses; AcceptingRender names the render.
func TestRender(t *testing.T) {
	var keys []string
	var body map[string]any
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		_ = json.NewDecoder(r.Body).Decode(&body)
		if calls == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path != "/v1/documents/sales/render" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"render_id":"r1","html":"<p>x</p>","rendered_sha256":"ab","document":"sales","version_id":"v1",` +
			`"version":3,"language":"tr","expires_at":"2026-12-19T10:00:00Z"}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "oc_test_x")
	r, err := c.Render(context.Background(), "sales", map[string]any{"price": Money{Minor: 14900, Currency: "TRY"}}, "tr",
		&RenderOptions{Customer: "u1"})
	if err != nil || r.RenderID != "r1" || r.HTML != "<p>x</p>" || r.Version != 3 || r.Language != "tr" {
		t.Fatalf("render: %+v %v", r, err)
	}
	if len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] {
		t.Fatalf("the retry must reuse the Idempotency-Key: %q", keys)
	}
	vals, _ := json.Marshal(body["values"])
	if string(vals) != `{"price":{"currency":"TRY","minor":14900}}` || body["customer"] != "u1" || body["language"] != "tr" {
		t.Fatalf("body: %v", body)
	}
	if _, has := body["version"]; has {
		t.Fatalf("version 0 is left out: %v", body)
	}
	d := AcceptingRender(r)
	b, _ := json.Marshal(d)
	if string(b) != `{"document":"sales","action":"accept","render_id":"r1"}` {
		t.Fatalf("decision: %s", b)
	}
}
