// SPDX-License-Identifier: Apache-2.0

package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// Spec P5, US-P5.2.1 (API-DB-TRANSFORM-*): an admin saves a table's transform
// (version 1, then up on each save: AC1), a bad one is refused with where the
// error is and nothing saved (AC2), only an admin manages them (AC3), and
// deleting one takes it out of the list and its column out of the next query
// (AC4).
func TestTransforms(t *testing.T) {
	f := newDBFixture(t, 3)
	body := map[string]any{"connection": f.connID, "schema": "main", "table": "widget",
		"columns": []map[string]any{{"name": "label", "expr": `name + "!"`}}, "filter": "id > 1"}

	for _, req := range []struct{ method, path string }{
		{"POST", "/api/db/transforms"}, {"GET", "/api/db/transforms?connection=" + f.connID}, {"DELETE", "/api/db/transforms/x"},
	} {
		if w := f.e.request(req.method, req.path, body, f.member, nil); w.Code != http.StatusForbidden {
			t.Errorf("member %s %s: %d %s", req.method, req.path, w.Code, w.Body)
		}
	}

	save := func(b map[string]any) map[string]any {
		t.Helper()
		w := f.e.request("POST", "/api/db/transforms", b, f.admin, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("save: %d %s", w.Code, w.Body)
		}
		return decode(t, w)
	}
	first := save(body)
	if first["version"] != float64(1) || first["table"] != "widget" || first["filter"] != "id > 1" {
		t.Fatalf("%v", first)
	}
	body["filter"] = "id > 2"
	if again := save(body); again["id"] != first["id"] || again["version"] != float64(2) {
		t.Fatalf("%v", again)
	}

	for _, tc := range []struct {
		change map[string]any
		code   int
		want   string
	}{
		{map[string]any{"filter": "id >"}, http.StatusBadRequest, "filter"},
		{map[string]any{"filter": `"yes"`}, http.StatusBadRequest, "not bool"},              // US-P5.2.2/AC2
		{map[string]any{"filter": `id > 1 ? "a" : "b"`}, http.StatusBadRequest, "not bool"}, // US-P5.2.2/AC2
		{map[string]any{"columns": []map[string]any{{"name": "x", "expr": "id *"}}}, http.StatusBadRequest, ":1:"},
		{map[string]any{"columns": []map[string]any{{"name": "x", "expr": `1 + "x"`}}}, http.StatusBadRequest, ":1:3:"},
		{map[string]any{"table": " "}, http.StatusBadRequest, "table"},
		{map[string]any{"connection": "nope"}, http.StatusNotFound, "connection"},
	} {
		b := map[string]any{}
		for k, v := range body {
			b[k] = v
		}
		for k, v := range tc.change {
			b[k] = v
		}
		w := f.e.request("POST", "/api/db/transforms", b, f.admin, nil)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
			t.Errorf("%v: %d %s", tc.change, w.Code, w.Body)
		}
	}

	list := func() []map[string]any {
		t.Helper()
		w := f.e.request("GET", "/api/db/transforms?connection="+f.connID, nil, f.admin, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		var out []map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if l := list(); len(l) != 1 || l[0]["filter"] != "id > 2" || l[0]["version"] != float64(2) {
		t.Fatalf("%v", l)
	}

	if w := f.call(t, f.member, "open", map[string]any{"connection": f.connID}); w.Code != http.StatusOK {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	query := func() (note any, cols int) {
		t.Helper()
		w := f.call(t, f.member, "exec", map[string]any{"connection": f.connID, "session": "tab-1", "sql": "SELECT id, name FROM widget", "limit": 100})
		var out []map[string]any
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out) != 1 {
			t.Fatalf("exec: %d %s", w.Code, w.Body)
		}
		c, _ := out[0]["columns"].([]any)
		return out[0]["transform"], len(c)
	}
	if note, cols := query(); note == nil || cols != 3 {
		t.Fatalf("before delete: %v, %d columns", note, cols)
	}

	id := first["id"].(string)
	if w := f.e.request("DELETE", "/api/db/transforms/"+id, nil, f.admin, nil); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if w := f.e.request("DELETE", "/api/db/transforms/"+id, nil, f.admin, nil); w.Code != http.StatusNotFound {
		t.Fatalf("delete again: %d %s", w.Code, w.Body)
	}
	if l := list(); len(l) != 0 {
		t.Fatalf("after delete: %v", l)
	}
	if note, cols := query(); note != nil || cols != 2 {
		t.Fatalf("after delete: %v, %d columns", note, cols)
	}

	// AC1, the story's own example: total_vat = amount * 1.1 on orders.
	orders := map[string]any{"connection": f.connID, "schema": "main", "table": "orders",
		"columns": []map[string]any{{"name": "total_vat", "expr": "amount * 1.1"}}}
	if v := save(orders); v["version"] != float64(1) || v["table"] != "orders" {
		t.Fatalf("orders: %v", v)
	}
	if v := save(orders); v["version"] != float64(2) {
		t.Fatalf("orders again: %v", v)
	}
	if l := list(); len(l) != 1 || l[0]["table"] != "orders" || l[0]["version"] != float64(2) {
		t.Fatalf("orders list: %v", l)
	}
}

// Spec P5, US-P5.3.1: a query of one table with a transform comes back
// filtered and with its computed columns, saying so (AC1, AC2); one that
// lacks a column the transform needs comes back as it was, saying why (AC3);
// a join, or a query of no such table, is untouched (AC4). The audit names
// the transform and its version (US-P5.3.3 AC3).
func TestTransformExec(t *testing.T) {
	f := newDBFixture(t, 0)
	w := f.e.request("POST", "/api/db/transforms", map[string]any{"connection": f.connID, "schema": "main", "table": "widget",
		"columns": []map[string]any{{"name": "label", "expr": `name + "!"`}}, "filter": "id > 2"}, f.admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	transformID := decode(t, w)["id"].(string)
	if w := f.call(t, f.member, "open", map[string]any{"connection": f.connID}); w.Code != http.StatusOK {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	exec := func(sql string) map[string]any {
		t.Helper()
		w := f.call(t, f.member, "exec", map[string]any{"connection": f.connID, "session": "tab-1", "sql": sql, "limit": 100})
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", sql, w.Code, w.Body)
		}
		var out []map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out) != 1 {
			t.Fatalf("%s: %v %s", sql, err, w.Body)
		}
		return out[0]
	}

	res := exec("SELECT id, name FROM widget ORDER BY id")
	note, _ := res["transform"].(map[string]any)
	rows, _ := res["rows"].([]any)
	cols, _ := res["columns"].([]any)
	if note == nil || note["id"] != transformID || note["version"] != float64(1) || note["applied"] != true ||
		note["total"] != float64(5) || note["kept"] != float64(3) || len(rows) != 3 || len(cols) != 3 {
		t.Fatalf("%v", res)
	}
	if first := rows[0].([]any); first[0] != float64(3) || first[2] != "gamma!" {
		t.Fatalf("first row: %v", first)
	}

	res = exec("SELECT id FROM main.widget")
	note, _ = res["transform"].(map[string]any)
	if skipped, _ := note["skipped"].(string); note == nil || note["applied"] != false || !strings.Contains(skipped, "name") || len(res["rows"].([]any)) != 5 {
		t.Fatalf("lacks a column: %v", res)
	}

	for _, sql := range []string{"SELECT w.id FROM widget w JOIN widget v ON v.id = w.id", "SELECT 1"} {
		if res := exec(sql); res["transform"] != nil {
			t.Fatalf("%s: %v", sql, res)
		}
	}

	w = f.e.request("GET", "/api/audit?api=API-DB-EXEC", nil, f.admin, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "transforms: "+transformID+" v1") {
		t.Fatalf("audit: %d %s", w.Code, w.Body)
	}
}

// Spec P5, US-P5.3.2: an export of a table with a transform, or of a query
// of that one table, holds the rows as the screen shows them (AC1); one the
// transform can't run on is written as it is, saying why.
func TestTransformExport(t *testing.T) {
	f := newDBFixture(t, 0)
	w := f.e.request("POST", "/api/db/transforms", map[string]any{"connection": f.connID, "schema": "main", "table": "widget",
		"columns": []map[string]any{{"name": "label", "expr": `name + "!"`}}, "filter": "id > 2"}, f.admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	export := func(body map[string]any) (map[string]any, string) {
		t.Helper()
		body["connection"], body["format"] = f.connID, "csv"
		w := f.call(t, f.member, "export", body)
		if w.Code != http.StatusOK {
			t.Fatalf("export %v: %d %s", body, w.Code, w.Body)
		}
		res := decode(t, w)
		return res, string(downloadForTest(t, f.e, f.member, res["fileId"].(string)))
	}

	for _, body := range []map[string]any{
		{"schema": "main", "table": "widget"},
		{"query": "SELECT id, name FROM widget ORDER BY id"},
	} {
		res, csv := export(body)
		note, _ := res["transform"].(map[string]any)
		if res["rows"] != float64(3) || note == nil || note["applied"] != true || note["total"] != float64(5) || note["kept"] != float64(3) ||
			!strings.Contains(csv, "label") || !strings.Contains(csv, "gamma!") || strings.Contains(csv, "alpha") {
			t.Fatalf("%v: %v\n%s", body, res, csv)
		}
	}

	res, csv := export(map[string]any{"query": "SELECT id FROM widget"})
	note, _ := res["transform"].(map[string]any)
	if skipped, _ := note["skipped"].(string); res["rows"] != float64(5) || note == nil || note["applied"] != false || !strings.Contains(skipped, "name") || strings.Contains(csv, "label") {
		t.Fatalf("lacks a column: %v\n%s", res, csv)
	}
}

// Spec P5, US-P5.3.2: a CSV export of a query on orders, which has a
// transform, holds the computed column and none of the rows its filter leaves
// out (AC1); an export of a table with no transform, or of a query reading
// more than one table, is byte for byte what it was before any transform was
// saved (AC2).
func TestTransformExportOrders(t *testing.T) {
	f := newDBFixture(t, 0)
	db, err := sql.Open("sqlite3", filepath.Join(f.root, "shop.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE orders (id INTEGER PRIMARY KEY, status TEXT, amount REAL);
INSERT INTO orders VALUES (1, 'paid', 100), (2, 'test', 50), (3, 'paid', 30);
CREATE TABLE items (id INTEGER PRIMARY KEY, order_id INTEGER, sku TEXT);
INSERT INTO items VALUES (1, 1, 'sku-a'), (2, 2, 'sku-b'), (3, 3, 'sku-c')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	export := func(body map[string]any) (map[string]any, string) {
		t.Helper()
		body["connection"], body["format"] = f.connID, "csv"
		w := f.call(t, f.member, "export", body)
		if w.Code != http.StatusOK {
			t.Fatalf("export %v: %d %s", body, w.Code, w.Body)
		}
		res := decode(t, w)
		return res, string(downloadForTest(t, f.e, f.member, res["fileId"].(string)))
	}

	plain := []map[string]any{
		{"schema": "main", "table": "items"},
		{"query": "SELECT id, sku FROM items ORDER BY id"},
		{"query": "SELECT o.id, o.status, i.sku FROM orders o JOIN items i ON i.order_id = o.id ORDER BY o.id"},
	}
	before := make([]string, len(plain))
	for i, body := range plain {
		_, before[i] = export(body)
	}

	w := f.e.request("POST", "/api/db/transforms", map[string]any{"connection": f.connID, "schema": "main", "table": "orders",
		"columns": []map[string]any{{"name": "doubled", "expr": "amount * 2.0"}}, "filter": "status != 'test'"}, f.admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}

	res, csv := export(map[string]any{"query": "SELECT * FROM orders ORDER BY id"})
	note, _ := res["transform"].(map[string]any)
	lines := strings.Split(strings.TrimSpace(csv), "\n")
	if res["rows"] != float64(2) || note == nil || note["applied"] != true || note["total"] != float64(3) || note["kept"] != float64(2) ||
		len(lines) != 3 || !strings.Contains(lines[0], "doubled") || !strings.Contains(lines[1], "200") || !strings.Contains(lines[2], "60") ||
		strings.Contains(csv, "test") {
		t.Fatalf("AC1: %v\n%s", res, csv)
	}

	for i, body := range plain {
		res, after := export(body)
		if after != before[i] || res["transform"] != nil {
			t.Fatalf("AC2 %v:\nbefore %q\nafter  %q\n%v", body, before[i], after, res)
		}
	}
}

// Spec P5, US-P5.2.2: a filter status != 'test' on orders leaves the test rows
// out of SELECT * FROM orders (AC1); a filter that fails on a row (a null
// amount) drops that row and counts it (AC3).
func TestTransformFilter(t *testing.T) {
	f := newDBFixture(t, 0)
	db, err := sql.Open("sqlite3", filepath.Join(f.root, "shop.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE orders (id INTEGER PRIMARY KEY, status TEXT, amount REAL);
INSERT INTO orders VALUES (1, 'paid', 100), (2, 'test', 50), (3, 'paid', NULL), (4, 'test', NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	save := func(filter string) {
		t.Helper()
		w := f.e.request("POST", "/api/db/transforms", map[string]any{"connection": f.connID, "schema": "main", "table": "orders", "filter": filter}, f.admin, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("save %s: %d %s", filter, w.Code, w.Body)
		}
	}
	if w := f.call(t, f.member, "open", map[string]any{"connection": f.connID}); w.Code != http.StatusOK {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	exec := func() (note map[string]any, ids, statuses []any) {
		t.Helper()
		w := f.call(t, f.member, "exec", map[string]any{"connection": f.connID, "session": "tab-1", "sql": "SELECT * FROM orders ORDER BY id", "limit": 100})
		var out []map[string]any
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out) != 1 {
			t.Fatalf("exec: %d %s", w.Code, w.Body)
		}
		rows, _ := out[0]["rows"].([]any)
		for _, r := range rows {
			row := r.([]any)
			ids, statuses = append(ids, row[0]), append(statuses, row[1])
		}
		note, _ = out[0]["transform"].(map[string]any)
		return note, ids, statuses
	}

	save("status != 'test'")
	note, ids, statuses := exec()
	for _, st := range statuses {
		if st == "test" {
			t.Fatalf("AC1: a test row came back: %v", statuses)
		}
	}
	if note == nil || note["applied"] != true || note["total"] != float64(4) || note["kept"] != float64(2) || note["errors"] != float64(0) ||
		len(ids) != 2 || ids[0] != float64(1) || ids[1] != float64(3) {
		t.Fatalf("AC1: %v, ids %v", note, ids)
	}

	save("amount > 10.0")
	note, ids, _ = exec()
	if e, _ := note["error"].(string); note == nil || note["applied"] != true || note["total"] != float64(4) || note["kept"] != float64(2) ||
		note["errors"] != float64(2) || !strings.Contains(e, "filter") || len(ids) != 2 || ids[0] != float64(1) || ids[1] != float64(2) {
		t.Fatalf("AC3: %v, ids %v", note, ids)
	}
}

// Spec P5, US-P5.3.1: a filter that leaves rows out of a LIMIT says how many it
// kept of how many, and the query isn't run again to fill the LIMIT up (AC2);
// a join, a subquery, or a query of a table with no transform comes back
// exactly as it does with no transform saved (AC4). AC1 and AC3 are in
// TestTransformExec.
func TestTransformExecLimit(t *testing.T) {
	f := newDBFixture(t, 0)
	if w := f.call(t, f.member, "open", map[string]any{"connection": f.connID}); w.Code != http.StatusOK {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	exec := func(sql string, limit int) []map[string]any {
		t.Helper()
		w := f.call(t, f.member, "exec", map[string]any{"connection": f.connID, "session": "tab-1", "sql": sql, "limit": limit})
		var out []map[string]any
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out) != 1 {
			t.Fatalf("%s: %d %s", sql, w.Code, w.Body)
		}
		return out
	}
	// raw is the response, but for how long the statement took.
	raw := func(sql string) string {
		t.Helper()
		out := exec(sql, 100)
		for _, r := range out {
			delete(r, "ms")
		}
		b, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	others := []string{
		"SELECT w.id, w.name FROM widget w JOIN widget v ON v.id = w.id ORDER BY w.id",
		"SELECT id, name FROM widget WHERE id IN (SELECT id FROM widget) ORDER BY id",
		"SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name",
	}
	before := map[string]string{}
	for _, sql := range others {
		before[sql] = raw(sql)
	}

	w := f.e.request("POST", "/api/db/transforms", map[string]any{"connection": f.connID, "schema": "main", "table": "widget",
		"columns": []map[string]any{{"name": "label", "expr": `name + "!"`}}, "filter": "id > 2"}, f.admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}

	res := exec("SELECT id, name FROM widget ORDER BY id", 4)[0]
	note, _ := res["transform"].(map[string]any)
	rows, _ := res["rows"].([]any)
	if note == nil || note["applied"] != true || note["total"] != float64(4) || note["kept"] != float64(2) || res["more"] != true || len(rows) != 2 {
		t.Fatalf("AC2: %v", res)
	}
	if rows[0].([]any)[0] != float64(3) || rows[1].([]any)[0] != float64(4) {
		t.Fatalf("AC2: the LIMIT was filled up from past it: %v", rows)
	}

	for _, sql := range others {
		if after := raw(sql); after != before[sql] || strings.Contains(after, `"transform"`) {
			t.Fatalf("AC4 %s:\nbefore %s\nafter  %s", sql, before[sql], after)
		}
	}
}

// Spec P5, US-P5.3.3/AC2: a transform whose CEL cost may run over the limit is
// refused with 400, and nothing is saved.
func TestTransformCost(t *testing.T) {
	f := newDBFixture(t, 0)
	for _, b := range []map[string]any{
		{"columns": []map[string]any{{"name": "pairs", "expr": "tags.map(x, tags.map(y, x + y)).size()"}}},
		{"filter": "tags.exists(x, tags.exists(y, x == y))"},
	} {
		b["connection"], b["schema"], b["table"] = f.connID, "main", "widget"
		if w := f.e.request("POST", "/api/db/transforms", b, f.admin, nil); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "over the limit") {
			t.Errorf("%v: %d %s", b, w.Code, w.Body)
		}
	}
	w := f.e.request("GET", "/api/db/transforms?connection="+f.connID, nil, f.admin, nil)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("saved anyway: %d %s", w.Code, w.Body)
	}
}

// Spec P5, US-P5.3.3/AC3: each exec a transform shapes is audited with the
// transform's id and the version that ran; one it doesn't shape is not.
func TestTransformAudit(t *testing.T) {
	f := newDBFixture(t, 0)
	save := func(filter string) string {
		t.Helper()
		w := f.e.request("POST", "/api/db/transforms", map[string]any{"connection": f.connID, "schema": "main", "table": "widget", "filter": filter}, f.admin, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("save %s: %d %s", filter, w.Code, w.Body)
		}
		return decode(t, w)["id"].(string)
	}
	if w := f.call(t, f.member, "open", map[string]any{"connection": f.connID}); w.Code != http.StatusOK {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	exec := func(sql string) {
		t.Helper()
		if w := f.call(t, f.member, "exec", map[string]any{"connection": f.connID, "session": "tab-1", "sql": sql, "limit": 100}); w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", sql, w.Code, w.Body)
		}
	}
	id := save("id > 1")
	exec("SELECT id FROM widget")
	save("id > 2")
	exec("SELECT id, name FROM widget")
	exec("SELECT 1")

	w := f.e.request("GET", "/api/audit?api=API-DB-EXEC", nil, f.admin, nil)
	body := w.Body.String()
	if w.Code != http.StatusOK || strings.Count(body, "transforms: ") != 2 ||
		!strings.Contains(body, "transforms: "+id+" v1") || !strings.Contains(body, "transforms: "+id+" v2") {
		t.Fatalf("audit: %d %s", w.Code, body)
	}
}
