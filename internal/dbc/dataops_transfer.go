package dbc

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	dataTransferMetadataVersion   = 1
	dataTransferPlanVersion       = 1
	maxDataTransferMetadataTables = 100
	maxDataTransferFilterDepth    = 16
	maxDataTransferFilterNodes    = 100
	maxDataTransferFilterValues   = 1000
)

type DataTransferTablePair struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

// DataTransferMetadataReq requires an explicit selection. An empty selection
// must never expand to every source table as a side effect of analysis.
type DataTransferMetadataReq struct {
	SrcSchema string                  `json:"srcSchema"`
	DstSchema string                  `json:"dstSchema"`
	Tables    []DataTransferTablePair `json:"tables"`
}

type DataTransferTableMetadata struct {
	SourceName        string         `json:"sourceName"`
	TargetName        string         `json:"targetName"`
	Source            *DataTableInfo `json:"source,omitempty"`
	Target            *DataTableInfo `json:"target,omitempty"`
	// TargetMissing records confirmed catalog absence, not an inspection failure.
	TargetMissing     bool           `json:"targetMissing,omitempty"`
	SourceFingerprint string         `json:"sourceFingerprint,omitempty"`
	TargetFingerprint string         `json:"targetFingerprint,omitempty"`
}

// DataTransferMetadata contains independently observed catalog metadata.
// Fingerprints cover observed schema facts only; unknown capabilities remain
// unknown. Identity and execution privileges require separate validation.
// This collection is neither a shared database snapshot nor an executable plan.
type DataTransferMetadata struct {
	Version   int                         `json:"version"`
	Driver    string                      `json:"driver"`
	SrcSchema string                      `json:"srcSchema"`
	DstSchema string                      `json:"dstSchema"`
	Tables    []DataTransferTableMetadata `json:"tables"`
}

// InspectDataTransfer is the metadata phase of transfer analysis. It reads only
// catalogs and performs no row reads, DDL or DML. On error the returned metadata
// may be partial and must not be treated as a completed analysis.
func InspectDataTransfer(ctx context.Context, src, dst *DB, req DataTransferMetadataReq) (DataTransferMetadata, error) {
	out := DataTransferMetadata{Version: dataTransferMetadataVersion, Tables: []DataTransferTableMetadata{}}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if src == nil || dst == nil {
		return out, fmt.Errorf("transfer metadata requires both source and target connections")
	}
	out.Driver = src.driver
	if src.driver != dst.driver {
		return out, fmt.Errorf("transfer metadata requires the same engine, got %s and %s", src.driver, dst.driver)
	}
	switch src.driver {
	case Postgres, MySQL, SQLite:
	default:
		return out, fmt.Errorf("transfer metadata for %s is not supported", src.driver)
	}
	if src.driver == SQLite {
		if req.SrcSchema == "" {
			req.SrcSchema = "main"
		}
		if req.DstSchema == "" {
			req.DstSchema = "main"
		}
	}
	if req.SrcSchema == "" || req.DstSchema == "" {
		return out, fmt.Errorf("transfer metadata requires explicit source and target schemas")
	}
	out.SrcSchema, out.DstSchema = req.SrcSchema, req.DstSchema
	if len(req.Tables) == 0 {
		return out, fmt.Errorf("select at least one source and target table")
	}
	if len(req.Tables) > maxDataTransferMetadataTables {
		return out, fmt.Errorf("transfer metadata is limited to %d table pairs per call", maxDataTransferMetadataTables)
	}
	targets := make(map[string]bool, len(req.Tables))
	for _, pair := range req.Tables {
		if pair.Source == "" || pair.Target == "" {
			return out, fmt.Errorf("each transfer table pair requires source and target names")
		}
		if targets[pair.Target] {
			return out, fmt.Errorf("target table %q is selected more than once", pair.Target)
		}
		targets[pair.Target] = true
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for _, pair := range req.Tables {
		out.Tables = append(out.Tables, DataTransferTableMetadata{SourceName: pair.Source, TargetName: pair.Target})
		current := &out.Tables[len(out.Tables)-1]
		source, err := src.InspectDataTable(ctx, req.SrcSchema, pair.Source)
		if err != nil {
			return out, fmt.Errorf("inspect source %s.%s: %w", req.SrcSchema, pair.Source, err)
		}
		current.Source = &source
		current.SourceFingerprint, err = dataMetadataFingerprint(src.driver, source)
		if err != nil {
			return out, fmt.Errorf("fingerprint source %s.%s: %w", req.SrcSchema, pair.Source, err)
		}
		targetName, missing, err := dst.dataTransferTargetName(ctx, req.DstSchema, pair.Target)
		if err != nil {
			return out, fmt.Errorf("inspect target %s.%s: %w", req.DstSchema, pair.Target, err)
		}
		if missing {
			current.TargetMissing = true
			current.TargetFingerprint, err = dataMissingTargetFingerprint(dst.driver, req.DstSchema, pair.Target)
			if err != nil {
				return out, fmt.Errorf("fingerprint missing target %s.%s: %w", req.DstSchema, pair.Target, err)
			}
			continue
		}
		target, err := dst.InspectDataTable(ctx, req.DstSchema, targetName)
		if err != nil {
			return out, fmt.Errorf("inspect target %s.%s: %w", req.DstSchema, pair.Target, err)
		}
		current.Target = &target
		current.TargetFingerprint, err = dataMetadataFingerprint(dst.driver, target)
		if err != nil {
			return out, fmt.Errorf("fingerprint target %s.%s: %w", req.DstSchema, pair.Target, err)
		}
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	return out, nil
}

// dataTransferTargetName checks only catalogs whose object inventories are not
// filtered by table grants. Absence is an observation to revalidate before DDL.
// Other engines and connection-local SQLite schemas retain normal inspection.
func (d *DB) dataTransferTargetName(ctx context.Context, schema, name string) (string, bool, error) {
	switch d.driver {
	case Postgres:
		rows, err := d.maps(ctx, `SELECT n.nspname AS schema_name, c.relname AS object_name
			FROM pg_catalog.pg_namespace n LEFT JOIN pg_catalog.pg_class c
				ON c.relnamespace = n.oid AND c.relname = $2
			WHERE n.nspname = $1`, schema, name)
		if err != nil {
			return name, false, err
		}
		if len(rows) != 1 {
			return name, false, fmt.Errorf("target schema %q is unavailable", schema)
		}
		if rows[0]["object_name"] == nil {
			return name, true, nil
		}
		return str(rows[0]["object_name"]), false, nil
	case SQLite:
		if schema != "main" {
			return name, false, nil
		}
		rows, err := d.maps(ctx, `SELECT name AS object_name FROM "main".sqlite_master
			WHERE type IN ('table', 'view', 'index') AND name = ? COLLATE NOCASE`, name)
		if err != nil {
			return name, false, err
		}
		if len(rows) == 0 {
			return name, true, nil
		}
		return str(rows[0]["object_name"]), false, nil
	default:
		return name, false, nil
	}
}

func dataMissingTargetFingerprint(driver, schema, name string) (string, error) {
	encoded, err := json.Marshal(struct {
		Version int    `json:"version"`
		Driver  string `json:"driver"`
		Schema  string `json:"schema"`
		Name    string `json:"name"`
		Missing bool   `json:"missing"`
	}{dataTransferMetadataVersion, driver, schema, name, true})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(encoded)), nil
}

type DataTransferOptions struct {
	SchemaPolicy string `json:"schemaPolicy"`
	WritePolicy  string `json:"writePolicy"`
	// Tables holds one rule per selected pair, in selection order. It is
	// either empty (exact-name mapping everywhere) or as long as the selection.
	Tables []DataTransferTableRule `json:"tables,omitempty"`
}

// DataTransferTableRule overrides the exact-name mapping of one table pair.
// Target columns without a rule keep the same-name source column.
type DataTransferTableRule struct {
	Columns []DataTransferColumnMapping `json:"columns,omitempty"`
	// ExcludeSources lists source columns deliberately left unwritten.
	ExcludeSources []string `json:"excludeSources,omitempty"`
	// MatchKey names target columns for insert_skip_existing and merge; empty
	// uses the target primary key.
	MatchKey []string `json:"matchKey,omitempty"`
	// UpdateColumns names target columns merge may update. Empty updates every
	// mapped source or constant column except match-key and generated columns.
	UpdateColumns []string `json:"updateColumns,omitempty"`
	// NullPolicy is preserve_target (default) or overwrite for merge updates.
	NullPolicy string `json:"nullPolicy,omitempty"`
	// Filter restricts the source rows read for this table. Nil reads every row.
	Filter *DataTransferFilter `json:"filter,omitempty"`
	// Limit caps the rows read; zero means no limit. A limit requires OrderBy.
	Limit int `json:"limit,omitempty"`
	// OrderBy names source columns whose unique key makes a limited read
	// reproducible. It is rejected without Limit.
	OrderBy []string `json:"orderBy,omitempty"`
}

// DataTransferColumnMapping gives a target column exactly one value source.
// Kind is source, constant, default or omit; assessments also report
// generated for target columns the database computes.
type DataTransferColumnMapping struct {
	Target   string                `json:"target"`
	Kind     string                `json:"kind"`
	Source   string                `json:"source,omitempty"`
	Constant *DataTransferConstant `json:"constant,omitempty"`
}

// DataTransferConstant is a typed literal. Type must equal the target column
// type; a nil Value is NULL and an empty string is not NULL.
type DataTransferConstant struct {
	Type  string  `json:"type"`
	Value *string `json:"value"`
}

// DataTransferFilter is a structured R1 row filter. Groups use op and/or with
// children; leaves name one source column. Values are typed constants bound at
// execution time; no SQL text is accepted.
type DataTransferFilter struct {
	Op       string                 `json:"op"`
	Column   string                 `json:"column,omitempty"`
	Value    *DataTransferConstant  `json:"value,omitempty"`
	Values   []DataTransferConstant `json:"values,omitempty"`
	From     *DataTransferConstant  `json:"from,omitempty"`
	To       *DataTransferConstant  `json:"to,omitempty"`
	Children []DataTransferFilter   `json:"children,omitempty"`
}

// DataTransferMatchKey is the verified target key insert_skip_existing uses.
// SourceUnique is true only when a source constraint with the same collations
// proves the key cannot repeat in source rows; otherwise duplicates and NULLs
// must be checked while reading rows.
type DataTransferMatchKey struct {
	Columns      []string `json:"columns"`
	Index        string   `json:"index"`
	SourceUnique bool     `json:"sourceUnique"`
}

// DataTransferUniqueKey is a target unique key that merge and skip must check
// in addition to the match key. Index names the constraint or index for the
// conflict report; Columns are plain target columns.
type DataTransferUniqueKey struct {
	Index   string   `json:"index"`
	Columns []string `json:"columns"`
}

type DataTransferIssue struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Side     string `json:"side,omitempty"`
	Scope    string `json:"scope,omitempty"`
	// Table, Constraint and Batch are filled when the executor knows them, so
	// the run's report names where a row failed instead of only what happened.
	Table      string `json:"table,omitempty"`
	Column     string `json:"column,omitempty"`
	Constraint string `json:"constraint,omitempty"`
	Batch      int64  `json:"batch,omitempty"`
	Message    string `json:"message"`
}

