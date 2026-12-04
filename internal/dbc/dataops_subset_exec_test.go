package dbc

import (
	"context"
	"testing"
)

func subsetPreviewTable(t *testing.T, preview DataSubsetPreview, name string) DataSubsetPreviewTable {
	t.Helper()
	for _, table := range preview.Tables {
		if table.Table == name {
			return table
		}
	}
	t.Fatalf("table %q is not in the preview", name)
	return DataSubsetPreviewTable{}
}

func subsetPreviewFixture(t *testing.T) *DB {
	t.Helper()
	db := openTransferDB(t)
	run(t, db, `CREATE TABLE customers (id INTEGER PRIMARY KEY, name TEXT NOT NULL);
		CREATE TABLE orders (id INTEGER PRIMARY KEY, customer_id INTEGER NOT NULL REFERENCES customers(id), total INTEGER NOT NULL);
		CREATE TABLE items (id INTEGER PRIMARY KEY, order_id INTEGER NOT NULL REFERENCES orders(id), sku TEXT NOT NULL);
		INSERT INTO customers VALUES (1, 'a'), (2, 'b');
		INSERT INTO orders VALUES (10, 1, 100), (11, 1, 200), (12, 2, 300);
		INSERT INTO items VALUES (100, 10, 'x'), (101, 10, 'y'), (102, 11, 'z'), (103, 12, 'w'), (104, 11, 'q');`)
	return db
}

func TestPreviewDataSubsetClosure(t *testing.T) {
	db := subsetPreviewFixture(t)
	metadata, err := InspectDataSubset(context.Background(), db, "", []string{"orders", "customers", "items"})
	if err != nil {
		t.Fatal(err)
	}
	plan, assessment, err := BindDataSubsetPlan(metadata, DataSubsetRequest{
		Schema: "main",
		Roots: []DataSubsetRoot{{
			Table:  "orders",
			Filter: &DataTransferFilter{Op: "gte", Column: "total", Value: &DataTransferConstant{Type: "INTEGER", Value: seedStr("200")}},
		}},
		Relations: []DataSubsetRelation{{From: "items", To: "orders", Mode: dataSubsetIncludeChildren, Limit: 1, OrderBy: []string{"id"}}},
	})
	if err != nil {
		t.Fatalf("bind: %v (%+v)", err, assessment)
	}
	preview, err := PreviewDataSubset(context.Background(), db, plan, DataSubsetPreviewOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Complete {
		t.Fatalf("preview incomplete: %+v", preview.Issues)
	}
	if got := len(subsetPreviewTable(t, preview, "orders").Rows); got != 2 {
		t.Fatalf("orders rows = %d", got)
	}
	if got := len(subsetPreviewTable(t, preview, "customers").Rows); got != 2 {
		t.Fatalf("customers rows = %d", got)
	}
	if got := len(subsetPreviewTable(t, preview, "items").Rows); got != 2 {
		t.Fatalf("items rows = %d", got)
	}
}

func TestPreviewDataSubsetCapBlocks(t *testing.T) {
	db := subsetPreviewFixture(t)
	metadata, err := InspectDataSubset(context.Background(), db, "", []string{"orders", "customers"})
	if err != nil {
		t.Fatal(err)
	}
	plan, _, err := BindDataSubsetPlan(metadata, DataSubsetRequest{Schema: "main", Roots: []DataSubsetRoot{{Table: "orders"}}, Caps: DataSubsetCaps{MaxRows: 2}})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewDataSubset(context.Background(), db, plan, DataSubsetPreviewOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Complete {
		t.Fatal("a row cap should make the preview incomplete")
	}
	if !seedHasIssue(preview.Issues, "CAP_ROWS") {
		t.Fatalf("issues = %+v", preview.Issues)
	}
}

func TestPreviewDataSubsetReportsOrphan(t *testing.T) {
	db := openTransferDB(t)
	run(t, db, `CREATE TABLE customers (id INTEGER PRIMARY KEY, name TEXT NOT NULL);
		CREATE TABLE orders (id INTEGER PRIMARY KEY, customer_id INTEGER NOT NULL REFERENCES customers(id), total INTEGER NOT NULL);
		INSERT INTO orders VALUES (13, 99, 400);`)
	metadata, err := InspectDataSubset(context.Background(), db, "", []string{"orders"})
	if err != nil {
		t.Fatal(err)
	}
	plan, _, err := BindDataSubsetPlan(metadata, DataSubsetRequest{Schema: "main", Roots: []DataSubsetRoot{{Table: "orders"}}})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewDataSubset(context.Background(), db, plan, DataSubsetPreviewOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Complete {
		t.Fatal("a missing parent should make the preview incomplete")
	}
	if !seedHasIssue(preview.Issues, "RELATION_ORPHAN") {
		t.Fatalf("issues = %+v", preview.Issues)
	}
}
