package consent_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/consent"
	"github.com/kodbrew/openconsentry/internal/store"
)

// The source id of an imported decision may be personal data. The chain holds
// only its HMAC; the id itself is erased with the customer.
func TestImportIDLeavesTheChainAndIsErased(t *testing.T) {
	f := setup(t)
	then := time.Date(2024, 3, 1, 9, 30, 0, 0, time.UTC)
	f.legacyDoc("terms", "<p>t</p>", then.AddDate(0, -1, 0))
	sourceID := "row-48213-carol"
	in := consent.ImportInput{System: "legacy-crm", Events: []consent.ImportEvent{
		{ID: sourceID, Customer: "carol", Document: "terms", Version: 1, Action: "accepted", OccurredAt: then},
	}}
	res, err := f.svc.Import(f.ctx, f.sc, in)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := f.st.EventByID(f.ctx, f.st.Pool, f.ws.ID, res.Events[0].EventID)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := f.svc.Status(f.ctx, f.sc, "carol")
	if ev.ImportID != sourceID || ev.ImportRef != store.ImportRef(st.Customer.Salt, "legacy-crm", sourceID) {
		t.Fatalf("import fields: id=%q ref=%q", ev.ImportID, ev.ImportRef)
	}
	var inChain int
	if err := f.st.Pool.QueryRow(f.ctx, `SELECT count(*) FROM consent_events WHERE canonical LIKE '%' || $1 || '%' OR import_ref LIKE '%' || $1 || '%'`,
		sourceID).Scan(&inChain); err != nil || inChain != 0 {
		t.Fatalf("source id in the chain: %d %v", inChain, err)
	}
	// The export lets anyone holding it check the ref.
	exp, err := f.svc.ExportCustomer(f.ctx, f.sc, st.Customer.ID)
	if err != nil || !exp.Chain.OK || exp.Events[0].ImportID != sourceID {
		t.Fatalf("export: %+v %v", exp.Chain, err)
	}
	// A changed source id no longer matches its ref.
	if _, err := f.st.Pool.Exec(f.ctx, `UPDATE import_refs SET import_id = 'row-1'`); err != nil {
		t.Fatal(err)
	}
	if rep, _ := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live); rep.OK || rep.Problem != "personal data does not match its hash" {
		t.Fatalf("changed source id not detected: %+v", rep)
	}
	if _, err := f.st.Pool.Exec(f.ctx, `UPDATE import_refs SET import_id = $1`, sourceID); err != nil {
		t.Fatal(err)
	}

	if err := f.svc.Erase(f.ctx, f.sc, st.Customer.ID, nil, "test"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := f.st.Pool.QueryRow(f.ctx, `SELECT count(*) FROM import_refs`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("source ids left after erasure: %d %v", left, err)
	}
	ev, _ = f.st.EventByID(f.ctx, f.st.Pool, f.ws.ID, ev.ID)
	if ev.ImportID != "" || ev.ImportRef == "" || ev.ImportSystem != "legacy-crm" {
		t.Fatalf("erased import event: %+v", ev)
	}
	if rep, err := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live); err != nil || !rep.OK {
		t.Fatalf("chain after erasure: %+v %v", rep, err)
	}
	// With the id gone, its tombstone still refuses the same source row, so
	// the erased person cannot come back.
	if _, err := f.svc.Import(f.ctx, f.sc, in); !apperr.Is(err, "import_erased") {
		t.Fatalf("re-import after erasure: want import_erased, got %v", err)
	}
}