type DataTransferTableAssessment struct {
	SourceName     string              `json:"sourceName"`
	TargetName     string              `json:"targetName"`
	State          string              `json:"state"`
	MissingColumns []string            `json:"missingColumns"`
	ExtraColumns   []string            `json:"extraColumns"`
	// Columns is the effective mapping, one entry per target column.
	Columns      []DataTransferColumnMapping `json:"columns"`
	MatchKey     *DataTransferMatchKey       `json:"matchKey,omitempty"`
	// UpdateColumns is the effective merge update set; empty for other policies.
	UpdateColumns []string `json:"updateColumns,omitempty"`
	// NullPolicy is the effective merge update null policy.
	NullPolicy string `json:"nullPolicy,omitempty"`
	// SecondaryKeys are target unique keys merge and skip must compare in
	// addition to the match key.
	SecondaryKeys []DataTransferUniqueKey `json:"secondaryKeys,omitempty"`
	// FilterSQL is the parameterized WHERE clause for the rule's filter.
	// Values are bound in FilterArgs and never interpolated into the text.
	FilterSQL    string `json:"filterSQL,omitempty"`
	FilterArgs   []any  `json:"filterArgs,omitempty"`
	Dependencies []int  `json:"dependencies"`
	// DDL contains review suggestions only, not an executable migration plan.
	DDL    []Stmt              `json:"ddl"`
	Issues []DataTransferIssue `json:"issues"`
}

// LoadOrder and Dependencies index Tables in the original selection order.
// This assessment covers observed structure and declared target FK dependencies.
// Mapping, row validation, identity, execution permissions and plan binding are
// separate phases; this diagnostic result never grants a ready-to-run state.
type DataTransferAssessment struct {
	Options   DataTransferOptions           `json:"options"`
	Tables    []DataTransferTableAssessment `json:"tables"`
	LoadOrder []int                         `json:"loadOrder"`
	Issues    []DataTransferIssue           `json:"issues"`
}

// DataTransferPlan binds an assessment to the metadata it was derived from.
// It is a review artifact, not a permission to write: execution must inspect
// again and verify these fingerprints first.
type DataTransferPlan struct {
	Version         int                     `json:"version"`
	MetadataVersion int                     `json:"metadataVersion"`
	Driver          string                  `json:"driver"`
	SrcSchema       string                  `json:"srcSchema"`
	DstSchema       string                  `json:"dstSchema"`
	Options         DataTransferOptions     `json:"options"`
	Tables          []DataTransferPlanTable `json:"tables"`
	Digest          string                  `json:"digest"`
}

// DataTransferPlanTable records the observed schema fingerprints a plan binds.
type DataTransferPlanTable struct {
	Source            string `json:"source"`
	Target            string `json:"target"`
	SourceFingerprint string `json:"sourceFingerprint"`
	TargetFingerprint string `json:"targetFingerprint"`
}

// AssessDataTransfer consumes backend-collected metadata without querying or
// modifying either database. A load order is returned only when the complete
// declared target dependency graph is available and acyclic.
func AssessDataTransfer(metadata DataTransferMetadata, options DataTransferOptions) DataTransferAssessment {
	if options.SchemaPolicy == "" {
		options.SchemaPolicy = "existing_only"
	}
	if options.WritePolicy == "" {
		options.WritePolicy = "insert"
	}
	out := DataTransferAssessment{
		Options: options, Tables: []DataTransferTableAssessment{},
		LoadOrder: []int{}, Issues: []DataTransferIssue{},
	}
	block := func(code, message string) {
		out.Issues = append(out.Issues, DataTransferIssue{Code: code, Severity: "blocker", Scope: "analysis", Message: message})
	}
	if metadata.Version != dataTransferMetadataVersion {
		block("CAPABILITY_UNSUPPORTED", "The transfer metadata version is not supported; inspect again.")
		return out
	}
	switch metadata.Driver {
	case Postgres, MySQL, SQLite:
	default:
		block("CAPABILITY_UNSUPPORTED", "Transfer assessment requires a supported relational engine.")
		return out
	}
	if len(metadata.Tables) == 0 {
		block("INVALID_TRANSFER_CONFIG", "Select at least one table pair.")
		return out
	}
	if len(metadata.Tables) > maxDataTransferMetadataTables {
		block("LIMIT_EXCEEDED", "The table selection exceeds the metadata analysis limit.")
		return out
	}
	switch options.SchemaPolicy {
	case "existing_only", "create_missing", "add_missing_columns":
	default:
		block("INVALID_TRANSFER_CONFIG", "The schema policy is not recognized.")
		return out
	}
	switch options.WritePolicy {
	case "insert", "insert_skip_existing", "merge", "replace_table":
	default:
		block("INVALID_TRANSFER_CONFIG", "The data policy is not recognized.")
		return out
	}
	if len(options.Tables) != 0 && len(options.Tables) != len(metadata.Tables) {
		block("INVALID_TRANSFER_CONFIG", "Table rules must match the selected table pairs one to one.")
		return out
	}

	out.Tables = make([]DataTransferTableAssessment, len(metadata.Tables))
	byTarget := map[string]int{}
	keys := []string{}
	edges := map[string][]string{}
	dependenciesComplete := true
	for i, pair := range metadata.Tables {
		t := &out.Tables[i]
		*t = DataTransferTableAssessment{
			SourceName: pair.SourceName, TargetName: pair.TargetName, State: "needs_input",
			MissingColumns: []string{}, ExtraColumns: []string{}, Columns: []DataTransferColumnMapping{},
			Dependencies: []int{}, DDL: []Stmt{}, Issues: []DataTransferIssue{},
		}
		var rule DataTransferTableRule
		if len(options.Tables) != 0 {
			rule = options.Tables[i]
		}
		if pair.TargetMissing && pair.Target != nil {
			t.block("METADATA_INCOMPLETE", "target", "inspection", "", "Target absence conflicts with the supplied table metadata; inspect again.")
		}
		for _, side := range []struct {
			name string
			info *DataTableInfo
		}{{"source", pair.Source}, {"target", pair.Target}} {
			if side.name == "target" && pair.TargetMissing && pair.Target == nil && pair.TargetFingerprint != "" {
				if options.SchemaPolicy == "existing_only" {
					t.block("TARGET_TABLE_MISSING", "target", "inspection", "", "The target table was absent during inspection; existing_only requires an existing table.")
				} else if len(rule.Columns) != 0 || len(rule.ExcludeSources) != 0 || len(rule.MatchKey) != 0 || options.WritePolicy == "insert_skip_existing" || options.WritePolicy == "merge" {
					t.block("CAPABILITY_UNSUPPORTED", "target", "mapping", "", "Column mappings, exclusions and match keys require an existing target table; create the table first, then analyze again.")
				} else {
					ddl, capability := dataTransferCreateTable(metadata.Driver, pair.Source, metadata.DstSchema, pair.TargetName)
					if capability.Status != DataSupported {
						t.block(capability.Code, "target", "schema", "", capability.Reason)
					} else {
						t.DDL = append(t.DDL, ddl...)
						t.Issues = append(t.Issues, DataTransferIssue{Code: "DDL_REVIEW_REQUIRED", Severity: "warning", Side: "target", Scope: "schema", Message: "Review the proposed table creation before preparing an executable plan. Ownership, grants, target defaults and execution privileges require separate validation."})
						if len(pair.Source.Table.Indexes) != 0 {
							t.Issues = append(t.Issues, DataTransferIssue{Code: "TARGET_CONSTRAINT_NAMES", Severity: "warning", Side: "target", Scope: "indexes", Message: "The target database generates names for recreated keys and indexes; source names are not copied."})
						}
					}
				}
				if pair.Source != nil && pair.Source.Table != nil {
					assessDataTransferFilter(t, metadata.Driver, *pair.Source, rule.Filter)
					assessDataTransferRowLimit(t, metadata.Driver, *pair.Source, rule)
				}
				continue
			}
			if side.info == nil || side.info.Table == nil {
				t.block("METADATA_INCOMPLETE", side.name, "inspection", "", "Table metadata is unavailable; existence and visibility must be verified before planning.")
				continue
			}
			t.require(side.name, "inspection", side.info.Capabilities.Inspection)
			t.require(side.name, "metadataVisibility", side.info.Capabilities.MetadataVisibility)
			t.require(side.name, "columns", side.info.Capabilities.Columns)
			if side.info.Table.Kind != "table" {
				t.block("CAPABILITY_UNSUPPORTED", side.name, "inspection", "", "Transfer requires an ordinary supported table.")
			}
		}
		if pair.Source != nil && pair.Source.Table != nil && pair.Target != nil && pair.Target.Table != nil {
			same, identity := dataTransferSameObject(*pair.Source, *pair.Target)
			switch {
			case same != nil && *same:
				t.block("SOURCE_TARGET_OVERLAP", "target", "identity", "", "The source and target resolve to the same table object; copying a table into itself is blocked.")
			case same == nil:
				// Distinct names are not evidence of distinct objects; report the
				// limited identity instead of treating it as verified.
				t.Issues = append(t.Issues, DataTransferIssue{Code: "METADATA_INCOMPLETE", Severity: "warning", Side: "target", Scope: "identity", Message: identity.Reason})
			}
			assessDataTransferColumns(t, metadata.Driver, *pair.Source, *pair.Target, options.SchemaPolicy, rule)
			assessDataTransferFilter(t, metadata.Driver, *pair.Source, rule.Filter)
			assessDataTransferRowLimit(t, metadata.Driver, *pair.Source, rule)
			if options.WritePolicy == "insert_skip_existing" || options.WritePolicy == "merge" {
				assessDataTransferMatchKey(t, metadata.Driver, *pair.Source, *pair.Target, rule.MatchKey)
				assessDataTransferConflicts(t, metadata.Driver, *pair.Source, *pair.Target, options.WritePolicy, rule)
			} else if len(rule.MatchKey) != 0 {
				t.block("INVALID_TRANSFER_CONFIG", "target", "matchKey", "", "A match key applies only to the insert_skip_existing or merge data policy.")
			}
		}
		if pair.Target == nil || pair.Target.Table == nil || pair.Target.Table.Kind != "table" {
			dependenciesComplete = false
			continue
		}
		target := pair.Target.Table
		if target.Schema == "" || target.Name == "" {
			t.block("METADATA_INCOMPLETE", "target", "foreignKeys", "", "The canonical target schema and table name are required for dependency analysis.")
			dependenciesComplete = false
			continue
		}
		key := dataTransferObjectKey(metadata.Driver, target.Schema, target.Name)
		if _, exists := byTarget[key]; exists {
			block("INVALID_TRANSFER_CONFIG", "Multiple rules resolve to the same target table.")
			dependenciesComplete = false
			continue
		}
		byTarget[key] = i
		keys = append(keys, key)
		t.require("target", "foreignKeys", pair.Target.Capabilities.ForeignKeys)
		if pair.Target.Capabilities.ForeignKeys.Status != DataSupported || pair.Target.Capabilities.MetadataVisibility.Status != DataSupported {
			dependenciesComplete = false
		}
	}
	for _, key := range keys {
		i := byTarget[key]
		t := &out.Tables[i]
		target := metadata.Tables[i].Target.Table
		for _, fk := range target.ForeignKeys {
			if fk.RefTable == "" {
				t.block("METADATA_INCOMPLETE", "target", "foreignKeys", "", "A foreign key has no resolved referenced table.")
				dependenciesComplete = false
				continue
			}
			schema := fk.RefSchema
			if schema == "" {
				schema = target.Schema
			}
			parentKey := dataTransferObjectKey(metadata.Driver, schema, fk.RefTable)
			if parentKey == key {
				t.block("FK_CYCLE", "target", "foreignKeys", "", "A self-referencing foreign key requires row-level dependency handling, which is not supported in this phase.")
				dependenciesComplete = false
				continue
			}
			parent, selected := byTarget[parentKey]
			if !selected {
				t.block("FK_DEPENDENCY_UNVERIFIED", "target", "foreignKeys", "", fmt.Sprintf("Foreign key %q references %s.%s outside the selected targets; required parent rows have not been verified.", fk.Name, schema, fk.RefTable))
				dependenciesComplete = false
				continue
			}
			if !slices.Contains(t.Dependencies, parent) {
				t.Dependencies = append(t.Dependencies, parent)
				edges[key] = append(edges[key], parentKey)
			}
		}
	}
	ordered, acyclic := fkOrder(keys, func(key string) []string { return edges[key] })
	if !acyclic {
		block("FK_CYCLE", "Selected target tables contain a foreign-key cycle; no load order is approved.")
		dependenciesComplete = false
	}
	if dependenciesComplete {
		for _, key := range ordered {
			out.LoadOrder = append(out.LoadOrder, byTarget[key])
		}
	}
	// FR-DBA.4: one run may not read a table that another rule of the same run
	// writes. Identity evidence blocks the run; a matching observed name whose
	// identity cannot be established is reported instead of approved.
	for i := range metadata.Tables {
		source := metadata.Tables[i].Source
		if source == nil || source.Table == nil {
			continue
		}
		for j := range metadata.Tables {
			target := metadata.Tables[j].Target
			if i == j || target == nil || target.Table == nil {
				continue
			}
			same, identity := dataTransferSameObject(*source, *target)
			switch {
			case same != nil && *same:
				out.Issues = append(out.Issues, DataTransferIssue{
					Code: "SOURCE_TARGET_OVERLAP", Severity: "blocker", Scope: "identity",
					Message: fmt.Sprintf("Rule %d reads %s.%s, which rule %d writes; one run cannot read a table it also writes.", i+1, source.Table.Schema, source.Table.Name, j+1),
				})
			case same == nil && dataTransferObjectKey(metadata.Driver, source.Table.Schema, source.Table.Name) == dataTransferObjectKey(metadata.Driver, target.Table.Schema, target.Table.Name):
				out.Issues = append(out.Issues, DataTransferIssue{
					Code: "SOURCE_TARGET_OVERLAP_UNVERIFIED", Severity: "warning", Scope: "identity",
					Message: fmt.Sprintf("Rule %d reads a table whose observed name matches the target of rule %d, and object identity is unverified: %s", i+1, j+1, identity.Reason),
				})
			}
		}
	}
	if options.WritePolicy == "replace_table" {
		if len(metadata.Tables) != 1 {
			block("CAPABILITY_UNSUPPORTED", "Replace-table runs one table at a time in this phase; select a single table.")
		}
		for i := range out.Tables {
			assessDataTransferReplace(&out.Tables[i], metadata.Tables[i], metadata.Driver, options.SchemaPolicy, byTarget)
		}
	}
	for i := range out.Tables {
		if dataTransferHasBlocker(out.Issues) || dataTransferHasBlocker(out.Tables[i].Issues) {
			out.Tables[i].State = "blocked"
		}
	}
	return out
}

