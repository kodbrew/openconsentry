package consent_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/consent"
	"github.com/kodbrew/openconsentry/internal/store"
)

// publishAt tries to publish a new version of d with the given effective time.
func (f *fixture) publishAt(d store.Document, body string, eff *time.Time) (store.Version, error) {
	f.t.Helper()
	var v store.Version
	err := f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		dr, err := f.st.StartDraft(f.ctx, tx, f.ws.ID, d.ID, nil)
		if err != nil {
			return err
		}
		dr, err = f.st.SaveDraft(f.ctx, tx, f.ws, d.ID, store.DraftInput{Revision: dr.Revision,
			Contents: []store.Content{{Language: "tr", Title: d.Name, BodyHTML: body}}}, nil)
		if err != nil {
			return err
		}
		v, err = f.st.PublishDraft(f.ctx, tx, f.ws, d.ID, store.PublishInput{Revision: dr.Revision, EffectiveAt: eff}, nil)
		return err
	})
	return v, err
}

func (f *fixture) dbNow() time.Time {
	f.t.Helper()
	var now time.Time
	if err := f.st.Pool.QueryRow(f.ctx, `SELECT now()`).Scan(&now); err != nil {
		f.t.Fatal(err)
	}
	return now
}

// published_at is the server's clock, and a version that took effect more than
// a minute before it is marked backdated, in the store and in what customers see.
func TestPublishedAtAndBackdatedAreShown(t *testing.T) {
	f := setup(t)
	monthAgo := time.Now().AddDate(0, -1, 0).UTC().Truncate(time.Microsecond)
	before := f.dbNow()
	terms := f.legacyDoc("terms", "<p>v1</p>", monthAgo)
	after := f.dbNow()
	vs, err := f.st.ListVersions(f.ctx, f.st.Pool, terms.ID)
	if err != nil || len(vs) != 1 {
		t.Fatalf("versions: %+v %v", vs, err)
	}
	v1 := vs[0]
	if !v1.EffectiveAt.Equal(monthAgo) || v1.PublishedAt == nil || v1.PublishedAt.Before(before) || v1.PublishedAt.After(after) || !v1.Backdated {
		t.Fatalf("backdated version: eff=%v pub=%v backdated=%v (db clock %v..%v)", v1.EffectiveAt, v1.PublishedAt, v1.Backdated, before, after)
	}
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	p := f.check("signup", "u1").Pending[0]
	if !p.Backdated || !p.PublishedAt.Equal(*v1.PublishedAt) || !p.EffectiveAt.Equal(monthAgo) {
		t.Fatalf("gate check must show both times: %+v", p)
	}
	rec := f.accept("signup", "u1", p)

	// A version published "now", or a few seconds in the past, is not
	// backdated: it takes effect at its publication time.
	almostNow := time.Now().Add(-10 * time.Second)
	v2 := f.publish(terms, "<p>v2</p>", &almostNow)
	if v2.Backdated || v2.EffectiveAt == nil || v2.PublishedAt == nil || !v2.EffectiveAt.Equal(*v2.PublishedAt) {
		t.Fatalf("version published now: %+v", v2)
	}
	if d := f.check("signup", "u1").Pending[0]; d.Backdated || !d.PublishedAt.Equal(*v2.PublishedAt) {
		t.Fatalf("gate check of a version published now: %+v", d)
	}

	// The export carries both times and the flag for every version.
	exp, err := f.svc.ExportCustomer(f.ctx, f.sc, rec.Events[0].CustomerID)
	if err != nil || len(exp.Versions) != 1 {
		t.Fatalf("export: %+v %v", exp.Versions, err)
	}
	if ev := exp.Versions[0]; !ev.Backdated || ev.PublishedAt == nil || !ev.PublishedAt.Equal(*v1.PublishedAt) || !ev.EffectiveAt.Equal(monthAgo) {
		t.Fatalf("export version: %+v", ev)
	}
	if !strings.Contains(strings.Join(exp.Verification, " "), "published_at") {
		t.Fatal("verification steps must explain published_at and backdated")
	}
}

