package consent_test

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/consent"
	"github.com/kodbrew/openconsentry/internal/store"
)

func TestImportKeepsOriginalTimeAndIsIdempotent(t *testing.T) {
	f := setup(t)
	then := time.Date(2024, 3, 1, 9, 30, 0, 0, time.UTC)
	terms := f.legacyDoc("terms", "<p>Old terms</p>", then.AddDate(0, -1, 0))
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	in := consent.ImportInput{System: "legacy-crm", Events: []consent.ImportEvent{
		{ID: "evt-1", Customer: "u1", Document: "terms", Version: 1, Action: "accepted", OccurredAt: then, IP: "198.51.100.4"},
		{ID: "evt-2", Customer: "u2", Document: "terms", Version: 1, Action: "declined", OccurredAt: then.Add(time.Hour), Language: "en"},
	}}
	res, err := f.svc.Import(f.ctx, f.sc, in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Imported != 2 || res.Existing != 0 || res.Events[0].Status != "imported" || res.Events[1].Seq != res.Events[0].Seq+1 {
		t.Fatalf("got %+v", res)
	}
	e, err := f.st.EventByID(f.ctx, f.st.Pool, f.ws.ID, res.Events[0].EventID)
	if err != nil {
		t.Fatal(err)
	}
	if e.Source != "import" || e.ImportSystem != "legacy-crm" || e.ImportID != "evt-1" || !e.OccurredAt.Equal(then) || e.RecordedAt.Before(then.AddDate(1, 0, 0)) {
		t.Fatalf("imported event: %+v", e)
	}
	e2, _ := f.st.EventByID(f.ctx, f.st.Pool, f.ws.ID, res.Events[1].EventID)
	if e2.Language != "en" {
		t.Fatalf("want the English text, got %q", e2.Language)
	}

	// The imported acceptance counts for the gate.
	if r := f.check("signup", "u1"); r.Decision != consent.Allow {
		t.Fatalf("imported acceptance must allow: %+v", r)
	}

	// Re-running the same import adds nothing.
	again, err := f.svc.Import(f.ctx, f.sc, in)
	if err != nil {
		t.Fatal(err)
	}
	if again.Imported != 0 || again.Existing != 2 || again.Events[0].EventID != res.Events[0].EventID {
		t.Fatalf("re-run: %+v", again)
	}

	// The same id with different content is refused, and nothing in the batch is stored.
	changed := consent.ImportInput{System: "legacy-crm", Events: []consent.ImportEvent{
		{ID: "evt-3", Customer: "u3", Document: "terms", Version: 1, Action: "accepted", OccurredAt: then},
		{ID: "evt-1", Customer: "u1", Document: "terms", Version: 1, Action: "declined", OccurredAt: then},
	}}
	if _, err := f.svc.Import(f.ctx, f.sc, changed); !apperr.Is(err, "import_conflict") {
		t.Fatalf("want import_conflict, got %v", err)
	}
	if _, err := f.st.ImportedEvent(f.ctx, f.st.Pool, f.ws.ID, store.Live, "legacy-crm", "evt-3"); !apperr.Is(err, "not_found") {
		t.Fatalf("a refused batch must store nothing, got %v", err)
	}

	// Another system may reuse the same ids.
	other := in
	other.System = "old-shop"
	if r, err := f.svc.Import(f.ctx, f.sc, other); err != nil || r.Imported != 2 {
		t.Fatalf("other system: %+v %v", r, err)
	}

	// Test mode is a separate chain: nothing imported in live is seen there.
	test := f.sc
	test.Mode = store.Test
	if r, err := f.svc.Import(f.ctx, test, in); err != nil || r.Imported != 2 {
		t.Fatalf("test mode: %+v %v", r, err)
	}

	rep, err := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live)
	if err != nil || rep.Problem != "" {
		t.Fatalf("chain: %+v %v", rep, err)
	}
}