// assessDataTransferReplace checks the preconditions of replace_table: an
// existing target, one transaction for the DELETE and the load, no active
// trigger whose effect is unknown, and no table outside the selection that
// references the target. It never approves DDL in the same operation.
func assessDataTransferReplace(t *DataTransferTableAssessment, pair DataTransferTableMetadata, driver, schemaPolicy string, selected map[string]int) {
	if schemaPolicy != "existing_only" {
		t.block("CAPABILITY_UNSUPPORTED", "target", "schema", "", "Replace-table requires existing target tables; it never runs DDL in the same operation.")
	}
	if len(t.UpdateColumns) != 0 || t.NullPolicy != "" {
		t.block("INVALID_TRANSFER_CONFIG", "target", "replace", "", "Update columns and a null policy apply only to the merge data policy.")
	}
	target := pair.Target
	if target == nil || target.Table == nil {
		t.block("METADATA_INCOMPLETE", "target", "inspection", "", "Replace-table requires the target table's metadata.")
		return
	}
	if target.Transactions == nil || target.Transactions.DML.Status != DataSupported {
		code := "CAPABILITY_UNSUPPORTED"
		if target.Transactions == nil || target.Transactions.DML.Status == DataUnknown {
			code = "METADATA_INCOMPLETE"
		}
		t.block(code, "target", "transactions", "", "Replace-table requires a verified transactional DML boundary: the DELETE and the load commit together.")
	}
	var active []string
	for _, trigger := range target.Triggers {
		if dataTransferTriggerActive(trigger) {
			active = append(active, trigger.Name)
		}
	}
	if len(active) > 0 {
		t.block("TRIGGER_EFFECT_UNVERIFIED", "target", "triggers", "", fmt.Sprintf("Triggers %s fire on the DELETE or the load; their effect outside the plan is not verified, so replace-table is blocked.", strings.Join(active, ", ")))
	}
	if target.Capabilities.ReferencedBy.Status != DataSupported {
		t.require("target", "referencedBy", target.Capabilities.ReferencedBy)
		return
	}
	for _, ref := range target.ReferencedBy {
		if _, ok := selected[dataTransferObjectKey(driver, ref.Schema, ref.Table)]; ok {
			continue
		}
		t.block("FK_DEPENDENCY_UNVERIFIED", "target", "foreignKeys", "", fmt.Sprintf("%s.%s references this table and is not in the selection; deleting its rows would violate the key or cascade outside the plan.", ref.Schema, ref.Table))
	}
}

// dataTransferTriggerActive treats an unreported enabled state as active: a
// trigger whose mode is not known must not be assumed silent.
func dataTransferTriggerActive(trigger DataTrigger) bool {
	switch strings.ToUpper(strings.TrimSpace(trigger.Enabled)) {
	case "D", "DISABLED":
		return false
	}
	return true
}

// BindDataTransferPlan derives a reviewable plan from observed metadata. A
// blocked assessment yields no plan; the returned assessment still lists every
// issue so the caller can show what must be resolved.
func BindDataTransferPlan(metadata DataTransferMetadata, options DataTransferOptions) (DataTransferPlan, DataTransferAssessment, error) {
	assessment := AssessDataTransfer(metadata, options)
	if DataTransferBlocked(assessment) {
		return DataTransferPlan{}, assessment, errors.New("the transfer plan has blockers; resolve them and analyze again")
	}
	plan := DataTransferPlan{
		Version: dataTransferPlanVersion, MetadataVersion: metadata.Version,
		Driver: metadata.Driver, SrcSchema: metadata.SrcSchema, DstSchema: metadata.DstSchema,
		Options: assessment.Options, Tables: make([]DataTransferPlanTable, 0, len(metadata.Tables)),
	}
	for _, pair := range metadata.Tables {
		if pair.SourceFingerprint == "" || pair.TargetFingerprint == "" {
			return DataTransferPlan{}, assessment, errors.New("the table metadata fingerprints are unavailable; inspect again")
		}
		plan.Tables = append(plan.Tables, DataTransferPlanTable{
			Source: pair.SourceName, Target: pair.TargetName,
			SourceFingerprint: pair.SourceFingerprint, TargetFingerprint: pair.TargetFingerprint,
		})
	}
	digest, err := dataTransferPlanDigest(plan)
	if err != nil {
		return DataTransferPlan{}, assessment, err
	}
	plan.Digest = digest
	return plan, assessment, nil
}

// DataTransferBlocked reports whether an assessment has a blocker, at the run
// level or on a table. A blocked assessment yields no plan; the caller shows
// every issue instead of a single error.
func DataTransferBlocked(assessment DataTransferAssessment) bool {
	if dataTransferHasBlocker(assessment.Issues) {
		return true
	}
	for i := range assessment.Tables {
		if assessment.Tables[i].State == "blocked" || dataTransferHasBlocker(assessment.Tables[i].Issues) {
			return true
		}
	}
	return false
}

