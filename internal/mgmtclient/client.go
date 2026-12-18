// Package mgmtclient is a small HTTP client for the management API under
// /api/v1, used by the openconsentry command line. It authenticates with a
// management token (Authorization: Bearer oc_mgmt_…) and never writes the
// token anywhere: not to logs, not to errors, not to output.
package mgmtclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Environment variables the client reads. The token is read from the
// environment only, never from a command-line flag: flags end up in shell
// history and in the process list.
const (
	EnvURL   = "OC_API_URL"
	EnvToken = "OC_MGMT_TOKEN"
)

// DefaultTimeout bounds one request, including reading the answer.
const DefaultTimeout = 60 * time.Second

// maxResponse limits how much of an answer is read.
const maxResponse = 32 << 20

// Options adjust a client.
type Options struct {
	// AllowHTTP accepts a plain http base URL whose host is not a loopback
	// address. Without it only https, or http to localhost, 127.0.0.1 or ::1,
	// is accepted, as in the SDKs.
	AllowHTTP bool
	// Timeout of one request; DefaultTimeout when zero.
	Timeout time.Duration
	// UserAgent is sent with every request when set.
	UserAgent string
	// Transport replaces the HTTP transport, for tests.
	Transport http.RoundTripper
}

// Client calls one OpenConsentry server with one management token.
type Client struct {
	base  *url.URL
	token string
	ua    string
	http  *http.Client
}

// FromEnv builds a client from OC_API_URL and OC_MGMT_TOKEN, read with getenv.
func FromEnv(getenv func(string) string, opts Options) (*Client, error) {
	base, token := strings.TrimSpace(getenv(EnvURL)), strings.TrimSpace(getenv(EnvToken))
	if base == "" {
		return nil, fmt.Errorf("%s is not set: set it to the server's address, for example https://consent.example.com", EnvURL)
	}
	if token == "" {
		return nil, fmt.Errorf("%s is not set: set it to a management token (oc_mgmt_…); create one in the panel or with `openconsentry token create` on the server", EnvToken)
	}
	return New(base, token, opts)
}

// New returns a client for the server at baseURL (for example
// https://consent.example.com). A trailing /api/v1 is accepted and dropped.
func New(baseURL, token string, opts Options) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("%s %q is not an absolute URL such as https://consent.example.com", EnvURL, baseURL)
	}
	if err := checkScheme(u, opts.AllowHTTP); err != nil {
		return nil, err
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("%s must be a plain address without credentials, query or fragment", EnvURL)
	}
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/api/v1")
	u.RawPath = ""
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("a management token is required")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	tr := opts.Transport
	if tr == nil {
		tr = http.DefaultTransport
	}
	return &Client{base: u, token: strings.TrimSpace(token), ua: opts.UserAgent, http: &http.Client{
		Timeout:   timeout,
		Transport: tr,
		// Redirects are not followed, as in the SDKs: a 3xx is an error.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// checkScheme accepts https, and http only for a loopback host or when
// allowHTTP is set.
func checkScheme(u *url.URL, allowHTTP bool) error {
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if allowHTTP || isLoopback(u.Hostname()) {
			return nil
		}
		return fmt.Errorf("%s uses plain http: the token would cross the network unencrypted. Use https; plain http is accepted only for localhost, 127.0.0.1 and ::1, or with --allow-http", EnvURL)
	}
	return fmt.Errorf("%s must start with https:// (got scheme %q)", EnvURL, u.Scheme)
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.Equal(net.IPv4(127, 0, 0, 1)) || ip.Equal(net.IPv6loopback))
}

// Request is one call. Path is the full path, for example
// /api/v1/workspaces/shop/documents, with path parameters already escaped.
type Request struct {
	Method string
	Path   string
	Query  url.Values
	// Body is sent as application/json when not nil.
	Body []byte
	// Create adds an Idempotency-Key header with a random UUID, so the
	// server runs the create once even if the request is sent twice.
	Create bool
}

