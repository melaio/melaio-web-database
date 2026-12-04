package dbc

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const dataSeedDefaultBatch = 500

// DataSeedExecOptions bounds the transaction batches of one seed run. A batch
// is the unit of commit: an error rolls back only the batch in progress.
type DataSeedExecOptions struct {
	BatchRows int `json:"batchRows,omitempty"`
}

// DataSeedTableProgress counts committed work only. Rows in a batch that
// rolled back are counted in RolledBack, and only when the rollback succeeded.
type DataSeedTableProgress struct {
	Table      string `json:"table"`
	Read       int64  `json:"read"`
	Inserted   int64  `json:"inserted"`
	Updated    int64  `json:"updated"`
	Unchanged  int64  `json:"unchanged"`
	Skipped    int64  `json:"skipped"`
	RolledBack int64  `json:"rolledBack,omitempty"`
}

// DataSeedRunResult reports what was committed. WriteOutcome is none, partial,
// complete or unknown; unknown means a commit or rollback could not be
// confirmed and the target must be reconciled before running again.
type DataSeedRunResult struct {
	Tables       []DataSeedTableProgress `json:"tables"`
	WriteOutcome string                  `json:"writeOutcome"`
	Issues       []DataTransferIssue     `json:"issues,omitempty"`
}

// ExecuteDataSeed re-inspects the target, verifies the reviewed plan and writes
// its generated rows in plan order. Parent tables come first, so a relation
// column always references a key the parent generator produced in this run.
func ExecuteDataSeed(ctx context.Context, db *DB, plan DataSeedPlan, opts DataSeedExecOptions, progress func(DataSeedTableProgress)) (DataSeedRunResult, error) {
	res := DataSeedRunResult{Tables: []DataSeedTableProgress{}, WriteOutcome: "none"}
	if progress == nil {
		progress = func(DataSeedTableProgress) {}
	}
	if db == nil {
		return res, errors.New("seed execution requires a target connection")
	}
	if plan.Version != dataSeedPlanVersion || plan.GeneratorVersion != dataSeedGeneratorVersion {
		return res, errors.New("the seed plan version is not supported; analyze again")
	}
	if db.driver != plan.Driver {
		return res, fmt.Errorf("the seed plan targets %s, but the connection is %s", plan.Driver, db.driver)
	}
	if len(plan.Tables) == 0 {
		return res, errors.New("the seed plan has no tables")
	}
	names := make([]string, 0, len(plan.Tables))
	for _, table := range plan.Tables {
		names = append(names, table.Table)
	}
	metadata, err := InspectDataSeed(ctx, db, plan.Schema, names)
	if err != nil {
		return res, fmt.Errorf("inspecting the seed target again: %w", err)
	}
	if issues := VerifyDataSeedPlan(plan, metadata); len(issues) != 0 {
		res.Issues = append(res.Issues, issues...)
		return res, errors.New("the seed plan is stale; analyze it again")
	}
	gen, err := newDataSeedGen(plan)
	if err != nil {
		return res, err
	}
	batch := opts.BatchRows
	if batch <= 0 {
		batch = dataSeedDefaultBatch
	}
	if batch > dataSeedDefaultBatch {
		batch = dataSeedDefaultBatch
	}
	res.Tables = make([]DataSeedTableProgress, len(plan.Tables))
	anyCommitted := false
	for i, table := range plan.Tables {
		meta, ok := dataSeedTableMetadata(metadata, table.Table)
		if !ok || meta.Table == nil || meta.Table.Table == nil {
			issue := DataTransferIssue{Code: "METADATA_INCOMPLETE", Severity: "blocker", Side: "target", Scope: "inspection", Table: table.Table, Message: "The target table metadata is unavailable; inspect again before running a seed."}
			res.Issues = append(res.Issues, issue)
			return res, errors.New(issue.Message)
		}
		prog, unknown, issues, err := executeDataSeedTable(ctx, db, gen, plan, table, meta.Table, batch, progress)
		res.Tables[i] = prog
		if len(issues) != 0 {
			res.Issues = append(res.Issues, issues...)
		}
		if prog.Inserted+prog.Updated > 0 {
			anyCommitted = true
		}
		if err != nil {
			switch {
			case unknown:
				res.WriteOutcome = "unknown"
			case anyCommitted:
				res.WriteOutcome = "partial"
			default:
				res.WriteOutcome = "none"
			}
			return res, err
		}
	}
	res.WriteOutcome = "complete"
	return res, nil
}

