// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

type clientKey struct{}

// client is who sent the request, after X-Forwarded-* from trusted proxies.
type client struct {
	ip    netip.Addr
	https bool
	host  string
}

func (s *Server) withClient(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := s.client(r)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), clientKey{}, c)))
	})
}

// rawClient reads only the connection: no header is trusted.
func rawClient(r *http.Request) client {
	c := client{https: r.TLS != nil, host: r.Host}
	if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		c.ip = ap.Addr().Unmap()
	}
	return c
}

// client trusts X-Forwarded-* only when the peer matches TRUST_PROXY. The
// client IP is the rightmost X-Forwarded-For hop that is not a trusted proxy.
func (s *Server) client(r *http.Request) client {
	c := rawClient(r)
	if !c.ip.IsValid() || !s.cfg.IsTrustedProxy(c.ip) {
		return c
	}
	hops := splitHeader(r.Header.Values("X-Forwarded-For"))
	for i := len(hops) - 1; i >= 0; i-- {
		ip, err := netip.ParseAddr(hops[i])
		if err != nil {
			break
		}
		c.ip = ip.Unmap()
		if !s.cfg.IsTrustedProxy(c.ip) {
			break
		}
	}
	if p := splitHeader(r.Header.Values("X-Forwarded-Proto")); len(p) > 0 {
		switch strings.ToLower(p[0]) {
		case "https":
			c.https = true
		case "http":
			c.https = false
		}
	}
	if h := splitHeader(r.Header.Values("X-Forwarded-Host")); len(h) > 0 {
		c.host = h[0]
	}
	return c
}

func splitHeader(values []string) []string {
	var out []string
	for _, v := range values {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func clientOf(r *http.Request) client {
	if c, ok := r.Context().Value(clientKey{}).(client); ok {
		return c
	}
	return rawClient(r)
}

// ClientIP is the caller's IP (X-Forwarded-For only from TRUST_PROXY).
func ClientIP(r *http.Request) netip.Addr { return clientOf(r).ip }

// IsHTTPS reports whether the caller used https (X-Forwarded-Proto only from TRUST_PROXY).
func IsHTTPS(r *http.Request) bool { return clientOf(r).https }

// CheckOrigin accepts a WebSocket upgrade only from PUBLIC_URL's origin, or
// from the request's own host when PUBLIC_URL is unset.
func (s *Server) CheckOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	want := s.cfg.PublicOrigin()
	if want == "" {
		c := clientOf(r)
		scheme := "http"
		if c.https {
			scheme = "https"
		}
		want = scheme + "://" + c.host
	}
	return strings.EqualFold(origin, want)
}

// NewCookie builds an HttpOnly, SameSite=Lax cookie, Secure when PUBLIC_URL
// is https (or, without PUBLIC_URL, when the request came over https).
func (s *Server) NewCookie(r *http.Request, name, value string, maxAge time.Duration) *http.Cookie {
	secure := s.cfg.SecureCookies()
	if s.cfg.PublicURL == nil {
		secure = IsHTTPS(r)
	}
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   int(maxAge.Seconds()),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}
