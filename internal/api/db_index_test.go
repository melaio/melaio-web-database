// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/dbc"
)

// indexAPI calls API-DB-OBJECTS and API-DB-OBJECT-DDL as a member who may browse.
type indexAPI struct {
	t      *testing.T
	schema string
	call   func(path string, body map[string]any, out any)
}

func newIndexAPI(t *testing.T, root string, s dbc.Spec, schema string) indexAPI {
	t.Helper()
	e, member, c := smokeFixture(t, root, s.Driver, s.Host, s.Port, s.Database, s.User, s.Password, s.Params)
	return indexAPI{t, schema, func(path string, body map[string]any, out any) {
		t.Helper()
		body["connection"], body["schema"] = c, schema
		w := e.request("POST", path, body, member, nil)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}}
}

// objects lists the schema's objects of a kind, each as the JSON sent it.
func (a indexAPI) objects(kind string) []map[string]string {
	a.t.Helper()
	var all, out []map[string]string
	a.call("/api/db/objects", map[string]any{}, &all)
	for _, o := range all {
		if o["kind"] == kind {
			out = append(out, o)
		}
	}
	return out
}

// check compares the schema's indexes with want: "name on table" and the DDL of each, in order.
func (a indexAPI) check(want [][2]string) {
	a.t.Helper()
	list := a.objects("index")
	if len(list) != len(want) {
		a.t.Fatalf("got %d indexes, want %d: %v", len(list), len(want), list)
	}
	for i, o := range list {
		if got := o["name"] + " on " + o["of"]; got != want[i][0] {
			a.t.Errorf("index %d: got %s, want %s", i, got, want[i][0])
		}
		var ddl string
		a.call("/api/db/object-ddl", map[string]any{"object": o}, &ddl)
		if ddl != want[i][1] {
			a.t.Errorf("%s:\n got %s\nwant %s", want[i][0], ddl, want[i][1])
		}
	}
}

// US-P6.1.2 AC1, AC2
func TestDBIndexesPostgres(t *testing.T) {
	spec := treeSpec(t, dbc.Postgres, "POSTGRES")
	name := fmt.Sprintf("idx_%d", time.Now().UnixNano())
	script := func(s string) string { return strings.ReplaceAll(s, "{s}", name) }
	t.Cleanup(func() { treeSQL(t, spec, script(`DROP SCHEMA IF EXISTS {s} CASCADE`)) })
	treeSQL(t, spec, script(`CREATE SCHEMA {s};
CREATE TABLE {s}.items (id integer PRIMARY KEY);
CREATE TABLE {s}.orders (id integer PRIMARY KEY, code text UNIQUE, note text);
CREATE INDEX orders_note ON {s}.orders (lower(note)) WHERE note IS NOT NULL`))

	newIndexAPI(t, t.TempDir(), spec, name).check([][2]string{
		{"items_pkey on items", script(`CREATE UNIQUE INDEX items_pkey ON {s}.items USING btree (id);`)},
		{"orders_code_key on orders", script(`CREATE UNIQUE INDEX orders_code_key ON {s}.orders USING btree (code);`)},
		{"orders_note on orders", script(`CREATE INDEX orders_note ON {s}.orders USING btree (lower(note)) WHERE (note IS NOT NULL);`)},
		{"orders_pkey on orders", script(`CREATE UNIQUE INDEX orders_pkey ON {s}.orders USING btree (id);`)},
	})
}

// US-P6.1.2 AC1, AC2: the DDL is also run, and has to make the same index again.
func TestDBIndexesMySQL(t *testing.T) {
	spec := treeSpec(t, dbc.MySQL, "MYSQL")
	name := fmt.Sprintf("idx_%d", time.Now().UnixNano())
	script := func(s string) string { return strings.ReplaceAll(s, "{s}", name) }
	t.Cleanup(func() { treeSQL(t, spec, script(`DROP DATABASE IF EXISTS {s}`)) })
	treeSQL(t, spec, script(`CREATE DATABASE {s};
CREATE TABLE {s}.items (id integer PRIMARY KEY);
CREATE TABLE {s}.orders (id integer, line integer, code varchar(50), note text, spot geometry NOT NULL SRID 0, PRIMARY KEY (id, line));
CREATE UNIQUE INDEX code_u ON {s}.orders (code(10), line DESC);
CREATE INDEX code_x ON {s}.orders ((concat(code, '-x')));
CREATE FULLTEXT INDEX note_ft ON {s}.orders (note);
CREATE SPATIAL INDEX spot_sp ON {s}.orders (spot);
CREATE TRIGGER {s}.orders_code BEFORE INSERT ON {s}.orders FOR EACH ROW SET NEW.code = 'new'`))

	const primary = "\n-- the table's primary key: MySQL makes it with ALTER TABLE … ADD PRIMARY KEY, not with CREATE INDEX"
	want := [][2]string{
		{"code_u on orders", script("CREATE UNIQUE INDEX `code_u` ON `{s}`.`orders` (`code`(10), `line` DESC);")},
		{"code_x on orders", script("CREATE INDEX `code_x` ON `{s}`.`orders` ((concat(`code`,_utf8mb4'-x')));")},
		{"note_ft on orders", script("CREATE FULLTEXT INDEX `note_ft` ON `{s}`.`orders` (`note`);")},
		{"PRIMARY on items", script("CREATE UNIQUE INDEX `PRIMARY` ON `{s}`.`items` (`id`);") + primary},
		{"PRIMARY on orders", script("CREATE UNIQUE INDEX `PRIMARY` ON `{s}`.`orders` (`id`, `line`);") + primary},
		{"spot_sp on orders", script("CREATE SPATIAL INDEX `spot_sp` ON `{s}`.`orders` (`spot`);")},
	}
	in := spec
	in.Database = name
	api := newIndexAPI(t, t.TempDir(), in, name)
	api.check(want)
	if trg := api.objects("trigger"); len(trg) != 1 || trg[0]["of"] != "orders" {
		t.Errorf("triggers: %v", trg)
	}

	for _, x := range want {
		if index, _, _ := strings.Cut(x[0], " "); index != "PRIMARY" {
			treeSQL(t, spec, script("DROP INDEX "+index+" ON {s}.orders"))
			treeSQL(t, spec, x[1])
		}
	}
	api.check(want)
}

// US-P6.1.2 AC1, AC2, AC3: tags' primary key and orders' UNIQUE are auto-generated indexes.
func TestDBIndexesSQLite(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "idx.db")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	spec := dbc.Spec{Driver: dbc.SQLite, Database: file}
	treeSQL(t, spec, `CREATE TABLE orders (id INTEGER PRIMARY KEY, code TEXT UNIQUE);
CREATE TABLE tags (name TEXT PRIMARY KEY);
CREATE INDEX orders_code ON orders (code) WHERE code <> ''`)

	const auto = "-- auto-generated index: SQLite made it for a PRIMARY KEY or UNIQUE constraint, it has no CREATE INDEX of its own"
	newIndexAPI(t, root, spec, "main").check([][2]string{
		{"orders_code on orders", `CREATE INDEX orders_code ON orders (code) WHERE code <> '';`},
		{"sqlite_autoindex_orders_1 on orders", auto},
		{"sqlite_autoindex_tags_1 on tags", auto},
	})
}
