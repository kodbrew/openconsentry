// Package translate sends the title and HTML of a document to a machine
// translation provider (DeepL or an OpenAI-compatible API) and returns the
// translation. Nothing else is ever sent: no customer, consent or workspace
// data. Provider keys and response bodies never appear in errors.
package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/kodbrew/openconsentry/internal/config"
	"github.com/kodbrew/openconsentry/internal/netguard"
)

// Request is the text to translate. From and To are two-letter language codes.
type Request struct {
	From, To string
	Title    string // plain text
	HTML     string // sanitized document HTML
}

// Result is the translated text. HTML is not yet sanitized.
type Result struct {
	Title string
	HTML  string
}

// Provider translates documents.
type Provider interface {
	Name() string
	Translate(ctx context.Context, req Request) (Result, error)
}

// UnsupportedError means the provider cannot translate from or into a language.
// It is returned before any text is sent.
type UnsupportedError struct {
	Provider string
	Language string
}

func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("%s does not support the language %q", e.Provider, e.Language)
}

// Error reasons. They are safe to show and to log.
const (
	ReasonAuth        = "auth"         // the key was refused
	ReasonQuota       = "quota"        // the account's quota is used up
	ReasonRateLimited = "rate_limited" // the provider asked us to slow down
	ReasonTooLarge    = "too_large"    // the provider refused the size of the text
	ReasonTimeout     = "timeout"      // no answer in time
	ReasonUnavailable = "unavailable"  // network error or a 5xx answer
	ReasonBadResponse = "bad_response" // an answer we could not use
)

// ProviderError is a failed provider call. It carries the provider's HTTP
// status (0 when there was none) and a reason, never the response body.
type ProviderError struct {
	Provider string
	Status   int
	Reason   string
}

func (e *ProviderError) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("%s: %s (status %d)", e.Provider, e.Reason, e.Status)
	}
	return fmt.Sprintf("%s: %s", e.Provider, e.Reason)
}

// Service holds the configured providers.
type Service struct {
	providers map[string]Provider
	names     []string
}

// New builds the providers that have a key. It returns an empty service when
// none has one.
func New(cfg config.Config) *Service {
	s := &Service{providers: map[string]Provider{}, names: []string{}}
	var targets []string
	if cfg.TranslateDeepLKey != "" {
		targets = append(targets, netguard.HostPort(cfg.TranslateDeepLURL))
	}
	if cfg.TranslateOpenAIKey != "" {
		targets = append(targets, netguard.HostPort(cfg.TranslateOpenAIURL))
	}
	hc := newHTTPClient(targets, !cfg.TranslateAllowInsecureURL, http.ProxyFromEnvironment)
	if cfg.TranslateDeepLKey != "" {
		s.add(newDeepL(cfg.TranslateDeepLKey, cfg.TranslateDeepLURL, hc))
	}
	if cfg.TranslateOpenAIKey != "" {
		s.add(newOpenAI(cfg.TranslateOpenAIKey, cfg.TranslateOpenAIURL, cfg.TranslateOpenAIModel, hc))
	}
	return s
}

func (s *Service) add(p Provider) {
	s.providers[p.Name()] = p
	s.names = append(s.names, p.Name())
}

// Names lists the configured providers ("deepl", "openai").
func (s *Service) Names() []string {
	if s == nil {
		return []string{}
	}
	return append([]string{}, s.names...)
}

// Has reports whether a provider is configured.
func (s *Service) Has(name string) bool {
	if s == nil {
		return false
	}
	_, ok := s.providers[name]
	return ok
}

// Translate runs one translation with the named provider in a client span.
func (s *Service) Translate(ctx context.Context, provider string, req Request) (Result, error) {
	p, ok := s.providers[provider]
	if !ok {
		return Result{}, fmt.Errorf("translation provider %q is not configured", provider)
	}
	ctx, span := otel.Tracer("github.com/kodbrew/openconsentry/translate").Start(ctx, "translate "+provider,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("translate.provider", provider),
			attribute.String("translate.from", req.From), attribute.String("translate.to", req.To)))
	defer span.End()
	// Placeholders travel as opaque markers and are put back afterwards.
	var tokens []string
	req.HTML, tokens = protectPlaceholders(req.HTML)
	res, err := p.Translate(ctx, req)
	if err == nil {
		res.HTML = restorePlaceholders(res.HTML, tokens)
	}
	if err != nil {
		var pe *ProviderError
		if errors.As(err, &pe) {
			span.SetAttributes(attribute.String("translate.error_reason", pe.Reason))
			if pe.Status != 0 {
				span.SetAttributes(attribute.Int("http.response.status_code", pe.Status))
			}
		}
		span.SetStatus(codes.Error, "translation failed")
	}
	return res, err
}

// newHTTPClient returns the client for provider calls. It uses the standard
// proxy settings (HTTPS_PROXY, NO_PROXY), never follows redirects and, when
// guard is set, refuses direct connections from the provider hosts (targets)
// to internal addresses. The connection to a proxy is not checked: the proxy
// may sit on a private network and makes the onward connection itself.
func newHTTPClient(targets []string, guard bool, proxy func(*http.Request) (*url.URL, error)) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = proxy
	if guard {
		t.DialContext = netguard.Dialer(targets)
	}
	return &http.Client{
		Transport: t,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("redirects are not followed")
		},
	}
}

// maxResponse bounds how much of a provider answer is read.
const maxResponse = 8 << 20

// postJSON sends body as JSON and decodes a 2xx answer into out.
func postJSON(ctx context.Context, hc *http.Client, provider, endpoint string, header http.Header, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return &ProviderError{Provider: provider, Reason: ReasonUnavailable}
	}
	req.Header = header
	req.Header.Set("Content-Type", "application/json")
	if err := doJSON(hc, req, out); err != nil {
		var pe *ProviderError
		if errors.As(err, &pe) {
			pe.Provider = provider
		}
		return err
	}
	return nil
}

// doJSON runs req and decodes a 2xx answer into out. Errors carry the status
// and a reason only; the answer body is never returned or logged.
func doJSON(hc *http.Client, req *http.Request, out any) error {
	ctx := req.Context()
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return &ProviderError{Reason: ReasonTimeout}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &ProviderError{Reason: ReasonUnavailable}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponse))
		return &ProviderError{Status: resp.StatusCode, Reason: reasonFor(resp.StatusCode)}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponse)).Decode(out); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return &ProviderError{Reason: ReasonTimeout}
		}
		return &ProviderError{Status: resp.StatusCode, Reason: ReasonBadResponse}
	}
	return nil
}

func reasonFor(status int) string {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return ReasonAuth
	case status == 456 || status == http.StatusPaymentRequired: // DeepL: quota exceeded
		return ReasonQuota
	case status == http.StatusTooManyRequests:
		return ReasonRateLimited
	case status == http.StatusRequestEntityTooLarge:
		return ReasonTooLarge
	case status >= 500:
		return ReasonUnavailable
	default:
		return ReasonBadResponse
	}
}
