package consent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/placeholder"
	"github.com/kodbrew/openconsentry/internal/store"
)

// MaxIdempotencyKey is the longest Idempotency-Key a render or record
// request accepts.
const MaxIdempotencyKey = 200

// RenderInput asks for a server render of a version with placeholders.
type RenderInput struct {
	// Values is a JSON object of the placeholder values.
	Values json.RawMessage `json:"values"`
	// Language picks the content, with the same fallback as document reads.
	Language string `json:"language"`
	// Version is a version number that has taken effect; 0 is the version in
	// effect now.
	Version int `json:"version"`
	// Customer, on the server route only, binds the render to a customer: a
	// decision with it must be theirs.
	Customer string `json:"customer"`
}

// RenderResult is a stored render. HTML is what the reader must be shown,
// byte for byte; RenderedSHA256 is the hex SHA-256 of its UTF-8 bytes.
type RenderResult struct {
	RenderID       uuid.UUID `json:"render_id"`
	HTML           string    `json:"html"`
	RenderedSHA256 string    `json:"rendered_sha256"`
	Document       string    `json:"document"`
	VersionID      uuid.UUID `json:"version_id"`
	Version        int       `json:"version"`
	Language       string    `json:"language"`
	ExpiresAt      time.Time `json:"expires_at"`
	// Replayed is true when an earlier request with the same
	// Idempotency-Key was answered again.
	Replayed bool `json:"-"`
}

// MaxLiveClientRenders is how many unused, unexpired renders a customer's
// client tokens may have made. Each holds a filled-in text of up to 4 MiB for
// a day. Renders a server key made for the customer do not count.
const MaxLiveClientRenders = 50

// MaxDailyClientRenders is how many renders a customer's client tokens may
// make in any 24 hours, used or not. Server-key renders are not capped.
const MaxDailyClientRenders = 200

// rateLimited is 429 rate_limited, with the seconds until freeAt in
// retry_after (the handler sends it as Retry-After).
func rateLimited(msg string, freeAt, now time.Time) error {
	secs := int(math.Ceil(freeAt.Sub(now).Seconds()))
	if secs < 1 {
		secs = 1
	}
	return apperr.New(http.StatusTooManyRequests, "rate_limited", "%s", msg).With("retry_after", secs)
}

func errValuesServerOnly(document string) error {
	return apperr.New(http.StatusForbidden, "values_server_only",
		"the values of %q come only from a render your server makes for the customer with a server key", document).
		With("document", document)
}

