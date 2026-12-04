package dbc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Subset preview reads the closure a reviewed plan describes. It is read-only:
// it opens no transaction, writes nothing and never changes the source. A cap
// that is reached before the closure is complete marks the preview incomplete
// instead of reporting a truncated dataset as success (FR-DBA.19).
const (
	dataSubsetPreviewRowsPerTable    = 20
	dataSubsetPreviewMaxRowsPerTable = 200
	dataSubsetPreviewKeyBatch        = 100
)

// DataSubsetPreviewOptions bounds how many rows of each table are shown. The
// preview still reads the whole closure, up to the plan's caps.
type DataSubsetPreviewOptions struct {
	RowsPerTable int `json:"rowsPerTable,omitempty"`
}

// DataSubsetPreviewRow is one row's values in the table's column order.
type DataSubsetPreviewRow struct {
	Values []any `json:"values"`
}

// DataSubsetPreviewTable is one table's role, why it joined the closure and
// the first rows read for it.
type DataSubsetPreviewTable struct {
	Table     string                 `json:"table"`
	Role      string                 `json:"role"`
	Reason    string                 `json:"reason"`
	Columns   []string               `json:"columns"`
	RowsRead  int64                  `json:"rowsRead"`
	Rows      []DataSubsetPreviewRow `json:"rows"`
	Truncated bool                   `json:"truncated,omitempty"`
	Issues    []DataTransferIssue    `json:"issues,omitempty"`
}

// DataSubsetPreview is the read-only closure preview. Complete is false when a
// cap stopped traversal or a referenced parent row was missing; Issues says
// which. A caller must not treat an incomplete preview as a valid dataset.
type DataSubsetPreview struct {
	Tables     []DataSubsetPreviewTable `json:"tables"`
	TotalRows  int64                    `json:"totalRows"`
	TotalBytes int64                    `json:"totalBytes"`
	Complete   bool                     `json:"complete"`
	Issues     []DataTransferIssue      `json:"issues,omitempty"`
}

type dataSubsetPendingKey struct {
	columns []string
	values  []any
	// parent is true when the key must exist: it came from a child row's
	// foreign key and the parent closure is incomplete without it.
	parent bool
}

type dataSubsetPreviewState struct {
	plan        DataSubsetPlanTable
	info        *TableInfo
	columns     []string
	columnAt    map[string]int
	keyAt       []int
	rows        []DataSubsetPreviewRow
	seen        map[string]bool
	queued      map[string]bool
	pending     []dataSubsetPendingKey
	depth       int
	issues      []DataTransferIssue
	childCounts map[string]map[string]int
}

type dataSubsetPreviewRun struct {
	ctx    context.Context
	db     *DB
	plan   DataSubsetPlan
	states map[string]*dataSubsetPreviewState
	out    *DataSubsetPreview
	caps   DataSubsetCaps
	read   int64
	stop   bool
}

