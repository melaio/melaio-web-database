// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/config"
	"github.com/melaio/melaio-web-db/internal/store"
)

type dbFixture struct {
	e             *env
	admin, member *session
	connID        string
	roleID        string
	root          string
}

// seedDB creates the shop SQLite file with a widget table, the connection
// with a read-only and a writable profile, and the role that grants every
// function the way US-DBS1.3.2 maps it.
func seedDB(t *testing.T, e *env, root string) (admin *session, connID, roleID string) {
	t.Helper()
	e.seedAdmin()
	admin = e.loginOK("admin@example.com", goodPassword)

	file := filepath.Join(root, "shop.db")
	db, err := sql.Open("sqlite3", file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE widget (id INTEGER PRIMARY KEY, name TEXT NOT NULL);
INSERT INTO widget (name) VALUES ('alpha'), ('beta'), ('gamma'), ('delta'), ('epsilon')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	conn := createConnection(t, e, admin, map[string]any{
		"name": "shop", "driver": "sqlite", "database": file,
		"profiles": []map[string]any{
			{"name": "ro", "user": "shop_ro", "readOnly": true},
			{"name": "rw", "user": "shop_rw"},
		},
	})
	connID = conn["id"].(string)
	role := makeRole(t, e, admin, "all",
		roleGrant(connID, []string{"*"}, []string{"browse", "query", "export", "monitor", "compare", "dump"}, "ro"),
		roleGrant(connID, []string{"*"}, []string{"write", "ddl", "import", "dataops", "terminate"}, "rw"),
	)
	return admin, connID, role["id"].(string)
}

func newDBFixture(t *testing.T, maxRows int) *dbFixture {
	t.Helper()
	root := t.TempDir()
	e := newEnv(t, &config.Config{MasterKey: bytes.Repeat([]byte{7}, 32), SQLiteRoot: root, MaxRows: maxRows})
	admin, connID, roleID := seedDB(t, e, root)
	member := e.inviteAndAccept(admin, "member@example.com")
	assignRole(t, e, admin, roleID, member)
	return &dbFixture{e: e, admin: admin, member: member, connID: connID, roleID: roleID, root: root}
}

func assignRole(t *testing.T, e *env, admin *session, roleID string, s *session) {
	t.Helper()
	w := e.request("POST", "/api/roles/"+roleID+"/assignments", map[string]string{"userId": s.user["id"].(string)}, admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("assign: %d %s", w.Code, w.Body)
	}
}

func (f *dbFixture) invite(t *testing.T, email string) *session {
	t.Helper()
	s := f.e.inviteAndAccept(f.admin, email)
	assignRole(t, f.e, f.admin, f.roleID, s)
	return s
}

func (f *dbFixture) call(t *testing.T, s *session, action string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return f.e.request("POST", "/api/db/"+action, body, s, nil)
}

func TestDBActionsSQLite(t *testing.T) {
	f := newDBFixture(t, 0)
	c := f.connID
	for _, tc := range []struct {
		action string
		body   map[string]any
	}{
		{"open", map[string]any{"connection": c}},
		{"databases", map[string]any{"connection": c}},
		{"tree", map[string]any{"connection": c, "database": "main"}},
		{"table", map[string]any{"connection": c, "schema": "main", "name": "widget"}},
		{"rows", map[string]any{"connection": c, "schema": "main", "table": "widget", "limit": 50}},
		{"count", map[string]any{"connection": c, "schema": "main", "table": "widget"}},
		{"distinct", map[string]any{"connection": c, "schema": "main", "table": "widget", "col": "name"}},
		{"search-data", map[string]any{"connection": c, "schema": "main", "term": "alpha"}},
		{"objects", map[string]any{"connection": c, "schema": "main"}},
		{"classify", map[string]any{"connection": c, "sql": "SELECT 1"}},
		{"exec", map[string]any{"connection": c, "session": "tab-1", "sql": "SELECT 1"}},
		{"history", map[string]any{"connection": c, "limit": 10}},
		{"col-rules", map[string]any{}},
		{"open-ids", map[string]any{}},
	} {
		if w := f.call(t, f.member, tc.action, tc.body); w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", tc.action, w.Code, w.Body)
		}
	}

	edit := map[string]any{"connection": c, "schema": "main", "table": "widget",
		"edits": []map[string]any{{"op": "update", "key": map[string]any{"id": 1}, "values": map[string]any{"name": "ALPHA"}}}}
	if w := f.call(t, f.member, "plan-edits", edit); w.Code != http.StatusOK {
		t.Fatalf("plan-edits: %d %s", w.Code, w.Body)
	}
	if w := f.call(t, f.member, "apply", edit); w.Code != http.StatusOK {
		t.Fatalf("apply: %d %s", w.Code, w.Body)
	}
	if w := f.call(t, f.member, "preview-dml", map[string]any{"connection": c, "session": "tab-dml", "sql": "UPDATE widget SET name = 'x' WHERE id = 2"}); w.Code != http.StatusOK {
		t.Fatalf("preview-dml: %d %s", w.Code, w.Body)
	}
	if w := f.call(t, f.member, "end-session", map[string]any{"connection": c, "session": "tab-1"}); w.Code != http.StatusOK {
		t.Fatalf("end-session: %d %s", w.Code, w.Body)
	}
	if w := f.call(t, f.member, "close", map[string]any{"connection": c}); w.Code != http.StatusOK {
		t.Fatalf("close: %d %s", w.Code, w.Body)
	}

	// PostgreSQL-only views answer 400 on SQLite, not a missing route.
	for _, action := range []string{"activity", "locks", "dashboard", "top-tables", "terminate"} {
		if w := f.call(t, f.member, action, map[string]any{"connection": c, "database": "main", "pid": 0}); w.Code != http.StatusBadRequest {
			t.Errorf("%s on SQLite: %d %s", action, w.Code, w.Body)
		}
	}
}