// rawPublish publishes the draft of a document with plain SQL, the way code
// that bypasses the app would, inside a transaction that is rolled back.
func (f *fixture) rawPublish(d store.Document, set string, args ...any) error {
	f.t.Helper()
	var dr store.Version
	if err := f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		var err error
		dr, err = f.st.StartDraft(f.ctx, tx, f.ws.ID, d.ID, nil)
		if err != nil {
			return err
		}
		_, err = f.st.SaveDraft(f.ctx, tx, f.ws, d.ID, store.DraftInput{Revision: dr.Revision,
			Contents: []store.Content{{Language: "tr", Title: d.Name, BodyHTML: "<p>raw</p>"}}}, nil)
		return err
	}); err != nil {
		f.t.Fatal(err)
	}
	tx, err := f.st.Pool.Begin(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer tx.Rollback(context.WithoutCancel(f.ctx)) //nolint:errcheck
	if _, err := tx.Exec(f.ctx, `UPDATE version_contents SET sha256 = sha256(convert_to(body_html, 'UTF8')) WHERE version_id = $1`, dr.ID); err != nil {
		f.t.Fatal(err)
	}
	_, err = tx.Exec(f.ctx, `UPDATE document_versions SET status = 'published', `+set+` WHERE id = $1`, append([]any{dr.ID}, args...)...)
	return err
}

// The database enforces the publication rules, whatever code writes to it.
func TestVersionTriggerEnforcesPublicationRules(t *testing.T) {
	f := setup(t)
	yearAgo := time.Now().AddDate(-1, 0, 0).UTC().Truncate(time.Microsecond)
	terms := f.legacyDoc("terms", "<p>v1</p>", yearAgo)

	// A version is created as a draft.
	if _, err := f.st.Pool.Exec(f.ctx, `INSERT INTO document_versions (workspace_id, document_id, number, status, effective_at, published_at)
		VALUES ($1, $2, 9, 'published', now(), now())`, f.ws.ID, terms.ID); err == nil {
		t.Error("inserting a published version must fail")
	}
	cases := []struct {
		name string
		set  string
		args []any
	}{
		{"published_at chosen by the caller", `effective_at = now(), published_at = now() - interval '1 hour'`, nil},
		{"published_at in the future", `effective_at = now() + interval '1 day', published_at = now() + interval '1 hour'`, nil},
		{"same effective time as the previous version", `effective_at = $2, published_at = now()`, []any{yearAgo}},
		{"before the previous version", `effective_at = $2, published_at = now()`, []any{yearAgo.Add(-time.Hour)}},
		{"before 2000", `effective_at = '1999-12-31T23:59:59Z', published_at = now()`, nil},
	}
	for _, c := range cases {
		if err := f.rawPublish(terms, c.set, c.args...); err == nil {
			t.Errorf("%s: must fail", c.name)
		}
	}
	// The rules leave a correct publication alone.
	if err := f.rawPublish(terms, `effective_at = now(), published_at = now()`); err != nil {
		t.Fatalf("a correct publication: %v", err)
	}
	if err := f.rawPublish(terms, `effective_at = $2, published_at = now()`, yearAgo.Add(time.Hour)); err != nil {
		t.Fatalf("a correct backdated publication: %v", err)
	}

	// Not at or before an imported decision of an earlier version.
	occ := yearAgo.AddDate(0, 6, 0)
	if _, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{
		{ID: "1", Customer: "u0", Document: "terms", Version: 1, Action: "accepted", OccurredAt: occ}}}); err != nil {
		t.Fatal(err)
	}
	if err := f.rawPublish(terms, `effective_at = $2, published_at = now()`, occ); err == nil {
		t.Error("taking effect at an imported decision of an earlier version must fail")
	}
	if err := f.rawPublish(terms, `effective_at = $2, published_at = now()`, occ.Add(time.Second)); err != nil {
		t.Fatalf("after the imported decision: %v", err)
	}

	// After a decision recorded here, no past effective time.
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.accept("signup", "u1", f.check("signup", "u1").Pending...)
	if err := f.rawPublish(terms, `effective_at = now() - interval '2 minutes', published_at = now()`); err == nil {
		t.Error("a backdated publication after a live decision must fail")
	}
	if err := f.rawPublish(terms, `effective_at = now() - interval '30 seconds', published_at = now()`); err != nil {
		t.Fatalf("within the minute of tolerance: %v", err)
	}
}

