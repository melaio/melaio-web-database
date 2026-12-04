package dbc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestDataCompare(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	open := func(name string) *DB {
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
		return db
	}
	src, dst := open("src.db"), open("dst.db")
	run(t, src, `CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT, price REAL, data BLOB);
INSERT INTO items VALUES (1, 'a', 1.5, X'00'), (2, 'b', 2, NULL), (3, 'c', 3, NULL)`)
	run(t, dst, `CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT, price REAL, data BLOB, extra TEXT);
INSERT INTO items VALUES (1, 'a', 1.5, X'FF', 'x'), (2, 'B', 2, NULL, NULL), (4, 'd', 4, NULL, NULL)`)
	req := CompareReq{SrcSchema: "main", SrcTable: "items", DstSchema: "main", DstTable: "items"}
	check := func(res CompareRes) {
		t.Helper()
		if got := fmt.Sprintf("%v %v %v | +%d -%d ~%d =%d", res.Key, res.Columns, res.Skipped, res.AddedN, res.RemovedN, res.ModifiedN, res.Same); got != "[id] [name price] [data extra] | +1 -1 ~1 =1" {
			t.Errorf("compare: %s", got)
		}
		if got := fmt.Sprintf("%v %v %v %v", res.Added, res.Removed, res.Modified[0].Key, res.Modified[0].Changes); got != "[[3 c 3]] [[4 d 4]] [2] [{name b B}]" {
			t.Errorf("rows: %s", got)
		}
	}

	res, err := Compare(ctx, src, dst, req)
	if err != nil {
		t.Fatal(err)
	}
	check(res)
	if res.Sampled || res.Confidence != 1 {
		t.Errorf("a small table compares in full: %+v", res)
	}

	// Sampled: past the limit, random rows of each side looked up in the other.
	sampled := req
	sampled.Limit, sampled.Sample = 1, 10
	res2, err := Compare(ctx, src, dst, sampled)
	if err != nil {
		t.Fatal(err)
	}
	check(res2)
	if !res2.Sampled {
		t.Error("not sampled")
	}

	// What the UI syncs with: the grid's edits, from the result.
	var edits []Edit
	names := append(append([]string{}, res.Key...), res.Columns...)
	rowMap := func(r []any) map[string]any {
		m := map[string]any{}
		for i, n := range names {
			m[n] = r[i]
		}
		return m
	}
	for _, r := range res.Removed {
		edits = append(edits, Edit{Op: "delete", Key: map[string]any{"id": r[0]}, Old: rowMap(r)})
	}
	for _, m := range res.Modified {
		vals, old := map[string]any{}, map[string]any{}
		for _, c := range m.Changes {
			vals[c.Column], old[c.Column] = c.Src, c.Dst
		}
		edits = append(edits, Edit{Op: "update", Key: map[string]any{"id": m.Key[0]}, Values: vals, Old: old})
	}
	for _, r := range res.Added {
		edits = append(edits, Edit{Op: "insert", Values: rowMap(r)})
	}
	if _, err := dst.Apply(ctx, EditReq{Schema: "main", Table: "items", Edits: edits}); err != nil {
		t.Fatal(err)
	}
	after, err := Compare(ctx, src, dst, req)
	if err != nil {
		t.Fatal(err)
	}
	if after.AddedN+after.RemovedN+after.ModifiedN != 0 || after.Same != 3 {
		t.Errorf("after the sync: %+v", after)
	}

	run(t, src, `CREATE TABLE loose (a TEXT)`)
	run(t, dst, `CREATE TABLE loose (a TEXT)`)
	if _, err := Compare(ctx, src, dst, CompareReq{SrcSchema: "main", SrcTable: "loose", DstSchema: "main", DstTable: "loose"}); err == nil {
		t.Error("a table without a key was compared without one named")
	}
}
