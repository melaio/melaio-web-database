package dbc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Masked export is the write half of FR-DBA.20 for a file: every row of one
// table is read, transformed in memory and written to the file. Nothing is
// written to the database and no raw row is kept after it is written.
type DataMaskExportReq struct {
	Table  string `json:"table"`
	Format string `json:"format"`
	Path   string `json:"path"`
}

// DataMaskExportRes is what a masked export wrote and which columns it changed.
// Issues names why a plan was refused; a refused export writes no file.
type DataMaskExportRes struct {
	Rows     int64               `json:"rows"`
	Ms       int64               `json:"ms"`
	Table    string              `json:"table"`
	Masked   []string            `json:"masked"`
	Unmasked []string            `json:"unmasked"`
	Digest   string              `json:"digest"`
	Issues   []DataTransferIssue `json:"issues,omitempty"`
}

// ExportDataMask re-inspects the plan's tables, refuses a stale plan and then
// streams one table through the masker into req.Path. The key comes from
// Vault/Keychain; it is never part of the plan or the file.
func ExportDataMask(ctx context.Context, db *DB, plan DataMaskPlan, req DataMaskExportReq, key []byte, progress func(int64)) (DataMaskExportRes, error) {
	res := DataMaskExportRes{Table: strings.TrimSpace(req.Table), Digest: plan.Digest, Masked: []string{}, Unmasked: []string{}}
	if progress == nil {
		progress = func(int64) {}
	}
	if db == nil {
		return res, errors.New(`a masked export requires a source connection`)
	}
	if plan.Version != dataMaskPlanVersion {
		return res, errors.New(`the masking plan version is not supported; analyze again`)
	}
	if db.driver != plan.Driver {
		return res, fmt.Errorf(`the masking plan targets %s, but the connection is %s`, plan.Driver, db.driver)
	}
	if len(plan.Tables) == 0 {
		return res, errors.New(`the masking plan has no tables`)
	}
	switch req.Format {
	case FormatCSV, FormatJSON, FormatJSONL, FormatMarkdown, FormatInsert, FormatXLSX:
	default:
		return res, fmt.Errorf(`a masked export writes CSV, JSON, JSON lines, Markdown, INSERT statements or XLSX, not %q`, req.Format)
	}
	if strings.TrimSpace(req.Path) == "" {
		return res, errors.New(`no file to export into`)
	}
	name := res.Table
	if name == "" && len(plan.Tables) == 1 {
		name = plan.Tables[0].Table
	}
	table, ok := dataMaskPlanTable(plan, name)
	if !ok {
		return res, fmt.Errorf(`table %q is not part of the masking plan`, name)
	}
	res.Table = table.Table
	names := make([]string, 0, len(plan.Tables))
	for _, t := range plan.Tables {
		names = append(names, t.Table)
	}
	metadata, err := InspectDataSubset(ctx, db, plan.Schema, names)
	if err != nil {
		return res, fmt.Errorf(`inspecting the masking source again: %w`, err)
	}
	if issues := VerifyDataMaskPlan(plan, metadata); len(issues) != 0 {
		res.Issues = append(res.Issues, issues...)
		return res, errors.New(`the masking plan is stale; analyze it again`)
	}
	meta, ok := dataSubsetMetadataTable(metadata, table.Table)
	if !ok || meta.Missing || meta.Table == nil || meta.Table.Table == nil {
		res.Issues = append(res.Issues, DataTransferIssue{Code: `METADATA_INCOMPLETE`, Severity: `blocker`, Side: `source`, Scope: `inspection`, Table: table.Table, Message: `The table metadata is unavailable; inspect it again.`})
		return res, errors.New(`the table metadata is unavailable; inspect it again`)
	}
	info := meta.Table.Table
	masker, err := NewDataMasker(plan, key)
	if err != nil {
		return res, err
	}
	planned := make(map[string]DataMaskColumnPlan, len(table.Columns))
	for _, column := range table.Columns {
		planned[column.Column] = column
	}
	columns := make([]string, 0, len(info.Columns))
	cols := make([]ResultCol, 0, len(info.Columns))
	for _, column := range info.Columns {
		columns = append(columns, column.Name)
		cols = append(cols, ResultCol{Name: column.Name, Type: column.Type})
	}
	if len(columns) == 0 {
		return res, fmt.Errorf(`table %q has no column to export`, table.Table)
	}
	res.Masked = dataMaskPlanColumnNames(table)
	res.Unmasked = append([]string(nil), table.Unmasked...)
	order := dataMaskPreviewOrder(info)
	query := `SELECT ` + db.quoteAll(columns) + ` FROM ` + db.qualified(plan.Schema, table.Table)
	if len(order) > 0 {
		query += ` ORDER BY ` + db.quoteAll(order)
	}
	start := time.Now()
	f, err := os.Create(req.Path)
	if err != nil {
		return res, err
	}
	fail := func(err error) (DataMaskExportRes, error) {
		_ = f.Close()
		_ = os.Remove(req.Path)
		return res, err
	}
	w := bufio.NewWriterSize(f, 256<<10)
	s, err := sinkFor(req.Format, qualifiedIdent(plan.Driver, plan.Schema, table.Table), table.Table, func(n string) string { return quoteIdent(plan.Driver, n) }, plan.Driver == MySQL || plan.Driver == ClickHouse, w)
	if err == nil {
		err = s.head(cols)
	}
	if err != nil {
		return fail(err)
	}
	rows, err := db.sql.QueryContext(ctx, query)
	if err != nil {
		return fail(fmt.Errorf(`reading %s for the masked export: %w`, table.Table, err))
	}
	for rows.Next() {
		values := make([]any, len(columns))
		ptrs := make([]any, len(values))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			rows.Close()
			return fail(fmt.Errorf(`scanning %s for the masked export: %w`, table.Table, err))
		}
		masked, err := masker.Mask(table.Table, columns, values)
		if err != nil {
			rows.Close()
			return fail(err)
		}
		row := make([]any, len(masked))
		for i := range masked {
			row[i] = dataMaskExportCell(masked[i], planned[columns[i]], info.Columns[i])
		}
		if err := s.row(row); err != nil {
			rows.Close()
			if errors.Is(err, errFull) {
				return fail(errors.New(`the file holds no more rows; narrow the table or use another format`))
			}
			return fail(err)
		}
		res.Rows++
		if res.Rows%1000 == 0 {
			progress(res.Rows)
		}
	}
	readErr := rows.Err()
	rows.Close()
	if readErr != nil {
		return fail(fmt.Errorf(`reading %s for the masked export: %w`, table.Table, readErr))
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	if err := s.end(); err != nil {
		return fail(err)
	}
	if err := w.Flush(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(req.Path)
		return res, err
	}
	res.Ms = time.Since(start).Milliseconds()
	progress(res.Rows)
	return res, nil
}

func dataMaskPlanTable(plan DataMaskPlan, name string) (DataMaskPlanTable, bool) {
	for _, table := range plan.Tables {
		if table.Table == name {
			return table, true
		}
	}
	return DataMaskPlanTable{}, false
}

// dataMaskExportCell keeps a masked value's type where the format has one: a
// synthetic decimal comes back as text and is written as a number.
func dataMaskExportCell(value any, column DataMaskColumnPlan, source Column) any {
	out := jsonValue(value, source.Type)
	if text, ok := out.(string); ok {
		switch column.Family {
		case `int`, `decimal`, `float`:
			if _, err := strconv.ParseFloat(text, 64); err == nil {
				return json.Number(text)
			}
		}
	}
	return out
}