// PreviewDataSubset reads a reviewed subset plan without writing anywhere. It
// re-inspects the tables and refuses a stale plan before reading any row.
func PreviewDataSubset(ctx context.Context, db *DB, plan DataSubsetPlan, opts DataSubsetPreviewOptions) (DataSubsetPreview, error) {
	out := DataSubsetPreview{Tables: []DataSubsetPreviewTable{}, Complete: true}
	if db == nil {
		return out, errors.New("subset preview requires a source connection")
	}
	if plan.Version != dataSubsetPlanVersion {
		return out, errors.New("the subset plan version is not supported; analyze again")
	}
	if db.driver != plan.Driver {
		return out, fmt.Errorf("the subset plan targets %s, but the connection is %s", plan.Driver, db.driver)
	}
	if len(plan.Tables) == 0 {
		return out, errors.New("the subset plan has no tables")
	}
	rowsPerTable := opts.RowsPerTable
	if rowsPerTable <= 0 {
		rowsPerTable = dataSubsetPreviewRowsPerTable
	}
	if rowsPerTable > dataSubsetPreviewMaxRowsPerTable {
		rowsPerTable = dataSubsetPreviewMaxRowsPerTable
	}
	names := make([]string, 0, len(plan.Tables))
	for _, table := range plan.Tables {
		names = append(names, table.Name)
	}
	metadata, err := InspectDataSubset(ctx, db, plan.Schema, names)
	if err != nil {
		return out, fmt.Errorf("inspecting the subset source again: %w", err)
	}
	if issues := VerifyDataSubsetPlan(plan, metadata); len(issues) != 0 {
		out.Complete = false
		out.Issues = append(out.Issues, issues...)
		return out, errors.New("the subset plan is stale; analyze it again")
	}
	caps := plan.Request.Caps
	if caps.MaxRows <= 0 {
		caps.MaxRows = dataSubsetDefaultRows
	}
	if caps.MaxBytes <= 0 {
		caps.MaxBytes = dataSubsetDefaultBytes
	}
	if caps.MaxDepth <= 0 {
		caps.MaxDepth = dataSubsetDefaultDepth
	}
	if caps.TimeoutSeconds <= 0 {
		caps.TimeoutSeconds = dataSubsetDefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(caps.TimeoutSeconds)*time.Second)
	defer cancel()
	states := map[string]*dataSubsetPreviewState{}
	order := make([]string, 0, len(plan.Tables))
	for _, table := range plan.Tables {
		meta, ok := dataSubsetMetadataTable(metadata, table.Name)
		if !ok || meta.Table == nil || meta.Table.Table == nil {
			out.Issues = append(out.Issues, DataTransferIssue{Code: "METADATA_INCOMPLETE", Severity: "blocker", Side: "source", Scope: "inspection", Table: table.Name, Message: "The table metadata is unavailable; inspect it again."})
			out.Complete = false
			continue
		}
		info := meta.Table.Table
		st := &dataSubsetPreviewState{
			plan: table, info: info, columns: make([]string, 0, len(info.Columns)),
			columnAt: map[string]int{}, keyAt: []int{}, rows: []DataSubsetPreviewRow{},
			seen: map[string]bool{}, queued: map[string]bool{}, childCounts: map[string]map[string]int{},
			depth: -1,
		}
		for i, column := range info.Columns {
			st.columns = append(st.columns, column.Name)
			st.columnAt[column.Name] = i
		}
		for _, key := range table.Key {
			idx, ok := st.columnAt[key]
			if !ok {
				st.keyAt = nil
				break
			}
			st.keyAt = append(st.keyAt, idx)
		}
		if len(st.keyAt) != len(table.Key) {
			out.Issues = append(out.Issues, DataTransferIssue{Code: "METADATA_INCOMPLETE", Severity: "blocker", Side: "source", Scope: "inspection", Table: table.Name, Message: "The reviewed key columns are not part of the table."})
			out.Complete = false
			continue
		}
		if table.Role == "root" {
			st.depth = 0
		}
		states[table.Name] = st
		order = append(order, table.Name)
	}
	run := &dataSubsetPreviewRun{ctx: ctx, db: db, plan: plan, states: states, out: &out, caps: caps}
	for _, table := range plan.Tables {
		if table.Role != "root" {
			continue
		}
		st := states[table.Name]
		if st == nil {
			continue
		}
		if err := run.readRoot(st); err != nil {
			return out, err
		}
		if run.stop {
			break
		}
	}
	for !run.stop {
		progressed := false
		for _, name := range order {
			st := states[name]
			if st == nil || len(st.pending) == 0 {
				continue
			}
			progressed = true
			if err := run.readPending(st); err != nil {
				return out, err
			}
			if run.stop {
				break
			}
		}
		if !progressed {
			break
		}
	}
	for _, table := range plan.Tables {
		st := states[table.Name]
		if st == nil {
			continue
		}
		rows := st.rows
		truncated := false
		if len(rows) > rowsPerTable {
			rows = rows[:rowsPerTable]
			truncated = true
		}
		out.Tables = append(out.Tables, DataSubsetPreviewTable{
			Table: table.Name, Role: table.Role, Reason: table.Reason, Columns: st.columns,
			RowsRead: int64(len(st.rows)), Rows: rows, Truncated: truncated, Issues: st.issues,
		})
	}
	return out, nil
}

func (r *dataSubsetPreviewRun) block(code, table, message string) {
	issue := DataTransferIssue{Code: code, Severity: "blocker", Side: "source", Scope: "subset", Table: table, Message: message}
	r.out.Issues = append(r.out.Issues, issue)
	if st := r.states[table]; st != nil {
		st.issues = append(st.issues, issue)
	}
	r.out.Complete = false
	r.stop = true
}