// The app refuses what the trigger refuses, with clear codes.
func TestPublishRulesInTheApp(t *testing.T) {
	f := setup(t)
	yearAgo := time.Now().AddDate(-1, 0, 0).UTC().Truncate(time.Microsecond)
	terms := f.legacyDoc("terms", "<p>v1</p>", yearAgo)

	// Strictly after the previous version.
	if _, err := f.publishAt(terms, "<p>same</p>", &yearAgo); !apperr.Is(err, "effective_order") {
		t.Fatalf("same effective time: want effective_order, got %v", err)
	}
	// A mistyped year.
	typo := time.Date(201, 5, 1, 0, 0, 0, 0, time.UTC)
	if _, err := f.publishAt(terms, "<p>typo</p>", &typo); !apperr.Is(err, "effective_at_out_of_range") {
		t.Fatalf("year 201: want effective_at_out_of_range, got %v", err)
	} else if ae, _ := apperr.As(err); ae.Status != 400 {
		t.Fatalf("year 201: want 400, got %d", ae.Status)
	}
	// Not at or before decisions imported for earlier versions.
	occ := yearAgo.AddDate(0, 6, 0)
	if _, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{
		{ID: "1", Customer: "u0", Document: "terms", Version: 1, Action: "accepted", OccurredAt: occ}}}); err != nil {
		t.Fatal(err)
	}
	early := occ.Add(-24 * time.Hour)
	_, err := f.publishAt(terms, "<p>v2</p>", &early)
	if !apperr.Is(err, "backdate_before_imports") {
		t.Fatalf("before an imported decision: want backdate_before_imports, got %v", err)
	}
	if ae, _ := apperr.As(err); ae.Status != 409 {
		t.Fatalf("want 409, got %d", ae.Status)
	}
	later := occ.Add(time.Hour)
	if v, err := f.publishAt(terms, "<p>v2</p>", &later); err != nil || !v.Backdated {
		t.Fatalf("after the imported decision: %+v %v", v, err)
	}
	// The imported decision still names the version in effect when it happened.
	if rep, err := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live); err != nil || !rep.OK {
		t.Fatalf("chain: %+v %v", rep, err)
	}
}

// An imported decision must have happened before the next version took
// effect: then the customer saw the next version, not the one named.
func TestImportRefusesDecisionAfterNextVersion(t *testing.T) {
	f := setup(t)
	yearAgo := time.Now().AddDate(-1, 0, 0)
	halfYearAgo := time.Now().AddDate(0, -6, 0).UTC().Truncate(time.Microsecond)
	f.legacyDoc("terms", "<p>v1</p>", yearAgo)
	terms, err := f.st.DocumentByKey(f.ctx, f.st.Pool, f.ws.ID, "terms")
	if err != nil {
		t.Fatal(err)
	}
	f.publish(terms, "<p>v2</p>", &halfYearAgo)
	ok := consent.ImportEvent{ID: "ok", Customer: "u1", Document: "terms", Version: 1, Action: "accepted", OccurredAt: halfYearAgo.Add(-time.Hour)}
	for name, occ := range map[string]time.Time{
		"at the next version":    halfYearAgo,
		"after the next version": halfYearAgo.AddDate(0, 1, 0),
	} {
		bad := consent.ImportEvent{ID: "bad", Customer: "u2", Document: "terms", Version: 1, Action: "accepted", OccurredAt: occ}
		_, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{ok, bad}})
		ae, isApp := apperr.As(err)
		if !isApp || ae.Status != 400 || ae.Code != "invalid_request" || ae.Details["index"] != 1 || ae.Details["next_version"] != 2 {
			t.Errorf("%s: want 400 naming index 1 and version 2, got %v", name, err)
		}
	}
	if res, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{ok,
		{ID: "v2", Customer: "u2", Document: "terms", Version: 2, Action: "accepted", OccurredAt: halfYearAgo.AddDate(0, 1, 0)}}}); err != nil || res.Imported != 2 {
		t.Fatalf("decisions in their versions' time: %+v %v", res, err)
	}
}

