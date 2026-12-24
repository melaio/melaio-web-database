// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/config"
	"github.com/melaio/melaio-web-db/internal/dbc"
)

// US-P6.1.5 AC1: refreshing a materialized view takes write, not ddl, and a
// read-only profile refuses it even with write granted.
func TestDBRefreshMatviewPostgres(t *testing.T) {
	spec := treeSpec(t, dbc.Postgres, "POSTGRES")
	name := fmt.Sprintf("mv_%d", time.Now().UnixNano())
	script := func(s string) string { return strings.ReplaceAll(s, "{s}", name) }
	t.Cleanup(func() { treeSQL(t, spec, script(`DROP SCHEMA IF EXISTS {s} CASCADE`)) })
	treeSQL(t, spec, script(`CREATE SCHEMA {s};
CREATE TABLE {s}.sales (id integer);
INSERT INTO {s}.sales VALUES (1);
CREATE MATERIALIZED VIEW {s}.sales_mv AS SELECT id FROM {s}.sales;
INSERT INTO {s}.sales VALUES (2)`))

	e := newEnv(t, &config.Config{MasterKey: bytes.Repeat([]byte{9}, 32), SQLiteRoot: t.TempDir()})
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	c := createConnection(t, e, admin, map[string]any{
		"name": "matviews", "driver": spec.Driver, "host": spec.Host, "port": spec.Port, "database": spec.Database,
		"profiles": []map[string]any{
			{"name": "ro", "user": spec.User, "secret": spec.Password, "readOnly": true},
			{"name": "rw", "user": spec.User, "secret": spec.Password},
		},
	})["id"].(string)
	member := func(profile string) *session {
		role := makeRole(t, e, admin, profile, roleGrant(c, []string{"*"}, []string{"browse", "query", "write"}, profile))
		s := e.inviteAndAccept(admin, profile+"@example.com")
		assignRole(t, e, admin, role["id"].(string), s)
		return s
	}
	reader, writer := member("ro"), member("rw")
	refresh := map[string]any{"connection": c, "session": "matview", "database": spec.Database, "sql": script(`REFRESH MATERIALIZED VIEW "{s}"."sales_mv";`)}
	rows := func() string {
		t.Helper()
		w := e.request("POST", "/api/db/rows", map[string]any{"connection": c, "schema": name, "table": "sales_mv", "limit": 10}, writer, nil)
		var data struct{ Rows [][]any }
		if err := json.Unmarshal(w.Body.Bytes(), &data); w.Code != 200 || err != nil {
			t.Fatalf("rows: %d %s", w.Code, w.Body)
		}
		return fmt.Sprint(data.Rows)
	}

	w := e.request("POST", "/api/db/exec", refresh, reader, nil)
	if got := strings.TrimSpace(w.Body.String()); w.Code != 403 || got != `{"error":"forbidden","function":"write"}` {
		t.Errorf("read-only profile: %d %s", w.Code, got)
	}
	if got := rows(); got != "[[1]]" {
		t.Errorf("rows after the refusal: %s", got)
	}
	w = e.request("POST", "/api/db/exec", refresh, writer, nil)
	var res []struct{ Error string }
	if err := json.Unmarshal(w.Body.Bytes(), &res); w.Code != 200 || err != nil || len(res) != 1 || res[0].Error != "" {
		t.Fatalf("refresh with write: %d %s", w.Code, w.Body)
	}
	if got := rows(); got != "[[1] [2]]" {
		t.Errorf("rows after the refresh: %s", got)
	}
}

// US-P6.1.5 AC2, AC3: API-DB-TABLE tells a foreign table, a partition too, so the
// grid is read only; a plain table and view have no type.
func TestDBTableTypesPostgres(t *testing.T) {
	spec := treeSpec(t, dbc.Postgres, "POSTGRES")
	name := fmt.Sprintf("types_%d", time.Now().UnixNano())
	script := func(s string) string { return strings.ReplaceAll(s, "{s}", name) }
	t.Cleanup(func() {
		treeSQL(t, spec, script(`DROP SCHEMA IF EXISTS {s} CASCADE; DROP FOREIGN DATA WRAPPER IF EXISTS {s}_fdw CASCADE`))
	})
	treeSQL(t, spec, script(`CREATE SCHEMA {s};
CREATE FOREIGN DATA WRAPPER {s}_fdw;
CREATE SERVER {s}_srv FOREIGN DATA WRAPPER {s}_fdw;
CREATE TABLE {s}.plain_table (id integer);
CREATE VIEW {s}.plain_view AS SELECT id FROM {s}.plain_table;
CREATE MATERIALIZED VIEW {s}.sales_mv AS SELECT id FROM {s}.plain_table;
CREATE FOREIGN TABLE {s}.remote_items (id integer) SERVER {s}_srv;
CREATE TABLE {s}.events (id integer) PARTITION BY RANGE (id);
CREATE FOREIGN TABLE {s}.events_far PARTITION OF {s}.events FOR VALUES FROM (0) TO (10) SERVER {s}_srv`))

	e, member, c := smokeFixture(t, t.TempDir(), spec.Driver, spec.Host, spec.Port, spec.Database, spec.User, spec.Password, spec.Params)
	for table, want := range map[string]string{
		"plain_table":  `"table" null`,
		"plain_view":   `"view" null`,
		"sales_mv":     `"view" "matview"`,
		"remote_items": `"table" "foreign"`,
		"events":       `"table" "partitioned"`,
		"events_far":   `"table" "foreign"`,
	} {
		w := e.request("POST", "/api/db/table", map[string]any{"connection": c, "schema": name, "name": table}, member, nil)
		var info map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &info); w.Code != 200 || err != nil {
			t.Fatalf("%s: %d %s", table, w.Code, w.Body)
		}
		typ := "null" // not sent
		if raw, ok := info["type"]; ok {
			typ = string(raw)
		}
		if got := string(info["kind"]) + " " + typ; got != want {
			t.Errorf("%s: got %s, want %s", table, got, want)
		}
	}
}