// An export checks its own customer's events, their neighbours and the chain
// head, not the whole chain, so it neither waits for nor fails on other
// customers' events elsewhere in the chain.
func TestExportChecksOnlyItsCustomer(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	for _, u := range []string{"a", "b", "c", "d"} {
		f.accept("signup", u, f.check("signup", u).Pending...)
	}
	if _, err := f.st.Pool.Exec(f.ctx, `ALTER TABLE consent_events DISABLE TRIGGER consent_events_append_only`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.Pool.Exec(f.ctx, `UPDATE consent_events SET action = 'declined' WHERE seq = 3`); err != nil {
		t.Fatal(err)
	}
	export := func(cust string) consent.Export {
		st, err := f.svc.Status(f.ctx, f.sc, cust)
		if err != nil {
			t.Fatal(err)
		}
		exp, err := f.svc.ExportCustomer(f.ctx, f.sc, st.Customer.ID)
		if err != nil {
			t.Fatal(err)
		}
		return exp
	}
	a := export("a")
	if !a.Chain.OK || a.Chain.Scope != "customer" || a.Chain.Events != 1 || a.Chain.HeadSeq != 4 || a.Chain.PersonalChecked != 1 {
		t.Fatalf("export of an untouched customer: %+v", a.Chain)
	}
	if c := export("c"); c.Chain.OK || c.Chain.FirstBad != 3 {
		t.Fatalf("tampered event of the exported customer not reported: %+v", c.Chain)
	}
	// A tampered neighbour is reported too: its link comes from its hashed text.
	if b := export("b"); b.Chain.OK || b.Chain.FirstBad != 3 || !strings.HasPrefix(b.Chain.Problem, "neighbouring event: ") {
		t.Fatalf("tampered neighbour not reported: %+v", b.Chain)
	}
	// The head must be the stored hash of the event at its position.
	if _, err := f.st.Pool.Exec(f.ctx, `UPDATE chain_heads SET hash = sha256('x')`); err != nil {
		t.Fatal(err)
	}
	if a := export("a"); a.Chain.OK || a.Chain.Problem != "chain head hash differs" {
		t.Fatalf("forged head not reported: %+v", a.Chain)
	}
}

// Content belongs to its version: a draft's text cannot be moved onto a
// published version, which would change what customers accepted.
func TestContentCannotMoveOntoPublishedVersion(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	v1, err := f.st.CurrentVersion(f.ctx, f.st.Pool, terms.ID)
	if err != nil {
		t.Fatal(err)
	}
	var draft store.Version
	if err := f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		var err error
		draft, err = f.st.StartDraft(f.ctx, tx, f.ws.ID, terms.ID, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.Pool.Exec(f.ctx, `INSERT INTO version_contents (version_id, language, title, body_html)
		VALUES ($1, 'de', 'Draft', '<p>draft text</p>') ON CONFLICT DO NOTHING`, draft.ID); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`UPDATE version_contents SET version_id = $1 WHERE version_id = $2 AND language = 'de'`,
		`UPDATE version_contents SET version_id = $1, language = 'fr' WHERE version_id = $2`,
		`INSERT INTO version_contents (version_id, language, title, body_html) SELECT $1, 'fr', title, body_html FROM version_contents WHERE version_id = $2 AND language = 'de'`,
	} {
		if _, err := f.st.Pool.Exec(f.ctx, sql, v1.ID, draft.ID); err == nil {
			t.Errorf("%s must fail", sql)
		}
	}
	// Moving between drafts is refused too: content never changes version.
	other := f.doc("privacy", "<p>p</p>")
	var draft2 store.Version
	_ = f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		var err error
		draft2, err = f.st.StartDraft(f.ctx, tx, f.ws.ID, other.ID, nil)
		return err
	})
	if _, err := f.st.Pool.Exec(f.ctx, `UPDATE version_contents SET version_id = $1 WHERE version_id = $2 AND language = 'de'`,
		draft2.ID, draft.ID); err == nil {
		t.Error("content moved between drafts")
	}
	cs, err := f.st.Contents(f.ctx, f.st.Pool, v1.ID)
	if err != nil || len(cs) != 2 {
		t.Fatalf("published contents changed: %+v %v", cs, err)
	}
}

