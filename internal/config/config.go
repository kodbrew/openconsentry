// Package config reads configuration from the environment.
//
// Every variable X may instead be provided as a file path in X_FILE.
package config

import (
	"fmt"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/netguard"
	"math"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the server configuration.
type Config struct {
	DatabaseURL string
	ListenAddr  string
	// PublicURL is the panel's public origin, e.g. https://consent.example.com (OC_PUBLIC_URL). Optional: required
	// only with single sign-on (the exact redirect URI); when set, setup links and documents' public_url use it,
	// which keeps public links stable however the server is reached.
	PublicURL string
	// PublicDocsURL is a separate origin for the public document pages, e.g. https://legal.example.com
	// (OC_PUBLIC_DOCS_URL). Optional: when set, public document links use it and that host answers only /doc/
	// (and the health checks); the panel and the APIs stay on PublicURL.
	PublicDocsURL  string
	LogLevel       string
	TrustedProxies []netip.Prefix
	ClientIPHeader string
	SessionTTL     time.Duration

	LocalAuth bool

	OIDCIssuer       string
	OIDCClientID     string
	OIDCClientSecret string
	OIDCScopes       []string
	OIDCGroupsClaim  string
	OIDCAdminGroup   string
	OIDCAutoCreate   bool
	OIDCLinkExisting bool
	OIDCButtonLabel  string

	// Machine translation of documents. A provider is on when its key is set.
	TranslateDeepLKey    string
	TranslateDeepLURL    string // API base, e.g. https://api.deepl.com
	TranslateOpenAIKey   string
	TranslateOpenAIURL   string // API base including the version, e.g. https://api.openai.com/v1
	TranslateOpenAIModel string
	// Development only: allow http and internal provider addresses.
	TranslateAllowInsecureURL bool

	// TombstoneKey keys the fingerprints that erased customers' imported
	// source ids leave behind, so an import cannot bring them back. Required;
	// never stored in the database.
	TombstoneKey string

	ClientTokenTTL time.Duration
	ShutdownDelay  time.Duration // how long /readyz reports draining before the listener closes
	AutoMigrate    bool
	Version        string

	// RateKey limits /v1 requests per credential (a server key, or a client
	// token's customer) and RateIP per client address (OC_RATE_KEY_* and
	// OC_RATE_IP_*). A rate with either value 0 is off.
	RateKey, RateIP Rate
}

// Rate is a token bucket: PerSec requests a second on average, bursts of Burst.
type Rate struct {
	PerSec float64
	Burst  int
}

// Default /v1 limits. They are far above what a backend sends: a checkout or
// sign-in typically makes 2 to 4 calls (gate check, record, client token,
// status), so one server key at 200 a second sustains 50 or more checkouts a
// second, and a burst of 2,000 absorbs a spike of 500 at once. An address
// gets twice that, since one backend's egress address (or a NAT shared by
// many browsers) may carry several keys and customers. Exceeding them takes a
// loop or a flood.
var (
	DefaultRateKey = Rate{PerSec: 200, Burst: 2000}
	DefaultRateIP  = Rate{PerSec: 400, Burst: 4000}
)

// MinTombstoneKeyLength is the shortest accepted OC_TOMBSTONE_KEY.
const MinTombstoneKeyLength = 32

// DefaultOpenAIModel is the model used for translation when
// OC_TRANSLATE_OPENAI_MODEL is not set.
const DefaultOpenAIModel = "gpt-6.1-terra"

// TranslationProviders lists the configured machine translation providers.
func (c Config) TranslationProviders() []string {
	ps := []string{}
	if c.TranslateDeepLKey != "" {
		ps = append(ps, "deepl")
	}
	if c.TranslateOpenAIKey != "" {
		ps = append(ps, "openai")
	}
	return ps
}

// CheckTombstoneKey reports whether OC_TOMBSTONE_KEY is usable. The server
// needs it for erasure and import: without it an erased customer could be
// imported again, so `serve` refuses to start. Other commands (migrate, user,
// verify) do not need it.
func (c Config) CheckTombstoneKey() error {
	if len(c.TombstoneKey) < MinTombstoneKeyLength {
		return fmt.Errorf("configuration: OC_TOMBSTONE_KEY is missing or shorter than %d characters.\n"+
			"Generate one once, keep it outside the database and never change it:\n"+
			"  openssl rand -hex 32 > tombstone.key && chmod 600 tombstone.key\n"+
			"  export OC_TOMBSTONE_KEY_FILE=\"$PWD/tombstone.key\"\n"+
			"For a quick trial only: export OC_TOMBSTONE_KEY=\"$(openssl rand -hex 32)\"\n"+
			"See the configuration docs, section \"Erasure and import\"", MinTombstoneKeyLength)
	}
	if weakKey(c.TombstoneKey) {
		return fmt.Errorf("configuration: OC_TOMBSTONE_KEY looks weak (fewer than %d different characters, or a repeated pattern).\n"+
			"Use random data, e.g.:\n"+
			"  openssl rand -hex 32 > tombstone.key && chmod 600 tombstone.key\n"+
			"  export OC_TOMBSTONE_KEY_FILE=\"$PWD/tombstone.key\"", minKeyDistinct)
	}
	return nil
}

// minKeyDistinct is the fewest different characters a tombstone key may
// have. A hex key of 32 random bytes nearly always has all 16.
const minKeyDistinct = 10

// weakKey catches keys that are plainly not random: few different
// characters, or a shorter pattern repeated.
func weakKey(k string) bool {
	seen := map[rune]bool{}
	for _, r := range k {
		seen[r] = true
	}
	if len(seen) < minKeyDistinct {
		return true
	}
	for p := 1; p <= len(k)/2; p++ {
		repeated := true
		for i := p; i < len(k); i++ {
			if k[i] != k[i%p] {
				repeated = false
				break
			}
		}
		if repeated {
			return true
		}
	}
	return false
}

// DocsURL is the base of public document links: OC_PUBLIC_DOCS_URL when set, else OC_PUBLIC_URL ("" for none).
func (c Config) DocsURL() string {
	if c.PublicDocsURL != "" {
		return c.PublicDocsURL
	}
	return c.PublicURL
}

// OIDCEnabled reports whether OIDC login is configured.
func (c Config) OIDCEnabled() bool { return c.OIDCIssuer != "" }

// ClientIP returns the client address configuration.
func (c Config) ClientIP() httpx.ClientIPConfig {
	return httpx.ClientIPConfig{Trusted: c.TrustedProxies, Header: c.ClientIPHeader}
}

func get(name string) (string, error) {
	if f := os.Getenv(name + "_FILE"); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			return "", fmt.Errorf("%s_FILE: %w", name, err)
		}
		return strings.TrimSpace(string(b)), nil
	}
	return strings.TrimSpace(os.Getenv(name)), nil
}

