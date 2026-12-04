package dbc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInspectDataTransferReadOnly(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, "CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO item VALUES (1, 'source')")
	run(t, dst, "CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT); CREATE TABLE audit (id INTEGER); INSERT INTO item VALUES (2, 'target')")
	if _, err := dst.sql.ExecContext(ctx, "CREATE TRIGGER item_added AFTER INSERT ON item BEGIN INSERT INTO audit VALUES (NEW.id); END"); err != nil {
		t.Fatal(err)
	}
	version := func(db *DB) int {
		t.Helper()
		var value int
		if err := db.sql.QueryRowContext(ctx, "PRAGMA schema_version").Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	sourceVersion, targetVersion := version(src), version(dst)
	req := DataTransferMetadataReq{Tables: []DataTransferTablePair{{Source: "item", Target: "item"}}}
	got, err := InspectDataTransfer(ctx, src, dst, req)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != dataTransferMetadataVersion || got.Driver != SQLite || got.SrcSchema != "main" || got.DstSchema != "main" || len(got.Tables) != 1 {
		t.Fatalf("metadata collection: %+v", got)
	}
	pair := got.Tables[0]
	if pair.Source == nil || pair.Target == nil || pair.SourceFingerprint == "" || pair.TargetFingerprint == "" || pair.SourceFingerprint == pair.TargetFingerprint {
		t.Fatalf("source/target schema observations: %+v", pair)
	}
	if pair.Source.Capabilities.Checks.Status != DataUnknown || pair.Target.Capabilities.Permissions.Status != DataUnknown {
		t.Error("metadata collection promoted unverified capabilities")
	}
	if version(src) != sourceVersion || version(dst) != targetVersion {
		t.Error("metadata collection changed schema")
	}
	for _, check := range []struct {
		db    *DB
		table string
		want  int64
	}{
		{src, "item", 1},
		{dst, "item", 1},
		{dst, "audit", 0},
	} {
		n, err := check.db.Count(ctx, RowsReq{Schema: "main", Table: check.table})
		if err != nil || n != check.want {
			t.Errorf("inspection changed %s: count %d, want %d, error %v", check.table, n, check.want, err)
		}
	}
	req.Tables[0].Target = "missing"
	missing, err := InspectDataTransfer(ctx, src, dst, req)
	if err != nil || len(missing.Tables) != 1 {
		t.Fatalf("missing target observation: %+v, %v", missing, err)
	}
	if pair := missing.Tables[0]; !pair.TargetMissing || pair.Target != nil || pair.TargetFingerprint == "" || pair.Source == nil {
		t.Fatalf("confirmed absence was lost or synthesized as a table: %+v", pair)
	}
	var created int
	if err := dst.sql.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'missing'").Scan(&created); err != nil || created != 0 {
		t.Errorf("analysis created a missing target: count %d, error %v", created, err)
	}
	if version(src) != sourceVersion || version(dst) != targetVersion {
		t.Error("failed inspection changed schema")
	}
}

func TestInspectDataTransferFingerprintChanges(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	for _, db := range []*DB{src, dst} {
		run(t, db, "CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT)")
	}
	req := DataTransferMetadataReq{Tables: []DataTransferTablePair{{Source: "item", Target: "item"}}}
	inspect := func() DataTransferTableMetadata {
		t.Helper()
		got, err := InspectDataTransfer(ctx, src, dst, req)
		if err != nil {
			t.Fatal(err)
		}
		return got.Tables[0]
	}
	before := inspect()
	if before.SourceFingerprint != before.TargetFingerprint {
		t.Error("identical observed schemas differed because of connection or file identity")
	}
	run(t, src, "INSERT INTO item VALUES (1, 'new row')")
	afterData := inspect()
	if afterData.SourceFingerprint != before.SourceFingerprint || afterData.TargetFingerprint != before.TargetFingerprint {
		t.Error("data-only changes invalidated schema metadata fingerprints")
	}
	run(t, src, "ALTER TABLE item ADD COLUMN note TEXT")
	afterSchema := inspect()
	if afterSchema.SourceFingerprint == before.SourceFingerprint || afterSchema.TargetFingerprint != before.TargetFingerprint {
		t.Error("schema change was not isolated to the changed side")
	}
}

func dataTransferAssessmentFixture(source, target string) DataTransferTableMetadata {
	makeTable := func(schema, name string) *DataTableInfo {
		known := dataSupported("Complete catalog fixture for structure assessment.")
		return &DataTableInfo{
			Table: &TableInfo{
				Schema: schema, Name: name, Kind: "table",
				Columns: []Column{{Name: "id", Type: "integer", Key: true}, {Name: "name", Type: "text", Nullable: true}},
			},
			Capabilities: DataCapabilities{Inspection: known, MetadataVisibility: known, Columns: known, ForeignKeys: known},
			ColumnKinds: map[string]string{"id": "ordinary", "name": "ordinary"},
		}
	}
	return DataTransferTableMetadata{SourceName: source, TargetName: target, Source: makeTable("src", source), Target: makeTable("dst", target)}
}

func dataTransferAssessmentHasIssue(out DataTransferAssessment, code string) bool {
	for _, issue := range out.Issues {
		if issue.Code == code {
			return true
		}
	}
	for _, table := range out.Tables {
		for _, issue := range table.Issues {
			if issue.Code == code {
				return true
			}
		}
	}
	return false
}

func TestAssessDataTransferColumns(t *testing.T) {
	for _, test := range []struct {
		name    string
		change  func(*DataTransferMetadata, *DataTransferOptions)
		issue   string
		blocked bool
	}{
		{"defaults", func(*DataTransferMetadata, *DataTransferOptions) {}, "", false},
		{"missing_column", func(m *DataTransferMetadata, _ *DataTransferOptions) {
			m.Tables[0].Source.Table.Columns = append(m.Tables[0].Source.Table.Columns, Column{Name: "email", Type: "text", Nullable: true})
		}, "COLUMN_REQUIRED", true},
		{"addition_needs_ddl", func(m *DataTransferMetadata, options *DataTransferOptions) {
			options.SchemaPolicy = "add_missing_columns"
			m.Tables[0].Source.Table.Columns = append(m.Tables[0].Source.Table.Columns, Column{Name: "email", Type: "text", Nullable: true})
		}, "CAPABILITY_UNSUPPORTED", true},
		{"extra_required", func(m *DataTransferMetadata, _ *DataTransferOptions) {
			m.Tables[0].Target.Table.Columns = append(m.Tables[0].Target.Table.Columns, Column{Name: "note", Type: "text"})
			m.Tables[0].Target.ColumnKinds["note"] = "ordinary"
		}, "COLUMN_REQUIRED", true},
		{"extra_default", func(m *DataTransferMetadata, _ *DataTransferOptions) {
			value := "'local'"
			m.Tables[0].Target.Table.Columns = append(m.Tables[0].Target.Table.Columns, Column{Name: "note", Type: "text", Default: &value})
			m.Tables[0].Target.ColumnKinds["note"] = "ordinary"
		}, "", false},
		{"enum_literal_case", func(m *DataTransferMetadata, _ *DataTransferOptions) {
			m.Driver = MySQL
			m.Tables[0].Source.Table.Columns[1].Type = "enum('a')"
			m.Tables[0].Target.Table.Columns[1].Type = "enum('A')"
		}, "TYPE_CONVERSION_REQUIRED", true},
		{"generated_target", func(m *DataTransferMetadata, _ *DataTransferOptions) {
			m.Tables[0].Target.ColumnKinds["name"] = "stored"
			m.Tables[0].Target.Table.Columns[1].Type = "integer"
		}, "GENERATED_COLUMN_OMITTED", false},
		{"unknown_columns", func(m *DataTransferMetadata, _ *DataTransferOptions) {
			m.Tables[0].Target.Capabilities.Columns = dataUnknown("Column details unavailable.")
		}, "METADATA_INCOMPLETE", true},
		{"unavailable_target", func(m *DataTransferMetadata, _ *DataTransferOptions) {
			m.Tables[0].Target = nil
		}, "METADATA_INCOMPLETE", true},
		{"merge_without_key", func(_ *DataTransferMetadata, options *DataTransferOptions) {
			options.WritePolicy = "merge"
		}, "MATCH_KEY_INVALID", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			metadata := DataTransferMetadata{Version: dataTransferMetadataVersion, Driver: Postgres, Tables: []DataTransferTableMetadata{dataTransferAssessmentFixture("source_item", "item")}}
			options := DataTransferOptions{}
			test.change(&metadata, &options)
			out := AssessDataTransfer(metadata, options)
			if len(out.Tables) != 1 || (out.Tables[0].State == "blocked") != test.blocked {
				t.Fatalf("assessment state: %+v", out)
			}
			if out.Tables[0].State == "ready" {
				t.Error("structure assessment granted execution readiness")
			}
			if test.issue != "" && !dataTransferAssessmentHasIssue(out, test.issue) {
				t.Errorf("missing %s: %+v", test.issue, out)
			}
			if test.name == "defaults" && (out.Options.SchemaPolicy != "existing_only" || out.Options.WritePolicy != "insert" || dataTransferHasBlocker(out.Tables[0].Issues)) {
				t.Errorf("unsafe or blocked defaults: %+v", out)
			}
			if test.name == "extra_default" {
				column := metadata.Tables[0].Target.Table.Columns[2]
				if !slices.Equal(out.Tables[0].ExtraColumns, []string{"note"}) || column.Default == nil || *column.Default != "'local'" {
					t.Error("extra target definition was changed or omitted from assessment")
				}
			}
			if test.name == "generated_target" && dataTransferAssessmentHasIssue(out, "TYPE_CONVERSION_REQUIRED") {
				t.Error("generated target was treated as a directly written column")
			}
		})
	}
}

