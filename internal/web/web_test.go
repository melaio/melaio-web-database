// SPDX-License-Identifier: Apache-2.0

package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/melaio/melaio-web-db/internal/config"
)

type fakeHealth struct{ err error }

func (f fakeHealth) Health(context.Context) error { return f.err }

var testFS = fstest.MapFS{
	"index.html":           {Data: []byte("<!doctype html><html><body>db-web</body></html>")},
	"favicon.ico":          {Data: []byte("ico")},
	"assets/app-1a2b3c.js": {Data: []byte("console.log(1)")},
}

func newServer(cfg *config.Config, h Health) *Server {
	if cfg == nil {
		cfg = &config.Config{}
	}
	return New(cfg, h, testFS)
}

func do(h http.Handler, method, target string, mod func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	if mod != nil {
		mod(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// US-P4.2.2: the share page (SCR-DBW-SHARE) as the server answers it.
func TestSharePage(t *testing.T) {
	s := newServer(nil, fakeHealth{})
	status := http.StatusOK
	s.SetShareCheck(func(_ *http.Request, token string) int {
		if token != "tok_-9" {
			return http.StatusNotFound
		}
		return status
	})
	// AC3: an open link gets the page and no Referer leaves it.
	w := do(s, "GET", "/share/tok_-9", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "db-web") {
		t.Fatalf("open link: %d %q", w.Code, w.Body)
	}
	if rp := w.Header().Get("Referrer-Policy"); rp != "no-referrer" {
		t.Fatalf("open link: Referrer-Policy %q", rp)
	}
	// AC4: a token that opens nothing is a 404 (the page itself, which says so).
	w = do(s, "GET", "/share/nope", nil)
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "db-web") || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("unknown token: %d %q %v", w.Code, w.Body, w.Header())
	}
	// AC1: a private link without a session goes to the login page, the token after #.
	status = http.StatusUnauthorized
	w = do(s, "GET", "/share/tok_-9", nil)
	loc := w.Header().Get("Location")
	if w.Code != http.StatusFound || loc != "/login.html#next=%2Fshare%2Ftok_-9" || strings.Contains(loc, "?") {
		t.Fatalf("private link signed out: %d Location %q", w.Code, loc)
	}
	if rp := w.Header().Get("Referrer-Policy"); rp != "no-referrer" {
		t.Fatalf("login redirect: Referrer-Policy %q", rp)
	}
	// No check installed: no share opens.
	if w := do(newServer(nil, fakeHealth{}), "GET", "/share/tok_-9", nil); w.Code != http.StatusNotFound {
		t.Fatalf("no share check: %d", w.Code)
	}
}

func TestHealthzOK(t *testing.T) {
	w := do(newServer(nil, fakeHealth{}), "GET", "/healthz", nil)
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"ok":true}` {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type %q", ct)
	}
}

func TestHealthzStoreDown(t *testing.T) {
	w := do(newServer(nil, fakeHealth{err: errors.New("down")}), "GET", "/healthz", nil)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), `"ok":false`) {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "down") {
		t.Fatal("healthz must not leak the store error")
	}
}

func TestSPAFallback(t *testing.T) {
	s := newServer(nil, fakeHealth{})
	for _, p := range []string{"/", "/connections/42/query", "/setup", "/setup-wizard", "/index.html"} {
		w := do(s, "GET", p, nil)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "db-web") {
			t.Errorf("%s: %d %q", p, w.Code, w.Body.String())
		}
		if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s: Cache-Control %q", p, cc)
		}
	}
	if w := do(s, "GET", "/favicon.ico", nil); w.Code != 200 || w.Body.String() != "ico" {
		t.Errorf("/favicon.ico: %d %q", w.Code, w.Body.String())
	}
}

func TestAssetsImmutable(t *testing.T) {
	s := newServer(nil, fakeHealth{})
	w := do(s, "GET", "/assets/app-1a2b3c.js", nil)
	if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset: %d Cache-Control %q", w.Code, w.Header().Get("Cache-Control"))
	}
	w = do(s, "GET", "/assets/missing.js", nil)
	if w.Code != 404 || strings.Contains(w.Body.String(), "db-web") {
		t.Fatalf("missing asset: %d %q", w.Code, w.Body.String())
	}
}

func TestGoRoutesNeverServeIndex(t *testing.T) {
	s := newServer(nil, fakeHealth{})
	for _, c := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/api/does-not-exist", http.StatusForbidden}, {"POST", "/api/does-not-exist", http.StatusForbidden},
		{"GET", "/api", http.StatusForbidden}, {"GET", "/api/a/b", http.StatusForbidden},
		{"GET", "/auth/nope", http.StatusNotFound}, {"GET", "/ws", http.StatusNotFound},
	} {
		w := do(s, c.method, c.path, nil)
		if w.Code != c.status {
			t.Errorf("%s %s: status %d, want %d", c.method, c.path, w.Code, c.status)
		}
		if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("%s %s: Content-Type %q", c.method, c.path, ct)
		}
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body["error"] == nil {
			t.Errorf("%s %s: body %q", c.method, c.path, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "db-web") {
			t.Errorf("%s %s: served index.html", c.method, c.path)
		}
	}
}

func TestAPIIDHeader(t *testing.T) {
	w := do(newServer(nil, fakeHealth{}), "GET", "/healthz", nil)
	got := w.Header().Get("X-Api-Id")
	want := ""
	if devBuild {
		want = "API-SYS-HEALTH"
	}
	if got != want {
		t.Fatalf("devBuild=%v: X-Api-Id %q, want %q", devBuild, got, want)
	}
}

func TestForwardedHeadersOnlyFromTrustedProxy(t *testing.T) {
	cfg := &config.Config{TrustProxy: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}
	s := newServer(cfg, fakeHealth{})
	s.Handle(Route{ID: "API-TEST-ECHO", Pattern: "/api/test/echo", Access: AccessPublic}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme := "http"
		if IsHTTPS(r) {
			scheme = "https"
		}
		w.Write([]byte(ClientIP(r).String() + " " + scheme))
	}))
	cases := []struct{ remote, xff, want string }{
		{"10.1.2.3:5555", "203.0.113.9, 10.0.0.7", "203.0.113.9 https"},
		{"10.1.2.3:5555", "1.1.1.1, 203.0.113.9", "203.0.113.9 https"},
		{"198.51.100.4:5555", "203.0.113.9", "198.51.100.4 http"},
	}
	for _, c := range cases {
		w := do(s, "GET", "/api/test/echo", func(r *http.Request) {
			r.RemoteAddr = c.remote
			r.Header.Set("X-Forwarded-For", c.xff)
			r.Header.Set("X-Forwarded-Proto", "https")
		})
		if got := w.Body.String(); got != c.want {
			t.Errorf("remote %s xff %q: got %q, want %q", c.remote, c.xff, got, c.want)
		}
	}
}

func TestCheckOrigin(t *testing.T) {
	u, _ := url.Parse("https://db.example.com")
	s := newServer(&config.Config{PublicURL: u}, fakeHealth{})
	for origin, want := range map[string]bool{
		"https://db.example.com": true,
		"http://db.example.com":  false,
		"https://evil.example":   false,
		"":                       false,
	} {
		r := httptest.NewRequest("GET", "/ws", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if got := s.CheckOrigin(r); got != want {
			t.Errorf("PUBLIC_URL set, Origin %q: %v, want %v", origin, got, want)
		}
	}

	noPublic := newServer(nil, fakeHealth{})
	r := httptest.NewRequest("GET", "/ws", nil) // Host example.com
	r.Header.Set("Origin", "http://example.com")
	if !noPublic.CheckOrigin(r) {
		t.Error("without PUBLIC_URL the request's own host must be accepted")
	}
	r.Header.Set("Origin", "http://evil.example")
	if noPublic.CheckOrigin(r) {
		t.Error("foreign origin accepted")
	}
}

func TestCookieSecureFollowsPublicURL(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	httpsURL, _ := url.Parse("https://db.example.com")
	httpURL, _ := url.Parse("http://db.example.com")
	if c := newServer(&config.Config{PublicURL: httpsURL}, nil).NewCookie(r, "s", "v", time.Hour); !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("https PUBLIC_URL cookie: %+v", c)
	}
	if c := newServer(&config.Config{PublicURL: httpURL}, nil).NewCookie(r, "s", "v", time.Hour); c.Secure {
		t.Errorf("http PUBLIC_URL cookie must not be Secure")
	}
}

func TestCloseRunsClosersInReverse(t *testing.T) {
	s := newServer(nil, fakeHealth{})
	var order []string
	s.OnShutdown("sessions", func(context.Context) error { order = append(order, "sessions"); return nil })
	s.OnShutdown("tunnels", func(context.Context) error { order = append(order, "tunnels"); return errors.New("boom") })
	err := s.Close(context.Background())
	if strings.Join(order, ",") != "tunnels,sessions" {
		t.Fatalf("order %v", order)
	}
	if err == nil || !strings.Contains(err.Error(), "tunnels: boom") {
		t.Fatalf("err %v", err)
	}
	if err := s.Close(context.Background()); err != nil || len(order) != 2 {
		t.Fatal("closers must run once")
	}
}
