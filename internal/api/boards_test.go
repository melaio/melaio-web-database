// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Spec P3, FR-P3.3 (API-DB-BOARD-*): a dashboard of the owner's Scripts keeps
// its tiles' places (US-P3.3.1 AC1), shows a deleted Script's tile as gone
// while the others run (AC2), binds its filters (US-P3.3.2 AC2) and runs each
// tile for the viewer: their permissions (US-P3.3.3 AC1), read only (AC2),
// cached (AC3) and row-limited (AC4).
func TestBoards(t *testing.T) {
	f := newDBFixture(t, 3)
	owner := f.member
	script := func(name, sql string) string {
		t.Helper()
		w := f.e.request("POST", "/api/db/scripts", map[string]any{"name": name, "sql": sql, "conn": f.connID,
			"chart": map[string]any{"version": 1, "type": "bar", "x": "name", "y": []string{"id"}}}, owner, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("save script %s: %d %s", name, w.Code, w.Body)
		}
		return decode(t, w)["id"].(string)
	}
	who := script("Who", "SELECT id, name FROM widget WHERE name = :who")
	all := script("All", "SELECT id, name FROM widget")
	bad := script("Bad", "INSERT INTO widget (name) VALUES ('x')")
	viewer := f.invite(t, "viewer@example.com")                         // through the role
	outsider := f.e.inviteAndAccept(f.admin, "outsider@example.com")    // shared with, no Query permission
	stranger := f.e.inviteAndAccept(f.admin, "stranger@example.com")    // not shared with

	tiles := []map[string]any{
		{"script": who, "x": 0, "y": 0, "w": 6, "h": 4},
		{"script": all, "x": 6, "y": 0, "w": 6, "h": 4},
		{"script": bad, "x": 0, "y": 4, "w": 12, "h": 3},
	}
	board := map[string]any{"name": "Shop", "tiles": tiles,
		"filters": []map[string]any{{"name": "who", "kind": "text", "value": "alpha"}},
		"viewers": map[string]any{"users": []string{outsider.user["id"].(string)}, "roles": []string{f.roleID}}}
	w := f.e.request("POST", "/api/db/boards", board, owner, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("save board: %d %s", w.Code, w.Body)
	}
	id := decode(t, w)["id"].(string)
	board["id"] = id

	list := func(s *session) []map[string]any {
		t.Helper()
		w := f.e.request("GET", "/api/db/boards", nil, s, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		var out []map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	tile := func(b map[string]any, i int) map[string]any { return b["tiles"].([]any)[i].(map[string]any) }

	mine := list(owner)
	if len(mine) != 1 || mine[0]["viewers"] == nil {
		t.Fatalf("the owner's list: %v", mine)
	}
	if t1 := tile(mine[0], 1); t1["x"] != float64(6) || t1["w"] != float64(6) || t1["h"] != float64(4) || t1["name"] != "All" || t1["chart"] == nil {
		t.Fatalf("US-P3.3.1 AC1 the tile reopened: %v", t1)
	}
	seen := list(viewer)
	if len(seen) != 1 || seen[0]["mine"] != false || seen[0]["viewers"] != nil {
		t.Fatalf("a viewer through the role: %v", seen)
	}
	if p, _ := tile(seen[0], 0)["params"].([]any); len(p) != 1 || p[0] != "who" {
		t.Fatalf("the tile's parameters: %v", tile(seen[0], 0))
	}
	if got := list(stranger); len(got) != 0 {
		t.Fatalf("an account not shared with sees it: %v", got)
	}

	run := func(s *session, i int, params map[string]string, fresh bool) (*httptest.ResponseRecorder, map[string]any) {
		t.Helper()
		w := f.e.request("POST", "/api/db/boards/"+id+"/run", map[string]any{"tile": i, "params": params, "fresh": fresh}, s, nil)
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return w, m
	}
	rows := func(m map[string]any) []any {
		res, _ := m["result"].(map[string]any)
		out, _ := res["rows"].([]any)
		return out
	}

	if w, m := run(viewer, 0, nil, false); w.Code != http.StatusOK || len(rows(m)) != 1 {
		t.Fatalf("the filter's own value: %d %s", w.Code, w.Body)
	}
	if w, m := run(viewer, 0, map[string]string{"who": "alpha' OR '1'='1"}, false); w.Code != http.StatusOK || len(rows(m)) != 0 {
		t.Fatalf("US-P3.3.2 AC2 a quote in the value reached the SQL: %d %s", w.Code, w.Body)
	}
	_, first := run(viewer, 0, map[string]string{"who": "beta"}, false)
	if first["cached"] != false || len(rows(first)) != 1 {
		t.Fatalf("a new value: %v", first)
	}
	if _, again := run(viewer, 0, map[string]string{"who": "beta"}, false); again["cached"] != true || again["at"] != first["at"] {
		t.Fatalf("US-P3.3.3 AC3 the same run again isn't the cached one: %v then %v", first, again)
	}
	if _, fresh := run(viewer, 0, map[string]string{"who": "beta"}, true); fresh["cached"] != false {
		t.Fatalf("fresh: %v", fresh)
	}
	w, m := run(viewer, 1, nil, false)
	if res, _ := m["result"].(map[string]any); w.Code != http.StatusOK || len(rows(m)) != 3 || res["more"] != true {
		t.Fatalf("US-P3.3.3 AC4 a Script without LIMIT: %d %s", w.Code, w.Body)
	}
	if w, m := run(viewer, 2, nil, false); w.Code != http.StatusForbidden || m["error"] != "read_only" {
		t.Fatalf("US-P3.3.3 AC2 an INSERT ran: %d %s", w.Code, w.Body)
	}
	if w, m := run(outsider, 0, nil, false); w.Code != http.StatusForbidden || m["error"] != "forbidden" {
		t.Fatalf("US-P3.3.3 AC1 a viewer without Query permission: %d %s", w.Code, w.Body)
	}
	if w, _ := run(stranger, 0, nil, false); w.Code != http.StatusNotFound {
		t.Fatalf("an account not shared with ran a tile: %d %s", w.Code, w.Body)
	}
	if w := f.e.request("POST", "/api/db/boards", map[string]any{"id": id, "name": "Mine now"}, viewer, nil); w.Code != http.StatusNotFound {
		t.Fatalf("a viewer changed it: %d %s", w.Code, w.Body)
	}

	// US-P3.3.1 AC2: its Script deleted, the tile says so; the others still run.
	if w := f.e.request("DELETE", "/api/db/scripts/"+who, nil, owner, nil); w.Code != http.StatusOK {
		t.Fatalf("delete script: %d %s", w.Code, w.Body)
	}
	if t0 := tile(list(owner)[0], 0); t0["gone"] != true {
		t.Fatalf("the deleted Script's tile: %v", t0)
	}
	if w, m := run(viewer, 0, nil, false); w.Code != http.StatusNotFound || m["error"] != "script_gone" {
		t.Fatalf("the deleted Script's tile ran: %d %s", w.Code, w.Body)
	}
	if w, _ := run(viewer, 1, nil, false); w.Code != http.StatusOK {
		t.Fatalf("another tile stopped: %d %s", w.Code, w.Body)
	}
	if w := f.e.request("POST", "/api/db/boards", board, owner, nil); w.Code != http.StatusOK {
		t.Fatalf("saving again with the gone tile: %d %s", w.Code, w.Body)
	}

	if w := f.e.request("DELETE", "/api/db/boards/"+id, nil, viewer, nil); w.Code != http.StatusNotFound {
		t.Fatalf("a viewer deleted it: %d %s", w.Code, w.Body)
	}
	if w := f.e.request("DELETE", "/api/db/boards/"+id, nil, owner, nil); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if got := list(viewer); len(got) != 0 {
		t.Fatalf("after delete: %v", got)
	}
}