func TestAssessDataTransferDependencies(t *testing.T) {
	for _, kind := range []string{"ordered", "cycle", "self", "external_schema", "unknown_inventory", "sqlite_case"} {
		t.Run(kind, func(t *testing.T) {
			child := dataTransferAssessmentFixture("source_child", "child")
			parent := dataTransferAssessmentFixture("source_parent", "parent")
			child.Target.Table.ForeignKeys = []ForeignKey{{Name: "child_parent", RefSchema: "dst", RefTable: "parent"}}
			metadata := DataTransferMetadata{Version: dataTransferMetadataVersion, Driver: Postgres, Tables: []DataTransferTableMetadata{child, parent}}
			wantIssue := ""
			switch kind {
			case "cycle":
				parent.Target.Table.ForeignKeys = []ForeignKey{{Name: "parent_child", RefSchema: "dst", RefTable: "child"}}
				wantIssue = "FK_CYCLE"
			case "self":
				child.Target.Table.ForeignKeys[0].RefTable = "child"
				wantIssue = "FK_CYCLE"
			case "external_schema":
				child.Target.Table.ForeignKeys[0].RefSchema = "other"
				wantIssue = "FK_DEPENDENCY_UNVERIFIED"
			case "unknown_inventory":
				child.Target.Capabilities.ForeignKeys = dataUnknown("The foreign-key inventory is incomplete.")
				wantIssue = "METADATA_INCOMPLETE"
			case "sqlite_case":
				metadata.Driver = SQLite
				child.Target.Table.ForeignKeys[0].RefSchema = "DST"
				child.Target.Table.ForeignKeys[0].RefTable = "PARENT"
			}
			out := AssessDataTransfer(metadata, DataTransferOptions{})
			if wantIssue == "" {
				if !slices.Equal(out.LoadOrder, []int{1, 0}) || !slices.Equal(out.Tables[0].Dependencies, []int{1}) {
					t.Errorf("target dependency order ignored renamed source tables: %+v", out)
				}
			} else if !dataTransferAssessmentHasIssue(out, wantIssue) || len(out.LoadOrder) != 0 {
				t.Errorf("dependency failure returned an order or lost %s: %+v", wantIssue, out)
			}
		})
	}
}

func TestAssessDataTransferUnknownConfiguration(t *testing.T) {
	metadata := DataTransferMetadata{Version: dataTransferMetadataVersion, Driver: Postgres, Tables: []DataTransferTableMetadata{dataTransferAssessmentFixture("source_item", "item")}}
	for _, options := range []DataTransferOptions{{SchemaPolicy: "drop_and_recreate"}, {WritePolicy: "ignore_errors"}} {
		out := AssessDataTransfer(metadata, options)
		if !dataTransferAssessmentHasIssue(out, "INVALID_TRANSFER_CONFIG") || len(out.LoadOrder) != 0 {
			t.Errorf("unknown policy was silently downgraded: %+v", out)
		}
	}
	metadata.Version++
	if out := AssessDataTransfer(metadata, DataTransferOptions{}); !dataTransferAssessmentHasIssue(out, "CAPABILITY_UNSUPPORTED") {
		t.Errorf("unknown metadata version accepted: %+v", out)
	}
}

func TestDataMetadataFingerprintMySQLCounter(t *testing.T) {
	info := DataTableInfo{Table: &TableInfo{
		Schema: "test", Name: "item", Kind: "table",
		Columns: []Column{{Name: "id", Type: "bigint", AutoInc: true}},
		DDL: "CREATE TABLE item (id bigint AUTO_INCREMENT) AUTO_INCREMENT=1",
	}}
	fingerprint := func() string {
		t.Helper()
		got, err := dataMetadataFingerprint(MySQL, info)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	before := fingerprint()
	info.Table.DDL = "CREATE TABLE item (id bigint AUTO_INCREMENT) AUTO_INCREMENT=200"
	info.MySQLPrivileges = &DataMySQLPrivileges{Account: "another@localhost", ActiveRoles: "NONE"}
	info.Capabilities.Permissions = dataUnknown("Execution-session privileges changed.")
	info.MySQLIdentity = &DataMySQLIdentity{ServerID: "42"}
	if got := fingerprint(); got != before {
		t.Error("runtime counter, privilege or identity observations changed the schema fingerprint")
	}
	if !strings.Contains(info.Table.DDL, "AUTO_INCREMENT=200") || info.MySQLPrivileges == nil || info.MySQLIdentity == nil {
		t.Error("fingerprinting mutated caller-owned metadata")
	}
	info.Table.Columns[0].Type = "int"
	if got := fingerprint(); got == before {
		t.Error("structured column type change was not detected")
	}
}

func TestInspectDataTransferMissingTargetFingerprint(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, "CREATE TABLE item (id INTEGER PRIMARY KEY)")
	req := DataTransferMetadataReq{Tables: []DataTransferTablePair{{Source: "item", Target: "item"}}}
	inspect := func() DataTransferTableMetadata {
		t.Helper()
		got, err := InspectDataTransfer(ctx, src, dst, req)
		if err != nil {
			t.Fatal(err)
		}
		return got.Tables[0]
	}
	before, repeated := inspect(), inspect()
	if !before.TargetMissing || before.TargetFingerprint == "" || before.TargetFingerprint != repeated.TargetFingerprint {
		t.Fatalf("unstable absence fingerprint: before %+v, repeated %+v", before, repeated)
	}
	run(t, dst, "CREATE TABLE Item (id INTEGER PRIMARY KEY)")
	after := inspect()
	if after.TargetMissing || after.Target == nil || after.Target.Table == nil || after.Target.Table.Name != "Item" || after.TargetFingerprint == before.TargetFingerprint {
		t.Fatalf("creation or canonical SQLite name was missed: %+v", after)
	}
}

func TestAssessDataTransferMissingTarget(t *testing.T) {
	for _, policy := range []string{"existing_only", "create_missing", "add_missing_columns"} {
		t.Run(policy, func(t *testing.T) {
			pair := dataTransferAssessmentFixture("source_item", "item")
			// Columns fully known: CREATE TABLE stops at the text column (unsupported), not at missing details.
			pair.Source.ColumnDetails = map[string]DataColumnDetails{"id": {Identity: "none"}, "name": {Identity: "none"}}
			pair.Target, pair.TargetMissing, pair.TargetFingerprint = nil, true, "sha256:absence-fixture"
			metadata := DataTransferMetadata{Version: dataTransferMetadataVersion, Driver: Postgres, Tables: []DataTransferTableMetadata{pair}}
			out := AssessDataTransfer(metadata, DataTransferOptions{SchemaPolicy: policy})
			code := "CAPABILITY_UNSUPPORTED"
			if policy == "existing_only" {
				code = "TARGET_TABLE_MISSING"
			}
			if !dataTransferAssessmentHasIssue(out, code) || dataTransferAssessmentHasIssue(out, "METADATA_INCOMPLETE") || len(out.LoadOrder) != 0 || out.Tables[0].State != "blocked" {
				t.Fatalf("confirmed absence assessment: %+v", out)
			}
			metadata.Tables[0].TargetFingerprint = ""
			if unknown := AssessDataTransfer(metadata, DataTransferOptions{SchemaPolicy: policy}); !dataTransferAssessmentHasIssue(unknown, "METADATA_INCOMPLETE") {
				t.Fatalf("absence without an observation fingerprint was accepted: %+v", unknown)
			}
		})
	}
}