// VerifyDataTransferPlan compares a bound plan with metadata observed again
// before execution. It performs no writes. Any change to the selection,
// options, fingerprint or plan content makes the plan stale: analyze again
// rather than extending the reviewed scope.
func VerifyDataTransferPlan(plan DataTransferPlan, metadata DataTransferMetadata) []DataTransferIssue {
	stale := func(message string) []DataTransferIssue {
		return []DataTransferIssue{{Code: "PLAN_STALE", Severity: "blocker", Scope: "plan", Message: message}}
	}
	if plan.Version != dataTransferPlanVersion || plan.MetadataVersion != metadata.Version {
		return stale("The plan and the observed metadata use different analysis versions; analyze the transfer again.")
	}
	digest, err := dataTransferPlanDigest(plan)
	if err != nil || digest != plan.Digest {
		return stale("The plan changed after review; analyze the transfer again.")
	}
	if plan.Driver != metadata.Driver || plan.SrcSchema != metadata.SrcSchema || plan.DstSchema != metadata.DstSchema {
		return stale("The source or target schema differs from the reviewed plan; analyze the transfer again.")
	}
	observed := make([]DataTransferPlanTable, 0, len(metadata.Tables))
	for _, pair := range metadata.Tables {
		observed = append(observed, DataTransferPlanTable{
			Source: pair.SourceName, Target: pair.TargetName,
			SourceFingerprint: pair.SourceFingerprint, TargetFingerprint: pair.TargetFingerprint,
		})
	}
	if !slices.Equal(plan.Tables, observed) {
		return stale("The table selection or observed schema differs from the reviewed plan; analyze the transfer again.")
	}
	return nil
}

func dataTransferPlanDigest(plan DataTransferPlan) (string, error) {
	plan.Digest = ""
	encoded, err := json.Marshal(plan)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(encoded)), nil
}

// assessDataTransferColumns resolves one value source per target column:
// an explicit rule, else the same-name source column, else omission. Every
// source column must be written or deliberately excluded.
func assessDataTransferColumns(out *DataTransferTableAssessment, driver string, source, target DataTableInfo, policy string, rule DataTransferTableRule) {
	sources := map[string]Column{}
	targets := map[string]Column{}
	for _, column := range source.Table.Columns {
		sources[column.Name] = column
	}
	for _, column := range target.Table.Columns {
		targets[column.Name] = column
	}
	explicit := map[string]DataTransferColumnMapping{}
	for _, mapping := range rule.Columns {
		if _, exists := targets[mapping.Target]; !exists {
			out.block("INVALID_TRANSFER_CONFIG", "target", "mapping", mapping.Target, "A column rule names a target column that does not exist.")
		} else if _, repeated := explicit[mapping.Target]; repeated {
			out.block("INVALID_TRANSFER_CONFIG", "target", "mapping", mapping.Target, "A target column can take only one value source.")
		}
		explicit[mapping.Target] = mapping
	}
	excluded := map[string]bool{}
	for _, name := range rule.ExcludeSources {
		if _, exists := sources[name]; !exists {
			out.block("INVALID_TRANSFER_CONFIG", "source", "mapping", name, "An excluded source column does not exist.")
		}
		excluded[name] = true
	}
	used := map[string]bool{}
	for _, column := range target.Table.Columns {
		if _, exists := sources[column.Name]; !exists {
			out.ExtraColumns = append(out.ExtraColumns, column.Name)
		}
		mapping, ruled := explicit[column.Name]
		if !ruled {
			mapping = DataTransferColumnMapping{Target: column.Name, Kind: "omit"}
			if _, exists := sources[column.Name]; exists && !excluded[column.Name] {
				mapping.Kind, mapping.Source = "source", column.Name
			}
		}
		kind, known := target.ColumnKinds[column.Name]
		if known && (kind == "stored" || kind == "virtual") {
			if ruled && (mapping.Kind == "source" || mapping.Kind == "constant") {
				out.block("INVALID_TRANSFER_CONFIG", "target", "mapping", column.Name, "A generated target column cannot be written; the database computes its value.")
			} else if mapping.Kind == "source" {
				used[mapping.Source] = true
				out.Issues = append(out.Issues, DataTransferIssue{Code: "GENERATED_COLUMN_OMITTED", Severity: "warning", Side: "target", Scope: "columns", Column: column.Name, Message: "The generated target column must be omitted from direct writes; the database computes its value."})
			}
			out.Columns = append(out.Columns, DataTransferColumnMapping{Target: column.Name, Kind: "generated"})
			continue
		}
		out.Columns = append(out.Columns, mapping)
		if mapping.Kind == "source" {
			used[mapping.Source] = true
		}
		if !known || kind != "ordinary" {
			out.block("METADATA_INCOMPLETE", "target", "columns", column.Name, "The target column's generation mode is not verified.")
			continue
		}
		switch mapping.Kind {
		case "source":
			from, exists := sources[mapping.Source]
			switch {
			case !exists:
				out.block("INVALID_TRANSFER_CONFIG", "target", "mapping", column.Name, "The mapped source column does not exist.")
				continue
			case excluded[mapping.Source]:
				out.block("INVALID_TRANSFER_CONFIG", "target", "mapping", column.Name, "An excluded source column cannot also be mapped.")
			// Exact comparison avoids folding quoted type names or enum literals.
			case from.Type == "" || column.Type == "":
				out.block("METADATA_INCOMPLETE", "target", "columns", column.Name, "The source and target types must be verified before mapping.")
			case from.Type != column.Type:
				out.block("TYPE_CONVERSION_REQUIRED", "target", "columns", column.Name, "The declared types differ; an explicitly supported conversion or schema correction is required.")
			}
			if from.Nullable && !column.Nullable {
				out.Issues = append(out.Issues, DataTransferIssue{Code: "NULLABILITY_REQUIRES_VALIDATION", Severity: "warning", Side: "target", Scope: "columns", Column: column.Name, Message: "The source permits NULL but the target does not; actual values still require validation."})
			}
		case "constant":
			if code, message := dataTransferCheckConstant(driver, column, mapping.Constant); code != "" {
				out.block(code, "target", "mapping", column.Name, message)
			}
		case "default":
			if column.Default == nil && !column.AutoInc {
				out.block("COLUMN_REQUIRED", "target", "mapping", column.Name, "The target column has no database default; map a source column or a constant.")
			}
		case "omit":
			if !column.Nullable && column.Default == nil && !column.AutoInc {
				out.block("COLUMN_REQUIRED", "target", "columns", column.Name, "The target column requires a value; provide a mapping or constant before inserting.")
			}
		default:
			out.block("INVALID_TRANSFER_CONFIG", "target", "mapping", column.Name, "The column rule kind is not recognized.")
		}
	}
	for _, column := range source.Table.Columns {
		_, sameName := targets[column.Name]
		switch {
		case used[column.Name]:
		case excluded[column.Name]:
			out.Issues = append(out.Issues, DataTransferIssue{Code: "SOURCE_COLUMN_EXCLUDED", Severity: "warning", Side: "source", Scope: "mapping", Column: column.Name, Message: "The source column is excluded; its values are not copied."})
		case sameName:
			out.MissingColumns = append(out.MissingColumns, column.Name)
			out.block("COLUMN_REQUIRED", "source", "mapping", column.Name, "The source column is not written; map it to a target column or exclude it explicitly.")
		case policy == "add_missing_columns":
			out.MissingColumns = append(out.MissingColumns, column.Name)
			ddl, capability := dataTransferAddColumn(driver, source, target, column)
			if capability.Status != DataSupported {
				out.block(capability.Code, "target", "columns", column.Name, capability.Reason)
			} else {
				out.DDL = append(out.DDL, ddl...)
				out.Issues = append(out.Issues, DataTransferIssue{Code: "DDL_REVIEW_REQUIRED", Severity: "warning", Side: "target", Scope: "columns", Column: column.Name, Message: "Review the proposed nullable column addition, dependent constraints and execution privileges before preparing an executable plan."})
			}
		default:
			out.MissingColumns = append(out.MissingColumns, column.Name)
			out.block("COLUMN_REQUIRED", "target", "columns", column.Name, "The source column has no exact-name target; provide an explicit mapping or exclusion, or plan an allowed schema addition.")
		}
	}
}

// dataTransferScalar classifies the target types typed constants support:
// integers with their bit width, PostgreSQL boolean and text.
func dataTransferScalar(driver, typ string) (string, int) {
	switch driver + "\x00" + strings.ToLower(typ) {
	case Postgres + "\x00smallint", MySQL + "\x00smallint":
		return "int", 16
	case Postgres + "\x00integer", MySQL + "\x00int":
		return "int", 32
	case Postgres + "\x00bigint", MySQL + "\x00bigint", SQLite + "\x00integer":
		return "int", 64
	case MySQL + "\x00tinyint":
		return "int", 8
	case MySQL + "\x00mediumint":
		return "int", 24
	case Postgres + "\x00boolean":
		return "bool", 0
	case Postgres + "\x00text", MySQL + "\x00text", SQLite + "\x00text":
		return "text", 0
	}
	return "", 0
}

// dataTransferCheckConstant validates a typed constant against its target
// column and returns a blocker code and message, or empty strings.
func dataTransferCheckConstant(driver string, column Column, constant *DataTransferConstant) (string, string) {
	if constant == nil {
		return "INVALID_TRANSFER_CONFIG", "A constant mapping requires a typed value."
	}
	if constant.Type != column.Type {
		return "TYPE_CONVERSION_REQUIRED", "The constant's declared type must equal the target column type."
	}
	if kind, _ := dataTransferScalar(driver, column.Type); kind == "" {
		return "CAPABILITY_UNSUPPORTED", "Typed constants currently support integer, PostgreSQL boolean and text target columns."
	}
	if constant.Value == nil {
		if !column.Nullable {
			return "CONSTANT_INVALID", "NULL cannot be written to a NOT NULL target column."
		}
		return "", ""
	}
	_, code, message := dataTransferLiteralValue(driver, column.Type, *constant.Value)
	return code, message
}

// dataTransferLiteralValue validates one non-NULL typed literal and returns the
// value to bind. The caller checks the declared type and NULL handling.
func dataTransferLiteralValue(driver, typ, value string) (any, string, string) {
	kind, bits := dataTransferScalar(driver, typ)
	if kind == "" {
		return nil, "CAPABILITY_UNSUPPORTED", "Typed values currently support integer, PostgreSQL boolean and text columns."
	}
	switch kind {
	case "int":
		n, err := strconv.ParseInt(value, 10, bits)
		if err != nil {
			return nil, "CONSTANT_INVALID", fmt.Sprintf("The value is not an integer within the %d-bit range of the column type.", bits)
		}
		return n, "", ""
	case "bool":
		if value != "true" && value != "false" {
			return nil, "CONSTANT_INVALID", "A boolean value must be true or false."
		}
		return value == "true", "", ""
	case "text":
		if !utf8.ValidString(value) || strings.IndexByte(value, 0) >= 0 {
			return nil, "CONSTANT_INVALID", "A text value must be valid UTF-8 without NUL characters."
		}
		return value, "", ""
	}
	return nil, "CAPABILITY_UNSUPPORTED", "Typed values currently support integer, PostgreSQL boolean and text columns."
}

