// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/melaio/melaio-web-db/internal/store"
)

// US-P4.2.3: my share links and ending one (API-SHARE-LIST, API-SHARE-DELETE).

// made creates a snapshot of rows and returns its id and token.
func (f *shareFixture) made(t *testing.T, public bool, rows [][]any) (id, token string) {
	t.Helper()
	w := f.snapshot(public, rows)
	if w.Code != http.StatusCreated {
		t.Fatalf("create snapshot: %d %s", w.Code, w.Body)
	}
	got := decode(t, w)
	id, _ = got["id"].(string)
	token, _ = got["token"].(string)
	if id == "" || token == "" {
		t.Fatalf("no id or token: %s", w.Body)
	}
	return id, token
}

// mine is the member's API-SHARE-LIST.
func (f *shareFixture) mine(t *testing.T) []map[string]any {
	t.Helper()
	w := f.e.request("GET", "/api/shares", nil, f.member, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("API-SHARE-LIST: %d %s", w.Code, w.Body)
	}
	var out []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("API-SHARE-LIST body %q: %v", w.Body, err)
	}
	return out
}

// remove is the member's API-SHARE-DELETE of share id.
func (f *shareFixture) remove(id string, s *session) *http.Response {
	return f.e.request("DELETE", "/api/shares/"+id, nil, s, nil).Result()
}

