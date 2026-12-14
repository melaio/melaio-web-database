// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/auth"
	"github.com/melaio/melaio-web-db/internal/config"
	"github.com/melaio/melaio-web-db/internal/store"
	"github.com/melaio/melaio-web-db/internal/web"
)

func TestMain(m *testing.M) {
	auth.DefaultParams = auth.Params{Memory: 8 * 1024, Time: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	os.Exit(m.Run())
}

const goodPassword = "correct-horse-battery"

type env struct {
	t   *testing.T
	api *API
	srv *web.Server
	st  *store.Store
}

func newEnv(t *testing.T, cfg *config.Config) *env {
	t.Helper()
	return newEnvAt(t, cfg, t.TempDir())
}

// newEnvAt is newEnv on the data directory dataDir: a second one on the same
// directory is the server after a restart.
func newEnvAt(t *testing.T, cfg *config.Config, dataDir string) *env {
	t.Helper()
	if cfg == nil {
		cfg = &config.Config{}
	}
	st, err := store.Open(context.Background(), store.Options{DataDir: dataDir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := web.New(cfg, st, nil)
	return &env{t: t, api: New(cfg, st, srv), srv: srv, st: st}
}

type session struct {
	cookie *http.Cookie
	csrf   string
	user   map[string]any
}

func (e *env) request(method, path string, body any, s *session, mod func(*http.Request)) *httptest.ResponseRecorder {
	e.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	r := httptest.NewRequest(method, path, rdr)
	r.Header.Set("Content-Type", "application/json")
	if s != nil {
		if s.cookie != nil {
			r.AddCookie(s.cookie)
		}
		if s.csrf != "" {
			r.Header.Set(CSRFHeader, s.csrf)
		}
	}
	if mod != nil {
		mod(r)
	}
	w := httptest.NewRecorder()
	e.srv.ServeHTTP(w, r)
	return w
}

func decode(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("body %q: %v", w.Body.String(), err)
	}
	return m
}

func (e *env) login(email, password string) (*session, *httptest.ResponseRecorder) {
	e.t.Helper()
	w := e.request("POST", "/api/auth/login", map[string]string{"email": email, "password": password}, nil, nil)
	if w.Code != http.StatusOK {
		return nil, w
	}
	m := decode(e.t, w)
	s := &session{csrf: m["csrfToken"].(string), user: m["user"].(map[string]any)}
	for _, c := range w.Result().Cookies() {
		if c.Name == SessionCookie {
			s.cookie = c
		}
	}
	return s, w
}

func (e *env) loginOK(email, password string) *session {
	e.t.Helper()
	s, w := e.login(email, password)
	if s == nil {
		e.t.Fatalf("login %s: %d %s", email, w.Code, w.Body)
	}
	return s
}

func (e *env) seedAdmin() {
	e.t.Helper()
	created, err := e.api.SeedAdmin(context.Background(), "admin@example.com", goodPassword)
	if err != nil || !created {
		e.t.Fatalf("SeedAdmin: created=%v err=%v", created, err)
	}
}

func (e *env) inviteAndAccept(admin *session, email string) *session {
	e.t.Helper()
	w := e.request("POST", "/api/users/invite", map[string]string{"email": email}, admin, nil)
	if w.Code != http.StatusCreated {
		e.t.Fatalf("invite: %d %s", w.Code, w.Body)
	}
	link := decode(e.t, w)["link"].(string)
	i := strings.Index(link, "token=")
	if i < 0 {
		e.t.Fatalf("invite link %q has no token", link)
	}
	w = e.request("POST", "/api/auth/accept-invite", map[string]string{"token": link[i+len("token="):], "password": goodPassword}, nil, nil)
	if w.Code != http.StatusCreated {
		e.t.Fatalf("accept invite: %d %s", w.Code, w.Body)
	}
	return e.loginOK(email, goodPassword)
}

func TestSetupCreatesFirstAdmin(t *testing.T) {
	e := newEnv(t, nil)
	w := e.request("POST", "/api/setup", map[string]string{"email": "Admin@Example.com", "password": goodPassword}, nil, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	u := decode(t, w)["user"].(map[string]any)
	if u["email"] != "admin@example.com" || u["isAdmin"] != true {
		t.Fatalf("user: %v", u)
	}
	if strings.Contains(w.Body.String(), "password") {
		t.Fatalf("setup response leaks a password field: %s", w.Body)
	}
	if w := e.request("POST", "/api/setup", map[string]string{"email": "other@example.com", "password": goodPassword}, nil, nil); w.Code != http.StatusConflict {
		t.Fatalf("second setup: %d %s", w.Code, w.Body)
	}
	e.loginOK("admin@example.com", goodPassword)
}

func TestSetupStatus(t *testing.T) {
	e := newEnv(t, nil)
	w := e.request("GET", "/api/setup", nil, nil, nil)
	if w.Code != http.StatusOK || decode(t, w)["needed"] != true {
		t.Fatalf("empty store: %d %s", w.Code, w.Body)
	}
	e.seedAdmin()
	w = e.request("GET", "/api/setup", nil, nil, nil)
	if w.Code != http.StatusOK || decode(t, w)["needed"] != false {
		t.Fatalf("after seeding: %d %s", w.Code, w.Body)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content type %q", ct)
	}
}

func TestSeedAdmin(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	if created, err := e.api.SeedAdmin(context.Background(), "second@example.com", goodPassword); err != nil || created {
		t.Fatalf("second SeedAdmin: created=%v err=%v", created, err)
	}
	if w := e.request("POST", "/api/setup", map[string]string{"email": "x@example.com", "password": goodPassword}, nil, nil); w.Code != http.StatusConflict {
		t.Fatalf("setup after seeding: %d %s", w.Code, w.Body)
	}
	if s := e.loginOK("admin@example.com", goodPassword); s.user["isAdmin"] != true {
		t.Fatalf("seed admin isAdmin: %v", s.user)
	}
	var hash string
	if err := e.st.DB.QueryRow(`SELECT password_hash FROM "user"`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, goodPassword) {
		t.Fatalf("password_hash %q", hash)
	}
}

func TestLogin(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	unknown := e.request("POST", "/api/auth/login", map[string]string{"email": "nobody@example.com", "password": goodPassword}, nil, nil)
	wrong := e.request("POST", "/api/auth/login", map[string]string{"email": "admin@example.com", "password": "not-the-password"}, nil, nil)
	if unknown.Code != http.StatusUnauthorized || wrong.Code != http.StatusUnauthorized {
		t.Fatalf("codes %d %d", unknown.Code, wrong.Code)
	}
	if unknown.Body.String() != wrong.Body.String() || !strings.Contains(unknown.Body.String(), "invalid email or password") {
		t.Fatalf("different answers: %q vs %q", unknown.Body, wrong.Body)
	}

	s := e.loginOK("admin@example.com", goodPassword)
	if s.cookie == nil || !s.cookie.HttpOnly || s.cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie %+v", s.cookie)
	}
	if s.cookie.Secure {
		t.Fatal("without PUBLIC_URL over http the cookie must not be Secure")
	}
	if len(s.csrf) < 20 {
		t.Fatalf("csrf token %q", s.csrf)
	}

	httpsURL, _ := url.Parse("https://db.example.com")
	secureEnv := newEnv(t, &config.Config{PublicURL: httpsURL})
	secureEnv.seedAdmin()
	if s := secureEnv.loginOK("admin@example.com", goodPassword); !s.cookie.Secure {
		t.Fatalf("https PUBLIC_URL cookie: %+v", s.cookie)
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	fromIP := func(ip string) func(*http.Request) {
		return func(r *http.Request) { r.RemoteAddr = ip }
	}
	for i := 0; i < 10; i++ {
		w := e.request("POST", "/api/auth/login", map[string]string{"email": "admin@example.com", "password": "wrong-password"}, nil, fromIP("203.0.113.50:4444"))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("try %d: %d %s", i+1, w.Code, w.Body)
		}
	}
	w := e.request("POST", "/api/auth/login", map[string]string{"email": "admin@example.com", "password": "wrong-password"}, nil, fromIP("203.0.113.50:4444"))
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("11th try: %d %s", w.Code, w.Body)
	}
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("429 without Retry-After")
	}
	if w := e.request("POST", "/api/auth/login", map[string]string{"email": "admin@example.com", "password": goodPassword}, nil, fromIP("203.0.113.50:4444")); w.Code != http.StatusTooManyRequests {
		t.Fatalf("limited correct login: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/auth/login", map[string]string{"email": "other@example.com", "password": goodPassword}, nil, fromIP("203.0.113.50:4444")); w.Code == http.StatusTooManyRequests {
		t.Fatal("another email from the same IP must not be limited")
	}
	if w := e.request("POST", "/api/auth/login", map[string]string{"email": "admin@example.com", "password": goodPassword}, nil, fromIP("203.0.113.51:4444")); w.Code != http.StatusOK {
		t.Fatalf("another IP: %d %s", w.Code, w.Body)
	}
}

func TestChangePassword(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	first := e.loginOK("admin@example.com", goodPassword)
	second := e.loginOK("admin@example.com", goodPassword)
	newPassword := "a-new-long-password"
	if w := e.request("POST", "/api/auth/password", map[string]string{"currentPassword": goodPassword, "newPassword": newPassword}, first, nil); w.Code != http.StatusOK {
		t.Fatalf("change: %d %s", w.Code, w.Body)
	}
	if w := e.request("GET", "/api/auth/me", nil, first, nil); w.Code != http.StatusOK {
		t.Fatalf("current session: %d %s", w.Code, w.Body)
	}
	if w := e.request("GET", "/api/auth/me", nil, second, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("other session: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/auth/login", map[string]string{"email": "admin@example.com", "password": goodPassword}, nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("old password: %d %s", w.Code, w.Body)
	}
	e.loginOK("admin@example.com", newPassword)
	var hash string
	if err := e.st.DB.QueryRow(`SELECT password_hash FROM "user"`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, newPassword) {
		t.Fatalf("hash %q", hash)
	}
}

func TestMeAndLogout(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	member := e.inviteAndAccept(admin, "member@example.com")

	w := e.request("GET", "/api/auth/me", nil, member, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("me: %d %s", w.Code, w.Body)
	}
	m := decode(t, w)
	if m["isAdmin"] != false || m["user"].(map[string]any)["email"] != "member@example.com" || m["csrfToken"] != member.csrf {
		t.Fatalf("me: %v", m)
	}
	if w := e.request("POST", "/api/auth/logout", nil, member, nil); w.Code != http.StatusOK {
		t.Fatalf("logout: %d %s", w.Code, w.Body)
	}
	if w := e.request("GET", "/api/auth/me", nil, member, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("me after logout: %d %s", w.Code, w.Body)
	}
}

func TestInviteDisableAndWebSocket(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)

	w := e.request("POST", "/api/users/invite", map[string]string{"email": "Member@Example.com"}, admin, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("invite: %d %s", w.Code, w.Body)
	}
	inv := decode(t, w)
	link := inv["link"].(string)
	if !strings.Contains(link, "/join?token=") {
		t.Fatalf("link %q", link)
	}
	expires, err := time.Parse(time.RFC3339, inv["invite"].(map[string]any)["expiresAt"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Until(expires); d < 6*24*time.Hour || d > 8*24*time.Hour {
		t.Fatalf("expiresAt %v is not 7 days away", expires)
	}
	token := link[strings.Index(link, "token=")+len("token="):]
	if w := e.request("POST", "/api/auth/accept-invite", map[string]string{"token": token, "password": goodPassword}, nil, nil); w.Code != http.StatusCreated {
		t.Fatalf("accept: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/auth/accept-invite", map[string]string{"token": token, "password": goodPassword}, nil, nil); w.Code != http.StatusConflict {
		t.Fatalf("second use: %d %s", w.Code, w.Body)
	}

	member := e.loginOK("member@example.com", goodPassword)
	memberID := member.user["id"].(string)
	closed := false
	conn := e.api.TrackConn(memberID, func() error { closed = true; return nil })
	defer conn.Close()
	if w := e.request("POST", "/api/users/"+memberID+"/disable", nil, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("disable: %d %s", w.Code, w.Body)
	}
	if !closed {
		t.Fatal("the disabled user's WebSocket was not closed")
	}
	if w := e.request("GET", "/api/auth/me", nil, member, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("disabled user /me: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/users/"+memberID+"/disable", nil, member, nil); w.Code < http.StatusBadRequest {
		t.Fatalf("non-admin disable: %d %s", w.Code, w.Body)
	}
}

func TestExpiredInvite(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	w := e.request("POST", "/api/users/invite", map[string]string{"email": "late@example.com"}, admin, nil)
	link := decode(t, w)["link"].(string)
	token := link[strings.Index(link, "token=")+len("token="):]
	if _, err := e.st.DB.Exec(e.st.Rebind(`UPDATE invite SET expires_at = ?`), time.Now().Add(-time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	if w := e.request("POST", "/api/auth/accept-invite", map[string]string{"token": token, "password": goodPassword}, nil, nil); w.Code != http.StatusGone {
		t.Fatalf("expired invite: %d %s", w.Code, w.Body)
	}
}

func TestCSRF(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	withoutToken := *admin
	withoutToken.csrf = ""
	wrongToken := *admin
	wrongToken.csrf = "not-the-token"

	if w := e.request("POST", "/api/users/invite", map[string]string{"email": "csrf@example.com"}, &withoutToken, nil); w.Code != http.StatusForbidden {
		t.Fatalf("missing token: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/users/invite", map[string]string{"email": "csrf@example.com"}, &wrongToken, nil); w.Code != http.StatusForbidden {
		t.Fatalf("wrong token: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/auth/logout", nil, &withoutToken, nil); w.Code != http.StatusForbidden {
		t.Fatalf("logout without token: %d %s", w.Code, w.Body)
	}
	if w := e.request("GET", "/api/roles", nil, &withoutToken, nil); w.Code != http.StatusOK {
		t.Fatalf("read without token: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/users/invite", map[string]string{"email": "csrf@example.com"}, admin, nil); w.Code != http.StatusCreated {
		t.Fatalf("right token: %d %s", w.Code, w.Body)
	}
}
