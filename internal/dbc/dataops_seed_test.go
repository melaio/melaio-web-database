package dbc

import (
	"context"
	"reflect"
	"testing"
)

func seedInt(value int) *int           { return &value }
func seedInt64(value int64) *int64     { return &value }
func seedFloat(value float64) *float64 { return &value }
func seedStr(value string) *string     { return &value }

func seedMetadata(t *testing.T, ddl string, tables ...string) DataSeedMetadata {
	t.Helper()
	db := openTransferDB(t)
	run(t, db, ddl)
	metadata, err := InspectDataSeed(context.Background(), db, "", tables)
	if err != nil {
		t.Fatal(err)
	}
	return metadata
}

func seedPlan(t *testing.T, metadata DataSeedMetadata, req DataSeedRequest) DataSeedPlan {
	t.Helper()
	plan, assessment, err := BindDataSeedPlan(metadata, req)
	if err != nil {
		t.Fatalf("bind: %v (%+v)", err, assessment)
	}
	return plan
}

func seedHasIssue(issues []DataTransferIssue, code string) bool {
	for _, issue := range issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}

// T25: the same seed and generator version produce the same values however the
// rows are generated; batch boundaries and order do not participate.
func TestSeedValuesIgnoreGenerationOrder(t *testing.T) {
	metadata := seedMetadata(t, `CREATE TABLE item (id INTEGER PRIMARY KEY, code TEXT NOT NULL, amount INTEGER NOT NULL, note TEXT);
CREATE UNIQUE INDEX item_code ON item(code)`, "item")
	plan := seedPlan(t, metadata, DataSeedRequest{
		Seed: 42, Timezone: "Asia/Ho_Chi_Minh",
		Tables: []DataSeedTableRule{{
			Table: "item", Rows: 120,
			Columns: []DataSeedColumnGenerator{
				{Column: "code", Kind: "text", Length: seedInt(8)},
				{Column: "amount", Kind: "sequence", Start: seedInt64(1), Step: seedInt64(3)},
				{Column: "note", Kind: "text", Length: seedInt(20)},
			},
		}},
	})
	gen, err := newDataSeedGen(plan)
	if err != nil {
		t.Fatal(err)
	}
	table := plan.Tables[0]
	forward := make([][]*string, table.Rows)
	for row := 0; row < table.Rows; row++ {
		values, err := dataSeedRow(gen, table, row)
		if err != nil {
			t.Fatal(err)
		}
		forward[row] = values
	}
	reverse := make([][]*string, table.Rows)
	for row := table.Rows - 1; row >= 0; row-- {
		values, err := dataSeedRow(gen, table, row)
		if err != nil {
			t.Fatal(err)
		}
		reverse[row] = values
	}
	if !reflect.DeepEqual(forward, reverse) {
		t.Fatal("values changed with generation order")
	}
	seen := map[string]bool{}
	for _, values := range forward {
		if values[0] == nil {
			t.Fatal("the unique code is NULL")
		}
		if seen[*values[0]] {
			t.Fatalf("duplicate code %q", *values[0])
		}
		seen[*values[0]] = true
	}
}

// T26: a preview is a window on the same stream; it neither advances it nor
// changes what a later run reads.
func TestSeedPreviewDoesNotAdvanceStream(t *testing.T) {
	metadata := seedMetadata(t, `CREATE TABLE item (id INTEGER PRIMARY KEY, code TEXT NOT NULL);
CREATE UNIQUE INDEX item_code ON item(code)`, "item")
	plan := seedPlan(t, metadata, DataSeedRequest{
		Seed: 7,
		Tables: []DataSeedTableRule{{
			Table: "item", Rows: 120,
			Columns: []DataSeedColumnGenerator{{Column: "code", Kind: "text", Length: seedInt(10)}},
		}},
	})
	gen, err := newDataSeedGen(plan)
	if err != nil {
		t.Fatal(err)
	}
	first, err := PreviewDataSeed(plan)
	if err != nil {
		t.Fatal(err)
	}
	second, err := PreviewDataSeed(plan)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("two previews of the same plan differ")
	}
	preview := first.Tables[0]
	if preview.Total != 120 || len(preview.Rows) != maxDataSeedPreviewRows || !preview.Truncated {
		t.Fatalf("preview window: total=%d rows=%d truncated=%v", preview.Total, len(preview.Rows), preview.Truncated)
	}
	for row, values := range preview.Rows {
		generated, err := dataSeedRow(gen, plan.Tables[0], row)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(values, generated) {
			t.Fatalf("preview row %d differs from the run stream", row)
		}
	}
}