func TestAssessDataTransferAddColumnReview(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*DataTransferMetadata)
		issue  string
	}{
		{"nullable_scalar", func(*DataTransferMetadata) {}, ""},
		{"required", func(m *DataTransferMetadata) {
			m.Tables[0].Source.Table.Columns[2].Nullable = false
		}, "CAPABILITY_UNSUPPORTED"},
		{"default", func(m *DataTransferMetadata) {
			value := "0"
			m.Tables[0].Source.Table.Columns[2].Default = &value
		}, "CAPABILITY_UNSUPPORTED"},
		{"key", func(m *DataTransferMetadata) {
			m.Tables[0].Source.Table.Columns[2].Key = true
		}, "CAPABILITY_UNSUPPORTED"},
		{"auto_increment", func(m *DataTransferMetadata) {
			m.Tables[0].Source.Table.Columns[2].AutoInc = true
		}, "CAPABILITY_UNSUPPORTED"},
		{"generated", func(m *DataTransferMetadata) {
			m.Tables[0].Source.ColumnKinds["score"] = "stored"
		}, "CAPABILITY_UNSUPPORTED"},
		{"unknown_generation", func(m *DataTransferMetadata) {
			delete(m.Tables[0].Source.ColumnKinds, "score")
		}, "METADATA_INCOMPLETE"},
		{"unknown_details", func(m *DataTransferMetadata) {
			delete(m.Tables[0].Source.ColumnDetails, "score")
		}, "METADATA_INCOMPLETE"},
		{"unknown_columns", func(m *DataTransferMetadata) {
			m.Tables[0].Source.Capabilities.Columns = dataUnknown("Column inventory unavailable.")
		}, "METADATA_INCOMPLETE"},
		{"collation", func(m *DataTransferMetadata) {
			collation := "custom"
			m.Tables[0].Source.ColumnDetails["score"] = DataColumnDetails{Identity: "none", Collation: &collation}
		}, "CAPABILITY_UNSUPPORTED"},
		{"text", func(m *DataTransferMetadata) {
			m.Tables[0].Source.Table.Columns[2].Type = "text"
		}, "CAPABILITY_UNSUPPORTED"},
		{"mysql", func(m *DataTransferMetadata) {
			m.Driver = MySQL
		}, "CAPABILITY_UNSUPPORTED"},
	} {
		t.Run(test.name, func(t *testing.T) {
			pair := dataTransferAssessmentFixture("source_item", "item")
			pair.Source.Table.Columns = append(pair.Source.Table.Columns, Column{Name: "score", Type: "integer", Nullable: true, Comment: "User's score"})
			pair.Source.ColumnKinds["score"] = "ordinary"
			pair.Source.ColumnDetails = map[string]DataColumnDetails{"score": {Identity: "none"}}
			metadata := DataTransferMetadata{Version: dataTransferMetadataVersion, Driver: Postgres, Tables: []DataTransferTableMetadata{pair}}
			test.change(&metadata)
			out := AssessDataTransfer(metadata, DataTransferOptions{SchemaPolicy: "add_missing_columns"})
			if test.issue != "" {
				if !dataTransferAssessmentHasIssue(out, test.issue) || len(out.Tables[0].DDL) != 0 || out.Tables[0].State != "blocked" {
					t.Fatalf("unsupported addition proposed DDL or lost its blocker: %+v", out)
				}
				return
			}
			ddl := out.Tables[0].DDL
			if len(ddl) != 2 || ddl[0].SQL != `ALTER TABLE "dst"."item" ADD COLUMN "score" integer` || ddl[1].SQL != `COMMENT ON COLUMN "dst"."item"."score" IS 'User''s score'` {
				t.Fatalf("additive DDL review: %+v", ddl)
			}
			if out.Tables[0].State != "needs_input" || !dataTransferAssessmentHasIssue(out, "DDL_REVIEW_REQUIRED") || dataTransferHasBlocker(out.Tables[0].Issues) {
				t.Fatalf("DDL review granted readiness or retained an unexpected blocker: %+v", out)
			}
			if len(pair.Target.Table.Columns) != 2 || pair.Source.Table.Columns[2].Default != nil {
				t.Error("DDL review mutated source or target metadata")
			}
		})
	}
}

func TestAssessDataTransferCreateTableReview(t *testing.T) {
	for _, test := range []struct {
		name   string
		policy string
		change func(*DataTransferMetadata)
		issue  string
	}{
		{"create_missing", "create_missing", func(*DataTransferMetadata) {}, ""},
		{"add_missing_columns", "add_missing_columns", func(*DataTransferMetadata) {}, ""},
		{"existing_only", "existing_only", func(*DataTransferMetadata) {}, "TARGET_TABLE_MISSING"},
		{"unknown_checks", "create_missing", func(m *DataTransferMetadata) {
			m.Tables[0].Source.Capabilities.Checks = dataUnknown("CHECK inventory unavailable.")
		}, "METADATA_INCOMPLETE"},
		{"unknown_properties", "create_missing", func(m *DataTransferMetadata) {
			m.Tables[0].Source.PostgresTable = nil
		}, "METADATA_INCOMPLETE"},
		{"primary_key", "create_missing", func(m *DataTransferMetadata) {
			m.Tables[0].Source.Table.Columns[0].Key = true
		}, "METADATA_INCOMPLETE"},
		{"index", "create_missing", func(m *DataTransferMetadata) {
			m.Tables[0].Source.Table.Indexes = []Index{{Name: "source_index", Columns: []string{"amount"}}}
		}, "METADATA_INCOMPLETE"},
		{"check", "create_missing", func(m *DataTransferMetadata) {
			m.Tables[0].Source.Checks = []DataCheck{{Name: "positive", Definition: "amount > 0"}}
		}, "CAPABILITY_UNSUPPORTED"},
		{"foreign_key", "create_missing", func(m *DataTransferMetadata) {
			m.Tables[0].Source.Table.ForeignKeys = []ForeignKey{{Name: "parent_fk", RefTable: "parent"}}
		}, "CAPABILITY_UNSUPPORTED"},
		{"trigger", "create_missing", func(m *DataTransferMetadata) {
			m.Tables[0].Source.Triggers = []DataTrigger{{Name: "audit", Definition: "trigger definition"}}
		}, "CAPABILITY_UNSUPPORTED"},
		{"unlogged", "create_missing", func(m *DataTransferMetadata) {
			m.Tables[0].Source.PostgresTable.Persistence = "u"
		}, "CAPABILITY_UNSUPPORTED"},
		{"custom_options", "create_missing", func(m *DataTransferMetadata) {
			m.Tables[0].Source.PostgresTable.CustomOptions = dataBool(true)
		}, "CAPABILITY_UNSUPPORTED"},
		{"rule", "create_missing", func(m *DataTransferMetadata) {
			m.Tables[0].Source.PostgresTable.HasRules = dataBool(true)
		}, "CAPABILITY_UNSUPPORTED"},
		{"policy", "create_missing", func(m *DataTransferMetadata) {
			m.Tables[0].Source.PostgresTable.HasPolicies = dataBool(true)
		}, "CAPABILITY_UNSUPPORTED"},
		{"typed", "create_missing", func(m *DataTransferMetadata) {
			m.Tables[0].Source.PostgresTable.Typed = dataBool(true)
		}, "CAPABILITY_UNSUPPORTED"},
		{"access_method", "create_missing", func(m *DataTransferMetadata) {
			m.Tables[0].Source.PostgresTable.AccessMethod = "custom"
		}, "CAPABILITY_UNSUPPORTED"},
		{"replica_identity", "create_missing", func(m *DataTransferMetadata) {
			m.Tables[0].Source.PostgresTable.ReplicaIdentity = "f"
		}, "CAPABILITY_UNSUPPORTED"},
	} {
		t.Run(test.name, func(t *testing.T) {
			pair := dataTransferAssessmentFixture("source_item", `copy"item`)
			source := pair.Source
			source.Table.Columns = []Column{{Name: "amount", Type: "integer", Comment: "Amount's value"}}
			source.ColumnKinds = map[string]string{"amount": "ordinary"}
			source.ColumnDetails = map[string]DataColumnDetails{"amount": {Identity: "none"}}
			known := dataSupported("Complete creation fixture.")
			source.Capabilities.Indexes, source.Capabilities.Checks, source.Capabilities.Triggers = known, known, known
			comment := "Source's table"
			source.PostgresTable = &DataPostgresTable{
				Inspection: known, Persistence: "p", AccessMethod: "heap", ReplicaIdentity: "d",
				CustomOptions: dataBool(false), Typed: dataBool(false),
				HasRules: dataBool(false), HasPolicies: dataBool(false), Comment: &comment,
			}
			pair.Target, pair.TargetMissing, pair.TargetFingerprint = nil, true, "sha256:absence-fixture"
			metadata := DataTransferMetadata{
				Version: dataTransferMetadataVersion, Driver: Postgres, SrcSchema: "src", DstSchema: "dst",
				Tables: []DataTransferTableMetadata{pair},
			}
			test.change(&metadata)
			out := AssessDataTransfer(metadata, DataTransferOptions{SchemaPolicy: test.policy})
			table := out.Tables[0]
			if test.issue != "" {
				if !dataTransferAssessmentHasIssue(out, test.issue) || len(table.DDL) != 0 || table.State != "blocked" {
					t.Fatalf("unsupported creation proposed DDL or lost its blocker: %+v", out)
				}
				return
			}
			if table.State != "needs_input" || dataTransferHasBlocker(table.Issues) || !dataTransferAssessmentHasIssue(out, "DDL_REVIEW_REQUIRED") {
				t.Fatalf("creation review state: %+v", out)
			}
			want := []string{
				"CREATE TABLE \"dst\".\"copy\"\"item\" (\n  \"amount\" integer NOT NULL\n)",
				`COMMENT ON COLUMN "dst"."copy""item"."amount" IS 'Amount''s value'`,
				`COMMENT ON TABLE "dst"."copy""item" IS 'Source''s table'`,
			}
			if len(table.DDL) != len(want) {
				t.Fatalf("creation statements: %+v", table.DDL)
			}
			for i, sql := range want {
				if table.DDL[i].SQL != sql {
					t.Errorf("statement %d: %q, want %q", i, table.DDL[i].SQL, sql)
				}
			}
			if source.Table.Name != "source_item" || source.Table.Columns[0].Nullable || metadata.Tables[0].Target != nil {
				t.Error("creation review mutated source or target metadata")
			}
		})
	}
}