// assessDataTransferFilter validates a structured source filter. It never
// accepts SQL text: identifiers are quoted and typed values are bound when the
// filter is rendered for execution.
func assessDataTransferFilter(out *DataTransferTableAssessment, driver string, source DataTableInfo, filter *DataTransferFilter) {
	if filter == nil {
		return
	}
	columns := map[string]Column{}
	for _, column := range source.Table.Columns {
		columns[column.Name] = column
	}
	nodes := 0
	var walk func(*DataTransferFilter, int) bool
	walk = func(f *DataTransferFilter, depth int) bool {
		if f == nil {
			out.block("FILTER_INVALID", "source", "filter", "", "A filter group contains an empty expression.")
			return false
		}
		nodes++
		if nodes > maxDataTransferFilterNodes {
			out.block("LIMIT_EXCEEDED", "source", "filter", "", fmt.Sprintf("A filter is limited to %d expressions.", maxDataTransferFilterNodes))
			return false
		}
		if depth > maxDataTransferFilterDepth {
			out.block("LIMIT_EXCEEDED", "source", "filter", "", fmt.Sprintf("A filter is limited to %d nested groups.", maxDataTransferFilterDepth))
			return false
		}
		if f.Op == "and" || f.Op == "or" {
			if f.Column != "" || f.Value != nil || len(f.Values) != 0 || f.From != nil || f.To != nil {
				out.block("FILTER_INVALID", "source", "filter", "", "A filter group cannot name a column or carry values.")
				return false
			}
			if len(f.Children) == 0 {
				out.block("FILTER_INVALID", "source", "filter", "", "A filter group requires at least one child expression.")
				return false
			}
			ok := true
			for i := range f.Children {
				if !walk(&f.Children[i], depth+1) {
					ok = false
				}
			}
			return ok
		}
		if len(f.Children) != 0 {
			out.block("FILTER_INVALID", "source", "filter", f.Column, "A comparison cannot contain child expressions.")
			return false
		}
		column, exists := columns[f.Column]
		if f.Column == "" || !exists {
			out.block("FILTER_INVALID", "source", "filter", f.Column, "A filter column does not exist in the source table.")
			return false
		}
		if column.Type == "" {
			out.block("METADATA_INCOMPLETE", "source", "filter", f.Column, "The source column type is unavailable; inspect the table again.")
			return false
		}
		switch f.Op {
		case "is_null", "is_not_null":
			if f.Value != nil || len(f.Values) != 0 || f.From != nil || f.To != nil {
				out.block("FILTER_INVALID", "source", "filter", f.Column, "An IS NULL test cannot carry a value.")
				return false
			}
			return true
		case "eq", "ne", "lt", "lte", "gt", "gte":
			if len(f.Values) != 0 || f.From != nil || f.To != nil {
				out.block("FILTER_INVALID", "source", "filter", f.Column, "A comparison takes exactly one value.")
				return false
			}
			return assessDataTransferFilterValue(out, driver, column, f.Value, f.Op)
		case "in":
			if f.Value != nil || f.From != nil || f.To != nil {
				out.block("FILTER_INVALID", "source", "filter", f.Column, "An IN comparison takes a list of values.")
				return false
			}
			if len(f.Values) == 0 {
				out.block("FILTER_INVALID", "source", "filter", f.Column, "An IN comparison requires at least one value.")
				return false
			}
			if len(f.Values) > maxDataTransferFilterValues {
				out.block("LIMIT_EXCEEDED", "source", "filter", f.Column, fmt.Sprintf("An IN comparison is limited to %d values.", maxDataTransferFilterValues))
				return false
			}
			ok := true
			for i := range f.Values {
				if !assessDataTransferFilterValue(out, driver, column, &f.Values[i], f.Op) {
					ok = false
				}
			}
			return ok
		case "between":
			if f.Value != nil || len(f.Values) != 0 {
				out.block("FILTER_INVALID", "source", "filter", f.Column, "A BETWEEN comparison takes a lower and an upper value.")
				return false
			}
			if f.From == nil || f.To == nil {
				out.block("FILTER_INVALID", "source", "filter", f.Column, "A BETWEEN comparison requires both bounds.")
				return false
			}
			return assessDataTransferFilterValue(out, driver, column, f.From, f.Op) && assessDataTransferFilterValue(out, driver, column, f.To, f.Op)
		default:
			out.block("FILTER_INVALID", "source", "filter", f.Column, "The filter operator is not recognized.")
			return false
		}
	}
	if !walk(filter, 0) {
		return
	}
	sql, args, err := dataTransferFilterSQL(driver, filter)
	if err != nil {
		out.block("FILTER_INVALID", "source", "filter", "", "The filter could not be rendered for review: "+err.Error())
		return
	}
	out.FilterSQL, out.FilterArgs = sql, args
}

func assessDataTransferFilterValue(out *DataTransferTableAssessment, driver string, column Column, constant *DataTransferConstant, op string) bool {
	if constant == nil {
		out.block("FILTER_INVALID", "source", "filter", column.Name, "A comparison requires a typed value.")
		return false
	}
	if constant.Value == nil {
		out.block("FILTER_INVALID", "source", "filter", column.Name, "NULL is not a comparison value; use is_null or is_not_null.")
		return false
	}
	if constant.Type != column.Type {
		out.block("TYPE_CONVERSION_REQUIRED", "source", "filter", column.Name, "The filter value type must equal the source column type.")
		return false
	}
	kind, _ := dataTransferScalar(driver, column.Type)
	if kind == "" {
		out.block("CAPABILITY_UNSUPPORTED", "source", "filter", column.Name, "Filter values currently support integer, PostgreSQL boolean and text source columns.")
		return false
	}
	if kind == "bool" && (op == "lt" || op == "lte" || op == "gt" || op == "gte" || op == "between") {
		out.block("FILTER_INVALID", "source", "filter", column.Name, "Boolean columns do not have a supported ordering comparison.")
		return false
	}
	_, code, message := dataTransferLiteralValue(driver, column.Type, *constant.Value)
	if code != "" {
		if code == "CONSTANT_INVALID" {
			code = "FILTER_INVALID"
		}
		out.block(code, "source", "filter", column.Name, message)
		return false
	}
	return true
}

// dataTransferFilterSQL renders a validated filter with quoted identifiers and
// bound placeholders. Values never enter the SQL text.
func dataTransferFilterSQL(driver string, filter *DataTransferFilter) (string, []any, error) {
	args := []any{}
	var build func(*DataTransferFilter) (string, error)
	build = func(f *DataTransferFilter) (string, error) {
		if f == nil {
			return "", errors.New("empty filter expression")
		}
		if f.Op == "and" || f.Op == "or" {
			parts := make([]string, 0, len(f.Children))
			for i := range f.Children {
				part, err := build(&f.Children[i])
				if err != nil {
					return "", err
				}
				parts = append(parts, part)
			}
			return "(" + strings.Join(parts, " "+strings.ToUpper(f.Op)+" ") + ")", nil
		}
		column := quoteName(driver, f.Column)
		switch f.Op {
		case "is_null":
			return column + " IS NULL", nil
		case "is_not_null":
			return column + " IS NOT NULL", nil
		}
		value := func(constant *DataTransferConstant) (string, error) {
			if constant == nil || constant.Value == nil {
				return "", errors.New("filter value is missing")
			}
			bound, code, message := dataTransferLiteralValue(driver, constant.Type, *constant.Value)
			if code != "" {
				return "", errors.New(message)
			}
			args = append(args, bound)
			if driver == Postgres {
				return fmt.Sprintf("$%d", len(args)), nil
			}
			return "?", nil
		}
		switch f.Op {
		case "eq", "ne", "lt", "lte", "gt", "gte":
			operators := map[string]string{"eq": "=", "ne": "<>", "lt": "<", "lte": "<=", "gt": ">", "gte": ">="}
			placeholder, err := value(f.Value)
			if err != nil {
				return "", err
			}
			return column + " " + operators[f.Op] + " " + placeholder, nil
		case "in":
			parts := make([]string, 0, len(f.Values))
			for i := range f.Values {
				placeholder, err := value(&f.Values[i])
				if err != nil {
					return "", err
				}
				parts = append(parts, placeholder)
			}
			return column + " IN (" + strings.Join(parts, ", ") + ")", nil
		case "between":
			from, err := value(f.From)
			if err != nil {
				return "", err
			}
			to, err := value(f.To)
			if err != nil {
				return "", err
			}
			return column + " BETWEEN " + from + " AND " + to, nil
		}
		return "", fmt.Errorf("unsupported filter operator %q", f.Op)
	}
	sql, err := build(filter)
	if err != nil {
		return "", nil, err
	}
	return sql, args, nil
}

// assessDataTransferMatchKey verifies the insert_skip_existing key: every key
// column takes a source column, and a valid target PRIMARY KEY or unique index
// covers exactly the key. Source uniqueness only downgrades runtime checks.
func assessDataTransferMatchKey(out *DataTransferTableAssessment, driver string, source, target DataTableInfo, key []string) {
	if len(key) == 0 {
		for _, index := range target.Table.Indexes {
			if index.Primary {
				key = index.Columns
			}
		}
		if len(key) == 0 {
			out.block("MATCH_KEY_INVALID", "target", "matchKey", "", "The target table has no primary key; choose match-key columns covered by a unique constraint.")
			return
		}
	}
	mapped := map[string]DataTransferColumnMapping{}
	for _, mapping := range out.Columns {
		mapped[mapping.Target] = mapping
	}
	from := make([]string, 0, len(key))
	seen := map[string]bool{}
	for _, name := range key {
		mapping, exists := mapped[name]
		switch {
		case seen[name]:
			out.block("MATCH_KEY_INVALID", "target", "matchKey", name, "A match-key column is listed more than once.")
			return
		case !exists:
			out.block("MATCH_KEY_INVALID", "target", "matchKey", name, "A match-key column does not exist in the target table.")
			return
		case mapping.Kind != "source":
			out.block("MATCH_KEY_INVALID", "target", "matchKey", name, "Every match-key column must take its value from a source column, not a constant, default or omission.")
			return
		}
		seen[name] = true
		from = append(from, mapping.Source)
	}
	index, targetCollations, capability := dataTransferUniqueKey(driver, target, key)
	if capability.Status != DataSupported {
		code := "MATCH_KEY_INVALID"
		if capability.Status == DataUnknown {
			code = "METADATA_INCOMPLETE"
		}
		out.block(code, "target", "matchKey", "", capability.Reason)
		return
	}
	match := &DataTransferMatchKey{Columns: append([]string(nil), key...), Index: index}
	out.MatchKey = match
	sourceColumns := map[string]Column{}
	for _, column := range source.Table.Columns {
		sourceColumns[column.Name] = column
	}
	_, sourceCollations, sourceKey := dataTransferUniqueKey(driver, source, from)
	unique := sourceKey.Status == DataSupported
	collated := unique
	for i, name := range from {
		column := sourceColumns[name]
		unique = unique && !column.Nullable
		if unique && !dataTransferSameCollation(driver, column.Type, sourceCollations[name], targetCollations[key[i]]) {
			collated = false
		}
	}
	switch {
	case unique && collated:
		match.SourceUnique = true
	case unique:
		out.Issues = append(out.Issues, DataTransferIssue{Code: "MATCH_KEY_COLLATION_DIFFERS", Severity: "warning", Side: "source", Scope: "matchKey", Message: "Source and target key collations differ or are unverified; distinct source keys may collide in the target, so rows must be checked while reading."})
	default:
		out.Issues = append(out.Issues, DataTransferIssue{Code: "SOURCE_KEY_UNVERIFIED", Severity: "warning", Side: "source", Scope: "matchKey", Message: "No NOT NULL source constraint proves the key is unique; NULL and duplicate source keys must be checked while reading rows."})
	}
}

