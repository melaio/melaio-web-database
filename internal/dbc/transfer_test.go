package dbc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func openTransferDB(t *testing.T) *DB {
	t.Helper()
	file := filepath.Join(t.TempDir(), "transfer.db")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := Open(context.Background(), Spec{Driver: SQLite, Database: file})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestTransfer(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, `CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL);
CREATE TABLE posts (id INTEGER PRIMARY KEY, user_id INTEGER REFERENCES users(id), body TEXT);
INSERT INTO users VALUES (1, 'Ann'), (2, 'Bo');
INSERT INTO posts VALUES (10, 1, 'hi'), (11, 2, NULL)`)
	count := func() string {
		t.Helper()
		rs, err := dst.Exec(ctx, "q", "", "SELECT id, name FROM users ORDER BY id; SELECT id, user_id, body FROM posts ORDER BY id", 100)
		if err != nil || len(rs) != 2 || rs[0].Error != "" || rs[1].Error != "" {
			t.Fatalf("%v %+v", err, rs)
		}
		return fmt.Sprint(rs[0].Rows, rs[1].Rows)
	}
	req := TransferReq{SrcSchema: "main", DstSchema: "main", Structure: true, Data: true}

	// The tables made in the target, then their rows.
	res, err := Transfer(ctx, src, dst, req, nil)
	if err != nil || res.Rows != 4 || res.Tables != 2 || len(res.Ran) != 2 {
		t.Fatalf("first: %v %+v", err, res)
	}
	if got := count(); got != "[[1 Ann] [2 Bo]] [[10 1 hi] [11 2 <nil>]]" {
		t.Errorf("copied: %s", got)
	}

	// Again, adding: the keys are there.
	req.Structure = false
	if _, err := Transfer(ctx, src, dst, req, nil); err == nil {
		t.Error("copying the same keys again went through")
	}

	// Upsert: a changed row updated; a column only the source has, warned about.
	run(t, src, `UPDATE users SET name = 'Ann B' WHERE id = 1; ALTER TABLE users ADD COLUMN age INTEGER`)
	req.Mode = "upsert"
	res, err = Transfer(ctx, src, dst, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := count(); got != "[[1 Ann B] [2 Bo]] [[10 1 hi] [11 2 <nil>]]" {
		t.Errorf("upserted: %s", got)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "age") {
		t.Errorf("warnings: %q", res.Warnings)
	}

	// Overwrite with filters: the target's rows go, only the rows picked come.
	req.Mode, req.Filters = "overwrite", map[string]string{"users": "id = 1", "posts": "user_id = 1"}
	if _, err := Transfer(ctx, src, dst, req, nil); err != nil {
		t.Fatal(err)
	}
	if got := count(); got != "[[1 Ann B]] [[10 1 hi]]" {
		t.Errorf("overwritten: %s", got)
	}

	if _, err := Transfer(ctx, src, dst, TransferReq{SrcSchema: "main", DstSchema: "main"}, nil); err == nil {
		t.Error("a transfer of nothing ran")
	}
}

func TestTransferPlanAdditionsOnly(t *testing.T) {
	for _, driver := range []string{Postgres, MySQL, SQLite} {
		t.Run(driver, func(t *testing.T) {
			d := &DB{driver: driver}
			def := "'local'"
			src := TableInfo{Schema: "source", Name: "users", Kind: "table", Columns: []Column{
				{Name: "id", Type: "INTEGER", Key: true},
				{Name: "name", Type: "TEXT"},
				{Name: "email", Type: "TEXT", Nullable: true},
			}, Indexes: []Index{
				{Name: "users_name", Columns: []string{"name"}, Unique: true},
				{Name: "users_email", Columns: []string{"email"}},
			}}
			dst := TableInfo{Schema: "target", Name: "users", Kind: "table", Columns: []Column{
				{Name: "id", Type: "INTEGER", Key: true},
				{Name: "name", Type: "VARCHAR(80)", Nullable: true, Default: &def},
				{Name: "note", Type: "TEXT", Nullable: true},
			}, Indexes: []Index{
				{Name: "users_name", Columns: []string{"note"}},
				{Name: "users_note", Columns: []string{"note"}},
			}}
			p, err := d.transferOf([]TableInfo{src}, []TableInfo{dst}, "source", "target", []string{"users"})
			if err != nil {
				t.Fatal(err)
			}
			want := []string{
				"ALTER TABLE " + d.qualified("target", "users") + " ADD COLUMN " + d.Quote("email") + " TEXT",
				d.createIndex("target", "users", "users_email", false, []string{"email"}),
			}
			if got := sqls(p.Statements); !reflect.DeepEqual(got, want) {
				t.Fatalf("transfer must only add the missing column and index:\n%q\nwant:\n%q", got, want)
			}
			if p.fkOff {
				t.Fatal("transfer planned a table rebuild")
			}
		})
	}
}

func TestTransferPreservesTarget(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, `CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, email TEXT);
CREATE UNIQUE INDEX users_name ON users(name);
CREATE INDEX users_email ON users(email);
INSERT INTO users VALUES (1, 'Ann', 'ann@example.test'), (2, 'Bo', 'bo@example.test')`)
	run(t, dst, `CREATE TABLE users (id INTEGER PRIMARY KEY, name VARCHAR(80) DEFAULT 'guest', note TEXT NOT NULL DEFAULT 'local' CHECK (note <> 'bad'));
CREATE INDEX users_name ON users(note);
CREATE INDEX users_note ON users(note);
CREATE TABLE audit (id INTEGER);
INSERT INTO users VALUES (1, 'Old', 'keep'), (9, 'Existing', 'untouched')`)
	if _, err := dst.sql.ExecContext(ctx, `CREATE TRIGGER users_changed AFTER UPDATE OF name ON users BEGIN INSERT INTO audit VALUES (NEW.id); END`); err != nil {
		t.Fatal(err)
	}
	before, err := dst.Table(ctx, "main", "users")
	if err != nil {
		t.Fatal(err)
	}
	req := TransferReq{SrcSchema: "main", DstSchema: "main", Tables: []string{"users"}, Structure: true, Data: true, Mode: "upsert"}
	res, err := Transfer(ctx, src, dst, req, nil)
	if err != nil || res.Rows != 2 || len(res.Ran) != 2 {
		t.Fatalf("transfer: %v %+v", err, res)
	}
	after, err := dst.Table(ctx, "main", "users")
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Columns) != len(before.Columns)+1 || len(after.Indexes) != len(before.Indexes)+1 {
		t.Fatalf("expected one added column and index: before %+v, after %+v", before, after)
	}
	for _, c := range before.Columns {
		found := false
		for _, got := range after.Columns {
			if got.Name == c.Name {
				found = reflect.DeepEqual(c, got)
				break
			}
		}
		if !found {
			t.Errorf("target column changed or disappeared: %+v", c)
		}
	}
	for _, x := range before.Indexes {
		found := false
		for _, got := range after.Indexes {
			if got.Name == x.Name {
				found = reflect.DeepEqual(x, got)
				break
			}
		}
		if !found {
			t.Errorf("target index changed or disappeared: %+v", x)
		}
	}
	rs, err := dst.Exec(ctx, "check", "", "SELECT id, name, note, email FROM users ORDER BY id; SELECT id FROM audit ORDER BY id", 100)
	if err != nil || len(rs) != 2 || rs[0].Error != "" || rs[1].Error != "" {
		t.Fatalf("checking target: %v %+v", err, rs)
	}
	if got := fmt.Sprint(rs[0].Rows); got != "[[1 Ann keep ann@example.test] [2 Bo local bo@example.test] [9 Existing untouched <nil>]]" {
		t.Errorf("target data/default not preserved: %s", got)
	}
	if got := fmt.Sprint(rs[1].Rows); got != "[[1]]" {
		t.Errorf("target trigger not preserved: %s", got)
	}
	if _, err := dst.sql.ExecContext(ctx, "UPDATE users SET note = 'bad' WHERE id = 9"); err == nil {
		t.Error("target CHECK constraint was lost")
	}

	// Once the additions exist, different target definitions still need no DDL.
	req.Data = false
	res, err = Transfer(ctx, src, dst, req, nil)
	if err != nil || len(res.Ran) != 0 {
		t.Fatalf("repeated structure transfer: %v %+v", err, res)
	}
}

