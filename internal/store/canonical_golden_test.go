package store

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/google/uuid"
)

func goldenEvent() Event {
	return Event{
		ID: uuid.MustParse("01936b3c-0000-7000-8000-000000000001"), WorkspaceID: uuid.MustParse("11111111-1111-4111-8111-111111111111"),
		Mode: Live, Seq: 7, CustomerID: uuid.MustParse("22222222-2222-4222-8222-222222222222"),
		SubjectHash: "aa", DocumentKey: "terms", DocumentID: uuid.MustParse("33333333-3333-4333-8333-333333333333"),
		VersionID: uuid.MustParse("44444444-4444-4444-8444-444444444444"), VersionNumber: 2, Language: "tr", SHA256: "bb",
		Action: "accepted", GateKey: "signup", Source: "client", IPHash: "cc", UAHash: "dd", MetadataHash: "ee",
		OccurredAt: time.Date(2026, 12, 16, 10, 0, 0, 123456000, time.UTC), RecordedAt: time.Date(2026, 12, 16, 10, 0, 0, 123456000, time.UTC),
		PrevHash: "ff",
	}
}

// The canonical form of an event recorded before presentations existed, as
// that code wrote it. It must never change: stored hashes depend on it.
const goldenCanonical = `{"v":1,"id":"01936b3c-0000-7000-8000-000000000001","workspace":"11111111-1111-4111-8111-111111111111","mode":"live","seq":7,"customer_id":"22222222-2222-4222-8222-222222222222","subject_hash":"aa","document":"terms","document_id":"33333333-3333-4333-8333-333333333333","version_id":"44444444-4444-4444-8444-444444444444","version":2,"language":"tr","sha256":"bb","action":"accepted","gate":"signup","source":"client","ip_hash":"cc","ua_hash":"dd","metadata_hash":"ee","occurred_at":"2026-12-16T10:00:00.123456Z","recorded_at":"2026-12-16T10:00:00.123456Z","prev_hash":"ff"}`

func TestCanonicalOfOlderEventsIsUnchanged(t *testing.T) {
	got := string(Canonical(goldenEvent()))
	if got != goldenCanonical {
		t.Fatalf("canonical form changed:\n got %s\nwant %s", got, goldenCanonical)
	}
	sum := sha256.Sum256([]byte(got))
	if h := hex.EncodeToString(sum[:]); h != goldenHash {
		t.Fatalf("hash changed: %s", h)
	}
}

const goldenHash = "b8bf2f1a6cbcbc103728a8df12fcdfa07fa97e915c7a6c99195abf0f55f0bc54"

// An event recorded with a presentation carries its fields in the canonical
// form, document_opened even when false; the order of the older fields is kept.
func TestCanonicalWithPresentation(t *testing.T) {
	e := goldenEvent()
	f, tr := false, true
	e.PresentationMethod, e.ActionLabel, e.Surface, e.DocumentOpened = "clickwrap", "Satın al", "paywall", &f
	want := goldenCanonical[:len(goldenCanonical)-1] +
		`,"presentation_method":"clickwrap","action_label":"Satın al","surface":"paywall","document_opened":false}`
	if got := string(Canonical(e)); got != want {
		t.Fatalf("canonical with presentation:\n got %s\nwant %s", got, want)
	}
	// Presentation fields left over without a method are not part of it.
	e.PresentationMethod = ""
	if got := string(Canonical(e)); got != goldenCanonical {
		t.Fatalf("fields without a method leaked into the canonical form: %s", got)
	}
	e.PresentationMethod = "clickwrap"
	if got := DescribePresentation(Event{PresentationMethod: "clickwrap", ActionLabel: "Satın al", Surface: "paywall",
		DocumentOpened: &tr, DocumentName: "Terms of use"}); got != "Clickwrap: 'Satın al' on paywall. Terms of use opened." {
		t.Fatalf("description: %q", got)
	}
	if DescribePresentation(goldenEvent()) != "" {
		t.Fatal("an event without a presentation has no description")
	}
}