// assessDataTransferConflicts verifies the keys merge and skip must check
// besides the match key. A secondary unique index that cannot be compared
// safely blocks the policy: a blanket insert-ignore or upsert could otherwise
// change the wrong target row.
func assessDataTransferConflicts(out *DataTransferTableAssessment, driver string, source, target DataTableInfo, policy string, rule DataTransferTableRule) {
	if policy != "merge" {
		if len(rule.UpdateColumns) != 0 || rule.NullPolicy != "" {
			out.block("INVALID_TRANSFER_CONFIG", "target", "merge", "", "Update columns and null policy apply only to the merge data policy.")
		}
	}
	if out.MatchKey == nil {
		return
	}
	if policy == "merge" {
		if target.Transactions == nil || target.Transactions.DML.Status != DataSupported {
			code := "CAPABILITY_UNSUPPORTED"
			if target.Transactions == nil || target.Transactions.DML.Status == DataUnknown {
				code = "METADATA_INCOMPLETE"
			}
			out.block(code, "target", "transactions", "", "Merge requires a verified transactional DML boundary on the target.")
		}
		nullPolicy := rule.NullPolicy
		if nullPolicy == "" {
			nullPolicy = "preserve_target"
		}
		switch nullPolicy {
		case "preserve_target", "overwrite":
			out.NullPolicy = nullPolicy
		default:
			out.block("INVALID_TRANSFER_CONFIG", "target", "merge", "", "The merge null policy is not recognized.")
			return
		}
		mapped := map[string]DataTransferColumnMapping{}
		for _, mapping := range out.Columns {
			mapped[mapping.Target] = mapping
		}
		key := map[string]bool{}
		for _, name := range out.MatchKey.Columns {
			key[name] = true
		}
		if len(rule.UpdateColumns) == 0 {
			for _, mapping := range out.Columns {
				if mapping.Kind != "source" && mapping.Kind != "constant" {
					continue
				}
				if key[mapping.Target] {
					continue
				}
				out.UpdateColumns = append(out.UpdateColumns, mapping.Target)
			}
		} else {
			seen := map[string]bool{}
			for _, name := range rule.UpdateColumns {
				mapping, exists := mapped[name]
				switch {
				case seen[name]:
					out.block("INVALID_TRANSFER_CONFIG", "target", "merge", name, "An update column is listed more than once.")
				case !exists:
					out.block("INVALID_TRANSFER_CONFIG", "target", "merge", name, "An update column does not exist in the target table.")
				case key[name]:
					out.block("INVALID_TRANSFER_CONFIG", "target", "merge", name, "A match-key column cannot be updated.")
				case mapping.Kind != "source" && mapping.Kind != "constant":
					out.block("INVALID_TRANSFER_CONFIG", "target", "merge", name, "An update column must take its value from a source column or a typed constant.")
				default:
					out.UpdateColumns = append(out.UpdateColumns, name)
				}
				seen[name] = true
			}
		}
	}
	secondary, capability := dataTransferSecondaryUniqueKeys(driver, target, out.MatchKey)
	if capability.Status != DataSupported {
		code := capability.Code
		if code == "" {
			code = "CAPABILITY_UNSUPPORTED"
		}
		out.block(code, "target", "merge", "", capability.Reason)
		return
	}
	out.SecondaryKeys = secondary
}

// dataTransferSecondaryUniqueKeys lists the target unique keys that merge and
// skip must compare in addition to the match key. An index whose uniqueness
// cannot be evaluated from plain columns blocks the policy.
func dataTransferSecondaryUniqueKeys(driver string, target DataTableInfo, match *DataTransferMatchKey) ([]DataTransferUniqueKey, DataCapability) {
	if match == nil {
		return nil, dataUnknown("The match key is unavailable; secondary unique keys cannot be checked.")
	}
	matchSet := map[string]bool{}
	for _, name := range match.Columns {
		matchSet[name] = true
	}
	var out []DataTransferUniqueKey
	for _, index := range target.Table.Indexes {
		if !index.Unique && !index.Primary {
			continue
		}
		if index.Primary && dataTransferSameColumnSet(index.Columns, match.Columns) {
			continue
		}
		details, known := target.IndexDetails[index.Name]
		if !known {
			if driver == SQLite && index.Primary && len(index.Columns) == 1 {
				out = append(out, DataTransferUniqueKey{Index: index.Name, Columns: append([]string(nil), index.Columns...)})
				continue
			}
			return nil, dataUnknown("Unique index metadata is incomplete; merge and skip cannot prove that a row will not collide with another unique key.")
		}
		if details.Partial || len(details.Terms) != len(index.Columns) {
			return nil, dataUnsupported("A partial or expression unique index cannot be checked safely for merge or skip.")
		}
		if details.Valid != nil && !*details.Valid {
			return nil, dataUnsupported("An invalid unique index cannot enforce the key merge or skip relies on.")
		}
		if details.Ready != nil && !*details.Ready {
			return nil, dataUnsupported("A unique index that is not ready cannot enforce the key merge or skip relies on.")
		}
		if details.Immediate != nil && !*details.Immediate {
			return nil, dataUnsupported("A deferrable unique constraint cannot be checked row by row.")
		}
		if details.NullsNotDistinct != nil && *details.NullsNotDistinct {
			return nil, dataUnsupported("A unique index that treats NULLs as equal needs NULL-aware conflict checks that are not implemented.")
		}
		if details.Ignored != nil && *details.Ignored {
			return nil, dataUnsupported("An ignored unique index cannot be relied on for conflict checks.")
		}
		for _, term := range details.Terms {
			if term.Column == nil || term.Expression || term.PrefixLength != nil || (term.DefaultOperatorClass != nil && !*term.DefaultOperatorClass) {
				return nil, dataUnsupported("A unique index with an expression, prefix or non-default operator class cannot be checked safely for merge or skip.")
			}
			kind, known := target.ColumnKinds[*term.Column]
			if !known {
				return nil, dataUnknown("A unique index column's generation mode is unavailable.")
			}
			if kind != "ordinary" {
				return nil, dataUnsupported("A unique index on a generated or hidden column cannot be checked safely before a write.")
			}
		}
		covered := true
		for _, name := range index.Columns {
			if !matchSet[name] {
				covered = false
				break
			}
		}
		if covered {
			continue
		}
		out = append(out, DataTransferUniqueKey{Index: index.Name, Columns: append([]string(nil), index.Columns...)})
	}
	return out, dataSupported("Secondary unique keys are plain, valid and comparable.")
}

// dataTransferUniqueKey finds a valid PRIMARY KEY or unique index whose terms
// are exactly the given plain columns and returns its term collations by
// column.
func dataTransferUniqueKey(driver string, info DataTableInfo, columns []string) (string, map[string]*string, DataCapability) {
	name, collations, capability := dataTransferUniqueIndex(driver, info, columns, true)
	if capability.Status == DataUnsupported {
		capability.Code = "MATCH_KEY_INVALID"
	}
	return name, collations, capability
}

// dataTransferUniqueIndex is the shared check for match keys (exact) and
// stable orders (a unique key covered by the ordered columns). Partial,
// expression, prefix, non-default operator class, deferred and invalid
// indexes do not enforce plain equality and are rejected.
func dataTransferUniqueIndex(driver string, info DataTableInfo, columns []string, exact bool) (string, map[string]*string, DataCapability) {
	want := map[string]bool{}
	for _, name := range columns {
		want[name] = true
	}
	if len(want) != len(columns) {
		return "", nil, dataUnsupported("The requested columns repeat a name; a key or order must name each column once.")
	}
	byName := map[string]Column{}
	for _, column := range info.Table.Columns {
		byName[column.Name] = column
	}
	unknown := false
	rejected := "No primary key or unique constraint covers the requested columns."
candidates:
	for _, index := range info.Table.Indexes {
		if !(index.Unique || index.Primary) || len(index.Columns) == 0 || len(index.Columns) > len(want) {
			continue
		}
		if exact && len(index.Columns) != len(want) {
			continue
		}
		for _, name := range index.Columns {
			if !want[name] {
				continue candidates
			}
		}
		details, exists := info.IndexDetails[index.Name]
		if !exists {
			// SQLite reports an INTEGER PRIMARY KEY rowid alias without an
			// index; inspection marks it AutoInc only after verifying it.
			if column := byName[index.Columns[0]]; driver == SQLite && index.Primary && len(index.Columns) == 1 && column.Key && column.AutoInc {
				return index.Name, map[string]*string{column.Name: nil}, dataSupported("The SQLite rowid alias is unique.")
			}
			unknown = true
			continue
		}
		if details.Partial || details.Predicate != nil {
			rejected = "The covering unique index is partial; it does not constrain every row."
			continue
		}
		if driver == Postgres && (details.Valid == nil || details.Ready == nil || details.Immediate == nil) {
			unknown = true
			continue
		}
		if (details.Valid != nil && !*details.Valid) || (details.Ready != nil && !*details.Ready) || (details.Immediate != nil && !*details.Immediate) {
			rejected = "The covering unique index is invalid or deferred; it cannot guarantee uniqueness while rows are written."
			continue
		}
		if len(details.Terms) != len(index.Columns) {
			unknown = true
			continue
		}
		collations := map[string]*string{}
		for _, term := range details.Terms {
			if term.Expression || term.PrefixLength != nil || (term.DefaultOperatorClass != nil && !*term.DefaultOperatorClass) {
				rejected = "The covering unique index uses an expression, prefix or non-default operator class; it does not enforce plain column equality."
				continue candidates
			}
			if term.Column == nil || !want[*term.Column] || (driver == Postgres && term.DefaultOperatorClass == nil) {
				unknown = true
				continue candidates
			}
			collations[*term.Column] = term.Collation
		}
		return index.Name, collations, dataSupported("A valid unique constraint covers the requested columns.")
	}
	if unknown {
		return "", nil, dataUnknown("Unique index metadata needed to verify the key or order is incomplete; inspect again.")
	}
	return "", nil, DataCapability{Status: DataUnsupported, Reason: rejected}
}

