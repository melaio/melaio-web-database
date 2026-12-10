package dbc

import (
	"bufio"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Dump: a schema's tables as a .sql file written here (not pg_dump /
// mysqldump) — each table's DDL as the tool shows it, then its rows as INSERT
// statements, in the order foreign keys need; every table's rows read in one
// snapshot where the engine has one.

const dumpBatch = 100 // rows per INSERT

// DumpReq: Tables none = every table of the schema; Drop: DROP TABLE IF EXISTS
// before the CREATEs; Path: a name ending .gz is gzipped.
type DumpReq struct {
	Database  string   `json:"database,omitempty"` // PostgreSQL: another database on the server ("" = the connection's)
	Schema    string   `json:"schema"`
	Tables    []string `json:"tables,omitempty"`
	Structure bool     `json:"structure"`
	Data      bool     `json:"data"`
	Drop      bool     `json:"drop,omitempty"`
	Native    bool     `json:"native,omitempty"` // the engine's own tool (pg_dump, mysqldump) when it is installed
	Path      string   `json:"path"`
}

type DumpRes struct {
	Tables   int      `json:"tables"`
	Rows     int64    `json:"rows"`
	Ms       int64    `json:"ms"`
	Native   string   `json:"native,omitempty"` // the tool that wrote it (the counts above are then unknown)
	Warnings []string `json:"warnings,omitempty"`
}

// Dump writes the dump; progress hears the rows written so far. Stopped or
// failed, the file is removed.
func (d *DB) Dump(ctx context.Context, q DumpReq, progress func(int64)) (DumpRes, error) {
	if d.mongo != nil {
		return DumpRes{}, errors.New("Melaio dumps SQL — for MongoDB use mongodump")
	}
	if !q.Structure && !q.Data {
		return DumpRes{}, errors.New("nothing to dump — pick the structure, the data or both")
	}
	if q.Native {
		res, why, err := d.nativeDump(ctx, q)
		if why == "" {
			return res, err
		}
		q.Native = false // no tool: write it here, and say why
		res, err = d.Dump(ctx, q, progress)
		res.Warnings = append([]string{why}, res.Warnings...)
		return res, err
	}
	if progress == nil {
		progress = func(int64) {}
	}
	start := time.Now()
	all, err := d.SchemaTables(ctx, q.Schema)
	if err != nil {
		return DumpRes{}, err
	}
	byN := byName(all)
	var names []string
	if len(q.Tables) > 0 {
		for _, n := range q.Tables {
			if _, ok := byN[n]; !ok {
				return DumpRes{}, fmt.Errorf("%s isn't a table of %s", n, q.Schema)
			}
			names = append(names, n)
		}
	} else {
		for _, t := range all {
			names = append(names, t.Name)
		}
	}
	if len(names) == 0 {
		return DumpRes{}, fmt.Errorf("%s has no tables", q.Schema)
	}
	order, ok := fkOrder(names, func(n string) []string { return refsOf(byN[n]) })
	var res DumpRes
	if !ok {
		res.Warnings = append(res.Warnings, "Some tables' foreign keys point at each other in a circle: restoring may stop on a reference — turn the checks off while it runs.")
	}
	f, err := os.Create(q.Path)
	if err != nil {
		return DumpRes{}, err
	}
	bw := bufio.NewWriterSize(f, 256<<10)
	w := &errW{w: bw}
	var gz *gzip.Writer
	if strings.HasSuffix(strings.ToLower(q.Path), ".gz") {
		gz = gzip.NewWriter(bw)
		w.w = gz
	}
	err = d.dumpTo(ctx, w, q, order, byN, &res, progress)
	if err == nil && gz != nil {
		err = gz.Close()
	}
	if err == nil {
		err = bw.Flush()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(q.Path)
		return DumpRes{}, err
	}
	res.Tables, res.Ms = len(order), time.Since(start).Milliseconds()
	return res, nil
}

// errW keeps the first write error; the writes after it do nothing.
type errW struct {
	w   io.Writer
	err error
}

func (e *errW) str(s string) {
	if e.err == nil {
		_, e.err = io.WriteString(e.w, s)
	}
}

func (d *DB) dumpTo(ctx context.Context, w *errW, q DumpReq, order []string, tables map[string]TableInfo, res *DumpRes, progress func(int64)) error {
	w.str(fmt.Sprintf("-- %s dump of %s, written by Melaio %s\n-- %d tables; structure: %v; data: %v\n\n", d.driver, q.Schema, time.Now().Format(time.RFC3339), len(order), q.Structure, q.Data))
	switch d.driver {
	case MySQL:
		w.str("SET FOREIGN_KEY_CHECKS = 0;\n\n")
	case SQLite:
		w.str("PRAGMA foreign_keys = OFF;\nBEGIN TRANSACTION;\n\n")
	}
	if q.Structure {
		if q.Drop { // those pointing at others first
			for i := len(order) - 1; i >= 0; i-- {
				w.str("DROP TABLE IF EXISTS " + d.qualified(q.Schema, order[i]) + ";\n")
			}
			w.str("\n")
		}
		for _, n := range order {
			ddl := strings.TrimSpace(tables[n].DDL)
			if !strings.HasSuffix(ddl, ";") {
				ddl += ";"
			}
			w.str("-- " + n + "\n" + ddl + "\n\n")
		}
	}
	if q.Data {
		var tx *sql.Tx // one snapshot for every table (ClickHouse has none)
		if d.driver != ClickHouse {
			var opts *sql.TxOptions
			if d.driver != SQLite {
				opts = &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}
			}
			t, err := d.sql.BeginTx(ctx, opts)
			if err != nil {
				return err
			}
			tx = t
			defer tx.Rollback()
		}
		for _, n := range order {
			if err := d.dumpRows(ctx, w, tx, q.Schema, tables[n], res, progress); err != nil {
				return fmt.Errorf("%s: %w", n, err)
			}
		}
	}
	switch d.driver {
	case MySQL:
		w.str("SET FOREIGN_KEY_CHECKS = 1;\n")
	case SQLite:
		w.str("COMMIT;\nPRAGMA foreign_keys = ON;\n")
	}
	return w.err
}

