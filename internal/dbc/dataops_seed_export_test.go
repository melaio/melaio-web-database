package dbc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func seedExport(t *testing.T, plan DataSeedPlan, format string) (string, ExportRes) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "seed."+format)
	res, err := ExportDataSeed(context.Background(), plan, DataSeedExportReq{Table: plan.Tables[0].Table, Format: format, Path: path}, nil)
	if err != nil {
		t.Fatalf("export %s: %v", format, err)
	}
	return path, res
}

func seedExportPlan(t *testing.T) DataSeedPlan {
	t.Helper()
	metadata := seedMetadata(t, `CREATE TABLE item (n INTEGER NOT NULL, price NUMERIC(10,2) NOT NULL, active BOOLEAN NOT NULL, note TEXT NOT NULL)`, "item")
	return seedPlan(t, metadata, DataSeedRequest{
		Seed: 7, Timezone: "UTC",
		Tables: []DataSeedTableRule{{
			Table: "item", Rows: 3,
			Columns: []DataSeedColumnGenerator{
				{Column: "n", Kind: "constant", Constant: seedStr("42")},
				{Column: "price", Kind: "constant", Constant: seedStr("12.50")},
				{Column: "active", Kind: "constant", Constant: seedStr("true")},
				{Column: "note", Kind: "constant", Constant: seedStr("O'Brien")},
			},
		}},
	})
}

// DBA-10: an export writes the values a run would insert, without a database.
func TestSeedExportJSONKeepsTypes(t *testing.T) {
	path, res := seedExport(t, seedExportPlan(t), FormatJSON)
	if res.Rows != 3 {
		t.Fatalf("exported %d rows, want 3", res.Rows)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("the file is not a JSON array: %v\n%s", err, raw)
	}
	if len(rows) != 3 {
		t.Fatalf("the file holds %d rows, want 3", len(rows))
	}
	row := rows[0]
	if row["n"] != float64(42) {
		t.Fatalf("n = %#v, want 42", row["n"])
	}
	if row["price"] != 12.5 {
		t.Fatalf("price = %#v, want 12.5", row["price"])
	}
	if row["active"] != true {
		t.Fatalf("active = %#v, want true", row["active"])
	}
	if row["note"] != "O'Brien" {
		t.Fatalf("note = %#v", row["note"])
	}
}

func TestSeedExportJSONLHasOneObjectPerLine(t *testing.T) {
	path, _ := seedExport(t, seedExportPlan(t), FormatJSONL)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("the file has %d lines, want 3", len(lines))
	}
	for _, line := range lines {
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("line %q is not an object: %v", line, err)
		}
	}
}

func TestSeedExportSQLWritesTypedLiterals(t *testing.T) {
	path, _ := seedExport(t, seedExportPlan(t), FormatInsert)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("the file has %d lines, want 3", len(lines))
	}
	want := `INSERT INTO "item" ("n", "price", "active", "note") VALUES (42, 12.50, TRUE, 'O''Brien');`
	if lines[0] != want {
		t.Fatalf("first statement:\n%s\nwant:\n%s", lines[0], want)
	}
}

func TestSeedExportRefusesStalePlanAndUnknownTable(t *testing.T) {
	plan := seedExportPlan(t)
	path := filepath.Join(t.TempDir(), "seed.json")
	stale := plan
	stale.Digest = "sha256:other"
	if _, err := ExportDataSeed(context.Background(), stale, DataSeedExportReq{Table: "item", Format: FormatJSON, Path: path}, nil); err == nil {
		t.Fatal("a plan that does not match its digest exported")
	}
	if _, err := ExportDataSeed(context.Background(), plan, DataSeedExportReq{Table: "missing", Format: FormatJSON, Path: path}, nil); err == nil {
		t.Fatal("a table outside the plan exported")
	}
	if _, err := ExportDataSeed(context.Background(), plan, DataSeedExportReq{Table: "item", Format: FormatCSV, Path: path}, nil); err == nil {
		t.Fatal("an unsupported format exported")
	}
}
