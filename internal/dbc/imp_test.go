package dbc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreview(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	preview := func(path string) ImportPreview {
		t.Helper()
		p, err := Preview(ctx, ImportOpts{Path: path})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	// UTF-8 with a byte order mark, ; between the cells; 007 stays text.
	p := preview(write("a.csv", []byte("\xEF\xBB\xBFid;name;price;born;active;zip\n1;Ann;1.5;2020-01-02;true;007\n2;Bob;;2021-02-03;false;12345\n")))
	if p.Encoding != "utf-8" || p.Delimiter != ";" || p.Rows != 2 || p.Format != "csv" {
		t.Errorf("read as %s %q %s, %d rows", p.Encoding, p.Delimiter, p.Format, p.Rows)
	}
	if got := fmt.Sprint(p.Columns, p.Types); got != "[id name price born active zip] [int text decimal date bool text]" {
		t.Errorf("columns and types: %s", got)
	}
	if got := fmt.Sprint(p.Sample[1]); got != "[2 Bob  2021-02-03 false 12345]" {
		t.Errorf("sample: %s", got)
	}

	// Windows-1252.
	p = preview(write("b.csv", []byte("name\ncaf\xe9\n")))
	if p.Encoding != "windows-1252" || fmt.Sprint(p.Sample) != "[[café]]" {
		t.Errorf("windows-1252: %s %v", p.Encoding, p.Sample)
	}

	// UTF-16LE with a byte order mark.
	u16 := []byte{0xFF, 0xFE}
	for _, r := range "a,b\n1,2\n" {
		u16 = append(u16, byte(r), 0)
	}
	p = preview(write("c.csv", u16))
	if p.Encoding != "utf-16le" || fmt.Sprint(p.Columns, p.Sample) != "[a b] [[1 2]]" {
		t.Errorf("utf-16le: %s %v %v", p.Encoding, p.Columns, p.Sample)
	}

	// JSON lines: a field missing is NULL, null is NULL, an object is JSON.
	p = preview(write("d.jsonl", []byte(`{"a":1,"b":"x"}`+"\n"+`{"b":"y","c":null,"d":{"x": 1}}`+"\n")))
	if got := fmt.Sprintf("%v %v %v", p.Columns, p.Sample[1], p.Types[0]); p.Format != "jsonl" || got != `[a b c d] [<nil> y <nil> {"x":1}] int` {
		t.Errorf("jsonl: %s %s", p.Format, got)
	}
	// A JSON array.
	p = preview(write("e.json", []byte(`[{"n": "one"}, {"n": "two"}]`)))
	if p.Format != "json" || p.Rows != 2 || fmt.Sprint(p.Sample) != "[[one] [two]]" {
		t.Errorf("json: %s %d %v", p.Format, p.Rows, p.Sample)
	}
}

func TestImport(t *testing.T) {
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
	defer db.Close()
	csvFile := filepath.Join(dir, "people.csv")
	previewOf := func(content string) ImportPreview {
		t.Helper()
		if err := os.WriteFile(csvFile, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		p, err := Preview(ctx, ImportOpts{Path: csvFile})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	rows := func() string {
		t.Helper()
		rs, err := db.Exec(ctx, "s", "", "SELECT id, name, score FROM people ORDER BY id", 100)
		if err != nil || len(rs) != 1 || rs[0].Error != "" {
			t.Fatalf("%v %+v", err, rs)
		}
		return fmt.Sprint(rs[0].Rows)
	}

	p := previewOf("id,name,score\n1,Ann,1.5\n2,Bob,\n")
	req := ImportReq{ImportOpts: ImportOpts{Path: csvFile}, Fingerprint: p.Fingerprint, Schema: "main", Table: "people", Create: true, EmptyNull: true,
		Columns: []ImportCol{{Source: 0, Name: "id", Type: "INTEGER", Key: true}, {Source: 1, Name: "name", Type: "TEXT"}, {Source: 2, Name: "score", Type: "REAL"}}}
	res, err := db.Import(ctx, req, nil)
	if err != nil || res.Rows != 2 || !res.Created {
		t.Fatalf("create: %v %+v", err, res)
	}
	if got := rows(); got != "[[1 Ann 1.5] [2 Bob <nil>]]" {
		t.Errorf("after create: %s", got)
	}

	// A stale preview is refused.
	p2 := previewOf("id,name,score\n2,Bobby,3\n3,Cy,4\n")
	if _, err := db.Import(ctx, req, nil); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Errorf("a stale fingerprint: %v", err)
	}
	req.Create, req.Fingerprint = false, p2.Fingerprint

	// A key already there: error (the batch saves nothing), update, skip.
	if _, err := db.Import(ctx, req, nil); err == nil {
		t.Error("a duplicate key was imported")
	}
	if got := rows(); got != "[[1 Ann 1.5] [2 Bob <nil>]]" {
		t.Errorf("after a failed batch: %s", got)
	}
	req.Conflict = "update"
	if res, err := db.Import(ctx, req, nil); err != nil || res.Rows != 2 {
		t.Fatalf("update: %v %+v", err, res)
	}
	if got := rows(); got != "[[1 Ann 1.5] [2 Bobby 3] [3 Cy 4]]" {
		t.Errorf("after update: %s", got)
	}
	req.Conflict = "skip"
	if _, err := db.Import(ctx, req, nil); err != nil {
		t.Errorf("skip: %v", err)
	}
	if got := rows(); got != "[[1 Ann 1.5] [2 Bobby 3] [3 Cy 4]]" {
		t.Errorf("after skip: %s", got)
	}
}
