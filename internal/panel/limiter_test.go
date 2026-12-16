package panel

import (
	"fmt"
	"testing"
	"time"
)

func TestLimiterSameForKnownAndUnknown(t *testing.T) {
	l := newLimiter(10 * time.Minute)
	for _, real := range []bool{true, false} {
		n := 0
		for i := range 20 {
			if l.take(fmt.Sprintf("ip%d-%v", i, real), "acct", real) {
				n++
			}
		}
		if n != limitPerAccount {
			t.Fatalf("real=%v allowed %d, want %d", real, n, limitPerAccount)
		}
	}
}

func TestLimiterFloodCannotResetAccount(t *testing.T) {
	l := newLimiter(10 * time.Minute)
	for i := range limitPerAccount {
		if !l.take(fmt.Sprintf("a%d", i), "user:victim", true) {
			t.Fatal("early refusal")
		}
	}
	for i := range limiterMaxKeys + 50 {
		l.take(fmt.Sprintf("flood%d", i), fmt.Sprintf("email:x%d", i), false)
	}
	if len(l.ips.items) > limiterMaxKeys || len(l.unknown.items) > limiterMaxKeys {
		t.Fatalf("cap exceeded: %d %d", len(l.ips.items), len(l.unknown.items))
	}
	if l.take("fresh", "user:victim", true) {
		t.Fatal("victim counter was reset by the flood")
	}
}

func TestLimiterWindowExpires(t *testing.T) {
	l := newLimiter(time.Minute)
	now := time.Now()
	l.now = func() time.Time { return now }
	for range limitPerIP {
		l.take("ip", fmt.Sprint(now.UnixNano()), false)
		now = now.Add(time.Millisecond)
	}
	if l.take("ip", "other", false) {
		t.Fatal("ip limit not applied")
	}
	now = now.Add(2 * time.Minute)
	if !l.take("ip", "other", false) {
		t.Fatal("window did not expire")
	}
}

func TestBudget(t *testing.T) {
	now := time.Unix(1000, 0)
	b := newBudget(time.Minute, 2, 10)
	b.now = func() time.Time { return now }
	first, second, third := b.take("a"), b.take("a"), b.take("a")
	if !first || !second || third {
		t.Fatal("third event within the window must be refused")
	}
	if !b.take("b") {
		t.Fatal("keys have separate budgets")
	}
	now = now.Add(61 * time.Second)
	if !b.take("a") {
		t.Fatal("budget must refill after the window")
	}
}