func TestImportNeverOverridesNewerState(t *testing.T) {
	f := setup(t)
	old := time.Now().AddDate(-1, 0, 0)
	terms := f.legacyDoc("terms", "<p>v1</p>", old.AddDate(0, 0, -2))
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	// Each imported decision happened while its version was in effect.
	v2since := old.Add(-90 * time.Minute)
	f.publish(terms, "<p>v2</p>", &v2since)

	// The customer accepts v2 live, today.
	r := f.check("signup", "u1")
	f.accept("signup", "u1", r.Pending...)

	// The old system says they withdrew last year: kept as evidence, state unchanged.
	res, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{
		{ID: "w1", Customer: "u1", Document: "terms", Version: 1, Action: "withdrawn", OccurredAt: old.Add(-2 * time.Hour)},
		{ID: "a1", Customer: "u2", Document: "terms", Version: 1, Action: "accepted", OccurredAt: old.Add(-2 * time.Hour)},
		{ID: "a2", Customer: "u2", Document: "terms", Version: 2, Action: "accepted", OccurredAt: old.Add(time.Hour)},
		{ID: "w2", Customer: "u2", Document: "terms", Version: 2, Action: "withdrawn", OccurredAt: old.Add(-time.Hour)},
	}})
	if err != nil || res.Imported != 4 {
		t.Fatalf("%+v %v", res, err)
	}
	if r := f.check("signup", "u1"); r.Decision != consent.Allow {
		t.Fatalf("an older import must not override a newer live acceptance: %+v", r)
	}
	// For u2 the newest in time wins (accepted v2), whatever the order in the batch.
	if r := f.check("signup", "u2"); r.Decision != consent.Allow {
		t.Fatalf("want the newest imported decision to be current: %+v", r)
	}
	// A live withdrawal stands even against an import dated after it.
	if _, err := f.svc.Withdraw(f.ctx, f.sc, consent.WithdrawInput{Customer: "u1", Document: "terms", IdempotencyKey: "w-live"}, "api"); err != nil {
		t.Fatal(err)
	}
	v2 := f.check("signup", "u1").Pending[0].Version
	if _, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{
		{ID: "late", Customer: "u1", Document: "terms", Version: v2, Action: "accepted", OccurredAt: time.Now().Add(-time.Second)},
	}}); err != nil {
		t.Fatal(err)
	}
	if r := f.check("signup", "u1"); r.Decision != consent.ConsentRequired {
		t.Fatalf("an import must never re-open a gate closed by a live withdrawal: %+v", r)
	}

	// A live decision after the import still takes over.
	if _, err := f.svc.Withdraw(f.ctx, f.sc, consent.WithdrawInput{Customer: "u2", Document: "terms", IdempotencyKey: "x"}, "api"); err != nil {
		t.Fatal(err)
	}
	if r := f.check("signup", "u2"); r.Decision != consent.ConsentRequired {
		t.Fatalf("a live withdrawal after the import must block: %+v", r)
	}
	// Replaying the chain with the same rules gives the stored current state.
	if rep, err := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live); err != nil || !rep.OK {
		t.Fatalf("chain and current state: %+v %v", rep, err)
	}
}

func TestImportValidation(t *testing.T) {
	f := setup(t)
	since := time.Now().AddDate(0, 0, -7)
	f.legacyDoc("terms", "<p>v1</p>", since)
	ok := consent.ImportEvent{ID: "e1", Customer: "u1", Document: "terms", Version: 1, Action: "accepted", OccurredAt: time.Now().Add(-time.Hour)}
	with := func(change func(e *consent.ImportEvent)) []consent.ImportEvent {
		e := ok
		change(&e)
		return []consent.ImportEvent{e}
	}
	cases := map[string]consent.ImportInput{
		"bad system":         {System: "Legacy CRM", Events: []consent.ImportEvent{ok}},
		"empty":              {System: "legacy"},
		"future":             {System: "legacy", Events: with(func(e *consent.ImportEvent) { e.OccurredAt = time.Now().Add(time.Hour) })},
		"no time":            {System: "legacy", Events: with(func(e *consent.ImportEvent) { e.OccurredAt = time.Time{} })},
		"bad action":         {System: "legacy", Events: with(func(e *consent.ImportEvent) { e.Action = "accept" })},
		"no version":         {System: "legacy", Events: with(func(e *consent.ImportEvent) { e.Version = 7 })},
		"duplicate id":       {System: "legacy", Events: []consent.ImportEvent{ok, ok}},
		"erased prefix":      {System: "legacy", Events: with(func(e *consent.ImportEvent) { e.Customer = "erased:x" })},
		"before effective":   {System: "legacy", Events: with(func(e *consent.ImportEvent) { e.OccurredAt = since.Add(-time.Minute) })},
		"id with newline":    {System: "legacy", Events: with(func(e *consent.ImportEvent) { e.ID = "a\nb" })},
		"id with space":      {System: "legacy", Events: with(func(e *consent.ImportEvent) { e.ID = "a b" })},
		"id too long":        {System: "legacy", Events: with(func(e *consent.ImportEvent) { e.ID = strings.Repeat("x", 201) })},
		"nul in agent":       {System: "legacy", Events: with(func(e *consent.ImportEvent) { e.UserAgent = "ua\x00" })},
		"bad utf-8 ip":       {System: "legacy", Events: with(func(e *consent.ImportEvent) { e.IP = "\xff" })},
		"bad utf-8 customer": {System: "legacy", Events: with(func(e *consent.ImportEvent) { e.Customer = "u\xff" })},
	}
	for name, in := range cases {
		if _, err := f.svc.Import(f.ctx, f.sc, in); !apperr.Is(err, "invalid_request") {
			t.Errorf("%s: want invalid_request, got %v", name, err)
		}
	}
	// The error names the bad event, also when it is not the first.
	second := with(func(e *consent.ImportEvent) { e.ID = "e2"; e.UserAgent = "ua\x00" })[0]
	_, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{ok, second}})
	if ae, isApp := apperr.As(err); !isApp || ae.Status != 400 || ae.Details["index"] != 1 {
		t.Fatalf("want 400 naming index 1, got %v", err)
	}
	// The valid event itself imports, and a long multi-byte user agent is cut
	// on a character boundary instead of failing.
	long := with(func(e *consent.ImportEvent) {
		e.UserAgent = "x" + strings.Repeat("ş", 600)
		e.ID = "satır-ü-48213"
	})
	res, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: long})
	if err != nil || res.Imported != 1 {
		t.Fatalf("valid event: %+v %v", res, err)
	}
	ev, err := f.st.EventByID(f.ctx, f.st.Pool, f.ws.ID, res.Events[0].EventID)
	if err != nil || utf8.RuneCountInString(ev.UserAgent) != 512 || !utf8.ValidString(ev.UserAgent) {
		t.Fatalf("stored user agent: %d characters, %v", utf8.RuneCountInString(ev.UserAgent), err)
	}
}
