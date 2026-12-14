// SPDX-License-Identifier: Apache-2.0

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

// US-P3.2.1: a script keeps its chart (API-DB-SCRIPT-SAVE, version 1); a save
// without one (a rename) leaves it as it is, null clears it, a chart that is
// not version 1 is refused, and a script saved without one has none.
func TestScriptKeepsItsChart(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)

	w := e.request("POST", "/api/db/scripts", map[string]any{"name": "Old", "sql": "select 1"}, admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("save without chart: %d %s", w.Code, w.Body)
	}
	if _, ok := decode(t, w)["chart"]; ok {
		t.Fatalf("AC3 a script saved without a chart has one: %s", w.Body)
	}

	chart := map[string]any{"version": 1, "type": "line", "x": "day", "y": []string{"hits"}, "series": "svc"}
	w = e.request("POST", "/api/db/scripts", map[string]any{"name": "Daily", "sql": "select 1", "chart": chart}, admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("save with chart: %d %s", w.Code, w.Body)
	}
	saved := decode(t, w)
	id, _ := saved["id"].(string)
	c, _ := saved["chart"].(map[string]any)
	if c == nil || c["version"] != float64(1) || c["type"] != "line" || c["x"] != "day" || c["series"] != "svc" {
		t.Fatalf("AC2 the saved chart: %v", saved)
	}

	w = e.request("POST", "/api/db/scripts", map[string]any{"id": id, "name": "Daily hits", "sql": "select 1"}, admin, nil)
	if c, _ := decode(t, w)["chart"].(map[string]any); w.Code != http.StatusOK || c == nil || c["type"] != "line" {
		t.Fatalf("a rename lost the chart: %d %s", w.Code, w.Body)
	}

	w = e.request("GET", "/api/db/scripts", nil, admin, nil)
	var list []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range list {
		if s["id"] == id {
			c, _ := s["chart"].(map[string]any)
			found = c != nil && c["version"] == float64(1) && c["x"] == "day"
		}
	}
	if !found {
		t.Fatalf("AC1 the list doesn't bring the chart back: %s", w.Body)
	}

	w = e.request("POST", "/api/db/scripts", map[string]any{"id": id, "name": "Daily hits", "sql": "select 1", "chart": nil}, admin, nil)
	if _, ok := decode(t, w)["chart"]; w.Code != http.StatusOK || ok {
		t.Fatalf("null didn't clear the chart: %d %s", w.Code, w.Body)
	}

	for _, bad := range []any{
		map[string]any{"version": 2, "type": "line"},
		map[string]any{"type": "line"},
		map[string]any{"version": 1, "type": "radar"},
		[]int{1},
		"line",
	} {
		if w := e.request("POST", "/api/db/scripts", map[string]any{"name": "Bad", "sql": "select 1", "chart": bad}, admin, nil); w.Code != http.StatusBadRequest {
			t.Fatalf("chart %v: %d %s", bad, w.Code, w.Body)
		}
	}
}