// T27: an unsatisfiable unique domain is a finite analysis error; no loop and
// no silent row reduction.
func TestSeedUniqueEnumDomainTooSmall(t *testing.T) {
	metadata := seedMetadata(t, `CREATE TABLE pick (id INTEGER PRIMARY KEY, kind TEXT NOT NULL);
CREATE UNIQUE INDEX pick_kind ON pick(kind)`, "pick")
	_, assessment, err := BindDataSeedPlan(metadata, DataSeedRequest{
		Seed: 9,
		Tables: []DataSeedTableRule{{
			Table: "pick", Rows: 10,
			Columns: []DataSeedColumnGenerator{{Column: "kind", Kind: "enum", Values: []string{"a", "b", "c"}}},
		}},
	})
	if err == nil {
		t.Fatal("an unsatisfiable unique enum was accepted")
	}
	if !DataSeedBlocked(assessment) {
		t.Fatal("the assessment is not blocked")
	}
	if !seedHasIssue(assessment.Tables[0].Issues, "GENERATOR_UNSATISFIABLE") {
		t.Fatalf("no GENERATOR_UNSATISFIABLE issue: %+v", assessment.Tables[0].Issues)
	}
}

func TestSeedUniqueIntegerDomainTooSmall(t *testing.T) {
	metadata := seedMetadata(t, `CREATE TABLE num (id INTEGER PRIMARY KEY, n INTEGER NOT NULL);
CREATE UNIQUE INDEX num_n ON num(n)`, "num")
	_, assessment, err := BindDataSeedPlan(metadata, DataSeedRequest{
		Seed: 9,
		Tables: []DataSeedTableRule{{
			Table: "num", Rows: 5,
			Columns: []DataSeedColumnGenerator{{
				Column: "n", Kind: "number", Min: seedFloat(1), Max: seedFloat(3),
			}},
		}},
	})
	if err == nil {
		t.Fatal("an unsatisfiable unique integer range was accepted")
	}
	if !seedHasIssue(assessment.Tables[0].Issues, "GENERATOR_UNSATISFIABLE") {
		t.Fatalf("no GENERATOR_UNSATISFIABLE issue: %+v", assessment.Tables[0].Issues)
	}
}

func TestSeedUniqueEnumFillsItsDomain(t *testing.T) {
	metadata := seedMetadata(t, `CREATE TABLE pick (id INTEGER PRIMARY KEY, kind TEXT NOT NULL);
CREATE UNIQUE INDEX pick_kind ON pick(kind)`, "pick")
	plan := seedPlan(t, metadata, DataSeedRequest{
		Seed: 9,
		Tables: []DataSeedTableRule{{
			Table: "pick", Rows: 3,
			Columns: []DataSeedColumnGenerator{{Column: "kind", Kind: "enum", Values: []string{"a", "b", "c"}}},
		}},
	})
	preview, err := PreviewDataSeed(plan)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, values := range preview.Tables[0].Rows {
		if values[0] == nil || seen[*values[0]] {
			t.Fatalf("unique enum value %v", values[0])
		}
		seen[*values[0]] = true
	}
	if len(seen) != 3 {
		t.Fatalf("generated %d distinct values", len(seen))
	}
}

func seedTablePreview(t *testing.T, preview DataSeedPreview, name string) DataSeedTablePreview {
	t.Helper()
	for _, table := range preview.Tables {
		if table.Table == name {
			return table
		}
	}
	t.Fatalf("table %q is not in the preview", name)
	return DataSeedTablePreview{}
}

func seedTablePlanOf(t *testing.T, assessment DataSeedAssessment, name string) DataSeedTablePlan {
	t.Helper()
	for _, table := range assessment.Tables {
		if table.Table == name {
			return table
		}
	}
	t.Fatalf("table %q is not in the assessment", name)
	return DataSeedTablePlan{}
}

// DBA-10: a users -> orders -> items recipe generates children whose foreign
// keys are keys the parent generator actually produced, and perParent decides
// how many children each parent gets.
func TestSeedRelationsKeepForeignKeysValid(t *testing.T) {
	metadata := seedMetadata(t, `CREATE TABLE users (
  id INTEGER PRIMARY KEY,
  email TEXT NOT NULL
);
CREATE UNIQUE INDEX users_email ON users(email);
CREATE TABLE orders (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL,
  code TEXT NOT NULL,
  FOREIGN KEY (user_id) REFERENCES users(id)
);
CREATE UNIQUE INDEX orders_code ON orders(code);
CREATE TABLE items (
  id INTEGER PRIMARY KEY,
  order_id INTEGER NOT NULL,
  sku TEXT NOT NULL,
  FOREIGN KEY (order_id) REFERENCES orders(id)
);
CREATE UNIQUE INDEX items_sku ON items(sku)`, "users", "orders", "items")
	plan := seedPlan(t, metadata, DataSeedRequest{
		Seed: 11, Timezone: "UTC",
		Tables: []DataSeedTableRule{
			{
				Table: "items", PerParent: &DataSeedPerParent{Table: "orders", Min: 1, Max: 2},
				Columns: []DataSeedColumnGenerator{
					{Column: "id", Kind: "sequence", Start: seedInt64(5000), Step: seedInt64(1)},
					{Column: "order_id", Kind: "relation", RefTable: "orders", RefColumn: "id"},
					{Column: "sku", Kind: "text", Length: seedInt(8)},
				},
			},
			{
				Table: "orders", PerParent: &DataSeedPerParent{Table: "users", Min: 1, Max: 3},
				Columns: []DataSeedColumnGenerator{
					{Column: "id", Kind: "sequence", Start: seedInt64(1000), Step: seedInt64(1)},
					{Column: "user_id", Kind: "relation", RefTable: "users", RefColumn: "id"},
					{Column: "code", Kind: "text", Length: seedInt(8)},
				},
			},
			{
				Table: "users", Rows: 4,
				Columns: []DataSeedColumnGenerator{
					{Column: "id", Kind: "sequence", Start: seedInt64(100), Step: seedInt64(1)},
					{Column: "email", Kind: "text", Length: seedInt(10)},
				},
			},
		},
	})
	if len(plan.Tables) != 3 || plan.Tables[0].Table != "users" || plan.Tables[1].Table != "orders" || plan.Tables[2].Table != "items" {
		t.Fatalf("tables are not parent-first: %+v", plan.Tables)
	}
	preview, err := PreviewDataSeed(plan)
	if err != nil {
		t.Fatal(err)
	}
	again, err := PreviewDataSeed(plan)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(preview, again) {
		t.Fatal("two previews of the same relation plan differ")
	}
	users := seedTablePreview(t, preview, "users")
	orders := seedTablePreview(t, preview, "orders")
	items := seedTablePreview(t, preview, "items")
	userIDs := map[string]bool{}
	for _, row := range users.Rows {
		if row[0] == nil {
			t.Fatal("a generated user id is NULL")
		}
		userIDs[*row[0]] = true
	}
	if len(userIDs) != 4 {
		t.Fatalf("generated %d user ids", len(userIDs))
	}
	perUser := map[string]int{}
	orderIDs := map[string]bool{}
	for _, row := range orders.Rows {
		if row[0] == nil || row[1] == nil {
			t.Fatal("an order has a NULL key")
		}
		if !userIDs[*row[1]] {
			t.Fatalf("order references user %q, which was not generated", *row[1])
		}
		perUser[*row[1]]++
		orderIDs[*row[0]] = true
	}
	for id := range userIDs {
		if perUser[id] < 1 || perUser[id] > 3 {
			t.Fatalf("user %q got %d orders", id, perUser[id])
		}
	}
	for _, row := range items.Rows {
		if row[1] == nil || !orderIDs[*row[1]] {
			t.Fatalf("item references order %v, which was not generated", row[1])
		}
	}
	if orders.Total != len(orders.Rows) || items.Total != len(items.Rows) {
		t.Fatalf("perParent totals do not match the generated rows: orders %d/%d items %d/%d", orders.Total, len(orders.Rows), items.Total, len(items.Rows))
	}
}