// Erasure leaves a tombstone for each imported source id; importing one of
// them again is refused, while unrelated ids and systems still import.
func TestImportAfterErasureIsRefused(t *testing.T) {
	f := setup(t)
	then := time.Date(2024, 3, 1, 9, 30, 0, 0, time.UTC)
	f.legacyDoc("terms", "<p>t</p>", then.AddDate(0, -1, 0))
	ev := func(id, cust string) consent.ImportEvent {
		return consent.ImportEvent{ID: id, Customer: cust, Document: "terms", Version: 1, Action: "accepted", OccurredAt: then}
	}
	if _, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{ev("dave-1", "dave"), ev("erin-1", "erin")}}); err != nil {
		t.Fatal(err)
	}
	st, err := f.svc.Status(f.ctx, f.sc, "dave")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Erase(f.ctx, f.sc, st.Customer.ID, nil, "test"); err != nil {
		t.Fatal(err)
	}
	// The tombstone names neither the customer nor their key.
	var rows int
	var linked bool
	if err := f.st.Pool.QueryRow(f.ctx, `SELECT count(*), coalesce(bool_or(position($1::bytea in ref) > 0), false) FROM import_tombstones`,
		[]byte(st.Customer.ID.String())).Scan(&rows, &linked); err != nil || rows != 1 || linked {
		t.Fatalf("tombstones: %d linked=%v %v", rows, linked, err)
	}
	// Re-importing the erased decision, also as the second event of a batch
	// or under another customer id, is refused with its index.
	for name, in := range map[string]struct {
		events []consent.ImportEvent
		index  int
	}{
		"alone":            {[]consent.ImportEvent{ev("dave-1", "dave")}, 0},
		"second in batch":  {[]consent.ImportEvent{ev("new-1", "frank"), ev("dave-1", "dave")}, 1},
		"another customer": {[]consent.ImportEvent{ev("dave-1", "someone-else")}, 0},
	} {
		_, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: in.events})
		ae, isApp := apperr.As(err)
		if !isApp || ae.Code != "import_erased" || ae.Status != 409 || ae.Details["index"] != in.index {
			t.Errorf("%s: want 409 import_erased at index %d, got %v", name, in.index, err)
		}
	}
	if _, err := f.svc.Status(f.ctx, f.sc, "frank"); !apperr.Is(err, "not_found") {
		t.Fatalf("a refused batch must store nothing: %v", err)
	}
	// Erin was not erased; her decision is still found as existing.
	if res, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{ev("erin-1", "erin")}}); err != nil || res.Existing != 1 {
		t.Fatalf("not erased: %+v %v", res, err)
	}
	// Tombstones are per system and per mode.
	if res, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "other-crm", Events: []consent.ImportEvent{ev("dave-1", "dave")}}); err != nil || res.Imported != 1 {
		t.Fatalf("another system: %+v %v", res, err)
	}
	test := f.sc
	test.Mode = store.Test
	if res, err := f.svc.Import(f.ctx, test, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{ev("dave-1", "dave")}}); err != nil || res.Imported != 1 {
		t.Fatalf("test mode: %+v %v", res, err)
	}
}

