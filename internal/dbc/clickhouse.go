package dbc

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// ClickHouse in the Database tool, over the native protocol (database/sql
// through clickhouse-go): system tables for the tree and structure,
// create_table_query for the DDL. The grid's edits become INSERTs, and
// lightweight DELETE FROM / UPDATE … SET where the server and the table take
// them — else mutations (ALTER TABLE … UPDATE / DELETE). ClickHouse runs them
// without transactions: every row is checked first, then each change waits
// until it is done (mutations_sync = 2).

const chSystem = "'system', 'INFORMATION_SCHEMA', 'information_schema'"

func (d *DB) chTable(ctx context.Context, schema, name string) (TableInfo, error) {
	t := TableInfo{Schema: schema, Name: name, Kind: "table"}
	m, err := d.maps(ctx, "SELECT engine AS k, create_table_query AS ddl FROM system.tables WHERE database = ? AND name = ?", schema, name)
	if err != nil {
		return t, err
	}
	if len(m) == 0 {
		return t, fmt.Errorf("%s isn't there anymore", d.qualified(schema, name))
	}
	if strings.HasSuffix(str(m[0]["k"]), "View") {
		t.Kind = "view"
	}
	t.DDL = str(m[0]["ddl"]) + ";"
	cols, err := d.maps(ctx, "SELECT name, type, default_kind AS dk, default_expression AS def, is_in_primary_key AS pk, comment FROM system.columns WHERE database = ? AND table = ? ORDER BY position", schema, name)
	if err != nil {
		return t, err
	}
	var pk []string
	for _, c := range cols {
		typ := str(c["type"])
		col := Column{Name: str(c["name"]), Type: typ, Nullable: strings.HasPrefix(typ, "Nullable("), Comment: str(c["comment"])}
		if dk := str(c["dk"]); dk != "" {
			def := str(c["def"])
			if dk != "DEFAULT" {
				def = dk + " " + def
			}
			col.Default = &def
		}
		if truthy(c["pk"]) {
			pk = append(pk, col.Name)
		}
		t.Columns = append(t.Columns, col)
	}
	if len(pk) > 0 { // it sorts and indexes; it doesn't make rows unique
		t.Indexes = append(t.Indexes, Index{Name: "PRIMARY KEY", Columns: pk, Primary: true})
	}
	if ix, err := d.maps(ctx, "SELECT name, expr, type FROM system.data_skipping_indices WHERE database = ? AND table = ?", schema, name); err == nil {
		for _, x := range ix {
			t.Indexes = append(t.Indexes, Index{Name: str(x["name"]) + " (" + str(x["type"]) + ")", Columns: []string{str(x["expr"])}})
		}
	}
	return t, nil
}

// chLit writes a value from the grid as a ClickHouse literal cast to the column's type.
func chLit(v any, typ string) string {
	var s string
	switch x := v.(type) {
	case nil:
		return "NULL"
	case bool:
		s = "0"
		if x {
			s = "1"
		}
	case float64:
		s = strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		s = x
	default:
		s = fmt.Sprint(v)
	}
	lit := "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
	if typ == "" {
		return lit
	}
	return "CAST(" + lit + " AS " + typ + ")"
}

