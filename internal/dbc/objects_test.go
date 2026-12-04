package dbc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSchemaObjects(t *testing.T) {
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
	rs, err := db.Exec(ctx, "s", "", `CREATE TABLE t (id INTEGER PRIMARY KEY, n INTEGER);
CREATE TABLE log (msg TEXT);
CREATE TRIGGER t_logged AFTER INSERT ON t BEGIN INSERT INTO log VALUES ('added'); END`, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if r.Error != "" {
			t.Fatal(r.Error)
		}
	}
	objs, err := db.Objects(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(objs); got != "[{t_logged trigger t }]" {
		t.Fatalf("objects: %s", got)
	}
	ddl, err := db.ObjectDDL(ctx, "main", objs[0])
	if err != nil || !strings.HasPrefix(ddl, "CREATE TRIGGER t_logged") || !strings.HasSuffix(ddl, ";") {
		t.Errorf("DDL: %v %q", err, ddl)
	}
	if _, err := db.ObjectDDL(ctx, "main", SchemaObject{Name: "x", Kind: "sequence"}); err == nil {
		t.Error("SQLite has no sequences to read")
	}
}
