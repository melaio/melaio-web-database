package dbc

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// The configured database must be disposable and allow schema creation.
// Each test owns a fresh schema and removes only that schema.
func dataOpsPostgresDB(t *testing.T) (*DB, string) {
	t.Helper()
	dsn := os.Getenv("MELAIO_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set MELAIO_TEST_POSTGRES_DSN to run PostgreSQL integration tests")
	}
	pool, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var version int
	if err := pool.QueryRowContext(ctx, "SHOW server_version_num").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version < 120000 {
		t.Skip("the generated-column fixture requires PostgreSQL 12 or newer")
	}
	db := &DB{driver: Postgres, sql: pool}
	schema := fmt.Sprintf("melaio_dataops_%d", time.Now().UnixNano())
	if _, err := pool.ExecContext(ctx, "CREATE SCHEMA "+db.Quote(schema)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := pool.ExecContext(ctx, "DROP SCHEMA "+db.Quote(schema)+" CASCADE"); err != nil {
			t.Errorf("remove test schema: %v", err)
		}
	})
	return db, schema
}

func TestInspectDataTablePostgres(t *testing.T) {
	db, schema := dataOpsPostgresDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	parents, items, audit := db.qualified(schema, "parents"), db.qualified(schema, "items"), db.qualified(schema, "audit")
	function := db.qualified(schema, "audit_item")
	for _, statement := range []string{
		"CREATE TABLE " + parents + " (id integer PRIMARY KEY)",
		"CREATE TABLE " + items + ` (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 parent_id integer,
 amount numeric(30,10) NOT NULL DEFAULT 0,
 name text COLLATE "C",
 label text GENERATED ALWAYS AS (upper(name)) STORED,
 CONSTRAINT items_parent_fk FOREIGN KEY (parent_id) REFERENCES ` + parents + `(id) DEFERRABLE INITIALLY DEFERRED,
 CONSTRAINT amount_nonnegative CHECK (amount >= 0)
)`,
		"CREATE INDEX items_name ON " + items + " (name DESC NULLS LAST) INCLUDE (amount)",
		"CREATE UNIQUE INDEX items_lower ON " + items + " ((lower(name))) WHERE name IS NOT NULL",
		"CREATE TABLE " + audit + " (id bigint)",
		"CREATE FUNCTION " + function + "() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN INSERT INTO " + audit + " VALUES (NEW.id); RETURN NEW; END $$",
		"CREATE TRIGGER items_audit AFTER INSERT ON " + items + " FOR EACH ROW EXECUTE FUNCTION " + function + "()",
		"INSERT INTO " + parents + " VALUES (1)",
		"INSERT INTO " + items + " (parent_id, amount, name) VALUES (1, 12.3456789012, 'Ann')",
	} {
		if _, err := db.sql.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.InspectDataTable(ctx, schema, "items")
	if err != nil {
		t.Fatal(err)
	}
	if got.Table == nil || len(got.Table.Columns) != 5 {
		t.Fatalf("table metadata: %+v", got)
	}
	for scope, capability := range map[string]DataCapability{
		"inspection": got.Capabilities.Inspection, "columns": got.Capabilities.Columns,
		"indexes": got.Capabilities.Indexes, "checks": got.Capabilities.Checks,
		"foreignKeys": got.Capabilities.ForeignKeys, "triggers": got.Capabilities.Triggers,
		"transactions": got.Capabilities.Transactions,
	} {
		if capability.Status != DataSupported {
			t.Errorf("%s: %+v", scope, capability)
		}
	}
	if got.Capabilities.Permissions.Status != DataUnknown || got.Capabilities.DatabaseIdentity.Status != DataUnknown {
		t.Error("catalog access was mistaken for verified permissions or physical identity")
	}
	identity := got.PostgresIdentity
	if identity == nil || identity.Database == "" || identity.DatabaseOID == "" || identity.RelationOID == "" || identity.Schema != schema || identity.Table != "items" || identity.InRecovery == nil {
		t.Fatalf("PostgreSQL object identity observations: %+v", identity)
	}
	if identity.SystemIdentifier == nil {
		if identity.Inspection.Status != DataUnknown {
			t.Error("missing system identifier was treated as complete identity metadata")
		}
	} else if *identity.SystemIdentifier == "" || identity.Inspection.Status != DataSupported {
		t.Errorf("system identifier observation: %+v", identity)
	}
	id := got.ColumnDetails["id"]
	if id.Identity != "always" || id.Sequence == nil || !got.Table.Columns[0].AutoInc {
		t.Errorf("identity metadata: %+v", id)
	}
	privileges := got.PostgresPrivileges
	if privileges == nil || privileges.Inspection.Status != DataSupported || privileges.Role == "" || privileges.SessionUser == "" || len(privileges.Columns) != 5 {
		t.Fatalf("owner privilege snapshot: %+v", privileges)
	}
	for name, flag := range map[string]*bool{
		"schema usage": privileges.SchemaUsage, "schema create": privileges.SchemaCreate,
		"select": privileges.Select, "insert": privileges.Insert,
		"update": privileges.Update, "delete": privileges.Delete,
	} {
		if flag == nil || !*flag {
			t.Errorf("owner %s privilege: %v", name, flag)
		}
	}
	if id.Sequence != nil {
		sequence, exists := privileges.Sequences[*id.Sequence]
		if !exists || sequence.Usage == nil || !*sequence.Usage || sequence.Select == nil || !*sequence.Select || sequence.Update == nil || !*sequence.Update {
			t.Errorf("owned sequence privileges: %+v", privileges.Sequences)
		}
	}
	generated := got.ColumnDetails["label"]
	if got.ColumnKinds["label"] != "stored" || generated.Expression == nil || got.Table.Columns[4].Default != nil {
		t.Errorf("generated expression was lost or reported as a default: %+v", generated)
	}
	if !strings.Contains(got.Table.DDL, "GENERATED ALWAYS AS (") || !strings.Contains(got.Table.DDL, ") STORED") {
		t.Errorf("generated DDL: %s", got.Table.DDL)
	}
	index := got.IndexDetails["items_name"]
	if len(index.Terms) != 1 || !slices.Equal(index.IncludedColumns, []string{"amount"}) {
		t.Fatalf("INCLUDE columns were mixed into the key: %+v", index)
	}
	term := index.Terms[0]
	if term.Column == nil || *term.Column != "name" || !term.Desc || term.NullsFirst == nil || *term.NullsFirst || term.Collation == nil || term.OperatorClass == nil {
		t.Errorf("index term details: %+v", term)
	}
	expression := got.IndexDetails["items_lower"]
	if !expression.Partial || expression.Predicate == nil || len(expression.Terms) != 1 || !expression.Terms[0].Expression || expression.Terms[0].Definition == "" {
		t.Errorf("expression/partial index: %+v", expression)
	}
	fk := got.ForeignKeyDetails["items_parent_fk"]
	if fk.Deferrable == nil || !*fk.Deferrable || fk.InitiallyDeferred == nil || !*fk.InitiallyDeferred || fk.Validated == nil || !*fk.Validated {
		t.Errorf("foreign-key deferral: %+v", fk)
	}
	if len(got.Checks) != 1 || got.Checks[0].Name != "amount_nonnegative" || got.Checks[0].Validated == nil || !*got.Checks[0].Validated || got.Checks[0].Enforced == nil || !*got.Checks[0].Enforced {
		t.Errorf("CHECK metadata: %+v", got.Checks)
	}
	if len(got.Triggers) != 1 || got.Triggers[0].Enabled != "O" || got.Triggers[0].FunctionDefinition == "" {
		t.Errorf("trigger metadata: %+v", got.Triggers)
	}
	for _, table := range []string{items, audit} {
		var count int
		if err := db.sql.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&count); err != nil || count != 1 {
			t.Errorf("inspection changed data: count %d, error %v", count, err)
		}
	}
}

