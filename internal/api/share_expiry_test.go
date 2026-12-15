// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/auth"
	"github.com/melaio/melaio-web-db/internal/dbc"
)

// US-P7.2.1: every share link expires and is removed (API-SHARE-CREATE,
// API-SHARE-OPEN, SCR-DBW-SHARE).

// expiring are the bodies of API-SHARE-CREATE for a snapshot, a json
// (US-P7.3.3) and a ref link; days is their expiresInDays, left out when nil.
func (f *shareFixture) expiring(refConn string, days any) map[string]map[string]any {
	out := map[string]map[string]any{
		"snapshot": {"connection": f.staging, "kind": "snapshot", "columns": snapshotCols, "rows": pageRows},
		"json":     {"connection": f.staging, "kind": "json", "json": []map[string]any{{"id": 1, "plan": "pro"}}},
		"ref":      {"connection": refConn, "kind": "ref", "sql": refShareSQL, "confirmed": true},
	}
	if days != nil {
		for _, body := range out {
			body["expiresInDays"] = days
		}
	}
	return out
}

// expire moves the link's expiry to a moment ago.
func (f *shareFixture) expire(t *testing.T, token string) {
	t.Helper()
	if _, err := f.e.st.DB.Exec(`UPDATE db_share SET expires_at = ? WHERE token_hash = ?`, time.Now().UnixMilli()-1, auth.HashToken(token)); err != nil {
		t.Fatal(err)
	}
}

func (f *shareFixture) cachedRefs() int {
	f.e.api.refs.mu.Lock()
	defer f.e.api.refs.mu.Unlock()
	return len(f.e.api.refs.cache)
}

// AC1, AC2: a link expires after expiresInDays, 7 when it is not sent, and the
// answer has the date that is kept.
func TestShareExpiryDays(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	conn, _ := f.refConn(t, "shop", "ro", refRO)
	for _, c := range []struct {
		sent any
		days int
	}{{nil, 7}, {1, 1}, {7, 7}, {30, 30}, {90, 90}} {
		for kind, body := range f.expiring(conn, c.sent) {
			life := time.Duration(c.days) * 24 * time.Hour
			from := time.Now().Add(life).UnixMilli()
			w := f.e.request("POST", "/api/shares", body, f.member, nil)
			to := time.Now().Add(life).UnixMilli()
			if w.Code != http.StatusCreated {
				t.Fatalf("%s, expiresInDays %v: %d %s", kind, c.sent, w.Code, w.Body)
			}
			got := decode(t, w)
			at, _ := got["expiresAt"].(float64)
			if int64(at) < from || int64(at) > to {
				t.Errorf("%s, expiresInDays %v: expiresAt %v, want %d days from now", kind, c.sent, got["expiresAt"], c.days)
			}
			if n := f.shareCount(t, "id = ? AND expires_at = ?", got["id"], int64(at)); n != 1 {
				t.Errorf("%s, expiresInDays %v: the server keeps another expiry than it answered", kind, c.sent)
			}
		}
	}
}

// AC2: any other value is a 400 with reason expiry and makes no link.
func TestShareExpiryDaysRefused(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	conn, _ := f.refConn(t, "shop", "ro", refRO)
	for _, days := range []any{0, 91, -1, 2, 365, 1.5, "7", true} {
		for kind, body := range f.expiring(conn, days) {
			w := f.e.request("POST", "/api/shares", body, f.member, nil)
			if w.Code != http.StatusBadRequest || decode(t, w)["reason"] != "expiry" {
				t.Errorf("%s, expiresInDays %v: %d %s, want 400 with reason expiry", kind, days, w.Code, w.Body)
			}
		}
	}
	if n := f.shareCount(t, "1 = 1"); n != 0 {
		t.Fatalf("%d links made", n)
	}
}

// AC3: past its expiry a link, not yet cleaned up, answers the 404 of an
// unknown token, from API-SHARE-OPEN and from the page, signed in or not; a ref
// link's SQL doesn't run.
func TestShareExpiredNotFound(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	pe := f.pageServer(t)
	viewer := pe.loginOK("admin@example.com", goodPassword)
	_, refTok, _, _, _ := f.refLink(t, refShareSQL)
	tokens := map[string]string{
		"public snapshot": f.snapshotToken(t, true, pageRows), "private snapshot": f.snapshotToken(t, false, pageRows), "ref": refTok,
	}
	unknown := strings.Repeat("A", len(refTok))
	opens := map[string]func(token string) *httptest.ResponseRecorder{
		"API": func(tok string) *httptest.ResponseRecorder {
			return f.e.request("GET", "/api/shares/"+tok, nil, f.admin, nil)
		},
		"API signed out": func(tok string) *httptest.ResponseRecorder {
			return f.e.request("GET", "/api/shares/"+tok, nil, nil, nil)
		},
		"page":            func(tok string) *httptest.ResponseRecorder { return pe.request("GET", "/share/"+tok, nil, viewer, nil) },
		"page signed out": func(tok string) *httptest.ResponseRecorder { return pe.request("GET", "/share/"+tok, nil, nil, nil) },
	}
	for kind, tok := range tokens {
		if c := opens["page"](tok).Code; c != http.StatusOK {
			t.Fatalf("%s: the page before the expiry: %d", kind, c)
		}
		f.expire(t, tok)
		for how, open := range opens {
			got, want := open(tok), open(unknown)
			if want.Code != http.StatusNotFound || got.Code != want.Code || got.Body.String() != want.Body.String() {
				t.Errorf("%s, %s: %d %q, want %d %q as for an unknown token", kind, how, got.Code, got.Body, want.Code, want.Body)
			}
		}
	}
	if n := f.e.api.refs.ran.Load(); n != 0 {
		t.Fatalf("the expired ref link ran its SQL %d times", n)
	}
	if n := f.shareCount(t, "1 = 1"); n != len(tokens) {
		t.Fatalf("%d links kept, want %d: the 404 must not wait for the cleanup", n, len(tokens))
	}
}

