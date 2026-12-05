// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// API-DB-SCRIPT-*: scripts live on the server, one account's apart from
// another's, and a saved id keeps its SQL up to date.
func TestSavedScriptsStayWithTheAccount(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)

	w := e.request("POST", "/api/db/scripts", map[string]any{
		"name": "Revenue", "sql": "select 1", "conn": "c1", "database": "shop",
	}, admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	saved := decode(t, w)
	id, _ := saved["id"].(string)
	if id == "" || saved["name"] != "Revenue" || saved["sql"] != "select 1" {
		t.Fatalf("saved script: %v", saved)
	}
	if saved["conn"] != "c1" || saved["database"] != "shop" {
		t.Fatalf("where it runs: %v", saved)
	}

	w = e.request("POST", "/api/db/scripts", map[string]any{"id": id, "name": "Revenue", "sql": "select 2"}, admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
	w = e.request("GET", "/api/db/scripts", nil, admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	var list []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0]["sql"] != "select 2" {
		t.Fatalf("list after update: %v", list)
	}

	// Another account neither sees it nor edits or deletes it.
	other := e.inviteAndAccept(admin, "other@example.com")
	w = e.request("GET", "/api/db/scripts", nil, other, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("other list: %d %s", w.Code, w.Body)
	}
	var theirs []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &theirs); err != nil {
		t.Fatal(err)
	}
	if len(theirs) != 0 {
		t.Fatalf("another account sees the scripts: %v", theirs)
	}
	if w := e.request("DELETE", "/api/db/scripts/"+id, nil, other, nil); w.Code != http.StatusNotFound {
		t.Fatalf("another account deleted it: %d %s", w.Code, w.Body)
	}
	if w := e.request("DELETE", "/api/db/scripts/"+id, nil, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if w := e.request("GET", "/api/db/scripts", nil, admin, nil); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("list after delete: %d %s", w.Code, w.Body)
	}
}
