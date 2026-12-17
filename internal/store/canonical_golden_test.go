package store

import (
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