// Render fills a version's placeholders with the values, stores the result
// and returns it with its render_id. It is the only place where a text is
// filled in for a reader; recording a decision copies what is stored here.
//
// client is the client token's customer, or nil on the server route. A
// client token cannot render a document whose values come only from the
// server (403 values_server_only), and its render is always bound to its
// customer. idemKey is the request's Idempotency-Key, or "".
func (s *Service) Render(ctx context.Context, sc Scope, key string, in RenderInput, idemKey string, client *store.Customer) (RenderResult, error) {
	source := store.RenderSourceAPI
	createdBy := sc.APIKeyID
	if client != nil {
		source, createdBy = store.RenderSourceClient, sc.IssuingKeyID
		if in.Customer != "" {
			return RenderResult{}, apperr.Invalid("customer is the client token's own; leave it out")
		}
	}
	if !store.ValidKey(key) {
		return RenderResult{}, apperr.NotFound("document")
	}
	if in.Version < 0 {
		return RenderResult{}, apperr.Invalid("version must be a version number")
	}
	if in.Customer != "" {
		if err := store.ValidExternalID(in.Customer); err != nil {
			return RenderResult{}, err
		}
	}
	if len(idemKey) > MaxIdempotencyKey {
		return RenderResult{}, apperr.Invalid("Idempotency-Key is longer than %d characters", MaxIdempotencyKey)
	}
	var out RenderResult
	err := s.Store.Tx(ctx, func(tx pgx.Tx) error {
		var custID *uuid.UUID
		switch {
		case client != nil:
			// Row lock: a concurrent erasure, which deletes the customer's
			// renders, is ordered before or after this one.
			c, err := s.Store.LockCustomerByExternalID(ctx, tx, sc.Workspace.ID, sc.Mode, client.ExternalID)
			if err != nil || c.ID != client.ID || c.ErasedAt != nil {
				return apperr.Unauthorized("client token is invalid or expired")
			}
			custID = &c.ID
		case in.Customer != "":
			c, err := s.Store.EnsureCustomer(ctx, tx, sc.Workspace.ID, sc.Mode, in.Customer)
			if err != nil {
				return err
			}
			custID = &c.ID
		}
		var idem *store.RenderIdem
		if idemKey != "" {
			scope := "api"
			if client != nil {
				scope = "client:" + client.ID.String()
			}
			idem = &store.RenderIdem{Scope: scope, Key: idemKey, RequestHash: renderRequestHash(source, key, in)}
			if err := s.Store.LockRenderIdempotency(ctx, tx, sc.Workspace.ID, sc.Mode, idem); err != nil {
				return err
			}
			prev, ok, err := s.Store.RenderByIdempotency(ctx, tx, sc.Workspace.ID, sc.Mode, idem)
			if err != nil {
				return err
			}
			if ok {
				d, err := s.Store.DocumentByID(ctx, tx, sc.Workspace.ID, prev.DocumentID)
				if err != nil {
					return err
				}
				v, err := s.Store.VersionByID(ctx, tx, d.ID, prev.VersionID)
				if err != nil {
					return err
				}
				out = renderResult(prev, d, v)
				out.Replayed = true
				return nil
			}
		}
		d, err := s.Store.DocumentByKey(ctx, tx, sc.Workspace.ID, key)
		if err != nil {
			return err
		}
		if d.ArchivedAt != nil {
			return apperr.NotFound("document")
		}
		if client != nil && d.ValuesFromServerOnly {
			return errValuesServerOnly(d.Key)
		}
		vs, err := s.Store.EffectiveVersions(ctx, tx, d.ID, s.Store.Now())
		if err != nil {
			return err
		}
		if len(vs) == 0 {
			return apperr.NotFound("document")
		}
		v := vs[0]
		if in.Version != 0 {
			found := false
			for _, x := range vs {
				if x.Number == in.Version {
					v, found = x, true
				}
			}
			if !found {
				return apperr.NotFound("version")
			}
		}
		if v.Placeholders.Empty() {
			return apperr.New(http.StatusBadRequest, "placeholder_unknown",
				"version %d of %q has no placeholders: show its text as it is and record it with version_id and sha256", v.Number, d.Key).
				With("document", d.Key)
		}
		// A client token renders for its own customer, whose row is locked
		// above, so the count cannot race. A server key is trusted and
		// limited by its rate limit only: a capped server render would fail
		// a real checkout closed.
		if client != nil {
			n, err := s.Store.CountClientRenders(ctx, tx, *custID)
			if err != nil {
				return err
			}
			// Each use frees a slot under the first cap and leaves an
			// evidence row that is kept, so the second cap bounds how much
			// a client token can make the server store in a day.
			if n.Day >= MaxDailyClientRenders {
				return rateLimited("this customer's client tokens made too many renders in the last 24 hours", n.DayFreeAt, s.Store.Now())
			}
			if n.Live >= MaxLiveClientRenders {
				return rateLimited("this customer has too many unused renders; record a decision with one, or wait until they expire",
					n.LiveFreeAt, s.Store.Now())
			}
		}
		cs, err := s.Store.Contents(ctx, tx, v.ID)
		if err != nil {
			return err
		}
		c, ok := store.PickContent(cs, NormalizeLanguage(sc.Workspace, in.Language), sc.Workspace.DefaultLanguage)
		if !ok {
			return apperr.NotFound("document")
		}
		// The language of the content chosen, not the one asked for.
		res, err := placeholder.Render([]byte(c.BodyHTML), v.Placeholders, in.Values, c.Language)
		if err != nil {
			return err
		}
		var by *uuid.UUID
		if createdBy != uuid.Nil {
			by = &createdBy
		}
		rd, err := s.Store.CreateRender(ctx, tx, store.NewRender{
			WorkspaceID: sc.Workspace.ID, Mode: sc.Mode, DocumentID: d.ID, VersionID: v.ID, Language: c.Language,
			Values: res.Values, HTML: res.HTML, SHA256: res.SHA256, Source: source, CreatedByKey: by, CustomerID: custID, Idem: idem,
		})
		if err != nil {
			return err
		}
		if rd.HTML != string(res.HTML) || rd.SHA256 != res.SHA256 {
			return fmt.Errorf("consent: the stored render differs from the filled-in text")
		}
		out = renderResult(rd, d, v)
		return nil
	})
	return out, err
}

func renderResult(rd store.Render, d store.Document, v store.Version) RenderResult {
	return RenderResult{RenderID: rd.ID, HTML: rd.HTML, RenderedSHA256: rd.SHA256, Document: d.Key, VersionID: v.ID,
		Version: v.Number, Language: rd.Language, ExpiresAt: rd.ExpiresAt}
}

// renderRequestHash fingerprints a render request for its Idempotency-Key:
// the route, the document and the body, with the values compacted.
func renderRequestHash(source, key string, in RenderInput) []byte {
	vals := bytes.TrimSpace(in.Values)
	var buf bytes.Buffer
	if json.Compact(&buf, vals) == nil {
		vals = buf.Bytes()
	}
	b, _ := json.Marshal(struct {
		Source   string
		Document string
		Version  int
		Language string
		Customer string
		Values   string
	}{source, key, in.Version, in.Language, in.Customer, string(vals)})
	h := sha256.Sum256(b)
	return h[:]
}