// The tombstone key comes from the server configuration and is never written
// to the database, nor is the per-workspace key derived from it.
func TestTombstoneKeyIsNeverStored(t *testing.T) {
	f := setup(t)
	then := time.Date(2024, 3, 1, 9, 30, 0, 0, time.UTC)
	f.legacyDoc("terms", "<p>t</p>", then.AddDate(0, -1, 0))
	if _, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{
		{ID: "g-1", Customer: "grace", Document: "terms", Version: 1, Action: "accepted", OccurredAt: then}}}); err != nil {
		t.Fatal(err)
	}
	st, _ := f.svc.Status(f.ctx, f.sc, "grace")
	if err := f.svc.Erase(f.ctx, f.sc, st.Customer.ID, nil, "test"); err != nil {
		t.Fatal(err)
	}
	m := hmac.New(sha256.New, f.st.TombstoneKey)
	m.Write([]byte("openconsentry.import-tombstone.v1\x00" + f.ws.ID.String() + "\x00live"))
	derived := m.Sum(nil)
	needles := []string{
		string(f.st.TombstoneKey),
		hex.EncodeToString(f.st.TombstoneKey),
		hex.EncodeToString(derived),
	}
	// The stored tombstone is the HMAC under the derived key, so the test
	// above really looked for the key that was used.
	want := hmac.New(sha256.New, derived)
	want.Write([]byte("legacy\x00g-1"))
	var found bool
	if err := f.st.Pool.QueryRow(f.ctx, `SELECT EXISTS (SELECT 1 FROM import_tombstones WHERE ref = $1)`, want.Sum(nil)).Scan(&found); err != nil || !found {
		t.Fatalf("tombstone not found under the derived key: %v", err)
	}
	tables, err := f.st.Pool.Query(f.ctx, `SELECT quote_ident(table_name) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'`)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(tables, pgx.RowTo[string])
	if err != nil || len(names) < 10 {
		t.Fatalf("tables: %v %v", names, err)
	}
	for _, name := range names {
		var dump string
		if err := f.st.Pool.QueryRow(f.ctx, `SELECT coalesce(string_agg(t::text, ' '), '') FROM `+name+` t`).Scan(&dump); err != nil {
			t.Fatal(err)
		}
		for _, n := range needles {
			if strings.Contains(strings.ToLower(dump), strings.ToLower(n)) {
				t.Fatalf("key material found in table %s", name)
			}
		}
	}
}

// Without a tombstone key, imports and the erasure of imported customers are
// refused rather than run without tombstones.
func TestNoTombstoneKeyFailsSafe(t *testing.T) {
	f := setup(t)
	then := time.Date(2024, 3, 1, 9, 30, 0, 0, time.UTC)
	terms := f.legacyDoc("terms", "<p>t</p>", then.AddDate(0, -1, 0))
	if _, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{
		{ID: "h-1", Customer: "heidi", Document: "terms", Version: 1, Action: "accepted", OccurredAt: then}}}); err != nil {
		t.Fatal(err)
	}
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.accept("signup", "ivan", f.check("signup", "ivan").Pending...)
	f.st.TombstoneKey = nil
	if _, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{
		{ID: "h-2", Customer: "heidi", Document: "terms", Version: 1, Action: "accepted", OccurredAt: then}}}); !apperr.Is(err, "tombstone_key_missing") {
		t.Fatalf("import without a key: want tombstone_key_missing, got %v", err)
	}
	heidi, _ := f.svc.Status(f.ctx, f.sc, "heidi")
	if err := f.svc.Erase(f.ctx, f.sc, heidi.Customer.ID, nil, "test"); !apperr.Is(err, "tombstone_key_missing") {
		t.Fatalf("erasing an imported customer without a key: want tombstone_key_missing, got %v", err)
	}
	if again, _ := f.svc.Status(f.ctx, f.sc, "heidi"); again.Customer.ErasedAt != nil {
		t.Fatal("a refused erasure must change nothing")
	}
	// A customer without imported decisions needs no tombstone.
	ivan, _ := f.svc.Status(f.ctx, f.sc, "ivan")
	if err := f.svc.Erase(f.ctx, f.sc, ivan.Customer.ID, nil, "test"); err != nil {
		t.Fatalf("erasing a customer without imports: %v", err)
	}
	f.st.TombstoneKey = []byte("too-short")
	if _, err := f.svc.Import(f.ctx, f.sc, consent.ImportInput{System: "legacy", Events: []consent.ImportEvent{
		{ID: "h-3", Customer: "judy", Document: "terms", Version: 1, Action: "accepted", OccurredAt: then}}}); !apperr.Is(err, "tombstone_key_missing") {
		t.Fatalf("import with a short key: want tombstone_key_missing, got %v", err)
	}
}