func (r *dataSubsetPreviewRun) readRoot(st *dataSubsetPreviewState) error {
	if r.stop {
		return nil
	}
	remaining := r.caps.MaxRows - r.read
	if remaining <= 0 {
		r.block("CAP_ROWS", st.plan.Name, fmt.Sprintf("The subset is limited to %d rows; narrow the roots.", r.caps.MaxRows))
		return nil
	}
	limit := remaining + 1
	if st.plan.Limit > 0 && int64(st.plan.Limit) < limit {
		limit = int64(st.plan.Limit)
	}
	rows, err := r.fetch(st, nil, st.plan.FilterSQL, st.plan.FilterArgs, st.plan.OrderBy, limit)
	if err != nil {
		return err
	}
	if r.stop {
		return nil
	}
	fetched := int64(len(rows))
	if fetched > remaining {
		rows = rows[:int(remaining)]
		fetched = remaining
		r.block("CAP_ROWS", st.plan.Name, fmt.Sprintf("The subset is limited to %d rows; narrow the roots.", r.caps.MaxRows))
	}
	r.read += fetched
	added := r.accept(st, rows)
	if r.stop {
		return nil
	}
	r.propagate(st, added)
	return nil
}

func (r *dataSubsetPreviewRun) readPending(st *dataSubsetPreviewState) error {
	pending := st.pending
	st.pending = nil
	for len(pending) > 0 && !r.stop {
		n := dataSubsetPreviewKeyBatch
		if n > len(pending) {
			n = len(pending)
		}
		batch := pending[:n]
		pending = pending[n:]
		groups := map[string][]dataSubsetPendingKey{}
		sigs := []string{}
		for _, pk := range batch {
			sig := strings.Join(pk.columns, "\x00") + "\x00" + fmt.Sprintf("%t", pk.parent)
			if _, ok := groups[sig]; !ok {
				sigs = append(sigs, sig)
			}
			groups[sig] = append(groups[sig], pk)
		}
		sort.Strings(sigs)
		for _, sig := range sigs {
			if r.stop {
				break
			}
			keys := groups[sig]
			remaining := r.caps.MaxRows - r.read
			if remaining <= 0 {
				r.block("CAP_ROWS", st.plan.Name, fmt.Sprintf("The subset is limited to %d rows; narrow the roots.", r.caps.MaxRows))
				break
			}
			perParent := st.plan.Role == "child" && st.plan.Limit > 0 && !keys[0].parent
			var orderBy []string
			if perParent {
				orderBy = st.plan.OrderBy
			}
			rows, err := r.fetch(st, keys, st.plan.FilterSQL, st.plan.FilterArgs, orderBy, remaining+1)
			if err != nil {
				return err
			}
			if r.stop {
				break
			}
			if keys[0].parent {
				r.checkOrphans(st, keys, rows)
				if r.stop {
					break
				}
			}
			fetched := int64(len(rows))
			if fetched > remaining {
				rows = rows[:int(remaining)]
				fetched = remaining
				r.block("CAP_ROWS", st.plan.Name, fmt.Sprintf("The subset is limited to %d rows; narrow the roots.", r.caps.MaxRows))
			}
			r.read += fetched
			if perParent {
				rows = r.perParent(st, rows, keys[0].columns, st.plan.Limit)
			}
			added := r.accept(st, rows)
			if r.stop {
				break
			}
			r.propagate(st, added)
		}
	}
	return nil
}

