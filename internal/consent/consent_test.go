package consent_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/consent"
	"github.com/kodbrew/openconsentry/internal/store"
	"github.com/kodbrew/openconsentry/internal/testdb"
)

type fixture struct {
	t   *testing.T
	ctx context.Context
	st  *store.Store
	svc *consent.Service
	ws  store.Workspace
	sc  consent.Scope
}

func setup(t *testing.T) *fixture {
	t.Helper()
	pool := testdb.New(t)
	st := store.New(pool)
	st.TombstoneKey = testTombstoneKey(t)
	ctx := context.Background()
	ws, err := st.CreateWorkspace(ctx, pool, store.WorkspaceInput{Slug: "shop", Name: "Shop", DefaultLanguage: "tr", Languages: []string{"en"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, ctx: ctx, st: st, svc: &consent.Service{Store: st}, ws: ws, sc: consent.Scope{Workspace: ws, Mode: store.Live}}
}

// testTombstoneKey derives a tombstone key for one test at run time.
func testTombstoneKey(t *testing.T) []byte {
	sum := sha256.Sum256([]byte("openconsentry-test-tombstone|" + t.Name()))
	return []byte(hex.EncodeToString(sum[:]))
}

func (f *fixture) doc(key, body string) store.Document {
	f.t.Helper()
	var d store.Document
	err := f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		var err error
		d, err = f.st.CreateDocument(f.ctx, tx, f.ws, store.DocumentInput{Key: key, Name: key}, nil)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	f.publish(d, body, nil)
	return d
}

// legacyDoc creates a document whose first version was in effect since
// since, as the text an earlier system showed.
func (f *fixture) legacyDoc(key, body string, since time.Time) store.Document {
	f.t.Helper()
	var d store.Document
	err := f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		var err error
		d, err = f.st.CreateDocument(f.ctx, tx, f.ws, store.DocumentInput{Key: key, Name: key}, nil)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	f.publish(d, body, &since)
	return d
}

func (f *fixture) publish(d store.Document, body string, eff *time.Time) store.Version {
	f.t.Helper()
	var v store.Version
	err := f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		dr, err := f.st.StartDraft(f.ctx, tx, f.ws.ID, d.ID, nil)
		if err != nil {
			return err
		}
		dr, err = f.st.SaveDraft(f.ctx, tx, f.ws, d.ID, store.DraftInput{Revision: dr.Revision,
			Contents: []store.Content{{Language: "tr", Title: d.Name + " TR", BodyHTML: body}, {Language: "en", Title: d.Name, BodyHTML: body + " (en)"}}}, nil)
		if err != nil {
			return err
		}
		v, err = f.st.PublishDraft(f.ctx, tx, f.ws, d.ID, store.PublishInput{Revision: dr.Revision, EffectiveAt: eff}, nil)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

func (f *fixture) gate(key string, docs ...store.GateDocumentSpec) {
	f.t.Helper()
	if _, err := f.st.CreateGate(f.ctx, f.st.Pool, f.ws.ID, store.GateInput{Key: key, Name: key, Documents: docs}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) check(gate, cust string) consent.GateResult {
	f.t.Helper()
	r, err := f.svc.CheckGate(f.ctx, f.sc, gate, cust, "tr")
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *fixture) accept(gate, cust string, docs ...consent.DocumentView) consent.Receipt {
	f.t.Helper()
	var ds []consent.DecisionInput
	for _, d := range docs {
		ds = append(ds, consent.DecisionInput{Document: d.Document, VersionID: d.VersionID, SHA256: d.SHA256, Action: "accept"})
	}
	r, err := f.svc.Record(f.ctx, f.sc, consent.RecordInput{Customer: cust, Gate: gate, Language: "tr", Decisions: ds,
		IdempotencyKey: uuid.NewString(), IP: "203.0.113.7", UserAgent: "test"}, "api")
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func TestGateRequiresAcceptanceOfCurrentVersion(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>Terms v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})

	r := f.check("signup", "u1")
	if r.Decision != consent.ConsentRequired || len(r.Pending) != 1 || r.Pending[0].Status != consent.StatusMissing {
		t.Fatalf("want consent_required/missing, got %+v", r)
	}
	if r.Pending[0].Language != "tr" || r.Pending[0].BodyHTML != "<p>Terms v1</p>" {
		t.Fatalf("wrong content: %+v", r.Pending[0])
	}
	rec := f.accept("signup", "u1", r.Pending...)
	if rec.Gate == nil || rec.Gate.Decision != consent.Allow {
		t.Fatalf("want allow after accept, got %+v", rec.Gate)
	}

	// A new version requires a new acceptance.
	f.publish(terms, "<p>Terms v2</p>", nil)
	r = f.check("signup", "u1")
	if r.Decision != consent.ConsentRequired || r.Pending[0].Status != consent.StatusOutdated || r.Pending[0].Version != 2 {
		t.Fatalf("want outdated v2, got %+v", r.Pending)
	}
	// Pending carries the version the customer accepted before, so a UI can say what changed.
	if r.Pending[0].AcceptedVersion == nil || *r.Pending[0].AcceptedVersion != 1 {
		t.Fatalf("pending should show accepted version 1: %+v", r.Pending[0])
	}
	if r.Documents[0].AcceptedVersion == nil || *r.Documents[0].AcceptedVersion != 1 {
		t.Fatalf("documents should show accepted version 1: %+v", r.Documents[0])
	}

	// Other customers and other modes are independent.
	if f.check("signup", "u2").Decision != consent.ConsentRequired {
		t.Fatal("u2 must be asked")
	}
	f.sc.Mode = store.Test
	if f.check("signup", "u1").Pending[0].Status != consent.StatusMissing {
		t.Fatal("test mode must not see live evidence")
	}
}

func TestStaleVersionIsRejected(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	shown := f.check("signup", "u1").Pending[0]
	f.publish(terms, "<p>v2</p>", nil)

	_, err := f.svc.Record(f.ctx, f.sc, consent.RecordInput{Customer: "u1", Gate: "signup", Language: "tr",
		Decisions:      []consent.DecisionInput{{Document: "terms", VersionID: shown.VersionID, SHA256: shown.SHA256, Action: "accept"}},
		IdempotencyKey: "k1"}, "api")
	if !apperr.Is(err, "version_mismatch") {
		t.Fatalf("want version_mismatch, got %v", err)
	}
	// Wrong hash for the current version is rejected too.
	cur := f.check("signup", "u1").Pending[0]
	_, err = f.svc.Record(f.ctx, f.sc, consent.RecordInput{Customer: "u1", Language: "tr",
		Decisions:      []consent.DecisionInput{{Document: "terms", VersionID: cur.VersionID, SHA256: shown.SHA256, Action: "accept"}},
		IdempotencyKey: "k2"}, "api")
	if !apperr.Is(err, "version_mismatch") {
		t.Fatalf("want version_mismatch for hash, got %v", err)
	}
}

func TestIdempotency(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	p := f.check("signup", "u1").Pending[0]
	in := consent.RecordInput{Customer: "u1", Language: "tr", IdempotencyKey: "same",
		Decisions: []consent.DecisionInput{{Document: "terms", VersionID: p.VersionID, SHA256: p.SHA256, Action: "accept"}}}

	var wg sync.WaitGroup
	results := make([]consent.Receipt, 5)
	errs := make([]error, 5)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = f.svc.Record(f.ctx, f.sc, in, "api")
		}(i)
	}
	wg.Wait()
	for i := range results {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if results[i].Events[0].ID != results[0].Events[0].ID {
			t.Fatal("retries must return the same event")
		}
	}
	evs, _ := f.st.ListEvents(f.ctx, f.st.Pool, f.ws.ID, store.EventFilter{Mode: store.Live})
	if len(evs) != 1 {
		t.Fatalf("want 1 event, got %d", len(evs))
	}
	in.Decisions[0].Action = "decline"
	if _, err := f.svc.Record(f.ctx, f.sc, in, "api"); !apperr.Is(err, "idempotency_mismatch") {
		t.Fatalf("want idempotency_mismatch, got %v", err)
	}
}

func TestOptionalNeverBlocksAndWithdraw(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>terms</p>")
	mkt := f.doc("marketing", "<p>sms</p>")
	f.gate("checkout", store.GateDocumentSpec{DocumentID: terms.ID, Required: true}, store.GateDocumentSpec{DocumentID: mkt.ID, Required: false})

	r := f.check("checkout", "u1")
	if len(r.Pending) != 1 || len(r.OptionalPending) != 1 {
		t.Fatalf("got %+v", r)
	}
	// Accepting only the required document allows; the untouched optional one is still offered.
	if _, err := f.svc.Record(f.ctx, f.sc, consent.RecordInput{Customer: "u2", Gate: "checkout", Language: "tr", IdempotencyKey: "r",
		Decisions: []consent.DecisionInput{{Document: "terms", VersionID: r.Pending[0].VersionID, SHA256: r.Pending[0].SHA256, Action: "accept"}}}, "client"); err != nil {
		t.Fatal(err)
	}
	if r2 := f.check("checkout", "u2"); r2.Decision != consent.Allow || len(r2.Pending) != 0 || len(r2.OptionalPending) != 1 {
		t.Fatalf("pending optional must not block: %+v", r2)
	}
	// Accept terms, decline marketing.
	_, err := f.svc.Record(f.ctx, f.sc, consent.RecordInput{Customer: "u1", Gate: "checkout", Language: "tr", IdempotencyKey: "a",
		Decisions: []consent.DecisionInput{
			{Document: "terms", VersionID: r.Pending[0].VersionID, SHA256: r.Pending[0].SHA256, Action: "accept"},
			{Document: "marketing", VersionID: r.OptionalPending[0].VersionID, SHA256: r.OptionalPending[0].SHA256, Action: "decline"},
		}}, "client")
	if err != nil {
		t.Fatal(err)
	}
	r = f.check("checkout", "u1")
	if r.Decision != consent.Allow || len(r.OptionalPending) != 0 {
		t.Fatalf("declined optional must not be re-offered: %+v", r)
	}

	// Withdrawing a required document blocks again and keeps history.
	if _, err := f.svc.Withdraw(f.ctx, f.sc, consent.WithdrawInput{Customer: "u1", Document: "terms", IdempotencyKey: "w"}, "api"); err != nil {
		t.Fatal(err)
	}
	r = f.check("checkout", "u1")
	if r.Decision != consent.ConsentRequired || r.Pending[0].Status != consent.StatusWithdrawn {
		t.Fatalf("want withdrawn pending: %+v", r)
	}
	if _, err := f.svc.Withdraw(f.ctx, f.sc, consent.WithdrawInput{Customer: "u1", Document: "terms", IdempotencyKey: "w2"}, "api"); !apperr.Is(err, "nothing_to_withdraw") {
		t.Fatalf("want nothing_to_withdraw, got %v", err)
	}
	st, err := f.svc.Status(f.ctx, f.sc, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Documents) != 2 {
		t.Fatalf("status docs: %+v", st.Documents)
	}
	exp, err := f.svc.ExportCustomer(f.ctx, f.sc, st.Customer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(exp.Events) != 3 || !exp.Chain.OK || len(exp.Versions) != 2 {
		t.Fatalf("export: events=%d chain=%+v versions=%d", len(exp.Events), exp.Chain, len(exp.Versions))
	}
	for _, v := range exp.Versions {
		for _, c := range v.Contents {
			if store.HexSHA(store.HashHTML(c.BodyHTML)) != c.SHA256 {
				t.Fatal("export content hash mismatch")
			}
		}
	}
}

func TestAcceptanceCarriesAcrossGates(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>t</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.gate("checkout", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.accept("signup", "u1", f.check("signup", "u1").Pending...)
	if f.check("checkout", "u1").Decision != consent.Allow {
		t.Fatal("accepted version must satisfy other gates")
	}
}

func TestFailsClosedWhenRequiredDocumentUnpublished(t *testing.T) {
	f := setup(t)
	var d store.Document
	_ = f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		var err error
		d, err = f.st.CreateDocument(f.ctx, tx, f.ws, store.DocumentInput{Key: "kvkk", Name: "KVKK"}, nil)
		return err
	})
	f.gate("signup", store.GateDocumentSpec{DocumentID: d.ID, Required: true})
	if _, err := f.svc.CheckGate(f.ctx, f.sc, "signup", "u1", "tr"); !apperr.Is(err, "gate_misconfigured") {
		t.Fatalf("want gate_misconfigured, got %v", err)
	}
	if _, err := f.svc.CheckGate(f.ctx, f.sc, "nope", "u1", "tr"); !apperr.Is(err, "not_found") {
		t.Fatalf("want not_found, got %v", err)
	}
}

func TestScheduledVersion(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.accept("signup", "u1", f.check("signup", "u1").Pending...)
	future := time.Now().Add(time.Hour)
	f.publish(terms, "<p>v2</p>", &future)
	if f.check("signup", "u1").Decision != consent.Allow {
		t.Fatal("future version must not be in effect yet")
	}
	f.st.Now = func() time.Time { return time.Now().Add(2 * time.Hour).UTC().Truncate(time.Microsecond) }
	r := f.check("signup", "u1")
	if r.Decision != consent.ConsentRequired || r.Pending[0].Version != 2 {
		t.Fatalf("scheduled version should now be in effect: %+v", r)
	}
	// A later publication cannot take effect before the scheduled one.
	f.st.Now = func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }
	err := f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		dr, err := f.st.StartDraft(f.ctx, tx, f.ws.ID, terms.ID, nil)
		if err != nil {
			return err
		}
		_, err = f.st.PublishDraft(f.ctx, tx, f.ws, terms.ID, store.PublishInput{Revision: dr.Revision}, nil)
		return err
	})
	if !apperr.Is(err, "effective_order") {
		t.Fatalf("want effective_order, got %v", err)
	}
}

