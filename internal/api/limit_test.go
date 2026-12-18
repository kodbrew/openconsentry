package api

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

func TestBuckets(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	b := newBuckets(2, 3, 2)
	b.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if ok, _ := b.take("k"); !ok {
			t.Fatalf("burst %d refused", i)
		}
	}
	ok, wait := b.take("k")
	if ok || wait <= 0 || wait > time.Second {
		t.Fatalf("over the burst: %v %v", ok, wait)
	}
	// Other keys have their own budget.
	if ok, _ := b.take("other"); !ok {
		t.Fatal("another key refused")
	}
	// Tokens come back at the rate: 2 a second.
	now = now.Add(time.Second)
	for i := 0; i < 2; i++ {
		if ok, _ := b.take("k"); !ok {
			t.Fatalf("refilled %d refused", i)
		}
	}
	if ok, _ := b.take("k"); ok {
		t.Fatal("more than the refill")
	}
	// At most max keys are kept; the least recently used goes first.
	b.take("third")
	if len(b.items) != 2 {
		t.Fatalf("%d keys kept", len(b.items))
	}
	if _, ok := b.items["other"]; ok {
		t.Fatal("the least recently used key was kept")
	}

	w := httptest.NewRecorder()
	err := limit(w, b, "k")
	if code(err) != "rate_limited" || w.Header().Get("Retry-After") != "1" {
		t.Fatalf("limit: %v %q", err, w.Header().Get("Retry-After"))
	}
}

func code(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	return ""
}