func executeDataSeedTable(ctx context.Context, db *DB, gen *dataSeedGen, plan DataSeedPlan, table DataSeedTablePlan, info *DataTableInfo, batch int, progress func(DataSeedTableProgress)) (DataSeedTableProgress, bool, []DataTransferIssue, error) {
	prog := DataSeedTableProgress{Table: table.Table}
	target := info.Table
	if target == nil {
		issue := DataTransferIssue{Code: "METADATA_INCOMPLETE", Severity: "blocker", Side: "target", Scope: "inspection", Table: table.Table, Message: "The target table metadata is incomplete."}
		return prog, false, []DataTransferIssue{issue}, errors.New(issue.Message)
	}
	if info.Transactions == nil || info.Transactions.DML.Status != DataSupported {
		code := "CAPABILITY_UNSUPPORTED"
		if info.Transactions == nil || info.Transactions.DML.Status == DataUnknown {
			code = "METADATA_INCOMPLETE"
		}
		issue := DataTransferIssue{Code: code, Severity: "blocker", Side: "target", Scope: "transactions", Table: table.Table, Message: "The target does not have a verified transactional DML boundary."}
		return prog, false, []DataTransferIssue{issue}, errors.New(issue.Message)
	}
	columns := make(map[string]Column, len(target.Columns))
	for _, column := range target.Columns {
		columns[column.Name] = column
	}
	written := make([]DataSeedColumnPlan, 0, len(table.Columns))
	for _, column := range table.Columns {
		if !column.Omit {
			written = append(written, column)
		}
	}
	if len(written) == 0 {
		issue := DataTransferIssue{Code: "COLUMN_REQUIRED", Severity: "blocker", Side: "target", Scope: "generator", Table: table.Table, Message: "The recipe writes no column; a seed needs at least one generated value."}
		return prog, false, []DataTransferIssue{issue}, errors.New(issue.Message)
	}
	match := table.MatchKey
	if table.WritePolicy != "insert" {
		if len(match) == 0 {
			issue := DataTransferIssue{Code: "MATCH_KEY_INVALID", Severity: "blocker", Side: "target", Scope: "matchKey", Table: table.Table, Message: "This write policy needs a match key."}
			return prog, false, []DataTransferIssue{issue}, errors.New(issue.Message)
		}
		for _, name := range match {
			found := false
			for _, column := range written {
				if column.Column == name {
					found = true
					break
				}
			}
			if !found {
				issue := DataTransferIssue{Code: "MATCH_KEY_INVALID", Severity: "blocker", Side: "target", Scope: "matchKey", Table: table.Table, Column: name, Message: "The match key column is omitted, so the row cannot be matched."}
				return prog, false, []DataTransferIssue{issue}, errors.New(issue.Message)
			}
		}
	}
	var tx *sql.Tx
	var local DataSeedTableProgress
	batchNo := int64(0)
	start := func() error {
		if tx != nil {
			return nil
		}
		batchNo++
		var err error
		tx, err = db.sql.BeginTx(ctx, nil)
		return err
	}
	commitIssue := func() []DataTransferIssue {
		return []DataTransferIssue{{Code: "OUTCOME_UNKNOWN", Severity: "blocker", Side: "target", Scope: "write", Table: table.Table, Batch: batchNo,
			Message: "The COMMIT's effect cannot be proven; inspect the target before running again."}}
	}
	rollback := func() bool {
		if tx == nil {
			return false
		}
		err := tx.Rollback()
		tx = nil
		return err != nil
	}
	commit := func() (bool, error) {
		if tx == nil {
			return false, nil
		}
		err := tx.Commit()
		tx = nil
		if err != nil {
			return true, err
		}
		prog.Read += local.Read
		prog.Inserted += local.Inserted
		prog.Updated += local.Updated
		prog.Unchanged += local.Unchanged
		prog.Skipped += local.Skipped
		local = DataSeedTableProgress{}
		progress(prog)
		return false, nil
	}
	rolledBack := func(unknown bool) {
		if !unknown {
			prog.RolledBack += local.Read
		}
	}
	for row := 0; row < table.Rows; row++ {
		if err := ctx.Err(); err != nil {
			unknown := rollback()
			rolledBack(unknown)
			return prog, unknown, nil, err
		}
		if err := start(); err != nil {
			return prog, false, nil, fmt.Errorf("starting a target transaction: %w", err)
		}
		values, err := dataSeedRow(gen, table, row)
		if err != nil {
			unknown := rollback()
			rolledBack(unknown)
			issue := DataTransferIssue{Code: "GENERATOR_UNSATISFIABLE", Severity: "blocker", Side: "target", Scope: "generator", Table: table.Table, Batch: batchNo, Message: err.Error()}
			return prog, unknown, []DataTransferIssue{issue}, err
		}
		execValues, byName, err := dataSeedExecValues(written, columns, values)
		if err != nil {
			unknown := rollback()
			rolledBack(unknown)
			issue := DataTransferIssue{Code: "METADATA_INCOMPLETE", Severity: "blocker", Side: "target", Scope: "generator", Table: table.Table, Batch: batchNo, Message: err.Error()}
			return prog, unknown, []DataTransferIssue{issue}, err
		}
		local.Read++
		action, issue, err := executeDataSeedRow(ctx, tx, db, plan.Schema, target, execValues, byName, match, table.WritePolicy)
		if err != nil {
			unknown := rollback()
			rolledBack(unknown)
			if issue.Code == "" {
				issue = dataTransferWriteIssue(err)
			}
			if issue.Table == "" {
				issue.Table = table.Table
			}
			if issue.Batch == 0 {
				issue.Batch = batchNo
			}
			return prog, unknown, []DataTransferIssue{issue}, fmt.Errorf("%s: %s: %w", table.Table, issue.Code, err)
		}
		switch action {
		case "inserted":
			local.Inserted++
		case "updated":
			local.Updated++
		case "unchanged":
			local.Unchanged++
		case "skipped":
			local.Skipped++
		}
		if local.Read >= int64(batch) {
			unknown, err := commit()
			if err != nil {
				return prog, unknown, commitIssue(), fmt.Errorf("committing %s: %w", table.Table, err)
			}
		}
	}
	unknown, err := commit()
	if err != nil {
		return prog, unknown, commitIssue(), fmt.Errorf("committing %s: %w", table.Table, err)
	}
	if prog.Read == 0 && prog.Inserted == 0 && prog.Updated == 0 && prog.Unchanged == 0 && prog.Skipped == 0 {
		progress(prog)
	}
	return prog, false, nil, nil
}

