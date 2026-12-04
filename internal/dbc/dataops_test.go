package dbc

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestInspectDataTableSQLite(t *testing.T) {
	ctx := context.Background()
	db := openTransferDB(t)
	run(t, db, `CREATE TABLE users (
 id INTEGER PRIMARY KEY,
 name TEXT COLLATE NOCASE NOT NULL,
 amount INTEGER CHECK (amount >= 0),
 label TEXT GENERATED ALWAYS AS (upper(name)) VIRTUAL,
 doubled INTEGER GENERATED ALWAYS AS (amount * 2) STORED
);
CREATE UNIQUE INDEX users_name ON users(name COLLATE NOCASE DESC, id);
CREATE INDEX users_lower ON users(lower(name)) WHERE amount > 0;
CREATE TABLE audit (id INTEGER);
INSERT INTO users(id, name, amount) VALUES (1, 'Ann', 3)`)
	if _, err := db.sql.ExecContext(ctx, `CREATE TRIGGER users_added AFTER INSERT ON users BEGIN INSERT INTO audit VALUES (NEW.id); END`); err != nil {
		t.Fatal(err)
	}
	var before int
	if err := db.sql.QueryRowContext(ctx, "PRAGMA schema_version").Scan(&before); err != nil {
		t.Fatal(err)
	}

	got, err := db.InspectDataTable(ctx, "main", "users")
	if err != nil {
		t.Fatal(err)
	}
	if got.Table == nil || len(got.Table.Columns) != 5 {
		t.Fatalf("generated columns were omitted: %+v", got.Table)
	}
	if got.ColumnKinds["id"] != "ordinary" || got.ColumnKinds["label"] != "virtual" || got.ColumnKinds["doubled"] != "stored" {
		t.Fatalf("column kinds: %+v", got.ColumnKinds)
	}
	if !got.Table.Columns[0].AutoInc || got.Table.Columns[0].Nullable {
		t.Errorf("rowid metadata: %+v", got.Table.Columns[0])
	}
	plain := got.IndexDetails["users_name"]
	if plain.Partial || len(plain.Terms) != 2 {
		t.Fatalf("plain index: %+v", plain)
	}
	first := plain.Terms[0]
	if first.Column == nil || *first.Column != "name" || first.Collation == nil || *first.Collation != "NOCASE" || !first.Desc || first.Expression {
		t.Errorf("index key order/collation: %+v", first)
	}
	expression := got.IndexDetails["users_lower"]
	if !expression.Partial || len(expression.Terms) != 1 || !expression.Terms[0].Expression || expression.Terms[0].Column != nil {
		t.Errorf("expression index was treated as plain columns: %+v", expression)
	}
	if len(got.Triggers) != 1 || got.Triggers[0].Name != "users_added" || got.Triggers[0].Definition == "" {
		t.Errorf("trigger definitions: %+v", got.Triggers)
	}
	if got.Capabilities.Inspection.Status != DataSupported || got.Capabilities.Transactions.Status != DataSupported {
		t.Errorf("SQLite table capabilities: %+v", got.Capabilities)
	}
	for scope, capability := range map[string]DataCapability{
		"columns": got.Capabilities.Columns,
		"indexes": got.Capabilities.Indexes,
		"checks": got.Capabilities.Checks,
		"permissions": got.Capabilities.Permissions,
	} {
		if capability.Status != DataUnknown || capability.Code != "METADATA_INCOMPLETE" || capability.Reason == "" {
			t.Errorf("%s must retain its incomplete status: %+v", scope, capability)
		}
	}

	var after int
	if err := db.sql.QueryRowContext(ctx, "PRAGMA schema_version").Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Errorf("inspection changed the schema: %d -> %d", before, after)
	}
	for table, want := range map[string]int64{"users": 1, "audit": 0} {
		n, err := db.Count(ctx, RowsReq{Schema: "main", Table: table})
		if err != nil || n != want {
			t.Errorf("inspection changed %s: count %d, want %d, error %v", table, n, want, err)
		}
	}
}

func TestInspectDataTableOrdinaryColumns(t *testing.T) {
	db := openTransferDB(t)
	run(t, db, `CREATE TABLE ordinary (name TEXT NOT NULL, note TEXT DEFAULT 'local')`)
	got, err := db.InspectDataTable(context.Background(), "main", "ordinary")
	if err != nil {
		t.Fatal(err)
	}
	if got.Capabilities.Columns.Status != DataSupported || got.Capabilities.Indexes.Status != DataSupported || got.Capabilities.ForeignKeys.Status != DataSupported {
		t.Fatalf("ordinary catalog metadata: %+v", got.Capabilities)
	}
	if got.Table.Columns[0].Nullable || got.Table.Columns[1].Default == nil || *got.Table.Columns[1].Default != "'local'" {
		t.Errorf("column metadata: %+v", got.Table.Columns)
	}
}

func TestInspectDataTableRowid(t *testing.T) {
	for _, tc := range []struct {
		name, ddl string
		auto      bool
		nullable  bool
	}{
		{"rowid", "CREATE TABLE item (id INTEGER PRIMARY KEY)", true, false},
		{"without_rowid", "CREATE TABLE item (id INTEGER PRIMARY KEY) WITHOUT ROWID", false, false},
		{"descending", "CREATE TABLE item (id INTEGER PRIMARY KEY DESC)", false, true},
		{"int_key", "CREATE TABLE item (id INT PRIMARY KEY)", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := openTransferDB(t)
			run(t, db, tc.ddl)
			got, err := db.InspectDataTable(context.Background(), "main", "item")
			if err != nil {
				t.Fatal(err)
			}
			column := got.Table.Columns[0]
			if column.AutoInc != tc.auto || column.Nullable != tc.nullable {
				t.Errorf("rowid generation must use table/index metadata: %+v", column)
			}
		})
	}
}

func TestInspectDataTableForeignKeyDeferralUnknown(t *testing.T) {
	db := openTransferDB(t)
	run(t, db, `CREATE TABLE parent (id INTEGER PRIMARY KEY);
CREATE TABLE child (parent_id INTEGER REFERENCES parent(id) DEFERRABLE INITIALLY DEFERRED)`)
	got, err := db.InspectDataTable(context.Background(), "main", "child")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Table.ForeignKeys) != 1 || got.Capabilities.ForeignKeys.Status != DataUnknown || got.Capabilities.ForeignKeys.Code != "METADATA_INCOMPLETE" {
		t.Fatalf("deferral must not be inferred from foreign_key_list: %+v", got)
	}
}

func TestInspectDataTableSQLiteFileAliases(t *testing.T) {
	ctx := context.Background()
	src := openTransferDB(t)
	run(t, src, "CREATE TABLE item (id INTEGER PRIMARY KEY)")
	original, err := src.InspectDataTable(ctx, "main", "item")
	if err != nil {
		t.Fatal(err)
	}
	if original.Capabilities.DatabaseIdentity.Status != DataSupported || original.SQLiteFile == nil || !filepath.IsAbs(original.SQLiteFile.Path) {
		t.Fatalf("SQLite file observation: %+v", original)
	}
	for _, kind := range []string{"same_path", "symlink", "hardlink", "different_file"} {
		t.Run(kind, func(t *testing.T) {
			path := src.spec.Database
			switch kind {
			case "symlink", "hardlink":
				path = filepath.Join(t.TempDir(), "alias.db")
				link := os.Symlink
				if kind == "hardlink" {
					link = os.Link
				}
				if err := link(src.spec.Database, path); err != nil {
					t.Skipf("filesystem does not support this alias: %v", err)
				}
			case "different_file":
				other := openTransferDB(t)
				run(t, other, "CREATE TABLE item (id INTEGER PRIMARY KEY)")
				path = other.spec.Database
			}
			alias, err := Open(ctx, Spec{Driver: SQLite, Database: path})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { alias.Close() })
			observed, err := alias.InspectDataTable(ctx, "main", "item")
			if err != nil {
				t.Fatal(err)
			}
			same, capability := original.SameSQLiteFile(observed)
			if capability.Status != DataSupported || same == nil || *same != (kind != "different_file") {
				t.Fatalf("file comparison: same=%v, capability=%+v", same, capability)
			}
		})
	}
}

