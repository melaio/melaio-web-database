// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/melaio/melaio-web-db/internal/dbc"
)

// US-P4.3.3: Stop share on a ref link (API-SHARE-DELETE) ends the link and
// closes the database handle it holds.

// stop is the member's Stop share of id.
func (f *shareFixture) stop(t *testing.T, id string) {
	t.Helper()
	if c := f.remove(id, f.member).StatusCode; c != http.StatusOK {
		t.Fatalf("Stop share: %d, want 200", c)
	}
}

// AC1: once stopped, the next open of a ref link is the 404 of an unknown
// token, and no query runs, though its result was still cached.
func TestShareRefStopEndsLink(t *testing.T) {
	f := newShareFixture(t)
	id, token, _, _, _ := f.refLink(t, refShareSQL)
	const ip = "198.51.100.30:1000"
	if w := f.openRef(token, ip); w.Code != http.StatusOK {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	unknown := f.openRef(strings.Repeat("A", len(token)), ip)

	f.stop(t, id)
	w := f.openRef(token, ip)
	if w.Code != http.StatusNotFound || w.Body.String() != unknown.Body.String() {
		t.Fatalf("open after Stop share: %d %q, want 404 %q", w.Code, w.Body, unknown.Body)
	}
	if n := f.e.api.refs.ran.Load(); n != 1 {
		t.Fatalf("%d queries, want 1: one ran after Stop share", n)
	}
}

// AC2: Stop share closes the database handle the link holds and its
// connection leaves the session registry; the sharer's own session stays.
func TestShareRefStopClosesHandle(t *testing.T) {
	f := newShareFixture(t)
	id, token, conn, _, _ := f.refLink(t, refShareSQL)
	if w := f.e.request("POST", "/api/db/open", map[string]any{"connection": conn}, f.member, nil); w.Code != http.StatusOK {
		t.Fatalf("the sharer opens the connection: %d %s", w.Code, w.Body)
	}
	if w := f.openRef(token, "198.51.100.31:1000"); w.Code != http.StatusOK {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	h, ok := f.e.api.db.Share(id)
	if !ok {
		t.Fatal("the link holds no database handle of its own")
	}
	if own, ok := f.e.api.db.Get(f.memberID, conn, "ro"); !ok || own == h {
		t.Fatal("the link runs on the sharer's own handle")
	}

	f.stop(t, id)
	if _, ok := f.e.api.db.Share(id); ok {
		t.Fatal("the link's handle is still in the session registry after Stop share")
	}
	bound, err := dbc.Bind("SELECT 1", dbc.SQLite, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := h.DB.RunBound(context.Background(), "", bound, 1); err == nil && res.Error == "" {
		t.Fatal("the link's database handle still runs queries after Stop share")
	}
	if _, ok := f.e.api.db.Get(f.memberID, conn, "ro"); !ok {
		t.Fatal("Stop share closed the sharer's own session")
	}
	if ids := f.e.api.db.OpenIDs(f.memberID); len(ids) != 1 || ids[0] != conn {
		t.Fatalf("the sharer's open connections %v, want only their own %s", ids, conn)
	}
}

// AC3: a viewer had the ref page open when the link was stopped; their next
// refresh gets 404, for the page and for its rows.
func TestShareRefStopViewerRefresh(t *testing.T) {
	f := newShareFixture(t)
	id, token, _, _, _ := f.refLink(t, refShareSQL)
	pe := f.pageServer(t)
	s := pe.loginOK("admin@example.com", goodPassword)
	const ip = "198.51.100.32:1000"
	if w := pe.request("GET", "/share/"+token, nil, s, nil); w.Code != http.StatusOK {
		t.Fatalf("the page: %d %s", w.Code, w.Body)
	}
	if w := f.openRef(token, ip); w.Code != http.StatusOK {
		t.Fatalf("its rows: %d %s", w.Code, w.Body)
	}

	f.stop(t, id)
	if w := pe.request("GET", "/share/"+token, nil, s, nil); w.Code != http.StatusNotFound {
		t.Fatalf("the page refreshed after Stop share: %d, want 404", w.Code)
	}
	if w := f.openRef(token, ip); w.Code != http.StatusNotFound {
		t.Fatalf("its rows refreshed after Stop share: %d %s, want 404", w.Code, w.Body)
	}
}

// AC4: sharing the same query again makes a new token; the old one stays 404.
func TestShareRefStopShareAgain(t *testing.T) {
	f := newShareFixture(t)
	oldID, oldTok, conn, _, _ := f.refLink(t, refShareSQL)
	const ip = "198.51.100.33:1000"
	if w := f.openRef(oldTok, ip); w.Code != http.StatusOK {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	f.stop(t, oldID)

	w := f.ref(conn, refShareSQL, true)
	if w.Code != http.StatusCreated {
		t.Fatalf("share the query again: %d %s", w.Code, w.Body)
	}
	made := decode(t, w)
	newID, newTok := made["id"].(string), made["token"].(string)
	if newTok == oldTok || newID == oldID {
		t.Fatalf("sharing again reused the share: id %s token %s", newID, newTok)
	}
	if c := f.openRef(oldTok, ip).Code; c != http.StatusNotFound {
		t.Fatalf("old token: %d, want 404", c)
	}
	w = f.openRef(newTok, ip)
	if w.Code != http.StatusOK {
		t.Fatalf("new token: %d %s", w.Code, w.Body)
	}
	if g := asJSON(t, decode(t, w)["rows"]); g != `[[1,"alpha"],[2,"beta"],[3,"gamma"]]` {
		t.Fatalf("new token rows %s", g)
	}
	if c := f.openRef(oldTok, ip).Code; c != http.StatusNotFound {
		t.Fatalf("old token after the new one opened: %d, want 404", c)
	}
}
