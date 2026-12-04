package dbc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSchemaSync(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	open := func(name, sql string) *DB {
		t.Helper()
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		db, err := Open(ctx, Spec{Driver: SQLite, Database: file})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		rs, err := db.Exec(ctx, "s", "", sql, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rs {
			if r.Error != "" {
				t.Fatal(r.Error)
			}
		}
		return db
	}
	src := open("src.db", `CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, email TEXT);
CREATE INDEX users_email ON users(email);
CREATE TABLE orders (id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, total REAL DEFAULT 0);
CREATE TABLE items (id INTEGER PRIMARY KEY, order_id INTEGER REFERENCES orders(id), sku TEXT)`)
	dst := open("dst.db", `CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL);
INSERT INTO users VALUES (1, 'ann');
CREATE TABLE legacy (id INTEGER PRIMARY KEY, a TEXT, b TEXT)`)

	s, err := src.SchemaTables(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	d0, err := dst.SchemaTables(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	diff := DiffSchemas(s, d0)
	status := map[string]string{}
	for _, td := range diff.Tables {
		status[td.Name] = td.Status
		if td.Name == "users" && (!slices.Contains(td.Changes, "+ column email TEXT") || !slices.Contains(td.Changes, "+ index users_email (email)")) {
			t.Errorf("users' changes: %q", td.Changes)
		}
	}
	if got := fmt.Sprint(status); got != "map[items:added legacy:removed orders:added users:changed]" {
		t.Errorf("statuses: %s", got)
	}

	p, err := dst.RunSync(ctx, s, "main", "main", []string{"items", "legacy", "orders", "users"})
	if err != nil {
		t.Fatalf("%v\n%q\n%q", err, sqls(p.Statements), p.Warnings)
	}
	st := sqls(p.Statements)
	if !strings.HasPrefix(st[0], `DROP TABLE "legacy"`) {
		t.Errorf("the drop goes first: %q", st)
	}
	at := func(prefix string) int { return slices.IndexFunc(st, func(x string) bool { return strings.HasPrefix(x, prefix) }) }
	if o, i := at(`CREATE TABLE "orders"`), at(`CREATE TABLE "items"`); o < 0 || i < 0 || o > i {
		t.Errorf("orders is made before items, which points at it: %q", st)
	}
	if p.Complete {
		t.Error("a dropped table can't be undone")
	}

	after, err := dst.SchemaTables(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, td := range DiffSchemas(s, after).Tables {
		if td.Status != "same" {
			t.Errorf("%s is %s after the sync: %q", td.Name, td.Status, td.Changes)
		}
	}
	rs, err := dst.Exec(ctx, "s2", "", "SELECT name FROM users", 10)
	if err != nil || len(rs) != 1 || fmt.Sprint(rs[0].Rows) != "[[ann]]" {
		t.Errorf("the target's rows: %v %+v", err, rs)
	}

	if got := jaccard([]string{"id", "a", "b", "c", "d"}, []string{"id", "a", "b", "c", "d", "e"}); got < 0.8 || got > 0.84 {
		t.Errorf("jaccard %v", got)
	}
	if order, ok := fkOrder([]string{"a", "b"}, func(n string) []string { return map[string][]string{"a": {"b"}, "b": {"a"}}[n] }); ok || len(order) != 2 {
		t.Errorf("a circle: %q %v", order, ok)
	}
}
