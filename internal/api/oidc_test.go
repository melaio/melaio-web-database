// SPDX-License-Identifier: AGPL-3.0-only
// Integration tests for US-DBS1.2.2 against an in-process OpenID Connect issuer.

package api

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	authoidc "github.com/melaio/melaio-web-db/internal/auth/oidc"
	"github.com/melaio/melaio-web-db/internal/config"
)

const (
	testClientID = "melaio-web-db-test"
	testSecret   = "test-secret"
)

// fakeIssuer is an in-process OpenID Connect provider that signs id_tokens
// with a test RSA key (the story's required test).
type fakeIssuer struct {
	t   *testing.T
	srv *httptest.Server
	key *rsa.PrivateKey
	kid string
	seq atomic.Int64

	mu       sync.Mutex
	nonce    string
	codes    map[string]string // code -> code_challenge
	email    string
	verified bool
	groups   []string
	badNonce bool
	badAud   bool
	signKey  *rsa.PrivateKey
}

func newFakeIssuer(t *testing.T) *fakeIssuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIssuer{t: t, key: key, kid: "test-key", codes: map[string]string{}, email: "member@example.com", verified: true}
	f.srv = httptest.NewServer(f.handler())
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeIssuer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"issuer":                                f.srv.URL,
			"authorization_endpoint":                f.srv.URL + "/auth",
			"token_endpoint":                        f.srv.URL + "/token",
			"jwks_uri":                              f.srv.URL + "/keys",
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
			"code_challenge_methods_supported":      []string{"S256"},
			"scopes_supported":                      []string{"openid", "email", "profile"},
		})
	})
	mux.HandleFunc("/auth", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
			http.Error(w, "bad authorization request", http.StatusBadRequest)
			return
		}
		code := "code-" + strconv.FormatInt(f.seq.Add(1), 10)
		f.mu.Lock()
		f.nonce = q.Get("nonce")
		f.codes[code] = q.Get("code_challenge")
		f.mu.Unlock()
		u, err := url.Parse(q.Get("redirect_uri"))
		if err != nil {
			http.Error(w, "bad redirect_uri", http.StatusBadRequest)
			return
		}
		v := u.Query()
		v.Set("code", code)
		v.Set("state", q.Get("state"))
		u.RawQuery = v.Encode()
		http.Redirect(w, r, u.String(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		code := r.Form.Get("code")
		verifier := r.Form.Get("code_verifier")
		f.mu.Lock()
		challenge, ok := f.codes[code]
		delete(f.codes, code)
		nonce, email, verified := f.nonce, f.email, f.verified
		groups := append([]string(nil), f.groups...)
		badNonce, badAud, signKey := f.badNonce, f.badAud, f.signKey
		f.mu.Unlock()
		sum := sha256.Sum256([]byte(verifier))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		now := time.Now()
		tokenNonce := nonce
		if badNonce {
			tokenNonce = "wrong-nonce"
		}
		aud := testClientID
		if badAud {
			aud = "another-client"
		}
		claims := map[string]any{
			"iss": f.srv.URL, "aud": aud, "sub": "subject-1",
			"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
			"nonce": tokenNonce, "email": email, "email_verified": verified,
		}
		if groups != nil {
			claims["groups"] = groups
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"access_token": "access-token", "token_type": "Bearer", "expires_in": 300,
			"id_token": f.sign(claims, signKey),
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		pub := f.key.PublicKey
		writeJSON(w, http.StatusOK, map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": f.kid, "use": "sig", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
		}}})
	})
	return mux
}

