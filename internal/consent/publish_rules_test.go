package consent_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

// rawDraft makes sure d has a draft with text and returns its id.
func (f *fixture) rawDraft(d store.Document) uuid.UUID {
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
	return dr.ID
}

// rawPublishIn publishes a draft with plain SQL inside tx, the way code that
// bypasses the app would, and returns the stored published_at.
func (f *fixture) rawPublishIn(tx pgx.Tx, vid uuid.UUID, set string, args ...any) (time.Time, error) {
	f.t.Helper()
	if _, err := tx.Exec(f.ctx, `UPDATE version_contents SET sha256 = sha256(convert_to(body_html, 'UTF8')) WHERE version_id = $1`, vid); err != nil {
		return time.Time{}, err
	}
	var pub time.Time
	err := tx.QueryRow(f.ctx, `UPDATE document_versions SET status = 'published', `+set+` WHERE id = $1 RETURNING published_at`,
		append([]any{vid}, args...)...).Scan(&pub)
	return pub, err
}

// rawPublish publishes the draft of d with plain SQL in a transaction that is
// rolled back.
func (f *fixture) rawPublish(d store.Document, set string, args ...any) error {
	f.t.Helper()
	vid := f.rawDraft(d)
	tx, err := f.st.Pool.Begin(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer tx.Rollback(context.WithoutCancel(f.ctx)) //nolint:errcheck
	_, err = f.rawPublishIn(tx, vid, set, args...)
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
		{"same effective time as the previous version", `effective_at = $2, published_at = now()`, []any{yearAgo}},
		{"before the previous version", `effective_at = $2, published_at = now()`, []any{yearAgo.Add(-time.Hour)}},
		{"before 2000", `effective_at = '1999-12-31T23:59:59Z', published_at = now()`, nil},
		{"more than 10 years ahead", `effective_at = now() + interval '10 years 1 day', published_at = now()`, nil},
	}
	for _, c := range cases {
		if err := f.rawPublish(terms, c.set, c.args...); err == nil {
			t.Errorf("%s: must fail", c.name)
		}
	}
	// A stored text hash must be the hash of the text.
	vid := f.rawDraft(terms)
	func() {
		tx, err := f.st.Pool.Begin(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(context.WithoutCancel(f.ctx)) //nolint:errcheck
		if _, err := tx.Exec(f.ctx, `UPDATE version_contents SET sha256 = sha256('other') WHERE version_id = $1`, vid); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(f.ctx, `UPDATE document_versions SET status = 'published', effective_at = now(), published_at = now() WHERE id = $1`, vid); err == nil {
			t.Error("a content hash that does not match its text must fail")
		}
	}()
	// The rules leave a correct publication alone, and the caller's
	// published_at is replaced by the database clock.
	if err := f.rawPublish(terms, `effective_at = now(), published_at = now()`); err != nil {
		t.Fatalf("a correct publication: %v", err)
	}
	if err := f.rawPublish(terms, `effective_at = NULL, published_at = NULL`); err != nil {
		t.Fatalf("a publication without times: %v", err)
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
	if err := f.rawPublish(terms, `effective_at = clock_timestamp() - interval '2 minutes', published_at = now()`); err == nil {
		t.Error("a backdated publication after a live decision must fail")
	}
	if err := f.rawPublish(terms, `effective_at = clock_timestamp() - interval '30 seconds', published_at = now()`); err != nil {
		t.Fatalf("within the minute of tolerance: %v", err)
	}
}

// published_at is the database clock when the row is published, not the
// start of the transaction: a transaction opened long before cannot pass an
// old time, its own or the caller's, as the publication time.
func TestPublicationTimeIsNotTransactionStart(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	vid := f.rawDraft(terms)
	tx, err := f.st.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.WithoutCancel(f.ctx)) //nolint:errcheck
	var start time.Time
	if err := tx.QueryRow(f.ctx, `SELECT now()`).Scan(&start); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond)
	pub, err := f.rawPublishIn(tx, vid, `effective_at = now(), published_at = now() - interval '1 day'`)
	if err != nil {
		t.Fatal(err)
	}
	if pub.Sub(start) < time.Second {
		t.Fatalf("published_at %v is not the publication time (transaction start %v)", pub, start)
	}
	// The effective time the caller took from the transaction start is now
	// more than a second before the publication; still within the grace.
	_ = tx.Rollback(f.ctx)

	// The app's publication behaves the same in an old transaction.
	var v store.Version
	err = f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(f.ctx, `SELECT now()`).Scan(&start); err != nil {
			return err
		}
		time.Sleep(1200 * time.Millisecond)
		dr, err := f.st.StartDraft(f.ctx, tx, f.ws.ID, terms.ID, nil)
		if err != nil {
			return err
		}
		v, err = f.st.PublishDraft(f.ctx, tx, f.ws, terms.ID, store.PublishInput{Revision: dr.Revision}, nil)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if v.PublishedAt.Sub(start) < time.Second || !v.EffectiveAt.Equal(*v.PublishedAt) {
		t.Fatalf("app publication in an old transaction: start %v, %+v", start, v)
	}
}