func TestDBHistoryFromAudit(t *testing.T) {
	f := newDBFixture(t, 0)
	c := f.connID
	if w := f.call(t, f.member, "exec", map[string]any{"connection": c, "session": "h", "sql": "SELECT name FROM widget"}); w.Code != http.StatusOK {
		t.Fatalf("select: %d %s", w.Code, w.Body)
	}
	if w := f.call(t, f.member, "exec", map[string]any{"connection": c, "session": "h", "sql": "UPDATE widget SET name = 'beta2' WHERE id = 2"}); w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
	w := f.call(t, f.member, "history", map[string]any{"connection": c, "limit": 10})
	if w.Code != http.StatusOK {
		t.Fatalf("history: %d %s", w.Code, w.Body)
	}
	var entries []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) < 2 {
		t.Fatalf("history has %d entries: %s", len(entries), w.Body)
	}
	if sql, _ := entries[0]["sql"].(string); !strings.Contains(sql, "UPDATE") {
		t.Fatalf("newest history entry is %q", sql)
	}
	other := f.invite(t, "other@example.com")
	w = f.call(t, other, "history", map[string]any{"connection": c, "limit": 10})
	var theirs []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &theirs); err != nil {
		t.Fatal(err)
	}
	if len(theirs) != 0 {
		t.Fatalf("another user sees this user's history: %v", theirs)
	}
}

func TestDBSessionOwnership(t *testing.T) {
	f := newDBFixture(t, 0)
	other := f.invite(t, "other@example.com")
	c := f.connID
	if w := f.call(t, f.member, "exec", map[string]any{"connection": c, "session": "shared", "sql": "SELECT 1"}); w.Code != http.StatusOK {
		t.Fatalf("owner: %d %s", w.Code, w.Body)
	}
	if w := f.call(t, other, "exec", map[string]any{"connection": c, "session": "shared", "sql": "SELECT 1"}); w.Code != http.StatusNotFound {
		t.Fatalf("another user's session id: %d %s", w.Code, w.Body)
	}
	if w := f.call(t, other, "exec", map[string]any{"connection": c, "session": "other-tab", "sql": "SELECT 1"}); w.Code != http.StatusOK {
		t.Fatalf("own session id: %d %s", w.Code, w.Body)
	}
	if w := f.call(t, other, "end-session", map[string]any{"connection": c, "session": "shared"}); w.Code != http.StatusNotFound {
		t.Fatalf("another user's end-session: %d %s", w.Code, w.Body)
	}
}

