package panel

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/kodbrew/openconsentry/internal/auth"
)

// The panel needs no configured origin: it serves whatever scheme and host the browser used (an IP address, or a
// domain behind a reverse proxy), checks Origin against that, and binds each session to it. OC_PUBLIC_URL is needed
// only for single sign-on, whose redirect URI must be exact.

// fromTrustedProxy reports whether the request's peer is one of OC_TRUSTED_PROXIES.
func (s *Server) fromTrustedProxy(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	a = a.Unmap()
	for _, p := range s.Cfg.TrustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func firstValue(h string) string {
	v, _, _ := strings.Cut(h, ",")
	return strings.TrimSpace(v)
}

// requestOrigin is the origin the browser used: the request's own scheme (TLS or not) and Host, or, from a trusted
// proxy, its X-Forwarded-Proto and X-Forwarded-Host. Forwarded headers from any other peer are ignored.
func (s *Server) requestOrigin(r *http.Request) string {
	scheme, host := "http", r.Host
	if r.TLS != nil {
		scheme = "https"
	}
	if s.fromTrustedProxy(r) {
		if p := strings.ToLower(firstValue(r.Header.Get("X-Forwarded-Proto"))); p == "http" || p == "https" {
			scheme = p
		}
		if h := firstValue(r.Header.Get("X-Forwarded-Host")); h != "" {
			host = h
		}
	}
	return scheme + "://" + strings.ToLower(host)
}

// secure reports whether the browser reached the panel over https, directly or through a trusted proxy.
func (s *Server) secure(r *http.Request) bool {
	return strings.HasPrefix(s.requestOrigin(r), "https://")
}

// sameOrigin rejects a request whose Origin header names another origin than the one it came to. A request without
// Origin passes; the CSRF token covers it.
func (s *Server) sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return o == "" || strings.EqualFold(o, s.requestOrigin(r))
}

// cookieName: on https the __Host- prefix (Secure, host-only, Path=/, enforced by the browser); on plain http a
// host-only cookie without the prefix. Never a Domain attribute.
func (s *Server) cookieName(r *http.Request) string {
	if s.secure(r) {
		return "__Host-oc_session"
	}
	return "oc_session"
}

// sessionHash is what the sessions table keeps for a session cookie: its hash bound to the origin it was issued for,
// so the same cookie presented at another origin (a DNS-rebinding page, say) finds no session.
func (s *Server) sessionHash(r *http.Request, token string) []byte {
	return auth.HashToken(s.requestOrigin(r) + "\n" + token)
}

// sessionCookie is the session cookie; an empty value with maxAge -1 clears it.
func (s *Server) sessionCookie(r *http.Request, value string, maxAge time.Duration) *http.Cookie {
	age := int(maxAge.Seconds())
	if maxAge < 0 {
		age = -1
	}
	return &http.Cookie{Name: s.cookieName(r), Value: value, Path: "/", HttpOnly: true, Secure: s.secure(r),
		SameSite: http.SameSiteLaxMode, MaxAge: age}
}

// panelOrigin is where links to the panel point: OC_PUBLIC_URL when set, else the origin of the request that asked.
//
// Building a link from the request's Host is safe only because every link made here goes back to the signed-in
// admin's own browser and is never sent anywhere else. A link that is emailed or shown to someone else (a
// self-service "forgot password" email, say) must use OC_PUBLIC_URL and refuse to work without it: otherwise a
// forged Host header would point the victim's link at the attacker.
func (s *Server) panelOrigin(r *http.Request) string {
	if s.Cfg.PublicURL != "" {
		return s.Cfg.PublicURL
	}
	return s.requestOrigin(r)
}