func TestTransferRejectsRebuildBeforeWriting(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, `CREATE TABLE new_table (id INTEGER PRIMARY KEY);
CREATE TABLE users (id INTEGER PRIMARY KEY, required TEXT NOT NULL);
INSERT INTO new_table VALUES (1);
INSERT INTO users VALUES (1, 'value')`)
	run(t, dst, `CREATE TABLE users (id INTEGER PRIMARY KEY);
INSERT INTO users VALUES (9)`)
	req := TransferReq{SrcSchema: "main", DstSchema: "main", Tables: []string{"new_table", "users"}, Structure: true, Data: true, Mode: "overwrite"}
	res, err := Transfer(ctx, src, dst, req, nil)
	if err == nil || !strings.Contains(err.Error(), "rebuild") || len(res.Ran) != 0 || res.Rows != 0 {
		t.Fatalf("expected rebuild rejection before writing: %v %+v", err, res)
	}
	var created int
	if err := dst.sql.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'new_table'").Scan(&created); err != nil {
		t.Fatal(err)
	}
	if created != 0 {
		t.Error("an earlier table was created before planning finished")
	}
	rs, err := dst.Exec(ctx, "check", "", "SELECT id FROM users", 10)
	if err != nil || len(rs) != 1 || rs[0].Error != "" || fmt.Sprint(rs[0].Rows) != "[[9]]" {
		t.Fatalf("target data changed before planning finished: %v %+v", err, rs)
	}
}
