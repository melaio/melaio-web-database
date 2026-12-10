package dbc

import (
	"context"
	"strings"
)

// ClickHouse's AggregateFunction(…) columns hold aggregate states, which
// clickhouse-go can't decode: a SELECT * of such a table fails as a whole
// ("unsupported column type"). What Melaio reads of a table names its columns
// instead, with those states turned into their value by finalizeAggregation.

// chAggState: a column of aggregate states.
func chAggState(typ string) bool { return strings.HasPrefix(typ, "AggregateFunction(") }

// selectOf is the select list of a table's columns: * — or, on ClickHouse when
// one holds aggregate states, the columns by name with those finalized.
func (d *DB) selectOf(cols []Column) string {
	if d.driver != ClickHouse {
		return "*"
	}
	parts, agg := make([]string, len(cols)), false
	for i, c := range cols {
		q := d.Quote(c.Name)
		if chAggState(c.Type) {
			q, agg = "finalizeAggregation("+q+") AS "+q, true
		}
		parts[i] = q
	}
	if !agg {
		return "*"
	}
	return strings.Join(parts, ", ")
}

// selectList is selectOf for a table read by name: only ClickHouse asks its
// catalog (one light query); when that fails, * as before.
func (d *DB) selectList(ctx context.Context, schema, table string) string {
	if d.driver != ClickHouse {
		return "*"
	}
	rows, err := d.maps(ctx, "SELECT name, type FROM system.columns WHERE database = if(? = '', currentDatabase(), ?) AND table = ? ORDER BY position", schema, schema, table)
	if err != nil || len(rows) == 0 {
		return "*"
	}
	cols := make([]Column, len(rows))
	for i, r := range rows {
		cols[i] = Column{Name: str(r["name"]), Type: str(r["type"])}
	}
	return d.selectOf(cols)
}

// readErr is a statement's error as the query tab shows it: on ClickHouse, a
// result with aggregate states says how to read them.
func (d *DB) readErr(err error) string {
	msg := err.Error()
	if d.driver == ClickHouse && strings.Contains(msg, `unsupported column type "AggregateFunction`) {
		msg += " — aggregate states can't be read as they are: select finalizeAggregation(column), or its …Merge function (e.g. minMerge(column)) with GROUP BY the key"
	}
	return msg
}
