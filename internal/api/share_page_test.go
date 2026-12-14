// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/melaio/melaio-web-db/internal/config"
	"github.com/melaio/melaio-web-db/internal/web"
)

// US-P4.2.2: a share link opens as a page of its own (SCR-DBW-SHARE,
// /share/<token>) with API-SHARE-OPEN behind it: a private link after sign-in,
// a public one without.

const sharePageHTML = "<!doctype html><title>db-web</title>"

var pageRows = [][]any{{1, "a@example.com", "free"}, {2, "b@example.com", "pro"}}

// pageServer is a second server on the fixture's store with a web build, so
// /share/<token> serves the page.
func (f *shareFixture) pageServer(t *testing.T) *env {
	t.Helper()
	cfg := &config.Config{}
	srv := web.New(cfg, f.e.st, fstest.MapFS{"index.html": {Data: []byte(sharePageHTML)}})
	e := &env{t: t, api: New(cfg, f.e.st, srv), srv: srv, st: f.e.st}
	t.Cleanup(func() { _ = srv.Close(context.Background()) })
	return e
}

// AC1: a private link opened signed out goes to the login page; after sign-in
// the page opens and shows the rows.
func TestSharePagePrivateNeedsLogin(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	token := f.snapshotToken(t, false, pageRows)
	pe := f.pageServer(t)

	w := pe.request("GET", "/share/"+token, nil, nil, nil)
	want := "/login.html#next=" + url.QueryEscape("/share/"+token)
	if loc := w.Header().Get("Location"); w.Code != http.StatusFound || loc != want {
		t.Fatalf("signed out: %d Location %q, want 302 %q", w.Code, loc, want)
	}
	if c := pe.request("GET", "/api/shares/"+token, nil, nil, nil).Code; c != http.StatusUnauthorized {
		t.Fatalf("API-SHARE-OPEN signed out: %d, want 401", c)
	}

	s := pe.loginOK("admin@example.com", goodPassword)
	w = pe.request("GET", "/share/"+token, nil, s, nil)
	if w.Code != http.StatusOK || w.Body.String() != sharePageHTML {
		t.Fatalf("signed in: %d %q", w.Code, w.Body)
	}
	w = pe.request("GET", "/api/shares/"+token, nil, s, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("API-SHARE-OPEN signed in: %d %s", w.Code, w.Body)
	}
	if g, want := asJSON(t, decode(t, w)["rows"]), asJSON(t, pageRows); g != want {
		t.Fatalf("rows %s, want %s", g, want)
	}
}

// AC2: a public link opened signed out shows the rows, no sign-in.
func TestSharePagePublicNoLogin(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	token := f.snapshotToken(t, true, pageRows)
	pe := f.pageServer(t)

	w := pe.request("GET", "/share/"+token, nil, nil, nil)
	if w.Code != http.StatusOK || w.Body.String() != sharePageHTML {
		t.Fatalf("page signed out: %d %q Location %q", w.Code, w.Body, w.Header().Get("Location"))
	}
	w = pe.request("GET", "/api/shares/"+token, nil, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("API-SHARE-OPEN signed out: %d %s", w.Code, w.Body)
	}
	if g, want := asJSON(t, decode(t, w)["rows"]), asJSON(t, pageRows); g != want {
		t.Fatalf("rows %s, want %s", g, want)
	}
}

// AC3: every answer of the share page carries Referrer-Policy: no-referrer, and
// the token is in the path, never in a query string.
func TestSharePageNoReferrer(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	pe := f.pageServer(t)
	w := f.snapshot(true, pageRows)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	created := decode(t, w)
	token, _ := created["token"].(string)
	path, _ := created["path"].(string)
	if token == "" || path != "/share/"+token || strings.Contains(path, "?") {
		t.Fatalf("link path %q for token %q", path, token)
	}
	private := f.snapshotToken(t, false, pageRows)
	for name, target := range map[string]string{
		"public":             path,
		"private signed out": "/share/" + private,
		"unknown":            "/share/" + strings.Repeat("A", len(token)),
	} {
		w := pe.request("GET", target, nil, nil, nil)
		if rp := w.Header().Get("Referrer-Policy"); rp != "no-referrer" {
			t.Errorf("%s (%d): Referrer-Policy %q", name, w.Code, rp)
		}
		if loc := w.Header().Get("Location"); strings.Contains(loc, "?") {
			t.Errorf("%s: the token went into a query string: %q", name, loc)
		}
	}
}

// AC4: an unknown token, a stopped link and a removed one all answer the same
// 404 (page and API-SHARE-OPEN), so nothing tells a token ever existed.
func TestSharePageUnknownOrDeleted(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	pe := f.pageServer(t)
	pub := f.snapshotToken(t, true, pageRows)
	priv := f.snapshotToken(t, false, pageRows)
	page := func(tok string) *httptest.ResponseRecorder { return pe.request("GET", "/share/"+tok, nil, nil, nil) }
	open := func(tok string) *httptest.ResponseRecorder { return pe.request("GET", "/api/shares/"+tok, nil, nil, nil) }
	if c := page(pub).Code; c != http.StatusOK {
		t.Fatalf("live public link: %d", c)
	}

	unknown := strings.Repeat("A", len(pub))
	wantPage, wantAPI := page(unknown), open(unknown)
	if wantPage.Code != http.StatusNotFound || wantAPI.Code != http.StatusNotFound {
		t.Fatalf("unknown token: page %d, API %d, want 404", wantPage.Code, wantAPI.Code)
	}
	same := func(what string, got, want *httptest.ResponseRecorder) {
		t.Helper()
		if got.Code != want.Code || got.Body.String() != want.Body.String() {
			t.Errorf("%s: %d %q, want %d %q as for an unknown token", what, got.Code, got.Body, want.Code, want.Body)
		}
	}

	f.setSwitch(t, false)
	for _, tok := range []string{pub, priv} {
		same("stopped link page", page(tok), wantPage)
		same("stopped link API", open(tok), wantAPI)
	}
	f.setSwitch(t, true)
	if _, err := f.e.st.DB.Exec(`DELETE FROM db_share`); err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{pub, priv} {
		same("removed link page", page(tok), wantPage)
		same("removed link API", open(tok), wantAPI)
	}
}