// dataSeedExecValues pairs each generated value with its target column. The
// generator returns values in the same order as the non-omitted plan columns.
func dataSeedExecValues(written []DataSeedColumnPlan, columns map[string]Column, values []*string) ([]dataTransferExecValue, map[string]dataTransferExecValue, error) {
	if len(values) != len(written) {
		return nil, nil, fmt.Errorf("the generator returned %d values for %d columns", len(values), len(written))
	}
	out := make([]dataTransferExecValue, 0, len(written))
	byName := make(map[string]dataTransferExecValue, len(written))
	for i, plan := range written {
		column, ok := columns[plan.Column]
		if !ok {
			return nil, nil, fmt.Errorf("the column %q is not part of the target table", plan.Column)
		}
		var value any
		if values[i] != nil {
			value = *values[i]
		}
		item := dataTransferExecValue{column: column, value: value, typ: plan.Type}
		out = append(out, item)
		byName[plan.Column] = item
	}
	return out, byName, nil
}

func executeDataSeedRow(ctx context.Context, tx *sql.Tx, db *DB, schema string, target *TableInfo, values []dataTransferExecValue, byName map[string]dataTransferExecValue, match []string, policy string) (string, DataTransferIssue, error) {
	if policy == "insert" || len(match) == 0 {
		return dataTransferInsertRow(ctx, db, schema, target, values, tx)
	}
	key := make([]dataTransferExecValue, 0, len(match))
	for _, name := range match {
		item, ok := byName[name]
		if !ok {
			return "", DataTransferIssue{Code: "MATCH_KEY_INVALID", Severity: "blocker", Side: "target", Scope: "matchKey", Column: name, Message: "The match key column is not written."}, errors.New("match key is not written")
		}
		if item.value == nil {
			return "", DataTransferIssue{Code: "MATCH_KEY_INVALID", Severity: "blocker", Side: "target", Scope: "matchKey", Column: name, Message: "A match-key value is NULL; insert_skip_existing and merge need a non-NULL key."}, errors.New("match key is NULL")
		}
		key = append(key, item)
	}
	lookup := make([]string, 0, len(values))
	for _, item := range values {
		lookup = append(lookup, item.column.Name)
	}
	current, count, err := dataTransferLookupRow(ctx, tx, db, schema, target, lookup, key)
	if err != nil {
		return "", dataTransferWriteIssue(err), err
	}
	if count > 1 {
		return "", DataTransferIssue{Code: "MATCH_KEY_INVALID", Severity: "blocker", Side: "target", Scope: "matchKey", Message: "The target returned more than one row for the match key; the target constraint does not enforce it."}, errors.New("match key is not unique in the target")
	}
	if count == 0 {
		return dataTransferInsertRow(ctx, db, schema, target, values, tx)
	}
	if policy == "insert_skip_existing" {
		return "skipped", DataTransferIssue{}, nil
	}
	protected := make(map[string]bool, len(match)+len(target.Columns))
	for _, name := range match {
		protected[name] = true
	}
	for _, column := range target.Columns {
		if column.Key {
			protected[column.Name] = true
		}
	}
	changes := make([]dataTransferExecValue, 0, len(values))
	for _, item := range values {
		if protected[item.column.Name] {
			continue
		}
		if dataTransferValuesEqual(item.value, current[item.column.Name]) {
			continue
		}
		changes = append(changes, item)
	}
	if len(changes) == 0 {
		return "unchanged", DataTransferIssue{}, nil
	}
	changed, err := dataSeedMergeRow(ctx, tx, db, schema, target, changes, key)
	if err != nil {
		return "", dataTransferWriteIssue(err), err
	}
	if !changed {
		return "unchanged", DataTransferIssue{}, nil
	}
	return "updated", DataTransferIssue{}, nil
}

// dataSeedMergeRow updates only when at least one value differs from the
// target row. The comparison is done by the database so column types, NULLs
// and collations are the target's, not a Go approximation.
func dataSeedMergeRow(ctx context.Context, tx *sql.Tx, db *DB, schema string, target *TableInfo, changes, key []dataTransferExecValue) (bool, error) {
	var sb strings.Builder
	args := make([]any, 0, len(changes)*2+len(key))
	n := 0
	sb.WriteString("UPDATE " + db.qualified(schema, target.Name) + " SET ")
	for i, change := range changes {
		if i > 0 {
			sb.WriteString(", ")
		}
		n++
		sb.WriteString(db.Quote(change.column.Name) + " = " + dataTransferPlaceholder(db.driver, n, change.column.Type))
		args = append(args, db.argOf(change.value, change.typ))
	}
	sb.WriteString(" WHERE ")
	for i, value := range key {
		if i > 0 {
			sb.WriteString(" AND ")
		}
		n++
		sb.WriteString(db.Quote(value.column.Name) + " = " + dataTransferPlaceholder(db.driver, n, value.column.Type))
		args = append(args, db.argOf(value.value, value.typ))
	}
	sb.WriteString(" AND (")
	for i, change := range changes {
		if i > 0 {
			sb.WriteString(" OR ")
		}
		n++
		sb.WriteString("NOT (" + db.Quote(change.column.Name) + " " + dataTransferNotDistinct(db.driver) + " " + dataTransferPlaceholder(db.driver, n, change.column.Type) + ")")
		args = append(args, db.argOf(change.value, change.typ))
	}
	sb.WriteString(")")
	res, err := tx.ExecContext(ctx, sb.String(), args...)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func dataSeedTableMetadata(metadata DataSeedMetadata, name string) (DataSeedTableMetadata, bool) {
	for _, table := range metadata.Tables {
		if table.Name == name {
			return table, true
		}
	}
	return DataSeedTableMetadata{}, false
}