func TestEvidenceIsAppendOnlyAndPublishedIsFrozen(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.accept("signup", "u1", f.check("signup", "u1").Pending...)
	for _, sql := range []string{
		`UPDATE consent_events SET action = 'declined'`,
		`DELETE FROM consent_events`,
		`TRUNCATE consent_events CASCADE`,
		`UPDATE version_contents SET body_html = '<p>changed</p>'`,
		`DELETE FROM version_contents`,
		`UPDATE document_versions SET change_summary = 'x'`,
		`DELETE FROM document_versions`,
	} {
		if _, err := f.st.Pool.Exec(f.ctx, sql); err == nil {
			t.Errorf("%s must fail", sql)
		}
	}
	rep, err := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live)
	if err != nil || !rep.OK || rep.Events != 1 {
		t.Fatalf("chain: %+v %v", rep, err)
	}
}

func TestChainDetectsTampering(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	for _, u := range []string{"a", "b", "c"} {
		f.accept("signup", u, f.check("signup", u).Pending...)
	}
	// Simulate an operator bypassing the trigger.
	if _, err := f.st.Pool.Exec(f.ctx, `ALTER TABLE consent_events DISABLE TRIGGER consent_events_append_only`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.Pool.Exec(f.ctx, `UPDATE consent_events SET action = 'declined' WHERE seq = 2`); err != nil {
		t.Fatal(err)
	}
	rep, err := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live)
	if err != nil {
		t.Fatal(err)
	}
	if rep.OK || rep.FirstBad != 2 {
		t.Fatalf("tampering not detected: %+v", rep)
	}
}

