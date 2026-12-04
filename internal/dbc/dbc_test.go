package dbc

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSplit(t *testing.T) {
	cases := []struct {
		driver, in string
		want       []string
	}{
		{Postgres, "select 'a;b'; select \"x;\" ;\n-- c;\n/* d; */ select 1;  ;", []string{"select 'a;b'", "select \"x;\"", "-- c;\n/* d; */ select 1"}},
		{Postgres, "create function f() returns int as $$ begin return 1; end $$ language plpgsql; select 2", []string{"create function f() returns int as $$ begin return 1; end $$ language plpgsql", "select 2"}},
		{SQLite, "create trigger t after insert on a begin update b set n = n + 1; end; select 1", []string{"create trigger t after insert on a begin update b set n = n + 1; end", "select 1"}},
		{MySQL, `select 'it\'s;'; select 2 # c;`, []string{`select 'it\'s;'`, "select 2 # c;"}},
	}
	for _, c := range cases {
		if got := Split(c.in, c.driver); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Split(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if returnsRows("-- x\nUPDATE t SET a = 1", Postgres) || !returnsRows("/* q */ (SELECT 1)", Postgres) || !returnsRows("insert into t values (1) returning id", Postgres) {
		t.Error("returnsRows")
	}
	if !returnsRows("ANALYZE FORMAT=JSON SELECT 1", MySQL) || returnsRows("ANALYZE t", Postgres) {
		t.Error("returnsRows: ANALYZE")
	}
}

func TestSQLite(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "t.db")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, Spec{Driver: SQLite, Database: file})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	res, err := db.Exec(ctx, "s1", "", `CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, note TEXT DEFAULT 'x');
CREATE TABLE orders (id INTEGER PRIMARY KEY, user_id INTEGER REFERENCES users(id) ON DELETE CASCADE, total REAL);
CREATE INDEX orders_user ON orders(user_id);
INSERT INTO users (name) VALUES ('ann'), ('bob'), ('cy');
-- a comment; with a semicolon
SELECT name FROM users ORDER BY id`, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 5 {
		t.Fatalf("got %d results", len(res))
	}
	for _, r := range res {
		if r.Error != "" {
			t.Fatalf("%s: %s", r.Statement, r.Error)
		}
	}
	if res[3].Affected != 3 {
		t.Errorf("insert affected %d", res[3].Affected)
	}
	if last := res[4]; !last.Query || len(last.Rows) != 2 || !last.More || last.Rows[0][0] != "ann" {
		t.Errorf("select: %+v", last)
	}

	tree, err := db.Tree(ctx)
	if err != nil || len(tree) != 1 || tree[0].Name != "main" || len(tree[0].Objects) != 2 || tree[0].Objects[0].Name != "orders" {
		t.Fatalf("tree: %+v %v", tree, err)
	}
	users, err := db.Table(ctx, "main", "users")
	if err != nil {
		t.Fatal(err)
	}
	if len(users.Columns) != 3 || !users.Columns[0].Key || !users.Columns[0].AutoInc || users.Columns[1].Nullable || users.Columns[2].Default == nil {
		t.Errorf("columns: %+v", users.Columns)
	}
	if len(users.Indexes) == 0 || !users.Indexes[0].Primary {
		t.Errorf("indexes: %+v", users.Indexes)
	}
	orders, err := db.Table(ctx, "main", "orders")
	if err != nil || len(orders.ForeignKeys) != 1 || orders.ForeignKeys[0].RefTable != "users" || len(orders.Indexes) != 2 {
		t.Errorf("orders: %+v %v", orders, err)
	}

	page, err := db.Rows(ctx, RowsReq{Schema: "main", Table: "users", Order: "name", Desc: true, Limit: 2})
	if err != nil || len(page.Rows) != 2 || !page.More || page.Rows[0][1] != "cy" {
		t.Errorf("rows: %+v %v", page, err)
	}
	multi, err := db.Rows(ctx, RowsReq{Schema: "main", Table: "users", Sorts: []Sort{{Col: "note"}, {Col: "name", Desc: true}}, Limit: 2})
	if err != nil || len(multi.Rows) != 2 || multi.Rows[0][1] != "cy" || multi.Rows[1][1] != "bob" || !strings.Contains(multi.Statement, `ORDER BY "note", "name" DESC`) {
		t.Errorf("multi-sort: %+v %v", multi, err)
	}
	if n, err := db.Count(ctx, RowsReq{Schema: "main", Table: "users", Where: "name <> 'bob';"}); err != nil || n != 2 {
		t.Errorf("count: %d %v", n, err)
	}

	n, err := db.Apply(ctx, EditReq{Schema: "main", Table: "users", Edits: []Edit{
		{Op: "update", Key: map[string]any{"id": float64(1)}, Values: map[string]any{"name": "ada"}},
		{Op: "insert", Values: map[string]any{"name": "dee"}},
		{Op: "delete", Key: map[string]any{"id": float64(2)}},
	}})
	if err != nil || n != 3 {
		t.Fatalf("apply: %d %v", n, err)
	}
	if _, err := db.Apply(ctx, EditReq{Schema: "main", Table: "users", Edits: []Edit{
		{Op: "update", Key: map[string]any{"id": float64(1)}, Values: map[string]any{"name": "never"}},
		{Op: "delete", Key: map[string]any{"id": float64(99)}},
	}}); err == nil {
		t.Error("a change to a missing row went through")
	}
	if n, _ := db.Count(ctx, RowsReq{Schema: "main", Table: "users", Where: "name IN ('ada', 'cy', 'dee')"}); n != 3 {
		t.Errorf("after apply: %d rows", n)
	}

	// A query tab's session keeps its transaction from one run to the next.
	if r, _ := db.Exec(ctx, "s2", "", "BEGIN; UPDATE users SET name = 'zed' WHERE id = 1", 10); len(r) != 2 || r[1].Error != "" {
		t.Fatalf("begin: %+v", r)
	}
	if r, _ := db.Exec(ctx, "s2", "", "ROLLBACK", 10); len(r) != 1 || r[0].Error != "" {
		t.Fatalf("the session didn't keep its transaction: %+v", r)
	}
	db.EndSession("s2")
}