// Verification checks that every decision recorded here names the version
// that was in effect when it was recorded.
func TestVerifyChainChecksVersionInEffect(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	v1 := f.check("signup", "u1").Pending[0]
	f.accept("signup", "u1", v1)
	f.publish(terms, "<p>v2</p>", nil)
	f.accept("signup", "u2", f.check("signup", "u2").Pending...)
	// Withdrawing an acceptance of the older version is fine.
	if _, err := f.svc.Withdraw(f.ctx, f.sc, consent.WithdrawInput{Customer: "u1", Document: "terms", IdempotencyKey: "w"}, "api"); err != nil {
		t.Fatal(err)
	}
	if rep, err := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live); err != nil || !rep.OK {
		t.Fatalf("honest chain: %+v %v", rep, err)
	}

	appendRaw := func(cust string, v consent.DocumentView, action string) int64 {
		var seq int64
		err := f.st.Tx(f.ctx, func(tx pgx.Tx) error {
			c, err := f.st.EnsureCustomer(f.ctx, tx, f.ws.ID, store.Live, cust)
			if err != nil {
				return err
			}
			sum, _ := hex.DecodeString(v.SHA256)
			evs, err := f.st.AppendEvents(f.ctx, tx, f.ws.ID, store.Live, []store.NewEvent{{Customer: c, DocumentID: terms.ID, DocumentKey: "terms",
				VersionID: v.VersionID, VersionNumber: v.Version, Language: v.Language, SHA256: sum, Action: action, Source: "api"}})
			if err == nil {
				seq = evs[0].Seq
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return seq
	}
	// An acceptance of v1 recorded while v2 is in effect, well beyond the
	// minute allowed for clocks that differ.
	f.st.Now = func() time.Time { return time.Now().Add(2 * time.Hour).UTC().Truncate(time.Microsecond) }
	seq := appendRaw("u3", v1, "accepted")
	f.st.Now = func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }
	rep, err := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live)
	if err != nil || rep.OK || rep.FirstBad != seq || rep.Problem != "a newer version was in effect when the decision was recorded" {
		t.Fatalf("decision on a superseded version: %+v %v", rep, err)
	}
}