func TestPersonalDataTamperingIsDetected(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.accept("signup", "a", f.check("signup", "a").Pending...)
	rep, _ := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live)
	if !rep.OK || rep.PersonalChecked != 1 {
		t.Fatalf("baseline: %+v", rep)
	}
	if _, err := f.st.Pool.Exec(f.ctx, `UPDATE event_personal SET ip = '198.51.100.1'`); err != nil {
		t.Fatal(err)
	}
	rep, _ = f.st.VerifyChain(f.ctx, f.ws.ID, store.Live)
	if rep.OK || rep.Problem != "personal data does not match its hash" {
		t.Fatalf("personal tampering not detected: %+v", rep)
	}
}

func TestErasure(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.accept("signup", "alice@example.com", f.check("signup", "alice@example.com").Pending...)
	st, err := f.svc.Status(f.ctx, f.sc, "alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Erase(f.ctx, f.sc, st.Customer.ID, nil, "test"); err != nil {
		t.Fatal(err)
	}
	// The chain still verifies; no personal value remains anywhere.
	rep, err := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live)
	if err != nil || !rep.OK || rep.Events != 1 || rep.PersonalChecked != 0 {
		t.Fatalf("chain after erasure: %+v %v", rep, err)
	}
	var leftovers int
	_ = f.st.Pool.QueryRow(f.ctx, `SELECT
		(SELECT count(*) FROM customers WHERE external_id LIKE '%alice%' OR salt IS NOT NULL) +
		(SELECT count(*) FROM event_personal WHERE external_id IS NOT NULL OR ip IS NOT NULL OR user_agent IS NOT NULL OR metadata IS NOT NULL) +
		(SELECT count(*) FROM consent_events WHERE canonical LIKE '%alice%' OR canonical LIKE '%203.0.113.7%')`).Scan(&leftovers)
	if leftovers != 0 {
		t.Fatalf("personal data left: %d", leftovers)
	}
	if _, err := f.svc.Status(f.ctx, f.sc, "alice@example.com"); !apperr.Is(err, "not_found") {
		t.Fatalf("erased customer must not be found by old id: %v", err)
	}
	// The same person returning starts fresh.
	if f.check("signup", "alice@example.com").Decision != consent.ConsentRequired {
		t.Fatal("returning customer must consent again")
	}
	if err := f.svc.Erase(f.ctx, f.sc, st.Customer.ID, nil, "test"); !apperr.Is(err, "not_found") {
		t.Fatalf("double erasure: %v", err)
	}
}

