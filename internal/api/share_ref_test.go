// SPDX-License-Identifier: Apache-2.0

package api

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// US-P4.3.1: a live ref link of a query whose SQL is locked and runs on the
// sharer's read-only profile (API-SHARE-CREATE kind "ref", API-SHARE-OPEN).

const refShareSQL = "SELECT id, name FROM widget ORDER BY id"

var (
	refRO = map[string]any{"name": "ro", "user": "ro_user", "readOnly": true}
	refRW = map[string]any{"name": "rw", "user": "rw_user"}
)

func refExecSQLite(t *testing.T, file, stmt string) {
	t.Helper()
	db, err := sql.Open("sqlite3", file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(stmt); err != nil {
		t.Fatal(err)
	}
}

// refConn makes a SQLite connection with a widget table of 3 rows and the
// given profiles, grants the member browse, query and share_public on it as
// profile, and turns sharing on. It gives the connection and its file.
func (f *shareFixture) refConn(t *testing.T, name, profile string, profiles ...map[string]any) (string, string) {
	t.Helper()
	file := filepath.Join(f.e.api.cfg.SQLiteRoot, name+".db") // under SQLITE_ROOT, as the server requires
	refExecSQLite(t, file, `CREATE TABLE widget (id INTEGER PRIMARY KEY, name TEXT NOT NULL);
INSERT INTO widget (name) VALUES ('alpha'), ('beta'), ('gamma')`)
	id := createConnection(t, f.e, f.admin, map[string]any{
		"name": name, "driver": "sqlite", "database": file, "profiles": profiles,
	})["id"].(string)
	f.giveRole(t, name+"-sharers", roleGrant(id, []string{"*"}, []string{"browse", "query", "share_public"}, profile))
	f.setSwitch(t, true)
	return id, file
}

// ref asks the member's API-SHARE-CREATE for a private ref link of query.
func (f *shareFixture) ref(conn, query string, confirmed bool) *httptest.ResponseRecorder {
	return f.e.request("POST", "/api/shares", map[string]any{
		"connection": conn, "kind": "ref", "public": false, "sql": query, "confirmed": confirmed,
	}, f.member, nil)
}

func (f *shareFixture) refCount(t *testing.T) int {
	t.Helper()
	return f.shareCount(t, "kind = 'ref'")
}

// AC1: no ref link is made until the sharer confirms the warning that whoever
// has the link runs the query with their permissions.
func TestShareRefConfirm(t *testing.T) {
	f := newShareFixture(t)
	conn, _ := f.refConn(t, "shop", "ro", refRO)

	w := f.ref(conn, refShareSQL, false)
	got := decode(t, w)
	warn, _ := got["warning"].(string)
	if w.Code != http.StatusBadRequest || got["reason"] != "confirm" {
		t.Fatalf("ref without confirming: %d %v, want 400 confirm", w.Code, got)
	}
	if !strings.Contains(warn, "Anyone with this link") || !strings.Contains(warn, "your permissions") {
		t.Fatalf("the warning: %q", warn)
	}
	if n := f.refCount(t); n != 0 {
		t.Fatalf("%d ref links made without confirming", n)
	}

	w = f.ref(conn, refShareSQL, true)
	if w.Code != http.StatusCreated {
		t.Fatalf("ref once confirmed: %d %s", w.Code, w.Body)
	}
	if got := decode(t, w); got["kind"] != "ref" || got["token"] == "" {
		t.Fatalf("made: %v", got)
	}
	if n := f.refCount(t); n != 1 {
		t.Fatalf("%d ref links, want 1", n)
	}
}

// AC2: where the sharer's grants give no read-only profile, no ref link is
// made and the answer says why.
func TestShareRefNeedsReadOnlyProfile(t *testing.T) {
	f := newShareFixture(t)
	rwOnly, _ := f.refConn(t, "rwonly", "rw", refRW)
	// A read-only profile is there, but the member's grant is the writable one.
	notGranted, _ := f.refConn(t, "notgranted", "rw", refRO, refRW)
	for _, conn := range []string{rwOnly, notGranted} {
		w := f.ref(conn, refShareSQL, true)
		got := decode(t, w)
		msg, _ := got["error"].(string)
		if w.Code != http.StatusBadRequest || got["reason"] != "no_read_only_profile" || !strings.Contains(msg, "read-only profile") {
			t.Fatalf("ref without a read-only profile: %d %v, want 400 no_read_only_profile and why", w.Code, got)
		}
	}
	if n := f.refCount(t); n != 0 {
		t.Fatalf("%d ref links made without a read-only profile", n)
	}

	ro, _ := f.refConn(t, "readonly", "ro", refRO)
	if w := f.ref(ro, refShareSQL, true); w.Code != http.StatusCreated {
		t.Fatalf("ref on a read-only profile: %d %s", w.Code, w.Body)
	}
}

// AC3: SQL with INSERT, UPDATE or DDL is refused.
func TestShareRefRefusesWrites(t *testing.T) {
	f := newShareFixture(t)
	conn, _ := f.refConn(t, "shop", "ro", refRO)
	for _, q := range []string{
		"INSERT INTO widget (name) VALUES ('x')",
		"UPDATE widget SET name = 'x'",
		"DELETE FROM widget",
		"CREATE TABLE other (id INTEGER)",
		"ALTER TABLE widget ADD COLUMN size INTEGER",
		"DROP TABLE widget",
		"SELECT id FROM widget; UPDATE widget SET name = 'x'",
	} {
		w := f.ref(conn, q, true)
		if got := decode(t, w); w.Code != http.StatusBadRequest || got["reason"] != "read_only" {
			t.Fatalf("%q: %d %v, want 400 read_only", q, w.Code, got)
		}
	}
	if n := f.refCount(t); n != 0 {
		t.Fatalf("%d ref links made of SQL that writes", n)
	}
}

// AC4: the page sends no SQL and gets none; another SQL sent to the open API
// is ignored and only the kept SQL, matching its hash, runs.
func TestShareRefRunsLockedSQL(t *testing.T) {
	f := newShareFixture(t)
	conn, file := f.refConn(t, "shop", "ro", refRO)
	w := f.ref(conn, refShareSQL, true)
	if w.Code != http.StatusCreated {
		t.Fatalf("make the ref: %d %s", w.Code, w.Body)
	}
	made := decode(t, w)
	sum := sha256.Sum256([]byte(refShareSQL))
	if made["hash"] != hex.EncodeToString(sum[:]) {
		t.Fatalf("hash %v, want the SQL's sha256", made["hash"])
	}
	token := made["token"].(string)

	// Another SQL in the query string and in a body: ignored.
	open := func() *httptest.ResponseRecorder {
		return f.e.request("GET", "/api/shares/"+token+"?sql=DELETE+FROM+widget&limit=1",
			map[string]any{"sql": "SELECT 'evil' AS id", "params": map[string]string{"id": "1"}}, f.admin, nil)
	}
	w = open()
	if w.Code != http.StatusOK {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	got := decode(t, w)
	if names := columnNames(got["columns"]); names != "id,name" {
		t.Fatalf("columns %s, want id,name", names)
	}
	if g := asJSON(t, got["rows"]); g != `[[1,"alpha"],[2,"beta"],[3,"gamma"]]` {
		t.Fatalf("rows %s, want the kept query's", g)
	}
	if _, has := got["sql"]; has {
		t.Fatalf("the page gets the SQL: %v", got)
	}
	ran := false
	for _, row := range auditRows(t, f.e, "API-SHARE-OPEN") {
		if strings.Contains(row.Statement, "evil") || strings.Contains(row.Statement, "DELETE") {
			t.Fatalf("the open ran what the request sent: %q", row.Statement)
		}
		ran = ran || strings.Contains(row.Statement, refShareSQL)
	}
	if !ran {
		t.Fatal("no API-SHARE-OPEN audit row has the kept SQL")
	}

	// Live: a row added since shows at the next open once the cached result
	// is past refCacheTTL (US-P4.3.2).
	refExecSQLite(t, file, `INSERT INTO widget (name) VALUES ('delta')`)
	f.e.api.refs.now = func() time.Time { return time.Now().Add(refCacheTTL) }
	if g := asJSON(t, decode(t, open())["rows"]); g != `[[1,"alpha"],[2,"beta"],[3,"gamma"],[4,"delta"]]` {
		t.Fatalf("rows after an insert %s", g)
	}

	// The kept SQL runs only while it matches its hash.
	if _, err := f.e.st.DB.Exec(`UPDATE db_share SET body = REPLACE(body, 'ORDER BY id', 'ORDER BY id DESC') WHERE kind = 'ref'`); err != nil {
		t.Fatal(err)
	}
	if w := open(); w.Code != http.StatusInternalServerError {
		t.Fatalf("open with the SQL changed behind its hash: %d %s, want 500", w.Code, w.Body)
	}
}