func TestSameSQLiteFileRequiresRuntimeObservation(t *testing.T) {
	db := openTransferDB(t)
	run(t, db, "CREATE TABLE item (id INTEGER PRIMARY KEY)")
	observed, err := db.InspectDataTable(context.Background(), "main", "item")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(observed)
	if err != nil {
		t.Fatal(err)
	}
	var restored DataTableInfo
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	for _, candidate := range []DataTableInfo{{}, restored} {
		same, capability := observed.SameSQLiteFile(candidate)
		if same != nil || capability.Status != DataUnknown || capability.Code != "METADATA_INCOMPLETE" {
			t.Fatalf("missing runtime evidence must remain unknown: %v, %+v", same, capability)
		}
	}
}

func TestSameSQLiteFileRejectsReplacedPath(t *testing.T) {
	db := openTransferDB(t)
	run(t, db, "CREATE TABLE item (id INTEGER PRIMARY KEY)")
	observed, err := db.InspectDataTable(context.Background(), "main", "item")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(db.spec.Database, db.spec.Database+".old"); err != nil {
		t.Skipf("filesystem cannot rename an open database: %v", err)
	}
	if err := os.WriteFile(db.spec.Database, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	same, capability := observed.SameSQLiteFile(observed)
	if same != nil || capability.Status != DataUnknown || capability.Code != "METADATA_INCOMPLETE" {
		t.Fatalf("replaced path reused stale identity: %v, %+v", same, capability)
	}
}

func TestInspectDataTableSQLiteSessionIdentityUnknown(t *testing.T) {
	for _, schema := range []string{"main", "aux", "temp"} {
		t.Run(schema, func(t *testing.T) {
			pool, err := sql.Open("sqlite3", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { pool.Close() })
			pool.SetMaxOpenConns(1)
			ctx := context.Background()
			if schema == "aux" {
				if _, err := pool.ExecContext(ctx, "ATTACH DATABASE ? AS aux", openTransferDB(t).spec.Database); err != nil {
					t.Fatal(err)
				}
			}
			db := &DB{driver: SQLite, sql: pool}
			if _, err := pool.ExecContext(ctx, "CREATE TABLE "+db.qualified(schema, "item")+" (id INTEGER PRIMARY KEY)"); err != nil {
				t.Fatal(err)
			}
			got, err := db.InspectDataTable(ctx, schema, "item")
			if err != nil {
				t.Fatal(err)
			}
			if got.SQLiteFile != nil || got.Capabilities.DatabaseIdentity.Status != DataUnknown || got.Capabilities.DatabaseIdentity.Code != "METADATA_INCOMPLETE" {
				t.Fatalf("session-local database identity was inferred: %+v", got)
			}
		})
	}
}

func TestInspectDataTableUnsupported(t *testing.T) {
	for _, driver := range []string{MongoDB, ClickHouse, Redis, Elasticsearch} {
		db := &DB{driver: driver}
		got, err := db.InspectDataTable(context.Background(), "test", "item")
		if err != nil || got.Table != nil || got.Capabilities.Inspection.Status != DataUnsupported || got.Capabilities.Inspection.Code != "CAPABILITY_UNSUPPORTED" {
			t.Errorf("%s: %+v, %v", driver, got, err)
		}
	}
}

func TestInspectDataTableCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	db := &DB{driver: SQLite}
	got, err := db.InspectDataTable(ctx, "main", "item")
	if !errors.Is(err, context.Canceled) || got.Table != nil {
		t.Fatalf("cancelled inspection: %+v, %v", got, err)
	}
}