// A decision naming a version that had not taken effect yet is reported.
func TestVerifyChainReportsVersionNotYetInEffect(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	future := time.Now().Add(time.Hour)
	v2 := f.publish(terms, "<p>v2</p>", &future)
	cs, err := f.st.Contents(f.ctx, f.st.Pool, v2.ID)
	if err != nil {
		t.Fatal(err)
	}
	var seq int64
	err = f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		c, err := f.st.EnsureCustomer(f.ctx, tx, f.ws.ID, store.Live, "u1")
		if err != nil {
			return err
		}
		sum, _ := hex.DecodeString(cs[0].SHA256)
		evs, err := f.st.AppendEvents(f.ctx, tx, f.ws.ID, store.Live, []store.NewEvent{{Customer: c, DocumentID: terms.ID, DocumentKey: "terms",
			VersionID: v2.ID, VersionNumber: v2.Number, Language: cs[0].Language, SHA256: sum, Action: "accepted", Source: "api"}})
		if err == nil {
			seq = evs[0].Seq
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := f.st.VerifyChain(f.ctx, f.ws.ID, store.Live)
	if err != nil || rep.OK || rep.FirstBad != seq || rep.Problem != "version was not in effect when the decision was recorded" {
		t.Fatalf("decision on a scheduled version: %+v %v", rep, err)
	}
}

// The export links each of the customer's events to both neighbours in the
// chain, and the server checks both links.
func TestExportLinksBothNeighbours(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	f.accept("signup", "a", f.check("signup", "a").Pending...)
	f.accept("signup", "b", f.check("signup", "b").Pending...)
	if _, err := f.svc.Withdraw(f.ctx, f.sc, consent.WithdrawInput{Customer: "a", Document: "terms", IdempotencyKey: "w"}, "api"); err != nil {
		t.Fatal(err)
	}
	f.accept("signup", "c", f.check("signup", "c").Pending...)
	st, _ := f.svc.Status(f.ctx, f.sc, "a")
	exp, err := f.svc.ExportCustomer(f.ctx, f.sc, st.Customer.ID)
	if err != nil || !exp.Chain.OK || len(exp.Events) != 2 || len(exp.Chain.Links) != 2 {
		t.Fatalf("export: %+v %v", exp.Chain, err)
	}
	for i, e := range exp.Events {
		l := exp.Chain.Links[i]
		if l.Seq != e.Seq || l.PrevEventHash != e.PrevHash || l.NextPrevHash != e.Hash {
			t.Fatalf("link %d: %+v for event seq=%d prev=%s hash=%s", i, l, e.Seq, e.PrevHash, e.Hash)
		}
	}
	if exp.Chain.Links[0].PrevEventHash != strings.Repeat("0", 64) {
		t.Fatalf("the first event links to the zero hash: %+v", exp.Chain.Links[0])
	}
	if !strings.Contains(strings.Join(exp.Verification, " "), "next_prev_hash") {
		t.Fatal("verification steps must explain the forward link")
	}

	// The head has no next event.
	cst, _ := f.svc.Status(f.ctx, f.sc, "c")
	cexp, err := f.svc.ExportCustomer(f.ctx, f.sc, cst.Customer.ID)
	if err != nil || !cexp.Chain.OK || cexp.Chain.Links[0].NextPrevHash != "" {
		t.Fatalf("head export: %+v %v", cexp.Chain, err)
	}

	// An event whose successor does not link to it is reported.
	evs := append([]store.Event(nil), exp.Events...)
	evs[0].Hash = strings.Repeat("ab", 32)
	err = f.st.Snapshot(f.ctx, func(tx pgx.Tx) error {
		rep, err := f.st.VerifyCustomerEvents(f.ctx, tx, f.ws.ID, store.Live, st.Customer.Salt, evs)
		if err != nil {
			return err
		}
		if rep.OK || rep.FirstBad != evs[0].Seq || rep.Problem != "next event does not link to this one" {
			t.Errorf("broken forward link: %+v", rep)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Recording at a gate share-locks the gate, so a concurrent change of its
// documents is ordered before the membership check.
func TestRecordWaitsForGateChange(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>t</p>")
	privacy := f.doc("privacy", "<p>p</p>")
	g, err := f.st.CreateGate(f.ctx, f.st.Pool, f.ws.ID, store.GateInput{Key: "signup", Name: "signup", Documents: []store.GateDocumentSpec{
		{DocumentID: terms.ID, Required: true}, {DocumentID: privacy.ID, Required: true}}})
	if err != nil {
		t.Fatal(err)
	}
	var p consent.DocumentView
	for _, d := range f.check("signup", "u1").Pending {
		if d.Document == "privacy" {
			p = d
		}
	}
	tx, err := f.st.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.WithoutCancel(f.ctx)) //nolint:errcheck
	if _, err := f.st.UpdateGate(f.ctx, tx, f.ws.ID, g.ID, store.GateInput{Key: "signup", Name: "signup",
		Documents: []store.GateDocumentSpec{{DocumentID: terms.ID, Required: true}}}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := f.svc.Record(f.ctx, f.sc, consent.RecordInput{Customer: "u1", Gate: "signup", Language: "tr",
			Decisions:      []consent.DecisionInput{{Document: "privacy", VersionID: p.VersionID, SHA256: p.SHA256, Action: "accept"}},
			IdempotencyKey: uuid.NewString()}, "api")
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("recording must wait for the gate change, returned %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !apperr.Is(err, "invalid_request") {
		t.Fatalf("after the gate dropped the document: want invalid_request, got %v", err)
	}
}
