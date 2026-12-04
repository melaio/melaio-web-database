package dbc

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDump(t *testing.T) {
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
		if sql != "" {
			run(t, db, sql)
		}
		return db
	}
	src := open("src.db", `CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, avatar BLOB);
CREATE TABLE posts (id INTEGER PRIMARY KEY, user_id INTEGER REFERENCES users(id), body TEXT);
CREATE INDEX posts_user ON posts(user_id);
INSERT INTO users VALUES (1, 'O''Neil', X'00FF'), (2, 'Bo', NULL);
INSERT INTO posts VALUES (10, 1, 'hi; there'), (11, 2, NULL)`)

	out := filepath.Join(dir, "dump.sql")
	res, err := src.Dump(ctx, DumpReq{Schema: "main", Structure: true, Data: true, Drop: true, Path: out}, nil)
	if err != nil || res.Tables != 2 || res.Rows != 4 {
		t.Fatalf("dump: %v %+v", err, res)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	dump := string(b)
	if u, p := strings.Index(dump, "CREATE TABLE users"), strings.Index(dump, "CREATE TABLE posts"); u < 0 || p < 0 || u > p {
		t.Errorf("users is made before posts, which points at it:\n%s", dump)
	}

	// Restored into another database — twice: the DROPs make it repeatable.
	dst := open("dst.db", "")
	run(t, dst, dump)
	run(t, dst, dump)
	rs, err := dst.Exec(ctx, "q", "", "SELECT u.name, quote(u.avatar), p.body FROM posts p JOIN users u ON u.id = p.user_id ORDER BY p.id; SELECT name FROM sqlite_master WHERE type = 'index' AND name = 'posts_user'", 10)
	if err != nil || len(rs) != 2 || rs[0].Error != "" {
		t.Fatalf("%v %+v", err, rs)
	}
	if got := fmt.Sprint(rs[0].Rows); got != "[[O'Neil X'00FF' hi; there] [Bo NULL <nil>]]" {
		t.Errorf("restored rows: %s", got)
	}
	if len(rs[1].Rows) != 1 {
		t.Error("the index wasn't restored")
	}

	// Data only, gzipped.
	gzPath := filepath.Join(dir, "data.sql.gz")
	if _, err := src.Dump(ctx, DumpReq{Schema: "main", Data: true, Tables: []string{"users"}, Path: gzPath}, nil); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(gzPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	gb, _ := io.ReadAll(zr)
	if s := string(gb); !strings.Contains(s, `INSERT INTO "users"`) || strings.Contains(s, "CREATE TABLE") || strings.Contains(s, `"posts"`) {
		t.Errorf("data-only dump of users:\n%s", s)
	}
	if _, err := src.Dump(ctx, DumpReq{Schema: "main", Path: filepath.Join(dir, "none.sql")}, nil); err == nil {
		t.Error("a dump of nothing ran")
	}
}

// run runs SQL on a session, failing on any statement's error.
func run(t *testing.T, db *DB, sql string) {
	t.Helper()
	rs, err := db.Exec(context.Background(), "run", "", sql, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if r.Error != "" {
			t.Fatalf("%s: %s", r.Statement, r.Error)
		}
	}
}