// dataTransferStableOrder reports whether a NOT NULL unique key is covered by
// the order columns, so a limited read cannot tie between runs.
func dataTransferStableOrder(driver string, info DataTableInfo, order []string) (string, DataCapability) {
	index, _, capability := dataTransferUniqueIndex(driver, info, order, false)
	if capability.Status != DataSupported {
		if capability.Status == DataUnsupported {
			capability.Code = "ORDER_UNSTABLE"
			capability.Reason = "No NOT NULL primary key or unique constraint is covered by the order columns; rows with equal order values may be read differently between runs."
		}
		return "", capability
	}
	byName := map[string]Column{}
	for _, column := range info.Table.Columns {
		byName[column.Name] = column
	}
	for _, candidate := range info.Table.Indexes {
		if candidate.Name != index {
			continue
		}
		for _, name := range candidate.Columns {
			column, exists := byName[name]
			if !exists || column.Nullable {
				return "", DataCapability{Status: DataUnsupported, Code: "ORDER_UNSTABLE", Reason: "The unique key behind the order permits NULLs; NULL rows can tie and make a limited read unstable."}
			}
		}
	}
	return index, capability
}

// assessDataTransferRowLimit requires an explicit order backed by a NOT NULL
// unique key whenever a rule limits the rows read.
func assessDataTransferRowLimit(out *DataTransferTableAssessment, driver string, source DataTableInfo, rule DataTransferTableRule) {
	if rule.Limit < 0 {
		out.block("LIMIT_INVALID", "source", "limit", "", "A row limit cannot be negative.")
		return
	}
	if rule.Limit == 0 {
		if len(rule.OrderBy) != 0 {
			out.block("INVALID_TRANSFER_CONFIG", "source", "limit", "", "Order columns apply only with a row limit.")
		}
		return
	}
	if len(rule.OrderBy) == 0 {
		out.block("LIMIT_ORDER_REQUIRED", "source", "limit", "", "A row limit requires an explicit stable order; rows without ORDER BY are not reproducible.")
		return
	}
	columns := map[string]Column{}
	for _, column := range source.Table.Columns {
		columns[column.Name] = column
	}
	seen := map[string]bool{}
	valid := true
	for _, name := range rule.OrderBy {
		column, exists := columns[name]
		switch {
		case seen[name]:
			out.block("ORDER_BY_INVALID", "source", "limit", name, "An order column is listed more than once.")
			valid = false
		case !exists:
			out.block("ORDER_BY_INVALID", "source", "limit", name, "An order column does not exist in the source table.")
			valid = false
		case column.Type == "":
			out.block("METADATA_INCOMPLETE", "source", "limit", name, "The order column type is unavailable; inspect the table again.")
			valid = false
		}
		seen[name] = true
	}
	if !valid {
		return
	}
	index, capability := dataTransferStableOrder(driver, source, rule.OrderBy)
	if capability.Status != DataSupported {
		code := capability.Code
		if code == "" {
			code = "ORDER_UNSTABLE"
		}
		out.block(code, "source", "limit", "", capability.Reason)
		return
	}
	out.Issues = append(out.Issues, DataTransferIssue{Code: "ROW_LIMIT_ORDER", Severity: "info", Side: "source", Scope: "limit", Message: fmt.Sprintf("At most %d rows are read in the order of %s, made unique by %s.", rule.Limit, strings.Join(rule.OrderBy, ", "), index)})
}

// dataTransferSameCollation reports whether two key terms compare equally.
// Unknown collations never match. PostgreSQL "default" depends on each
// database, so it is not evidence of equality across connections.
func dataTransferSameCollation(driver, typ string, a, b *string) bool {
	if a == nil || b == nil {
		kind, _ := dataTransferScalar(driver, typ)
		return a == nil && b == nil && (kind == "int" || kind == "bool")
	}
	return *a == *b && !(driver == Postgres && *a == "default")
}

// dataTransferPlainColumn checks the shared column subset for PostgreSQL
// CREATE and ADD proposals. Nullability is handled by the selected operation.
func dataTransferPlainColumn(source DataTableInfo, column Column) DataCapability {
	unsupported := dataUnsupported("This column requires additional type, constraint, default or generation planning; no DDL is proposed.")
	switch column.Type {
	case "smallint", "integer", "bigint", "boolean", "real", "double precision":
	default:
		return unsupported
	}
	if column.Default != nil || column.AutoInc || column.Key {
		return unsupported
	}
	if column.Name == "" {
		return dataUnknown("The source column name is unavailable.")
	}
	kind, known := source.ColumnKinds[column.Name]
	if !known {
		return dataUnknown("The source column's generation mode is unavailable.")
	}
	if kind != "ordinary" {
		return unsupported
	}
	details, known := source.ColumnDetails[column.Name]
	if !known || details.Identity == "" || details.Identity == "unknown" {
		return dataUnknown("The source column's identity and generation details are unavailable.")
	}
	if details.Identity != "none" || details.Sequence != nil || details.Expression != nil || details.Collation != nil || details.Extra != "" {
		return unsupported
	}
	return dataSupported("The column is an ordinary scalar without defaults, keys or generated values.")
}

// dataTransferAddColumn only proposes nullable PostgreSQL scalar additions.
// Defaults, keys, generated values, collations and backfills need richer plans.
func dataTransferAddColumn(driver string, source, target DataTableInfo, column Column) ([]Stmt, DataCapability) {
	if driver != Postgres || !column.Nullable {
		return nil, dataUnsupported("This addition requires additional engine or backfill planning; no DDL is proposed.")
	}
	for _, info := range []DataTableInfo{source, target} {
		if info.Table == nil || info.Table.Kind != "table" || info.Capabilities.Inspection.Status != DataSupported || info.Capabilities.MetadataVisibility.Status != DataSupported || info.Capabilities.Columns.Status != DataSupported {
			return nil, dataUnknown("Complete source and target table and column observations are required before proposing an addition.")
		}
	}
	if capability := dataTransferPlainColumn(source, column); capability.Status != DataSupported {
		return nil, capability
	}
	if target.Table.Schema == "" || target.Table.Name == "" {
		return nil, dataUnknown("Canonical target names are required before proposing DDL.")
	}
	d := &DB{driver: Postgres}
	table := d.qualified(target.Table.Schema, target.Table.Name)
	ddl := []Stmt{d.stmt("ALTER TABLE " + table + " ADD COLUMN " + d.colDef(d.newColumn(column), false))}
	if column.Comment != "" {
		ddl = append(ddl, d.stmt(d.pgComment(table, column.Name, column.Comment)))
	}
	return ddl, dataSupported("A nullable scalar column addition was prepared for review; no existing target definition is changed.")
}

// dataTransferCreateTable prepares review SQL for a deliberately narrow subset.
// It never drops source objects or treats unsupported definitions as optional.
func dataTransferCreateTable(driver string, source *DataTableInfo, schema, name string) ([]Stmt, DataCapability) {
	unsupported := dataUnsupported("Table creation currently requires a PostgreSQL heap table with ordinary scalar columns, an optional supported primary key and ordinary BTREE indexes, without defaults, CHECKs, foreign keys, triggers, rules, policies or custom table options.")
	if driver != Postgres {
		return nil, unsupported
	}
	if source == nil || source.Table == nil {
		return nil, dataUnknown("Source table metadata is required before proposing CREATE TABLE.")
	}
	if len(source.Table.Columns) == 0 {
		return nil, unsupported
	}
	for _, column := range source.Table.Columns {
		// Key membership is validated against ordered index terms below.
		definition := column
		definition.Key = false
		if capability := dataTransferPlainColumn(*source, definition); capability.Status != DataSupported {
			return nil, capability
		}
	}
	for _, capability := range []DataCapability{
		source.Capabilities.Inspection, source.Capabilities.MetadataVisibility,
		source.Capabilities.Columns, source.Capabilities.Indexes,
		source.Capabilities.Checks, source.Capabilities.ForeignKeys, source.Capabilities.Triggers,
	} {
		if capability.Status != DataSupported {
			return nil, dataUnknown("Complete source structure, constraint and trigger inventories are required before proposing CREATE TABLE.")
		}
	}
	if source.Table.Kind != "table" || len(source.Checks) != 0 || len(source.Table.ForeignKeys) != 0 || len(source.ForeignKeyDetails) != 0 || len(source.Triggers) != 0 {
		return nil, unsupported
	}
	primary, indexes, capability := dataTransferIndexes(*source)
	if capability.Status != DataSupported {
		return nil, capability
	}
	properties := source.PostgresTable
	if properties == nil || properties.Inspection.Status != DataSupported || properties.Persistence == "" || properties.AccessMethod == "" || properties.ReplicaIdentity == "" || properties.CustomOptions == nil || properties.Typed == nil || properties.HasRules == nil || properties.HasPolicies == nil {
		return nil, dataUnknown("PostgreSQL table recreation properties must be verified before proposing CREATE TABLE.")
	}
	if properties.Persistence != "p" || properties.AccessMethod != "heap" || properties.ReplicaIdentity != "d" || *properties.CustomOptions || *properties.Typed || *properties.HasRules || *properties.HasPolicies {
		return nil, unsupported
	}
	if schema == "" || name == "" {
		return nil, dataUnknown("Explicit target schema and table names are required before proposing CREATE TABLE.")
	}
	d := &DB{driver: Postgres}
	columns := make([]ColumnDraft, 0, len(source.Table.Columns))
	for _, column := range source.Table.Columns {
		draft := d.newColumn(column)
		// createOf derives key order from physical column order. Add the
		// validated key separately to preserve its catalog order instead.
		draft.Key = false
		columns = append(columns, draft)
	}
	plan, err := d.createOf(TableDraft{Schema: schema, Name: name}, columns)
	if err != nil {
		return nil, dataUnsupported(fmt.Sprintf("CREATE TABLE could not be prepared: %v", err))
	}
	ddl := plan.Statements
	if len(primary) != 0 {
		ddl = append(ddl, d.stmt("ALTER TABLE "+d.qualified(schema, name)+" ADD PRIMARY KEY ("+d.quoteAll(primary)+")"))
	}
	for _, index := range indexes {
		// PostgreSQL chooses an available name in the target namespace.
		keyword := "CREATE INDEX"
		if index.Unique {
			keyword = "CREATE UNIQUE INDEX"
		}
		ddl = append(ddl, d.stmt(keyword+" ON "+d.qualified(schema, name)+" ("+d.quoteAll(index.Columns)+")"))
	}
	if properties.Comment != nil && *properties.Comment != "" {
		ddl = append(ddl, d.stmt("COMMENT ON TABLE "+d.qualified(schema, name)+" IS "+quoteLit(*properties.Comment)))
	}
	return ddl, dataSupported("Table creation was prepared for review; execution binding, target environment and permissions remain unverified.")
}

