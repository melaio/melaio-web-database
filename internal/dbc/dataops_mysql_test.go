package dbc

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

// The configured server must allow creation of a disposable test database.
func dataOpsMySQLDB(t *testing.T, env string) (*DB, string) {
	t.Helper()
	dsn := os.Getenv(env)
	if dsn == "" {
		t.Skip("set " + env + " to run this integration test")
	}
	pool, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var version string
	if err := pool.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version); err != nil {
		t.Fatal(err)
	}
	var major, minor, patch int
	if _, err := fmt.Sscanf(strings.TrimPrefix(version, "5.5.5-"), "%d.%d.%d", &major, &minor, &patch); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(version), "mariadb") {
		if major < 10 || (major == 10 && minor < 2) {
			t.Skip("the fixture requires MariaDB with generated columns and CHECK constraints")
		}
	} else if major < 8 || (major == 8 && minor == 0 && patch < 16) {
		t.Skip("the fixture requires MySQL 8.0.16 or newer")
	}
	db := &DB{driver: MySQL, sql: pool}
	schema := fmt.Sprintf("melaio_dataops_%d", time.Now().UnixNano())
	if _, err := pool.ExecContext(ctx, "CREATE DATABASE "+db.Quote(schema)+" CHARACTER SET utf8mb4 COLLATE utf8mb4_bin"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := pool.ExecContext(ctx, "DROP DATABASE "+db.Quote(schema)); err != nil {
			t.Errorf("remove test database: %v", err)
		}
	})
	return db, schema
}

func TestInspectDataTableMySQLLimitedPrivileges(t *testing.T) {
	for _, target := range []struct{ name, env string }{
		{"mysql", "MELAIO_TEST_MYSQL_DSN"},
		{"mariadb", "MELAIO_TEST_MARIADB_DSN"},
	} {
		t.Run(target.name, func(t *testing.T) {
			db, schema := dataOpsMySQLDB(t, target.env)
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			username := fmt.Sprintf("mdop_%x", time.Now().UnixNano())
			account := quoteLit(username) + "@'%'"
			var entropy [24]byte
			if _, err := rand.Read(entropy[:]); err != nil {
				t.Fatal(err)
			}
			password := "Melaio-test!9-" + hex.EncodeToString(entropy[:])
			setup := func(statement string) {
				t.Helper()
				if _, err := db.sql.ExecContext(ctx, statement); err != nil {
					var denied *mysql.MySQLError
					if errors.As(err, &denied) && (denied.Number == 1044 || denied.Number == 1142 || denied.Number == 1227) {
						t.Skip("the limited-account fixture requires CREATE USER and GRANT OPTION on the disposable database")
					}
					t.Fatal(err)
				}
			}
			setup("CREATE USER " + account + " IDENTIFIED BY " + quoteLit(password))
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				if _, err := db.sql.ExecContext(ctx, "DROP USER "+account); err != nil {
					t.Errorf("remove limited test account: %v", err)
				}
			})
			items := db.qualified(schema, "limited_items")
			for _, statement := range []string{
				"CREATE TABLE " + items + " (id bigint PRIMARY KEY, name varchar(80), secret varchar(80)) ENGINE=InnoDB",
				"INSERT INTO " + items + " VALUES (1, 'keep', 'private')",
				"GRANT SELECT (id), INSERT (name), UPDATE (name) ON " + items + " TO " + account,
			} {
				setup(statement)
			}
			config, err := mysql.ParseDSN(os.Getenv(target.env))
			if err != nil {
				t.Fatal(err)
			}
			config.User, config.Passwd, config.DBName = username, password, ""
			pool, err := sql.Open("mysql", config.FormatDSN())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { pool.Close() })
			// Keep SET SESSION and inspection on this isolated session. No
			// transaction is opened: the test checks the session default only.
			pool.SetMaxOpenConns(1)
			pool.SetMaxIdleConns(1)
			limited := &DB{driver: MySQL, sql: pool}
			for _, mode := range []struct {
				name, statement string
				readOnly        bool
			}{
				{"read_write", "SET SESSION TRANSACTION READ WRITE", false},
				{"read_only", "SET SESSION TRANSACTION READ ONLY", true},
			} {
				t.Run(mode.name, func(t *testing.T) {
					if _, err := pool.ExecContext(ctx, mode.statement); err != nil {
						t.Fatal(err)
					}
					got, err := limited.InspectDataTable(ctx, schema, "limited_items")
					if err != nil {
						t.Fatal(err)
					}
					p := got.MySQLPrivileges
					if p == nil || p.Inspection.Status != DataSupported || !strings.HasPrefix(p.Account, username+"@") || !strings.HasPrefix(p.SessionUser, username+"@") || p.ActiveRoles == "" || p.ServerReadOnly == nil {
						t.Fatalf("limited-account observations: %+v", p)
					}
					if p.DefaultTransactionReadOnly == nil || *p.DefaultTransactionReadOnly != mode.readOnly {
						t.Errorf("session default: %v, want read-only %t", p.DefaultTransactionReadOnly, mode.readOnly)
					}
					if !slices.Contains(p.Columns["id"], "select") || !slices.Contains(p.Columns["name"], "insert") || !slices.Contains(p.Columns["name"], "update") {
						t.Errorf("column grants were lost: %+v", p.Columns)
					}
					// Servers may omit an unprivileged column or expose it with
					// an empty privilege list. Neither proves a complete inventory.
					if grants, exists := p.Columns["secret"]; exists && len(grants) != 0 {
						t.Errorf("unexpected privileges on the ungranted column: %+v", grants)
					}
					if got.Capabilities.Permissions.Status != DataUnknown || got.Capabilities.MetadataVisibility.Status != DataUnknown {
						t.Error("visible grants were mistaken for complete operation permission or metadata visibility")
					}
				})
			}
			var count int
			if err := db.sql.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+items).Scan(&count); err != nil || count != 1 {
				t.Errorf("privilege inspection changed data: count %d, error %v", count, err)
			}
		})
	}
}