func TestDataTransferCreatePrimaryKeyReview(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*DataTableInfo, *DataIndexDetails)
		issue  string
	}{
		{"composite_order", func(*DataTableInfo, *DataIndexDetails) {}, ""},
		{"secondary_only", func(s *DataTableInfo, _ *DataIndexDetails) {
			for i := range s.Table.Columns {
				s.Table.Columns[i].Key = false
			}
			s.Table.Indexes[0].Primary, s.Table.Indexes[0].Unique = false, false
		}, ""},
		{"secondary_nullable", func(s *DataTableInfo, _ *DataIndexDetails) {
			for i := range s.Table.Columns {
				s.Table.Columns[i].Key = false
			}
			s.Table.Columns[0].Nullable = true
			s.Table.Indexes[0].Primary, s.Table.Indexes[0].Unique = false, false
		}, ""},
		{"primary_and_secondary", func(s *DataTableInfo, d *DataIndexDetails) {
			s.Table.Indexes = append(s.Table.Indexes, Index{Name: "extra", Columns: []string{"b", "a"}})
			s.IndexDetails["extra"] = *d
		}, ""},
		{"unique_secondary", func(s *DataTableInfo, _ *DataIndexDetails) {
			for i := range s.Table.Columns {
				s.Table.Columns[i].Key = false
			}
			s.Table.Indexes[0].Primary = false
		}, ""},
		{"unique_constraint", func(s *DataTableInfo, d *DataIndexDetails) {
			for i := range s.Table.Columns {
				s.Table.Columns[i].Key = false
			}
			s.Table.Indexes[0].Primary = false
			d.Postgres.UniqueConstraint = dataBool(true)
		}, "CAPABILITY_UNSUPPORTED"},
		{"unknown_unique_backing", func(s *DataTableInfo, d *DataIndexDetails) {
			for i := range s.Table.Columns {
				s.Table.Columns[i].Key = false
			}
			s.Table.Indexes[0].Primary = false
			d.Postgres.UniqueConstraint = nil
		}, "METADATA_INCOMPLETE"},
		{"include", func(_ *DataTableInfo, d *DataIndexDetails) {
			d.IncludedColumns = []string{"a"}
		}, "CAPABILITY_UNSUPPORTED"},
		{"partial", func(_ *DataTableInfo, d *DataIndexDetails) {
			d.Partial, d.Predicate = true, dataText("a > 0")
		}, "CAPABILITY_UNSUPPORTED"},
		{"deferrable", func(_ *DataTableInfo, d *DataIndexDetails) {
			d.Immediate = dataBool(false)
		}, "CAPABILITY_UNSUPPORTED"},
		{"not_ready", func(_ *DataTableInfo, d *DataIndexDetails) {
			d.Ready = dataBool(false)
		}, "CAPABILITY_UNSUPPORTED"},
		{"descending", func(_ *DataTableInfo, d *DataIndexDetails) {
			d.Terms[0].Desc = true
		}, "CAPABILITY_UNSUPPORTED"},
		{"expression", func(_ *DataTableInfo, d *DataIndexDetails) {
			d.Terms[0].Expression = true
		}, "CAPABILITY_UNSUPPORTED"},
		{"operator_class", func(_ *DataTableInfo, d *DataIndexDetails) {
			d.Terms[0].OperatorClass = dataText("custom.int8_ops")
		}, "CAPABILITY_UNSUPPORTED"},
		{"unknown_order", func(_ *DataTableInfo, d *DataIndexDetails) {
			d.Terms[0].NullsFirst = nil
		}, "METADATA_INCOMPLETE"},
		{"unknown_properties", func(_ *DataTableInfo, d *DataIndexDetails) {
			d.Postgres = nil
		}, "METADATA_INCOMPLETE"},
		{"custom_options", func(_ *DataTableInfo, d *DataIndexDetails) {
			d.Postgres.CustomOptions = dataBool(true)
		}, "CAPABILITY_UNSUPPORTED"},
		{"tablespace", func(_ *DataTableInfo, d *DataIndexDetails) {
			d.Postgres.ExplicitTablespace = dataBool(true)
		}, "CAPABILITY_UNSUPPORTED"},
		{"index_comment", func(_ *DataTableInfo, d *DataIndexDetails) {
			d.Postgres.Comment = dataText("Keep this index comment")
		}, "CAPABILITY_UNSUPPORTED"},
		{"constraint_comment", func(_ *DataTableInfo, d *DataIndexDetails) {
			d.Postgres.ConstraintComment = dataText("Keep this constraint comment")
		}, "CAPABILITY_UNSUPPORTED"},
		{"nullable_key", func(s *DataTableInfo, _ *DataIndexDetails) {
			s.Table.Columns[0].Nullable = true
		}, "METADATA_INCOMPLETE"},
		{"missing_key_flag", func(s *DataTableInfo, _ *DataIndexDetails) {
			s.Table.Columns[0].Key = false
		}, "METADATA_INCOMPLETE"},
		{"inconsistent_order", func(s *DataTableInfo, _ *DataIndexDetails) {
			s.Table.Indexes[0].Columns = []string{"a", "b"}
		}, "METADATA_INCOMPLETE"},
		{"additional_index", func(s *DataTableInfo, _ *DataIndexDetails) {
			s.Table.Indexes = append(s.Table.Indexes, Index{Name: "extra", Columns: []string{"a"}})
		}, "METADATA_INCOMPLETE"},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := dataTransferAssessmentFixture("source_item", "item").Source
			source.Table.Columns = []Column{{Name: "a", Type: "integer", Key: true}, {Name: "b", Type: "bigint", Key: true}}
			source.ColumnKinds = map[string]string{"a": "ordinary", "b": "ordinary"}
			source.ColumnDetails = map[string]DataColumnDetails{"a": {Identity: "none"}, "b": {Identity: "none"}}
			source.Table.Indexes = []Index{{Name: "source_pkey", Columns: []string{"b", "a"}, Unique: true, Primary: true}}
			known := dataSupported("Complete primary-key fixture.")
			source.Capabilities.Indexes, source.Capabilities.Checks, source.Capabilities.Triggers = known, known, known
			source.PostgresTable = &DataPostgresTable{
				Inspection: known, Persistence: "p", AccessMethod: "heap", ReplicaIdentity: "d",
				CustomOptions: dataBool(false), Typed: dataBool(false), HasRules: dataBool(false), HasPolicies: dataBool(false),
			}
			details := DataIndexDetails{
				Method: "btree", Valid: dataBool(true), Ready: dataBool(true), Immediate: dataBool(true), NullsNotDistinct: dataBool(false),
				Postgres: &DataPostgresIndex{CustomOptions: dataBool(false), ExplicitTablespace: dataBool(false), UniqueConstraint: dataBool(false)},
				Terms: []DataIndexTerm{
					{Column: dataText("b"), Definition: "b", OperatorClass: dataText("pg_catalog.int8_ops"), DefaultOperatorClass: dataBool(true), NullsFirst: dataBool(false)},
					{Column: dataText("a"), Definition: "a", OperatorClass: dataText("pg_catalog.int4_ops"), DefaultOperatorClass: dataBool(true), NullsFirst: dataBool(false)},
				},
			}
			source.IndexDetails = map[string]DataIndexDetails{}
			test.change(source, &details)
			source.IndexDetails["source_pkey"] = details
			keyA, keyB := source.Table.Columns[0].Key, source.Table.Columns[1].Key
			nullableA := source.Table.Columns[0].Nullable
			ddl, capability := dataTransferCreateTable(Postgres, source, "dst", "item")
			if test.issue != "" {
				if capability.Code != test.issue || capability.Status == DataSupported || len(ddl) != 0 {
					t.Fatalf("unsupported key produced DDL: %+v, %+v", capability, ddl)
				}
				return
			}
			want := []string{
				"CREATE TABLE \"dst\".\"item\" (\n  \"a\" integer NOT NULL,\n  \"b\" bigint NOT NULL\n)",
				`ALTER TABLE "dst"."item" ADD PRIMARY KEY ("b", "a")`,
			}
			switch test.name {
			case "secondary_only", "secondary_nullable":
				want[1] = `CREATE INDEX ON "dst"."item" ("b", "a")`
				if test.name == "secondary_nullable" {
					want[0] = "CREATE TABLE \"dst\".\"item\" (\n  \"a\" integer,\n  \"b\" bigint NOT NULL\n)"
				}
			case "unique_secondary":
				want[1] = `CREATE UNIQUE INDEX ON "dst"."item" ("b", "a")`
			case "primary_and_secondary":
				want = append(want, `CREATE INDEX ON "dst"."item" ("b", "a")`)
			}
			if capability.Status != DataSupported || len(ddl) != len(want) {
				t.Fatalf("index recreation review: %+v, %+v", capability, ddl)
			}
			for i, sql := range want {
				if ddl[i].SQL != sql {
					t.Errorf("statement %d: %q, want %q", i, ddl[i].SQL, sql)
				}
			}
			if source.Table.Columns[0].Key != keyA || source.Table.Columns[1].Key != keyB || source.Table.Columns[0].Nullable != nullableA || !slices.Equal(source.Table.Indexes[0].Columns, []string{"b", "a"}) {
				t.Error("review mutated source index or column metadata")
			}
		})
	}
}