// Response is a successful answer (2xx).
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// APIError is an answer outside 2xx. Code, Message and Details come from
// the standard error body {"error": {"code", "message", "details"}}.
type APIError struct {
	Status  int
	Code    string
	Message string
	Details map[string]any
}

func (e *APIError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d", e.Status)
	if t := http.StatusText(e.Status); t != "" {
		fmt.Fprintf(&b, " %s", t)
	}
	if e.Code != "" {
		fmt.Fprintf(&b, ": %s", e.Code)
	}
	if e.Message != "" {
		fmt.Fprintf(&b, ": %s", e.Message)
	}
	if len(e.Details) > 0 {
		keys := make([]string, 0, len(e.Details))
		for k := range e.Details {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			v, _ := json.Marshal(e.Details[k])
			parts = append(parts, k+"="+string(v))
		}
		fmt.Fprintf(&b, " (%s)", strings.Join(parts, ", "))
	}
	switch e.Code {
	case "insufficient_scope":
		b.WriteString("; the token lacks this scope: create a token with it")
	case "cookie_only":
		b.WriteString("; this operation is closed to management tokens: use the panel")
	case "token_invalid", "token_expired":
		b.WriteString("; check " + EnvToken)
	case "wrong_credential":
		b.WriteString("; " + EnvToken + " must be a management token (oc_mgmt_…)")
	}
	return b.String()
}

// Do sends the request. A non-2xx answer is returned as an *APIError.
func (c *Client) Do(ctx context.Context, r Request) (*Response, error) {
	target := c.base.Scheme + "://" + c.base.Host + c.base.EscapedPath() + r.Path
	if len(r.Query) > 0 {
		target += "?" + r.Query.Encode()
	}
	var body io.Reader
	if r.Body != nil {
		body = bytes.NewReader(r.Body)
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, target, body)
	if err != nil {
		return nil, c.scrub(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if r.Body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if r.Create {
		req.Header.Set("Idempotency-Key", uuid.NewString())
	}
	if c.ua != "" {
		req.Header.Set("User-Agent", c.ua)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, c.scrub(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return nil, c.scrub(fmt.Errorf("reading the answer: %w", err))
	}
	if resp.StatusCode/100 == 2 {
		return &Response{Status: resp.StatusCode, Header: resp.Header, Body: raw}, nil
	}
	return nil, c.apiError(resp, raw)
}

// apiError reads the standard error body; an answer without one (for
// example from a proxy) keeps its status and a short excerpt.
func (c *Client) apiError(resp *http.Response, raw []byte) error {
	e := &APIError{Status: resp.StatusCode}
	var env struct {
		Error *struct {
			Code    string         `json:"code"`
			Message string         `json:"message"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &env) == nil && env.Error != nil {
		e.Code, e.Message, e.Details = env.Error.Code, env.Error.Message, env.Error.Details
	} else {
		switch {
		case resp.StatusCode/100 == 3:
			e.Message = "the server answered with a redirect, which is not followed; check " + EnvURL
			if loc := resp.Header.Get("Location"); loc != "" {
				e.Message += " (Location: " + loc + ")"
			}
		default:
			msg := strings.TrimSpace(string(raw))
			if len(msg) > 200 {
				msg = msg[:200] + "…"
			}
			e.Message = "unexpected answer"
			if msg != "" {
				e.Message += ": " + msg
			}
		}
	}
	e.Message = c.redact(e.Message)
	for k, v := range e.Details {
		if s, ok := v.(string); ok {
			e.Details[k] = c.redact(s)
		}
	}
	return e
}

// redact removes the token from s, in case anything ever echoes it.
func (c *Client) redact(s string) string {
	if c.token == "" {
		return s
	}
	return strings.ReplaceAll(s, c.token, "[token]")
}

type scrubbed struct{ msg string }

func (e scrubbed) Error() string { return e.msg }

func (c *Client) scrub(err error) error {
	msg := err.Error()
	if strings.Contains(msg, c.token) {
		return scrubbed{c.redact(msg)}
	}
	return err
}
