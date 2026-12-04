package dbc

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestAssessDataTransferMerge(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT, email TEXT)`)
	run(t, dst, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT, email TEXT);
CREATE UNIQUE INDEX item_email ON item(email)`)
	metadata, err := InspectDataTransfer(ctx, src, dst, DataTransferMetadataReq{Tables: []DataTransferTablePair{{Source: "item", Target: "item"}}})
	if err != nil {
		t.Fatal(err)
	}
	out := AssessDataTransfer(metadata, DataTransferOptions{WritePolicy: "merge", Tables: []DataTransferTableRule{{MatchKey: []string{"id"}}}})
	table := out.Tables[0]
	if table.State == "blocked" {
		t.Fatalf("merge was blocked: %+v", table)
	}
	if !slices.Equal(table.UpdateColumns, []string{"name", "email"}) {
		t.Errorf("update columns: %v", table.UpdateColumns)
	}
	if table.NullPolicy != "preserve_target" {
		t.Errorf("null policy: %q", table.NullPolicy)
	}
	if len(table.SecondaryKeys) != 1 || table.SecondaryKeys[0].Index != "item_email" || !slices.Equal(table.SecondaryKeys[0].Columns, []string{"email"}) {
		t.Errorf("secondary keys: %+v", table.SecondaryKeys)
	}
}

func TestAssessDataTransferMergeRejectsUnsafeUniqueIndex(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT, email TEXT)`)
	run(t, dst, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT, email TEXT);
CREATE UNIQUE INDEX item_email ON item(email) WHERE email IS NOT NULL`)
	metadata, err := InspectDataTransfer(ctx, src, dst, DataTransferMetadataReq{Tables: []DataTransferTablePair{{Source: "item", Target: "item"}}})
	if err != nil {
		t.Fatal(err)
	}
	out := AssessDataTransfer(metadata, DataTransferOptions{WritePolicy: "merge", Tables: []DataTransferTableRule{{MatchKey: []string{"id"}}}})
	if out.Tables[0].State != "blocked" {
		t.Fatalf("partial unique index was not blocked: %+v", out.Tables[0])
	}
	if !dataTransferAssessmentHasIssue(out, "CAPABILITY_UNSUPPORTED") && !dataTransferAssessmentHasIssue(out, "METADATA_INCOMPLETE") {
		t.Errorf("missing blocker: %+v", out.Tables[0].Issues)
	}
}

func TestExecuteDataTransferSkipAndMerge(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT, email TEXT);
INSERT INTO item VALUES (1,'a','a@x'),(2,'b','b@x'),(3,'c','c@x')`)
	run(t, dst, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT, email TEXT);
CREATE UNIQUE INDEX item_email ON item(email);
INSERT INTO item VALUES (2,'old','b@x'),(20,'other','z@x')`)
	options := DataTransferOptions{WritePolicy: "insert_skip_existing", Tables: []DataTransferTableRule{{MatchKey: []string{"id"}}}}
	plan, _ := dataTransferPlanFor(t, src, dst, options)
	res, err := ExecuteDataTransfer(ctx, src, dst, plan, DataTransferExecOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.WriteOutcome != "complete" || res.Tables[0].Inserted != 2 || res.Tables[0].Skipped != 1 {
		t.Fatalf("skip result: %+v", res)
	}
	if got := dataTransferCell(t, dst, "SELECT name FROM item WHERE id = 2"); got != "old" {
		t.Errorf("skip changed the target: %q", got)
	}
	options.WritePolicy = "merge"
	plan, _ = dataTransferPlanFor(t, src, dst, options)
	res, err = ExecuteDataTransfer(ctx, src, dst, plan, DataTransferExecOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Tables[0].Updated != 1 || res.Tables[0].Unchanged != 2 {
		t.Fatalf("merge result: %+v", res)
	}
	if got := dataTransferCell(t, dst, "SELECT name FROM item WHERE id = 2"); got != "b" {
		t.Errorf("merge did not update: %q", got)
	}
}

func TestExecuteDataTransferSecondaryUniqueConflict(t *testing.T) {
	ctx := context.Background()
	for _, test := range []struct {
		name   string
		source string
		target string
	}{
		{"insert", "INSERT INTO item VALUES (10,'new','a@example.com')", "INSERT INTO item VALUES (20,'other','a@example.com')"},
		{"update", "INSERT INTO item VALUES (10,'new','a@example.com')", "INSERT INTO item VALUES (10,'old','old@x'),(20,'other','a@example.com')"},
	} {
		t.Run(test.name, func(t *testing.T) {
			src, dst := openTransferDB(t), openTransferDB(t)
			run(t, src, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT, email TEXT); `+test.source)
			run(t, dst, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT, email TEXT);
CREATE UNIQUE INDEX item_email ON item(email); `+test.target)
			options := DataTransferOptions{WritePolicy: "merge", Tables: []DataTransferTableRule{{MatchKey: []string{"id"}}}}
			plan, _ := dataTransferPlanFor(t, src, dst, options)
			res, err := ExecuteDataTransfer(ctx, src, dst, plan, DataTransferExecOptions{}, nil)
			if err == nil || !strings.Contains(err.Error(), "SECONDARY_UNIQUE_CONFLICT") {
				t.Fatalf("error %v, result %+v", err, res)
			}
			if got := dataTransferCell(t, dst, "SELECT name FROM item WHERE id = 20"); got != "other" {
				t.Errorf("row 20 changed: %q", got)
			}
			if len(res.Issues) == 0 || res.Issues[0].Table != "item" || res.Issues[0].Batch != 1 || res.Issues[0].Constraint != "item_email" {
				t.Fatalf("issue = %+v, want table item, batch 1, constraint item_email", res.Issues)
			}
			if test.name == "update" {
				if got := dataTransferCell(t, dst, "SELECT name FROM item WHERE id = 10"); got != "old" {
					t.Errorf("row 10 changed: %q", got)
				}
			}
		})
	}
}