func (f *fakeIssuer) sign(claims map[string]any, key *rsa.PrivateKey) string {
	f.t.Helper()
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": f.kid})
	body, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(body)
	digest := sha256.Sum256([]byte(input))
	if key == nil {
		key = f.key
	}
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		f.t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func (f *fakeIssuer) update(fn func(*fakeIssuer)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func newOIDCEnv(t *testing.T, f *fakeIssuer, mutate func(*config.Config)) *env {
	t.Helper()
	pub, err := url.Parse("http://db.example.com")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		PublicURL:          pub,
		OIDCIssuer:         f.srv.URL,
		OIDCClientID:       testClientID,
		OIDCClientSecret:   testSecret,
		OIDCAllowedDomains: []string{"example.com"},
	}
	if mutate != nil {
		mutate(cfg)
	}
	e := newEnv(t, cfg)
	p, err := authoidc.New(context.Background(), authoidc.Params{
		Issuer:         cfg.OIDCIssuer,
		ClientID:       cfg.OIDCClientID,
		ClientSecret:   cfg.OIDCClientSecret,
		RedirectURL:    cfg.OIDCRedirectURL(),
		AllowedDomains: cfg.OIDCAllowedDomains,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.api.SetOIDC(p)
	return e
}

type oidcRun struct {
	state    string
	callback string
}

// startOIDC walks the start endpoint and the fake provider's authorization
// endpoint, and returns what the browser would send back to the callback.
func (e *env) startOIDC(t *testing.T, f *fakeIssuer) oidcRun {
	t.Helper()
	w := e.request("GET", "/auth/oidc/start", nil, nil, nil)
	if w.Code != http.StatusFound {
		t.Fatalf("oidc start: %d %s", w.Code, w.Body)
	}
	loc, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatalf("start location %q: %v", w.Header().Get("Location"), err)
	}
	q := loc.Query()
	if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" ||
		q.Get("code_challenge") == "" || q.Get("state") == "" || q.Get("nonce") == "" {
		t.Fatalf("authorization URL misses code, PKCE, state or nonce: %s", loc)
	}
	if got := q.Get("redirect_uri"); got != "http://db.example.com/auth/oidc/callback" {
		t.Fatalf("redirect_uri = %q", got)
	}
	var stateCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == oidcStateCookie {
			stateCookie = c
		}
	}
	if stateCookie == nil {
		t.Fatal("oidc start did not set the state cookie")
	}

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(loc.String())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	cb, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatalf("callback location %q: %v", res.Header.Get("Location"), err)
	}
	if cb.Path != "/auth/oidc/callback" {
		t.Fatalf("callback path %q", cb.Path)
	}
	return oidcRun{state: stateCookie.Value, callback: cb.RequestURI()}
}

func (e *env) finishOIDC(t *testing.T, run oidcRun, state string) *httptest.ResponseRecorder {
	t.Helper()
	u, err := url.Parse(run.callback)
	if err != nil {
		t.Fatal(err)
	}
	if state != "" {
		q := u.Query()
		q.Set("state", state)
		u.RawQuery = q.Encode()
	}
	return e.request("GET", u.RequestURI(), nil, nil, func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: oidcStateCookie, Value: run.state})
	})
}

func callbackSession(w *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == SessionCookie && c.Value != "" {
			return c
		}
	}
	return nil
}

// AC1: the login page is told OIDC is on, and start carries PKCE, state and
// nonce.
func TestOIDCInfoAndStart(t *testing.T) {
	f := newFakeIssuer(t)
	e := newOIDCEnv(t, f, nil)
	if m := decode(t, e.request("GET", "/api/auth/oidc", nil, nil, nil)); m["enabled"] != true {
		t.Fatalf("oidc info: %v", m)
	}
	e.startOIDC(t, f)

	plain := newEnv(t, nil)
	if m := decode(t, plain.request("GET", "/api/auth/oidc", nil, nil, nil)); m["enabled"] != false {
		t.Fatalf("oidc info without oidc: %v", m)
	}
	if w := plain.request("GET", "/auth/oidc/start", nil, nil, nil); w.Code != http.StatusNotFound {
		t.Fatalf("start without oidc: %d %s", w.Code, w.Body)
	}
}

// AC3: a verified email links to the local user.
func TestOIDCLoginLinksLocalUser(t *testing.T) {
	f := newFakeIssuer(t)
	e := newOIDCEnv(t, f, nil)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	member := e.inviteAndAccept(admin, "member@example.com")

	run := e.startOIDC(t, f)
	w := e.finishOIDC(t, run, "")
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/" {
		t.Fatalf("callback: %d %s location=%q", w.Code, w.Body, w.Header().Get("Location"))
	}
	cookie := callbackSession(w)
	if cookie == nil {
		t.Fatal("callback did not set a session cookie")
	}
	me := decode(t, e.request("GET", "/api/auth/me", nil, &session{cookie: cookie}, nil))
	if me["user"].(map[string]any)["id"] != member.user["id"] {
		t.Fatalf("verified email did not link to the local user: %v", me)
	}
	var users int
	if err := e.st.DB.QueryRow(e.st.Rebind(`SELECT COUNT(*) FROM "user" WHERE email_lower = ?`), "member@example.com").Scan(&users); err != nil {
		t.Fatal(err)
	}
	if users != 1 {
		t.Fatalf("OIDC login created a duplicate account: %d", users)
	}
}

// AC3: an unknown email in an allowed domain creates a plain account.
func TestOIDCCreatesAllowedDomainAccount(t *testing.T) {
	f := newFakeIssuer(t)
	e := newOIDCEnv(t, f, nil)
	f.update(func(f *fakeIssuer) { f.email = "new@example.com" })
	run := e.startOIDC(t, f)
	w := e.finishOIDC(t, run, "")
	if w.Code != http.StatusFound {
		t.Fatalf("callback: %d %s", w.Code, w.Body)
	}
	cookie := callbackSession(w)
	if cookie == nil {
		t.Fatal("callback did not set a session cookie")
	}
	me := decode(t, e.request("GET", "/api/auth/me", nil, &session{cookie: cookie}, nil))
	u := me["user"].(map[string]any)
	if u["email"] != "new@example.com" || u["isAdmin"] != false {
		t.Fatalf("created user: %v", u)
	}
}

