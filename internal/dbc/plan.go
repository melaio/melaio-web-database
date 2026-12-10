package dbc

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// Driver is the engine (postgres, mysql, sqlite, clickhouse, mongodb).
func (d *DB) Driver() string { return d.driver }

// PlanEdits is what Apply would run for the grid's edits — the same
// statements, arguments and order — and what to know first; nothing runs.
// MongoDB and ClickHouse save their own way: their plan only says how.
func (d *DB) PlanEdits(ctx context.Context, req EditReq) (Plan, error) {
	p := Plan{Statements: []Stmt{}}
	switch {
	case d.mongo != nil:
		p.Warnings = []string{"MongoDB saves each document by its _id, after checking every one is still there — there's no SQL to show."}
		return p, nil
	case d.driver == ClickHouse:
		p.Warnings = []string{"ClickHouse saves changes as lightweight DELETE FROM / UPDATE … SET where the server and the table take them, else as mutations (ALTER TABLE … UPDATE / DELETE) — without a transaction: when one fails, those before it stay done."}
		return p, nil
	}
	t, err := d.Table(ctx, req.Schema, req.Table)
	if err != nil {
		return p, err
	}
	types := map[string]string{}
	var pk []string
	for _, c := range t.Columns {
		if d.driver == Postgres { // as Apply: values go as text, cast to the column's type
			types[c.Name] = c.Type
		}
		if c.Key {
			pk = append(pk, c.Name)
		}
	}
	if len(pk) == 0 {
		p.Warnings = append(p.Warnings, "The table has no primary key: each row is found by all the values it shows. When two rows are alike, the save stops instead of changing both.")
	}
	tbl := d.qualified(req.Schema, req.Table)
	for i, e := range req.Edits {
		st, args, err := d.editSQL(tbl, e, types)
		if err != nil {
			return p, fmt.Errorf("change %d of %d (%s): %w", i+1, len(req.Edits), e.Op, err)
		}
		p.Statements = append(p.Statements, Stmt{SQL: st, Args: args, Text: d.inline(st, args), Risk: RiskWrite})
	}
	// The undo: each change taken back, the last one first; one that can't be leaves it incomplete.
	p.Complete = true
	for i := len(req.Edits) - 1; i >= 0; i-- {
		u, ok := undo(req.Edits[i], pk)
		if !ok {
			p.Complete = false
			continue
		}
		st, args, err := d.editSQL(tbl, u, types)
		if err != nil {
			p.Complete = false
			continue
		}
		p.Rollback = append(p.Rollback, Stmt{SQL: st, Args: args, Text: d.inline(st, args), Risk: RiskWrite})
	}
	return p, nil
}

// undo is the edit that takes e back, from the row as it was (e.Old) and the
// primary key: an update sets the old values again (found by its new key), a
// delete inserts the row again, an insert deletes the row by its key. False
// when there's no telling: an old value not given, a new row without its key.
func undo(e Edit, pk []string) (Edit, bool) {
	switch e.Op {
	case "update":
		old := map[string]any{}
		for c := range e.Values {
			v, ok := e.Old[c]
			if !ok {
				return Edit{}, false
			}
			old[c] = v
		}
		key := map[string]any{}
		for k, v := range e.Key {
			if nv, ok := e.Values[k]; ok {
				v = nv
			}
			key[k] = v
		}
		return Edit{Op: "update", Key: key, Values: old}, len(old) > 0 && len(key) > 0
	case "delete":
		return Edit{Op: "insert", Values: e.Old}, len(e.Old) > 0
	case "insert":
		if len(pk) == 0 {
			return Edit{}, false
		}
		key := map[string]any{}
		for _, k := range pk {
			v, ok := e.Values[k]
			if !ok {
				return Edit{}, false
			}
			key[k] = v
		}
		return Edit{Op: "delete", Key: key}, true
	}
	return Edit{}, false
}

// inline writes args into a statement in place of its placeholders (? or
// PostgreSQL's $n) — to show it; quoted names and strings stay as they are.
func (d *DB) inline(st string, args []any) string {
	var b strings.Builder
	n, next := len(st), 0
	for i := 0; i < n; {
		c := st[i]
		switch {
		case c == '\'' || c == '"' || c == '`':
			j := skipQuoted(st, i, d.driver)
			b.WriteString(st[i:j])
			i = j
		case c == '?' && d.driver != Postgres && next < len(args):
			b.WriteString(sqlLit(args[next]))
			next++
			i++
		case c == '$' && d.driver == Postgres:
			j := i + 1
			for j < n && st[j] >= '0' && st[j] <= '9' {
				j++
			}
			if k, err := strconv.Atoi(st[i+1 : j]); err == nil && k >= 1 && k <= len(args) {
				b.WriteString(sqlLit(args[k-1]))
				i = j
				continue
			}
			b.WriteByte(c)
			i++
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// sqlLit writes a query argument (as arg made it) as an SQL literal.
func sqlLit(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case int64:
		return strconv.FormatInt(x, 10)
	case string:
		return quoteLit(x)
	}
	return quoteLit(fmt.Sprint(v))
}
