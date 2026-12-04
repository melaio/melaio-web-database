package dbc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeArgs(t *testing.T) {
	pg := &DB{driver: Postgres, spec: Spec{Driver: Postgres, Host: "127.0.0.1", Port: 5433, User: "ann", Password: "s3cret", Database: "shop", Params: "sslmode=require"}}
	args, env := pg.nativeArgs(DumpReq{Schema: "public", Structure: true, Data: true, Drop: true})
	line := strings.Join(args, " ")
	for _, want := range []string{"--dbname shop", "--username ann", "--host 127.0.0.1", "--port 5433", `--schema="public"`, "--clean --if-exists"} {
		if !strings.Contains(line, want) {
			t.Errorf("pg_dump args lack %q: %s", want, line)
		}
	}
	if strings.Contains(line, "s3cret") {
		t.Error("the password is on the command line")
	}
	if e := strings.Join(env, " "); !strings.Contains(e, "PGPASSWORD=s3cret") || !strings.Contains(e, "PGSSLMODE=require") {
		t.Errorf("environment: %v", env)
	}
	args, _ = pg.nativeArgs(DumpReq{Schema: "public", Tables: []string{"users"}, Data: true})
	line = strings.Join(args, " ")
	if !strings.Contains(line, `--table="public"."users"`) || strings.Contains(line, "--schema=") || !strings.Contains(line, "--data-only") {
		t.Errorf("a picked table, data only: %s", line)
	}

	my := &DB{driver: MySQL, spec: Spec{Driver: MySQL, Host: "db", User: "root", Password: "pw"}}
	args, env = my.nativeArgs(DumpReq{Schema: "shop", Tables: []string{"a", "b"}, Structure: true})
	line = strings.Join(args, " ")
	if !strings.HasSuffix(line, "shop a b") || !strings.Contains(line, "--no-data") || !strings.Contains(line, "--skip-add-drop-table") || strings.Contains(line, "pw") {
		t.Errorf("mysqldump args: %s", line)
	}
	if len(env) != 1 || env[0] != "MYSQL_PWD=pw" {
		t.Errorf("environment: %v", env)
	}
}

// An engine without a native tool falls back to Melaio's own dump, and says so.
func TestDumpNativeFallback(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	file := filepath.Join(dir, "s.db")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, Spec{Driver: SQLite, Database: file})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	run(t, db, "CREATE TABLE users (id INTEGER PRIMARY KEY); INSERT INTO users VALUES (1)")
	out := filepath.Join(dir, "d.sql")
	res, err := db.Dump(ctx, DumpReq{Schema: "main", Structure: true, Data: true, Native: true, Path: out}, nil)
	if err != nil || res.Native != "" || res.Tables != 1 || len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "no native dump tool") {
		t.Fatalf("fallback: %v %+v", err, res)
	}
	if b, _ := os.ReadFile(out); !strings.Contains(string(b), "CREATE TABLE") {
		t.Errorf("the fallback wrote no dump:\n%s", b)
	}
}