func TestSeedRelationToDatabaseKeyIsBlocked(t *testing.T) {
	metadata := seedMetadata(t, `CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT NOT NULL);
CREATE TABLE orders (id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL, FOREIGN KEY (user_id) REFERENCES users(id))`, "users", "orders")
	_, assessment, err := BindDataSeedPlan(metadata, DataSeedRequest{
		Seed: 3,
		Tables: []DataSeedTableRule{
			{Table: "users", Rows: 2, Columns: []DataSeedColumnGenerator{{Column: "email", Kind: "text", Length: seedInt(8)}}},
			{Table: "orders", Rows: 2, Columns: []DataSeedColumnGenerator{
				{Column: "id", Kind: "sequence"},
				{Column: "user_id", Kind: "relation", RefTable: "users", RefColumn: "id"},
			}},
		},
	})
	if err == nil {
		t.Fatal("a relation to a database-generated key was accepted")
	}
	orders := seedTablePlanOf(t, assessment, "orders")
	if !seedHasIssue(orders.Issues, "CAPABILITY_UNSUPPORTED") {
		t.Fatalf("no CAPABILITY_UNSUPPORTED issue: %+v", orders.Issues)
	}
}

func TestSeedRelationCycleIsBlocked(t *testing.T) {
	metadata := seedMetadata(t, `CREATE TABLE a (id INTEGER PRIMARY KEY, b_id INTEGER NOT NULL, FOREIGN KEY (b_id) REFERENCES b(id));
CREATE TABLE b (id INTEGER PRIMARY KEY, a_id INTEGER NOT NULL, FOREIGN KEY (a_id) REFERENCES a(id))`, "a", "b")
	_, assessment, err := BindDataSeedPlan(metadata, DataSeedRequest{
		Seed: 5,
		Tables: []DataSeedTableRule{
			{Table: "a", Rows: 2, Columns: []DataSeedColumnGenerator{
				{Column: "id", Kind: "sequence"},
				{Column: "b_id", Kind: "relation", RefTable: "b", RefColumn: "id"},
			}},
			{Table: "b", Rows: 2, Columns: []DataSeedColumnGenerator{
				{Column: "id", Kind: "sequence"},
				{Column: "a_id", Kind: "relation", RefTable: "a", RefColumn: "id"},
			}},
		},
	})
	if err == nil {
		t.Fatal("a relation cycle was accepted")
	}
	if !seedHasIssue(assessment.Issues, "INVALID_SEED_CONFIG") {
		t.Fatalf("no cycle issue: %+v", assessment.Issues)
	}
}

func TestSeedRelationRequiresForeignKey(t *testing.T) {
	metadata := seedMetadata(t, `CREATE TABLE users (id INTEGER PRIMARY KEY);
CREATE TABLE orders (id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL)`, "users", "orders")
	_, assessment, err := BindDataSeedPlan(metadata, DataSeedRequest{
		Seed: 4,
		Tables: []DataSeedTableRule{
			{Table: "users", Rows: 2, Columns: []DataSeedColumnGenerator{{Column: "id", Kind: "sequence"}}},
			{Table: "orders", Rows: 2, Columns: []DataSeedColumnGenerator{
				{Column: "id", Kind: "sequence"},
				{Column: "user_id", Kind: "relation", RefTable: "users", RefColumn: "id"},
			}},
		},
	})
	if err == nil {
		t.Fatal("a relation without a foreign key was accepted")
	}
	orders := seedTablePlanOf(t, assessment, "orders")
	if !seedHasIssue(orders.Issues, "MATCH_KEY_INVALID") {
		t.Fatalf("no MATCH_KEY_INVALID issue: %+v", orders.Issues)
	}
}

