package config

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kodbrew/openconsentry/internal/netguard"
)

func baseEnv(t *testing.T) {
	t.Helper()
	t.Setenv("OC_DATABASE_URL", "postgres://x@db/x")
	old := netguard.Resolve
	netguard.Resolve = func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("offline") }
	t.Cleanup(func() { netguard.Resolve = old })
}

func TestTranslationDefaults(t *testing.T) {
	baseEnv(t)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.TranslationProviders()) != 0 {
		t.Fatal("translation must be off without keys")
	}
	dir := t.TempDir()
	f := filepath.Join(dir, "deepl")
	if err := os.WriteFile(f, []byte("abc:fx\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OC_TRANSLATE_DEEPL_KEY_FILE", f)
	t.Setenv("OC_TRANSLATE_OPENAI_KEY", "sk-test")
	if c, err = Load(); err != nil {
		t.Fatal(err)
	}
	if c.TranslateDeepLKey != "abc:fx" || c.TranslateDeepLURL != "https://api-free.deepl.com" {
		t.Fatalf("free key: %q %q", c.TranslateDeepLKey, c.TranslateDeepLURL)
	}
	if c.TranslateOpenAIURL != "https://api.openai.com/v1" || c.TranslateOpenAIModel != DefaultOpenAIModel {
		t.Fatalf("openai defaults: %q %q", c.TranslateOpenAIURL, c.TranslateOpenAIModel)
	}
	if got := strings.Join(c.TranslationProviders(), ","); got != "deepl,openai" {
		t.Fatal(got)
	}
	t.Setenv("OC_TRANSLATE_DEEPL_KEY_FILE", "")
	t.Setenv("OC_TRANSLATE_DEEPL_KEY", "pro-key")
	if c, _ = Load(); c.TranslateDeepLURL != "https://api.deepl.com" {
		t.Fatal(c.TranslateDeepLURL)
	}
}

func TestTranslationURLsMustBePublicHTTPS(t *testing.T) {
	baseEnv(t)
	t.Setenv("OC_TRANSLATE_DEEPL_KEY", "secret-deepl-key")
	for _, u := range []string{"http://api.deepl.com", "https://127.0.0.1", "https://10.0.0.5", "https://169.254.169.254", "https://localhost:8443"} {
		t.Setenv("OC_TRANSLATE_DEEPL_URL", u)
		_, err := Load()
		if err == nil || !strings.Contains(err.Error(), "OC_TRANSLATE_DEEPL_URL") {
			t.Errorf("%s: %v", u, err)
		}
		if err != nil && strings.Contains(err.Error(), "secret-deepl-key") {
			t.Errorf("the key leaked into the error: %v", err)
		}
	}
	// The development flag lifts the rule, for local fakes only.
	t.Setenv("OC_TRANSLATE_ALLOW_INSECURE_URL", "true")
	t.Setenv("OC_TRANSLATE_DEEPL_URL", "http://127.0.0.1:9999")
	if c, err := Load(); err != nil || c.TranslateDeepLURL != "http://127.0.0.1:9999" {
		t.Fatalf("insecure flag: %v", err)
	}
	t.Setenv("OC_TRANSLATE_DEEPL_URL", "ftp://example.com")
	if _, err := Load(); err == nil {
		t.Fatal("non-http URL accepted with the flag")
	}
}
