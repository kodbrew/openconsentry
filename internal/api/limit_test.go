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
	err := limit(w, b, "k", "too many renders")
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

func TestRate(t *testing.T) {
	for _, c := range []struct {
		r  Rate
		on bool
	}{
		{Rate{PerSec: 200, Burst: 2000}, true},
		{Rate{PerSec: 0.5, Burst: 1}, true},
		{Rate{PerSec: 0, Burst: 2000}, false},
		{Rate{PerSec: 200, Burst: 0}, false},
		{Rate{}, false},
	} {
		if got := newLimit(c.r) != nil; got != c.on {
			t.Errorf("%+v: on %v", c.r, got)
		}
	}
	// No buckets: no limit.
	var b *buckets
	if ok, _ := b.take("k"); !ok {
		t.Fatal("nil buckets refused")
	}
	if err := limit(httptest.NewRecorder(), nil, "k", "x"); err != nil {
		t.Fatal(err)
	}
	// A very slow rate still gives a sane Retry-After.
	slow := newLimit(Rate{PerSec: 1e-300, Burst: 1})
	slow.take("k")
	w := httptest.NewRecorder()
	if err := limit(w, slow, "k", "x"); code(err) != "rate_limited" || w.Header().Get("Retry-After") != "86400" {
		t.Fatalf("slow: %v %q", err, w.Header().Get("Retry-After"))
	}
}

func TestAddrKey(t *testing.T) {
	if addrKey("203.0.113.5") != "ip:203.0.113.5" {
		t.Fatal(addrKey("203.0.113.5"))
	}
	// One IPv6 host's /64 is one budget.
	if a, b := addrKey("2001:db8:1:2::1"), addrKey("2001:db8:1:2:ffff::9"); a != b || a != "ip:2001:db8:1:2::/64" {
		t.Fatalf("%s %s", a, b)
	}
	if addrKey("2001:db8:1:2::1") == addrKey("2001:db8:1:3::1") {
		t.Fatal("different /64s share a budget")
	}
}
