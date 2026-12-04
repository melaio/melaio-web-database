// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"fmt"
	neturl "net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// backends returns a fresh store per backend: SQLite always, Postgres when
// TEST_DATABASE_URL is set (CI runs a Postgres service).
func backends(t *testing.T) map[string]func(t *testing.T) *Store {
	b := map[string]func(t *testing.T) *Store{"sqlite": sqliteStore}
	if os.Getenv("TEST_DATABASE_URL") != "" {
		b["postgres"] = pgStore
	}
	return b
}

func sqliteStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// pgStore opens the store in a schema of its own so runs don't collide.
func pgStore(t *testing.T) *Store {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_URL")
	admin, err := sql.Open("pgx", raw)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("dbs_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		admin.Exec("DROP SCHEMA " + schema + " CASCADE")
		admin.Close()
	})
	u, err := neturl.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	s, err := Open(context.Background(), Options{DatabaseURL: u.String()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if s.Dialect() != Postgres {
		t.Fatalf("dialect %s", s.Dialect())
	}
	return s
}

// TestPostgresRunsInCI keeps CI from silently skipping the Postgres half.
func TestPostgresRunsInCI(t *testing.T) {
	if os.Getenv("CI") != "" && os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("CI must set TEST_DATABASE_URL so the store tests run on Postgres too")
	}
}

func TestOpenCreatesSQLiteFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := Open(context.Background(), Options{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := os.Stat(filepath.Join(dir, SQLiteFile)); err != nil {
		t.Fatalf("%s not created: %v", SQLiteFile, err)
	}
	if s.Dialect() != SQLite {
		t.Fatalf("dialect %s", s.Dialect())
	}
}

// TestOpenAdoptsLegacySQLiteFile covers a DATA_DIR written before the rename:
// its db-server.db (WAL included) becomes melaio-web-db.db, and a file already
// under the current name wins.
func TestOpenAdoptsLegacySQLiteFile(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, legacySQLiteFile)
	for _, name := range []string{legacy, legacy + "-wal"} {
		if err := os.WriteFile(name, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, SQLiteFile)
	if err := adoptLegacySQLiteFile(dir, path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Errorf("legacy file still there: %v", err)
	}
	for _, name := range []string{path, path + "-wal"} {
		if _, err := os.Stat(name); err != nil {
			t.Errorf("%s after adopting the legacy file: %v", name, err)
		}
	}
	// A file under the current name wins: the legacy one is not touched.
	if err := os.WriteFile(legacy, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := adoptLegacySQLiteFile(dir, path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Errorf("legacy file touched although %s exists: %v", SQLiteFile, err)
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	migs, err := loadMigrations()
	if err != nil || len(migs) == 0 {
		t.Fatalf("migrations: %v (%d)", err, len(migs))
	}
	for name, open := range backends(t) {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			if err := s.Migrate(context.Background()); err != nil {
				t.Fatalf("second Migrate: %v", err)
			}
			var n int
			if err := s.DB.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != len(migs) {
				t.Fatalf("schema_migrations has %d rows, want %d", n, len(migs))
			}
		})
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	for name, open := range backends(t) {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			ctx := context.Background()
			if _, ok, err := s.Setting(ctx, "missing"); ok || err != nil {
				t.Fatalf("missing: ok=%v err=%v", ok, err)
			}
			for _, v := range []string{"one", "two"} {
				if err := s.SetSetting(ctx, "k", v); err != nil {
					t.Fatal(err)
				}
				got, ok, err := s.Setting(ctx, "k")
				if err != nil || !ok || got != v {
					t.Fatalf("Setting = %q %v %v, want %q", got, ok, err, v)
				}
			}
		})
	}
}

func TestHealth(t *testing.T) {
	for name, open := range backends(t) {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			if err := s.Health(context.Background()); err != nil {
				t.Fatalf("healthy store: %v", err)
			}
			s.Close()
			if err := s.Health(context.Background()); err == nil {
				t.Fatal("closed store must not be healthy")
			}
		})
	}
}

func TestHealthBeforeMigrate(t *testing.T) {
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Store{DB: db, dialect: SQLite}
	if err := s.Health(context.Background()); err == nil {
		t.Fatal("store without migrations must not be healthy")
	}
}

func TestRebind(t *testing.T) {
	pg := &Store{dialect: Postgres}
	if got := pg.Rebind("a = ? AND b = ?"); got != "a = $1 AND b = $2" {
		t.Fatalf("Rebind = %q", got)
	}
	lite := &Store{dialect: SQLite}
	if got := lite.Rebind("a = ?"); got != "a = ?" {
		t.Fatalf("Rebind = %q", got)
	}
}
