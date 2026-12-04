package dbc

import (
	"context"
	"testing"
)

func subsetTestInfo(name string, columns []Column, indexes []Index, details map[string]DataIndexDetails, fks []ForeignKey) DataSubsetTableMetadata {
	info := DataTableInfo{
		Table:        &TableInfo{Schema: "main", Name: name, Kind: "table", Columns: columns, Indexes: indexes, ForeignKeys: fks},
		Capabilities: DataCapabilities{Inspection: dataSupported("test")},
		IndexDetails: details,
	}
	fingerprint, err := dataMetadataFingerprint(SQLite, info)
	if err != nil {
		panic(err)
	}
	return DataSubsetTableMetadata{Schema: "main", Name: name, Table: &info, Fingerprint: fingerprint}
}

func subsetTestColumns(names ...string) []Column {
	columns := make([]Column, 0, len(names))
	for _, name := range names {
		columns = append(columns, Column{Name: name, Type: "integer"})
	}
	return columns
}

func subsetTestKey(name string, columns ...string) (Index, map[string]DataIndexDetails) {
	terms := make([]DataIndexTerm, 0, len(columns))
	for _, column := range columns {
		value := column
		terms = append(terms, DataIndexTerm{Column: &value})
	}
	return Index{Name: name, Columns: columns, Unique: true, Primary: true}, map[string]DataIndexDetails{name: {Terms: terms}}
}

func subsetTestMetadata(tables ...DataSubsetTableMetadata) DataSubsetMetadata {
	return DataSubsetMetadata{Version: dataSubsetMetadataVersion, Driver: SQLite, Schema: "main", Tables: tables}
}

func TestDataSubsetParentClosure(t *testing.T) {
	orderKey, orderDetails := subsetTestKey("orders_pkey", "id")
	customerKey, customerDetails := subsetTestKey("customers_pkey", "id")
	metadata := subsetTestMetadata(
		subsetTestInfo("orders", subsetTestColumns("id", "customer_id"), []Index{orderKey}, orderDetails, []ForeignKey{{Name: "orders_customer_fk", Columns: []string{"customer_id"}, RefTable: "customers", RefColumns: []string{"id"}}}),
		subsetTestInfo("customers", subsetTestColumns("id"), []Index{customerKey}, customerDetails, nil),
	)
	plan, assessment, err := BindDataSubsetPlan(metadata, DataSubsetRequest{Schema: "main", Roots: []DataSubsetRoot{{Table: "orders"}}})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	roles := map[string]string{}
	for _, table := range assessment.Tables {
		roles[table.Name] = table.Role
	}
	if roles["orders"] != "root" || roles["customers"] != "parent" {
		t.Fatalf("roles = %v", roles)
	}
	if len(plan.LoadOrder) != 2 || plan.Tables[plan.LoadOrder[0]].Name != "customers" {
		t.Fatalf("load order = %v", plan.LoadOrder)
	}
	if plan.Digest == "" {
		t.Fatal("plan has no digest")
	}
	if issues := VerifyDataSubsetPlan(plan, metadata); len(issues) != 0 {
		t.Fatalf("verify: %v", issues)
	}
}

func TestDataSubsetRootNeedsStableKey(t *testing.T) {
	metadata := subsetTestMetadata(subsetTestInfo("events", subsetTestColumns("id", "body"), nil, nil, nil))
	_, assessment, err := BindDataSubsetPlan(metadata, DataSubsetRequest{Schema: "main", Roots: []DataSubsetRoot{{Table: "events"}}})
	if err == nil {
		t.Fatal("bind should block a table without a stable key")
	}
	if !DataSubsetBlocked(assessment) {
		t.Fatal("assessment should be blocked")
	}
	if !seedHasIssue(assessment.Tables[0].Issues, "KEY_UNSTABLE") {
		t.Fatalf("issues = %v", assessment.Tables[0].Issues)
	}
}

func TestDataSubsetCycleIsReportedNotBlocked(t *testing.T) {
	key, details := subsetTestKey("employees_pkey", "id")
	metadata := subsetTestMetadata(subsetTestInfo("employees", subsetTestColumns("id", "manager_id"), []Index{key}, details, []ForeignKey{{Name: "employees_manager_fk", Columns: []string{"manager_id"}, RefTable: "employees", RefColumns: []string{"id"}}}))
	plan, assessment, err := BindDataSubsetPlan(metadata, DataSubsetRequest{Schema: "main", Roots: []DataSubsetRoot{{Table: "employees"}}})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	if !plan.Cyclic || !assessment.Cyclic {
		t.Fatal("a self relation should be reported as a cycle")
	}
	if len(plan.LoadOrder) != 0 {
		t.Fatalf("load order = %v", plan.LoadOrder)
	}
}