// AC4: a result still cached when the link expires is not answered.
func TestShareExpiredRefCached(t *testing.T) {
	f := newShareFixture(t)
	_, token, _, _, _ := f.refLink(t, refShareSQL)
	const ip = "198.51.100.40:1000"
	for _, cached := range []bool{false, true} {
		w := f.openRef(token, ip)
		if w.Code != http.StatusOK || decode(t, w)["cached"] != cached {
			t.Fatalf("open before the expiry: %d %s, want cached %v", w.Code, w.Body, cached)
		}
	}
	f.expire(t, token)
	if n := f.cachedRefs(); n != 1 {
		t.Fatalf("%d cached results, want the link's", n)
	}
	if w := f.openRef(token, ip); w.Code != http.StatusNotFound {
		t.Fatalf("open after the expiry: %d %s, want 404", w.Code, w.Body)
	}
	if n := f.e.api.refs.ran.Load(); n != 1 {
		t.Fatalf("%d queries, want the first open's", n)
	}
}

// AC5: the cleanup deletes an expired link with its rows, closes the database
// handle a ref link holds and drops its cached result; a live link stays.
func TestShareExpiredCleanup(t *testing.T) {
	if shareSweepInterval > time.Hour {
		t.Fatalf("the cleanup runs every %s, want an hour at most", shareSweepInterval)
	}
	f := newShareFixture(t)
	f.sharer(t)
	refID, refTok, conn, _, _ := f.refLink(t, refShareSQL)
	snapID, snapTok := f.made(t, true, pageRows)
	w := f.ref(conn, refShareSQL, true)
	if w.Code != http.StatusCreated {
		t.Fatalf("make the live ref: %d %s", w.Code, w.Body)
	}
	live := decode(t, w)
	liveID, liveTok := live["id"].(string), live["token"].(string)
	const ip = "198.51.100.41:1000"
	for _, tok := range []string{refTok, liveTok} {
		if w := f.openRef(tok, ip); w.Code != http.StatusOK {
			t.Fatalf("open: %d %s", w.Code, w.Body)
		}
	}
	h, ok := f.e.api.db.Share(refID)
	if !ok || f.cachedRefs() != 2 {
		t.Fatalf("before the cleanup: handle %v, %d cached results, want one handle and 2", ok, f.cachedRefs())
	}

	f.expire(t, refTok)
	f.expire(t, snapTok)
	f.e.api.dropExpiredShares(time.Now())

	if n := f.shareCount(t, "id IN (?, ?)", refID, snapID); n != 0 {
		t.Fatalf("%d expired links still on the server", n)
	}
	if _, ok := f.e.api.db.Share(refID); ok {
		t.Fatal("the expired link's handle is still in the session registry")
	}
	bound, err := dbc.Bind("SELECT 1", dbc.SQLite, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := h.DB.RunBound(context.Background(), "", bound, 1); err == nil && res.Error == "" {
		t.Fatal("the expired link's database handle still runs queries")
	}
	if n := f.cachedRefs(); n != 1 {
		t.Fatalf("%d cached results, want the live link's only", n)
	}
	if _, ok := f.e.api.db.Share(liveID); !ok {
		t.Fatal("the cleanup closed the live link's handle")
	}
	if w := f.openRef(liveTok, ip); w.Code != http.StatusOK {
		t.Fatalf("the live link after the cleanup: %d %s", w.Code, w.Body)
	}
}

// AC5: a server runs the cleanup by itself, from its start: links that expired
// while it was down don't wait an hour more.
func TestShareExpiredCleanupAtStart(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	id, token := f.made(t, true, pageRows)
	f.expire(t, token)
	f.pageServer(t) // a second server on the same store
	for deadline := time.Now().Add(5 * time.Second); f.shareCount(t, "id = ?", id) != 0; {
		if time.Now().After(deadline) {
			t.Fatal("the expired link is still there 5 s after the start")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
