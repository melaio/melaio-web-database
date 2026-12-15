// SPDX-License-Identifier: Apache-2.0

// Package store is melaio-web-db's own data store: SQLite in DATA_DIR by
// default, Postgres when DATABASE_URL is set. Both run the same migrations.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "github.com/mattn/go-sqlite3"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Dialect names the SQL backend.
type Dialect string

const (
	SQLite   Dialect = "sqlite"
	Postgres Dialect = "postgres"
)

// SQLiteFile is the store's file name inside DATA_DIR.
const SQLiteFile = "melaio-web-db.db"

// legacySQLiteFile is the name SQLiteFile had before the server was renamed;
// Open moves it over so a DATA_DIR from an older version keeps its data.
const legacySQLiteFile = "db-server.db"

// Options selects the backend.
type Options struct {
	DataDir     string // SQLite: the folder that holds SQLiteFile
	DatabaseURL string // Postgres when set
}

// Store wraps the server's database.
type Store struct {
	DB       *sql.DB
	dialect  Dialect
	migrated atomic.Bool
}

// Open connects to the backend, runs every pending migration and gives share
// links from before they expired their date, so all of it is done before the
// server takes a request.
func Open(ctx context.Context, o Options) (*Store, error) {
	var s *Store
	if o.DatabaseURL != "" {
		db, err := sql.Open("pgx", o.DatabaseURL)
		if err != nil {
			return nil, fmt.Errorf("store: DATABASE_URL: %w", err)
		}
		s = &Store{DB: db, dialect: Postgres}
	} else {
		if err := os.MkdirAll(o.DataDir, 0o700); err != nil {
			return nil, fmt.Errorf("store: cannot create DATA_DIR %s: %w", o.DataDir, err)
		}
		path := filepath.Join(o.DataDir, SQLiteFile)
		if err := adoptLegacySQLiteFile(o.DataDir, path); err != nil {
			return nil, err
		}
		dsn := "file:" + path + "?_journal_mode=WAL&_busy_timeout=5000&_foreign_keys=on&_txlock=immediate"
		db, err := sql.Open("sqlite3", dsn)
		if err != nil {
			return nil, fmt.Errorf("store: %s: %w", path, err)
		}
		s = &Store{DB: db, dialect: SQLite}
	}
	if err := s.DB.PingContext(ctx); err != nil {
		s.DB.Close()
		return nil, fmt.Errorf("store: cannot reach %s: %w", s.dialect, err)
	}
	if err := s.Migrate(ctx); err != nil {
		s.DB.Close()
		return nil, err
	}
	if err := s.expireOldShares(ctx, time.Now()); err != nil {
		s.DB.Close()
		return nil, fmt.Errorf("store: give old share links an expiry: %w", err)
	}
	return s, nil
}

// adoptLegacySQLiteFile moves a db-server.db left by an older version to the
// current name before the file is opened. The WAL and its shared-memory index
// belong to the same database, so they move with it. A file already under the
// current name wins and nothing is touched.
func adoptLegacySQLiteFile(dir, path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("store: %s: %w", path, err)
	}
	legacy := filepath.Join(dir, legacySQLiteFile)
	if _, err := os.Stat(legacy); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("store: %s: %w", legacy, err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		from, to := legacy+suffix, path+suffix
		if _, err := os.Stat(from); err != nil {
			continue
		}
		if err := os.Rename(from, to); err != nil {
			return fmt.Errorf("store: cannot rename %s to %s: %w", from, to, err)
		}
	}
	return nil
}

// Dialect is the backend in use.
func (s *Store) Dialect() Dialect { return s.dialect }

// Close closes the database.
func (s *Store) Close() error { return s.DB.Close() }

// Health reports an error until migrations have run, or when the backend
// does not answer.
func (s *Store) Health(ctx context.Context) error {
	if !s.migrated.Load() {
		return errors.New("store: migrations have not run")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var one int
	return s.DB.QueryRowContext(ctx, "SELECT 1").Scan(&one)
}

// Rebind turns ? placeholders into $n for Postgres.
func (s *Store) Rebind(q string) string {
	if s.dialect != Postgres {
		return q
	}
	var b strings.Builder
	n := 0
	for _, r := range q {
		if r == '?' {
			n++
			b.WriteString("$" + strconv.Itoa(n))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

type migration struct {
	version int64
	name    string
	sql     string
}

func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, err
	}
	var out []migration
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		prefix, _, ok := strings.Cut(e.Name(), "_")
		v, err := strconv.ParseInt(prefix, 10, 64)
		if !ok || err != nil {
			return nil, fmt.Errorf("store: migration %s must start with a number and '_'", e.Name())
		}
		b, err := fs.ReadFile(migrationFS, "migrations/"+e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, migration{version: v, name: e.Name(), sql: string(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	return out, nil
}

// Migrate applies every migration not yet recorded in schema_migrations,
// each in its own transaction.
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
    version    BIGINT PRIMARY KEY,
    name       TEXT NOT NULL,
    applied_at TEXT NOT NULL
)`); err != nil {
		return fmt.Errorf("store: schema_migrations: %w", err)
	}
	migs, err := loadMigrations()
	if err != nil {
		return err
	}
	applied := map[int64]bool{}
	rows, err := s.DB.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("store: read schema_migrations: %w", err)
	}
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return err
		}
		applied[v] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, m := range migs {
		if applied[m.version] {
			continue
		}
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			tx.Rollback()
			return fmt.Errorf("store: migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx, s.Rebind(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`),
			m.version, m.name, time.Now().UTC().Format(time.RFC3339)); err != nil {
			tx.Rollback()
			return fmt.Errorf("store: record migration %s: %w", m.name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("store: migration %s: %w", m.name, err)
		}
	}
	s.migrated.Store(true)
	return nil
}

// SetSetting stores a server-wide setting.
func (s *Store) SetSetting(ctx context.Context, name, value string) error {
	_, err := s.DB.ExecContext(ctx, s.Rebind(`INSERT INTO settings (name, value, updated_at) VALUES (?, ?, ?)
ON CONFLICT (name) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`),
		name, value, time.Now().UTC().Format(time.RFC3339))
	return err
}

// Setting reads a server-wide setting; ok is false when it is not set.
func (s *Store) Setting(ctx context.Context, name string) (value string, ok bool, err error) {
	err = s.DB.QueryRowContext(ctx, s.Rebind(`SELECT value FROM settings WHERE name = ?`), name).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return value, err == nil, err
}