func (d *DB) chApply(ctx context.Context, req EditReq) (int64, error) {
	if len(req.Edits) == 0 {
		return 0, nil
	}
	t, err := d.Table(ctx, req.Schema, req.Table)
	if err != nil {
		return 0, err
	}
	types := map[string]string{}
	for _, c := range t.Columns {
		types[c.Name] = c.Type
	}
	// Columns of the sorting, partition or primary key: ClickHouse refuses to UPDATE them.
	km, err := d.maps(ctx, "SELECT name FROM system.columns WHERE database = ? AND table = ? AND (is_in_sorting_key OR is_in_partition_key OR is_in_primary_key)", req.Schema, req.Table)
	if err != nil {
		return 0, err
	}
	keyCol := map[string]bool{}
	for _, m := range km {
		keyCol[str(m["name"])] = true
	}
	tbl := d.qualified(req.Schema, req.Table)
	where := func(key map[string]any) (string, error) {
		if len(key) == 0 {
			return "", errors.New("no key to find the row by")
		}
		parts := make([]string, 0, len(key))
		for _, k := range sortedKeys(key) {
			if key[k] == nil {
				parts = append(parts, "isNull("+d.Quote(k)+")")
			} else {
				parts = append(parts, d.Quote(k)+" = "+chLit(key[k], types[k]))
			}
		}
		return strings.Join(parts, " AND "), nil
	}
	// Every row is checked first: a change that can't be made stops them all.
	// light: the lightweight statement tried first (none for an INSERT); heavy: the mutation it falls back to.
	type chStmt struct{ op, light, heavy string }
	stmts := make([]chStmt, len(req.Edits))
	for i, e := range req.Edits {
		fail := func(err error) error {
			return fmt.Errorf("change %d of %d (%s): %w — nothing was saved", i+1, len(req.Edits), e.Op, err)
		}
		cols := sortedKeys(e.Values)
		switch e.Op {
		case "insert":
			if len(cols) == 0 {
				return 0, fail(errors.New("set at least one column of the new row"))
			}
			names, vals := make([]string, len(cols)), make([]string, len(cols))
			for j, c := range cols {
				names[j], vals[j] = d.Quote(c), chLit(e.Values[c], types[c])
			}
			stmts[i] = chStmt{op: e.Op, heavy: "INSERT INTO " + tbl + " (" + strings.Join(names, ", ") + ") VALUES (" + strings.Join(vals, ", ") + ")"}
		case "update", "delete":
			w, err := where(e.Key)
			if err != nil {
				return 0, fail(err)
			}
			var n uint64
			if err := d.sql.QueryRowContext(ctx, "SELECT count() FROM "+tbl+" WHERE "+w).Scan(&n); err != nil {
				return 0, fail(err)
			}
			switch {
			case n == 0:
				return 0, fail(errors.New("the row isn't there as shown anymore — refresh and try again"))
			case n > 1:
				return 0, fail(fmt.Errorf("it would change %d rows — nothing tells them apart", n))
			}
			if e.Op == "delete" {
				stmts[i] = chStmt{op: e.Op, light: "DELETE FROM " + tbl + " WHERE " + w, heavy: "ALTER TABLE " + tbl + " DELETE WHERE " + w}
				break
			}
			if len(cols) == 0 {
				return 0, fail(errors.New("nothing changed"))
			}
			for _, c := range cols {
				if keyCol[c] {
					return 0, fail(fmt.Errorf("%s is in the table's key (ORDER BY / PARTITION BY) and ClickHouse can't update it — delete the row and insert it again", c))
				}
			}
			set := make([]string, len(cols))
			for j, c := range cols {
				set[j] = d.Quote(c) + " = " + chLit(e.Values[c], types[c])
			}
			stmts[i] = chStmt{op: e.Op, light: "UPDATE " + tbl + " SET " + strings.Join(set, ", ") + " WHERE " + w,
				heavy: "ALTER TABLE " + tbl + " UPDATE " + strings.Join(set, ", ") + " WHERE " + w}
		default:
			return 0, fail(fmt.Errorf("unknown change %q", e.Op))
		}
	}
	// Mutations run in the background: wait for each, so a refresh shows it.
	sctx := clickhouse.Context(ctx, clickhouse.WithSettings(clickhouse.Settings{"mutations_sync": 2}))
	// A lightweight form the server or table refused once isn't tried again in this save.
	lightOff := map[string]bool{}
	for i, st := range stmts {
		var err error
		done := false
		if st.light != "" && !lightOff[st.op] {
			if _, err = d.sql.ExecContext(sctx, st.light); err == nil {
				done = true
			} else if chUnsupported(err) {
				lightOff[st.op], err = true, nil
			}
		}
		if !done && err == nil {
			_, err = d.sql.ExecContext(sctx, st.heavy)
		}
		if err != nil {
			if i > 0 {
				return int64(i), fmt.Errorf("change %d of %d: %w — the changes before it were saved", i+1, len(stmts), err)
			}
			return 0, fmt.Errorf("change 1 of %d: %w — nothing was saved", len(stmts), err)
		}
	}
	return int64(len(stmts)), nil
}

// chUnsupported: the server refused a lightweight DELETE / UPDATE as something
// it or the table doesn't do (an older server, a table without _block_number /
// _block_offset, one with projections, an engine outside MergeTree) — not a
// failure of the change itself, so the mutation is tried instead.
func chUnsupported(err error) bool {
	var ex *clickhouse.Exception
	if !errors.As(err, &ex) {
		return false
	}
	switch ex.Code {
	case 1, // UNSUPPORTED_METHOD
		36,  // BAD_ARGUMENTS
		48,  // NOT_IMPLEMENTED
		62,  // SYNTAX_ERROR
		115, // UNKNOWN_SETTING
		344: // SUPPORT_IS_DISABLED
		return true
	}
	return false
}