func TestInspectDataTablePostgresLimitedPrivileges(t *testing.T) {
	db, schema := dataOpsPostgresDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	// This test deliberately changes session state. An isolated single-
	// connection pool keeps SET ROLE and inspection on the same session.
	db.sql.SetMaxOpenConns(1)
	db.sql.SetMaxIdleConns(1)
	var superuser bool
	if err := db.sql.QueryRowContext(ctx, `SELECT rolsuper AND current_user = session_user
		FROM pg_roles WHERE rolname = current_user`).Scan(&superuser); err != nil {
		t.Fatal(err)
	}
	if !superuser {
		t.Skip("the limited-role fixture requires a superuser session to create and assume a disposable role")
	}
	role := fmt.Sprintf("melaio_dataops_role_%d", time.Now().UnixNano())
	quotedRole := db.Quote(role)
	if _, err := db.sql.ExecContext(ctx, "CREATE ROLE "+quotedRole+" NOLOGIN NOINHERIT"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		// The fresh role owns no objects. DROP OWNED revokes only this test
		// role's grants before removing it; the schema has its own cleanup.
		for _, statement := range []string{
			"RESET default_transaction_read_only",
			"RESET ROLE",
			"DROP OWNED BY " + quotedRole,
			"DROP ROLE " + quotedRole,
		} {
			if _, err := db.sql.ExecContext(ctx, statement); err != nil {
				t.Errorf("remove limited-role fixture: %v", err)
			}
		}
	})
	items := db.qualified(schema, "limited_items")
	sequence := db.qualified(schema, "limited_items_id_seq")
	for _, statement := range []string{
		"CREATE TABLE " + items + " (id serial PRIMARY KEY, name text, secret text)",
		"INSERT INTO " + items + " (name, secret) VALUES ('keep', 'private')",
		"GRANT USAGE ON SCHEMA " + db.Quote(schema) + " TO " + quotedRole,
		"GRANT SELECT (id), INSERT (name), UPDATE (name) ON " + items + " TO " + quotedRole,
		"GRANT USAGE ON SEQUENCE " + sequence + " TO " + quotedRole,
		"SET ROLE " + quotedRole,
	} {
		if _, err := db.sql.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []struct {
		name, setting string
		readOnly      bool
	}{
		{"read_write", "off", false},
		{"read_only", "on", true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			if _, err := db.sql.ExecContext(ctx, "SET default_transaction_read_only = "+mode.setting); err != nil {
				t.Fatal(err)
			}
			got, err := db.InspectDataTable(ctx, schema, "limited_items")
			if err != nil {
				t.Fatal(err)
			}
			identity := got.PostgresIdentity
			if identity == nil || identity.DatabaseOID == "" || identity.RelationOID == "" || identity.Schema != schema || identity.Table != "limited_items" || got.Capabilities.DatabaseIdentity.Status != DataUnknown {
				t.Fatalf("limited-role identity observations: %+v", identity)
			}
			if identity.SystemIdentifier == nil && identity.Inspection.Status != DataUnknown {
				t.Error("missing control-data permission was mistaken for complete identity metadata")
			}
			p := got.PostgresPrivileges
			if p == nil || p.Inspection.Status != DataSupported || p.Role != role || p.SessionUser == "" || p.SessionUser == role || len(p.Columns) != 3 || len(p.Sequences) != 1 {
				t.Fatalf("limited-role snapshot: %+v", p)
			}
			if got.Capabilities.Permissions.Status != DataUnknown {
				t.Error("ACL visibility was treated as complete operation permission")
			}
			check := func(name string, flag *bool, want bool) {
				t.Helper()
				if flag == nil || *flag != want {
					t.Errorf("%s: %v, want %t", name, flag, want)
				}
			}
			check("read-only session", p.ReadOnly, mode.readOnly)
			check("schema usage", p.SchemaUsage, true)
			check("schema create", p.SchemaCreate, false)
			for name, flag := range map[string]*bool{
				"table select": p.Select, "table insert": p.Insert,
				"table update": p.Update, "table delete": p.Delete,
			} {
				check(name, flag, false)
			}
			check("id select", p.Columns["id"].Select, true)
			check("name select", p.Columns["name"].Select, false)
			check("name insert", p.Columns["name"].Insert, true)
			check("name update", p.Columns["name"].Update, true)
			check("id insert", p.Columns["id"].Insert, false)
			check("secret select", p.Columns["secret"].Select, false)
			check("secret insert", p.Columns["secret"].Insert, false)
			check("secret update", p.Columns["secret"].Update, false)
			for _, privileges := range p.Sequences {
				check("sequence usage", privileges.Usage, true)
				check("sequence select", privileges.Select, false)
				check("sequence update", privileges.Update, false)
			}
		})
	}
	for _, statement := range []string{"RESET default_transaction_read_only", "RESET ROLE"} {
		if _, err := db.sql.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := db.sql.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+items).Scan(&count); err != nil || count != 1 {
		t.Errorf("inspection changed rows: count %d, error %v", count, err)
	}
	var last int64
	var called bool
	if err := db.sql.QueryRowContext(ctx, "SELECT last_value, is_called FROM "+sequence).Scan(&last, &called); err != nil || last != 1 || !called {
		t.Errorf("inspection changed sequence state: last %d, called %t, error %v", last, called, err)
	}
}

