package dbc

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Transfer: tables copied from one schema to another of the same engine (two
// connections, two databases or two schemas) — missing tables, columns and
// indexes added, existing target definitions kept, then rows copied in batches
// in the order foreign keys need. Existing tables are never rebuilt.

// TransferReq: Tables none = every table of the source schema; Mode: append |
// overwrite (the target tables' rows deleted first) | upsert (by the target's
// primary key); Filters: a table's WHERE — the rows it copies.
type TransferReq struct {
	SrcSchema string            `json:"srcSchema"`
	DstSchema string            `json:"dstSchema"`
	Tables    []string          `json:"tables,omitempty"`
	Structure bool              `json:"structure"`
	Data      bool              `json:"data"`
	Mode      string            `json:"mode,omitempty"`
	Filters   map[string]string `json:"filters,omitempty"`
}

// TransferRes: Ran — the structure statements run on the target.
type TransferRes struct {
	Tables   int      `json:"tables"`
	Rows     int64    `json:"rows"`
	Ms       int64    `json:"ms"`
	Ran      []Stmt   `json:"ran,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// ErrCommitUnknown: a batch's COMMIT failed and the driver did not say whether
// it took effect. The rows of that batch may or may not be on the target, so
// the caller must reconcile before running the transfer again.
var ErrCommitUnknown = errors.New("the commit's outcome is unknown")

// Transfer copies q.Tables from src to dst; progress hears the rows copied so far.
// Each batch is its own transaction: stopped or failed, those before it stay.
func Transfer(ctx context.Context, src, dst *DB, q TransferReq, progress func(int64)) (TransferRes, error) {
	var res TransferRes
	switch {
	case src.driver != dst.driver:
		return res, fmt.Errorf("copying %s into %s needs their types mapped — pick two of the same engine", src.driver, dst.driver)
	case src.mongo != nil || src.driver == ClickHouse:
		return res, fmt.Errorf("transferring %s tables isn't there yet", src.driver)
	case !q.Structure && !q.Data:
		return res, errors.New("nothing to transfer — pick the structure, the data or both")
	}
	if progress == nil {
		progress = func(int64) {}
	}
	start := time.Now()
	all, err := src.SchemaTables(ctx, q.SrcSchema)
	if err != nil {
		return res, err
	}
	byN := byName(all)
	picks := q.Tables
	if len(picks) == 0 {
		for _, t := range all {
			picks = append(picks, t.Name)
		}
	}
	for _, n := range picks {
		if _, ok := byN[n]; !ok {
			return res, fmt.Errorf("%s isn't a table of %s", n, q.SrcSchema)
		}
	}
	if len(picks) == 0 {
		return res, fmt.Errorf("%s has no tables", q.SrcSchema)
	}
	res.Tables = len(picks)
	if q.Structure {
		cur, err := dst.SchemaTables(ctx, q.DstSchema)
		if err != nil {
			return res, err
		}
		a, err := dst.transferOf(all, cur, q.SrcSchema, q.DstSchema, picks)
		if err != nil {
			return res, fmt.Errorf("planning the target's tables: %w", err)
		}
		res.Warnings = append(res.Warnings, a.Warnings...)
		if len(a.Statements) > 0 {
			if err := dst.runPlan(ctx, a); err != nil {
				return res, fmt.Errorf("making the target's tables: %w", err)
			}
			res.Ran = a.Statements
		}
	}
	if !q.Data {
		res.Ms = time.Since(start).Milliseconds()
		return res, nil
	}
	order, ok := fkOrder(picks, func(n string) []string { return refsOf(byN[n]) })
	if !ok {
		res.Warnings = append(res.Warnings, "Some tables' foreign keys point at each other in a circle: a row may be copied before the one it points at.")
	}
	targets := map[string]TableInfo{}
	for _, n := range order {
		t, err := dst.Table(ctx, q.DstSchema, n)
		if err != nil {
			return res, fmt.Errorf("%s isn't in the target (copy its structure too): %w", n, err)
		}
		targets[n] = t
	}
	if q.Mode == "overwrite" { // those pointing at others first
		for i := len(order) - 1; i >= 0; i-- {
			if _, err := dst.sql.ExecContext(ctx, "DELETE FROM "+dst.qualified(q.DstSchema, order[i])); err != nil {
				return res, fmt.Errorf("emptying %s: %w", order[i], err)
			}
		}
	}
	for _, n := range order {
		if err := transferRows(ctx, src, dst, q, byN[n], targets[n], &res, progress); err != nil {
			err = fmt.Errorf("%s: %w", n, err)
			if res.Rows > 0 {
				err = fmt.Errorf("%w — %d rows were copied before it stopped (each batch is saved on its own)", err, res.Rows)
			}
			res.Ms = time.Since(start).Milliseconds()
			return res, err
		}
	}
	res.Ms = time.Since(start).Milliseconds()
	return res, nil
}

// transferOf plans additions only. Unlike schema sync, existing columns and
// indexes retain their target definitions, including when their names match.
// Planning must finish for every table before any statement can run.
func (d *DB) transferOf(src, dst []TableInfo, srcSchema, dstSchema string, picks []string) (alter, error) {
	sm, dm := byName(src), byName(dst)
	order, ok := fkOrder(picks, func(n string) []string { return refsOf(sm[n]) })
	a := alter{Plan: Plan{Complete: true}, tx: d.driver == Postgres || d.driver == SQLite}
	if !ok {
		a.Warnings = append(a.Warnings, "Some tables' foreign keys point at each other in a circle: the statements may fail on a reference.")
	}
	var backs [][]Stmt
	for _, n := range order {
		s, exists := sm[n]
		if !exists {
			return alter{}, fmt.Errorf("%s isn't a table of %s", n, srcSchema)
		}
		var p alter
		var err error
		if cur, exists := dm[n]; exists {
			// Start from the target itself so no existing definition is changed.
			dr := d.syncDraft(cur, cur)
			columns, indexes := map[string]bool{}, map[string]bool{}
			for _, c := range cur.Columns {
				columns[c.Name] = true
			}
			for _, x := range cur.Indexes {
				indexes[x.Name] = true
			}
			added := false
			for _, c := range s.Columns {
				if !columns[c.Name] {
					dr.Columns = append(dr.Columns, d.newColumn(c))
					added = true
				}
			}
			for _, x := range s.Indexes {
				if !x.Primary && !indexes[x.Name] {
					dr.Indexes = append(dr.Indexes, IndexDraft{Name: x.Name, Columns: x.Columns, Unique: x.Unique})
					added = true
				}
			}
			if !added {
				continue
			}
			p, err = d.alterOf(&cur, dr)
		} else {
			dr, warnings := d.createDraft(s, srcSchema, dstSchema)
			p, err = d.alterOf(nil, dr)
			p.Warnings = append(p.Warnings, warnings...)
		}
		if err != nil {
			return alter{}, fmt.Errorf("%s: %w", n, err)
		}
		if p.fkOff {
			return alter{}, fmt.Errorf("%s would need a SQLite table rebuild — change its structure explicitly before transferring", n)
		}
		a.Statements = append(a.Statements, p.Statements...)
		for _, warning := range p.Warnings {
			a.Warnings = append(a.Warnings, n+": "+warning)
		}
		a.checks = append(a.checks, p.checks...)
		if len(p.Statements) > 0 {
			a.Complete = a.Complete && p.Complete
			backs = append(backs, p.Rollback)
		}
	}
	for i := len(backs) - 1; i >= 0; i-- {
		a.Rollback = append(a.Rollback, backs[i]...)
	}
	a.Complete = a.Complete && len(a.Statements) > 0
	return a, nil
}

// transferRows copies a table's rows (its columns the target has too, by its key).
func transferRows(ctx context.Context, src, dst *DB, q TransferReq, s, t TableInfo, res *TransferRes, progress func(int64)) error {
	have := map[string]string{}
	for _, c := range t.Columns {
		have[c.Name] = c.Type
	}
	var names, types, left, pk []string
	mapped := map[string]bool{}
	for _, c := range s.Columns {
		typ, ok := have[c.Name]
		if !ok {
			left = append(left, c.Name)
			continue
		}
		names, types, mapped[c.Name] = append(names, c.Name), append(types, typ), true
		if c.Key {
			pk = append(pk, c.Name)
		}
	}
	if len(names) == 0 {
		return errors.New("none of its columns is in the target")
	}
	if len(left) > 0 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %s aren't in the target — not copied.", s.Name, strings.Join(left, ", ")))
	}
	policy := "error"
	if q.Mode == "upsert" {
		policy = "update"
	}
	insert, suffix, err := dst.conflictSQL(policy, t, names, mapped)
	if err != nil {
		return err
	}
	st := "SELECT " + src.quoteAll(names) + " FROM " + src.qualified(q.SrcSchema, s.Name) + filter(q.Filters[s.Name])
	if len(pk) > 0 {
		st += "\nORDER BY " + src.quoteAll(pk)
	}
	rows, err := src.sql.QueryContext(ctx, st)
	if err != nil {
		return err
	}
	defer rows.Close()
	ct, err := rows.ColumnTypes()
	if err != nil {
		return err
	}
	srcTypes := make([]string, len(ct))
	for i, c := range ct {
		srcTypes[i] = strings.ToLower(c.DatabaseTypeName())
	}
	head := insert + dst.qualified(q.DstSchema, t.Name) + " (" + dst.quoteAll(names) + ") VALUES "
	per := max(1, min(importBatch, 30000/len(names))) // under the engines' limit on placeholders
	vals := make([]any, len(ct))
	ptrs := make([]any, len(ct))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	batch := make([][]any, 0, per)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := dst.insertBatch(ctx, head, suffix, types, batch); err != nil {
			return fmt.Errorf("rows %d–%d: %w", res.Rows+1, res.Rows+int64(len(batch)), err)
		}
		res.Rows += int64(len(batch))
		progress(res.Rows)
		batch = batch[:0]
		return nil
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		row := make([]any, len(vals))
		for i, v := range vals {
			row[i] = dst.argOf(v, srcTypes[i])
		}
		if batch = append(batch, row); len(batch) >= per {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return flush()
}

// insertBatch inserts rows in one statement and one transaction: head is
// "INSERT … VALUES ", suffix the conflict clause; PostgreSQL's values go as
// text, cast to their column's type (types).
func (d *DB) insertBatch(ctx context.Context, head, suffix string, types []string, rows [][]any) error {
	var sb strings.Builder
	args := make([]any, 0, len(rows)*len(types))
	sb.WriteString(head)
	n := 0
	for i, row := range rows {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteByte('(')
		for j, v := range row {
			if j > 0 {
				sb.WriteString(", ")
			}
			n++
			if d.driver == Postgres {
				fmt.Fprintf(&sb, "$%d::text::%s", n, types[j])
			} else {
				sb.WriteByte('?')
			}
			args = append(args, v)
		}
		sb.WriteByte(')')
	}
	sb.WriteString(suffix)
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, sb.String(), args...); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: %v", ErrCommitUnknown, err)
	}
	return nil
}

// argOf is a value read from the source as an argument for this (the target):
// as it is — but text for PostgreSQL, whose placeholders cast it to its column's type.
func (d *DB) argOf(v any, typ string) any {
	if v == nil || d.driver != Postgres {
		return v
	}
	switch x := v.(type) {
	case []byte:
		if binaryType(typ) || !utf8.Valid(x) {
			return `\x` + hex.EncodeToString(x)
		}
		return string(x)
	case string:
		return x
	case time.Time:
		return timeText(x, typ)
	case bool:
		return strconv.FormatBool(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	}
	switch y := jsonValue(v, typ).(type) {
	case nil:
		return nil
	case string:
		return y
	case int64:
		return strconv.FormatInt(y, 10)
	case float64:
		return strconv.FormatFloat(y, 'g', -1, 64)
	case bool:
		return strconv.FormatBool(y)
	}
	return fmt.Sprint(v)
}