// The canonical form of a clickwrap event recorded before scrolling was
// reported, as that code wrote it, and its hash. It must never change.
const goldenClickwrapCanonical = `{"v":1,"id":"01936b3c-0000-7000-8000-000000000001","workspace":"11111111-1111-4111-8111-111111111111","mode":"live","seq":7,"customer_id":"22222222-2222-4222-8222-222222222222","subject_hash":"aa","document":"terms","document_id":"33333333-3333-4333-8333-333333333333","version_id":"44444444-4444-4444-8444-444444444444","version":2,"language":"tr","sha256":"bb","action":"accepted","gate":"signup","source":"client","ip_hash":"cc","ua_hash":"dd","metadata_hash":"ee","occurred_at":"2026-12-16T10:00:00.123456Z","recorded_at":"2026-12-16T10:00:00.123456Z","prev_hash":"ff","presentation_method":"clickwrap","action_label":"Satın al","surface":"paywall","document_opened":false}`

const goldenClickwrapHash = "d7230f0e795f1b40f219e56f49c650bccef5020b73c32788d05ba02a921c614f"

// Events recorded without the scroll fields, with or without a presentation,
// hash exactly as before; the scroll fields follow document_opened, each only
// when it was reported.
func TestCanonicalWithScroll(t *testing.T) {
	f, tr := false, true
	e := goldenEvent()
	e.PresentationMethod, e.ActionLabel, e.Surface, e.DocumentOpened = "clickwrap", "Satın al", "paywall", &f
	got := string(Canonical(e))
	if got != goldenClickwrapCanonical {
		t.Fatalf("clickwrap canonical changed:\n got %s\nwant %s", got, goldenClickwrapCanonical)
	}
	if sum := sha256.Sum256([]byte(got)); hex.EncodeToString(sum[:]) != goldenClickwrapHash {
		t.Fatalf("clickwrap hash changed: %s", hex.EncodeToString(sum[:]))
	}

	e = goldenEvent()
	e.PresentationMethod, e.DocumentOpened, e.DocumentScrolledToEnd, e.ScrollRequired = "explicit", &tr, &tr, &tr
	want := goldenCanonical[:len(goldenCanonical)-1] +
		`,"presentation_method":"explicit","document_opened":true,"document_scrolled_to_end":true,"scroll_required":true}`
	if got := string(Canonical(e)); got != want {
		t.Fatalf("canonical with scroll:\n got %s\nwant %s", got, want)
	}
	e.DocumentScrolledToEnd = nil
	e.ScrollRequired = &f
	want = goldenCanonical[:len(goldenCanonical)-1] +
		`,"presentation_method":"explicit","document_opened":true,"scroll_required":false}`
	if got := string(Canonical(e)); got != want {
		t.Fatalf("canonical with scroll_required only:\n got %s\nwant %s", got, want)
	}
	// Scroll fields without a method are not part of it.
	e.PresentationMethod, e.DocumentScrolledToEnd = "", &tr
	if got := string(Canonical(e)); got != goldenCanonical {
		t.Fatalf("scroll fields without a method leaked into the canonical form: %s", got)
	}

	for _, c := range []struct {
		scrolled, required *bool
		opened             bool
		want               string
	}{
		{&tr, &tr, true, "Explicit choice. Terms of use opened, read to the end (required)."},
		{&f, &tr, true, "Explicit choice. Terms of use opened, not read to the end (required)."},
		{&tr, &f, true, "Explicit choice. Terms of use opened, read to the end (not required)."},
		{&tr, nil, true, "Explicit choice. Terms of use opened, read to the end."},
		{nil, &tr, true, "Explicit choice. Terms of use opened (reading to the end required)."},
		{&f, &tr, false, "Explicit choice. Terms of use not opened (required)."},
		{nil, nil, true, "Explicit choice. Terms of use opened."},
	} {
		opened := c.opened
		got := DescribePresentation(Event{PresentationMethod: "explicit", DocumentOpened: &opened, DocumentName: "Terms of use",
			DocumentScrolledToEnd: c.scrolled, ScrollRequired: c.required})
		if got != c.want {
			t.Fatalf("description: %q, want %q", got, c.want)
		}
	}
}

