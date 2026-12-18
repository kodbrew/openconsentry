package openconsentry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// capture is a stub server that answers every request with status and body
// and keeps the last request's method, path and JSON body.
type capture struct {
	method, path string
	body         map[string]json.RawMessage
	calls        int
}

func stub(t *testing.T, status int, answer string) (*Client, *capture) {
	t.Helper()
	c := &capture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.calls++
		c.method, c.path, c.body = r.Method, r.URL.Path, nil
		_ = json.NewDecoder(r.Body).Decode(&c.body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, "oc_test_x"), c
}

// A recorded event with every field the server sends.
const fullEvent = `{"id":"e1","seq":7,"mode":"live","customer":"u1","document":"terms","version_id":"v1","version":2,
"language":"tr","sha256":"s","action":"accepted","gate":"signup","source":"import","ip":"203.0.113.9","user_agent":"ua",
"metadata":{"a":1},"occurred_at":"2023-06-01T08:00:00Z","recorded_at":"2026-12-18T10:00:00Z","prev_hash":"p","hash":"h",
"canonical":"{}","document_name":"Terms","gate_name":"Sign-up","rendered_hash":"rh","values_hash":"vh",
"subject_hash":"sh","ip_hash":"ih","ua_hash":"uh","metadata_hash":"mh",
"network_erased_at":"2026-12-01T00:00:00Z","personal_erased_at":"2026-12-02T00:00:00Z",
"import_system":"legacy","import_ref":"ir","import_id":"old-1",
"presentation_method":"clickwrap","action_label":"Satın al","surface":"paywall","document_opened":true,
"document_scrolled_to_end":false,"scroll_required":true,
"presentation_text":"Clickwrap: 'Satın al' on paywall. Terms opened."}`

func checkFullEvent(t *testing.T, e Event) {
	t.Helper()
	if e.SubjectHash != "sh" || e.IPHash != "ih" || e.UAHash != "uh" || e.MetadataHash != "mh" {
		t.Errorf("hashes: %+v", e)
	}
	if e.NetworkErasedAt == nil || e.NetworkErasedAt.Day() != 1 || e.PersonalErasedAt == nil || e.PersonalErasedAt.Day() != 2 {
		t.Errorf("erase times: %v %v", e.NetworkErasedAt, e.PersonalErasedAt)
	}
	if e.ImportSystem != "legacy" || e.ImportRef != "ir" || e.ImportID != "old-1" || e.Source != "import" {
		t.Errorf("import fields: %+v", e)
	}
	if e.PresentationMethod != PresentationClickwrap || e.ActionLabel != "Satın al" || e.Surface != "paywall" ||
		e.DocumentOpened == nil || !*e.DocumentOpened || e.DocumentScrolledToEnd == nil || *e.DocumentScrolledToEnd ||
		e.ScrollRequired == nil || !*e.ScrollRequired || e.PresentationText == "" {
		t.Errorf("presentation fields: %+v", e)
	}
	if e.RenderedHash != "rh" || e.ValuesHash != "vh" || e.Seq != 7 || string(e.Metadata) != `{"a":1}` {
		t.Errorf("other fields: %+v", e)
	}
}

