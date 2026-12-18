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