// dumpRows writes a table's rows (by its key when it has one) as INSERTs of up to dumpBatch rows.
func (d *DB) dumpRows(ctx context.Context, w *errW, tx *sql.Tx, schema string, t TableInfo, res *DumpRes, progress func(int64)) error {
	tbl := d.qualified(schema, t.Name)
	st := "SELECT " + d.selectOf(t.Columns) + " FROM " + tbl
	var pk []string
	for _, c := range t.Columns {
		if c.Key {
			pk = append(pk, c.Name)
		}
	}
	if len(pk) > 0 {
		st += " ORDER BY " + d.quoteAll(pk)
	}
	var rows *sql.Rows
	var err error
	if tx != nil {
		rows, err = tx.QueryContext(ctx, st)
	} else {
		rows, err = d.sql.QueryContext(ctx, st)
	}
	if err != nil {
		return err
	}
	defer rows.Close()
	ct, err := rows.ColumnTypes()
	if err != nil {
		return err
	}
	names, types := make([]string, len(ct)), make([]string, len(ct))
	for i, c := range ct {
		names[i], types[i] = c.Name(), strings.ToLower(c.DatabaseTypeName())
	}
	head := "INSERT INTO " + tbl + " (" + d.quoteAll(names) + ") VALUES\n"
	vals := make([]any, len(ct))
	ptrs := make([]any, len(ct))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	n := 0
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		if n == 0 {
			w.str(head)
		} else {
			w.str(",\n")
		}
		w.str("(")
		for i, v := range vals {
			if i > 0 {
				w.str(", ")
			}
			w.str(d.dumpValue(v, types[i]))
		}
		w.str(")")
		n++
		res.Rows++
		if n == dumpBatch {
			w.str(";\n")
			n = 0
		}
		if res.Rows%1000 == 0 {
			progress(res.Rows)
		}
		if w.err != nil {
			return w.err
		}
	}
	if n > 0 {
		w.str(";\n")
	}
	w.str("\n")
	progress(res.Rows)
	return rows.Err()
}

// dumpValue is a value as SQL that reads back the same: binary as hex, a time
// as the engine reads it back, text quoted (MySQL: backslashes doubled).
func (d *DB) dumpValue(v any, typ string) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		if binaryType(typ) || !utf8.Valid(x) {
			if d.driver == Postgres {
				return `'\x` + hex.EncodeToString(x) + `'`
			}
			return "X'" + hex.EncodeToString(x) + "'"
		}
		return d.lit(string(x))
	case string:
		return d.lit(x)
	case bool:
		switch {
		case d.driver == SQLite && x:
			return "1"
		case d.driver == SQLite:
			return "0"
		case x:
			return "TRUE"
		}
		return "FALSE"
	case time.Time:
		return d.lit(timeText(x, typ))
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return d.lit(strconv.FormatFloat(x, 'g', -1, 64))
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	}
	// ClickHouse's native Go values: as the grid shows them.
	switch y := jsonValue(v, typ).(type) {
	case nil:
		return "NULL"
	case int64:
		return strconv.FormatInt(y, 10)
	case float64:
		return strconv.FormatFloat(y, 'g', -1, 64)
	case bool:
		return d.dumpValue(y, typ)
	case string:
		return d.lit(y)
	}
	return d.lit(fmt.Sprint(v))
}