func TestInspectDataTablePostgresUnavailablePrivileges(t *testing.T) {
	db, schema := dataOpsPostgresDB(t)
	out := DataTableInfo{Table: &TableInfo{Schema: schema, Name: "missing"}}
	db.inspectPostgresDataPrivileges(context.Background(), &out)
	if out.PostgresPrivileges != nil || out.Capabilities.Permissions.Status != DataUnknown || out.Capabilities.Permissions.Code != "METADATA_INCOMPLETE" {
		t.Fatalf("failed privilege inspection must not synthesize denials or grants: %+v", out)
	}
}

func TestInspectDataTablePostgresIdentityChanges(t *testing.T) {
	db, schema := dataOpsPostgresDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	original := db.qualified(schema, "identity_item")
	renamed := db.qualified(schema, "identity_renamed")
	if _, err := db.sql.ExecContext(ctx, "CREATE TABLE "+original+" (id integer)"); err != nil {
		t.Fatal(err)
	}
	inspect := func(name string) *DataPostgresIdentity {
		t.Helper()
		got, err := db.InspectDataTable(ctx, schema, name)
		if err != nil {
			t.Fatal(err)
		}
		identity := got.PostgresIdentity
		if identity == nil || identity.DatabaseOID == "" || identity.RelationOID == "" || identity.Schema != schema || identity.Table != name || got.Capabilities.DatabaseIdentity.Status != DataUnknown {
			t.Fatalf("object identity observations: %+v", identity)
		}
		return identity
	}
	before := inspect("identity_item")
	if _, err := db.sql.ExecContext(ctx, "ALTER TABLE "+original+" RENAME TO "+db.Quote("identity_renamed")); err != nil {
		t.Fatal(err)
	}
	afterRename := inspect("identity_renamed")
	if afterRename.DatabaseOID != before.DatabaseOID || afterRename.RelationOID != before.RelationOID {
		t.Errorf("rename changed object identity: before %+v, after %+v", before, afterRename)
	}
	for _, statement := range []string{
		"DROP TABLE " + renamed,
		"CREATE TABLE " + renamed + " (id integer)",
	} {
		if _, err := db.sql.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	afterRecreate := inspect("identity_renamed")
	if afterRecreate.DatabaseOID != before.DatabaseOID || afterRecreate.RelationOID == before.RelationOID {
		t.Errorf("name reuse concealed a recreated object: before %+v, after %+v", before, afterRecreate)
	}
}

func TestInspectDataTablePostgresUnavailableIdentity(t *testing.T) {
	db, schema := dataOpsPostgresDB(t)
	out := DataTableInfo{Table: &TableInfo{Schema: schema, Name: "missing"}}
	db.inspectPostgresDataIdentity(context.Background(), &out)
	if out.PostgresIdentity != nil || out.Capabilities.DatabaseIdentity.Status != DataUnknown || out.Capabilities.DatabaseIdentity.Code != "METADATA_INCOMPLETE" {
		t.Fatalf("missing object synthesized identity evidence: %+v", out)
	}
}

func TestInspectDataTransferPostgresCreateReview(t *testing.T) {
	db, schema := dataOpsPostgresDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	for _, statement := range []string{
		"CREATE TABLE " + db.qualified(schema, "plain_source") + " (amount integer NOT NULL, enabled boolean)",
		"CREATE UNLOGGED TABLE " + db.qualified(schema, "unlogged_source") + " (amount integer)",
	} {
		if _, err := db.sql.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"plain_source", "unlogged_source"} {
		t.Run(name, func(t *testing.T) {
			req := DataTransferMetadataReq{
				SrcSchema: schema, DstSchema: schema,
				Tables: []DataTransferTablePair{{Source: name, Target: "missing_target"}},
			}
			metadata, err := InspectDataTransfer(ctx, db, db, req)
			if err != nil {
				t.Fatal(err)
			}
			pair := metadata.Tables[0]
			if !pair.TargetMissing || pair.Target != nil || pair.Source == nil || pair.Source.PostgresTable == nil || pair.Source.PostgresTable.Inspection.Status != DataSupported {
				t.Fatalf("creation metadata: %+v", pair)
			}
			out := AssessDataTransfer(metadata, DataTransferOptions{SchemaPolicy: "create_missing"})
			table := out.Tables[0]
			if name == "plain_source" {
				want := "CREATE TABLE " + db.qualified(schema, "missing_target") + " (\n  \"amount\" integer NOT NULL,\n  \"enabled\" boolean\n)"
				if table.State != "needs_input" || len(table.DDL) != 1 || table.DDL[0].SQL != want || dataTransferHasBlocker(table.Issues) {
					t.Fatalf("plain table creation review: %+v", out)
				}
			} else if table.State != "blocked" || len(table.DDL) != 0 || !dataTransferAssessmentHasIssue(out, "CAPABILITY_UNSUPPORTED") {
				t.Fatalf("unlogged table was silently converted: %+v", out)
			}
			var absent bool
			if err := db.sql.QueryRowContext(ctx, "SELECT to_regclass($1::text) IS NULL", db.qualified(schema, "missing_target")).Scan(&absent); err != nil || !absent {
				t.Errorf("analysis created the target: absent %t, error %v", absent, err)
			}
		})
	}
}

func TestInspectDataTransferPostgresPrimaryKeyReview(t *testing.T) {
	db, schema := dataOpsPostgresDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	for _, statement := range []string{
		"CREATE TABLE " + db.qualified(schema, "key_source") + " (a integer NOT NULL, b bigint NOT NULL, PRIMARY KEY (b, a))",
		"CREATE INDEX " + db.Quote("key_source_lookup") + " ON " + db.qualified(schema, "key_source") + " (a, b)",
		"CREATE UNIQUE INDEX " + db.Quote("key_source_unique") + " ON " + db.qualified(schema, "key_source") + " (a)",
	} {
		if _, err := db.sql.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	req := DataTransferMetadataReq{
		SrcSchema: schema, DstSchema: schema,
		Tables: []DataTransferTablePair{{Source: "key_source", Target: "key_target"}},
	}
	metadata, err := InspectDataTransfer(ctx, db, db, req)
	if err != nil {
		t.Fatal(err)
	}
	out := AssessDataTransfer(metadata, DataTransferOptions{SchemaPolicy: "create_missing"})
	if len(out.Tables) != 1 || out.Tables[0].State != "needs_input" || len(out.Tables[0].DDL) != 4 || dataTransferHasBlocker(out.Tables[0].Issues) || !dataTransferAssessmentHasIssue(out, "TARGET_CONSTRAINT_NAMES") {
		t.Fatalf("primary-key and index creation review: %+v", out)
	}
	var absent bool
	if err := db.sql.QueryRowContext(ctx, "SELECT to_regclass($1::text) IS NULL", db.qualified(schema, "key_target")).Scan(&absent); err != nil || !absent {
		t.Fatalf("analysis created the target: absent %t, error %v", absent, err)
	}
	// Only this fixture executes the reviewed SQL to verify the generated DDL.
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, statement := range out.Tables[0].DDL {
		if _, err := tx.ExecContext(ctx, statement.SQL); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	created, err := db.InspectDataTable(ctx, schema, "key_target")
	if err != nil {
		t.Fatal(err)
	}
	if created.Table == nil || len(created.Table.Columns) != 2 || created.Table.Columns[0].Name != "a" || created.Table.Columns[1].Name != "b" || created.Table.Columns[0].Nullable || created.Table.Columns[1].Nullable {
		t.Fatalf("created column definitions: %+v", created.Table)
	}
	found, foundSecondary, foundUnique := false, false, false
	if len(created.Table.Indexes) != 3 {
		t.Fatalf("created index inventory: %+v", created.Table.Indexes)
	}
	for _, index := range created.Table.Indexes {
		switch {
		case index.Primary:
			found = true
			if !index.Unique || !slices.Equal(index.Columns, []string{"b", "a"}) {
				t.Errorf("created primary-key order: %+v", index)
			}
		case index.Unique:
			foundUnique = true
			if !slices.Equal(index.Columns, []string{"a"}) || index.Name == "key_source_unique" {
				t.Errorf("created unique index order or name: %+v", index)
			}
		default:
			foundSecondary = true
			if !slices.Equal(index.Columns, []string{"a", "b"}) || index.Name == "key_source_lookup" {
				t.Errorf("created secondary index order or name: %+v", index)
			}
		}
	}
	if !found || !foundSecondary || !foundUnique {
		t.Fatal("reviewed DDL omitted the primary key, secondary or unique index")
	}
}

func TestInspectDataTablePostgresSpecialTables(t *testing.T) {
	db, schema := dataOpsPostgresDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, statement := range []string{
		"CREATE TABLE " + db.qualified(schema, "secured") + " (id integer)",
		"ALTER TABLE " + db.qualified(schema, "secured") + " ENABLE ROW LEVEL SECURITY",
		"CREATE TABLE " + db.qualified(schema, "partitioned") + " (id integer) PARTITION BY RANGE (id)",
	} {
		if _, err := db.sql.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"secured", "partitioned"} {
		got, err := db.InspectDataTable(ctx, schema, table)
		if err != nil {
			t.Fatal(err)
		}
		if got.Capabilities.Inspection.Status != DataUnsupported || got.Capabilities.Inspection.Code != "CAPABILITY_UNSUPPORTED" {
			t.Errorf("%s must require explicit support: %+v", table, got.Capabilities.Inspection)
		}
	}
}
