package dbc

import (
	"compress/gzip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestRunScript(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	file := filepath.Join(dir, "t.db")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, Spec{Driver: SQLite, Database: file})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	count := func() string {
		rs, err := db.Exec(ctx, "q", "", "SELECT count(*) FROM t", 10)
		if err != nil || rs[0].Error != "" {
			return fmt.Sprint(err, rs)
		}
		return fmt.Sprint(rs[0].Rows[0][0])
	}

	var seen int64
	res, err := db.RunScript(ctx, ScriptReq{Path: write("ok.sql", "CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT); INSERT INTO t VALUES (1, 'a;b'); INSERT INTO t VALUES (2, 'c');"), Atomic: true}, func(n int64) { seen = n })
	if err != nil || res.Statements != 3 || seen != 3 || count() != "2" {
		t.Fatalf("run: %v %+v seen=%d count=%s", err, res, seen, count())
	}

	// All or nothing: the failing statement takes the earlier insert with it.
	bad := write("bad.sql", "INSERT INTO t VALUES (3, 'x'); INSERT INTO t VALUES (1, 'dup');")
	if _, err := db.RunScript(ctx, ScriptReq{Path: bad, Atomic: true}, nil); err == nil {
		t.Fatal("a duplicate key should fail")
	}
	if c := count(); c != "2" {
		t.Errorf("atomic run left rows behind: %s", c)
	}

	// Not atomic: the ones before the failure stay.
	res, err = db.RunScript(ctx, ScriptReq{Path: bad}, nil)
	if err == nil || res.Statements != 1 || count() != "3" {
		t.Errorf("partial run: %v %+v count=%s", err, res, count())
	}

	// Gzipped.
	gzPath := filepath.Join(dir, "g.sql.gz")
	f, err := os.Create(gzPath)
	if err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(f)
	_, _ = z.Write([]byte("INSERT INTO t VALUES (9, 'z');"))
	_ = z.Close()
	_ = f.Close()
	if _, err := db.RunScript(ctx, ScriptReq{Path: gzPath}, nil); err != nil || count() != "4" {
		t.Errorf("gzipped run: %v count=%s", err, count())
	}

	if _, err := db.RunScript(ctx, ScriptReq{Path: write("empty.sql", "-- nothing\n")}, nil); err == nil {
		t.Error("an empty script should say so")
	}
}