func TestDBMaxRowsTruncated(t *testing.T) {
	f := newDBFixture(t, 2)
	c := f.connID
	w := f.call(t, f.member, "rows", map[string]any{"connection": c, "schema": "main", "table": "widget", "limit": 100})
	if w.Code != http.StatusOK {
		t.Fatalf("rows: %d %s", w.Code, w.Body)
	}
	var res map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	rows, _ := res["rows"].([]any)
	if len(rows) != 2 || res["truncated"] != true {
		t.Fatalf("rows = %d, truncated = %v", len(rows), res["truncated"])
	}
	w = f.call(t, f.member, "exec", map[string]any{"connection": c, "session": "m", "sql": "SELECT * FROM widget", "limit": 100})
	if w.Code != http.StatusOK {
		t.Fatalf("exec: %d %s", w.Code, w.Body)
	}
	var results []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("exec returned %d results", len(results))
	}
	rows, _ = results[0]["rows"].([]any)
	if len(rows) != 2 || results[0]["truncated"] != true {
		t.Fatalf("exec rows = %d, truncated = %v", len(rows), results[0]["truncated"])
	}
}

func TestDBColRules(t *testing.T) {
	f := newDBFixture(t, 0)
	w := f.call(t, f.member, "col-rules", map[string]any{"rules": []map[string]any{
		{"pattern": "secret*", "place": "hide"},
		{"pattern": " ", "place": "hide"},
	}})
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	var rules []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &rules); err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 || rules[0]["pattern"] != "secret*" || rules[0]["place"] != "hide" {
		t.Fatalf("saved rules: %v", rules)
	}
	w = f.call(t, f.member, "col-rules", map[string]any{})
	if err := json.Unmarshal(w.Body.Bytes(), &rules); err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 {
		t.Fatalf("read rules: %v", rules)
	}
	if w := f.call(t, f.member, "col-rules", map[string]any{"rules": []map[string]any{{"pattern": "x", "place": "middle"}}}); w.Code != http.StatusBadRequest {
		t.Fatalf("bad place: %d %s", w.Code, w.Body)
	}
	if w := f.call(t, f.member, "col-rules", map[string]any{"rules": []map[string]any{{"pattern": "id", "place": "pin"}}}); w.Code != http.StatusOK {
		t.Fatalf("pin: %d %s", w.Code, w.Body)
	}
	other := f.invite(t, "other@example.com")
	w = f.call(t, other, "col-rules", map[string]any{})
	if got := strings.TrimSpace(w.Body.String()); got != "null" {
		t.Fatalf("another user's rules: %s", got)
	}
}

func TestDBExecProfileChoice(t *testing.T) {
	f := newDBFixture(t, 0)
	c := f.connID
	if w := f.call(t, f.member, "exec", map[string]any{"connection": c, "session": "p", "sql": "SELECT name FROM widget"}); w.Code != http.StatusOK {
		t.Fatalf("select: %d %s", w.Code, w.Body)
	}
	if w := f.call(t, f.member, "exec", map[string]any{"connection": c, "session": "p", "sql": "UPDATE widget SET name = 'z' WHERE id = 3"}); w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
	profiles := auditProfiles(t, f.e.st, "API-DB-EXEC")
	if len(profiles) < 2 || profiles[0] != "rw" || profiles[1] != "ro" {
		t.Fatalf("profiles = %v, want rw then ro", profiles)
	}
}

