package server_test

import (
	"context"
	"testing"

	"github.com/kodbrew/openconsentry/internal/store"
)

func docCategory(t *testing.T, s *shop, id string) (string, bool) {
	t.Helper()
	var d struct {
		Document store.Document `json:"document"`
	}
	s.admin.must("GET", "/api/v1/workspaces/shop/documents/"+id, nil, &d)
	return d.Document.Category, d.Document.CategoryConfirmedAt != nil
}

// A document is consent until someone says otherwise, and the banner
// condition (an active document with an unconfirmed category) follows it.
func TestCategoryDefaultAndConfirmation(t *testing.T) {
	s := newShop(t, nil)
	terms := s.doc("terms", "Kullanım Koşulları", "")
	if c, ok := docCategory(t, s, terms.ID.String()); c != "consent" || ok {
		t.Fatalf("new document without a category: %q confirmed=%v", c, ok)
	}
	unconfirmed := func() int {
		var list struct {
			Documents []store.DocumentSummary `json:"documents"`
		}
		s.admin.must("GET", "/api/v1/workspaces/shop/documents", nil, &list)
		n := 0
		for _, d := range list.Documents {
			if d.CategoryConfirmedAt == nil {
				n++
			}
		}
		return n
	}
	if n := unconfirmed(); n != 1 {
		t.Fatalf("banner condition with one unconfirmed document: %d", n)
	}

	// A category given on creation is confirmed at once.
	notice := s.doc("privacy", "Aydınlatma Metni", "notice")
	if c, ok := docCategory(t, s, notice.ID.String()); c != "notice" || !ok {
		t.Fatalf("created as notice: %q confirmed=%v", c, ok)
	}
	if st, g := s.admin.do("POST", "/api/v1/workspaces/shop/documents", map[string]any{"key": "x", "name": "X", "category": "other"}, nil); st != 400 {
		t.Fatalf("unknown category: %d %v", st, g)
	}

	// Saving the form without a category keeps it unconfirmed; saving one confirms it.
	path := "/api/v1/workspaces/shop/documents/" + terms.ID.String()
	s.admin.must("PATCH", path, map[string]any{"key": "terms", "name": "Kullanım Koşulları", "kind": "terms"}, nil)
	if c, ok := docCategory(t, s, terms.ID.String()); c != "consent" || ok {
		t.Fatalf("saved without a category: %q confirmed=%v", c, ok)
	}
	s.admin.must("PATCH", path, map[string]any{"key": "terms", "name": "Kullanım Koşulları", "category": "consent"}, nil)
	if c, ok := docCategory(t, s, terms.ID.String()); c != "consent" || !ok {
		t.Fatalf("consent confirmed: %q confirmed=%v", c, ok)
	}
	if n := unconfirmed(); n != 0 {
		t.Fatalf("banner condition once all are confirmed: %d", n)
	}

	// An archived document does not keep the banner up.
	old := s.doc("old", "Old", "")
	if n := unconfirmed(); n != 1 {
		t.Fatalf("new unconfirmed document: %d", n)
	}
	s.admin.must("POST", "/api/v1/workspaces/shop/documents/"+old.ID.String()+"/archive", nil, nil)
	if n := unconfirmed(); n != 0 {
		t.Fatalf("archived document still counted: %d", n)
	}

	// The category is on every document response.
	s.publish(terms, trTerms, nil)
	s.gate("signup", terms)
	if st, d := s.api("GET", "/v1/documents/terms", nil); st != 200 || d["category"] != "consent" {
		t.Fatalf("server API document: %d %v", st, d)
	}
	if st, res := s.api("POST", "/v1/gates/signup/check", map[string]any{"customer": "c1"}); st != 200 ||
		res["pending"].([]any)[0].(map[string]any)["category"] != "consent" {
		t.Fatalf("gate check: %d %v", st, res)
	}
}

// Category changes need the publisher role and are audited with both values.
func TestCategoryChangeIsAudited(t *testing.T) {
	s := newShop(t, nil)
	d := s.doc("terms", "Terms", "")
	path := "/api/v1/workspaces/shop/documents/" + d.ID.String()
	ed := s.member("ed@example.com", "editor")

	// An editor may edit the details, but not decide the category.
	ed.must("PATCH", path, map[string]any{"key": "terms", "name": "Terms of use"}, nil)
	if st, _ := ed.do("PATCH", path, map[string]any{"key": "terms", "name": "Terms of use", "category": "contract"}, nil); st != 403 {
		t.Fatalf("editor changed the category: %d", st)
	}
	if st, _ := ed.do("POST", "/api/v1/workspaces/shop/documents", map[string]any{"key": "x", "name": "X", "category": "contract"}, nil); st != 403 {
		t.Fatalf("editor created with a category: %d", st)
	}
	if n := auditCount(t, s.e, "document.category_changed"); n != 0 {
		t.Fatalf("audited without a change: %d", n)
	}

	s.admin.must("PATCH", path, map[string]any{"key": "terms", "name": "Terms of use", "category": "contract"}, nil)
	var from, to string
	var confirmed bool
	if err := s.e.st.Pool.QueryRow(context.Background(), `SELECT details->>'from', details->>'to', (details->>'was_confirmed')::bool
		FROM audit_log WHERE action = 'document.category_changed' AND target = 'terms'`).Scan(&from, &to, &confirmed); err != nil {
		t.Fatal(err)
	}
	if from != "consent" || to != "contract" || confirmed {
		t.Fatalf("audit: %s -> %s confirmed=%v", from, to, confirmed)
	}
	// Saving the same, confirmed category again changes nothing and is not
	// audited; an editor may do it, since the form always sends the category.
	ed.must("PATCH", path, map[string]any{"key": "terms", "name": "Terms", "category": "contract"}, nil)
	if n := auditCount(t, s.e, "document.category_changed"); n != 1 {
		t.Fatalf("unchanged category audited: %d", n)
	}
	s.admin.must("PATCH", path, map[string]any{"key": "terms", "name": "Terms", "category": "notice"}, nil)
	if n := auditCount(t, s.e, "document.category_changed"); n != 2 {
		t.Fatalf("second change: %d", n)
	}
}