// The presentation reaches the request body with the server's JSON names:
// left out without one, opened_documents always a list, and the scroll
// fields only when set, with an empty list and false kept.
func TestRecordPresentation(t *testing.T) {
	c, got := stub(t, http.StatusCreated, `{"events":[`+fullEvent+`],"replayed":false}`)
	ctx := context.Background()
	dec := []Decision{{Document: "terms", VersionID: "v1", SHA256: "s", Action: Accept}}

	if _, err := c.Record(ctx, RecordInput{Customer: "u1", Decisions: dec}); err != nil {
		t.Fatal(err)
	}
	if _, has := got.body["presentation"]; has {
		t.Fatalf("presentation sent without one: %s", got.body["presentation"])
	}

	p := &Presentation{Method: PresentationClickwrap, ActionLabel: "Satın al", Surface: "paywall"}
	if _, err := c.Record(ctx, RecordInput{Customer: "u1", Decisions: dec, Presentation: p}); err != nil {
		t.Fatal(err)
	}
	if s := string(got.body["presentation"]); s != `{"method":"clickwrap","action_label":"Satın al","surface":"paywall","opened_documents":[]}` {
		t.Fatalf("clickwrap presentation: %s", s)
	}
	if p.OpenedDocuments != nil {
		t.Fatal("Record changed the caller's presentation")
	}

	none, no := []string{}, false
	rec, err := c.Record(ctx, RecordInput{Customer: "u1", Decisions: dec, Presentation: &Presentation{
		Method: PresentationExplicit, OpenedDocuments: []string{"terms"}, ScrolledDocuments: &none, ScrollRequired: &no}})
	if err != nil {
		t.Fatal(err)
	}
	if s := string(got.body["presentation"]); s != `{"method":"explicit","action_label":"","surface":"","opened_documents":["terms"],"scrolled_documents":[],"scroll_required":false}` {
		t.Fatalf("explicit presentation: %s", s)
	}
	scrolled, yes := []string{"terms"}, true
	if _, err := c.Record(ctx, RecordInput{Customer: "u1", Decisions: dec, Presentation: &Presentation{
		Method: PresentationExplicit, OpenedDocuments: []string{"terms"}, ScrolledDocuments: &scrolled, ScrollRequired: &yes}}); err != nil {
		t.Fatal(err)
	}
	var pr map[string]any
	_ = json.Unmarshal(got.body["presentation"], &pr)
	if fmt.Sprint(pr["scrolled_documents"]) != "[terms]" || pr["scroll_required"] != true {
		t.Fatalf("scroll fields: %v", pr)
	}
	if len(rec.Events) != 1 {
		t.Fatalf("receipt: %+v", rec)
	}
	checkFullEvent(t, rec.Events[0])
}