func TestNetworkRetention(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.accept("signup", "a", f.check("signup", "a").Pending...)
	days := 30
	if _, err := f.st.UpdateWorkspace(f.ctx, f.st.Pool, f.ws.ID, store.WorkspaceInput{Name: f.ws.Name, DefaultLanguage: "tr",
		Languages: f.ws.Languages, RetentionDays: &days}); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.st.ApplyNetworkRetention(f.ctx, f.st.Pool); n != 0 {
		t.Fatal("fresh data must be kept")
	}
	if _, err := f.st.Pool.Exec(f.ctx, `UPDATE event_personal SET recorded_at = now() - interval '31 days'`); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.st.ApplyNetworkRetention(f.ctx, f.st.Pool); n != 1 {
		t.Fatal("old network data must be erased")
	}
	rep, _ := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live)
	if !rep.OK || rep.PersonalChecked != 1 {
		t.Fatalf("chain after retention: %+v", rep)
	}
	st, _ := f.svc.Status(f.ctx, f.sc, "a")
	evs, _ := f.st.CustomerEvents(f.ctx, f.st.Pool, f.ws.ID, st.Customer.ID)
	if evs[0].IP != "" || evs[0].ExternalID != "a" || evs[0].NetworkErased == nil {
		t.Fatalf("retention result: %+v", evs[0])
	}
}

