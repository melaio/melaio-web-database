package dbc

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Masking preview reads the rows a reviewed plan would mask and applies the
// transforms in memory. It is read-only: nothing is written and the source
// connection is never changed. The preview shows only the masked columns; the
// report names the columns the plan leaves untouched (FR-DBA.20).
const (
	dataMaskPreviewRowsPerTable    = 20
	dataMaskPreviewMaxRowsPerTable = 200
)

// DataMaskPreviewOptions bounds how many rows of each table are shown.
type DataMaskPreviewOptions struct {
	RowsPerTable int `json:"rowsPerTable,omitempty"`
}

// DataMaskPreviewTable is one table's masked sample. Columns lists the masked
// columns in plan order; Rows holds the transformed values only, so an
// untouched column never appears in the preview.
type DataMaskPreviewTable struct {
	Table     string              `json:"table"`
	Columns   []string            `json:"columns"`
	Rows      [][]any             `json:"rows"`
	Read      int64               `json:"read"`
	Truncated bool                `json:"truncated,omitempty"`
	Masked    []string            `json:"masked"`
	Unmasked  []string            `json:"unmasked"`
	OrderBy   []string            `json:"orderBy,omitempty"`
	Note      string              `json:"note,omitempty"`
	Issues    []DataTransferIssue `json:"issues,omitempty"`
}

// DataMaskPreview is a read-only sample of a reviewed masking plan. Complete is
// false when the plan is stale, a table is missing, or a transform failed; a
// caller must not treat an incomplete preview as a valid masking result.
type DataMaskPreview struct {
	Tables   []DataMaskPreviewTable `json:"tables"`
	Report   DataMaskReport         `json:"report"`
	Complete bool                   `json:"complete"`
	Issues   []DataTransferIssue    `json:"issues,omitempty"`
}

