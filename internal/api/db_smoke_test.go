// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"database/sql"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/melaio/melaio-web-db/internal/config"
)

// TestDBDriverSmoke opens each engine and runs the SQL-backed actions.
// SQLite always runs; the others need DBS1_TEST_<DRIVER>=host:port (and its
// _USER, _PASSWORD, _DATABASE), the same variables as internal/conn's
// drivers test. Redis, Elasticsearch and S3 have no SQL tree, grid or editor:
// their own browsers come with US-DBS1.4.2, so Tree is empty and Rows/Exec
// answer 400.
func TestDBDriverSmoke(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		root := t.TempDir()
		file := filepath.Join(root, "smoke.db")
		db, err := sql.Open("sqlite3", file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`CREATE TABLE smoke (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO smoke (name) VALUES ('a')`); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		e, member, c := smokeFixture(t, root, "sqlite", "", 0, file, "", "", "")
		smokeActions(t, e, member, c, file, "main", "smoke", "SELECT 1")
	})

	for _, tc := range []struct {
		name, env, driver, schema, table, sqlText string
	}{
		{"postgres", "POSTGRES", "postgres", "pg_catalog", "pg_class", "SELECT 1"},
		{"mysql", "MYSQL", "mysql", "information_schema", "tables", "SELECT 1"},
		{"clickhouse", "CLICKHOUSE", "clickhouse", "system", "tables", "SELECT 1"},
		{"mongodb", "MONGODB", "mongodb", "test", "smoke", "db.runCommand({ping: 1})"},
		{"redis", "REDIS", "redis", "", "", "PING"},
		{"elasticsearch", "ELASTICSEARCH", "elasticsearch", "", "", "GET /"},
		{"s3", "S3", "s3", "", "", "GET /"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr := os.Getenv("DBS1_TEST_" + tc.env)
			if addr == "" {
				t.Skipf("DBS1_TEST_%s is not set", tc.env)
			}
			host, port := smokeAddr(t, addr)
			params := ""
			if tc.driver == "s3" {
				if r := os.Getenv("DBS1_TEST_S3_REGION"); r != "" {
					params = "region=" + r
				}
			}
			e, member, c := smokeFixture(t, t.TempDir(), tc.driver, host, port,
				os.Getenv("DBS1_TEST_"+tc.env+"_DATABASE"),
				os.Getenv("DBS1_TEST_"+tc.env+"_USER"),
				os.Getenv("DBS1_TEST_"+tc.env+"_PASSWORD"), params)
			smokeActions(t, e, member, c, os.Getenv("DBS1_TEST_"+tc.env+"_DATABASE"), tc.schema, tc.table, tc.sqlText)
		})
	}
}

func smokeFixture(t *testing.T, root, driver, host string, port int, database, user, secret, params string) (*env, *session, string) {
	t.Helper()
	e := newEnv(t, &config.Config{MasterKey: bytes.Repeat([]byte{9}, 32), SQLiteRoot: root})
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	conn := createConnection(t, e, admin, map[string]any{
		"name": "smoke", "driver": driver, "host": host, "port": port, "database": database, "params": params,
		"profiles": []map[string]any{{"name": "rw", "user": user, "secret": secret}},
	})
	c := conn["id"].(string)
	role := makeRole(t, e, admin, "smoke", roleGrant(c, []string{"*"}, []string{"browse", "query", "monitor"}, "rw"))
	member := e.inviteAndAccept(admin, "member@example.com")
	assignRole(t, e, admin, role["id"].(string), member)
	return e, member, c
}

func smokeActions(t *testing.T, e *env, member *session, c, database, schema, table, sqlText string) {
	t.Helper()
	call := func(action string, body any) *httptest.ResponseRecorder {
		return e.request("POST", "/api/db/"+action, body, member, nil)
	}
	if w := call("open", map[string]any{"connection": c}); w.Code != 200 {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	if w := call("tree", map[string]any{"connection": c}); w.Code != 200 {
		t.Fatalf("tree: %d %s", w.Code, w.Body)
	}
	if table == "" {
		// No SQL grid on these engines; Rows/Exec must answer 400, not 404/403.
		if w := call("rows", map[string]any{"connection": c, "schema": schema, "table": "smoke"}); w.Code != 400 {
			t.Errorf("rows: %d %s", w.Code, w.Body)
		}
		if w := call("exec", map[string]any{"connection": c, "session": "smoke", "sql": sqlText}); w.Code != 400 {
			t.Errorf("exec: %d %s", w.Code, w.Body)
		}
		return
	}
	if w := call("exec", map[string]any{"connection": c, "session": "smoke", "sql": sqlText}); w.Code != 200 {
		t.Fatalf("exec: %d %s", w.Code, w.Body)
	}
	if w := call("rows", map[string]any{"connection": c, "database": database, "schema": schema, "table": table, "limit": 5}); w.Code != 200 {
		t.Fatalf("rows: %d %s", w.Code, w.Body)
	}
}

func smokeAddr(t *testing.T, addr string) (string, int) {
	t.Helper()
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("%q is not host:port: %v", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("%q: %v", addr, err)
	}
	return host, port
}