func auditProfiles(t *testing.T, st *store.Store, apiID string) []string {
	t.Helper()
	rows, err := st.DB.Query(st.Rebind(`SELECT profile FROM audit WHERE api_id = ? AND result = 'ok' ORDER BY ts DESC`), apiID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func TestDBExecCancelled(t *testing.T) {
	f := newDBFixture(t, 0)
	body, err := json.Marshal(map[string]any{
		"connection": f.connID, "session": "cancel",
		"sql": "WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM c) SELECT count(*) FROM c",
	})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/db/exec", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(f.member.cookie)
	r.Header.Set(CSRFHeader, f.member.csrf)
	ctx, cancel := context.WithCancel(context.Background())
	r = r.WithContext(ctx)
	w := httptest.NewRecorder()
	start := time.Now()
	done := make(chan struct{})
	go func() {
		f.e.srv.ServeHTTP(w, r)
		close(done)
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the query kept running after the request was cancelled")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("the request took %s", elapsed)
	}
	if !strings.Contains(strings.ToLower(w.Body.String()), "cancel") {
		t.Fatalf("body: %s", w.Body)
	}
}

// TestDBActionsPostgres runs every action against a real PostgreSQL, with a
// scratch table for the grid and the monitor views (AC2).
func TestDBActionsPostgres(t *testing.T) {
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	port := 5432
	if p := u.Port(); p != "" {
		if port, err = strconv.Atoi(p); err != nil {
			t.Fatal(err)
		}
	}
	dbname := strings.TrimPrefix(u.Path, "/")
	if dbname == "" {
		dbname = "postgres"
	}
	var user, password string
	if u.User != nil {
		user = u.User.Username()
		password, _ = u.User.Password()
	}

	e := newEnv(t, &config.Config{MasterKey: bytes.Repeat([]byte{8}, 32), SQLiteRoot: t.TempDir()})
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	conn := createConnection(t, e, admin, map[string]any{
		"name": "pg", "driver": "postgres", "host": u.Hostname(), "port": port,
		"database": dbname, "params": u.RawQuery,
		"profiles": []map[string]any{
			{"name": "ro", "user": user, "secret": password, "readOnly": true},
			{"name": "rw", "user": user, "secret": password},
		},
	})
	c := conn["id"].(string)
	role := makeRole(t, e, admin, "all",
		roleGrant(c, []string{"*"}, []string{"browse", "query", "export", "monitor", "compare", "dump"}, "ro"),
		roleGrant(c, []string{"*"}, []string{"write", "ddl", "import", "dataops", "terminate"}, "rw"),
	)
	member := e.inviteAndAccept(admin, "member@example.com")
	assignRole(t, e, admin, role["id"].(string), member)

	call := func(action string, body any) *httptest.ResponseRecorder {
		return e.request("POST", "/api/db/"+action, body, member, nil)
	}
	check := func(action string, body any) {
		if w := call(action, body); w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", action, w.Code, w.Body)
		}
	}

	check("open", map[string]any{"connection": c})
	check("databases", map[string]any{"connection": c})
	check("tree", map[string]any{"connection": c, "database": dbname})
	if w := call("exec", map[string]any{"connection": c, "session": "pg", "database": dbname,
		"sql": "DROP TABLE IF EXISTS public.dbs_smoke; CREATE TABLE public.dbs_smoke (id int primary key, name text); INSERT INTO public.dbs_smoke VALUES (1, 'a'), (2, 'b');"}); w.Code != http.StatusOK {
		t.Fatalf("seed: %d %s", w.Code, w.Body)
	}
	check("table", map[string]any{"connection": c, "database": dbname, "schema": "public", "name": "dbs_smoke"})
	check("rows", map[string]any{"connection": c, "database": dbname, "schema": "public", "table": "dbs_smoke", "limit": 10})
	check("count", map[string]any{"connection": c, "database": dbname, "schema": "public", "table": "dbs_smoke"})
	check("distinct", map[string]any{"connection": c, "database": dbname, "schema": "public", "table": "dbs_smoke", "col": "name"})
	check("search-data", map[string]any{"connection": c, "database": dbname, "schema": "public", "term": "a"})
	check("objects", map[string]any{"connection": c, "database": dbname, "schema": "public"})
	check("classify", map[string]any{"connection": c, "sql": "SELECT 1"})
	check("exec", map[string]any{"connection": c, "session": "pg2", "database": dbname, "sql": "SELECT 1"})
	edit := map[string]any{"connection": c, "database": dbname, "schema": "public", "table": "dbs_smoke",
		"edits": []map[string]any{{"op": "update", "key": map[string]any{"id": 1}, "values": map[string]any{"name": "z"}}}}
	check("plan-edits", edit)
	check("apply", edit)
	check("preview-dml", map[string]any{"connection": c, "session": "pg2", "database": dbname, "sql": "UPDATE dbs_smoke SET name = 'c' WHERE id = 2"})
	check("history", map[string]any{"connection": c, "limit": 10})
	check("col-rules", map[string]any{"rules": []any{}})
	check("activity", map[string]any{"connection": c, "database": dbname})
	check("locks", map[string]any{"connection": c, "database": dbname})
	check("dashboard", map[string]any{"connection": c, "database": dbname})
	check("top-tables", map[string]any{"connection": c, "database": dbname})

	other, err := sql.Open("pgx", raw)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	var pid int64
	if err := other.QueryRow("SELECT pg_backend_pid()").Scan(&pid); err != nil {
		t.Fatal(err)
	}
	check("terminate", map[string]any{"connection": c, "database": dbname, "pid": pid})
	check("end-session", map[string]any{"connection": c, "session": "pg2"})
	check("open-ids", map[string]any{})
	check("close", map[string]any{"connection": c})
}