// customer_documents is derived from the chain. Verification replays the
// events with the recording rules and compares, so a silent change by
// someone holding the runtime role shows.
func TestCurrentStateTamperingIsDetected(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	privacy := f.doc("privacy", "<p>p</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.accept("signup", "a", f.check("signup", "a").Pending...)
	f.accept("signup", "b", f.check("signup", "b").Pending...)
	if _, err := f.svc.Withdraw(f.ctx, f.sc, consent.WithdrawInput{Customer: "b", Document: "terms", IdempotencyKey: "w"}, "api"); err != nil {
		t.Fatal(err)
	}
	if rep, err := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live); err != nil || !rep.OK {
		t.Fatalf("baseline: %+v %v", rep, err)
	}
	b, _ := f.svc.Status(f.ctx, f.sc, "b")
	tamper := []struct{ name, sql, want string }{
		{"withdrawal turned back into acceptance",
			`UPDATE customer_documents SET action = 'accepted' WHERE customer_id = $1`, "current state does not match the latest event"},
		{"decision removed",
			`DELETE FROM customer_documents WHERE customer_id = $1`, "current state is missing a decision"},
		{"decision invented",
			`INSERT INTO customer_documents (customer_id, document_id, event_id, action, version_id, version_number, updated_at, seq)
			 SELECT $1, '` + privacy.ID.String() + `', event_id, 'accepted', version_id, version_number, updated_at, seq
			 FROM customer_documents WHERE customer_id = $1`, "current state has a row no event explains"},
	}
	// VerifyChain reads its own snapshot: tamper for real, then restore.
	for _, c := range tamper {
		saved := snapshotState(t, f)
		if _, err := f.st.Pool.Exec(f.ctx, c.sql, b.Customer.ID); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		rep, err := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live)
		if err != nil || rep.OK || !strings.HasPrefix(rep.Problem, c.want) || rep.StateCustomerID != b.Customer.ID.String() {
			t.Errorf("%s: %+v %v", c.name, rep, err)
		}
		restoreState(t, f, saved)
		if rep, _ := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live); !rep.OK {
			t.Fatalf("%s: not restored: %+v", c.name, rep)
		}
	}
}

type stateRow struct {
	customer, document, event, version uuid.UUID
	action                             string
	number                             int
	updated                            time.Time
	seq                                int64
}