func TestInspectDataTableMySQL(t *testing.T) {
	for _, target := range []struct{ name, env string }{
		{"mysql", "MELAIO_TEST_MYSQL_DSN"},
		{"mariadb", "MELAIO_TEST_MARIADB_DSN"},
	} {
		t.Run(target.name, func(t *testing.T) {
			db, schema := dataOpsMySQLDB(t, target.env)
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			parents, items, audit := db.qualified(schema, "parents"), db.qualified(schema, "items"), db.qualified(schema, "audit")
			for _, statement := range []string{
				"CREATE TABLE " + parents + " (id bigint PRIMARY KEY) ENGINE=InnoDB",
				"CREATE TABLE " + items + ` (
 id bigint NOT NULL AUTO_INCREMENT PRIMARY KEY,
 parent_id bigint,
 name varchar(80) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
 amount decimal(30,10) NOT NULL DEFAULT 0,
 label varchar(80) GENERATED ALWAYS AS (upper(name)) VIRTUAL,
 doubled decimal(30,10) GENERATED ALWAYS AS (amount * 2) STORED,
 CONSTRAINT items_parent_fk FOREIGN KEY (parent_id) REFERENCES ` + parents + `(id),
 CONSTRAINT amount_nonnegative CHECK (amount >= 0)
) ENGINE=InnoDB`,
				"CREATE UNIQUE INDEX items_name_prefix ON " + items + " (name(12))",
				"CREATE INDEX items_name_order ON " + items + " (name, id)",
				"CREATE TABLE " + audit + " (id bigint) ENGINE=InnoDB",
				"CREATE TRIGGER " + db.qualified(schema, "items_audit") + " AFTER INSERT ON " + items + " FOR EACH ROW INSERT INTO " + audit + " VALUES (NEW.id)",
				"INSERT INTO " + parents + " VALUES (1)",
				"INSERT INTO " + items + " (parent_id, name, amount) VALUES (1, 'Ann', 12.3456789012)",
			} {
				if _, err := db.sql.ExecContext(ctx, statement); err != nil {
					t.Fatal(err)
				}
			}
			got, err := db.InspectDataTable(ctx, schema, "items")
			if err != nil {
				t.Fatal(err)
			}
			if got.Table == nil || len(got.Table.Columns) != 6 || got.ServerProduct != target.name || !strings.EqualFold(got.StorageEngine, "InnoDB") {
				t.Fatalf("table/product/engine metadata: %+v", got)
			}
			if got.Capabilities.Inspection.Status != DataSupported || got.Capabilities.Columns.Status != DataSupported || got.Capabilities.Indexes.Status != DataSupported {
				t.Errorf("visible catalog facts: %+v", got.Capabilities)
			}
			if got.Capabilities.MetadataVisibility.Status != DataUnknown || got.Capabilities.MetadataVisibility.Code != "METADATA_INCOMPLETE" || got.Capabilities.Permissions.Status != DataUnknown || got.Capabilities.DatabaseIdentity.Status != DataUnknown {
				t.Error("catalog access was mistaken for complete visibility, write permission or physical identity")
			}
			privileges := got.MySQLPrivileges
			if privileges == nil || privileges.Inspection.Status != DataSupported || privileges.Account == "" || privileges.SessionUser == "" || privileges.ActiveRoles == "" || privileges.DefaultTransactionReadOnly == nil || privileges.ServerReadOnly == nil || len(privileges.Columns) != 6 {
				t.Fatalf("visible privilege observations: %+v", privileges)
			}
			for _, column := range got.Table.Columns {
				if list, exists := privileges.Columns[column.Name]; !exists || list == nil {
					t.Errorf("missing privilege observation for %s", column.Name)
				}
			}
			identity := got.MySQLIdentity
			if identity == nil || identity.ServerProduct != target.name || identity.ServerVersion == "" || identity.ServerID == "" || identity.Hostname == "" || identity.Database != schema || identity.Table != "items" || identity.LowerCaseTableNames == nil {
				t.Fatalf("server and object identity observations: %+v", identity)
			}
			if *identity.LowerCaseTableNames < 0 || *identity.LowerCaseTableNames > 2 {
				t.Errorf("unrecognized identifier case rules: %+v", identity)
			}
			if target.name == "mysql" {
				if identity.ServerUUID == nil || *identity.ServerUUID == "" || identity.Inspection.Status != DataSupported {
					t.Errorf("MySQL UUID observation: %+v", identity)
				}
			} else if identity.ServerUUID != nil || identity.Inspection.Status != DataUnknown {
				t.Errorf("MariaDB server ID was treated as a persistent UUID: %+v", identity)
			}
			if got.Transactions == nil || got.Transactions.DML.Status != DataSupported || got.Transactions.DDL.Status != DataUnsupported || got.Capabilities.Transactions.Status != DataUnsupported {
				t.Fatalf("transactional DML must not imply rollback of DDL: %+v", got.Transactions)
			}
			if got.ColumnDetails["id"].Identity != "auto_increment" || !got.Table.Columns[0].AutoInc {
				t.Errorf("AUTO_INCREMENT metadata: %+v", got.ColumnDetails["id"])
			}
			if got.ColumnKinds["label"] != "virtual" || got.ColumnKinds["doubled"] != "stored" || got.ColumnDetails["label"].Expression == nil || got.ColumnDetails["doubled"].Expression == nil || got.Table.Columns[4].Default != nil || got.Table.Columns[5].Default != nil {
				t.Errorf("generated expressions were omitted or treated as defaults: %+v", got.ColumnDetails)
			}
			prefix := got.IndexDetails["items_name_prefix"]
			if prefix.Partial || len(prefix.Terms) != 1 || prefix.Terms[0].PrefixLength == nil || *prefix.Terms[0].PrefixLength != 12 {
				t.Errorf("prefix index was treated as a full-column key: %+v", prefix)
			}
			ordered := got.IndexDetails["items_name_order"]
			if len(ordered.Terms) != 2 || ordered.Terms[0].Column == nil || *ordered.Terms[0].Column != "name" || ordered.Terms[1].Column == nil || *ordered.Terms[1].Column != "id" || ordered.Terms[0].Collation == nil || *ordered.Terms[0].Collation != "utf8mb4_bin" {
				t.Errorf("key order/collation: %+v", ordered)
			}
			fk := got.ForeignKeyDetails["items_parent_fk"]
			if fk.Deferrable == nil || *fk.Deferrable || fk.InitiallyDeferred == nil || *fk.InitiallyDeferred || fk.Validated != nil || fk.Enforced != nil || got.Capabilities.ForeignKeys.Status != DataUnknown {
				t.Errorf("FK validation/session enforcement was guessed: %+v", fk)
			}
			if len(got.Checks) != 1 || got.Checks[0].Name != "amount_nonnegative" || got.Checks[0].Definition == "" || got.Checks[0].Validated != nil || got.Capabilities.Checks.Status != DataUnknown {
				t.Errorf("CHECK metadata: %+v", got.Checks)
			}
			if len(got.Triggers) != 1 || got.Triggers[0].Name != "items_audit" || got.Triggers[0].Definition == "" || got.Capabilities.Triggers.Status != DataUnknown {
				t.Errorf("trigger DDL/completeness: %+v", got.Triggers)
			}
			var amount, label, doubled string
			if err := db.sql.QueryRowContext(ctx, "SELECT amount, label, doubled FROM "+items).Scan(&amount, &label, &doubled); err != nil || amount != "12.3456789012" || label != "ANN" || doubled != "24.6913578024" {
				t.Errorf("inspection changed data: %q %q %q, %v", amount, label, doubled, err)
			}
			var count int
			if err := db.sql.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+audit).Scan(&count); err != nil || count != 1 {
				t.Errorf("inspection invoked the trigger: count %d, %v", count, err)
			}

			t.Run("missing_identity", func(t *testing.T) {
				out := DataTableInfo{
					Table:         &TableInfo{Schema: schema, Name: "missing"},
					ServerProduct: target.name,
				}
				db.inspectMySQLDataIdentity(ctx, &out)
				if out.MySQLIdentity != nil || out.Capabilities.DatabaseIdentity.Status != DataUnknown || out.Capabilities.DatabaseIdentity.Code != "METADATA_INCOMPLETE" {
					t.Fatalf("missing object synthesized identity evidence: %+v", out)
				}
			})

			t.Run("unavailable_privileges", func(t *testing.T) {
				out := DataTableInfo{
					Table:         &TableInfo{Schema: schema, Name: "missing"},
					ServerProduct: target.name,
				}
				db.inspectMySQLDataPrivileges(ctx, &out)
				if out.MySQLPrivileges != nil || out.Capabilities.Permissions.Status != DataUnknown || out.Capabilities.Permissions.Code != "METADATA_INCOMPLETE" {
					t.Fatalf("missing privilege metadata synthesized grants or denials: %+v", out)
				}
			})

			if target.name == "mysql" {
				t.Run("functional_index_and_unenforced_check", func(t *testing.T) {
					for _, statement := range []string{
						"CREATE INDEX items_lower ON " + items + " ((lower(name)))",
						"ALTER TABLE " + items + " ADD CONSTRAINT amount_unenforced CHECK (amount < 0) NOT ENFORCED",
					} {
						if _, err := db.sql.ExecContext(ctx, statement); err != nil {
							t.Fatal(err)
						}
					}
					got, err := db.InspectDataTable(ctx, schema, "items")
					if err != nil {
						t.Fatal(err)
					}
					index := got.IndexDetails["items_lower"]
					if len(index.Terms) != 1 || !index.Terms[0].Expression || index.Terms[0].Definition == "" || got.Capabilities.Indexes.Status != DataUnknown {
						t.Errorf("functional index facts/completeness: %+v", index)
					}
					found := false
					for _, check := range got.Checks {
						if check.Name == "amount_unenforced" {
							found = true
							if check.Enforced == nil || *check.Enforced || check.Validated != nil {
								t.Errorf("false enforcement must remain distinct from unknown validation: %+v", check)
							}
						}
					}
					if !found {
						t.Error("the unenforced CHECK was omitted")
					}
				})
			}
			t.Run("non_transactional_engine", func(t *testing.T) {
				engines, err := db.maps(ctx, "SELECT ENGINE FROM information_schema.ENGINES WHERE ENGINE = 'MyISAM' AND SUPPORT IN ('YES', 'DEFAULT')")
				if err != nil {
					t.Fatal(err)
				}
				if len(engines) == 0 {
					t.Skip("MyISAM is unavailable on this server")
				}
				if _, err := db.sql.ExecContext(ctx, "CREATE TABLE "+db.qualified(schema, "non_transactional")+" (id int PRIMARY KEY) ENGINE=MyISAM"); err != nil {
					t.Fatal(err)
				}
				got, err := db.InspectDataTable(ctx, schema, "non_transactional")
				if err != nil {
					t.Fatal(err)
				}
				if got.Transactions == nil || got.Transactions.DML.Status != DataUnsupported || got.Transactions.DML.Code != "CAPABILITY_UNSUPPORTED" {
					t.Errorf("non-transactional engine was accepted for R1 writes: %+v", got.Transactions)
				}
			})
		})
	}
}
