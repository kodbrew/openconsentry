package api

import (
	"container/list"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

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

// take spends a token of key. When there is none it returns false and how
// long until there is.
func (b *buckets) take(key string) (bool, time.Duration) {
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
		return false, time.Duration((1 - k.tokens) / b.rate * float64(time.Second))
	}
	k.tokens--
	return true, 0
}

// limit answers 429 rate_limited with Retry-After when key has no budget left.
func limit(w http.ResponseWriter, b *buckets, key string) error {
	ok, wait := b.take(key)
	if ok {
		return nil
	}
	secs := int(wait/time.Second) + 1
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	return apperr.New(http.StatusTooManyRequests, "rate_limited", "too many renders; try again in %d s", secs).
		With("retry_after", secs)
}
