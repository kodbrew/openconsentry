package api

import (
	"container/list"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/httpx"
)

// Rate is a token bucket: PerSec requests a second on average, bursts of
// Burst. A rate with either at 0 is off.
type Rate struct {
	PerSec float64
	Burst  int
}

func (r Rate) on() bool { return r.PerSec > 0 && r.Burst > 0 }

// General limits of /v1 (OC_RATE_KEY_* and OC_RATE_IP_*). Every request to
// /v1 first spends a token of its client address (an IPv6 address counts by
// its /64), before its credential is looked up, so floods and key guessing
// are throttled before any database work; requests that fail authentication
// count too. Once the credential is known the request spends a token of it:
// the server key, or the client token's customer. Renders then spend their
// own, tighter budget as well. /healthz, /readyz, the panel and its
// management API (/api/...) and the public document pages (/doc/...) are not
// covered.
//
// Like the other limits of the server, the buckets are kept in memory per
// instance: with N replicas a client whose requests are spread across them
// gets up to N times each configured limit. Exact limits across replicas
// would need a shared store (for example Redis) or limits at the edge proxy.

// Render limits. A render is a database write of up to 4 MiB, so it has its
// own budget. Like the other limits of the server they are kept in memory per
// instance: with N replicas the effective limit is N times these.
//
// A server key may render 50 texts a second on average with bursts of 500: a
// checkout that renders 4 documents per payment window stays unthrottled at
// about 12 windows a second sustained and 125 at once. A client token's
// customer may render 1 a second with bursts of 20, plenty for a person
// paging through a few documents.
const (
	renderKeyRate     = 50
	renderKeyBurst    = 500
	renderClientRate  = 1
	renderClientBurst = 20
	limiterMaxKeys    = 100000
)

// buckets is a token bucket per key. Keys live in a capped LRU, so memory
// stays bounded; an evicted key starts again with a full bucket.
type buckets struct {
	mu    sync.Mutex
	rate  float64 // tokens per second
	burst float64
	max   int
	ll    *list.List
	items map[string]*list.Element
	now   func() time.Time
}

type bucket struct {
	key    string
	tokens float64
	at     time.Time
}

func newBuckets(rate, burst float64, max int) *buckets {
	return &buckets{rate: rate, burst: burst, max: max, ll: list.New(), items: map[string]*list.Element{}, now: time.Now}
}

// newLimit returns the buckets of r, or nil (no limit) when r is off.
func newLimit(r Rate) *buckets {
	if !r.on() {
		return nil
	}
	return newBuckets(r.PerSec, float64(r.Burst), limiterMaxKeys)
}

// take spends a token of key. When there is none it returns false and how
// long until there is. Nil buckets never refuse.
func (b *buckets) take(key string) (bool, time.Duration) {
	if b == nil {
		return true, 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	el, ok := b.items[key]
	if !ok {
		if len(b.items) >= b.max {
			old := b.ll.Back()
			b.ll.Remove(old)
			delete(b.items, old.Value.(*bucket).key)
		}
		el = b.ll.PushFront(&bucket{key: key, tokens: b.burst, at: now})
		b.items[key] = el
	}
	b.ll.MoveToFront(el)
	k := el.Value.(*bucket)
	k.tokens = min(b.burst, k.tokens+now.Sub(k.at).Seconds()*b.rate)
	k.at = now
	if k.tokens < 1 {
		// At most a day, so a very slow configured rate cannot overflow.
		return false, time.Duration(min((1-k.tokens)/b.rate, 86400) * float64(time.Second))
	}
	k.tokens--
	return true, 0
}

// limit answers 429 rate_limited with Retry-After (whole seconds, at least
// 1) when key has no budget left. what names what there are too many of.
func limit(w http.ResponseWriter, b *buckets, key, what string) error {
	ok, wait := b.take(key)
	if ok {
		return nil
	}
	secs := max(1, int((wait+time.Second-1)/time.Second)) // rounded up
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	return apperr.New(http.StatusTooManyRequests, "rate_limited", "%s; try again in %d s", what, secs).
		With("retry_after", secs)
}

// routeGroup is "client" for the client token routes and "server" for the rest of /v1.
func routeGroup(r *http.Request) string {
	if strings.HasPrefix(r.URL.Path, "/v1/client/") {
		return "client"
	}
	return "server"
}

// addrKey is the bucket of a client address: an IPv4 address, or an IPv6
// address's /64, since one host usually has a whole /64.
func addrKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil || a.Is4() {
		return "ip:" + ip
	}
	p, _ := a.Prefix(64)
	return "ip:" + p.String()
}

// admitIP spends a token of the request's client address (OC_TRUSTED_PROXIES
// decides whether a forwarded header names it). Over the limit it answers
// 429 and returns false.
func (s *Server) admitIP(w http.ResponseWriter, r *http.Request) bool {
	if s.ips == nil {
		return true
	}
	err := limit(w, s.ips, addrKey(httpx.ClientIP(r, s.ClientIP)), "too many requests from this address")
	if err == nil {
		return true
	}
	s.rejected(r, "ip")
	httpx.Error(w, r, s.Log, err)
	return false
}

// admitCredential spends a token of an authenticated credential: "key:<id>"
// for a server key, "customer:<id>" for a client token's customer. Over the
// limit it answers 429 and returns false.
func (s *Server) admitCredential(w http.ResponseWriter, r *http.Request, key, what string) bool {
	err := limit(w, s.credentials, key, what)
	if err == nil {
		return true
	}
	s.rejected(r, "key")
	httpx.Error(w, r, s.Log, err)
	return false
}

// rejected records a refusal of the general limits: one api.rate_limited
// line naming the limit ("ip" or "key") and the route group, never the
// address or the credential. The server exports no metrics; count these
// lines instead.
func (s *Server) rejected(r *http.Request, which string) {
	s.Log.InfoContext(r.Context(), "rate limited", "event", "api.rate_limited", "limit", which, "route_group", routeGroup(r))
}

// perIP applies the address limit to a route that needs no credential.
func (s *Server) perIP(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.admitIP(w, r) {
			h.ServeHTTP(w, r)
		}
	})
}