// Canonical forms and hashes written by the code before renders existed
// (master at 8fc8e0a): a plain event, and one with every optional field
// (import, presentation, scrolling). The render fields must leave them byte
// for byte as they were.
const (
	masterPlainCanonical = goldenCanonical
	masterPlainHash      = goldenHash
	masterFullCanonical  = `{"v":1,"id":"01936b3c-0000-7000-8000-000000000001","workspace":"11111111-1111-4111-8111-111111111111","mode":"live","seq":7,"customer_id":"22222222-2222-4222-8222-222222222222","subject_hash":"aa","document":"terms","document_id":"33333333-3333-4333-8333-333333333333","version_id":"44444444-4444-4444-8444-444444444444","version":2,"language":"tr","sha256":"bb","action":"accepted","gate":"signup","source":"import","ip_hash":"cc","ua_hash":"dd","metadata_hash":"ee","occurred_at":"2026-12-16T10:00:00.123456Z","recorded_at":"2026-12-16T10:00:00.123456Z","prev_hash":"ff","import_system":"legacy","import_ref":"ab","presentation_method":"explicit","action_label":"Kabul <b>& \"x\"","surface":"checkout","document_opened":true,"document_scrolled_to_end":true,"scroll_required":false}`
	masterFullHash       = "7c863a6c9227be3a22e522b092175b68fdbe126bf13d8a3ed9019135707b61b9"
)

func fullEvent() Event {
	tr, f := true, false
	e := goldenEvent()
	e.Source, e.ImportSystem, e.ImportRef = "import", "legacy", "ab"
	e.PresentationMethod, e.ActionLabel, e.Surface, e.DocumentOpened = "explicit", "Kabul <b>& \"x\"", "checkout", &tr
	e.DocumentScrolledToEnd, e.ScrollRequired = &tr, &f
	return e
}

func TestCanonicalWithoutRenderMatchesMaster(t *testing.T) {
	for _, c := range []struct {
		e          Event
		canon, sum string
	}{{goldenEvent(), masterPlainCanonical, masterPlainHash}, {fullEvent(), masterFullCanonical, masterFullHash}} {
		got := Canonical(c.e)
		if string(got) != c.canon {
			t.Fatalf("canonical changed:\n got %s\nwant %s", got, c.canon)
		}
		if h := sha256.Sum256(got); hex.EncodeToString(h[:]) != c.sum {
			t.Fatalf("hash changed: %x", h)
		}
	}
}

// A decision recorded with a render carries rendered_hash and values_hash
// after every other field.
func TestCanonicalWithRender(t *testing.T) {
	e := fullEvent()
	e.RenderedHash, e.ValuesHash = "11", "22"
	want := masterFullCanonical[:len(masterFullCanonical)-1] + `,"rendered_hash":"11","values_hash":"22"}`
	if got := string(Canonical(e)); got != want {
		t.Fatalf("canonical with render:\n got %s\nwant %s", got, want)
	}
	e = goldenEvent()
	e.RenderedHash, e.ValuesHash = "11", "22"
	want = goldenCanonical[:len(goldenCanonical)-1] + `,"rendered_hash":"11","values_hash":"22"}`
	if got := string(Canonical(e)); got != want {
		t.Fatalf("canonical with render:\n got %s\nwant %s", got, want)
	}
}

// The render hashes are HMAC-SHA256 under the event's key of the raw text
// digest and of the canonical values.
func TestRenderHashes(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	sum := sha256.Sum256([]byte("<p>x</p>"))
	r, v := RenderHashes(key, sum[:], []byte(`{"a":1}`))
	m := hmac.New(sha256.New, key)
	m.Write(sum[:])
	if r != hex.EncodeToString(m.Sum(nil)) {
		t.Fatalf("rendered_hash %s", r)
	}
	m = hmac.New(sha256.New, key)
	m.Write([]byte(`{"a":1}`))
	if v != hex.EncodeToString(m.Sum(nil)) {
		t.Fatalf("values_hash %s", v)
	}
}