// Publishing needs READ COMMITTED, so the checks see decisions recorded
// after an older snapshot was taken.
func TestPublicationRefusesRepeatableRead(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	vid := f.rawDraft(terms)
	for _, iso := range []pgx.TxIsoLevel{pgx.RepeatableRead, pgx.Serializable} {
		tx, err := f.st.Pool.BeginTx(f.ctx, pgx.TxOptions{IsoLevel: iso})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.rawPublishIn(tx, vid, `effective_at = now(), published_at = now()`); err == nil {
			t.Errorf("%s: publishing must fail", iso)
		}
		_ = tx.Rollback(f.ctx)
	}
}

// Versions are published in the order of their numbers.
func TestPublicationFollowsVersionNumbers(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	insertDraft := func(n int) uuid.UUID {
		var id uuid.UUID
		if err := f.st.Pool.QueryRow(f.ctx, `INSERT INTO document_versions (workspace_id, document_id, number, status)
			VALUES ($1, $2, $3, 'draft') RETURNING id`, f.ws.ID, terms.ID, n).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := f.st.Pool.Exec(f.ctx, `INSERT INTO version_contents (version_id, language, title, body_html) VALUES ($1, 'tr', 't', '<p>x</p>')`, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	publish := func(id uuid.UUID) error {
		return f.st.Tx(f.ctx, func(tx pgx.Tx) error {
			_, err := f.rawPublishIn(tx, id, `effective_at = NULL`)
			return err
		})
	}
	if err := publish(insertDraft(3)); err != nil {
		t.Fatalf("version 3: %v", err)
	}
	if err := publish(insertDraft(2)); err == nil {
		t.Fatal("publishing version 2 after version 3 must fail")
	}
}

// A long wait for the document lock fails instead of publishing late.
func TestPublishGivesUpOnALockedDocument(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.st.PublishLockTimeout = 200 * time.Millisecond
	tx, err := f.st.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.WithoutCancel(f.ctx)) //nolint:errcheck
	if _, err := tx.Exec(f.ctx, `SELECT 1 FROM documents WHERE id = $1 FOR UPDATE`, terms.ID); err != nil {
		t.Fatal(err)
	}
	err = f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		_, err := f.st.PublishDraft(f.ctx, tx, f.ws, terms.ID, store.PublishInput{Revision: 1}, nil)
		return err
	})
	if !apperr.Is(err, "document_busy") {
		t.Fatalf("want document_busy, got %v", err)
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
	// Not more than 10 years ahead.
	far := time.Now().AddDate(10, 0, 2)
	if _, err := f.publishAt(terms, "<p>far</p>", &far); !apperr.Is(err, "effective_at_out_of_range") {
		t.Fatalf("11 years ahead: want effective_at_out_of_range, got %v", err)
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

// An export reads its neighbours in full: their hashed canonical text is what
// links them, so changing a neighbour's prev_hash column alone is reported.
// The export itself carries only each neighbour's position and hash: nothing
// about other customers' decisions.
func TestExportChecksNeighboursFromTheirText(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	for _, u := range []string{"a", "b", "c"} {
		f.accept("signup", u, f.check("signup", u).Pending...)
	}
	st, _ := f.svc.Status(f.ctx, f.sc, "a")
	exp, err := f.svc.ExportCustomer(f.ctx, f.sc, st.Customer.ID)
	if err != nil || !exp.Chain.OK || len(exp.Chain.Neighbours) != 2 {
		t.Fatalf("export: %+v %v", exp.Chain, err)
	}
	var hashes [2]string
	if err := f.st.Pool.QueryRow(f.ctx, `SELECT encode(hash, 'hex') FROM consent_events WHERE seq = 2`).Scan(&hashes[0]); err != nil {
		t.Fatal(err)
	}
	if err := f.st.Pool.QueryRow(f.ctx, `SELECT encode(hash, 'hex') FROM consent_events WHERE seq = 3`).Scan(&hashes[1]); err != nil {
		t.Fatal(err)
	}
	for _, n := range exp.Chain.Neighbours {
		if n.Seq < 2 || n.Seq > 3 || n.Hash != hashes[n.Seq-2] {
			t.Fatalf("neighbour %+v", n)
		}
	}
	if len(exp.Chain.Links) != 1 || exp.Chain.Links[0].NextPrevHash != exp.Events[0].Hash {
		t.Fatalf("links: %+v", exp.Chain.Links)
	}
	// The other customers' decisions are not in the export.
	raw, err := json.Marshal(exp)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"b", "c"} {
		other, _ := f.svc.Status(f.ctx, f.sc, u)
		if strings.Contains(string(raw), other.Customer.ID.String()) {
			t.Fatalf("the export names customer %s", u)
		}
	}
	if strings.Count(string(raw), `"canonical":`) != len(exp.Events) {
		t.Fatalf("the export carries canonical text beyond its own events")
	}
	if _, err := f.st.Pool.Exec(f.ctx, `ALTER TABLE consent_events DISABLE TRIGGER consent_events_append_only`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.Pool.Exec(f.ctx, `UPDATE consent_events SET prev_hash = sha256('x') WHERE seq = 2`); err != nil {
		t.Fatal(err)
	}
	exp, err = f.svc.ExportCustomer(f.ctx, f.sc, st.Customer.ID)
	if err != nil || exp.Chain.OK || exp.Chain.FirstBad != 2 || !strings.HasPrefix(exp.Chain.Problem, "neighbouring event: ") {
		t.Fatalf("tampered neighbour column: %+v %v", exp.Chain, err)
	}
}

// An export lists every published version of the documents involved and
// checks that each decision recorded here names the version then in effect.
func TestExportChecksVersionInEffect(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>v1</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	v1 := f.check("signup", "u1").Pending[0]
	f.accept("signup", "u1", v1)
	f.publish(terms, "<p>v2</p>", nil)
	st, _ := f.svc.Status(f.ctx, f.sc, "u1")
	exp, err := f.svc.ExportCustomer(f.ctx, f.sc, st.Customer.ID)
	if err != nil || !exp.Chain.OK || len(exp.History) != 2 || exp.History[0].Version != 1 || exp.History[1].Version != 2 ||
		exp.History[1].PublishedAt.IsZero() || exp.History[1].Backdated {
		t.Fatalf("export: %+v %+v %v", exp.Chain, exp.History, err)
	}
	// An acceptance of v1 recorded long after v2 took effect.
	f.st.Now = func() time.Time { return time.Now().Add(2 * time.Hour).UTC().Truncate(time.Microsecond) }
	err = f.st.Tx(f.ctx, func(tx pgx.Tx) error {
		c, err := f.st.EnsureCustomer(f.ctx, tx, f.ws.ID, store.Live, "u1")
		if err != nil {
			return err
		}
		sum, _ := hex.DecodeString(v1.SHA256)
		_, err = f.st.AppendEvents(f.ctx, tx, f.ws.ID, store.Live, []store.NewEvent{{Customer: c, DocumentID: terms.ID, DocumentKey: "terms",
			VersionID: v1.VersionID, VersionNumber: v1.Version, Language: v1.Language, SHA256: sum, Action: "accepted", Source: "api"}})
		return err
	})
	f.st.Now = func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }
	if err != nil {
		t.Fatal(err)
	}
	exp, err = f.svc.ExportCustomer(f.ctx, f.sc, st.Customer.ID)
	if err != nil || exp.Chain.OK || exp.Chain.Problem != "a newer version was in effect when the decision was recorded" {
		t.Fatalf("export of a decision on a superseded version: %+v %v", exp.Chain, err)
	}
}

// recorded_at is taken after the document locks, so a decision that waited
// for a publication is dated when it was actually recorded.
func TestRecordedAtIsTakenAfterTheLocks(t *testing.T) {
	f := setup(t)
	terms := f.doc("terms", "<p>t</p>")
	f.gate("signup", store.GateDocumentSpec{DocumentID: terms.ID, Required: true})
	p := f.check("signup", "u1").Pending[0]
	tx, err := f.st.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.WithoutCancel(f.ctx)) //nolint:errcheck
	if _, err := tx.Exec(f.ctx, `SELECT 1 FROM documents WHERE id = $1 FOR UPDATE`, terms.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan consent.Receipt, 1)
	go func() {
		rec, err := f.svc.Record(f.ctx, f.sc, consent.RecordInput{Customer: "u1", Gate: "signup", Language: "tr",
			Decisions: []consent.DecisionInput{{Document: "terms", VersionID: p.VersionID, SHA256: p.SHA256, Action: "accept"}}, IdempotencyKey: uuid.NewString()}, "api")
		if err != nil {
			t.Error(err)
		}
		done <- rec
	}()
	time.Sleep(400 * time.Millisecond)
	released := time.Now()
	if err := tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	rec := <-done
	if len(rec.Events) != 1 || rec.Events[0].RecordedAt.Before(released.Add(-50*time.Millisecond)) {
		t.Fatalf("recorded_at %v is before the lock was released at %v", rec.Events, released)
	}
}