// DataTransferIndexPlan is a verified secondary index offered for CREATE review.
type DataTransferIndexPlan struct {
	Columns []string
	Unique  bool
}

// dataTransferIndexes accepts an optional ordinary PostgreSQL primary key
// and secondary indexes. It preserves catalog term order and rejects the
// complete proposal if any index cannot be faithfully represented here.
func dataTransferIndexes(source DataTableInfo) ([]string, []DataTransferIndexPlan, DataCapability) {
	unknown := dataUnknown("Index column, inventory or recreation metadata is incomplete or inconsistent.")
	unsupported := dataUnsupported("Index recreation requires valid, ready, immediate BTREE indexes with distinct default ascending column terms, built-in operator classes and no additional index properties. Constraint-backed unique indexes are not supported yet.")
	if source.Table == nil || len(source.IndexDetails) != len(source.Table.Indexes) {
		return nil, nil, unknown
	}
	columns := map[string]Column{}
	keyCount := 0
	for _, column := range source.Table.Columns {
		if _, exists := columns[column.Name]; exists {
			return nil, nil, unknown
		}
		columns[column.Name] = column
		if column.Key {
			if column.Nullable {
				return nil, nil, unknown
			}
			keyCount++
		}
	}
	operatorClasses := map[string]string{
		"smallint": "pg_catalog.int2_ops", "integer": "pg_catalog.int4_ops",
		"bigint": "pg_catalog.int8_ops", "boolean": "pg_catalog.bool_ops",
		"real": "pg_catalog.float4_ops", "double precision": "pg_catalog.float8_ops",
	}
	var primary []string
	var secondary []DataTransferIndexPlan
	seenIndexes := map[string]bool{}
	for _, index := range source.Table.Indexes {
		if index.Name == "" || seenIndexes[index.Name] {
			return nil, nil, unknown
		}
		seenIndexes[index.Name] = true
		if index.Primary && (!index.Unique || len(primary) != 0 || len(index.Columns) != keyCount) {
			return nil, nil, unknown
		}
		details, exists := source.IndexDetails[index.Name]
		if !exists || len(index.Columns) == 0 || len(details.Terms) != len(index.Columns) {
			return nil, nil, unknown
		}
		properties := details.Postgres
		if details.Method == "" || details.Valid == nil || details.Ready == nil || details.Immediate == nil || details.NullsNotDistinct == nil || properties == nil || properties.CustomOptions == nil || properties.ExplicitTablespace == nil || properties.UniqueConstraint == nil {
			return nil, nil, unknown
		}
		if details.Method != "btree" || !*details.Valid || !*details.Ready || !*details.Immediate || *details.NullsNotDistinct || details.Partial || details.Predicate != nil || len(details.IncludedColumns) != 0 || *properties.CustomOptions || *properties.ExplicitTablespace {
			return nil, nil, unsupported
		}
		if index.Unique && !index.Primary && *properties.UniqueConstraint {
			return nil, nil, unsupported
		}
		if (properties.Comment != nil && *properties.Comment != "") || (properties.ConstraintComment != nil && *properties.ConstraintComment != "") {
			return nil, nil, unsupported
		}
		seenColumns := map[string]bool{}
		for i, term := range details.Terms {
			if term.Expression || term.Desc || term.PrefixLength != nil || term.Collation != nil {
				return nil, nil, unsupported
			}
			if term.Column == nil || term.Definition == "" || term.OperatorClass == nil || term.DefaultOperatorClass == nil || term.NullsFirst == nil {
				return nil, nil, unknown
			}
			name := *term.Column
			column, exists := columns[name]
			if !exists || name != index.Columns[i] || (index.Primary && !column.Key) {
				return nil, nil, unknown
			}
			if seenColumns[name] {
				return nil, nil, unsupported
			}
			seenColumns[name] = true
			expected := operatorClasses[column.Type]
			if expected == "" || *term.OperatorClass != expected || !*term.DefaultOperatorClass || *term.NullsFirst {
				return nil, nil, unsupported
			}
		}
		ordered := append([]string(nil), index.Columns...)
		if index.Primary {
			primary = ordered
		} else {
			secondary = append(secondary, DataTransferIndexPlan{Columns: ordered, Unique: index.Unique})
		}
	}
	if len(primary) != keyCount {
		return nil, nil, unknown
	}
	return primary, secondary, dataSupported("The primary key and ordinary BTREE indexes were verified for recreation review with their catalog column order.")
}

func (t *DataTransferTableAssessment) block(code, side, scope, column, message string) {
	t.Issues = append(t.Issues, DataTransferIssue{Code: code, Severity: "blocker", Side: side, Scope: scope, Column: column, Message: message})
}

func (t *DataTransferTableAssessment) require(side, scope string, capability DataCapability) {
	if capability.Status == DataSupported {
		return
	}
	code := capability.Code
	if code == "" {
		code = "METADATA_INCOMPLETE"
		if capability.Status == DataUnsupported {
			code = "CAPABILITY_UNSUPPORTED"
		}
	}
	message := capability.Reason
	if message == "" {
		message = "This metadata scope has not been verified."
	}
	t.block(code, side, scope, "", message)
}

func dataTransferHasBlocker(issues []DataTransferIssue) bool {
	for _, issue := range issues {
		if issue.Severity == "blocker" {
			return true
		}
	}
	return false
}

func dataTransferObjectKey(driver, schema, name string) string {
	if driver == SQLite {
		// SQLite identifier case folding is ASCII-only. Unicode lowercasing
		// could incorrectly merge distinct non-ASCII identifiers.
		fold := func(value string) string {
			bytes := []byte(value)
			for i, c := range bytes {
				if c >= 'A' && c <= 'Z' {
					bytes[i] += 'a' - 'A'
				}
			}
			return string(bytes)
		}
		schema, name = fold(schema), fold(name)
	}
	return schema + "\x00" + name
}

// dataTransferSameObject compares two inspected tables using identity evidence
// that is stronger than names. False is returned only when the evidence proves
// distinct objects; nil means the observations cannot decide. MySQL/MariaDB
// never decides: server UUIDs can be copied and table names are not identity.
func dataTransferSameObject(source, target DataTableInfo) (*bool, DataCapability) {
	switch {
	case source.SQLiteFile != nil || target.SQLiteFile != nil:
		same, capability := source.SameSQLiteFile(target)
		if same == nil || !*same {
			return same, capability
		}
		if source.Table == nil || target.Table == nil {
			return nil, dataUnknown("Canonical SQLite schema and table names are required before comparing objects.")
		}
		if dataTransferObjectKey(SQLite, source.Table.Schema, "") != dataTransferObjectKey(SQLite, target.Table.Schema, "") ||
			dataTransferObjectKey(SQLite, "", source.Table.Name) != dataTransferObjectKey(SQLite, "", target.Table.Name) {
			return dataBool(false), dataSupported("The SQLite files match but the schema or table names differ.")
		}
		return same, capability
	case source.PostgresIdentity != nil || target.PostgresIdentity != nil:
		a, b := source.PostgresIdentity, target.PostgresIdentity
		if a == nil || b == nil {
			return nil, dataUnknown("Both PostgreSQL object identities are required before comparing tables.")
		}
		if a.SystemIdentifier == nil || *a.SystemIdentifier == "" || b.SystemIdentifier == nil || *b.SystemIdentifier == "" ||
			a.DatabaseOID == "" || b.DatabaseOID == "" || a.RelationOID == "" || b.RelationOID == "" {
			return nil, dataUnknown("PostgreSQL system identifier or object OIDs are unavailable; object names alone are not identity.")
		}
		same := *a.SystemIdentifier == *b.SystemIdentifier && a.DatabaseOID == b.DatabaseOID && a.RelationOID == b.RelationOID
		return dataBool(same), dataSupported("System identifier, database OID and relation OID were compared; replicas can share these values, and an execution connection must confirm the objects before writing.")
	case source.MySQLIdentity != nil || target.MySQLIdentity != nil:
		return nil, dataUnknown("MySQL/MariaDB object identity is not compared here: server UUIDs can be reused and table names are not identity evidence.")
	}
	return nil, dataUnknown("No database identity observations are available for comparison.")
}

func dataMetadataFingerprint(driver string, info DataTableInfo) (string, error) {
	if info.Table == nil {
		return "", fmt.Errorf("table metadata is unavailable")
	}
	// Copy before removing observations that need separate plan bindings.
	// No map or slice owned by the caller is changed.
	schema := info
	schema.SQLiteFile = nil
	schema.PostgresIdentity = nil
	schema.MySQLIdentity = nil
	schema.PostgresPrivileges = nil
	schema.MySQLPrivileges = nil
	schema.Capabilities.DatabaseIdentity = DataCapability{}
	schema.Capabilities.Permissions = DataCapability{}
	table := *info.Table
	if driver == MySQL {
		// SHOW CREATE TABLE can include the current AUTO_INCREMENT counter.
		// Hash the inspected structural facts instead. Uninspected table
		// options and constraint scopes remain subject to capability checks.
		table.DDL = ""
	}
	schema.Table = &table
	encoded, err := json.Marshal(struct {
		Version  int           `json:"version"`
		Driver   string        `json:"driver"`
		Metadata DataTableInfo `json:"metadata"`
	}{dataTransferMetadataVersion, driver, schema})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(encoded)), nil
}