// lockRenders row-locks the renders the decisions name, in id order, so
// concurrent requests naming the same renders cannot deadlock and only one
// of them can use a render. A render_id that is not a render of the
// scope's workspace and mode is left out of the map.
func (s *Service) lockRenders(ctx context.Context, tx pgx.Tx, sc Scope, decisions []DecisionInput) (map[string]*store.Render, error) {
	ids := map[string]uuid.UUID{}
	for _, d := range decisions {
		if d.RenderID == "" {
			continue
		}
		if id, err := uuid.Parse(d.RenderID); err == nil && strings.EqualFold(id.String(), d.RenderID) {
			ids[d.RenderID] = id
		}
	}
	keys := make([]string, 0, len(ids))
	for k := range ids {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, b int) bool {
		x, y := ids[keys[a]], ids[keys[b]]
		return bytes.Compare(x[:], y[:]) < 0
	})
	out := map[string]*store.Render{}
	for _, k := range keys {
		rd, err := s.Store.LockRender(ctx, tx, sc.Workspace.ID, sc.Mode, ids[k])
		if apperr.Is(err, "not_found") {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[k] = &rd
	}
	return out, nil
}

// bindRender checks that a decision may be recorded with the render it
// names (rd, nil when it was not found) and returns the version in effect
// with the content in the render's language, and the render to use. The
// text is never filled in again here: the evidence is the stored render.
func (s *Service) bindRender(ctx context.Context, q store.Q, doc store.Document, r resolvedDoc, d DecisionInput, rd *store.Render,
	cust store.Customer, at time.Time) (resolvedDoc, *store.RenderUse, error) {
	if r.version.Placeholders.Empty() {
		return r, nil, apperr.New(http.StatusBadRequest, "placeholder_unknown",
			"the version of %q in effect has no placeholders: record it with version_id and sha256, without render_id", doc.Key).
			With("document", doc.Key)
	}
	// Another workspace's or mode's render, or one of another document, is
	// not found, like one that does not exist.
	if rd == nil || rd.DocumentID != doc.ID {
		return r, nil, apperr.New(http.StatusNotFound, "render_not_found", "no such render of %q", doc.Key).With("document", doc.Key)
	}
	if rd.UsedBy != nil {
		return r, nil, apperr.Conflict("render_used", "this render of %q was used for another decision; render the text again", doc.Key).
			With("document", doc.Key)
	}
	// An expired render's text and values are cleared by the hourly job;
	// the database clock decides that, so it is also expired here.
	if !at.Before(rd.ExpiresAt) || rd.Values == nil {
		return r, nil, apperr.New(http.StatusGone, "render_expired", "this render of %q has expired; render the text again", doc.Key).
			With("document", doc.Key)
	}
	if rd.CustomerID != nil && *rd.CustomerID != cust.ID {
		return r, nil, apperr.Conflict("render_customer_mismatch", "this render of %q was made for another customer", doc.Key).
			With("document", doc.Key)
	}
	if doc.ValuesFromServerOnly && (rd.Source != store.RenderSourceAPI || rd.CustomerID == nil) {
		return r, nil, errValuesServerOnly(doc.Key)
	}
	mismatch := func(msg string) error {
		return apperr.Conflict("version_mismatch", msg, doc.Key).With("document", doc.Key).With("current_version_id", r.version.ID)
	}
	if rd.VersionID != r.version.ID {
		return r, nil, mismatch("this render of %q is of a version that is not in effect; render the text again")
	}
	if d.VersionID != uuid.Nil && d.VersionID != rd.VersionID {
		return r, nil, mismatch("version_id of %q is not the render's")
	}
	if d.SHA256 != "" && !strings.EqualFold(d.SHA256, rd.SHA256) {
		return r, nil, mismatch("sha256 of %q is not the render's rendered_sha256")
	}
	cs, err := s.Store.Contents(ctx, q, rd.VersionID)
	if err != nil {
		return r, nil, err
	}
	found := false
	for _, c := range cs {
		if c.Language == rd.Language {
			r.content, found = c, true
		}
	}
	if !found {
		return r, nil, fmt.Errorf("consent: render %s names a language its version does not have", rd.ID)
	}
	// The stored text must still be the one whose hash was returned.
	sum := sha256.Sum256([]byte(rd.HTML))
	if hex.EncodeToString(sum[:]) != rd.SHA256 {
		return r, nil, fmt.Errorf("consent: render %s does not match its hash", rd.ID)
	}
	vals, err := placeholder.CanonicalValues(rd.Values)
	if err != nil {
		return r, nil, fmt.Errorf("consent: render %s has values that are not a JSON object", rd.ID)
	}
	return r, &store.RenderUse{ID: rd.ID, SHA256: sum[:], Values: vals}, nil
}
