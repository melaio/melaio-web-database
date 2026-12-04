package dbc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// DataSeedExportReq names one table of a reviewed seed plan and the file its
// generated rows go into. FR-DBA.18 promises JSON, JSON lines and INSERT
// statements; other formats are refused rather than half-supported.
type DataSeedExportReq struct {
	Table  string `json:"table"`
	Format string `json:"format"`
	Path   string `json:"path"`
}

// ExportDataSeed writes one table's generated rows into req.Path. It reads no
// database and writes none: the rows come from the same per-cell stream a run
// reads, so the file holds exactly the values a run would insert.
//
// JSON and JSON lines keep a number a number and a boolean a boolean; a number
// keeps its exact text (json.Number), so a decimal keeps its scale. INSERT
// statements write numbers and booleans as literals and text quoted. A value a
// generator renders as text stays text in every format, so only the type
// families above round-trip exactly.
func ExportDataSeed(ctx context.Context, plan DataSeedPlan, req DataSeedExportReq, progress func(int64)) (ExportRes, error) {
	res := ExportRes{}
	if progress == nil {
		progress = func(int64) {}
	}
	if plan.Version != dataSeedPlanVersion || plan.GeneratorVersion != dataSeedGeneratorVersion {
		return res, fmt.Errorf("the seed plan version is not supported; analyze again")
	}
	digest, err := dataSeedPlanDigest(plan)
	if err != nil || digest != plan.Digest {
		return res, fmt.Errorf("the seed plan does not match its digest; analyze again")
	}
	switch req.Format {
	case FormatJSON, FormatJSONL, FormatInsert:
	default:
		return res, fmt.Errorf("a seed exports as JSON, JSON lines or INSERT statements, not %q", req.Format)
	}
	if strings.TrimSpace(req.Path) == "" {
		return res, errors.New("no file to export into")
	}
	gen, err := newDataSeedGen(plan)
	if err != nil {
		return res, err
	}
	name := strings.TrimSpace(req.Table)
	if name == "" && len(plan.Tables) == 1 {
		name = plan.Tables[0].Table
	}
	table, ok := gen.table(name)
	if !ok {
		return res, fmt.Errorf("table %q is not part of the seed plan", name)
	}
	if table.State != "preview_ready" {
		return res, fmt.Errorf("table %q is not ready to export", table.Table)
	}
	columns := make([]DataSeedColumnPlan, 0, len(table.Columns))
	cols := make([]ResultCol, 0, len(table.Columns))
	for _, column := range table.Columns {
		if column.Omit {
			continue
		}
		columns = append(columns, column)
		cols = append(cols, ResultCol{Name: column.Column})
	}
	if len(columns) == 0 {
		return res, fmt.Errorf("table %q has no column to export", table.Table)
	}
	start := time.Now()
	f, err := os.Create(req.Path)
	if err != nil {
		return res, err
	}
	w := bufio.NewWriterSize(f, 256<<10)
	s, err := sinkFor(req.Format, qualifiedIdent(plan.Driver, plan.Schema, table.Table), table.Table, func(name string) string { return quoteIdent(plan.Driver, name) }, plan.Driver == MySQL || plan.Driver == ClickHouse, w)
	if err == nil {
		err = s.head(cols)
	}
	row := make([]any, len(columns))
	for i := 0; err == nil && i < table.Rows; i++ {
		if err = ctx.Err(); err != nil {
			break
		}
		values, gerr := dataSeedRow(gen, table, i)
		if gerr != nil {
			err = gerr
			break
		}
		for k, value := range values {
			row[k] = dataSeedExportValue(columns[k], value)
		}
		if err = s.row(row); err != nil {
			break
		}
		res.Rows++
		if res.Rows%1000 == 0 {
			progress(res.Rows)
		}
	}
	if err == nil {
		err = s.end()
	}
	if err == nil {
		err = w.Flush()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(req.Path)
		return ExportRes{}, err
	}
	res.Ms = time.Since(start).Milliseconds()
	progress(res.Rows)
	return res, nil
}

// dataSeedExportValue keeps a generated value's type where the format has one.
func dataSeedExportValue(column DataSeedColumnPlan, value *string) any {
	if value == nil {
		return nil
	}
	switch column.Family {
	case "int", "decimal", "float":
		return json.Number(*value)
	case "bool":
		switch *value {
		case "true", "1":
			return true
		case "false", "0":
			return false
		}
	}
	return *value
}