// shareCount counts the db_share rows where holds.
func (f *shareFixture) shareCount(t *testing.T, where string, args ...any) int {
	t.Helper()
	var n int
	if err := f.e.st.DB.QueryRow(`SELECT COUNT(*) FROM db_share WHERE `+where, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// adminShare stores a share of the admin's directly, so a list or a cascade
// can be seen to leave it alone.
func (f *shareFixture) adminShare(t *testing.T) string {
	t.Helper()
	adminID := f.admin.user["id"].(string)
	if _, err := f.e.st.CreateShare(context.Background(), "admin-share-hash", store.Share{
		OwnerID: adminID, ConnectionID: f.production, Kind: "snapshot", Body: "{}", Rows: 1,
	}); err != nil {
		t.Fatal(err)
	}
	return adminID
}

// AC1: My shares lists every link of mine and only mine, each with its kind,
// visibility, connection and when it was last opened.
func TestShareMineList(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	privID, _ := f.made(t, false, pageRows)
	pubID, pubTok := f.made(t, true, pageRows)
	f.adminShare(t)
	if c := f.e.request("GET", "/api/shares/"+pubTok, nil, nil, nil).Code; c != http.StatusOK {
		t.Fatalf("open the public link: %d", c)
	}

	list := f.mine(t)
	if len(list) != 2 {
		t.Fatalf("%d shares listed, want the member's 2: %v", len(list), list)
	}
	byID := map[string]map[string]any{}
	for _, s := range list {
		if _, leak := s["token"]; leak {
			t.Fatalf("the list carries a token: %v", s)
		}
		byID[s["id"].(string)] = s
	}
	priv, pub := byID[privID], byID[pubID]
	if priv == nil || pub == nil {
		t.Fatalf("the member's shares %s, %s are not both listed: %v", privID, pubID, list)
	}
	for name, s := range map[string]map[string]any{"private": priv, "public": pub} {
		if s["kind"] != "snapshot" || s["connection"] != f.staging || s["connectionName"] != "staging" {
			t.Errorf("%s share: kind %v connection %v %v, want snapshot on staging", name, s["kind"], s["connection"], s["connectionName"])
		}
	}
	if priv["visibility"] != "private" || priv["public"] != false || pub["visibility"] != "public" || pub["public"] != true {
		t.Errorf("visibility: private %v/%v, public %v/%v", priv["visibility"], priv["public"], pub["visibility"], pub["public"])
	}
	if priv["openedAt"] != float64(0) {
		t.Errorf("never opened: openedAt %v, want 0", priv["openedAt"])
	}
	if at, _ := pub["openedAt"].(float64); at <= 0 {
		t.Errorf("opened link: openedAt %v, want when it was opened", pub["openedAt"])
	}
	if c := f.e.request("GET", "/api/shares", nil, nil, nil).Code; c != http.StatusUnauthorized {
		t.Errorf("API-SHARE-LIST signed out: %d, want 401", c)
	}
}

// AC2: Remove on a snapshot deletes its data from the server and its link
// answers 404, as an unknown token does. Another account can't remove it.
func TestShareMineRemove(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	id, token := f.made(t, false, pageRows)
	unknown := f.e.request("GET", "/api/shares/"+strings.Repeat("A", len(token)), nil, f.admin, nil)

	if c := f.remove(id, f.admin).StatusCode; c != http.StatusNotFound {
		t.Fatalf("another account removes the share: %d, want 404", c)
	}
	if c := f.e.request("GET", "/api/shares/"+token, nil, f.admin, nil).Code; c != http.StatusOK {
		t.Fatalf("the link after another account's try: %d, want 200", c)
	}

	if c := f.remove(id, f.member).StatusCode; c != http.StatusOK {
		t.Fatalf("Remove: %d, want 200", c)
	}
	if n := f.shareCount(t, "id = ?", id); n != 0 {
		t.Fatalf("the snapshot is still on the server (%d row)", n)
	}
	w := f.e.request("GET", "/api/shares/"+token, nil, f.admin, nil)
	if w.Code != http.StatusNotFound || w.Body.String() != unknown.Body.String() {
		t.Fatalf("removed link: %d %q, want 404 %q", w.Code, w.Body, unknown.Body)
	}
	if l := f.mine(t); len(l) != 0 {
		t.Fatalf("My shares after Remove: %v", l)
	}
	if c := f.remove(id, f.member).StatusCode; c != http.StatusNotFound {
		t.Fatalf("Remove twice: %d, want 404", c)
	}
}

// AC3: sharing the same rows again after a removal makes a new token; the old
// link stays 404.
func TestShareMineShareAgain(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	oldID, oldTok := f.made(t, true, pageRows)
	if c := f.remove(oldID, f.member).StatusCode; c != http.StatusOK {
		t.Fatalf("Remove: %d", c)
	}
	newID, newTok := f.made(t, true, pageRows)
	if newTok == oldTok || newID == oldID {
		t.Fatalf("sharing again reused the share: id %s token %s", newID, newTok)
	}
	if c := f.e.request("GET", "/api/shares/"+oldTok, nil, nil, nil).Code; c != http.StatusNotFound {
		t.Fatalf("old link: %d, want 404", c)
	}
	w := f.e.request("GET", "/api/shares/"+newTok, nil, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("new link: %d %s", w.Code, w.Body)
	}
	if g, want := asJSON(t, decode(t, w)["rows"]), asJSON(t, pageRows); g != want {
		t.Fatalf("new link rows %s, want %s", g, want)
	}
}

// AC4: deleting a user (API-USER-DELETE) deletes every share of theirs; other
// accounts' shares stay.
func TestShareMineOwnerDeleted(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	_, privTok := f.made(t, false, pageRows)
	_, pubTok := f.made(t, true, pageRows)
	adminID := f.adminShare(t)
	if n := f.shareCount(t, "owner_id = ?", f.memberID); n != 2 {
		t.Fatalf("the member has %d shares, want 2", n)
	}

	if w := f.e.request("DELETE", "/api/users/"+f.memberID, nil, f.admin, nil); w.Code != http.StatusOK {
		t.Fatalf("API-USER-DELETE: %d %s", w.Code, w.Body)
	}
	if n := f.shareCount(t, "owner_id = ?", f.memberID); n != 0 {
		t.Fatalf("%d shares of the deleted user remain", n)
	}
	if n := f.shareCount(t, "owner_id = ?", adminID); n != 1 {
		t.Fatalf("the admin's share went too: %d left", n)
	}
	for _, tok := range []string{privTok, pubTok} {
		if c := f.e.request("GET", "/api/shares/"+tok, nil, f.admin, nil).Code; c != http.StatusNotFound {
			t.Errorf("a deleted user's link: %d, want 404", c)
		}
	}
}