// A gate answer carries the documents' category and public URL, the theme
// and the gate's scroll setting.
func TestGateResultFields(t *testing.T) {
	c, _ := stub(t, http.StatusOK, `{"decision":"consent_required","gate":"signup","customer":"u1","mode":"live","language":"tr",
"pending":[{"document":"terms","category":"contract","public_url":"https://consent.example.com/doc/shop/terms"}],
"optional_pending":[],"documents":[{"document":"marketing","category":"consent","public_url":null}],
"checked_at":"2026-12-18T10:00:00Z",
"theme":{"light":{"accent":"#2563EB","accent_foreground":"#FFFFFF","secondary_text":"#555555"},"dark":{"error":"#FF0000"},"corner_radius":12,"font_family":"Inter"},
"require_scroll_to_end":true}`)
	res, err := c.CheckGate(context.Background(), "signup", CheckInput{Customer: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Allowed(err) || !res.RequireScrollToEnd {
		t.Fatalf("gate: %+v", res)
	}
	if p := res.Pending[0]; p.Category != CategoryContract || p.PublicURL == nil || *p.PublicURL != "https://consent.example.com/doc/shop/terms" {
		t.Fatalf("pending: %+v", p)
	}
	if d := res.Documents[0]; d.Category != CategoryConsent || d.PublicURL != nil {
		t.Fatalf("documents: %+v", d)
	}
	th := res.Theme
	if th.Light == nil || th.Light.Accent != "#2563EB" || th.Light.AccentForeground != "#FFFFFF" || th.Light.SecondaryText != "#555555" ||
		th.Dark == nil || th.Dark.Error != "#FF0000" || th.CornerRadius == nil || *th.CornerRadius != 12 || th.FontFamily != "Inter" {
		t.Fatalf("theme: %+v", th)
	}

	// An empty theme decodes to the zero Theme.
	c, _ = stub(t, http.StatusOK, `{"decision":"allow","pending":[],"optional_pending":[],"documents":[],"theme":{},"require_scroll_to_end":false}`)
	res, err = c.CheckGate(context.Background(), "signup", CheckInput{Customer: "u1"})
	if !res.Allowed(err) || res.Theme != (Theme{}) || res.RequireScrollToEnd {
		t.Fatalf("empty theme: %+v %v", res, err)
	}
}

// CustomerEvents decodes every event field.
func TestCustomerEventsFields(t *testing.T) {
	c, got := stub(t, http.StatusOK, `{"customer":{},"events":[`+fullEvent+`]}`)
	evs, err := c.CustomerEvents(context.Background(), "u 1")
	if err != nil || len(evs) != 1 {
		t.Fatalf("%v %v", evs, err)
	}
	if got.method != http.MethodGet || got.path != "/v1/customers/u 1/events" {
		t.Fatalf("request: %s %s", got.method, got.path)
	}
	checkFullEvent(t, evs[0])
}

// Error answers become *Error with the status, code, message and details;
// IsCode matches the code through wrapping, and a body that is not an error
// object becomes http_error.
func TestErrorBody(t *testing.T) {
	ctx := context.Background()
	c, got := stub(t, http.StatusUnprocessableEntity, `{"error":{"code":"consent_requires_explicit",
"message":"marketing cannot be accepted with clickwrap","details":{"documents":["marketing"]}}}`)
	_, err := c.Record(ctx, RecordInput{Customer: "u1", Decisions: []Decision{{Document: "marketing", Action: Accept}},
		Presentation: &Presentation{Method: PresentationClickwrap, ActionLabel: "Buy"}})
	var e *Error
	if !errors.As(err, &e) || e.Status != 422 || e.Code != "consent_requires_explicit" || e.Message == "" {
		t.Fatalf("error: %#v", err)
	}
	if docs, _ := e.Details["documents"].([]any); len(docs) != 1 || docs[0] != "marketing" {
		t.Fatalf("details: %v", e.Details)
	}
	if got.calls != 1 {
		t.Fatalf("a 422 is not retried: %d calls", got.calls)
	}
	if e.Error() != "openconsentry: 422 consent_requires_explicit: marketing cannot be accepted with clickwrap" {
		t.Fatalf("message: %q", e.Error())
	}
	if !IsCode(err, "consent_requires_explicit") || !IsCode(fmt.Errorf("wrapped: %w", err), "consent_requires_explicit") {
		t.Fatal("IsCode misses the code")
	}
	if IsCode(err, "not_found") || IsCode(nil, "not_found") || IsCode(errors.New("not_found"), "not_found") {
		t.Fatal("IsCode matches what it should not")
	}

	c, _ = stub(t, http.StatusInternalServerError, `<html>oops</html>`)
	_, err = c.Customer(ctx, "u1")
	if !errors.As(err, &e) || e.Status != 500 || e.Code != "http_error" || e.Message != "Internal Server Error" {
		t.Fatalf("non-JSON error: %#v", err)
	}

	// A 2xx body that is not JSON is an error, and not retried.
	c, got = stub(t, http.StatusOK, `not json`)
	if _, err := c.Customer(ctx, "u1"); err == nil || errors.As(err, &e) || got.calls != 1 {
		t.Fatalf("bad body: %v after %d calls", err, got.calls)
	}
}

// Withdraw posts the customer and document with a generated idempotency key
// and decodes the receipt.
func TestWithdraw(t *testing.T) {
	c, got := stub(t, http.StatusCreated, `{"events":[{"id":"e2","action":"withdrawn","document":"terms","customer":"u1"}],"replayed":false}`)
	rec, err := c.Withdraw(context.Background(), WithdrawInput{Customer: "u1", Document: "terms", IP: "203.0.113.9"})
	if err != nil || len(rec.Events) != 1 || rec.Events[0].Action != "withdrawn" || rec.Replayed {
		t.Fatalf("withdraw: %+v %v", rec, err)
	}
	if got.method != http.MethodPost || got.path != "/v1/consents/withdraw" {
		t.Fatalf("request: %s %s", got.method, got.path)
	}
	var key string
	_ = json.Unmarshal(got.body["idempotency_key"], &key)
	if key == "" || string(got.body["customer"]) != `"u1"` || string(got.body["document"]) != `"terms"` ||
		string(got.body["ip"]) != `"203.0.113.9"` {
		t.Fatalf("body: %v", got.body)
	}
	if _, has := got.body["user_agent"]; has {
		t.Fatalf("empty user_agent sent: %v", got.body)
	}

	// A replay answers 200 with replayed true; the given key is sent as is.
	c, got = stub(t, http.StatusOK, `{"events":[],"replayed":true}`)
	rec, err = c.Withdraw(context.Background(), WithdrawInput{Customer: "u1", Document: "terms", IdempotencyKey: "k1"})
	if err != nil || !rec.Replayed || string(got.body["idempotency_key"]) != `"k1"` {
		t.Fatalf("replay: %+v %v %v", rec, err, got.body)
	}

	c, _ = stub(t, http.StatusConflict, `{"error":{"code":"nothing_to_withdraw","message":"no acceptance"}}`)
	if _, err := c.Withdraw(context.Background(), WithdrawInput{Customer: "u1", Document: "terms"}); !IsCode(err, "nothing_to_withdraw") {
		t.Fatalf("nothing to withdraw: %v", err)
	}
}

// ImportEvents posts the system and events and decodes each outcome; a
// conflict is a typed error with its details.
func TestImportEvents(t *testing.T) {
	c, got := stub(t, http.StatusCreated, `{"imported":1,"existing":1,"events":[
{"id":"old-1","status":"imported","event_id":"e1","seq":5},{"id":"old-2","status":"existing","event_id":"e0","seq":2}]}`)
	at := time.Date(2023, 6, 1, 8, 0, 0, 0, time.UTC)
	res, err := c.ImportEvents(context.Background(), "legacy", []ImportEvent{
		{ID: "old-1", Customer: "u1", Document: "terms", Version: 1, Action: "accepted", OccurredAt: at},
		{ID: "old-2", Customer: "u1", Document: "terms", Version: 1, Action: "declined", OccurredAt: at, Gate: "signup"},
	})
	if err != nil || res.Imported != 1 || res.Existing != 1 || len(res.Events) != 2 {
		t.Fatalf("import: %+v %v", res, err)
	}
	if ev := res.Events[0]; ev.ID != "old-1" || ev.Status != "imported" || ev.EventID != "e1" || ev.Seq != 5 {
		t.Fatalf("outcome: %+v", ev)
	}
	if got.method != http.MethodPost || got.path != "/v1/import/events" || string(got.body["system"]) != `"legacy"` {
		t.Fatalf("request: %s %s %v", got.method, got.path, got.body)
	}
	var sent []map[string]any
	_ = json.Unmarshal(got.body["events"], &sent)
	if len(sent) != 2 || sent[0]["occurred_at"] != "2023-06-01T08:00:00Z" || sent[1]["gate"] != "signup" {
		t.Fatalf("events sent: %v", sent)
	}
	if _, has := sent[0]["gate"]; has {
		t.Fatalf("empty gate sent: %v", sent[0])
	}

	c, _ = stub(t, http.StatusConflict, `{"error":{"code":"import_conflict","message":"different content","details":{"index":0}}}`)
	_, err = c.ImportEvents(context.Background(), "legacy", []ImportEvent{{ID: "old-1"}})
	var e *Error
	if !IsCode(err, "import_conflict") || !errors.As(err, &e) || e.Status != 409 || e.Details["index"] != float64(0) {
		t.Fatalf("conflict: %#v", err)
	}
}