func TestInspectDataTransferValidation(t *testing.T) {
	valid := DataTransferMetadataReq{SrcSchema: "main", DstSchema: "main", Tables: []DataTransferTablePair{{Source: "item", Target: "item"}}}
	// Nil SQL pools ensure invalid input is rejected before any catalog read.
	sqlite := &DB{driver: SQLite}
	for _, test := range []struct {
		name string
		src  *DB
		dst  *DB
		req  DataTransferMetadataReq
	}{
		{"missing_connection", nil, sqlite, valid},
		{"different_engines", sqlite, &DB{driver: Postgres}, valid},
		{"unsupported_engine", &DB{driver: MongoDB}, &DB{driver: MongoDB}, valid},
		{"empty_selection", sqlite, sqlite, DataTransferMetadataReq{}},
		{"missing_schema", &DB{driver: Postgres}, &DB{driver: Postgres}, DataTransferMetadataReq{Tables: valid.Tables}},
		{"missing_name", sqlite, sqlite, DataTransferMetadataReq{Tables: []DataTransferTablePair{{Source: "item"}}}},
		{"duplicate_target", sqlite, sqlite, DataTransferMetadataReq{Tables: []DataTransferTablePair{{Source: "a", Target: "item"}, {Source: "b", Target: "item"}}}},
		{"selection_limit", sqlite, sqlite, DataTransferMetadataReq{Tables: make([]DataTransferTablePair, maxDataTransferMetadataTables+1)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := InspectDataTransfer(context.Background(), test.src, test.dst, test.req); err == nil {
				t.Error("invalid selection reached catalog inspection")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := InspectDataTransfer(ctx, nil, nil, valid); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation was lost: %v", err)
	}
}

func dataTransferBindMetadata() DataTransferMetadata {
	pair := dataTransferAssessmentFixture("source_item", "item")
	pair.SourceFingerprint, pair.TargetFingerprint = "sha256:source-fixture", "sha256:target-fixture"
	return DataTransferMetadata{
		Version: dataTransferMetadataVersion, Driver: Postgres,
		SrcSchema: "src", DstSchema: "dst",
		Tables: []DataTransferTableMetadata{pair},
	}
}

func TestBindDataTransferPlan(t *testing.T) {
	metadata := dataTransferBindMetadata()
	plan, assessment, err := BindDataTransferPlan(metadata, DataTransferOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Version != dataTransferPlanVersion || plan.MetadataVersion != metadata.Version || plan.Driver != Postgres || plan.SrcSchema != "src" || plan.DstSchema != "dst" {
		t.Fatalf("bound plan: %+v", plan)
	}
	if plan.Options.SchemaPolicy != "existing_only" || plan.Options.WritePolicy != "insert" {
		t.Errorf("default options were not bound: %+v", plan.Options)
	}
	if plan.Digest == "" || len(plan.Tables) != 1 || plan.Tables[0].SourceFingerprint != metadata.Tables[0].SourceFingerprint || plan.Tables[0].TargetFingerprint != metadata.Tables[0].TargetFingerprint {
		t.Fatalf("plan fingerprints: %+v", plan)
	}
	if len(assessment.Issues) != 0 || len(assessment.Tables) != 1 || assessment.Tables[0].State != "needs_input" {
		t.Fatalf("binding changed the assessment: %+v", assessment)
	}
	again, _, err := BindDataTransferPlan(metadata, DataTransferOptions{})
	if err != nil || again.Digest != plan.Digest {
		t.Errorf("the same metadata produced a different plan: %q, %q, %v", plan.Digest, again.Digest, err)
	}
	for _, test := range []struct {
		name   string
		change func(*DataTransferMetadata)
	}{
		{"blocked", func(m *DataTransferMetadata) { m.Tables[0].Target.Table.Columns = nil }},
		{"missing_source_fingerprint", func(m *DataTransferMetadata) { m.Tables[0].SourceFingerprint = "" }},
		{"missing_target_fingerprint", func(m *DataTransferMetadata) { m.Tables[0].TargetFingerprint = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			changed := dataTransferBindMetadata()
			test.change(&changed)
			plan, assessment, err := BindDataTransferPlan(changed, DataTransferOptions{})
			if err == nil || plan.Digest != "" || len(plan.Tables) != 0 {
				t.Fatalf("unready metadata produced a plan: %+v, %v", plan, err)
			}
			if test.name == "blocked" && !dataTransferAssessmentHasIssue(assessment, "COLUMN_REQUIRED") {
				t.Errorf("blocking issues were not returned: %+v", assessment)
			}
		})
	}
}

func TestVerifyDataTransferPlan(t *testing.T) {
	plan, _, err := BindDataTransferPlan(dataTransferBindMetadata(), DataTransferOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if issues := VerifyDataTransferPlan(plan, dataTransferBindMetadata()); len(issues) != 0 {
		t.Fatalf("an unchanged plan was rejected: %+v", issues)
	}
	for _, test := range []struct {
		name   string
		change func(*DataTransferMetadata)
		edit   func(*DataTransferPlan)
	}{
		{"target_schema_changed", func(m *DataTransferMetadata) { m.Tables[0].TargetFingerprint = "sha256:changed" }, func(*DataTransferPlan) {}},
		{"selection_changed", func(m *DataTransferMetadata) { m.Tables = append(m.Tables, m.Tables[0]) }, func(*DataTransferPlan) {}},
		{"driver_changed", func(m *DataTransferMetadata) { m.Driver = MySQL }, func(*DataTransferPlan) {}},
		{"metadata_version_changed", func(m *DataTransferMetadata) { m.Version = dataTransferMetadataVersion + 1 }, func(*DataTransferPlan) {}},
		{"plan_changed", func(*DataTransferMetadata) {}, func(p *DataTransferPlan) { p.Tables[0].Target = "other" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			changed, changedPlan := dataTransferBindMetadata(), plan
			changedPlan.Tables = slices.Clone(plan.Tables)
			test.change(&changed)
			test.edit(&changedPlan)
			issues := VerifyDataTransferPlan(changedPlan, changed)
			if len(issues) != 1 || issues[0].Code != "PLAN_STALE" || issues[0].Severity != "blocker" {
				t.Fatalf("stale plan was accepted: %+v", issues)
			}
		})
	}
}

func TestAssessDataTransferSameObject(t *testing.T) {
	identity := func(system, database, relation string) *DataPostgresIdentity {
		id := &DataPostgresIdentity{DatabaseOID: database, RelationOID: relation}
		if system != "" {
			id.SystemIdentifier = dataText(system)
		}
		return id
	}
	for _, test := range []struct {
		name    string
		source  *DataPostgresIdentity
		target  *DataPostgresIdentity
		overlap bool
	}{
		{"same_relation", identity("7001", "16384", "16400"), identity("7001", "16384", "16400"), true},
		{"different_relation", identity("7001", "16384", "16400"), identity("7001", "16384", "16401"), false},
		{"different_database", identity("7001", "16384", "16400"), identity("7001", "16385", "16400"), false},
		{"different_cluster", identity("7001", "16384", "16400"), identity("7002", "16384", "16400"), false},
		{"missing_system_identifier", identity("", "16384", "16400"), identity("7001", "16384", "16400"), false},
		{"one_side_only", identity("7001", "16384", "16400"), nil, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			metadata := DataTransferMetadata{Version: dataTransferMetadataVersion, Driver: Postgres, Tables: []DataTransferTableMetadata{dataTransferAssessmentFixture("source_item", "item")}}
			metadata.Tables[0].Source.PostgresIdentity = test.source
			metadata.Tables[0].Target.PostgresIdentity = test.target
			out := AssessDataTransfer(metadata, DataTransferOptions{})
			blocked := out.Tables[0].State == "blocked"
			if blocked != test.overlap || dataTransferAssessmentHasIssue(out, "SOURCE_TARGET_OVERLAP") != test.overlap {
				t.Fatalf("same-object assessment: %+v", out)
			}
		})
	}
}

func TestAssessDataTransferCrossRuleOverlap(t *testing.T) {
	identity := func(relation string) *DataPostgresIdentity {
		return &DataPostgresIdentity{SystemIdentifier: dataText("7001"), DatabaseOID: "16384", RelationOID: relation}
	}
	// Two rules where the first reads table source_item and the second writes a
	// table observed under that same schema-qualified name.
	base := func() DataTransferMetadata {
		first := dataTransferAssessmentFixture("source_item", "item")
		second := dataTransferAssessmentFixture("other", "source_item")
		second.Target.Table.Schema = "src"
		return DataTransferMetadata{
			Version: dataTransferMetadataVersion, Driver: Postgres, SrcSchema: "src", DstSchema: "dst",
			Tables: []DataTransferTableMetadata{first, second},
		}
	}
	for _, test := range []struct {
		name    string
		change  func(*DataTransferMetadata)
		blocked bool
		warning bool
	}{
		{"identity_same", func(m *DataTransferMetadata) {
			m.Tables[0].Source.PostgresIdentity = identity("16400")
			m.Tables[1].Target.PostgresIdentity = identity("16400")
		}, true, false},
		{"identity_distinct", func(m *DataTransferMetadata) {
			m.Tables[0].Source.PostgresIdentity = identity("16400")
			m.Tables[1].Target.PostgresIdentity = identity("16401")
		}, false, false},
		{"identity_unknown_matching_name", func(*DataTransferMetadata) {}, false, true},
		{"identity_unknown_other_name", func(m *DataTransferMetadata) {
			m.Tables[1].Target.Table.Schema = "dst"
		}, false, false},
		{"reverse_direction", func(m *DataTransferMetadata) {
			// The second rule reads what the first rule writes.
			m.Tables[1].SourceName, m.Tables[1].Source.Table.Name = "item", "item"
			m.Tables[1].Source.PostgresIdentity = identity("16500")
			m.Tables[0].Target.PostgresIdentity = identity("16500")
			// Keep the forward pair distinct so only this direction overlaps.
			m.Tables[0].Source.PostgresIdentity = identity("16400")
			m.Tables[1].Target.Table.Schema, m.Tables[1].Target.Table.Name = "dst", "other_item"
			m.Tables[1].Target.PostgresIdentity = identity("16401")
		}, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			metadata := base()
			test.change(&metadata)
			out := AssessDataTransfer(metadata, DataTransferOptions{})
			if got := dataTransferAssessmentHasIssue(out, "SOURCE_TARGET_OVERLAP"); got != test.blocked {
				t.Fatalf("overlap blocker: %t, want %t: %+v", got, test.blocked, out)
			}
			if got := dataTransferAssessmentHasIssue(out, "SOURCE_TARGET_OVERLAP_UNVERIFIED"); got != test.warning {
				t.Fatalf("overlap warning: %t, want %t: %+v", got, test.warning, out)
			}
			for i, table := range out.Tables {
				if blocked := table.State == "blocked"; blocked != test.blocked {
					t.Fatalf("table %d state: %+v", i, table)
				}
			}
		})
	}
}

func TestAssessDataTransferSQLiteSameFile(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "same.db")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	open := func() *DB {
		db, err := Open(ctx, Spec{Driver: SQLite, Database: file})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	src, dst := open(), open()
	run(t, src, "CREATE TABLE item (id INTEGER PRIMARY KEY); CREATE TABLE copy (id INTEGER PRIMARY KEY)")
	for _, test := range []struct {
		target  string
		overlap bool
	}{
		{"item", true},
		{"copy", false},
	} {
		t.Run(test.target, func(t *testing.T) {
			metadata, err := InspectDataTransfer(ctx, src, dst, DataTransferMetadataReq{Tables: []DataTransferTablePair{{Source: "item", Target: test.target}}})
			if err != nil {
				t.Fatal(err)
			}
			out := AssessDataTransfer(metadata, DataTransferOptions{})
			if got := dataTransferAssessmentHasIssue(out, "SOURCE_TARGET_OVERLAP"); got != test.overlap {
				t.Fatalf("overlap issue: %t, want %t: %+v", got, test.overlap, out)
			}
			if test.overlap && out.Tables[0].State != "blocked" {
				t.Errorf("same-file copy was not blocked: %+v", out.Tables[0])
			}
		})
	}
}

func dataTransferAddTarget(m *DataTransferMetadata, column Column) {
	m.Tables[0].Target.Table.Columns = append(m.Tables[0].Target.Table.Columns, column)
	m.Tables[0].Target.ColumnKinds[column.Name] = "ordinary"
}

func dataTransferConstantRule(target, typ string, value *string) DataTransferColumnMapping {
	return DataTransferColumnMapping{Target: target, Kind: "constant", Constant: &DataTransferConstant{Type: typ, Value: value}}
}

func TestAssessDataTransferMapping(t *testing.T) {
	text := func(s string) *string { return &s }
	for _, test := range []struct {
		name    string
		change  func(*DataTransferMetadata, *DataTransferTableRule, *DataTransferOptions)
		issue   string
		blocked bool
	}{
		{"exclude_source", func(_ *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			r.ExcludeSources = []string{"name"}
		}, "SOURCE_COLUMN_EXCLUDED", false},
		{"exclude_unknown", func(_ *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			r.ExcludeSources = []string{"nope"}
		}, "INVALID_TRANSFER_CONFIG", true},
		{"rename", func(m *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			m.Tables[0].Source.Table.Columns[1].Name = "full_name"
			r.Columns = []DataTransferColumnMapping{{Target: "name", Kind: "source", Source: "full_name"}}
		}, "", false},
		{"rename_missing_source", func(_ *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			r.Columns = []DataTransferColumnMapping{{Target: "name", Kind: "source", Source: "nope"}}
		}, "INVALID_TRANSFER_CONFIG", true},
		{"unknown_target", func(_ *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			r.Columns = []DataTransferColumnMapping{{Target: "nope", Kind: "omit"}}
		}, "INVALID_TRANSFER_CONFIG", true},
		{"duplicate_target", func(_ *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			r.Columns = []DataTransferColumnMapping{{Target: "name", Kind: "omit"}, {Target: "name", Kind: "source", Source: "name"}}
		}, "INVALID_TRANSFER_CONFIG", true},
		{"unknown_kind", func(_ *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			r.Columns = []DataTransferColumnMapping{{Target: "name", Kind: "expression"}}
			r.ExcludeSources = []string{"name"}
		}, "INVALID_TRANSFER_CONFIG", true},
		{"source_left_unwritten", func(_ *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			r.Columns = []DataTransferColumnMapping{dataTransferConstantRule("name", "text", text("x"))}
		}, "COLUMN_REQUIRED", true},
		{"excluded_and_mapped", func(_ *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			r.Columns = []DataTransferColumnMapping{{Target: "name", Kind: "source", Source: "name"}}
			r.ExcludeSources = []string{"name"}
		}, "INVALID_TRANSFER_CONFIG", true},
		{"constant_empty_text", func(_ *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			r.Columns = []DataTransferColumnMapping{dataTransferConstantRule("name", "text", text(""))}
			r.ExcludeSources = []string{"name"}
		}, "SOURCE_COLUMN_EXCLUDED", false},
		{"constant_type_differs", func(_ *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			r.Columns = []DataTransferColumnMapping{dataTransferConstantRule("name", "character varying", text("x"))}
			r.ExcludeSources = []string{"name"}
		}, "TYPE_CONVERSION_REQUIRED", true},
		{"constant_without_value", func(_ *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			r.Columns = []DataTransferColumnMapping{{Target: "name", Kind: "constant"}}
			r.ExcludeSources = []string{"name"}
		}, "INVALID_TRANSFER_CONFIG", true},
		{"constant_int_bounds", func(m *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			dataTransferAddTarget(m, Column{Name: "qty", Type: "smallint"})
			r.Columns = []DataTransferColumnMapping{dataTransferConstantRule("qty", "smallint", text("-32768"))}
		}, "", false},
		{"constant_int_overflow", func(m *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			dataTransferAddTarget(m, Column{Name: "qty", Type: "smallint"})
			r.Columns = []DataTransferColumnMapping{dataTransferConstantRule("qty", "smallint", text("32768"))}
		}, "CONSTANT_INVALID", true},
		{"constant_null_not_null", func(m *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			dataTransferAddTarget(m, Column{Name: "qty", Type: "smallint"})
			r.Columns = []DataTransferColumnMapping{dataTransferConstantRule("qty", "smallint", nil)}
		}, "CONSTANT_INVALID", true},
		{"constant_bool", func(m *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			dataTransferAddTarget(m, Column{Name: "active", Type: "boolean"})
			r.Columns = []DataTransferColumnMapping{dataTransferConstantRule("active", "boolean", text("true"))}
		}, "", false},
		{"constant_bool_spelling", func(m *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			dataTransferAddTarget(m, Column{Name: "active", Type: "boolean"})
			r.Columns = []DataTransferColumnMapping{dataTransferConstantRule("active", "boolean", text("yes"))}
		}, "CONSTANT_INVALID", true},
		{"constant_unsupported_type", func(m *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			dataTransferAddTarget(m, Column{Name: "price", Type: "numeric(10,2)"})
			r.Columns = []DataTransferColumnMapping{dataTransferConstantRule("price", "numeric(10,2)", text("1.50"))}
		}, "CAPABILITY_UNSUPPORTED", true},
		{"default_missing", func(m *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			dataTransferAddTarget(m, Column{Name: "note", Type: "text", Nullable: true})
			r.Columns = []DataTransferColumnMapping{{Target: "note", Kind: "default"}}
		}, "COLUMN_REQUIRED", true},
		{"generated_written", func(m *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			m.Tables[0].Target.ColumnKinds["name"] = "stored"
			r.Columns = []DataTransferColumnMapping{dataTransferConstantRule("name", "text", text("x"))}
			r.ExcludeSources = []string{"name"}
		}, "INVALID_TRANSFER_CONFIG", true},
		{"rule_count", func(_ *DataTransferMetadata, _ *DataTransferTableRule, o *DataTransferOptions) {
			o.Tables = append(o.Tables, DataTransferTableRule{})
		}, "INVALID_TRANSFER_CONFIG", true},
		{"rule_for_created_table", func(m *DataTransferMetadata, r *DataTransferTableRule, o *DataTransferOptions) {
			m.Tables[0].Target, m.Tables[0].TargetMissing, m.Tables[0].TargetFingerprint = nil, true, "sha256:missing"
			o.SchemaPolicy = "create_missing"
			r.ExcludeSources = []string{"name"}
		}, "CAPABILITY_UNSUPPORTED", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			metadata := DataTransferMetadata{Version: dataTransferMetadataVersion, Driver: Postgres, Tables: []DataTransferTableMetadata{dataTransferAssessmentFixture("source_item", "item")}}
			var rule DataTransferTableRule
			options := DataTransferOptions{}
			test.change(&metadata, &rule, &options)
			options.Tables = append([]DataTransferTableRule{rule}, options.Tables...)
			out := AssessDataTransfer(metadata, options)
			blocked := dataTransferHasBlocker(out.Issues) || (len(out.Tables) == 1 && out.Tables[0].State == "blocked")
			if blocked != test.blocked {
				t.Fatalf("blocked %t, want %t: %+v", blocked, test.blocked, out)
			}
			if test.issue != "" && !dataTransferAssessmentHasIssue(out, test.issue) {
				t.Errorf("missing %s: %+v", test.issue, out)
			}
			if test.name == "rename" && (len(out.Tables[0].Columns) != 2 || out.Tables[0].Columns[1] != (DataTransferColumnMapping{Target: "name", Kind: "source", Source: "full_name"})) {
				t.Errorf("effective mapping: %+v", out.Tables[0].Columns)
			}
			if test.name == "exclude_source" && (out.Tables[0].Columns[1].Kind != "omit" || dataTransferAssessmentHasIssue(out, "COLUMN_REQUIRED")) {
				t.Errorf("excluded source was still required: %+v", out.Tables[0])
			}
		})
	}
}

func dataTransferKeyIndex(name string, primary bool, columns []string, collation *string) (Index, DataIndexDetails) {
	terms := make([]DataIndexTerm, 0, len(columns))
	for _, column := range columns {
		terms = append(terms, DataIndexTerm{Column: &column, Definition: column, Collation: collation, DefaultOperatorClass: dataBool(true)})
	}
	return Index{Name: name, Columns: columns, Unique: true, Primary: primary}, DataIndexDetails{
		Terms: terms, Method: "btree", Valid: dataBool(true), Ready: dataBool(true), Immediate: dataBool(true),
	}
}

func dataTransferWithKey(info *DataTableInfo, name string, primary bool, columns []string, collation *string) {
	index, details := dataTransferKeyIndex(name, primary, columns, collation)
	info.Table.Indexes = append(info.Table.Indexes, index)
	if info.IndexDetails == nil {
		info.IndexDetails = map[string]DataIndexDetails{}
	}
	info.IndexDetails[name] = details
}

func TestAssessDataTransferMatchKey(t *testing.T) {
	text := func(s string) *string { return &s }
	composite := func(m *DataTransferMetadata, r *DataTransferTableRule, collation string) {
		m.Tables[0].Source.Table.Columns[1].Nullable = false
		m.Tables[0].Target.Table.Columns[1].Nullable = false
		dataTransferWithKey(m.Tables[0].Source, "src_id_name", false, []string{"name", "id"}, text(collation))
		dataTransferWithKey(m.Tables[0].Target, "item_id_name", false, []string{"name", "id"}, text(collation))
		r.MatchKey = []string{"id", "name"}
	}
	edit := func(m *DataTransferMetadata, change func(*DataIndexDetails)) {
		details := m.Tables[0].Target.IndexDetails["item_pkey"]
		details.Terms = slices.Clone(details.Terms)
		change(&details)
		m.Tables[0].Target.IndexDetails["item_pkey"] = details
	}
	for _, test := range []struct {
		name    string
		change  func(*DataTransferMetadata, *DataTransferTableRule, *DataTransferOptions)
		issue   string
		blocked bool
		unique  bool
	}{
		{"primary_key", func(*DataTransferMetadata, *DataTransferTableRule, *DataTransferOptions) {}, "", false, true},
		{"no_primary_key", func(m *DataTransferMetadata, _ *DataTransferTableRule, _ *DataTransferOptions) {
			m.Tables[0].Target.Table.Indexes = nil
		}, "MATCH_KEY_INVALID", true, false},
		{"source_unverified", func(m *DataTransferMetadata, _ *DataTransferTableRule, _ *DataTransferOptions) {
			m.Tables[0].Source.Table.Indexes = nil
		}, "SOURCE_KEY_UNVERIFIED", false, false},
		{"partial", func(m *DataTransferMetadata, _ *DataTransferTableRule, _ *DataTransferOptions) {
			edit(m, func(d *DataIndexDetails) { d.Partial = true })
		}, "MATCH_KEY_INVALID", true, false},
		{"expression", func(m *DataTransferMetadata, _ *DataTransferTableRule, _ *DataTransferOptions) {
			edit(m, func(d *DataIndexDetails) { d.Terms[0].Expression = true })
		}, "MATCH_KEY_INVALID", true, false},
		{"prefix", func(m *DataTransferMetadata, _ *DataTransferTableRule, _ *DataTransferOptions) {
			length := int64(4)
			edit(m, func(d *DataIndexDetails) { d.Terms[0].PrefixLength = &length })
		}, "MATCH_KEY_INVALID", true, false},
		{"operator_class", func(m *DataTransferMetadata, _ *DataTransferTableRule, _ *DataTransferOptions) {
			edit(m, func(d *DataIndexDetails) { d.Terms[0].DefaultOperatorClass = dataBool(false) })
		}, "MATCH_KEY_INVALID", true, false},
		{"deferred", func(m *DataTransferMetadata, _ *DataTransferTableRule, _ *DataTransferOptions) {
			edit(m, func(d *DataIndexDetails) { d.Immediate = dataBool(false) })
		}, "MATCH_KEY_INVALID", true, false},
		{"invalid_index", func(m *DataTransferMetadata, _ *DataTransferTableRule, _ *DataTransferOptions) {
			edit(m, func(d *DataIndexDetails) { d.Valid = dataBool(false) })
		}, "MATCH_KEY_INVALID", true, false},
		{"details_missing", func(m *DataTransferMetadata, _ *DataTransferTableRule, _ *DataTransferOptions) {
			delete(m.Tables[0].Target.IndexDetails, "item_pkey")
		}, "METADATA_INCOMPLETE", true, false},
		{"composite", func(m *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			composite(m, r, "C")
		}, "", false, true},
		{"default_collation", func(m *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			composite(m, r, "default")
		}, "MATCH_KEY_COLLATION_DIFFERS", false, false},
		{"uncovered_key", func(_ *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			r.MatchKey = []string{"name"}
		}, "MATCH_KEY_INVALID", true, false},
		{"unknown_key_column", func(_ *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			r.MatchKey = []string{"nope"}
		}, "MATCH_KEY_INVALID", true, false},
		{"constant_key", func(m *DataTransferMetadata, r *DataTransferTableRule, _ *DataTransferOptions) {
			composite(m, r, "C")
			r.Columns = []DataTransferColumnMapping{dataTransferConstantRule("name", "text", text("x"))}
			r.ExcludeSources = []string{"name"}
		}, "MATCH_KEY_INVALID", true, false},
		{"key_without_skip_policy", func(_ *DataTransferMetadata, r *DataTransferTableRule, o *DataTransferOptions) {
			o.WritePolicy = "insert"
			r.MatchKey = []string{"id"}
		}, "INVALID_TRANSFER_CONFIG", true, false},
		{"created_table", func(m *DataTransferMetadata, _ *DataTransferTableRule, o *DataTransferOptions) {
			m.Tables[0].Target, m.Tables[0].TargetMissing, m.Tables[0].TargetFingerprint = nil, true, "sha256:missing"
			o.SchemaPolicy = "create_missing"
		}, "CAPABILITY_UNSUPPORTED", true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			pair := dataTransferAssessmentFixture("source_item", "item")
			dataTransferWithKey(pair.Source, "source_item_pkey", true, []string{"id"}, nil)
			dataTransferWithKey(pair.Target, "item_pkey", true, []string{"id"}, nil)
			metadata := DataTransferMetadata{Version: dataTransferMetadataVersion, Driver: Postgres, Tables: []DataTransferTableMetadata{pair}}
			var rule DataTransferTableRule
			options := DataTransferOptions{WritePolicy: "insert_skip_existing"}
			test.change(&metadata, &rule, &options)
			options.Tables = []DataTransferTableRule{rule}
			out := AssessDataTransfer(metadata, options)
			table := out.Tables[0]
			if (table.State == "blocked") != test.blocked {
				t.Fatalf("blocked %t, want %t: %+v", table.State == "blocked", test.blocked, table)
			}
			if test.issue != "" && !dataTransferAssessmentHasIssue(out, test.issue) {
				t.Errorf("missing %s: %+v", test.issue, table)
			}
			if !test.blocked && (table.MatchKey == nil || table.MatchKey.SourceUnique != test.unique) {
				t.Errorf("match key: %+v", table.MatchKey)
			}
			if test.name == "primary_key" && (table.MatchKey.Index != "item_pkey" || !slices.Equal(table.MatchKey.Columns, []string{"id"})) {
				t.Errorf("default key was not the target primary key: %+v", table.MatchKey)
			}
		})
	}
}

func TestAssessDataTransferSQLiteKeyCollation(t *testing.T) {
	ctx := context.Background()
	src, dst := openTransferDB(t), openTransferDB(t)
	run(t, src, "CREATE TABLE item (id INTEGER PRIMARY KEY, code TEXT NOT NULL UNIQUE)")
	run(t, dst, "CREATE TABLE item (id INTEGER PRIMARY KEY, code TEXT NOT NULL COLLATE NOCASE UNIQUE)")
	metadata, err := InspectDataTransfer(ctx, src, dst, DataTransferMetadataReq{Tables: []DataTransferTablePair{{Source: "item", Target: "item"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		key    []string
		issue  string
		unique bool
	}{
		{nil, "", true},
		{[]string{"code"}, "MATCH_KEY_COLLATION_DIFFERS", false},
	} {
		out := AssessDataTransfer(metadata, DataTransferOptions{WritePolicy: "insert_skip_existing", Tables: []DataTransferTableRule{{MatchKey: test.key}}})
		table := out.Tables[0]
		if table.State == "blocked" || table.MatchKey == nil || table.MatchKey.SourceUnique != test.unique {
			t.Fatalf("key %v: %+v", test.key, table)
		}
		if test.issue != "" && !dataTransferAssessmentHasIssue(out, test.issue) {
			t.Errorf("key %v: missing %s: %+v", test.key, test.issue, table.Issues)
		}
	}
}

func TestAssessDataTransferFilter(t *testing.T) {
	text := func(s string) *string { return &s }
	constant := func(typ string, value *string) *DataTransferConstant {
		return &DataTransferConstant{Type: typ, Value: value}
	}
	leaf := func(op, column string, value *DataTransferConstant) *DataTransferFilter {
		return &DataTransferFilter{Op: op, Column: column, Value: value}
	}
	for _, test := range []struct {
		name    string
		change  func(*DataTransferMetadata)
		filter  *DataTransferFilter
		sql     string
		args    []any
		issue   string
		blocked bool
	}{
		{"equals_binds_text", nil, leaf("eq", "name", constant("text", text("x' OR '1'='1"))), `"name" = $1`, []any{"x' OR '1'='1"}, "", false},
		{"and_or", nil, &DataTransferFilter{Op: "and", Children: []DataTransferFilter{
			{Op: "eq", Column: "name", Value: constant("text", text("a"))},
			{Op: "or", Children: []DataTransferFilter{
				{Op: "gt", Column: "id", Value: constant("integer", text("10"))},
				{Op: "is_null", Column: "name"},
			}},
		}}, `("name" = $1 AND ("id" > $2 OR "name" IS NULL))`, []any{"a", int64(10)}, "", false},
		{"in_values", nil, &DataTransferFilter{Op: "in", Column: "id", Values: []DataTransferConstant{{Type: "integer", Value: text("1")}, {Type: "integer", Value: text("2")}}}, `"id" IN ($1, $2)`, []any{int64(1), int64(2)}, "", false},
		{"between", nil, &DataTransferFilter{Op: "between", Column: "id", From: constant("integer", text("1")), To: constant("integer", text("9"))}, `"id" BETWEEN $1 AND $2`, []any{int64(1), int64(9)}, "", false},
		{"unknown_column", nil, leaf("eq", "nope", constant("text", text("x"))), "", nil, "FILTER_INVALID", true},
		{"type_differs", nil, leaf("eq", "name", constant("integer", text("1"))), "", nil, "TYPE_CONVERSION_REQUIRED", true},
		{"null_comparison", nil, leaf("eq", "name", constant("text", nil)), "", nil, "FILTER_INVALID", true},
		{"bool_order", func(m *DataTransferMetadata) {
			m.Tables[0].Source.Table.Columns = append(m.Tables[0].Source.Table.Columns, Column{Name: "active", Type: "boolean"})
			dataTransferAddTarget(m, Column{Name: "active", Type: "boolean"})
		}, leaf("gt", "active", constant("boolean", text("true"))), "", nil, "FILTER_INVALID", true},
		{"unknown_operator", nil, leaf("like", "name", constant("text", text("x"))), "", nil, "FILTER_INVALID", true},
		{"group_with_column", nil, &DataTransferFilter{Op: "and", Column: "name", Children: []DataTransferFilter{{Op: "is_null", Column: "name"}}}, "", nil, "FILTER_INVALID", true},
		{"leaf_with_children", nil, &DataTransferFilter{Op: "eq", Column: "name", Value: constant("text", text("x")), Children: []DataTransferFilter{{Op: "is_null", Column: "name"}}}, "", nil, "FILTER_INVALID", true},
		{"empty_group", nil, &DataTransferFilter{Op: "and"}, "", nil, "FILTER_INVALID", true},
		{"empty_in", nil, &DataTransferFilter{Op: "in", Column: "name"}, "", nil, "FILTER_INVALID", true},
		{"null_in", nil, &DataTransferFilter{Op: "in", Column: "name", Values: []DataTransferConstant{*constant("text", nil)}}, "", nil, "FILTER_INVALID", true},
		{"missing_bound", nil, &DataTransferFilter{Op: "between", Column: "id", From: constant("integer", text("1"))}, "", nil, "FILTER_INVALID", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			metadata := DataTransferMetadata{Version: dataTransferMetadataVersion, Driver: Postgres, Tables: []DataTransferTableMetadata{dataTransferAssessmentFixture("source_item", "item")}}
			if test.change != nil {
				test.change(&metadata)
			}
			out := AssessDataTransfer(metadata, DataTransferOptions{Tables: []DataTransferTableRule{{Filter: test.filter}}})
			table := out.Tables[0]
			blocked := dataTransferHasBlocker(out.Issues) || table.State == "blocked"
			if blocked != test.blocked {
				t.Fatalf("blocked %t, want %t: %+v", blocked, test.blocked, table)
			}
			if test.issue != "" && !dataTransferAssessmentHasIssue(out, test.issue) {
				t.Errorf("missing %s: %+v", test.issue, table.Issues)
			}
			if test.sql != "" && (table.FilterSQL != test.sql || !slices.Equal(table.FilterArgs, test.args)) {
				t.Errorf("filter SQL %q args %#v, want %q %#v", table.FilterSQL, table.FilterArgs, test.sql, test.args)
			}
		})
	}
}

func TestAssessDataTransferRowLimit(t *testing.T) {
	for _, test := range []struct {
		name    string
		change  func(*DataTransferMetadata, *DataTransferTableRule)
		issue   string
		blocked bool
	}{
		{"no_limit", nil, "", false},
		{"limit_needs_order", func(_ *DataTransferMetadata, r *DataTransferTableRule) { r.Limit = 10 }, "LIMIT_ORDER_REQUIRED", true},
		{"order_needs_limit", func(_ *DataTransferMetadata, r *DataTransferTableRule) { r.OrderBy = []string{"id"} }, "INVALID_TRANSFER_CONFIG", true},
		{"negative_limit", func(_ *DataTransferMetadata, r *DataTransferTableRule) { r.Limit = -1 }, "LIMIT_INVALID", true},
		{"unique_order", func(m *DataTransferMetadata, r *DataTransferTableRule) {
			dataTransferWithKey(m.Tables[0].Source, "source_item_pkey", true, []string{"id"}, nil)
			r.Limit, r.OrderBy = 10, []string{"id"}
		}, "", false},
		{"unique_key_covered", func(m *DataTransferMetadata, r *DataTransferTableRule) {
			dataTransferWithKey(m.Tables[0].Source, "source_item_pkey", true, []string{"id"}, nil)
			r.Limit, r.OrderBy = 10, []string{"name", "id"}
		}, "", false},
		{"non_unique_order", func(m *DataTransferMetadata, r *DataTransferTableRule) {
			dataTransferWithKey(m.Tables[0].Source, "source_item_pkey", true, []string{"id"}, nil)
			r.Limit, r.OrderBy = 10, []string{"name"}
		}, "ORDER_UNSTABLE", true},
		{"nullable_key", func(m *DataTransferMetadata, r *DataTransferTableRule) {
			dataTransferWithKey(m.Tables[0].Source, "source_item_pkey", true, []string{"id"}, nil)
			m.Tables[0].Source.Table.Columns[0].Nullable = true
			r.Limit, r.OrderBy = 10, []string{"id"}
		}, "ORDER_UNSTABLE", true},
		{"unknown_order", func(_ *DataTransferMetadata, r *DataTransferTableRule) { r.Limit, r.OrderBy = 10, []string{"nope"} }, "ORDER_BY_INVALID", true},
		{"duplicate_order", func(m *DataTransferMetadata, r *DataTransferTableRule) {
			dataTransferWithKey(m.Tables[0].Source, "source_item_pkey", true, []string{"id"}, nil)
			r.Limit, r.OrderBy = 10, []string{"id", "id"}
		}, "ORDER_BY_INVALID", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			metadata := DataTransferMetadata{Version: dataTransferMetadataVersion, Driver: Postgres, Tables: []DataTransferTableMetadata{dataTransferAssessmentFixture("source_item", "item")}}
			var rule DataTransferTableRule
			if test.change != nil {
				test.change(&metadata, &rule)
			}
			out := AssessDataTransfer(metadata, DataTransferOptions{Tables: []DataTransferTableRule{rule}})
			table := out.Tables[0]
			blocked := dataTransferHasBlocker(out.Issues) || table.State == "blocked"
			if blocked != test.blocked {
				t.Fatalf("blocked %t, want %t: %+v", blocked, test.blocked, table)
			}
			if test.issue != "" && !dataTransferAssessmentHasIssue(out, test.issue) {
				t.Errorf("missing %s: %+v", test.issue, table.Issues)
			}
		})
	}
}

func TestBindDataTransferPlanRules(t *testing.T) {
	options := DataTransferOptions{Tables: []DataTransferTableRule{{ExcludeSources: []string{"name"}}}}
	plan, _, err := BindDataTransferPlan(dataTransferBindMetadata(), options)
	if err != nil {
		t.Fatal(err)
	}
	plain, _, err := BindDataTransferPlan(dataTransferBindMetadata(), DataTransferOptions{})
	if err != nil || plain.Digest == plan.Digest {
		t.Fatalf("table rules were not bound into the plan digest: %v", err)
	}
	changed := plan
	changed.Options.Tables = []DataTransferTableRule{{}}
	if issues := VerifyDataTransferPlan(changed, dataTransferBindMetadata()); len(issues) != 1 || issues[0].Code != "PLAN_STALE" {
		t.Fatalf("a rule edited after review was accepted: %+v", issues)
	}
}
