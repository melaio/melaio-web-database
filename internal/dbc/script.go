package dbc

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	sqldriver "database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// Run a script: a .sql (or .sql.gz) file — a dump to restore, or any script —
// run statement by statement on a connection of its own.

const scriptMax = 256 << 20 // bytes of SQL read into memory

// ScriptReq: Schema is where unqualified names go ("" = the connection's own);
// Atomic: one transaction, so a failure leaves nothing (PostgreSQL, SQLite).
type ScriptReq struct {
	Database string `json:"database,omitempty"` // PostgreSQL: another database on the server ("" = the connection's)
	Schema   string `json:"schema,omitempty"`
	Path     string `json:"path"`
	Atomic   bool   `json:"atomic"`
}

type ScriptRes struct {
	Statements int          `json:"statements"`
	Ms         int64        `json:"ms"`
	Atomic     bool         `json:"atomic"`
	Total      int          `json:"total,omitempty"`  // statements in the file
	Digest     string       `json:"digest,omitempty"` // SHA-256 of the decompressed SQL
	Kinds      []ScriptKind `json:"-"`                // audit summary, never sent to the client
	Objects    []string     `json:"-"`                // audit summary, never sent to the client
	FailedAt   int          `json:"-"`                // 1-based statement that failed, 0 = none
}

func readScript(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(strings.ToLower(path), ".gz") {
		z, err := gzip.NewReader(f)
		if err != nil {
			return "", err
		}
		defer z.Close()
		r = z
	}
	b, err := io.ReadAll(io.LimitReader(r, scriptMax+1))
	if err != nil {
		return "", err
	}
	if len(b) > scriptMax {
		return "", fmt.Errorf("the file is over %d MB — too big to run from here", scriptMax>>20)
	}
	return strings.TrimPrefix(string(b), "\ufeff"), nil
}

// RunScript runs the file's statements in order and stops at the first that
// fails. Atomic: that rolls everything back; otherwise the ones before it stay.
// progress hears the statements run so far. The result carries a digest and a
// summary of the statements, so an audit row can name the script's work without
// keeping its text.
func (d *DB) RunScript(ctx context.Context, q ScriptReq, progress func(int64)) (ScriptRes, error) {
	if d.mongo != nil {
		return ScriptRes{}, errors.New("Melaio runs SQL files — for MongoDB use mongorestore or mongosh")
	}
	if q.Atomic && d.driver != Postgres && d.driver != SQLite {
		return ScriptRes{}, fmt.Errorf("%s commits each DDL statement by itself — turn off “all or nothing”", d.driver)
	}
	if progress == nil {
		progress = func(int64) {}
	}
	text, err := readScript(q.Path)
	if err != nil {
		return ScriptRes{}, err
	}
	sum := sha256.Sum256([]byte(text))
	res := ScriptRes{Atomic: q.Atomic, Digest: hex.EncodeToString(sum[:])}
	stmts := Split(text, d.driver)
	if len(stmts) == 0 {
		return res, errors.New("the file has no statement to run")
	}
	res.Total = len(stmts)
	res.Kinds, res.Objects = summarizeStatements(stmts, d.driver)
	start := time.Now()
	conn, err := d.sql.Conn(ctx)
	if err != nil {
		return res, err
	}
	defer func() { // its schema setting must not reach the pool: drop the connection
		_ = conn.Raw(func(any) error { return sqldriver.ErrBadConn })
		_ = conn.Close()
	}()
	exec := func(st string) error { _, err := conn.ExecContext(ctx, st); return err }
	if q.Atomic {
		if err := exec("BEGIN"); err != nil {
			return res, err
		}
	}
	if q.Schema != "" && d.driver != SQLite {
		st := "USE " + d.Quote(q.Schema)
		if d.driver == Postgres {
			st = "SET " + map[bool]string{true: "LOCAL ", false: ""}[q.Atomic] + "search_path TO " + d.Quote(q.Schema) + ", public"
		}
		if err := exec(st); err != nil {
			if q.Atomic {
				_ = exec("ROLLBACK")
			}
			return res, fmt.Errorf("couldn't switch to %s: %w", q.Schema, err)
		}
	}
	for i, st := range stmts {
		if err := exec(st); err != nil {
			snip := strings.Join(strings.Fields(st), " ")
			if len(snip) > 120 {
				snip = snip[:120] + "…"
			}
			if q.Atomic {
				_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
				res.FailedAt = i + 1
				return res, fmt.Errorf("statement %d of %d failed, nothing was changed: %w — %s", i+1, len(stmts), err, snip)
			}
			res.Statements = i
			res.FailedAt = i + 1
			res.Ms = time.Since(start).Milliseconds()
			return res, fmt.Errorf("statement %d of %d failed (the %d before it ran): %w — %s", i+1, len(stmts), i, err, snip)
		}
		progress(int64(i + 1))
	}
	if q.Atomic {
		if err := exec("COMMIT"); err != nil {
			return res, err
		}
	}
	res.Statements, res.Ms = len(stmts), time.Since(start).Milliseconds()
	return res, nil
}