func snapshotState(t *testing.T, f *fixture) []stateRow {
	t.Helper()
	rows, err := f.st.Pool.Query(f.ctx, `SELECT customer_id, document_id, event_id, version_id, action, version_number, updated_at, seq FROM customer_documents`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (stateRow, error) {
		var s stateRow
		err := r.Scan(&s.customer, &s.document, &s.event, &s.version, &s.action, &s.number, &s.updated, &s.seq)
		return s, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func restoreState(t *testing.T, f *fixture, rows []stateRow) {
	t.Helper()
	err := f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(f.ctx, `DELETE FROM customer_documents`); err != nil {
			return err
		}
		for _, s := range rows {
			if _, err := tx.Exec(f.ctx, `INSERT INTO customer_documents (customer_id, document_id, event_id, action, version_id, version_number, updated_at, seq)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, s.customer, s.document, s.event, s.action, s.version, s.number, s.updated, s.seq); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A gate without documents fails closed instead of letting everyone through.
func TestEmptyGateIsMisconfigured(t *testing.T) {
	f := setup(t)
	f.gate("empty")
	_, err := f.svc.CheckGate(f.ctx, f.sc, "empty", "u1", "tr")
	if ae, ok := apperr.As(err); !ok || ae.Code != "gate_misconfigured" || ae.Status != 409 {
		t.Fatalf("want 409 gate_misconfigured, got %v", err)
	}
	stats, err := f.st.WorkspaceStats(f.ctx, f.st.Pool, f.ws.ID, store.Live)
	if err != nil || stats.MisconfigGates != 1 {
		t.Fatalf("overview count: %+v %v", stats.MisconfigGates, err)
	}
}

// A decision recorded at a gate must be about one of the gate's documents, and
// the gate must exist.
func TestRecordChecksTheGate(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>t</p>")
	f.doc("newsletter", "<p>n</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.gate("other", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	nl, err := f.svc.CheckGate(f.ctx, f.sc, "signup", "u1", "tr")
	if err != nil {
		t.Fatal(err)
	}
	newsletter, _ := f.st.DocumentByKey(f.ctx, f.st.Pool, f.ws.ID, "newsletter")
	cur, _ := f.st.CurrentVersion(f.ctx, f.st.Pool, newsletter.ID)
	cs, _ := f.st.Contents(f.ctx, f.st.Pool, cur.ID)
	tr, _ := store.PickContent(cs, "tr", "tr")
	foreign := consent.DecisionInput{Document: "newsletter", VersionID: cur.ID, SHA256: tr.SHA256, Action: "accept"}
	for _, c := range []struct {
		name, gate string
		ds         []consent.DecisionInput
		code       string
	}{
		{"unknown gate", "nope", []consent.DecisionInput{{Document: "terms", VersionID: nl.Pending[0].VersionID, SHA256: nl.Pending[0].SHA256, Action: "accept"}}, "not_found"},
		{"document of no gate", "signup", []consent.DecisionInput{foreign}, "invalid_request"},
	} {
		_, err := f.svc.Record(f.ctx, f.sc, consent.RecordInput{Customer: "u1", Gate: c.gate, Language: "tr", Decisions: c.ds,
			IdempotencyKey: uuid.NewString()}, "api")
		if !apperr.Is(err, c.code) {
			t.Errorf("%s: want %s, got %v", c.name, c.code, err)
		}
	}
	// Without a gate, any document may be decided.
	if _, err := f.svc.Record(f.ctx, f.sc, consent.RecordInput{Customer: "u1", Language: "tr",
		Decisions: []consent.DecisionInput{foreign}, IdempotencyKey: uuid.NewString()}, "api"); err != nil {
		t.Fatal(err)
	}
	// Another gate with the same document is fine.
	f.accept("other", "u2", f.check("other", "u2").Pending...)
}

// A version may take effect in the past only while no decision about the
// document has been recorded here: it is for the texts an earlier system
// showed, so imported decisions can carry their real dates.
func TestBackdatingOnlyBeforeLiveDecisions(t *testing.T) {
	f := setup(t)
	yearAgo := time.Now().AddDate(-1, 0, 0)
	terms := f.legacyDoc("terms", "<p>v1</p>", yearAgo)
	monthAgo := time.Now().AddDate(0, -1, 0)
	if v := f.publish(terms, "<p>v2</p>", &monthAgo); !v.EffectiveAt.Equal(monthAgo.UTC().Truncate(time.Microsecond)) {
		t.Fatalf("backdated version: %+v", v)
	}
	// Imports do not end backdating.
	if _, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{
		{ID: "1", Customer: "u0", Document: "terms", Version: 2, Action: "accepted", OccurredAt: monthAgo.Add(time.Hour)}}}); err != nil {
		t.Fatal(err)
	}
	weekAgo := time.Now().AddDate(0, 0, -7)
	f.publish(terms, "<p>v3</p>", &weekAgo)
	// Not before the version in effect.
	err := f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		dr, err := f.st.StartDraft(f.ctx, tx, f.ws.ID, terms.ID, nil)
		if err != nil {
			return err
		}
		_, err = f.st.PublishDraft(f.ctx, tx, f.ws, terms.ID, store.PublishInput{Revision: dr.Revision, EffectiveAt: &monthAgo}, nil)
		return err
	})
	if !apperr.Is(err, "effective_order") {
		t.Fatalf("want effective_order, got %v", err)
	}
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.accept("signup", "u1", f.check("signup", "u1").Pending...)
	dayAgo := time.Now().AddDate(0, 0, -1)
	err = f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		dr, err := f.st.StartDraft(f.ctx, tx, f.ws.ID, terms.ID, nil)
		if err != nil {
			return err
		}
		_, err = f.st.PublishDraft(f.ctx, tx, f.ws, terms.ID, store.PublishInput{Revision: dr.Revision, EffectiveAt: &dayAgo}, nil)
		return err
	})
	if !apperr.Is(err, "backdate_not_allowed") {
		t.Fatalf("want backdate_not_allowed after a live decision, got %v", err)
	}
}
