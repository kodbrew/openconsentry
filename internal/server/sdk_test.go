package server_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/kodbrew/openconsentry/internal/store"
	openconsentry "github.com/kodbrew/openconsentry/sdk/go"
)

// The Go SDK against the real server: the gate blocks until the current
// versions are accepted, a new version blocks again, and errors fail closed.
func TestGoSDK(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.user("root@example.com", "correct horse battery", true)
	root := e.login("root@example.com", "correct horse battery")
	root.must("POST", "/api/v1/workspaces", map[string]any{"slug": "shop", "name": "Shop", "default_language": "tr", "languages": []string{"en"}}, nil)
	var doc store.Document
	root.must("POST", "/api/v1/workspaces/shop/documents", map[string]any{"key": "terms", "name": "Koşullar", "category": "contract"}, &doc)
	publish := func(body string, effectiveAt any) {
		var d store.Version
		root.must("POST", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/draft", nil, &d)
		var saved struct {
			Version store.Version `json:"version"`
		}
		root.must("PUT", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/draft", map[string]any{"revision": d.Revision,
			"contents": []map[string]any{{"language": "tr", "title": "Koşullar", "body_html": body}}}, &saved)
		root.must("POST", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/draft/publish",
			map[string]any{"revision": saved.Version.Revision, "effective_at": effectiveAt}, nil)
	}
	// The first text was shown by an earlier system since 2023, so decisions
	// from then can be imported below.
	publish("<p>Birinci sürüm</p>", "2023-01-01T00:00:00Z")
	root.must("POST", "/api/v1/workspaces/shop/gates", map[string]any{"key": "signup", "name": "Kayıt", "require_scroll_to_end": true,
		"documents": []map[string]any{{"document_id": doc.ID, "required": true}}}, nil)
	root.must("PUT", "/api/v1/workspaces/shop/appearance", map[string]any{"light": map[string]any{"accent": "#2563eb"}, "corner_radius": 12}, nil)
	root.must("PUT", "/api/v1/workspaces/shop/documents/"+doc.ID.String()+"/public-link", map[string]any{"enabled": true}, nil)
	var key struct {
		Secret string `json:"secret"`
	}
	root.must("POST", "/api/v1/workspaces/shop/keys", map[string]any{"name": "backend", "mode": "live"}, &key)

	oc := openconsentry.New(e.srv.URL, key.Secret)
	res, err := oc.CheckGate(ctx, "signup", openconsentry.CheckInput{Customer: "u-1"})
	if err != nil || res.Allowed(err) || len(res.Pending) != 1 || res.Pending[0].BodyHTML == "" {
		t.Fatalf("first check: %+v %v", res, err)
	}
	// The first text took effect in 2023 but was published now: both times
	// and the backdated flag reach the SDK.
	if p := res.Pending[0]; !p.Backdated || p.PublishedAt == nil || p.EffectiveAt == nil || !p.EffectiveAt.Before(*p.PublishedAt) {
		t.Fatalf("backdated version in the SDK: %+v", p)
	}
	// The category, the public link, the theme and the gate's scroll setting
	// reach the SDK.
	if p := res.Pending[0]; p.Category != openconsentry.CategoryContract || p.PublicURL == nil || *p.PublicURL != e.srv.URL+"/doc/shop/terms" {
		t.Fatalf("category and public_url in the SDK: %+v", p)
	}
	if th := res.Theme; !res.RequireScrollToEnd || th.Light == nil || th.Light.Accent != "#2563EB" || th.CornerRadius == nil || *th.CornerRadius != 12 {
		t.Fatalf("theme and scroll setting in the SDK: %+v", res)
	}
	// A clickwrap decision with the scroll evidence is stored on the event.
	scrolled, required := []string{"terms"}, true
	rec, err := oc.Record(ctx, openconsentry.RecordInput{Customer: "u-1", Gate: "signup",
		Decisions: []openconsentry.Decision{openconsentry.Accepting(res.Pending[0])}, IP: "203.0.113.9",
		Presentation: &openconsentry.Presentation{Method: openconsentry.PresentationClickwrap, ActionLabel: "Kayıt ol", Surface: "signup",
			OpenedDocuments: []string{"terms"}, ScrolledDocuments: &scrolled, ScrollRequired: &required}})
	if err != nil || len(rec.Events) != 1 || !rec.Gate.Allowed(nil) {
		t.Fatalf("record: %+v %v", rec, err)
	}
	evs, err := oc.CustomerEvents(ctx, "u-1")
	if err != nil || len(evs) != 1 {
		t.Fatalf("events: %+v %v", evs, err)
	}
	for _, ev := range []openconsentry.Event{rec.Events[0], evs[0]} {
		if ev.PresentationMethod != openconsentry.PresentationClickwrap || ev.ActionLabel != "Kayıt ol" || ev.Surface != "signup" ||
			ev.DocumentOpened == nil || !*ev.DocumentOpened || ev.DocumentScrolledToEnd == nil || !*ev.DocumentScrolledToEnd ||
			ev.ScrollRequired == nil || !*ev.ScrollRequired || ev.PresentationText == "" {
			t.Fatalf("presentation on the event: %+v", ev)
		}
		if ev.SubjectHash == "" || ev.IPHash == "" || ev.UAHash == "" || ev.MetadataHash == "" || ev.Canonical == "" ||
			ev.NetworkErasedAt != nil || ev.PersonalErasedAt != nil || ev.ImportSystem != "" {
			t.Fatalf("hash, erase and import fields on the event: %+v", ev)
		}
	}
	if res, err = oc.CheckGate(ctx, "signup", openconsentry.CheckInput{Customer: "u-1"}); !res.Allowed(err) {
		t.Fatalf("after accept: %+v %v", res, err)
	}

	publish("<p>İkinci sürüm</p>", nil)
	res, err = oc.CheckGate(ctx, "signup", openconsentry.CheckInput{Customer: "u-1"})
	if err != nil || res.Allowed(err) || res.Pending[0].Version != 2 || res.Pending[0].AcceptedVersion == nil || *res.Pending[0].AcceptedVersion != 1 {
		t.Fatalf("after v2: %+v %v", res, err)
	}
	if p := res.Pending[0]; p.Backdated || p.PublishedAt == nil || !p.PublishedAt.Equal(*p.EffectiveAt) {
		t.Fatalf("version published now in the SDK: %+v", p)
	}
	st, err := oc.Customer(ctx, "u-1")
	if err != nil || len(st.Documents) != 1 || st.Documents[0].IsCurrent || *st.Documents[0].VersionNumber != 1 {
		t.Fatalf("status: %+v %v", st, err)
	}

	// A stale version is refused rather than recorded against the new text.
	stale := openconsentry.Accepting(res.Pending[0])
	stale.SHA256 = "00" + stale.SHA256[2:]
	if _, err := oc.Record(ctx, openconsentry.RecordInput{Customer: "u-1", Decisions: []openconsentry.Decision{stale}}); err == nil {
		t.Fatal("tampered hash was recorded")
	}

	// Errors fail closed.
	bad := openconsentry.New(e.srv.URL, "oc_live_wrong")
	res, err = bad.CheckGate(ctx, "signup", openconsentry.CheckInput{Customer: "u-1"})
	if res.Allowed(err) {
		t.Fatal("bad key allowed")
	}
	var apiErr *openconsentry.Error
	if !openconsentry.IsCode(err, "unauthorized") && !(asErr(err, &apiErr) && apiErr.Status == http.StatusUnauthorized) {
		t.Fatalf("bad key error: %v", err)
	}
	down := openconsentry.New("http://127.0.0.1:1", key.Secret)
	if res, err := down.CheckGate(ctx, "signup", openconsentry.CheckInput{Customer: "u-1"}); res.Allowed(err) {
		t.Fatal("unreachable server allowed")
	}

	tok, err := oc.CreateClientToken(ctx, "u-1")
	if err != nil || tok.Token == "" || tok.Customer != "u-1" {
		t.Fatalf("client token: %+v %v", tok, err)
	}
	if err := oc.EraseCustomer(ctx, "u-1"); err != nil {
		t.Fatal(err)
	}

	// Import needs an import key; the application key is refused.
	var ik struct {
		Secret string `json:"secret"`
	}
	root.must("POST", "/api/v1/workspaces/shop/keys", map[string]any{"name": "migration", "mode": "live", "purpose": "import"}, &ik)
	past := []openconsentry.ImportEvent{{ID: "old-1", Customer: "u-old", Document: "terms", Version: 1, Action: "accepted",
		OccurredAt: time.Date(2023, 6, 1, 8, 0, 0, 0, time.UTC)}}
	if _, err := oc.ImportEvents(ctx, "legacy", past); !openconsentry.IsCode(err, "forbidden") {
		t.Fatalf("app key importing: %v", err)
	}
	imp := openconsentry.New(e.srv.URL, ik.Secret)
	for i, want := range []int{1, 0} {
		r, err := imp.ImportEvents(ctx, "legacy", past)
		if err != nil || r.Imported != want || len(r.Events) != 1 {
			t.Fatalf("import run %d: %+v %v", i, r, err)
		}
	}
	// The imported decision carries its source.
	evs, err = oc.CustomerEvents(ctx, "u-old")
	if err != nil || len(evs) != 1 || evs[0].Source != "import" || evs[0].ImportSystem != "legacy" || evs[0].ImportRef == "" ||
		evs[0].ImportID != "old-1" || evs[0].PresentationMethod != "" {
		t.Fatalf("imported event: %+v %v", evs, err)
	}
}

func asErr(err error, target **openconsentry.Error) bool {
	e, ok := err.(*openconsentry.Error)
	if ok {
		*target = e
	}
	return ok
}
