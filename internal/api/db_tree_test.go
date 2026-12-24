// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/dbc"
)

// treeSQL runs a fixture's statements on the database itself, not through the API.
func treeSQL(t *testing.T, spec dbc.Spec, script string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	db, err := dbc.Open(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	res, err := db.Exec(ctx, "fixture", "", script, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Error != "" {
			t.Fatalf("%s: %s", r.Statement, r.Error)
		}
	}
}

// treeSpec is the disposable server of DBS1_TEST_<DRIVER> (see TestDBDriverSmoke).
func treeSpec(t *testing.T, driver, env string) dbc.Spec {
	t.Helper()
	addr := os.Getenv("DBS1_TEST_" + env)
	if addr == "" {
		t.Skipf("DBS1_TEST_%s is not set", env)
	}
	host, port := smokeAddr(t, addr)
	return dbc.Spec{
		Driver: driver, Host: host, Port: port,
		User:     os.Getenv("DBS1_TEST_" + env + "_USER"),
		Password: os.Getenv("DBS1_TEST_" + env + "_PASSWORD"),
		Database: os.Getenv("DBS1_TEST_" + env + "_DATABASE"),
	}
}

// treeOf calls API-DB-TREE as a member who may browse and gives the answer as it was sent.
func treeOf(t *testing.T, root string, s dbc.Spec) []byte {
	t.Helper()
	e, member, c := smokeFixture(t, root, s.Driver, s.Host, s.Port, s.Database, s.User, s.Password, s.Params)
	w := e.request("POST", "/api/db/tree", map[string]any{"connection": c}, member, nil)
	if w.Code != 200 {
		t.Fatalf("tree: %d %s", w.Code, w.Body)
	}
	return w.Body.Bytes()
}

// schemaJSON is one schema of a tree, as it was sent: the server may hold others.
func schemaJSON(t *testing.T, tree []byte, name string) string {
	t.Helper()
	var list []json.RawMessage
	if err := json.Unmarshal(tree, &list); err != nil {
		t.Fatal(err)
	}
	for _, raw := range list {
		var s struct{ Name string }
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatal(err)
		}
		if s.Name == name {
			return string(raw)
		}
	}
	t.Fatalf("no schema %s in %s", name, tree)
	return ""
}

// US-P6.1.1 AC1, AC2: the whole schema is compared, so a type on a plain table
// or view fails it, and so does any partition (a plain one, one that is itself
// partitioned and its own partition, a foreign one).
func TestDBTreeTypesPostgres(t *testing.T) {
	spec := treeSpec(t, dbc.Postgres, "POSTGRES")
	name := fmt.Sprintf("tree_%d", time.Now().UnixNano())
	script := func(s string) string { return strings.ReplaceAll(s, "{s}", name) }
	t.Cleanup(func() {
		treeSQL(t, spec, script(`DROP SCHEMA IF EXISTS {s} CASCADE; DROP FOREIGN DATA WRAPPER IF EXISTS {s}_fdw CASCADE`))
	})
	treeSQL(t, spec, script(`CREATE SCHEMA {s};
CREATE FOREIGN DATA WRAPPER {s}_fdw;
CREATE SERVER {s}_srv FOREIGN DATA WRAPPER {s}_fdw;
CREATE TABLE {s}.plain_table (id integer PRIMARY KEY);
CREATE VIEW {s}.plain_view AS SELECT id FROM {s}.plain_table;
CREATE MATERIALIZED VIEW {s}.sales_mv AS SELECT id FROM {s}.plain_table;
CREATE FOREIGN TABLE {s}.remote_items (id integer) SERVER {s}_srv;
CREATE TABLE {s}.events (id integer, year integer) PARTITION BY RANGE (year);
CREATE TABLE {s}.events_2025 PARTITION OF {s}.events FOR VALUES FROM (2025) TO (2026);
CREATE TABLE {s}.events_2026 PARTITION OF {s}.events FOR VALUES FROM (2026) TO (2027) PARTITION BY RANGE (id);
CREATE TABLE {s}.events_2026_a PARTITION OF {s}.events_2026 FOR VALUES FROM (0) TO (1000);
CREATE FOREIGN TABLE {s}.events_2027 PARTITION OF {s}.events FOR VALUES FROM (2027) TO (2028) SERVER {s}_srv`))

	want := script(`{"name":"{s}","objects":[` +
		`{"name":"events","kind":"table","type":"partitioned"},` +
		`{"name":"plain_table","kind":"table"},` +
		`{"name":"plain_view","kind":"view"},` +
		`{"name":"remote_items","kind":"table","type":"foreign"},` +
		`{"name":"sales_mv","kind":"view","type":"matview"}]}`)
	if got := schemaJSON(t, treeOf(t, t.TempDir(), spec), name); got != want {
		t.Errorf("tree:\n got %s\nwant %s", got, want)
	}
}

// US-P6.1.1 AC3: the JSON API-DB-TREE sent before objects had a type. MySQL's
// own partitioned tables have none either.
func TestDBTreeUnchangedMySQL(t *testing.T) {
	spec := treeSpec(t, dbc.MySQL, "MYSQL")
	name := fmt.Sprintf("tree_%d", time.Now().UnixNano())
	script := func(s string) string { return strings.ReplaceAll(s, "{s}", name) }
	t.Cleanup(func() { treeSQL(t, spec, script(`DROP DATABASE IF EXISTS {s}`)) })
	treeSQL(t, spec, script(`CREATE DATABASE {s};
CREATE TABLE {s}.orders (id integer PRIMARY KEY);
CREATE TABLE {s}.orders_by_year (id integer, year integer) PARTITION BY RANGE (year) (PARTITION p2025 VALUES LESS THAN (2026), PARTITION p2026 VALUES LESS THAN (2027));
CREATE VIEW {s}.orders_view AS SELECT id FROM {s}.orders`))

	in := spec
	in.Database = name
	want := script(`{"name":"{s}","current":true,"objects":[` +
		`{"name":"orders","kind":"table"},` +
		`{"name":"orders_by_year","kind":"table"},` +
		`{"name":"orders_view","kind":"view"}]}`)
	if got := schemaJSON(t, treeOf(t, t.TempDir(), in), name); got != want {
		t.Errorf("tree:\n got %s\nwant %s", got, want)
	}
}

// US-P6.1.1 AC3: as for MySQL, the whole answer.
func TestDBTreeUnchangedSQLite(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "tree.db")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	spec := dbc.Spec{Driver: dbc.SQLite, Database: file}
	treeSQL(t, spec, `CREATE TABLE orders (id INTEGER PRIMARY KEY AUTOINCREMENT);
CREATE VIEW orders_view AS SELECT id FROM orders;
CREATE TABLE users (id INTEGER PRIMARY KEY)`)

	want := `[{"name":"main","current":true,"objects":[` +
		`{"name":"orders","kind":"table"},` +
		`{"name":"orders_view","kind":"view"},` +
		`{"name":"users","kind":"table"}]}]`
	if got := strings.TrimSpace(string(treeOf(t, root, spec))); got != want {
		t.Errorf("tree:\n got %s\nwant %s", got, want)
	}
}