func TestDataSubsetIncludeChildren(t *testing.T) {
	customerKey, customerDetails := subsetTestKey("customers_pkey", "id")
	orderKey, orderDetails := subsetTestKey("orders_pkey", "id")
	metadata := subsetTestMetadata(
		subsetTestInfo("customers", subsetTestColumns("id"), []Index{customerKey}, customerDetails, nil),
		subsetTestInfo("orders", subsetTestColumns("id", "customer_id"), []Index{orderKey}, orderDetails, []ForeignKey{{Name: "orders_customer_fk", Columns: []string{"customer_id"}, RefTable: "customers", RefColumns: []string{"id"}}}),
	)
	plan, assessment, err := BindDataSubsetPlan(metadata, DataSubsetRequest{
		Schema:    "main",
		Roots:     []DataSubsetRoot{{Table: "customers"}},
		Relations: []DataSubsetRelation{{From: "orders", To: "customers", Mode: dataSubsetIncludeChildren}},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	roles := map[string]string{}
	for _, table := range assessment.Tables {
		roles[table.Name] = table.Role
	}
	if roles["orders"] != "child" {
		t.Fatalf("roles = %v", roles)
	}
	found := false
	for _, edge := range plan.Edges {
		if edge.Mode == dataSubsetIncludeChildren && edge.From == "orders" && edge.To == "customers" {
			found = true
		}
	}
	if !found {
		t.Fatalf("edges = %v", plan.Edges)
	}
}

func TestDataSubsetDepthCapBlocks(t *testing.T) {
	keyA, detailsA := subsetTestKey("a_pkey", "id")
	keyB, detailsB := subsetTestKey("b_pkey", "id")
	keyC, detailsC := subsetTestKey("c_pkey", "id")
	metadata := subsetTestMetadata(
		subsetTestInfo("a", subsetTestColumns("id", "b_id"), []Index{keyA}, detailsA, []ForeignKey{{Name: "a_b_fk", Columns: []string{"b_id"}, RefTable: "b", RefColumns: []string{"id"}}}),
		subsetTestInfo("b", subsetTestColumns("id", "c_id"), []Index{keyB}, detailsB, []ForeignKey{{Name: "b_c_fk", Columns: []string{"c_id"}, RefTable: "c", RefColumns: []string{"id"}}}),
		subsetTestInfo("c", subsetTestColumns("id"), []Index{keyC}, detailsC, nil),
	)
	_, assessment, err := BindDataSubsetPlan(metadata, DataSubsetRequest{Schema: "main", Roots: []DataSubsetRoot{{Table: "a"}}, Caps: DataSubsetCaps{MaxDepth: 1}})
	if err == nil {
		t.Fatal("bind should block when the depth cap cuts the closure")
	}
	if !DataSubsetBlocked(assessment) {
		t.Fatal("assessment should be blocked")
	}
	if !seedHasIssue(assessment.Issues, "CAP_DEPTH") {
		t.Fatalf("issues = %v", assessment.Issues)
	}
}

func TestDataSubsetAmbiguousRelationNeedsName(t *testing.T) {
	orderKey, orderDetails := subsetTestKey("orders_pkey", "id")
	customerKey, customerDetails := subsetTestKey("customers_pkey", "id")
	metadata := subsetTestMetadata(
		subsetTestInfo("orders", subsetTestColumns("id", "billing_id", "shipping_id"), []Index{orderKey}, orderDetails, []ForeignKey{
			{Name: "orders_billing_fk", Columns: []string{"billing_id"}, RefTable: "customers", RefColumns: []string{"id"}},
			{Name: "orders_shipping_fk", Columns: []string{"shipping_id"}, RefTable: "customers", RefColumns: []string{"id"}},
		}),
		subsetTestInfo("customers", subsetTestColumns("id"), []Index{customerKey}, customerDetails, nil),
	)
	_, assessment, err := BindDataSubsetPlan(metadata, DataSubsetRequest{
		Schema:    "main",
		Roots:     []DataSubsetRoot{{Table: "orders"}},
		Relations: []DataSubsetRelation{{From: "orders", To: "customers", Mode: dataSubsetExclude}},
	})
	if err == nil {
		t.Fatal("bind should block an ambiguous relation")
	}
	if !seedHasIssue(assessment.Issues, "RELATION_AMBIGUOUS") {
		t.Fatalf("issues = %v", assessment.Issues)
	}
}

func TestInspectDataSubsetFollowsParents(t *testing.T) {
	db := openTransferDB(t)
	run(t, db, `CREATE TABLE customers (id INTEGER PRIMARY KEY, name TEXT NOT NULL);
		CREATE TABLE orders (id INTEGER PRIMARY KEY, customer_id INTEGER NOT NULL REFERENCES customers(id), total INTEGER NOT NULL);`)
	metadata, err := InspectDataSubset(context.Background(), db, "", []string{"orders"})
	if err != nil {
		t.Fatal(err)
	}
	if len(metadata.Tables) != 2 {
		t.Fatalf("tables = %v", metadata.Tables)
	}
	if metadata.Truncated {
		t.Fatal("catalog walk should not be truncated")
	}
	plan, assessment, err := BindDataSubsetPlan(metadata, DataSubsetRequest{Schema: "main", Roots: []DataSubsetRoot{{Table: "orders"}}})
	if err != nil {
		t.Fatalf("bind: %v (%+v)", err, assessment)
	}
	if len(plan.Tables) != 2 {
		t.Fatalf("tables = %v", plan.Tables)
	}
}