func (r *dataSubsetPreviewRun) fetch(st *dataSubsetPreviewState, keys []dataSubsetPendingKey, filterSQL string, filterArgs []any, orderBy []string, limit int64) ([]DataSubsetPreviewRow, error) {
	var sb strings.Builder
	sb.WriteString("SELECT " + r.db.quoteAll(st.columns) + " FROM " + r.db.qualified(r.plan.Schema, st.plan.Name))
	args := []any{}
	where := []string{}
	if filterSQL != "" {
		where = append(where, "("+filterSQL+")")
		args = append(args, filterArgs...)
	}
	if len(keys) > 0 {
		columns := keys[0].columns
		types := make([]string, len(columns))
		for i, name := range columns {
			column, ok := dataSubsetColumn(st.info, name)
			if !ok {
				return nil, fmt.Errorf("column %q is missing from %q", name, st.plan.Name)
			}
			types[i] = column.Type
		}
		clause, keyArgs := dataSubsetKeyClause(r.db, columns, types, keys, len(args))
		where = append(where, clause)
		args = append(args, keyArgs...)
	}
	if len(where) > 0 {
		sb.WriteString(" WHERE " + strings.Join(where, " AND "))
	}
	if len(orderBy) > 0 {
		sb.WriteString(" ORDER BY " + r.db.quoteAll(orderBy))
	}
	sb.WriteString(fmt.Sprintf(" LIMIT %d", limit))
	rows, err := r.db.sql.QueryContext(r.ctx, sb.String(), args...)
	if err != nil {
		if r.ctx.Err() != nil {
			r.block("CAP_TIME", st.plan.Name, fmt.Sprintf("The subset preview stopped after %d seconds.", r.caps.TimeoutSeconds))
			return nil, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := []DataSubsetPreviewRow{}
	for rows.Next() {
		values := make([]any, len(st.columns))
		ptrs := make([]any, len(values))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		out = append(out, DataSubsetPreviewRow{Values: values})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *dataSubsetPreviewRun) accept(st *dataSubsetPreviewState, rows []DataSubsetPreviewRow) []DataSubsetPreviewRow {
	added := make([]DataSubsetPreviewRow, 0, len(rows))
	for _, row := range rows {
		key := dataSubsetRowKey(st, row)
		if st.seen[key] {
			continue
		}
		st.seen[key] = true
		st.rows = append(st.rows, row)
		added = append(added, row)
	}
	r.out.TotalRows += int64(len(added))
	for _, row := range added {
		if data, err := json.Marshal(row.Values); err == nil {
			r.out.TotalBytes += int64(len(data))
		}
	}
	if r.out.TotalBytes > r.caps.MaxBytes {
		r.block("CAP_BYTES", st.plan.Name, fmt.Sprintf("The subset is limited to %d bytes; narrow the roots.", r.caps.MaxBytes))
	}
	return added
}

func (r *dataSubsetPreviewRun) propagate(st *dataSubsetPreviewState, rows []DataSubsetPreviewRow) {
	if len(rows) == 0 {
		return
	}
	for _, edge := range r.plan.Edges {
		if edge.From == st.plan.Name && edge.Mode == dataSubsetIncludeParents {
			target := r.states[edge.To]
			if target == nil {
				continue
			}
			if st.depth+1 > r.caps.MaxDepth {
				r.block("CAP_DEPTH", st.plan.Name, fmt.Sprintf("Relation traversal is limited to %d levels.", r.caps.MaxDepth))
				return
			}
			if target.depth < 0 || target.depth > st.depth+1 {
				target.depth = st.depth + 1
			}
			for _, row := range rows {
				values, ok := dataSubsetRowValues(st, row, edge.Columns)
				if !ok || dataSubsetHasNull(values) {
					continue
				}
				r.enqueue(target, edge.ParentColumns, values, true)
			}
		}
		if edge.To == st.plan.Name && edge.Mode == dataSubsetIncludeChildren {
			target := r.states[edge.From]
			if target == nil {
				continue
			}
			if st.depth+1 > r.caps.MaxDepth {
				r.block("CAP_DEPTH", st.plan.Name, fmt.Sprintf("Relation traversal is limited to %d levels.", r.caps.MaxDepth))
				return
			}
			if target.depth < 0 || target.depth > st.depth+1 {
				target.depth = st.depth + 1
			}
			for _, row := range rows {
				values, ok := dataSubsetRowValues(st, row, edge.ParentColumns)
				if !ok || dataSubsetHasNull(values) {
					continue
				}
				r.enqueue(target, edge.Columns, values, false)
			}
		}
	}
}

func (r *dataSubsetPreviewRun) enqueue(st *dataSubsetPreviewState, columns []string, values []any, parent bool) {
	if dataSubsetSameColumns(columns, st.plan.Key) && st.seen[dataTransferKeyString(values)] {
		return
	}
	sig := strings.Join(columns, "\x00") + "\x00" + fmt.Sprintf("%t", parent)
	key := sig + "\x00" + dataTransferKeyString(values)
	if st.queued[key] {
		return
	}
	st.queued[key] = true
	st.pending = append(st.pending, dataSubsetPendingKey{
		columns: append([]string(nil), columns...),
		values:  append([]any(nil), values...),
		parent:  parent,
	})
}

func (r *dataSubsetPreviewRun) checkOrphans(st *dataSubsetPreviewState, keys []dataSubsetPendingKey, rows []DataSubsetPreviewRow) {
	present := map[string]bool{}
	for _, row := range rows {
		for _, pk := range keys {
			values, ok := dataSubsetRowValues(st, row, pk.columns)
			if !ok {
				continue
			}
			present[strings.Join(pk.columns, "\x00")+"\x00"+dataTransferKeyString(values)] = true
		}
	}
	for _, pk := range keys {
		if !pk.parent {
			continue
		}
		key := strings.Join(pk.columns, "\x00") + "\x00" + dataTransferKeyString(pk.values)
		if present[key] {
			continue
		}
		r.block("RELATION_ORPHAN", st.plan.Name, fmt.Sprintf("A row referenced by %q was not found; the subset would be incomplete.", st.plan.Name))
		return
	}
}

func (r *dataSubsetPreviewRun) perParent(st *dataSubsetPreviewState, rows []DataSubsetPreviewRow, columns []string, limit int) []DataSubsetPreviewRow {
	sig := strings.Join(columns, "\x00")
	counts := st.childCounts[sig]
	if counts == nil {
		counts = map[string]int{}
		st.childCounts[sig] = counts
	}
	out := make([]DataSubsetPreviewRow, 0, len(rows))
	for _, row := range rows {
		values, ok := dataSubsetRowValues(st, row, columns)
		if !ok {
			continue
		}
		key := dataTransferKeyString(values)
		counts[key]++
		if counts[key] > limit {
			continue
		}
		out = append(out, row)
	}
	return out
}

func dataSubsetKeyClause(db *DB, columns, types []string, keys []dataSubsetPendingKey, start int) (string, []any) {
	args := []any{}
	n := start
	if len(columns) == 1 {
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			n++
			parts = append(parts, dataTransferPlaceholder(db.driver, n, types[0]))
			args = append(args, db.argOf(key.values[0], types[0]))
		}
		return db.Quote(columns[0]) + " IN (" + strings.Join(parts, ", ") + ")", args
	}
	tuples := make([]string, 0, len(keys))
	for _, key := range keys {
		parts := make([]string, 0, len(columns))
		for i, value := range key.values {
			n++
			parts = append(parts, dataTransferPlaceholder(db.driver, n, types[i]))
			args = append(args, db.argOf(value, types[i]))
		}
		tuples = append(tuples, "("+strings.Join(parts, ", ")+")")
	}
	quoted := make([]string, len(columns))
	for i, column := range columns {
		quoted[i] = db.Quote(column)
	}
	return "(" + strings.Join(quoted, ", ") + ") IN (" + strings.Join(tuples, ", ") + ")", args
}

func dataSubsetRowKey(st *dataSubsetPreviewState, row DataSubsetPreviewRow) string {
	values := make([]any, 0, len(st.keyAt))
	for _, idx := range st.keyAt {
		values = append(values, row.Values[idx])
	}
	return dataTransferKeyString(values)
}

func dataSubsetRowValues(st *dataSubsetPreviewState, row DataSubsetPreviewRow, names []string) ([]any, bool) {
	out := make([]any, len(names))
	for i, name := range names {
		idx, ok := st.columnAt[name]
		if !ok {
			return nil, false
		}
		out[i] = row.Values[idx]
	}
	return out, true
}

func dataSubsetColumn(info *TableInfo, name string) (Column, bool) {
	for _, column := range info.Columns {
		if column.Name == name {
			return column, true
		}
	}
	return Column{}, false
}

func dataSubsetMetadataTable(metadata DataSubsetMetadata, name string) (DataSubsetTableMetadata, bool) {
	key := dataTransferObjectKey(metadata.Driver, metadata.Schema, name)
	for _, table := range metadata.Tables {
		if dataTransferObjectKey(metadata.Driver, table.Schema, table.Name) == key {
			return table, true
		}
	}
	return DataSubsetTableMetadata{}, false
}

func dataSubsetSameColumns(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func dataSubsetHasNull(values []any) bool {
	for _, value := range values {
		if value == nil {
			return true
		}
	}
	return false
}