func TestConcurrentAppendsKeepChainLinear(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	p := f.check("signup", "seed").Pending[0]
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := f.svc.Record(f.ctx, f.sc, consent.RecordInput{Customer: "c" + uuid.NewString()[:8], Language: "tr",
				IdempotencyKey: uuid.NewString(),
				Decisions:      []consent.DecisionInput{{Document: "terms", VersionID: p.VersionID, SHA256: p.SHA256, Action: "accept"}}}, "api")
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	rep, err := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live)
	if err != nil || !rep.OK || rep.Events != 20 || rep.HeadSeq != 20 {
		t.Fatalf("chain: %+v %v", rep, err)
	}
}

func TestCrossWorkspaceIsolation(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	other, err := f.st.CreateWorkspace(f.ctx, f.st.Pool, store.WorkspaceInput{Slug: "other", Name: "Other"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	osc := consent.Scope{Workspace: other, Mode: store.Live}
	if _, err := f.svc.CheckGate(f.ctx, osc, "signup", "u1", "en"); !apperr.Is(err, "not_found") {
		t.Fatalf("gate of another workspace must be invisible: %v", err)
	}
	p := f.check("signup", "u1").Pending[0]
	_, err = f.svc.Record(f.ctx, osc, consent.RecordInput{Customer: "u1", IdempotencyKey: "x",
		Decisions: []consent.DecisionInput{{Document: "terms", VersionID: p.VersionID, SHA256: p.SHA256, Action: "accept"}}}, "api")
	if !apperr.Is(err, "not_found") {
		t.Fatalf("document of another workspace must be invisible: %v", err)
	}
	if _, err := f.st.CreateGate(f.ctx, f.st.Pool, other.ID, store.GateInput{Key: "g", Name: "g",
		Documents: []store.GateDocumentSpec{{DocumentID: terms.ID, Required: true}}}); !apperr.Is(err, "not_found") {
		t.Fatalf("cannot attach foreign document: %v", err)
	}
}

// Replicas' clocks can disagree; the latest decision in chain order must win.
func TestClockSkewDoesNotHideWithdrawal(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.accept("signup", "u", f.check("signup", "u").Pending...)
	behind := time.Now().Add(-5 * time.Second)
	f.st.Now = func() time.Time { return behind }
	if _, err := f.svc.Withdraw(f.ctx, f.sc, consent.WithdrawInput{Customer: "u", Document: "terms", IdempotencyKey: "w1"}, "api"); err != nil {
		t.Fatal(err)
	}
	f.st.Now = time.Now
	if r := f.check("signup", "u"); r.Decision != consent.ConsentRequired {
		t.Fatalf("withdrawal recorded on a slow clock was ignored: %+v", r)
	}
}

// Idempotency keys are per customer and leave nothing linkable after erasure.
func TestIdempotencyIsPerCustomerAndErasable(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	p := f.check("signup", "alice").Pending[0]
	rec := func(cust string) consent.Receipt {
		r, err := f.svc.Record(f.ctx, f.sc, consent.RecordInput{Customer: cust, Gate: "signup", Language: "tr",
			Decisions:      []consent.DecisionInput{{Document: p.Document, VersionID: p.VersionID, SHA256: p.SHA256, Action: "accept"}},
			IdempotencyKey: "signup-shared-key", IP: "203.0.113.7", UserAgent: "ua"}, "api")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if rec("alice").Replayed || rec("bob").Replayed {
		t.Fatal("same key for different customers must not collide")
	}
	// A retry from another network is still the same request.
	r, err := f.svc.Record(f.ctx, f.sc, consent.RecordInput{Customer: "alice", Gate: "signup", Language: "tr",
		Decisions:      []consent.DecisionInput{{Document: p.Document, VersionID: p.VersionID, SHA256: p.SHA256, Action: "accept"}},
		IdempotencyKey: "signup-shared-key", IP: "198.51.100.1", UserAgent: "other"}, "api")
	if err != nil || !r.Replayed {
		t.Fatalf("retry from a new IP must replay: %v %+v", err, r)
	}
	st, _ := f.svc.Status(f.ctx, f.sc, "alice")
	if err := f.svc.Erase(f.ctx, f.sc, st.Customer.ID, nil, "test"); err != nil {
		t.Fatal(err)
	}
	if rec("alice").Replayed {
		t.Fatal("after erasure the old receipt must not be replayed")
	}
	var plain int
	_ = f.st.Pool.QueryRow(f.ctx, `SELECT count(*) FROM consent_requests WHERE position('signup-shared-key' in encode(key_hash, 'escape')) > 0`).Scan(&plain)
	if plain != 0 {
		t.Fatal("idempotency key stored in clear")
	}
}
