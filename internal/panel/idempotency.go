package panel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/obs"
	"github.com/kodbrew/openconsentry/internal/store"
)

// maxIdempotencyKey is the longest Idempotency-Key accepted.
const maxIdempotencyKey = 200

// idemAnswerWait is how long a request whose key another request just
// committed waits for that request's answer to be stored.
const idemAnswerWait = 2 * time.Second

// idemState is the Idempotency-Key of a create request.
type idemState struct {
	actor   uuid.UUID
	keyHash []byte
	reqHash []byte
	route   string
	claimed bool
}

// idemReplay ends the transaction of a request whose key another request
// already used; the wrapper answers from rec.
type idemReplay struct{ rec store.IdemRecord }

func (*idemReplay) Error() string { return "idempotent replay" }

// storedResponse is what mgmt_requests.response holds.
type storedResponse struct {
	// Body is the answer's bytes as a string, so a replay is byte for byte
	// the original (jsonb would reorder its keys).
	Body string `json:"body,omitempty"`
	// SecretRemoved marks a response whose secret was dropped before storing.
	SecretRemoved bool   `json:"secret_removed,omitempty"`
	ID            string `json:"id,omitempty"`
}

// idempotent makes a create route honour the Idempotency-Key header. The key
// is claimed as the first step of the route's own transaction (see claimIdem);
// the response is stored after commit. A request that fails is not stored:
// its transaction, claim included, is rolled back.
func (s *Server) idempotent(rt Route, h handler) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			return h(w, r)
		}
		if len(key) > maxIdempotencyKey {
			return apperr.Invalid("Idempotency-Key is longer than %d characters", maxIdempotencyKey)
		}
		var body []byte
		if r.Body != nil {
			b, err := io.ReadAll(r.Body) // already read whole and limited by the guard
			if err != nil {
				return err
			}
			body = b
			r.Body = io.NopCloser(bytes.NewReader(b))
		}
		kh := sha256.Sum256([]byte(key))
		rh := sha256.New()
		rh.Write([]byte(r.Method + " " + r.URL.Path + "\n"))
		rh.Write(body)
		st := &idemState{actor: actorKey(r), keyHash: kh[:], reqHash: rh.Sum(nil), route: rt.Pattern()}
		rec, ok, err := s.Store.IdemRecordFor(r.Context(), s.Store.Pool, st.actor, st.keyHash)
		if err != nil {
			return err
		}
		if ok {
			return s.replay(w, r, st, rec)
		}
		bw := &bufferedWriter{header: http.Header{}, status: http.StatusOK}
		err = h(bw, r.WithContext(context.WithValue(r.Context(), idemKey, st)))
		var rp *idemReplay
		if errors.As(err, &rp) {
			return s.replay(w, r, st, rp.rec)
		}
		if err != nil {
			for k, v := range bw.header { // Retry-After, for one
				w.Header()[k] = v
			}
			return err
		}
		if st.claimed && bw.status < 300 {
			sr := storedResponse{Body: bw.body.String()}
			if rt.Secret {
				sr = withoutSecret(bw.body.Bytes())
			}
			raw, err := json.Marshal(sr)
			if err == nil {
				err = s.Store.FinishIdemKey(context.WithoutCancel(r.Context()), s.Store.Pool, st.actor, st.keyHash, bw.status, raw)
			}
			if err != nil {
				// The change is committed; a retry with this key gets idempotency_result_unknown.
				s.Log.WarnContext(r.Context(), "storing an idempotent response failed", "event", "mgmt_request.store_failed", obs.Err(err))
			}
		}
		bw.flush(w)
		return nil
	}
}

// claimIdem claims the request's Idempotency-Key, if it has one, inside its
// transaction. A concurrent request with the same key waits here until the
// first one ends, then replays it.
func (s *Server) claimIdem(r *http.Request, tx pgx.Tx) error {
	st, ok := r.Context().Value(idemKey).(*idemState)
	if !ok || st.claimed {
		return nil
	}
	rec, claimed, err := s.Store.ClaimIdemKey(r.Context(), tx, st.actor, st.keyHash, st.route, st.reqHash)
	if err != nil {
		return err
	}
	if !claimed {
		return &idemReplay{rec: rec}
	}
	st.claimed = true
	return nil
}

func (s *Server) replay(w http.ResponseWriter, r *http.Request, st *idemState, rec store.IdemRecord) error {
	if rec.Route != st.route || !bytes.Equal(rec.RequestHash, st.reqHash) {
		return apperr.Conflict("idempotency_mismatch", "this Idempotency-Key was used with a different request")
	}
	// The other request may have committed a moment ago and be storing its
	// answer now; give it a little time.
	for deadline := time.Now().Add(idemAnswerWait); rec.Status == nil && time.Now().Before(deadline); {
		select {
		case <-r.Context().Done():
			return r.Context().Err()
		case <-time.After(50 * time.Millisecond):
		}
		cur, ok, err := s.Store.IdemRecordFor(r.Context(), s.Store.Pool, st.actor, st.keyHash)
		if err != nil {
			return err
		}
		if ok {
			rec = cur
		}
	}
	if rec.Status == nil {
		return apperr.Conflict("idempotency_result_unknown",
			"a request with this Idempotency-Key ran but its result was not stored; check the resource before retrying")
	}
	var sr storedResponse
	if err := json.Unmarshal(rec.Response, &sr); err != nil {
		return err
	}
	if sr.SecretRemoved {
		e := apperr.Conflict("secret_not_replayable",
			"the request with this Idempotency-Key created a secret, which is shown only once; revoke it and create a new one")
		if sr.ID != "" {
			e = e.With("id", sr.ID)
		}
		return e
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Idempotent-Replayed", "true")
	w.WriteHeader(*rec.Status)
	_, _ = io.WriteString(w, sr.Body)
	return nil
}

// withoutSecret drops the top-level "secret" of a create response and keeps
// the id of the created key or token.
func withoutSecret(body []byte) storedResponse {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return storedResponse{SecretRemoved: true}
	}
	delete(m, "secret")
	var id string
	for _, k := range []string{"key", "token"} {
		var obj struct {
			ID string `json:"id"`
		}
		if raw, ok := m[k]; ok && json.Unmarshal(raw, &obj) == nil && obj.ID != "" {
			id = obj.ID
		}
	}
	rest, _ := json.Marshal(m)
	return storedResponse{Body: string(rest), SecretRemoved: true, ID: id}
}

// bufferedWriter holds a response until the wrapper decides to send it.
type bufferedWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *bufferedWriter) Header() http.Header         { return b.header }
func (b *bufferedWriter) WriteHeader(code int)        { b.status = code }
func (b *bufferedWriter) Write(p []byte) (int, error) { return b.body.Write(p) }

func (b *bufferedWriter) flush(w http.ResponseWriter) {
	for k, v := range b.header {
		w.Header()[k] = v
	}
	w.WriteHeader(b.status)
	_, _ = w.Write(b.body.Bytes())
}
