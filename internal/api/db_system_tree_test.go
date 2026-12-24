// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/config"
	"github.com/melaio/melaio-web-db/internal/dbc"
)

// systemTrees is API-DB-TREE's answer as it was sent, with showSystem off and
// on, to a member who may browse databases only; took is how long the second took.
func systemTrees(t *testing.T, spec dbc.Spec, databases ...string) (off, on []byte, took time.Duration) {
	t.Helper()
	e := newEnv(t, &config.Config{MasterKey: bytes.Repeat([]byte{9}, 32), SQLiteRoot: t.TempDir()})
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	ids := map[bool]string{}
	var grants []map[string]any
	for _, show := range []bool{false, true} {
		ids[show] = createConnection(t, e, admin, map[string]any{
			"name": fmt.Sprint("system-", show), "driver": spec.Driver, "host": spec.Host, "port": spec.Port, "database": spec.Database, "showSystem": show,
			"profiles": []map[string]any{{"name": "rw", "user": spec.User, "secret": spec.Password}},
		})["id"].(string)
		grants = append(grants, roleGrant(ids[show], databases, []string{"browse"}, "rw"))
	}
	role := makeRole(t, e, admin, "browser", grants...)
	member := e.inviteAndAccept(admin, "member@example.com")
	assignRole(t, e, admin, role["id"].(string), member)
	read := func(show bool) []byte {
		w := e.request("POST", "/api/db/tree", map[string]any{"connection": ids[show]}, member, nil)
		if w.Code != 200 {
			t.Fatalf("tree, showSystem %v: %d %s", show, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	off = read(false)
	start := time.Now()
	on = read(true)
	return off, on, time.Since(start)
}

func schemasOf(t *testing.T, tree []byte) []dbc.Schema {
	t.Helper()
	var out []dbc.Schema
	if err := json.Unmarshal(tree, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// checkSystem: on is off, byte for byte, then the system schemas want, each marked and not empty.
func checkSystem(t *testing.T, off, on []byte, want ...string) {
	t.Helper()
	if bytes.Contains(off, []byte(`"system":`)) {
		t.Errorf("showSystem off: a schema is marked system: %s", off)
	}
	list := schemasOf(t, on)
	own := slices.IndexFunc(list, func(s dbc.Schema) bool { return s.System })
	if own < 0 {
		t.Fatalf("showSystem on: no system schema in %s", on)
	}
	users, err := json.Marshal(list[:own])
	if err != nil {
		t.Fatal(err)
	}
	if got := bytes.TrimSpace(off); !bytes.Equal(got, users) {
		t.Errorf("the other schemas:\n off %s\n  on %s", got, users)
	}
	var names []string
	for _, s := range list[own:] {
		names = append(names, s.Name)
		if !s.System || len(s.Objects) == 0 {
			t.Errorf("%s: system %v, %d objects", s.Name, s.System, len(s.Objects))
		}
	}
	if !slices.Equal(names, want) {
		t.Errorf("system schemas %v, want %v", names, want)
	}
}

// checkGranted: with only spec's database and system granted, the tree has those two.
func checkGranted(t *testing.T, spec dbc.Spec, system string) {
	t.Helper()
	_, on, _ := systemTrees(t, spec, spec.Database, system)
	var names []string
	for _, s := range schemasOf(t, on) {
		names = append(names, s.Name)
	}
	if want := []string{spec.Database, system}; !slices.Equal(names, want) {
		t.Errorf("granted %v: the tree has %v", want, names)
	}
}

// US-P6.2.2 AC1. A temporary table is held meanwhile, so the server has pg_temp_* and pg_toast_temp_*.
func TestDBTreeSystemPostgres(t *testing.T) {
	spec := treeSpec(t, dbc.Postgres, "POSTGRES")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	db, err := dbc.Open(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	res, err := db.Exec(ctx, "held", "", `CREATE TEMP TABLE held (note text); SELECT nspname FROM pg_namespace WHERE nspname ~ '^pg_(temp|toast_temp)_'`, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 || res[0].Error != "" || len(res[1].Rows) < 2 {
		t.Fatalf("no temporary schemas to leave out: %+v", res)
	}

	off, on, _ := systemTrees(t, spec, "*")
	checkSystem(t, off, on, "information_schema", "pg_catalog")
	for schema, object := range map[string]string{
		"information_schema": `{"name":"columns","kind":"view"}`,
		"pg_catalog":         `{"name":"pg_class","kind":"table"}`,
	} {
		if got := schemaJSON(t, on, schema); !strings.Contains(got, object) {
			t.Errorf("%s has no %s: %s", schema, object, got)
		}
	}
}

// US-P6.2.2 AC2.
func TestDBTreeSystemMySQL(t *testing.T) {
	spec := treeSpec(t, dbc.MySQL, "MYSQL")
	off, on, _ := systemTrees(t, spec, "*")
	checkSystem(t, off, on, "information_schema", "mysql", "performance_schema", "sys")
	checkGranted(t, spec, "mysql")
}

// US-P6.2.2 AC2.
func TestDBTreeSystemClickHouse(t *testing.T) {
	spec := treeSpec(t, dbc.ClickHouse, "CLICKHOUSE")
	off, on, _ := systemTrees(t, spec, "*")
	checkSystem(t, off, on, "INFORMATION_SCHEMA", "information_schema", "system")
	checkGranted(t, spec, "system")
}

// US-P6.2.2 AC4: the server's half of the 2 seconds, on a database of 1000
// tables; the other half, drawing them, is in web/scripts/e2e-schema-folders.mjs.
func TestDBTreeSystemFastPostgres(t *testing.T) {
	spec := treeSpec(t, dbc.Postgres, "POSTGRES")
	name := fmt.Sprintf("many_%d", time.Now().UnixNano())
	script := func(s string) string { return strings.ReplaceAll(s, "{s}", name) }
	t.Cleanup(func() { treeSQL(t, spec, script(`DROP SCHEMA IF EXISTS {s} CASCADE`)) })
	treeSQL(t, spec, script(`CREATE SCHEMA {s};
DO $$ BEGIN FOR i IN 1..1000 LOOP EXECUTE format('CREATE TABLE {s}.t%s (id integer PRIMARY KEY)', i); END LOOP; END $$`))

	_, on, took := systemTrees(t, spec, "*")
	relations := 0
	for _, s := range schemasOf(t, on) {
		if s.System {
			relations += len(s.Objects)
		} else if s.Name == name && len(s.Objects) != 1000 {
			t.Errorf("%s has %d tables, want 1000", name, len(s.Objects))
		}
	}
	t.Logf("%d system relations, the tree in %v", relations, took)
	if relations < 150 || took >= time.Second {
		t.Errorf("%d system relations in %v, want about 200 within 1s", relations, took)
	}
}
