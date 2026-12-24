// Package httpx contains small HTTP helpers shared by the API and the panel.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/obs"
)

// MaxBody is the default request body limit.
const MaxBody = 4 << 20

// JSON writes v with status.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// ErrorBody is the error response shape.
type ErrorBody struct {
	Error struct {
		Code    string         `json:"code"`
		Message string         `json:"message"`
		Details map[string]any `json:"details,omitempty"`
	} `json:"error"`
}

// Error writes err. Unknown errors become 500 and are logged.
func Error(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	var body ErrorBody
	if e, ok := apperr.As(err); ok {
		body.Error.Code, body.Error.Message, body.Error.Details = e.Code, e.Message, e.Details
		JSON(w, e.Status, body)
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	log.ErrorContext(r.Context(), "request failed", "event", "http.error", "http_method", r.Method,
		"http_route", r.Pattern, obs.Err(err))
	body.Error.Code, body.Error.Message = "internal", "internal error"
	JSON(w, http.StatusInternalServerError, body)
}

// Decode reads a JSON body into v, rejecting unknown fields.
func Decode(r *http.Request, v any) error {
	ct := r.Header.Get("Content-Type")
	if ct != "" && !strings.HasPrefix(ct, "application/json") {
		return apperr.New(http.StatusUnsupportedMediaType, "unsupported_media_type", "use application/json")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, MaxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return apperr.Invalid("invalid JSON body: %s", strings.TrimPrefix(err.Error(), "json: "))
	}
	return nil
}

// QueryInt parses an integer query parameter.
func QueryInt(r *http.Request, name string, def int) int {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

// ClientIPConfig says which proxies to trust and which header they set.
type ClientIPConfig struct {
	Trusted []netip.Prefix
	// Header is "x-forwarded-for" (right-most untrusted hop), or a single-value
	// header such as "cf-connecting-ip" or "x-real-ip".
	Header string
}

// ClientIP returns the client address. Proxy headers are honoured only when
// the direct peer is a trusted proxy; otherwise the socket peer is used.
func ClientIP(r *http.Request, cfg ClientIPConfig) string {
	trusted := cfg.Trusted
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	isTrusted := func(a netip.Addr) bool {
		for _, p := range trusted {
			if p.Contains(a.Unmap()) {
				return true
			}
		}
		return false
	}
	if !isTrusted(peer) {
		return peer.Unmap().String()
	}
	if h := strings.ToLower(cfg.Header); h != "" && h != "x-forwarded-for" {
		// A single-value header sent more than once is ambiguous: the proxy
		// may have appended its value to one the client sent.
		vs := r.Header.Values(h)
		if len(vs) != 1 {
			return peer.Unmap().String()
		}
		if a, err := netip.ParseAddr(strings.TrimSpace(vs[0])); err == nil {
			return a.Unmap().String()
		}
		return peer.Unmap().String()
	}
	// A proxy may append its hop as a separate header line instead of to the
	// existing one; all lines together form one list, the last line last.
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	client := peer
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break // a malformed hop: stop at the last address we could trust
		}
		client = a
		if !isTrusted(a) {
			break
		}
	}
	return client.Unmap().String()
}

// fromTrusted reports whether the request's peer is one of the trusted proxies.
func fromTrusted(r *http.Request, trusted []netip.Prefix) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	a = a.Unmap()
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// WarnUntrustedProxy logs one proxy.untrusted warning, on the first request with
// a forwarded client address, when no trusted proxy is configured: then every
// visitor behind the proxy counts as one client. It names no address.
func WarnUntrustedProxy(next http.Handler, trusted []netip.Prefix, log *slog.Logger) http.Handler {
	if len(trusted) > 0 {
		return next
	}
	var once sync.Once
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, h := range []string{"X-Forwarded-For", "CF-Connecting-IP", "X-Real-IP", "True-Client-IP"} {
			if r.Header.Get(h) != "" {
				once.Do(func() {
					log.WarnContext(r.Context(), "a request carries a forwarded client address, but OC_TRUSTED_PROXIES is not set: if the server is behind a proxy, all its visitors count as one client",
						"event", "proxy.untrusted", "header", strings.ToLower(h))
				})
				break
			}
		}
		next.ServeHTTP(w, r)
	})
}

func firstValue(h string) string {
	v, _, _ := strings.Cut(h, ",")
	return strings.TrimSpace(v)
}

// RequestOrigin is the origin the client used: the request's own scheme (TLS
// or not) and Host, or, from a trusted proxy, its X-Forwarded-Proto and
// X-Forwarded-Host. Forwarded headers from any other peer are ignored.
func RequestOrigin(r *http.Request, trusted []netip.Prefix) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if fromTrusted(r, trusted) {
		if p := strings.ToLower(firstValue(r.Header.Get("X-Forwarded-Proto"))); p == "http" || p == "https" {
			scheme = p
		}
	}
	return scheme + "://" + RequestHost(r, trusted)
}

// RequestHost is the host (with any port) the client used, lowercased: the
// request's Host, or a trusted proxy's X-Forwarded-Host.
func RequestHost(r *http.Request, trusted []netip.Prefix) string {
	host := r.Host
	if fromTrusted(r, trusted) {
		if h := firstValue(r.Header.Get("X-Forwarded-Host")); h != "" {
			host = h
		}
	}
	return strings.ToLower(host)
}

// PublicOrigin is the base of the links inside a public document page (other
// versions, languages, the printed address): publicURL (the documents' link
// base, OC_PUBLIC_DOCS_URL or else OC_PUBLIC_URL) when set, else the origin
// the visitor used to reach the page. It is never used for public_url in API
// or panel responses: those are handed to end users by someone else, so they
// come only from that configured base.
func PublicOrigin(publicURL string, r *http.Request, trusted []netip.Prefix) string {
	if publicURL != "" {
		return publicURL
	}
	return RequestOrigin(r, trusted)
}

// SecurityHeaders sets common response headers.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// NormalizeHost reduces a Host value (a name or IP, with an optional port) to
// the lowercase hostname without the port or one trailing dot, so a host is
// compared the same way in the configuration and in requests. ok is false for
// anything that is not a plain DNS name or IP literal with a numeric port:
// empty labels, percent signs, extra colons and the like.
func NormalizeHost(h string) (host string, ok bool) {
	name := strings.ToLower(h)
	if strings.Contains(name, ":") && !strings.HasSuffix(name, "]") {
		n, port, err := net.SplitHostPort(name)
		if err != nil || port == "" || len(port) > 5 || strings.Trim(port, "0123456789") != "" {
			return "", false
		}
		if p, _ := strconv.Atoi(port); p > 65535 {
			return "", false
		}
		if strings.Contains(n, ":") {
			name = "[" + n + "]" // SplitHostPort took the brackets off an IPv6 literal
		} else {
			name = n
		}
	}
	if strings.HasPrefix(name, "[") && strings.HasSuffix(name, "]") {
		a, err := netip.ParseAddr(name[1 : len(name)-1])
		if err != nil || !a.Is6() || a.Zone() != "" {
			return "", false
		}
		return a.String(), true
	}
	name = strings.TrimSuffix(name, ".")
	if name == "" {
		return "", false
	}
	for _, label := range strings.Split(name, ".") {
		if label == "" || len(label) > 63 {
			return "", false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return "", false
			}
		}
	}
	return name, true
}