func TestSeedPerParentRequiresRelation(t *testing.T) {
	metadata := seedMetadata(t, `CREATE TABLE users (id INTEGER PRIMARY KEY);
CREATE TABLE orders (id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL, FOREIGN KEY (user_id) REFERENCES users(id))`, "users", "orders")
	_, assessment, err := BindDataSeedPlan(metadata, DataSeedRequest{
		Seed: 6,
		Tables: []DataSeedTableRule{
			{Table: "users", Rows: 2, Columns: []DataSeedColumnGenerator{{Column: "id", Kind: "sequence"}}},
			{Table: "orders", PerParent: &DataSeedPerParent{Table: "users", Min: 1, Max: 2}, Columns: []DataSeedColumnGenerator{
				{Column: "id", Kind: "sequence"},
				{Column: "user_id", Kind: "sequence"},
			}},
		},
	})
	if err == nil {
		t.Fatal("perParent without a relation was accepted")
	}
	orders := seedTablePlanOf(t, assessment, "orders")
	if !seedHasIssue(orders.Issues, "INVALID_SEED_CONFIG") {
		t.Fatalf("no INVALID_SEED_CONFIG issue: %+v", orders.Issues)
	}
}

func TestSeedExecutorPolicies(t *testing.T) {
	ctx := context.Background()
	db := openTransferDB(t)
	run(t, db, `CREATE TABLE person (
  id INTEGER PRIMARY KEY,
  email TEXT NOT NULL,
  name TEXT NOT NULL
);
CREATE UNIQUE INDEX person_email ON person(email)`)
	metadata, err := InspectDataSeed(ctx, db, "", []string{"person"})
	if err != nil {
		t.Fatal(err)
	}
	build := func(policy string, match []string, name DataSeedColumnGenerator) DataSeedPlan {
		return seedPlan(t, metadata, DataSeedRequest{
			Seed: 1,
			Tables: []DataSeedTableRule{{
				Table: "person", Rows: 3, WritePolicy: policy, MatchKey: match,
				Columns: []DataSeedColumnGenerator{
					{Column: "id", Kind: "sequence", Start: seedInt64(1), Step: seedInt64(1)},
					{Column: "email", Kind: "fixture", Fixture: []*string{seedStr("a@x"), seedStr("b@x"), seedStr("c@x")}},
					name,
				},
			}},
		})
	}
	inserted := build("insert", nil, DataSeedColumnGenerator{Column: "name", Kind: "text", Length: seedInt(8)})
	res, err := ExecuteDataSeed(ctx, db, inserted, DataSeedExecOptions{}, nil)
	if err != nil {
		t.Fatalf("insert: %v (%+v)", err, res)
	}
	if res.WriteOutcome != "complete" || res.Tables[0].Inserted != 3 {
		t.Fatalf("insert result: %+v", res)
	}
	skipped := build("insert_skip_existing", []string{"email"}, DataSeedColumnGenerator{Column: "name", Kind: "text", Length: seedInt(8)})
	res, err = ExecuteDataSeed(ctx, db, skipped, DataSeedExecOptions{}, nil)
	if err != nil {
		t.Fatalf("skip: %v (%+v)", err, res)
	}
	if res.Tables[0].Skipped != 3 || res.Tables[0].Inserted != 0 {
		t.Fatalf("skip result: %+v", res.Tables[0])
	}
	merged := build("merge", []string{"email"}, DataSeedColumnGenerator{Column: "name", Kind: "constant", Constant: seedStr("changed")})
	res, err = ExecuteDataSeed(ctx, db, merged, DataSeedExecOptions{}, nil)
	if err != nil {
		t.Fatalf("merge: %v (%+v)", err, res)
	}
	if res.Tables[0].Updated != 3 {
		t.Fatalf("merge result: %+v", res.Tables[0])
	}
	rows, err := db.maps(ctx, "SELECT email, name FROM person ORDER BY email")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("person has %d rows", len(rows))
	}
	for _, row := range rows {
		if str(row["name"]) != "changed" {
			t.Fatalf("row %v was not merged", row)
		}
	}
	res, err = ExecuteDataSeed(ctx, db, merged, DataSeedExecOptions{}, nil)
	if err != nil {
		t.Fatalf("merge again: %v (%+v)", err, res)
	}
	if res.Tables[0].Unchanged != 3 || res.Tables[0].Updated != 0 {
		t.Fatalf("second merge result: %+v", res.Tables[0])
	}
}