// Load reads the configuration.
func Load() (Config, error) {
	var errs []string
	str := func(name, def string) string {
		v, err := get(name)
		if err != nil {
			errs = append(errs, err.Error())
		}
		if v == "" {
			return def
		}
		return v
	}
	boolean := func(name string, def bool) bool {
		v := str(name, "")
		if v == "" {
			return def
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: not a boolean", name))
		}
		return b
	}
	dur := func(name string, def time.Duration) time.Duration {
		v := str(name, "")
		if v == "" {
			return def
		}
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			errs = append(errs, fmt.Sprintf("%s: not a duration", name))
		}
		return d
	}
	// rate reads a non-negative number of requests a second.
	rate := func(name string, def float64) float64 {
		v := str(name, "")
		if v == "" {
			return def
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 || math.IsInf(f, 0) || math.IsNaN(f) {
			errs = append(errs, fmt.Sprintf("%s: not a number of requests a second, 0 or more", name))
		}
		return f
	}
	// burst reads a non-negative whole number of requests.
	burst := func(name string, def int) int {
		v := str(name, "")
		if v == "" {
			return def
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			errs = append(errs, fmt.Sprintf("%s: not a whole number of requests, 0 or more", name))
		}
		return n
	}
	c := Config{
		DatabaseURL:      str("OC_DATABASE_URL", ""),
		ListenAddr:       str("OC_LISTEN_ADDR", ":8080"),
		PublicURL:        strings.ToLower(strings.TrimRight(str("OC_PUBLIC_URL", ""), "/")),
		PublicDocsURL:    strings.ToLower(strings.TrimRight(str("OC_PUBLIC_DOCS_URL", ""), "/")),
		LogLevel:         strings.ToLower(str("OC_LOG_LEVEL", "info")),
		SessionTTL:       dur("OC_SESSION_TTL", 12*time.Hour),
		LocalAuth:        boolean("OC_AUTH_LOCAL", true),
		OIDCIssuer:       str("OC_OIDC_ISSUER", ""),
		OIDCClientID:     str("OC_OIDC_CLIENT_ID", ""),
		OIDCClientSecret: str("OC_OIDC_CLIENT_SECRET", ""),
		OIDCScopes:       strings.Fields(strings.ReplaceAll(str("OC_OIDC_SCOPES", "openid email profile"), ",", " ")),
		OIDCGroupsClaim:  str("OC_OIDC_GROUPS_CLAIM", "groups"),
		OIDCAdminGroup:   str("OC_OIDC_ADMIN_GROUP", ""),
		OIDCAutoCreate:   boolean("OC_OIDC_AUTO_CREATE", false),
		OIDCLinkExisting: boolean("OC_OIDC_LINK_EXISTING", false),
		OIDCButtonLabel:  str("OC_OIDC_BUTTON_LABEL", "Single sign-on"),
		ClientTokenTTL:   dur("OC_CLIENT_TOKEN_TTL", 15*time.Minute),
		ClientIPHeader:   strings.ToLower(str("OC_CLIENT_IP_HEADER", "x-forwarded-for")),
		AutoMigrate:      boolean("OC_AUTO_MIGRATE", false),
		TombstoneKey:     str("OC_TOMBSTONE_KEY", ""),

		TranslateDeepLKey:    str("OC_TRANSLATE_DEEPL_KEY", ""),
		TranslateOpenAIKey:   str("OC_TRANSLATE_OPENAI_KEY", ""),
		TranslateOpenAIURL:   strings.TrimRight(str("OC_TRANSLATE_OPENAI_URL", "https://api.openai.com/v1"), "/"),
		TranslateOpenAIModel: str("OC_TRANSLATE_OPENAI_MODEL", DefaultOpenAIModel),
	}
	c.RateKey = Rate{PerSec: rate("OC_RATE_KEY_PER_SEC", DefaultRateKey.PerSec), Burst: burst("OC_RATE_KEY_BURST", DefaultRateKey.Burst)}
	c.RateIP = Rate{PerSec: rate("OC_RATE_IP_PER_SEC", DefaultRateIP.PerSec), Burst: burst("OC_RATE_IP_BURST", DefaultRateIP.Burst)}
	// DeepL Free keys end in ":fx" and are served from a separate host.
	deeplURL := "https://api.deepl.com"
	if strings.HasSuffix(c.TranslateDeepLKey, ":fx") {
		deeplURL = "https://api-free.deepl.com"
	}
	c.TranslateDeepLURL = strings.TrimRight(str("OC_TRANSLATE_DEEPL_URL", deeplURL), "/")
	c.TranslateAllowInsecureURL = boolean("OC_TRANSLATE_ALLOW_INSECURE_URL", false)
	for _, e := range []struct{ name, url, key string }{
		{"OC_TRANSLATE_DEEPL_URL", c.TranslateDeepLURL, c.TranslateDeepLKey},
		{"OC_TRANSLATE_OPENAI_URL", c.TranslateOpenAIURL, c.TranslateOpenAIKey},
	} {
		if e.key == "" {
			continue // the provider is off; its URL is never used
		}
		if c.TranslateAllowInsecureURL {
			if u, err := url.Parse(e.url); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				errs = append(errs, e.name+" must be an http or https URL")
			}
			continue
		}
		if err := netguard.CheckURL(e.url); err != nil {
			errs = append(errs, fmt.Sprintf("%s %s (OC_TRANSLATE_ALLOW_INSECURE_URL=true lifts this for development only)", e.name, err))
		}
	}
	if v := str("OC_SHUTDOWN_DELAY", "5s"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			errs = append(errs, "OC_SHUTDOWN_DELAY: not a duration")
		}
		c.ShutdownDelay = d
	}
	if c.DatabaseURL == "" {
		errs = append(errs, "OC_DATABASE_URL is required")
	}
	if c.PublicURL != "" {
		u, err := url.Parse(c.PublicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" || u.RawQuery != "" {
			errs = append(errs, "OC_PUBLIC_URL must be an origin like https://consent.example.com")
		}
	}
	if c.PublicDocsURL != "" {
		if err := checkDocsURL(c.PublicDocsURL, c.PublicURL); err != "" {
			errs = append(errs, err)
		}
	}
	if c.OIDCIssuer != "" && c.PublicURL == "" {
		errs = append(errs, "OC_PUBLIC_URL is required with OC_OIDC_ISSUER: the identity provider needs the exact "+
			"redirect URI <OC_PUBLIC_URL>/auth/oidc/callback")
	}
	for _, p := range strings.FieldsFunc(str("OC_TRUSTED_PROXIES", ""), func(r rune) bool { return r == ',' || r == ' ' }) {
		pfx, err := netip.ParsePrefix(p)
		if err != nil {
			addr, err2 := netip.ParseAddr(p)
			if err2 != nil {
				errs = append(errs, fmt.Sprintf("OC_TRUSTED_PROXIES: %q is not an address or CIDR", p))
				continue
			}
			pfx = netip.PrefixFrom(addr, addr.BitLen())
		}
		c.TrustedProxies = append(c.TrustedProxies, pfx)
	}
	switch c.ClientIPHeader {
	case "x-forwarded-for", "cf-connecting-ip", "x-real-ip", "true-client-ip":
	default:
		errs = append(errs, "OC_CLIENT_IP_HEADER must be x-forwarded-for, cf-connecting-ip, x-real-ip or true-client-ip")
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, "OC_LOG_LEVEL must be debug, info, warn or error")
	}
	if c.OIDCEnabled() && (c.OIDCClientID == "" || c.OIDCClientSecret == "") {
		errs = append(errs, "OC_OIDC_CLIENT_ID and OC_OIDC_CLIENT_SECRET are required with OC_OIDC_ISSUER")
	}
	if !c.LocalAuth && !c.OIDCEnabled() {
		errs = append(errs, "enable OC_AUTH_LOCAL or configure OC_OIDC_ISSUER")
	}
	if len(errs) > 0 {
		return c, fmt.Errorf("configuration: %s", strings.Join(errs, "; "))
	}
	return c, nil
}

// checkDocsURL validates OC_PUBLIC_DOCS_URL: an https origin (http only for a
// loopback host) whose host differs from OC_PUBLIC_URL's, since that host
// answers nothing but the public document pages. It returns "" when valid.
func checkDocsURL(docs, public string) string {
	u, err := url.Parse(docs)
	var host string
	ok := err == nil && u.User == nil && u.Path == "" && u.RawPath == "" && u.RawQuery == "" && !u.ForceQuery &&
		u.Fragment == "" && !strings.Contains(docs, "#")
	if ok {
		host, ok = httpx.NormalizeHost(u.Host)
	}
	if !ok || (u.Scheme != "https" && (u.Scheme != "http" || !loopback(host))) {
		return "OC_PUBLIC_DOCS_URL must be an https origin like https://legal.example.com (http only for localhost)"
	}
	if p, err := url.Parse(public); err == nil && public != "" {
		if ph, _ := httpx.NormalizeHost(p.Host); ph == host {
			return "OC_PUBLIC_DOCS_URL must use a different host from OC_PUBLIC_URL: that host serves only public documents"
		}
	}
	return ""
}

func loopback(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	a, err := netip.ParseAddr(host)
	return err == nil && a.IsLoopback()
}
