package consent_test

import (
	"testing"
	"time"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/consent"
	"github.com/kodbrew/openconsentry/internal/store"
)

func TestImportKeepsOriginalTimeAndIsIdempotent(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>Old terms</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	then := time.Date(2024, 3, 1, 9, 30, 0, 0, time.UTC)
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
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.publish(terms, "<p>v2</p>", nil)

	// The customer accepts v2 live, today.
	r := f.check("signup", "u1")
	f.accept("signup", "u1", r.Pending...)

	// The old system says they withdrew last year: kept as evidence, state unchanged.
	old := time.Now().AddDate(-1, 0, 0)
	res, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{
		{ID: "w1", Customer: "u1", Document: "terms", Version: 1, Action: "withdrawn", OccurredAt: old},
		{ID: "a1", Customer: "u2", Document: "terms", Version: 1, Action: "accepted", OccurredAt: old},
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
}

func TestImportValidation(t *testing.T) {
	f := setup(t)
	f.doc("terms", "<p>v1</p>")
	ok := consent.ImportEvent{ID: "e1", Customer: "u1", Document: "terms", Version: 1, Action: "accepted", OccurredAt: time.Now().Add(-time.Hour)}
	cases := map[string]consent.ImportInput{
		"bad system":    {System: "Legacy CRM", Events: []consent.ImportEvent{ok}},
		"empty":         {System: "legacy"},
		"future":        {System: "legacy", Events: []consent.ImportEvent{func() consent.ImportEvent { e := ok; e.OccurredAt = time.Now().Add(time.Hour); return e }()}},
		"no time":       {System: "legacy", Events: []consent.ImportEvent{func() consent.ImportEvent { e := ok; e.OccurredAt = time.Time{}; return e }()}},
		"bad action":    {System: "legacy", Events: []consent.ImportEvent{func() consent.ImportEvent { e := ok; e.Action = "accept"; return e }()}},
		"no version":    {System: "legacy", Events: []consent.ImportEvent{func() consent.ImportEvent { e := ok; e.Version = 7; return e }()}},
		"duplicate id":  {System: "legacy", Events: []consent.ImportEvent{ok, ok}},
		"erased prefix": {System: "legacy", Events: []consent.ImportEvent{func() consent.ImportEvent { e := ok; e.Customer = "erased:x"; return e }()}},
	}
	for name, in := range cases {
		if _, err := f.svc.Import(f.ctx, f.sc, in); !apperr.Is(err, "invalid_request") {
			t.Errorf("%s: want invalid_request, got %v", name, err)
		}
	}
}