// PreviewDataMask re-inspects the plan's tables, refuses a stale plan and then
// reads a bounded sample of each table, applying the plan in memory. The key is
// supplied by the caller from Vault/Keychain; it is never part of the plan.
func PreviewDataMask(ctx context.Context, db *DB, plan DataMaskPlan, opts DataMaskPreviewOptions, key []byte) (DataMaskPreview, error) {
	out := DataMaskPreview{Tables: []DataMaskPreviewTable{}, Report: DataMaskReport{Tables: []DataMaskReportTable{}}, Complete: true}
	if db == nil {
		return out, errors.New(`a masking preview requires a source connection`)
	}
	if plan.Version != dataMaskPlanVersion {
		return out, errors.New(`the masking plan version is not supported; analyze again`)
	}
	if db.driver != plan.Driver {
		return out, fmt.Errorf(`the masking plan targets %s, but the connection is %s`, plan.Driver, db.driver)
	}
	if len(plan.Tables) == 0 {
		return out, errors.New(`the masking plan has no tables`)
	}
	rowsPerTable := opts.RowsPerTable
	if rowsPerTable <= 0 {
		rowsPerTable = dataMaskPreviewRowsPerTable
	}
	if rowsPerTable > dataMaskPreviewMaxRowsPerTable {
		rowsPerTable = dataMaskPreviewMaxRowsPerTable
	}
	names := make([]string, 0, len(plan.Tables))
	for _, table := range plan.Tables {
		names = append(names, table.Table)
	}
	metadata, err := InspectDataSubset(ctx, db, plan.Schema, names)
	if err != nil {
		return out, fmt.Errorf(`inspecting the masking source again: %w`, err)
	}
	if issues := VerifyDataMaskPlan(plan, metadata); len(issues) != 0 {
		out.Complete = false
		out.Issues = append(out.Issues, issues...)
		return out, errors.New(`the masking plan is stale; analyze it again`)
	}
	masker, err := NewDataMasker(plan, key)
	if err != nil {
		return out, err
	}
	out.Report = masker.Report()
	for _, table := range plan.Tables {
		meta, ok := dataSubsetMetadataTable(metadata, table.Table)
		if !ok || meta.Missing || meta.Table == nil || meta.Table.Table == nil {
			out.Complete = false
			out.Issues = append(out.Issues, DataTransferIssue{Code: `METADATA_INCOMPLETE`, Severity: `blocker`, Side: `source`, Scope: `inspection`, Table: table.Table, Message: `The table metadata is unavailable; inspect it again.`})
			continue
		}
		info := meta.Table.Table
		columns, display := dataMaskPreviewColumns(table)
		if len(columns) == 0 {
			continue
		}
		order := dataMaskPreviewOrder(info)
		query := `SELECT ` + db.quoteAll(columns) + ` FROM ` + db.qualified(plan.Schema, table.Table)
		if len(order) > 0 {
			query += ` ORDER BY ` + db.quoteAll(order)
		}
		query += fmt.Sprintf(` LIMIT %d`, rowsPerTable+1)
		rows, err := db.sql.QueryContext(ctx, query)
		if err != nil {
			return out, fmt.Errorf(`reading %s for the masking preview: %w`, table.Table, err)
		}
		values := [][]any{}
		for rows.Next() {
			row := make([]any, len(columns))
			ptrs := make([]any, len(row))
			for i := range row {
				ptrs[i] = &row[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return out, fmt.Errorf(`scanning %s for the masking preview: %w`, table.Table, err)
			}
			values = append(values, row)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return out, fmt.Errorf(`reading %s for the masking preview: %w`, table.Table, err)
		}
		rows.Close()
		read := int64(len(values))
		truncated := len(values) > rowsPerTable
		if truncated {
			values = values[:rowsPerTable]
		}
		masked := make([][]any, 0, len(values))
		var maskErr error
		for _, row := range values {
			transformed, err := masker.Mask(table.Table, columns, row)
			if err != nil {
				maskErr = err
				break
			}
			masked = append(masked, dataMaskPreviewProject(transformed, columns, display))
		}
		entry := DataMaskPreviewTable{
			Table: table.Table, Columns: display, Rows: masked, Read: read, Truncated: truncated,
			Masked: dataMaskPlanColumnNames(table), Unmasked: append([]string(nil), table.Unmasked...),
			OrderBy: order, Note: dataMaskPreviewOrderNote(order),
		}
		if maskErr != nil {
			entry.Issues = append(entry.Issues, dataMaskPreviewIssue(table.Table, maskErr))
			out.Complete = false
		}
		out.Tables = append(out.Tables, entry)
		if maskErr != nil {
			break
		}
	}
	return out, nil
}

// dataMaskPreviewColumns returns the columns to read and the subset to show.
// A date shift may need its entity column even when that column is not masked.
func dataMaskPreviewColumns(table DataMaskPlanTable) (columns, display []string) {
	seen := map[string]bool{}
	for _, column := range table.Columns {
		if seen[column.Column] {
			continue
		}
		seen[column.Column] = true
		columns = append(columns, column.Column)
		display = append(display, column.Column)
	}
	for _, column := range table.Columns {
		if column.Kind != dataMaskDateShift {
			continue
		}
		name := strings.TrimSpace(column.Config.EntityColumn)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		columns = append(columns, name)
	}
	return columns, display
}

func dataMaskPreviewProject(row []any, columns, display []string) []any {
	at := make(map[string]int, len(columns))
	for i, name := range columns {
		at[name] = i
	}
	out := make([]any, len(display))
	for i, name := range display {
		if index, ok := at[name]; ok {
			out[i] = row[index]
		}
	}
	return out
}

func dataMaskPlanColumnNames(table DataMaskPlanTable) []string {
	out := make([]string, 0, len(table.Columns))
	for _, column := range table.Columns {
		out = append(out, column.Column)
	}
	return out
}

func dataMaskPreviewOrder(info *TableInfo) []string {
	for _, index := range info.Indexes {
		if index.Primary && len(index.Columns) > 0 {
			return append([]string(nil), index.Columns...)
		}
	}
	for _, index := range info.Indexes {
		if index.Unique && len(index.Columns) > 0 {
			return append([]string(nil), index.Columns...)
		}
	}
	return nil
}

func dataMaskPreviewOrderNote(order []string) string {
	if len(order) == 0 {
		return `The table has no primary or unique key; rows are shown in the engine's order.`
	}
	return `Rows are ordered by ` + strings.Join(order, `, `) + `.`
}

func dataMaskPreviewIssue(table string, err error) DataTransferIssue {
	code := `MASK_ERROR`
	message := err.Error()
	if at := strings.IndexByte(message, ':'); at > 0 {
		candidate := message[:at]
		if strings.HasPrefix(candidate, `MASK_`) || candidate == `CONSTANT_INVALID` {
			code = candidate
			message = strings.TrimSpace(message[at+1:])
		}
	}
	return DataTransferIssue{Code: code, Severity: `blocker`, Side: `source`, Scope: `mask`, Table: table, Message: message}
}
