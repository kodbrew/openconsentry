package store

import (
	"slices"

	"github.com/kodbrew/openconsentry/internal/apperr"
)

// Scopes of a limited API key (KeyScoped). Each opens the /v1 routes that
// internal/api registers with it, and nothing else; they are unrelated to
// the management token scopes.
const (
	KeyScopeDocumentsList   = "documents:list"
	KeyScopeDocumentsRender = "documents:render"
	KeyScopeConsentsWrite   = "consents:write"
	KeyScopeEvidenceRead    = "evidence:read"
	KeyScopeEvidenceExtend  = "evidence:extend"
	KeyScopeCustomersErase  = "customers:erase"
)

// AllKeyScopes lists every scope of a limited key in a stable order. The
// check on api_keys.scopes allows the same ones.
var AllKeyScopes = []string{KeyScopeDocumentsList, KeyScopeDocumentsRender, KeyScopeConsentsWrite,
	KeyScopeEvidenceRead, KeyScopeEvidenceExtend, KeyScopeCustomersErase}

// normalizeKeyScopes checks a limited key's scopes and returns them in the
// order of AllKeyScopes, without duplicates.
func normalizeKeyScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, apperr.Invalid("scopes must list at least one scope").With("field", "scopes")
	}
	for _, sc := range scopes {
		if !slices.Contains(AllKeyScopes, sc) {
			return nil, apperr.Invalid("unknown scope %q", sc).With("field", "scopes")
		}
	}
	var out []string
	for _, sc := range AllKeyScopes {
		if slices.Contains(scopes, sc) {
			out = append(out, sc)
		}
	}
	return out, nil
}