func TestExecuteDataTransferReplace(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT);
INSERT INTO item VALUES (1,'a'),(2,'b')`)
	run(t, dst, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT);
INSERT INTO item VALUES (7,'old'),(8,'older')`)
	plan, _ := dataTransferPlanFor(t, src, dst, DataTransferOptions{WritePolicy: "replace_table"})
	res, err := ExecuteDataTransfer(ctx, src, dst, plan, DataTransferExecOptions{BatchRows: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.WriteOutcome != "complete" || res.Tables[0].Inserted != 2 || res.Tables[0].Deleted != 2 {
		t.Fatalf("replace result: %+v", res)
	}
	if got := dataTransferCell(t, dst, "SELECT group_concat(id) FROM item"); got != "1,2" {
		t.Errorf("target rows = %q, want 1,2", got)
	}
}

func TestExecuteDataTransferReplaceFailureRestoresTheOldRows(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT);
INSERT INTO item VALUES (1,'a'),(2,NULL)`)
	run(t, dst, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT NOT NULL);
INSERT INTO item VALUES (7,'keep')`)
	plan, _ := dataTransferPlanFor(t, src, dst, DataTransferOptions{WritePolicy: "replace_table"})
	res, err := ExecuteDataTransfer(ctx, src, dst, plan, DataTransferExecOptions{BatchRows: 10}, nil)
	if err == nil {
		t.Fatal("a NULL in a NOT NULL target column was accepted")
	}
	if res.WriteOutcome != "none" {
		t.Fatalf("outcome = %q, want none: the DELETE and the load rolled back together", res.WriteOutcome)
	}
	if got := dataTransferCell(t, dst, "SELECT group_concat(id) FROM item"); got != "7" {
		t.Errorf("target rows = %q, want the old row 7", got)
	}
	if got := dataTransferCell(t, dst, "SELECT name FROM item WHERE id = 7"); got != "keep" {
		t.Errorf("old row changed: %q", got)
	}
}

func TestAssessDataTransferReplaceBlocksAReferencingTable(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT)`)
	run(t, dst, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT);
CREATE TABLE child (id INTEGER PRIMARY KEY, item_id INTEGER REFERENCES item(id))`)
	metadata, err := InspectDataTransfer(ctx, src, dst, DataTransferMetadataReq{Tables: []DataTransferTablePair{{Source: "item", Target: "item"}}})
	if err != nil {
		t.Fatal(err)
	}
	out := AssessDataTransfer(metadata, DataTransferOptions{WritePolicy: "replace_table"})
	if !dataTransferAssessmentHasIssue(out, "FK_DEPENDENCY_UNVERIFIED") {
		t.Fatalf("a table outside the selection references the target; issues = %+v", out.Tables[0].Issues)
	}
	if out.Tables[0].State != "blocked" {
		t.Fatalf("state = %q, want blocked", out.Tables[0].State)
	}
}