// AC2 + AC3: a bad state, nonce, signature or audience is 400 without a
// session; a disallowed domain is 403 without an account.
func TestOIDCRejectsBadCallback(t *testing.T) {
	f := newFakeIssuer(t)
	e := newOIDCEnv(t, f, nil)

	t.Run("wrong state", func(t *testing.T) {
		run := e.startOIDC(t, f)
		w := e.finishOIDC(t, run, "tampered-state")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("wrong state: %d %s", w.Code, w.Body)
		}
		if callbackSession(w) != nil {
			t.Fatal("wrong state created a session")
		}
	})

	t.Run("wrong nonce", func(t *testing.T) {
		f.update(func(f *fakeIssuer) { f.badNonce = true })
		defer f.update(func(f *fakeIssuer) { f.badNonce = false })
		run := e.startOIDC(t, f)
		w := e.finishOIDC(t, run, "")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("wrong nonce: %d %s", w.Code, w.Body)
		}
		if callbackSession(w) != nil {
			t.Fatal("wrong nonce created a session")
		}
	})

	t.Run("wrong signature", func(t *testing.T) {
		other, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		f.update(func(f *fakeIssuer) { f.signKey = other })
		defer f.update(func(f *fakeIssuer) { f.signKey = nil })
		run := e.startOIDC(t, f)
		w := e.finishOIDC(t, run, "")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("wrong signature: %d %s", w.Code, w.Body)
		}
		if callbackSession(w) != nil {
			t.Fatal("wrong signature created a session")
		}
	})

	t.Run("wrong audience", func(t *testing.T) {
		f.update(func(f *fakeIssuer) { f.badAud = true })
		defer f.update(func(f *fakeIssuer) { f.badAud = false })
		run := e.startOIDC(t, f)
		w := e.finishOIDC(t, run, "")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("wrong audience: %d %s", w.Code, w.Body)
		}
		if callbackSession(w) != nil {
			t.Fatal("wrong audience created a session")
		}
	})

	t.Run("disallowed domain", func(t *testing.T) {
		f.update(func(f *fakeIssuer) { f.email = "intruder@evil.test" })
		run := e.startOIDC(t, f)
		w := e.finishOIDC(t, run, "")
		if w.Code != http.StatusForbidden {
			t.Fatalf("disallowed domain: %d %s", w.Code, w.Body)
		}
		if callbackSession(w) != nil {
			t.Fatal("disallowed domain created a session")
		}
		var n int
		if err := e.st.DB.QueryRow(e.st.Rebind(`SELECT COUNT(*) FROM "user" WHERE email_lower = ?`), "intruder@evil.test").Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("disallowed domain created %d accounts", n)
		}
	})

	t.Run("unverified email", func(t *testing.T) {
		f.update(func(f *fakeIssuer) { f.email = "member@example.com"; f.verified = false })
		run := e.startOIDC(t, f)
		w := e.finishOIDC(t, run, "")
		if w.Code != http.StatusForbidden {
			t.Fatalf("unverified email: %d %s", w.Code, w.Body)
		}
		if callbackSession(w) != nil {
			t.Fatal("unverified email created a session")
		}
	})
}

// AC4: OIDC_ONLY rejects password login, but not for the first admin.
func TestOIDCOnlyKeepsFirstAdminPassword(t *testing.T) {
	f := newFakeIssuer(t)
	e := newOIDCEnv(t, f, func(c *config.Config) { c.OIDCOnly = true })
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)

	w := e.request("POST", "/api/users/invite", map[string]string{"email": "second@example.com"}, admin, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("invite: %d %s", w.Code, w.Body)
	}
	link := decode(t, w)["link"].(string)
	token := link[strings.Index(link, "token=")+len("token="):]
	if w := e.request("POST", "/api/auth/accept-invite", map[string]string{"token": token, "password": goodPassword}, nil, nil); w.Code != http.StatusCreated {
		t.Fatalf("accept invite: %d %s", w.Code, w.Body)
	}
	if _, err := e.st.DB.Exec(e.st.Rebind(`UPDATE "user" SET is_admin = 1 WHERE email_lower = ?`), "second@example.com"); err != nil {
		t.Fatal(err)
	}
	if w := e.request("POST", "/api/auth/login", map[string]string{"email": "second@example.com", "password": goodPassword}, nil, nil); w.Code != http.StatusForbidden {
		t.Fatalf("second admin password login: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/auth/login", map[string]string{"email": "nobody@example.com", "password": goodPassword}, nil, nil); w.Code != http.StatusForbidden {
		t.Fatalf("unknown email: %d %s", w.Code, w.Body)
	}
}
