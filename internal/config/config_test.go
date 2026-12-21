package config

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

// The server needs a tombstone key of at least 32 characters, from the
// environment or a file; other commands load the configuration without it.
func TestTombstoneKey(t *testing.T) {
	baseEnv(t)
	c, err := Load()
	if err != nil {
		t.Fatalf("loading without a tombstone key must work for migrate and user: %v", err)
	}
	if err := c.CheckTombstoneKey(); err == nil || !strings.Contains(err.Error(), "OC_TOMBSTONE_KEY") {
		t.Fatalf("serve without a key: %v", err)
	}
	t.Setenv("OC_TOMBSTONE_KEY", strings.Repeat("k", MinTombstoneKeyLength-1))
	if c, _ = Load(); c.CheckTombstoneKey() == nil {
		t.Fatal("a short key must be refused")
	}
	// Plainly non-random keys are refused.
	for _, weak := range []string{strings.Repeat("ab", 20), "aaaaaaaaaabbbbbbbbbbccccccccccdddddddddd", strings.Repeat("0123456789abcdef", 4)} {
		t.Setenv("OC_TOMBSTONE_KEY", weak)
		if c, _ = Load(); c.CheckTombstoneKey() == nil {
			t.Errorf("weak key %q must be refused", weak)
		}
	}
	sum := sha256.Sum256([]byte("config-test-tombstone"))
	key := hex.EncodeToString(sum[:])
	f := filepath.Join(t.TempDir(), "tombstone")
	if err := os.WriteFile(f, []byte(key+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OC_TOMBSTONE_KEY", "")
	t.Setenv("OC_TOMBSTONE_KEY_FILE", f)
	if c, err = Load(); err != nil || c.TombstoneKey != key || c.CheckTombstoneKey() != nil {
		t.Fatalf("key from a file: %q %v", c.TombstoneKey, err)
	}
}

func TestPublicURL(t *testing.T) {
	baseEnv(t)
	c, err := Load()
	if err != nil || c.PublicURL != "" {
		t.Fatalf("optional public URL: %q %v", c.PublicURL, err)
	}
	t.Setenv("OC_PUBLIC_URL", "https://Consent.Example.com/")
	if c, err = Load(); err != nil || c.PublicURL != "https://consent.example.com" {
		t.Fatalf("normalized public URL: %q %v", c.PublicURL, err)
	}
	t.Setenv("OC_PUBLIC_URL", "https://consent.example.com/panel")
	if _, err = Load(); err == nil || !strings.Contains(err.Error(), "OC_PUBLIC_URL") {
		t.Fatalf("a path must be refused: %v", err)
	}
	t.Setenv("OC_PUBLIC_URL", "")
	t.Setenv("OC_OIDC_ISSUER", "https://id.example.com")
	t.Setenv("OC_OIDC_CLIENT_ID", "oc")
	if _, err = Load(); err == nil || !strings.Contains(err.Error(), "OC_PUBLIC_URL is required with OC_OIDC_ISSUER") {
		t.Fatalf("single sign-on without a public URL: %v", err)
	}
}

func TestPublicDocsURL(t *testing.T) {
	baseEnv(t)
	c, err := Load()
	if err != nil || c.PublicDocsURL != "" || c.DocsURL() != "" {
		t.Fatalf("optional docs URL: %q %v", c.PublicDocsURL, err)
	}
	t.Setenv("OC_PUBLIC_URL", "https://consent.example.com")
	if c, _ = Load(); c.DocsURL() != "https://consent.example.com" {
		t.Fatalf("docs base without OC_PUBLIC_DOCS_URL: %q", c.DocsURL())
	}
	for _, ok := range []string{"https://Legal.Example.com/", "https://legal.example.com:8443", "http://localhost:8080", "http://127.0.0.1"} {
		t.Setenv("OC_PUBLIC_DOCS_URL", ok)
		if c, err = Load(); err != nil || c.DocsURL() != strings.ToLower(strings.TrimRight(ok, "/")) {
			t.Fatalf("%s: %q %v", ok, c.DocsURL(), err)
		}
	}
	for _, bad := range []string{"http://legal.example.com", "legal.example.com", "https://legal.example.com/doc",
		"https://legal.example.com?x=1", "https://legal.example.com#x", "https://legal.example.com/#", "ftp://legal.example.com",
		"https://user@legal.example.com", "https://consent.example.com", "https://CONSENT.example.com:8443",
		"https://consent.example.com.", "https://legal.example.com..", "https://legal.example.com:443:1", "https://legal_example%2ecom"} {
		t.Setenv("OC_PUBLIC_DOCS_URL", bad)
		if _, err = Load(); err == nil || !strings.Contains(err.Error(), "OC_PUBLIC_DOCS_URL") {
			t.Fatalf("%s must be refused: %v", bad, err)
		}
	}
}

func TestRateLimits(t *testing.T) {
	baseEnv(t)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.RateKey != DefaultRateKey || c.RateIP != DefaultRateIP || DefaultRateKey.PerSec <= 0 || DefaultRateIP.Burst <= 0 {
		t.Fatalf("defaults: %+v %+v", c.RateKey, c.RateIP)
	}
	t.Setenv("OC_RATE_KEY_PER_SEC", "12.5")
	t.Setenv("OC_RATE_KEY_BURST", "30")
	t.Setenv("OC_RATE_IP_PER_SEC", "0")
	t.Setenv("OC_RATE_IP_BURST", " 0 ")
	if c, err = Load(); err != nil {
		t.Fatal(err)
	}
	if c.RateKey != (Rate{PerSec: 12.5, Burst: 30}) || c.RateIP != (Rate{}) {
		t.Fatalf("set: %+v %+v", c.RateKey, c.RateIP)
	}
	// From a file, like every other variable.
	f := filepath.Join(t.TempDir(), "burst")
	if err := os.WriteFile(f, []byte("7\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OC_RATE_IP_BURST_FILE", f)
	if c, err = Load(); err != nil || c.RateIP.Burst != 7 {
		t.Fatalf("file: %+v %v", c.RateIP, err)
	}
	t.Setenv("OC_RATE_IP_BURST_FILE", "")

	for name, bad := range map[string][]string{
		"OC_RATE_KEY_PER_SEC": {"-1", "fast", "NaN", "Inf", "1e400", "10/s"},
		"OC_RATE_IP_PER_SEC":  {"-0.5"},
		"OC_RATE_KEY_BURST":   {"-1", "1.5", "many", "1e3"},
		"OC_RATE_IP_BURST":    {"-2"},
	} {
		for _, v := range bad {
			t.Run(name+"="+v, func(t *testing.T) {
				t.Setenv(name, v)
				_, err := Load()
				if err == nil || !strings.Contains(err.Error(), name+": not a") {
					t.Fatalf("%v", err)
				}
			})
		}
	}
}