func TestAssessDataTransferReplaceBlocksTriggers(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT)`)
	run(t, dst, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT);
CREATE TABLE audit (id INTEGER);
CREATE TRIGGER item_deleted AFTER DELETE ON item BEGIN INSERT INTO audit VALUES (old.id); END`)
	metadata, err := InspectDataTransfer(ctx, src, dst, DataTransferMetadataReq{Tables: []DataTransferTablePair{{Source: "item", Target: "item"}}})
	if err != nil {
		t.Fatal(err)
	}
	out := AssessDataTransfer(metadata, DataTransferOptions{WritePolicy: "replace_table"})
	if !dataTransferAssessmentHasIssue(out, "TRIGGER_EFFECT_UNVERIFIED") {
		t.Fatalf("an active DELETE trigger must block replace; issues = %+v", out.Tables[0].Issues)
	}
}

func TestExecuteDataTransferSourceDuplicate(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, `CREATE TABLE item (id INTEGER, name TEXT, email TEXT);
INSERT INTO item VALUES (1,'a','a@x'),(1,'b','b@x')`)
	run(t, dst, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT, email TEXT);
CREATE UNIQUE INDEX item_email ON item(email)`)
	options := DataTransferOptions{WritePolicy: "merge", Tables: []DataTransferTableRule{{MatchKey: []string{"id"}}}}
	plan, _ := dataTransferPlanFor(t, src, dst, options)
	res, err := ExecuteDataTransfer(ctx, src, dst, plan, DataTransferExecOptions{}, nil)
	if err == nil || !strings.Contains(err.Error(), "SOURCE_KEY_DUPLICATE") {
		t.Fatalf("error %v, result %+v", err, res)
	}
	if got := dataTransferCell(t, dst, "SELECT COUNT(*) FROM item"); got != "0" {
		t.Errorf("rolled-back batch left rows: %q", got)
	}
}

func TestExecuteDataTransferReportsRolledBackRows(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT);
INSERT INTO item VALUES (1,'a'),(2,NULL),(3,'c')`)
	run(t, dst, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`)
	plan, _ := dataTransferPlanFor(t, src, dst, DataTransferOptions{WritePolicy: "insert"})
	res, err := ExecuteDataTransfer(ctx, src, dst, plan, DataTransferExecOptions{BatchRows: 10}, nil)
	if err == nil {
		t.Fatal("a NULL in a NOT NULL target column was accepted")
	}
	if res.WriteOutcome != "none" {
		t.Fatalf("outcome = %q, want none", res.WriteOutcome)
	}
	if got := res.Tables[0].RolledBack; got != 1 {
		t.Fatalf("rolled back = %d, want 1 (row 1 was written, then the batch rolled back)", got)
	}
	if len(res.Issues) == 0 || res.Issues[0].Code != "COLUMN_REQUIRED" || res.Issues[0].Table != "item" || res.Issues[0].Batch != 1 {
		t.Fatalf("issue = %+v, want COLUMN_REQUIRED on item batch 1", res.Issues)
	}
	if got := dataTransferCell(t, dst, "SELECT COUNT(*) FROM item"); got != "0" {
		t.Errorf("target rows = %q, want 0", got)
	}
}

func dataTransferPlanFor(t *testing.T, src, dst *DB, options DataTransferOptions, pairs ...DataTransferTablePair) (DataTransferPlan, DataTransferMetadata) {
	t.Helper()
	if len(pairs) == 0 {
		pairs = []DataTransferTablePair{{Source: "item", Target: "item"}}
	}
	metadata, err := InspectDataTransfer(context.Background(), src, dst, DataTransferMetadataReq{Tables: pairs})
	if err != nil {
		t.Fatal(err)
	}
	plan, assessment, err := BindDataTransferPlan(metadata, options)
	if err != nil {
		t.Fatalf("bind transfer plan: %v: %+v", err, assessment)
	}
	return plan, metadata
}

func dataTransferCell(t *testing.T, db *DB, query string) string {
	t.Helper()
	var value any
	if err := db.sql.QueryRowContext(context.Background(), query).Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value == nil {
		return "<null>"
	}
	return fmt.Sprint(value)
}
