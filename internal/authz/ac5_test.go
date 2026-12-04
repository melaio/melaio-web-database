// SPDX-License-Identifier: AGPL-3.0-only

package authz

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/dbc"
)

// TestSQLSecondaryLayer is AC5 against real Postgres and MySQL: a query-only
// grant refuses a write before anything reaches the DB, and with that layer
// off the profile's own read-only user still refuses it.
func TestSQLSecondaryLayer(t *testing.T) {
	for _, tc := range []struct{ name, env, driver string }{
		{"postgres", "POSTGRES", dbc.Postgres},
		{"mysql", "MYSQL", dbc.MySQL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec, dbname := envSpec(t, tc.env, tc.driver)
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			db, err := dbc.Open(ctx, spec)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			defer db.Close()

			execSQL(t, ctx, db, `DROP TABLE IF EXISTS ac5_t`)
			execSQL(t, ctx, db, `CREATE TABLE ac5_t (id INT PRIMARY KEY, v INT)`)
			execSQL(t, ctx, db, `INSERT INTO ac5_t (id, v) VALUES (1, 0)`)

			const roPassword = "ac5-secret"
			switch tc.driver {
			case dbc.Postgres:
				execSQL(t, ctx, db, `DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'ac5_ro') THEN CREATE ROLE ac5_ro LOGIN PASSWORD 'ac5-secret'; END IF; END $$`)
				execSQL(t, ctx, db, `ALTER ROLE ac5_ro WITH LOGIN PASSWORD 'ac5-secret'`)
				execSQL(t, ctx, db, `GRANT CONNECT ON DATABASE `+pgIdent(dbname)+` TO ac5_ro`)
				execSQL(t, ctx, db, `GRANT USAGE ON SCHEMA public TO ac5_ro`)
				execSQL(t, ctx, db, `GRANT SELECT ON ac5_t TO ac5_ro`)
			case dbc.MySQL:
				execSQL(t, ctx, db, `CREATE USER IF NOT EXISTS 'ac5_ro'@'%' IDENTIFIED BY 'ac5-secret'`)
				execSQL(t, ctx, db, `ALTER USER 'ac5_ro'@'%' IDENTIFIED BY 'ac5-secret'`)
				execSQL(t, ctx, db, `GRANT SELECT ON `+myIdent(dbname)+`.* TO 'ac5_ro'@'%'`)
			}

			perms := []Permission{{Connection: "c", Databases: []string{"*"}, Functions: []Function{Query}, Profile: "ro"}}
			profiles := []ProfileInfo{{Name: "ro", ReadOnly: true}}
			update := `UPDATE ac5_t SET v = 1 WHERE id = 1`
			req := Request{Connection: "c", Database: dbname, Function: Query, SQL: update, Driver: tc.driver}

			if _, err := Check(perms, req, profiles, Options{}); err == nil {
				t.Fatal("a query-only grant ran a write statement")
			} else {
				var denied *Denied
				if !errors.As(err, &denied) {
					t.Fatalf("error %v is not a Denied", err)
				}
			}
			if got := valueOf(t, ctx, db); got != "0" {
				t.Fatalf("the denied statement reached the DB: v=%s", got)
			}

			decision, err := Check(perms, req, profiles, Options{SkipSQLCheck: true})
			if err != nil {
				t.Fatalf("with the SQL layer off the gate refused: %v", err)
			}
			if decision.Profile != "ro" {
				t.Fatalf("profile %q", decision.Profile)
			}
			roSpec := spec
			roSpec.User, roSpec.Password = "ac5_ro", roPassword
			roDB, err := dbc.Open(ctx, roSpec)
			if err != nil {
				t.Fatalf("open as the read-only user: %v", err)
			}
			defer roDB.Close()
			res, err := roDB.Exec(ctx, "ac5", "", update, 100)
			if err != nil {
				t.Fatalf("exec as the read-only user: %v", err)
			}
			if len(res) == 0 || res[0].Error == "" {
				t.Fatalf("the read-only user ran %q: %+v", update, res)
			}
			if !strings.Contains(strings.ToLower(res[0].Error), "denied") {
				t.Fatalf("unexpected error: %s", res[0].Error)
			}
			if got := valueOf(t, ctx, db); got != "0" {
				t.Fatalf("the read-only user changed the table: v=%s", got)
			}
		})
	}
}

func envSpec(t *testing.T, env, driver string) (dbc.Spec, string) {
	t.Helper()
	addr := os.Getenv("DBS1_TEST_" + env)
	if addr == "" {
		t.Skipf("DBS1_TEST_%s is not set", env)
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("%q is not host:port: %v", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("%q: %v", addr, err)
	}
	db := os.Getenv("DBS1_TEST_" + env + "_DATABASE")
	return dbc.Spec{
		Driver: driver, Host: host, Port: port,
		User:     os.Getenv("DBS1_TEST_" + env + "_USER"),
		Password: os.Getenv("DBS1_TEST_" + env + "_PASSWORD"),
		Database: db,
	}, db
}

func execSQL(t *testing.T, ctx context.Context, db *dbc.DB, sql string) []dbc.Result {
	t.Helper()
	res, err := db.Exec(ctx, "ac5", "", sql, 100)
	if err != nil {
		t.Fatalf("%s: %v", oneLine(sql), err)
	}
	if len(res) == 0 {
		t.Fatalf("%s: no result", oneLine(sql))
	}
	for _, r := range res {
		if r.Error != "" {
			t.Fatalf("%s: %s", oneLine(sql), r.Error)
		}
	}
	return res
}

func valueOf(t *testing.T, ctx context.Context, db *dbc.DB) string {
	t.Helper()
	res := execSQL(t, ctx, db, `SELECT v FROM ac5_t WHERE id = 1`)
	if len(res[0].Rows) == 0 || len(res[0].Rows[0]) == 0 {
		t.Fatal("ac5_t has no row 1")
	}
	return fmt.Sprint(res[0].Rows[0][0])
}

func oneLine(sql string) string { return strings.Join(strings.Fields(sql), " ") }

func pgIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func myIdent(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }
