package dbc

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
)

const (
	dataTransferDefaultBatch = 500
	maxDataTransferKeyTrack  = 1000000
)

// DataTransferExecOptions bounds the transaction batches of one run. A batch
// is the unit of commit: an error rolls back only the batch in progress.
type DataTransferExecOptions struct {
	BatchRows int `json:"batchRows,omitempty"`
}

// DataTransferTableProgress counts committed work only. Rows read in a batch
// that rolled back are not added to these counters; RolledBack counts them
// separately, and only when the rollback is proven.
type DataTransferTableProgress struct {
	Source     string `json:"source"`
	Target     string `json:"target"`
	Read       int64  `json:"read"`
	Inserted   int64  `json:"inserted"`
	Deleted    int64  `json:"deleted,omitempty"`
	Updated    int64  `json:"updated"`
	Unchanged  int64  `json:"unchanged"`
	Skipped    int64  `json:"skipped"`
	RolledBack int64  `json:"rolledBack,omitempty"`
}

// DataTransferRunResult reports what was committed. WriteOutcome is none,
// partial, complete or unknown; unknown means a commit or rollback could not
// be confirmed and the batch must be reconciled before running again.
type DataTransferRunResult struct {
	Tables       []DataTransferTableProgress `json:"tables"`
	WriteOutcome string                      `json:"writeOutcome"`
	Issues       []DataTransferIssue         `json:"issues,omitempty"`
}

type dataTransferExecValue struct {
	column Column
	value  any
	typ    string
}

var errDataTransferTargetChanged = errors.New("the target row changed after it was read")

// ExecuteDataTransfer re-inspects both sides, verifies the reviewed plan and
// executes its data rules in load order. Schema DDL is not executed here: a
// plan with DDL review statements is refused before any write.
func ExecuteDataTransfer(ctx context.Context, src, dst *DB, plan DataTransferPlan, opts DataTransferExecOptions, progress func(DataTransferTableProgress)) (DataTransferRunResult, error) {
	res := DataTransferRunResult{Tables: []DataTransferTableProgress{}, WriteOutcome: "none"}
	if progress == nil {
		progress = func(DataTransferTableProgress) {}
	}
	if src == nil || dst == nil {
		return res, errors.New("transfer execution requires both source and target connections")
	}
	if plan.Version != dataTransferPlanVersion {
		return res, errors.New("the transfer plan version is not supported; analyze again")
	}
	if src.driver != plan.Driver || dst.driver != plan.Driver {
		return res, fmt.Errorf("the transfer plan targets %s, but the connections are %s and %s", plan.Driver, src.driver, dst.driver)
	}
	req := DataTransferMetadataReq{SrcSchema: plan.SrcSchema, DstSchema: plan.DstSchema, Tables: make([]DataTransferTablePair, 0, len(plan.Tables))}
	for _, table := range plan.Tables {
		req.Tables = append(req.Tables, DataTransferTablePair{Source: table.Source, Target: table.Target})
	}
	metadata, err := InspectDataTransfer(ctx, src, dst, req)
	if err != nil {
		return res, fmt.Errorf("inspecting the transfer again: %w", err)
	}
	if issues := VerifyDataTransferPlan(plan, metadata); len(issues) != 0 {
		res.Issues = append(res.Issues, issues...)
		return res, errors.New("the transfer plan is stale; analyze it again")
	}
	assessment := AssessDataTransfer(metadata, plan.Options)
	if issues := dataTransferBlockers(assessment); len(issues) != 0 {
		res.Issues = append(res.Issues, issues...)
		return res, errors.New("the transfer assessment has blockers; resolve them and analyze again")
	}
	for i := range assessment.Tables {
		if len(assessment.Tables[i].DDL) != 0 {
			issue := DataTransferIssue{Code: "DDL_REVIEW_REQUIRED", Severity: "blocker", Scope: "schema", Message: "The plan contains DDL review statements; apply the reviewed schema changes separately before running the data transfer."}
			res.Issues = append(res.Issues, issue)
			return res, errors.New(issue.Message)
		}
	}
	if len(assessment.LoadOrder) != len(assessment.Tables) {
		return res, errors.New("the transfer has no complete load order; resolve the dependency issues and analyze again")
	}
	batch := opts.BatchRows
	if batch <= 0 {
		batch = dataTransferDefaultBatch
	}
	if batch > dataTransferDefaultBatch {
		batch = dataTransferDefaultBatch
	}
	res.Tables = make([]DataTransferTableProgress, len(assessment.Tables))
	for i := range assessment.Tables {
		res.Tables[i] = DataTransferTableProgress{Source: assessment.Tables[i].SourceName, Target: assessment.Tables[i].TargetName}
	}
	anyCommitted := false
	for _, index := range assessment.LoadOrder {
		table := assessment.Tables[index]
		pair := metadata.Tables[index]
		var rule DataTransferTableRule
		if len(plan.Options.Tables) == len(assessment.Tables) {
			rule = plan.Options.Tables[index]
		}
		prog, unknown, issues, err := executeDataTransferTable(ctx, src, dst, plan.Driver, plan.SrcSchema, plan.DstSchema, pair, table, plan.Options.WritePolicy, rule, batch, progress)
		res.Tables[index] = prog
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

func dataTransferBlockers(a DataTransferAssessment) []DataTransferIssue {
	var out []DataTransferIssue
	for _, issue := range a.Issues {
		if issue.Severity == "blocker" {
			out = append(out, issue)
		}
	}
	for _, table := range a.Tables {
		for _, issue := range table.Issues {
			if issue.Severity == "blocker" {
				out = append(out, issue)
			}
		}
	}
	return out
}

func executeDataTransferTable(ctx context.Context, src, dst *DB, driver, srcSchema, dstSchema string, pair DataTransferTableMetadata, table DataTransferTableAssessment, policy string, rule DataTransferTableRule, batch int, progress func(DataTransferTableProgress)) (DataTransferTableProgress, bool, []DataTransferIssue, error) {
	prog := DataTransferTableProgress{Source: pair.SourceName, Target: pair.TargetName}
	if pair.Source == nil || pair.Source.Table == nil || pair.Target == nil || pair.Target.Table == nil {
		issue := DataTransferIssue{Code: "METADATA_INCOMPLETE", Severity: "blocker", Side: "target", Scope: "inspection", Table: pair.TargetName, Message: "Source and target metadata must be complete before execution."}
		return prog, false, []DataTransferIssue{issue}, errors.New(issue.Message)
	}
	if pair.Target.Transactions == nil || pair.Target.Transactions.DML.Status != DataSupported {
		code := "CAPABILITY_UNSUPPORTED"
		if pair.Target.Transactions == nil || pair.Target.Transactions.DML.Status == DataUnknown {
			code = "METADATA_INCOMPLETE"
		}
		issue := DataTransferIssue{Code: code, Severity: "blocker", Side: "target", Scope: "transactions", Table: pair.TargetName, Message: "The target does not have a verified transactional DML boundary."}
		return prog, false, []DataTransferIssue{issue}, errors.New(issue.Message)
	}
	source, target := pair.Source.Table, pair.Target.Table
	sourceColumns := map[string]Column{}
	for _, column := range source.Columns {
		sourceColumns[column.Name] = column
	}
	targetColumns := map[string]Column{}
	for _, column := range target.Columns {
		targetColumns[column.Name] = column
	}
	mapped := map[string]DataTransferColumnMapping{}
	for _, mapping := range table.Columns {
		mapped[mapping.Target] = mapping
	}
	need := map[string]bool{}
	for _, mapping := range table.Columns {
		if mapping.Kind == "source" {
			need[mapping.Source] = true
		}
	}
	if table.MatchKey != nil {
		for _, name := range table.MatchKey.Columns {
			if mapping, ok := mapped[name]; ok && mapping.Kind == "source" {
				need[mapping.Source] = true
			}
		}
	}
	var names []string
	for _, column := range source.Columns {
		if need[column.Name] {
			names = append(names, column.Name)
		}
	}
	query := "SELECT "
	if len(names) == 0 {
		query += "1"
	} else {
		query += src.quoteAll(names)
	}
	query += " FROM " + src.qualified(srcSchema, source.Name)
	if table.FilterSQL != "" {
		query += " WHERE " + table.FilterSQL
	}
	if rule.Limit > 0 {
		if len(rule.OrderBy) == 0 {
			return prog, false, nil, errors.New("a row limit requires an explicit order")
		}
		query += " ORDER BY " + src.quoteAll(rule.OrderBy) + fmt.Sprintf(" LIMIT %d", rule.Limit)
	}
	rows, err := src.sql.QueryContext(ctx, query, table.FilterArgs...)
	if err != nil {
		return prog, false, nil, fmt.Errorf("reading %s: %w", source.Name, err)
	}
	defer rows.Close()
	sourceIndex := map[string]int{}
	for i, name := range names {
		sourceIndex[name] = i
	}
	seen := map[string]bool{}
	var tx *sql.Tx
	var local DataTransferTableProgress
	batchNo := int64(0)
	replace := policy == "replace_table"
	var localDeleted int64
	start := func() error {
		if tx != nil {
			return nil
		}
		batchNo++
		tx, err = dst.sql.BeginTx(ctx, nil)
		return err
	}
	commitIssue := func() []DataTransferIssue {
		return []DataTransferIssue{{Code: "OUTCOME_UNKNOWN", Severity: "blocker", Side: "target", Scope: "write", Table: target.Name, Batch: batchNo,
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
		prog.Deleted += localDeleted
		prog.Updated += local.Updated
		prog.Unchanged += local.Unchanged
		prog.Skipped += local.Skipped
		local, localDeleted = DataTransferTableProgress{}, 0
		progress(prog)
		return false, nil
	}
	if replace {
		if err := start(); err != nil {
			return prog, false, nil, fmt.Errorf("starting a target transaction: %w", err)
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM "+dst.qualified(dstSchema, target.Name))
		if err != nil {
			unknown := rollback()
			return prog, unknown, []DataTransferIssue{dataTransferWriteIssue(err)}, fmt.Errorf("clearing %s: %w", target.Name, err)
		}
		if n, err := res.RowsAffected(); err == nil && n > 0 {
			localDeleted = n
		}
	}
	// rolledBack records the batch's rows as failed only when the rollback
	// succeeded: an unknown rollback cannot claim they are gone.
	rolledBack := func(unknown bool) {
		if !unknown {
			prog.RolledBack += local.Read
		}
	}
	for rows.Next() {
		if err := start(); err != nil {
			return prog, false, nil, fmt.Errorf("starting a target transaction: %w", err)
		}
		values := make([]any, len(names))
		ptrs := make([]any, len(values))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if len(names) == 0 {
			var ignored any
			if err := rows.Scan(&ignored); err != nil {
				unknown := rollback()
				rolledBack(unknown)
				return prog, unknown, nil, fmt.Errorf("reading %s: %w", source.Name, err)
			}
		} else if err := rows.Scan(ptrs...); err != nil {
			unknown := rollback()
			rolledBack(unknown)
			return prog, unknown, nil, fmt.Errorf("reading %s: %w", source.Name, err)
		}
		row := make(map[string]any, len(names))
		for name, i := range sourceIndex {
			row[name] = values[i]
		}
		action, issue, err := executeDataTransferRow(ctx, dst, driver, dstSchema, target, table, mapped, sourceColumns, targetColumns, row, seen, tx, policy)
		if err != nil {
			unknown := rollback()
			rolledBack(unknown)
			if issue.Code == "" {
				issue = dataTransferWriteIssue(err)
			}
			if issue.Table == "" {
				issue.Table = target.Name
			}
			if issue.Batch == 0 {
				issue.Batch = batchNo
			}
			return prog, unknown, []DataTransferIssue{issue}, fmt.Errorf("%s: %s: %w", target.Name, issue.Code, err)
		}
		local.Read++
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
		if local.Read >= int64(batch) && !replace {
			unknown, err := commit()
			if err != nil {
				return prog, unknown, commitIssue(), fmt.Errorf("committing %s: %w", target.Name, err)
			}
		}
	}
	if err := rows.Err(); err != nil {
		unknown := rollback()
		rolledBack(unknown)
		return prog, unknown, nil, fmt.Errorf("reading %s: %w", source.Name, err)
	}
	unknown, err := commit()
	if err != nil {
		return prog, unknown, commitIssue(), fmt.Errorf("committing %s: %w", target.Name, err)
	}
	if prog.Read == 0 && prog.Inserted == 0 && prog.Updated == 0 && prog.Unchanged == 0 && prog.Skipped == 0 {
		progress(prog)
	}
	return prog, false, nil, nil
}

func executeDataTransferRow(ctx context.Context, dst *DB, driver, dstSchema string, target *TableInfo, table DataTransferTableAssessment, mapped map[string]DataTransferColumnMapping, sourceColumns, targetColumns map[string]Column, row map[string]any, seen map[string]bool, tx *sql.Tx, policy string) (string, DataTransferIssue, error) {
	insertValues := make([]dataTransferExecValue, 0, len(table.Columns))
	valuesByTarget := map[string]any{}
	for _, mapping := range table.Columns {
		column, exists := targetColumns[mapping.Target]
		if !exists {
			continue
		}
		value, typ, ok, err := dataTransferMappedValue(driver, mapping, column, row, sourceColumns)
		if err != nil {
			return "", DataTransferIssue{Code: "TYPE_CONVERSION_FAILED", Severity: "blocker", Side: "target", Scope: "mapping", Column: mapping.Target, Message: err.Error()}, err
		}
		if !ok {
			continue
		}
		insertValues = append(insertValues, dataTransferExecValue{column: column, value: value, typ: typ})
		valuesByTarget[mapping.Target] = value
	}
	if table.MatchKey == nil || policy == "insert" || policy == "replace_table" {
		return dataTransferInsertRow(ctx, dst, dstSchema, target, insertValues, tx)
	}
	var keyValues []dataTransferExecValue
	for _, name := range table.MatchKey.Columns {
		mapping, ok := mapped[name]
		if !ok || mapping.Kind != "source" {
			return "", DataTransferIssue{Code: "MATCH_KEY_INVALID", Severity: "blocker", Side: "target", Scope: "matchKey", Column: name, Message: "A match-key column must take its value from a source column."}, errors.New("match key is not executable")
		}
		column := targetColumns[name]
		value := row[mapping.Source]
		if value == nil {
			return "", DataTransferIssue{Code: "SOURCE_KEY_NULL", Severity: "blocker", Side: "source", Scope: "matchKey", Column: name, Message: "A match-key value is NULL; merge and skip require non-NULL keys."}, errors.New("match key is NULL")
		}
		keyValues = append(keyValues, dataTransferExecValue{column: column, value: value, typ: sourceColumns[mapping.Source].Type})
	}
	lookupCols := dataTransferLookupColumns(table, target)
	targetRow, count, err := dataTransferLookupRow(ctx, tx, dst, dstSchema, target, lookupCols, keyValues)
	if err != nil {
		return "", dataTransferWriteIssue(err), err
	}
	if count > 1 {
		return "", DataTransferIssue{Code: "MATCH_KEY_INVALID", Severity: "blocker", Side: "target", Scope: "matchKey", Message: "The target returned more than one row for the match key; the target constraint does not enforce it."}, errors.New("match key is not unique in the target")
	}
	if count == 0 {
		if !table.MatchKey.SourceUnique {
			canonical := dataTransferKeyString(dataTransferValues(keyValues))
			if seen[canonical] {
				return "", DataTransferIssue{Code: "SOURCE_KEY_DUPLICATE", Severity: "blocker", Side: "source", Scope: "matchKey", Message: "Two source rows resolve to the same match key; no row was chosen."}, errors.New("source key repeats")
			}
			if len(seen) >= maxDataTransferKeyTrack {
				return "", DataTransferIssue{Code: "LIMIT_EXCEEDED", Severity: "blocker", Side: "source", Scope: "matchKey", Message: fmt.Sprintf("The source key set exceeded %d rows; narrow the filter or use a verified unique key.", maxDataTransferKeyTrack)}, errors.New("source key tracking limit exceeded")
			}
			seen[canonical] = true
		}
		for _, key := range table.SecondaryKeys {
			for _, name := range key.Columns {
				if _, ok := valuesByTarget[name]; !ok {
					return "", DataTransferIssue{Code: "CAPABILITY_UNSUPPORTED", Severity: "blocker", Side: "target", Scope: "unique", Column: name, Message: "A secondary unique key column is not written; its database default cannot be checked before insert."}, errors.New("secondary unique key value is unavailable")
				}
			}
		}
		conflict, index, err := dataTransferSecondaryConflict(ctx, tx, dst, driver, dstSchema, target, table.SecondaryKeys, keyValues, nil, valuesByTarget)
		if err != nil {
			return "", dataTransferWriteIssue(err), err
		}
		if conflict {
			return "", DataTransferIssue{Code: "SECONDARY_UNIQUE_CONFLICT", Severity: "blocker", Side: "target", Scope: "unique", Constraint: index, Message: fmt.Sprintf("A new row would collide with unique key %s on a different target row; no row was written.", index)}, errors.New("secondary unique key conflict")
		}
		return dataTransferInsertRow(ctx, dst, dstSchema, target, insertValues, tx)
	}
	if !table.MatchKey.SourceUnique {
		canonical := dataTransferKeyString(dataTransferValuesFromRow(targetRow, table.MatchKey.Columns))
		if seen[canonical] {
			return "", DataTransferIssue{Code: "SOURCE_KEY_DUPLICATE", Severity: "blocker", Side: "source", Scope: "matchKey", Message: "Two source rows resolve to the same match key; no row was chosen."}, errors.New("source key repeats")
		}
		if len(seen) >= maxDataTransferKeyTrack {
			return "", DataTransferIssue{Code: "LIMIT_EXCEEDED", Severity: "blocker", Side: "source", Scope: "matchKey", Message: fmt.Sprintf("The source key set exceeded %d rows; narrow the filter or use a verified unique key.", maxDataTransferKeyTrack)}, errors.New("source key tracking limit exceeded")
		}
		seen[canonical] = true
	}
	switch policy {
	case "insert_skip_existing":
		return "skipped", DataTransferIssue{}, nil
	case "merge":
		nullPolicy := table.NullPolicy
		if nullPolicy == "" {
			nullPolicy = "preserve_target"
		}
		var changes []dataTransferExecValue
		changedValues := map[string]any{}
		for _, name := range table.UpdateColumns {
			mapping := mapped[name]
			column := targetColumns[name]
			value, typ, ok, err := dataTransferMappedValue(driver, mapping, column, row, sourceColumns)
			if err != nil {
				return "", DataTransferIssue{Code: "TYPE_CONVERSION_FAILED", Severity: "blocker", Side: "target", Scope: "mapping", Column: name, Message: err.Error()}, err
			}
			if !ok {
				continue
			}
			current := targetRow[name]
			if value == nil && nullPolicy == "preserve_target" && current != nil {
				continue
			}
			if dataTransferValuesEqual(value, current) {
				continue
			}
			changes = append(changes, dataTransferExecValue{column: column, value: value, typ: typ})
			changedValues[name] = value
		}
		if len(changes) == 0 {
			return "unchanged", DataTransferIssue{}, nil
		}
		conflict, index, err := dataTransferSecondaryConflict(ctx, tx, dst, driver, dstSchema, target, table.SecondaryKeys, keyValues, targetRow, changedValues)
		if err != nil {
			return "", dataTransferWriteIssue(err), err
		}
		if conflict {
			return "", DataTransferIssue{Code: "SECONDARY_UNIQUE_CONFLICT", Severity: "blocker", Side: "target", Scope: "unique", Constraint: index, Message: fmt.Sprintf("The update would collide with unique key %s on a different target row; no row was written.", index)}, errors.New("secondary unique key conflict")
		}
		if err := dataTransferUpdateRow(ctx, tx, dst, dstSchema, target, changes, keyValues, targetRow); err != nil {
			if errors.Is(err, errDataTransferTargetChanged) {
				return "", DataTransferIssue{Code: "TARGET_CHANGED", Severity: "blocker", Side: "target", Scope: "write", Message: "The target row changed after it was read; the batch was rolled back."}, err
			}
			return "", dataTransferWriteIssue(err), err
		}
		return "updated", DataTransferIssue{}, nil
	default:
		return "", DataTransferIssue{Code: "INVALID_TRANSFER_CONFIG", Severity: "blocker", Scope: "write", Message: "The data policy is not executable."}, errors.New("unknown data policy")
	}
}

func dataTransferMappedValue(driver string, mapping DataTransferColumnMapping, column Column, row map[string]any, sourceColumns map[string]Column) (any, string, bool, error) {
	switch mapping.Kind {
	case "source":
		source, exists := sourceColumns[mapping.Source]
		if !exists {
			return nil, "", false, fmt.Errorf("source column %s is unavailable", mapping.Source)
		}
		return row[mapping.Source], source.Type, true, nil
	case "constant":
		if mapping.Constant == nil {
			return nil, "", false, errors.New("a constant mapping has no typed value")
		}
		if mapping.Constant.Value == nil {
			return nil, column.Type, true, nil
		}
		value, code, message := dataTransferLiteralValue(driver, mapping.Constant.Type, *mapping.Constant.Value)
		if code != "" {
			return nil, "", false, fmt.Errorf("%s: %s", code, message)
		}
		return value, column.Type, true, nil
	default:
		return nil, "", false, nil
	}
}

func dataTransferLookupColumns(table DataTransferTableAssessment, target *TableInfo) []string {
	need := map[string]bool{}
	if table.MatchKey != nil {
		for _, name := range table.MatchKey.Columns {
			need[name] = true
		}
	}
	for _, name := range table.UpdateColumns {
		need[name] = true
	}
	for _, key := range table.SecondaryKeys {
		for _, name := range key.Columns {
			need[name] = true
		}
	}
	var out []string
	for _, column := range target.Columns {
		if need[column.Name] {
			out = append(out, column.Name)
		}
	}
	return out
}

func dataTransferLookupRow(ctx context.Context, tx *sql.Tx, dst *DB, schema string, target *TableInfo, columns []string, key []dataTransferExecValue) (map[string]any, int, error) {
	if len(columns) == 0 || len(key) == 0 {
		return nil, 0, nil
	}
	var sb strings.Builder
	sb.WriteString("SELECT " + dst.quoteAll(columns) + " FROM " + dst.qualified(schema, target.Name) + " WHERE ")
	args := make([]any, 0, len(key))
	for i, value := range key {
		if i > 0 {
			sb.WriteString(" AND ")
		}
		sb.WriteString(dst.Quote(value.column.Name) + " = " + dataTransferPlaceholder(dst.driver, i+1, value.column.Type))
		args = append(args, dst.argOf(value.value, value.typ))
	}
	sb.WriteString(" LIMIT 2")
	rows, err := tx.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var found map[string]any
	count := 0
	for rows.Next() {
		values := make([]any, len(columns))
		ptrs := make([]any, len(values))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, 0, err
		}
		count++
		if count == 1 {
			found = make(map[string]any, len(columns))
			for i, name := range columns {
				found[name] = values[i]
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return found, count, nil
}

func dataTransferSecondaryConflict(ctx context.Context, tx *sql.Tx, dst *DB, driver, schema string, target *TableInfo, keys []DataTransferUniqueKey, match []dataTransferExecValue, current, replacement map[string]any) (bool, string, error) {
	matchValues := dataTransferValues(match)
	matchColumns := dataTransferMatchColumns(match)
	for _, key := range keys {
		values := make([]any, 0, len(key.Columns))
		types := make([]string, 0, len(key.Columns))
		skip := false
		for _, name := range key.Columns {
			var value any
			var ok bool
			if replacement != nil {
				value, ok = replacement[name]
			}
			if !ok && current != nil {
				value, ok = current[name]
			}
			if !ok {
				return false, key.Index, fmt.Errorf("unique key %s needs column %s, whose value is not available", key.Index, name)
			}
			column, exists := dataTransferTargetColumn(target, name)
			if !exists {
				return false, key.Index, fmt.Errorf("unique key %s names unknown column %s", key.Index, name)
			}
			if value == nil {
				skip = true
				break
			}
			values = append(values, value)
			types = append(types, column.Type)
		}
		if skip {
			continue
		}
		var sb strings.Builder
		sb.WriteString("SELECT " + dst.quoteAll(matchColumns) + " FROM " + dst.qualified(schema, target.Name) + " WHERE ")
		args := make([]any, 0, len(values))
		for i, name := range key.Columns {
			if i > 0 {
				sb.WriteString(" AND ")
			}
			sb.WriteString(dst.Quote(name) + " = " + dataTransferPlaceholder(driver, i+1, types[i]))
			args = append(args, dst.argOf(values[i], types[i]))
		}
		sb.WriteString(" LIMIT 2")
		rows, err := tx.QueryContext(ctx, sb.String(), args...)
		if err != nil {
			return false, key.Index, err
		}
		count := 0
		for rows.Next() {
			rowValues := make([]any, len(match))
			ptrs := make([]any, len(rowValues))
			for i := range rowValues {
				ptrs[i] = &rowValues[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return false, key.Index, err
			}
			count++
			if current == nil || !dataTransferSameKey(rowValues, matchValues) {
				rows.Close()
				return true, key.Index, nil
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return false, key.Index, err
		}
		rows.Close()
		if count > 1 {
			return true, key.Index, nil
		}
	}
	return false, "", nil
}

func dataTransferInsertRow(ctx context.Context, dst *DB, schema string, target *TableInfo, values []dataTransferExecValue, tx *sql.Tx) (string, DataTransferIssue, error) {
	query, args := dataTransferInsertSQL(dst, schema, target, values)
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return "", dataTransferWriteIssue(err), err
	}
	return "inserted", DataTransferIssue{}, nil
}

func dataTransferUpdateRow(ctx context.Context, tx *sql.Tx, dst *DB, schema string, target *TableInfo, changes, key []dataTransferExecValue, current map[string]any) error {
	query, args := dataTransferUpdateSQL(dst, schema, target, changes, key, current)
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errDataTransferTargetChanged
	}
	return nil
}

func dataTransferInsertSQL(dst *DB, schema string, target *TableInfo, values []dataTransferExecValue) (string, []any) {
	if len(values) == 0 {
		if dst.driver == MySQL {
			return "INSERT INTO " + dst.qualified(schema, target.Name) + " () VALUES ()", nil
		}
		return "INSERT INTO " + dst.qualified(schema, target.Name) + " DEFAULT VALUES", nil
	}
	var sb strings.Builder
	sb.WriteString("INSERT INTO " + dst.qualified(schema, target.Name) + " (")
	for i, value := range values {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(dst.Quote(value.column.Name))
	}
	sb.WriteString(") VALUES (")
	args := make([]any, 0, len(values))
	for i, value := range values {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(dataTransferPlaceholder(dst.driver, i+1, value.column.Type))
		args = append(args, dst.argOf(value.value, value.typ))
	}
	sb.WriteString(")")
	return sb.String(), args
}

func dataTransferUpdateSQL(dst *DB, schema string, target *TableInfo, changes, key []dataTransferExecValue, current map[string]any) (string, []any) {
	var sb strings.Builder
	args := make([]any, 0, len(changes)*2+len(key))
	n := 0
	sb.WriteString("UPDATE " + dst.qualified(schema, target.Name) + " SET ")
	for i, change := range changes {
		if i > 0 {
			sb.WriteString(", ")
		}
		n++
		sb.WriteString(dst.Quote(change.column.Name) + " = " + dataTransferPlaceholder(dst.driver, n, change.column.Type))
		args = append(args, dst.argOf(change.value, change.typ))
	}
	sb.WriteString(" WHERE ")
	for i, value := range key {
		if i > 0 {
			sb.WriteString(" AND ")
		}
		n++
		sb.WriteString(dst.Quote(value.column.Name) + " = " + dataTransferPlaceholder(dst.driver, n, value.column.Type))
		args = append(args, dst.argOf(value.value, value.typ))
	}
	for _, change := range changes {
		n++
		sb.WriteString(" AND " + dst.Quote(change.column.Name) + " " + dataTransferNotDistinct(dst.driver) + " " + dataTransferPlaceholder(dst.driver, n, change.column.Type))
		args = append(args, dst.argOf(current[change.column.Name], change.column.Type))
	}
	return sb.String(), args
}

func dataTransferPlaceholder(driver string, n int, typ string) string {
	if driver == Postgres {
		return fmt.Sprintf("$%d::text::%s", n, typ)
	}
	return "?"
}

func dataTransferNotDistinct(driver string) string {
	switch driver {
	case MySQL:
		return "<=>"
	case SQLite:
		return "IS"
	default:
		return "IS NOT DISTINCT FROM"
	}
}

func dataTransferTargetColumn(target *TableInfo, name string) (Column, bool) {
	for _, column := range target.Columns {
		if column.Name == name {
			return column, true
		}
	}
	return Column{}, false
}

func dataTransferMatchColumns(values []dataTransferExecValue) []string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = value.column.Name
	}
	return out
}

func dataTransferValues(values []dataTransferExecValue) []any {
	out := make([]any, len(values))
	for i, value := range values {
		out[i] = value.value
	}
	return out
}

func dataTransferValuesFromRow(row map[string]any, columns []string) []any {
	out := make([]any, len(columns))
	for i, name := range columns {
		out[i] = row[name]
	}
	return out
}

func dataTransferSameKey(a, b []any) bool {
	return dataTransferKeyString(a) == dataTransferKeyString(b)
}

func dataTransferKeyString(values []any) string {
	var sb strings.Builder
	for _, value := range values {
		sb.WriteString(dataTransferValueString(value))
		sb.WriteByte(0)
	}
	return sb.String()
}

func dataTransferValueString(value any) string {
	if value == nil {
		return "\x00"
	}
	switch x := value.(type) {
	case []byte:
		return "b:" + string(x)
	case string:
		return "s:" + x
	case time.Time:
		return "t:" + x.UTC().Format(time.RFC3339Nano)
	default:
		return fmt.Sprintf("%T:%v", value, value)
	}
}

func dataTransferValuesEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if x, ok := a.([]byte); ok {
		a = string(x)
	}
	if x, ok := b.([]byte); ok {
		b = string(x)
	}
	if x, ok := a.(time.Time); ok {
		y, ok := b.(time.Time)
		return ok && x.Equal(y)
	}
	return reflect.DeepEqual(a, b)
}

func dataTransferSameColumnSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]bool{}
	for _, name := range a {
		seen[name] = true
	}
	for _, name := range b {
		if !seen[name] {
			return false
		}
	}
	return true
}

func dataTransferWriteIssue(err error) DataTransferIssue {
	text := strings.ToLower(err.Error())
	code := "WRITE_FAILED"
	message := "The target rejected the row; the batch was rolled back."
	switch {
	case strings.Contains(text, "foreign key"):
		code, message = "FK_DEPENDENCY_MISSING", "A referenced row is missing or a foreign key rejects the write; the batch was rolled back."
	case strings.Contains(text, "unique") || strings.Contains(text, "duplicate"):
		code, message = "SECONDARY_UNIQUE_CONFLICT", "A unique key other than the match key rejected the row; the batch was rolled back."
	case strings.Contains(text, "not null") || strings.Contains(text, "not-null") || strings.Contains(text, "cannot be null"):
		code, message = "COLUMN_REQUIRED", "A required column was NULL; the batch was rolled back."
	case strings.Contains(text, "check constraint") || strings.Contains(text, "check failed"):
		code, message = "CONSTRAINT_FAILED", "A CHECK constraint rejected the row; the batch was rolled back."
	}
	return DataTransferIssue{Code: code, Severity: "blocker", Side: "target", Scope: "write", Message: message}
}