func TestSeedExecutorWritesRelatedRows(t *testing.T) {
	ctx := context.Background()
	db := openTransferDB(t)
	run(t, db, `CREATE TABLE users (
  id INTEGER PRIMARY KEY,
  email TEXT NOT NULL
);
CREATE UNIQUE INDEX users_email ON users(email);
CREATE TABLE orders (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL,
  code TEXT NOT NULL,
  FOREIGN KEY (user_id) REFERENCES users(id)
);
CREATE UNIQUE INDEX orders_code ON orders(code);`)
	metadata, err := InspectDataSeed(ctx, db, "", []string{"users", "orders"})
	if err != nil {
		t.Fatal(err)
	}
	plan := seedPlan(t, metadata, DataSeedRequest{
		Seed: 12,
		Tables: []DataSeedTableRule{
			{Table: "orders", PerParent: &DataSeedPerParent{Table: "users", Min: 1, Max: 2}, Columns: []DataSeedColumnGenerator{
				{Column: "id", Kind: "sequence", Start: seedInt64(1000), Step: seedInt64(1)},
				{Column: "user_id", Kind: "relation", RefTable: "users", RefColumn: "id"},
				{Column: "code", Kind: "text", Length: seedInt(8)},
			}},
			{Table: "users", Rows: 3, Columns: []DataSeedColumnGenerator{
				{Column: "id", Kind: "sequence", Start: seedInt64(100), Step: seedInt64(1)},
				{Column: "email", Kind: "text", Length: seedInt(10)},
			}},
		},
	})
	res, err := ExecuteDataSeed(ctx, db, plan, DataSeedExecOptions{}, nil)
	if err != nil {
		t.Fatalf("seed: %v (%+v)", err, res)
	}
	if res.WriteOutcome != "complete" {
		t.Fatalf("outcome: %+v", res)
	}
	users, err := db.maps(ctx, "SELECT id FROM users")
	if err != nil {
		t.Fatal(err)
	}
	orders, err := db.maps(ctx, "SELECT user_id FROM orders")
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 3 || len(orders) == 0 {
		t.Fatalf("users=%d orders=%d", len(users), len(orders))
	}
	ids := map[string]bool{}
	for _, row := range users {
		ids[str(row["id"])] = true
	}
	for _, row := range orders {
		if !ids[str(row["user_id"])] {
			t.Fatalf("order references user %v, which was not written", row["user_id"])
		}
	}
}

func TestSeedExecutorRollsBackFailedBatch(t *testing.T) {
	ctx := context.Background()
	db := openTransferDB(t)
	run(t, db, `CREATE TABLE item (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL CHECK (name <> 'bad')
)`)
	metadata, err := InspectDataSeed(ctx, db, "", []string{"item"})
	if err != nil {
		t.Fatal(err)
	}
	plan := seedPlan(t, metadata, DataSeedRequest{
		Seed: 2,
		Tables: []DataSeedTableRule{{
			Table: "item", Rows: 3,
			Columns: []DataSeedColumnGenerator{
				{Column: "id", Kind: "sequence", Start: seedInt64(1), Step: seedInt64(1)},
				{Column: "name", Kind: "constant", Constant: seedStr("bad")},
			},
		}},
	})
	res, err := ExecuteDataSeed(ctx, db, plan, DataSeedExecOptions{}, nil)
	if err == nil {
		t.Fatal("a CHECK violation was accepted")
	}
	if res.WriteOutcome != "none" {
		t.Fatalf("outcome: %+v", res)
	}
	if res.Tables[0].RolledBack != 1 {
		t.Fatalf("rolled back %d rows", res.Tables[0].RolledBack)
	}
	rows, err := db.maps(ctx, "SELECT id FROM item")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("item has %d rows", len(rows))
	}
}
