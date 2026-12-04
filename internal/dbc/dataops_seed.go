package dbc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Seed analysis is the read-only half of FR-DBA.15..18. It validates a recipe
// against catalog metadata and binds it to fingerprints; it never reads rows,
// generates values or writes. A bound plan is a reviewable recipe, not a write
// grant: the executor revalidates it before running.
const (
	dataSeedMetadataVersion  = 1
	dataSeedPlanVersion      = 1
	dataSeedGeneratorVersion = 1
	maxDataSeedTables        = 20
	maxDataSeedRows          = 1_000_000
	// maxDataSeedPreviewRows bounds a preview window. It never truncates a run,
	// and previewing does not advance the run's random stream.
	maxDataSeedPreviewRows = 50
	maxDataSeedJSONDepth   = 3
)

const (
	seedMaxInt64 = int64(^uint64(0) >> 1)
	seedMinInt64 = -seedMaxInt64 - 1
)

// DataSeedRequest is one seed recipe. Seed, generator version, locale,
// timezone and anchor are the reproducibility facts of FR-DBA.17.
type DataSeedRequest struct {
	Schema   string              `json:"schema"`
	Seed     uint64              `json:"seed"`
	Locale   string              `json:"locale,omitempty"`
	Timezone string              `json:"timezone,omitempty"`
	Anchor   string              `json:"anchor,omitempty"`
	Tables   []DataSeedTableRule `json:"tables"`
}

// DataSeedTableRule describes one table. Rows is authoritative when positive;
// otherwise the longest fixture decides it. WritePolicy follows the transfer
// semantics: insert, insert_skip_existing or merge.
type DataSeedTableRule struct {
	Table       string                    `json:"table"`
	Rows        int                       `json:"rows"`
	WritePolicy string                    `json:"writePolicy,omitempty"`
	MatchKey    []string                  `json:"matchKey,omitempty"`
	PerParent   *DataSeedPerParent        `json:"perParent,omitempty"`
	Columns     []DataSeedColumnGenerator `json:"columns,omitempty"`
}

// DataSeedPerParent derives a child table's row count from how many children
// each generated parent row gets. It needs a relation column that points at
// Table, so every generated child references a parent that exists.
type DataSeedPerParent struct {
	Table string `json:"table"`
	Min   int    `json:"min"`
	Max   int    `json:"max"`
}

// DataSeedColumnGenerator is one column's recipe. Only the fields its kind
// uses are read; fields that belong to another kind are rejected instead of
// being silently ignored.
type DataSeedColumnGenerator struct {
	Column    string                             `json:"column"`
	Kind      string                             `json:"kind"`
	Constant  *string                            `json:"constant,omitempty"`
	Start     *int64                             `json:"start,omitempty"`
	Step      *int64                             `json:"step,omitempty"`
	Min       *float64                           `json:"min,omitempty"`
	Max       *float64                           `json:"max,omitempty"`
	Scale     *int                               `json:"scale,omitempty"`
	Values    []string                           `json:"values,omitempty"`
	Weights   []int                              `json:"weights,omitempty"`
	NullRate  *float64                           `json:"nullRate,omitempty"`
	Prefix    string                             `json:"prefix,omitempty"`
	Length    *int                               `json:"length,omitempty"`
	From      *string                            `json:"from,omitempty"`
	To        *string                            `json:"to,omitempty"`
	Unique    bool                               `json:"unique,omitempty"`
	RefTable  string                             `json:"refTable,omitempty"`
	RefColumn string                             `json:"refColumn,omitempty"`
	Fixture   []*string                          `json:"fixture,omitempty"`
	Fields    map[string]DataSeedColumnGenerator `json:"fields,omitempty"`
}

// DataSeedColumnPlan is the validated form of one column. Type* mirrors the
// observed column type so a reviewer can see what the generator was checked
// against. Config keeps the recipe verbatim for replay and digesting.
type DataSeedColumnPlan struct {
	Column     string                  `json:"column"`
	Field      string                  `json:"field,omitempty"`
	Kind       string                  `json:"kind"`
	Type       string                  `json:"type"`
	Family     string                  `json:"family"`
	TypeBits   int                     `json:"typeBits,omitempty"`
	TypeMaxLen int                     `json:"typeMaxLen,omitempty"`
	TypeScale  int                     `json:"typeScale,omitempty"`
	TypeValues []string                `json:"typeValues,omitempty"`
	Unique     bool                    `json:"unique,omitempty"`
	Nullable   bool                    `json:"nullable,omitempty"`
	Omit       bool                    `json:"omit,omitempty"`
	Config     DataSeedColumnGenerator `json:"config"`
	Fields     []DataSeedColumnPlan    `json:"fields,omitempty"`
}

// DataSeedTablePlan is one table's validated recipe. State is preview_ready
// only when no blocker remains.
type DataSeedTablePlan struct {
	Table       string               `json:"table"`
	State       string               `json:"state"`
	Rows        int                  `json:"rows"`
	WritePolicy string               `json:"writePolicy"`
	MatchKey    []string             `json:"matchKey,omitempty"`
	PerParent   *DataSeedPerParent   `json:"perParent,omitempty"`
	Fingerprint string               `json:"fingerprint"`
	Columns     []DataSeedColumnPlan `json:"columns"`
	Issues      []DataTransferIssue  `json:"issues"`
}

type DataSeedAssessment struct {
	Tables []DataSeedTablePlan `json:"tables"`
	Issues []DataTransferIssue `json:"issues"`
}

// DataSeedPlan is a recipe bound to the metadata it was reviewed against.
type DataSeedPlan struct {
	Version          int                 `json:"version"`
	MetadataVersion  int                 `json:"metadataVersion"`
	GeneratorVersion int                 `json:"generatorVersion"`
	Driver           string              `json:"driver"`
	Schema           string              `json:"schema"`
	Seed             uint64              `json:"seed"`
	Locale           string              `json:"locale,omitempty"`
	Timezone         string              `json:"timezone,omitempty"`
	Anchor           string              `json:"anchor,omitempty"`
	Tables           []DataSeedTablePlan `json:"tables"`
	Digest           string              `json:"digest"`
}

type DataSeedTableMetadata struct {
	Name        string         `json:"name"`
	Table       *DataTableInfo `json:"table,omitempty"`
	Missing     bool           `json:"missing,omitempty"`
	Fingerprint string         `json:"fingerprint,omitempty"`
}

// DataSeedMetadata is independently observed catalog metadata. It is neither a
// shared snapshot nor permission to write.
type DataSeedMetadata struct {
	Version int                     `json:"version"`
	Driver  string                  `json:"driver"`
	Schema  string                  `json:"schema"`
	Tables  []DataSeedTableMetadata `json:"tables"`
}

// InspectDataSeed is the metadata phase of seed analysis. It reads only
// catalogs and performs no row reads, DDL or DML. On error the returned
// metadata may be partial and must not be treated as a completed analysis.
func InspectDataSeed(ctx context.Context, db *DB, schema string, tables []string) (DataSeedMetadata, error) {
	out := DataSeedMetadata{Version: dataSeedMetadataVersion, Tables: []DataSeedTableMetadata{}}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if db == nil {
		return out, fmt.Errorf("seed metadata requires a database connection")
	}
	switch db.driver {
	case Postgres, MySQL, SQLite:
	default:
		return out, fmt.Errorf("seed metadata for %s is not supported", db.driver)
	}
	if db.driver == SQLite && schema == "" {
		schema = "main"
	}
	if schema == "" {
		return out, fmt.Errorf("seed metadata requires an explicit schema")
	}
	if len(tables) == 0 {
		return out, fmt.Errorf("select at least one table")
	}
	if len(tables) > maxDataSeedTables {
		return out, fmt.Errorf("seed metadata is limited to %d tables per call", maxDataSeedTables)
	}
	seen := make(map[string]bool, len(tables))
	for _, name := range tables {
		if name == "" {
			return out, fmt.Errorf("every selected table needs a name")
		}
		if seen[name] {
			return out, fmt.Errorf("table %q is selected more than once", name)
		}
		seen[name] = true
	}
	out.Driver, out.Schema = db.driver, schema
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for _, name := range tables {
		item := DataSeedTableMetadata{Name: name}
		target, missing, err := db.dataTransferTargetName(ctx, schema, name)
		if err != nil {
			return out, fmt.Errorf("inspect %s.%s: %w", schema, name, err)
		}
		if missing {
			item.Missing = true
			item.Fingerprint, err = dataMissingTargetFingerprint(db.driver, schema, name)
			if err != nil {
				return out, fmt.Errorf("fingerprint missing %s.%s: %w", schema, name, err)
			}
			out.Tables = append(out.Tables, item)
			continue
		}
		info, err := db.InspectDataTable(ctx, schema, target)
		if err != nil {
			return out, fmt.Errorf("inspect %s.%s: %w", schema, target, err)
		}
		item.Table = &info
		item.Fingerprint, err = dataMetadataFingerprint(db.driver, info)
		if err != nil {
			return out, fmt.Errorf("fingerprint %s.%s: %w", schema, target, err)
		}
		out.Tables = append(out.Tables, item)
	}
	return out, nil
}

// AssessDataSeed consumes backend-collected metadata without querying or
// modifying the database. It never generates a value; it only proves that the
// recipe can be satisfied by the observed column types and constraints.
func AssessDataSeed(metadata DataSeedMetadata, req DataSeedRequest) DataSeedAssessment {
	out := DataSeedAssessment{Tables: []DataSeedTablePlan{}, Issues: []DataTransferIssue{}}
	block := func(code, scope, message string) {
		out.Issues = append(out.Issues, DataTransferIssue{Code: code, Severity: "blocker", Scope: scope, Message: message})
	}
	if metadata.Version != dataSeedMetadataVersion {
		block("CAPABILITY_UNSUPPORTED", "metadata", "The seed metadata version is not supported; inspect again.")
		return out
	}
	switch metadata.Driver {
	case Postgres, MySQL, SQLite:
	default:
		block("CAPABILITY_UNSUPPORTED", "metadata", "Seed assessment requires a supported relational engine.")
		return out
	}
	if req.Schema == "" {
		req.Schema = metadata.Schema
	}
	if req.Schema == "" || req.Schema != metadata.Schema {
		block("INVALID_SEED_CONFIG", "schema", "The seed schema must match the schema that was inspected.")
		return out
	}
	if len(metadata.Tables) == 0 {
		block("INVALID_SEED_CONFIG", "tables", "Select at least one table.")
		return out
	}
	if len(metadata.Tables) > maxDataSeedTables {
		block("LIMIT_EXCEEDED", "tables", fmt.Sprintf("A seed run is limited to %d tables.", maxDataSeedTables))
		return out
	}
	if len(req.Tables) != len(metadata.Tables) {
		block("INVALID_SEED_CONFIG", "tables", "Each selected table needs exactly one rule.")
		return out
	}
	loc, err := dataSeedLocation(req.Timezone)
	if err != nil {
		block("INVALID_SEED_CONFIG", "timezone", err.Error())
		return out
	}
	if req.Anchor != "" {
		if _, err := dataSeedParseTime(req.Anchor, loc); err != nil {
			block("INVALID_SEED_CONFIG", "anchor", err.Error())
			return out
		}
	}
	rules := make(map[string]DataSeedTableRule, len(req.Tables))
	for _, rule := range req.Tables {
		if rule.Table == "" {
			block("INVALID_SEED_CONFIG", "tables", "Every rule needs a table name.")
			continue
		}
		if _, ok := rules[rule.Table]; ok {
			block("INVALID_SEED_CONFIG", "tables", fmt.Sprintf("Table %q is selected more than once.", rule.Table))
			continue
		}
		rules[rule.Table] = rule
	}
	order, cyclic := dataSeedOrder(metadata, rules)
	if len(cyclic) > 0 {
		block("INVALID_SEED_CONFIG", "relations", fmt.Sprintf("A relation cycle is not supported in one seed run: %s.", strings.Join(cyclic, " → ")))
	}
	scope := dataSeedScope{
		driver: metadata.Driver, loc: loc, seed: req.Seed, rules: rules,
		tables: make(map[string]DataSeedTableMetadata, len(metadata.Tables)),
		rows:   make(map[string]int, len(metadata.Tables)),
	}
	for _, meta := range metadata.Tables {
		scope.tables[meta.Name] = meta
	}
	total := int64(0)
	seen := make(map[string]bool, len(metadata.Tables))
	for _, name := range order {
		meta := scope.tables[name]
		rule, ok := rules[name]
		if !ok {
			block("INVALID_SEED_CONFIG", "tables", fmt.Sprintf("Table %q has no rule.", name))
			continue
		}
		seen[name] = true
		plan := assessDataSeedTable(scope, meta, rule)
		out.Tables = append(out.Tables, plan)
		if plan.State == "preview_ready" {
			scope.rows[name] = plan.Rows
		}
		total += int64(plan.Rows)
	}
	extra := make([]string, 0, len(rules))
	for name := range rules {
		if !seen[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	for _, name := range extra {
		block("INVALID_SEED_CONFIG", "tables", fmt.Sprintf("Table %q is not part of the inspected selection.", name))
	}
	if total > maxDataSeedRows {
		block("LIMIT_EXCEEDED", "rows", fmt.Sprintf("The selection generates %d rows; a run is limited to %d.", total, maxDataSeedRows))
	}
	return out
}

func assessDataSeedTable(scope dataSeedScope, meta DataSeedTableMetadata, rule DataSeedTableRule) DataSeedTablePlan {
	out := DataSeedTablePlan{
		Table: rule.Table, State: "blocked", Rows: rule.Rows,
		WritePolicy: rule.WritePolicy, MatchKey: append([]string(nil), rule.MatchKey...),
		Fingerprint: meta.Fingerprint, Columns: []DataSeedColumnPlan{}, Issues: []DataTransferIssue{},
	}
	if rule.PerParent != nil {
		perParent := *rule.PerParent
		out.PerParent = &perParent
	}
	block := func(code, scope, column, message string) {
		out.Issues = append(out.Issues, DataTransferIssue{Code: code, Severity: "blocker", Side: "target", Scope: scope, Table: rule.Table, Column: column, Message: message})
	}
	if out.WritePolicy == "" {
		out.WritePolicy = "insert"
	}
	switch out.WritePolicy {
	case "insert", "insert_skip_existing", "merge":
	default:
		block("INVALID_SEED_CONFIG", "policy", "", "The seed write policy is not recognized.")
		return out
	}
	if meta.Missing {
		block("TARGET_TABLE_MISSING", "inspection", "", "The table was absent during inspection; seed writes require an existing table.")
		return out
	}
	if meta.Table == nil || meta.Table.Table == nil {
		block("METADATA_INCOMPLETE", "inspection", "", "The table metadata is unavailable; inspect again before planning a seed.")
		return out
	}
	info := *meta.Table
	if info.Table.Kind != "table" {
		block("CAPABILITY_UNSUPPORTED", "inspection", "", "Seed writes require an ordinary table, not a view.")
	}
	if info.Capabilities.Inspection.Status != DataSupported {
		block(dataSeedCapabilityCode(info.Capabilities.Inspection), "inspection", "", info.Capabilities.Inspection.Reason)
	}
	if info.Capabilities.MetadataVisibility.Status != DataSupported {
		block(dataSeedCapabilityCode(info.Capabilities.MetadataVisibility), "metadataVisibility", "", info.Capabilities.MetadataVisibility.Reason)
	}
	if info.Capabilities.Columns.Status == DataUnsupported {
		block("CAPABILITY_UNSUPPORTED", "columns", "", info.Capabilities.Columns.Reason)
	}
	if len(info.Table.Columns) == 0 {
		block("METADATA_INCOMPLETE", "columns", "", "The table has no observed columns.")
		return out
	}
	rows := rule.Rows
	if rule.PerParent != nil {
		if rows > 0 {
			block("INVALID_SEED_CONFIG", "rows", "", "Rows and perParent cannot both set the child row count.")
			return out
		}
		if rule.PerParent.Table == "" {
			block("INVALID_SEED_CONFIG", "perParent", "", "perParent needs the parent table.")
			return out
		}
		if rule.PerParent.Min < 0 || rule.PerParent.Max < rule.PerParent.Min {
			block("INVALID_SEED_CONFIG", "perParent", "", "perParent needs 0 <= min <= max.")
			return out
		}
		if rule.PerParent.Max == 0 {
			block("INVALID_SEED_CONFIG", "perParent", "", "perParent would generate no child rows.")
			return out
		}
		parentRows, ready := scope.rows[rule.PerParent.Table]
		if !ready {
			block("INVALID_SEED_CONFIG", "perParent", "", fmt.Sprintf("The parent table %q must be selected and ready before %q.", rule.PerParent.Table, rule.Table))
			return out
		}
		rows = dataSeedPerParentTotal(scope.seed, rule.Table, rule.PerParent.Table, parentRows, rule.PerParent.Min, rule.PerParent.Max)
		if rows == 0 {
			block("INVALID_SEED_CONFIG", "perParent", "", "perParent produced no child rows for the generated parents.")
			return out
		}
	}
	if rows == 0 {
		for _, gen := range rule.Columns {
			if len(gen.Fixture) > rows {
				rows = len(gen.Fixture)
			}
		}
	}
	if rows < 0 {
		block("INVALID_SEED_CONFIG", "rows", "", "The row count must not be negative.")
		return out
	}
	if rows == 0 {
		block("INVALID_SEED_CONFIG", "rows", "", "A seed table needs at least one row.")
		return out
	}
	if rows > maxDataSeedRows {
		block("LIMIT_EXCEEDED", "rows", "", fmt.Sprintf("A seed table is limited to %d rows per run.", maxDataSeedRows))
		return out
	}
	out.Rows = rows
	columns := make(map[string]Column, len(info.Table.Columns))
	for _, column := range info.Table.Columns {
		columns[column.Name] = column
	}
	unique := dataSeedUniqueColumns(info.Table)
	seen := make(map[string]bool, len(rule.Columns))
	for _, gen := range rule.Columns {
		if gen.Column == "" {
			block("INVALID_SEED_CONFIG", "generator", "", "Every generator needs a column name.")
			continue
		}
		if seen[gen.Column] {
			block("INVALID_SEED_CONFIG", "generator", gen.Column, "The column has more than one generator.")
			continue
		}
		seen[gen.Column] = true
		column, ok := columns[gen.Column]
		if !ok {
			block("COLUMN_UNKNOWN", "generator", gen.Column, "The column is not part of the table.")
			continue
		}
		plan, issues := dataSeedColumnPlan(scope, &info, rule.Table, column, gen, rows, 0, false, unique[gen.Column])
		out.Columns = append(out.Columns, plan)
		out.Issues = append(out.Issues, issues...)
	}
	for _, column := range info.Table.Columns {
		if seen[column.Name] {
			continue
		}
		plan, issues := dataSeedColumnPlan(scope, &info, rule.Table, column, DataSeedColumnGenerator{Column: column.Name, Kind: "omit"}, rows, 0, false, unique[column.Name])
		out.Columns = append(out.Columns, plan)
		out.Issues = append(out.Issues, issues...)
	}
	if rule.PerParent != nil {
		found := false
		for _, gen := range rule.Columns {
			if dataSeedRelationKind(gen) && strings.TrimSpace(gen.RefTable) == rule.PerParent.Table {
				found = true
			}
		}
		if !found {
			block("INVALID_SEED_CONFIG", "perParent", "", fmt.Sprintf("perParent needs a relation column that references %q.", rule.PerParent.Table))
		}
	}
	if out.WritePolicy == "insert" {
		if len(rule.MatchKey) > 0 {
			block("INVALID_SEED_CONFIG", "matchKey", "", "A match key applies only to insert_skip_existing and merge.")
		}
	} else if len(rule.MatchKey) == 0 {
		block("MATCH_KEY_INVALID", "matchKey", "", "This write policy needs a match key so a re-run can find the existing row.")
	} else {
		for _, name := range rule.MatchKey {
			if _, ok := columns[name]; !ok {
				block("MATCH_KEY_INVALID", "matchKey", name, "The match key names a column that is not part of the table.")
			}
		}
		if _, _, capability := dataTransferUniqueKey(scope.driver, info, rule.MatchKey); capability.Status != DataSupported {
			code := capability.Code
			if code == "" {
				code = "MATCH_KEY_INVALID"
			}
			block(code, "matchKey", "", capability.Reason)
		}
		for _, name := range rule.MatchKey {
			for _, column := range out.Columns {
				if column.Column != name {
					continue
				}
				if column.Omit {
					block("MATCH_KEY_INVALID", "matchKey", name, "The match key column is omitted, so the row cannot be matched.")
					continue
				}
				if column.Config.NullRate != nil && *column.Config.NullRate > 0 {
					block("MATCH_KEY_INVALID", "matchKey", name, "A match key cannot be NULL; remove nullRate from its generator.")
				}
				if column.Kind == "fixture" {
					for _, value := range column.Config.Fixture {
						if value == nil {
							block("MATCH_KEY_INVALID", "matchKey", name, "A fixture match key cannot contain NULL.")
							break
						}
					}
				}
			}
		}
	}
	if !dataTransferHasBlocker(out.Issues) {
		out.State = "preview_ready"
	}
	return out
}

// dataSeedColumnPlan validates one generator against one observed column. A
// nested JSON field has no catalog column of its own, so it is validated
// against a synthetic type derived from the generator kind.
func dataSeedColumnPlan(scope dataSeedScope, info *DataTableInfo, table string, col Column, gen DataSeedColumnGenerator, rows, depth int, nested, unique bool) (DataSeedColumnPlan, []DataTransferIssue) {
	driver, loc := scope.driver, scope.loc
	typ := dataSeedColumnType(driver, col.Type)
	plan := DataSeedColumnPlan{
		Column: col.Name, Type: col.Type, Family: typ.Family,
		TypeBits: typ.Bits, TypeMaxLen: typ.MaxLen, TypeScale: typ.Scale,
		TypeValues: append([]string(nil), typ.Values...),
		Nullable:   col.Nullable, Unique: unique, Config: gen,
	}
	issues := []DataTransferIssue{}
	block := func(code, message string) {
		issues = append(issues, DataTransferIssue{Code: code, Severity: "blocker", Side: "target", Scope: "generator", Table: table, Column: col.Name, Message: message})
	}
	kind := strings.ToLower(strings.TrimSpace(gen.Kind))
	if kind == "" {
		switch {
		case len(gen.Fixture) > 0:
			kind = "fixture"
		case gen.RefTable != "":
			kind = "relation"
		case nested:
			kind = "text"
		default:
			kind = "omit"
		}
	}
	plan.Kind, plan.Config.Kind = kind, kind
	generated, known := false, true
	if !nested {
		generated, known = dataSeedColumnGenerated(info, col)
		if !known && kind != "omit" {
			block("METADATA_INCOMPLETE", "The column's generation mode is unavailable; a generator cannot be verified against it.")
		}
		writable, writableKnown := dataSeedColumnWritable(info, col)
		if writableKnown && !writable && kind != "omit" {
			block("GENERATOR_INVALID", "The column is computed or GENERATED ALWAYS; omit it instead of supplying values.")
		}
	}
	if kind == "omit" {
		plan.Omit = true
		if nested {
			block("GENERATOR_INVALID", "A nested JSON field cannot be omitted.")
			return plan, issues
		}
		if !known {
			block("METADATA_INCOMPLETE", "The column's generation mode is unavailable; omission cannot be verified.")
			return plan, issues
		}
		if !generated && col.Default == nil && !col.Nullable {
			block("COLUMN_REQUIRED", "The column is NOT NULL without a default and is not database-generated; it needs a generator.")
		}
		return plan, issues
	}
	if typ.Family == "other" {
		block("CAPABILITY_UNSUPPORTED", "The column type is not recognized; no generator can be verified against it.")
		return plan, issues
	}
	if kind != "fixture" && len(gen.Fixture) > 0 {
		block("GENERATOR_INVALID", "A fixture applies only to the fixture generator.")
	}
	if kind != "json" && len(gen.Fields) > 0 {
		block("GENERATOR_INVALID", "Nested fields apply only to a JSON generator.")
	}
	if kind != "enum" && len(gen.Weights) > 0 {
		block("GENERATOR_INVALID", "weights apply only to an enum generator.")
	}
	if kind != "fixture" && gen.NullRate != nil {
		rate := *gen.NullRate
		switch {
		case math.IsNaN(rate) || rate < 0 || rate >= 1:
			block("GENERATOR_INVALID", "nullRate must be at least 0 and below 1.")
		case rate > 0 && !col.Nullable:
			block("COLUMN_REQUIRED", "The column is NOT NULL; nullRate would exceed its constraint.")
		}
	}
	switch kind {
	case "fixture":
		if nested {
			block("GENERATOR_INVALID", "A nested JSON field cannot use a fixture.")
			break
		}
		if len(gen.Fixture) != rows {
			block("GENERATOR_INVALID", fmt.Sprintf("The fixture has %d values but the table has %d rows.", len(gen.Fixture), rows))
			break
		}
		seen := make(map[string]bool, len(gen.Fixture))
		for _, value := range gen.Fixture {
			if value == nil {
				if !col.Nullable {
					block("COLUMN_REQUIRED", "The fixture contains NULL for a NOT NULL column.")
				}
				continue
			}
			if !dataSeedValueValid(typ, loc, *value) {
				block("TYPE_CONVERSION_FAILED", fmt.Sprintf("Fixture value %q does not fit %s.", *value, col.Type))
				continue
			}
			if unique {
				if seen[*value] {
					block("GENERATOR_UNSATISFIABLE", fmt.Sprintf("The fixture repeats %q in a unique column.", *value))
				}
				seen[*value] = true
			}
		}
	case "constant":
		if gen.Constant == nil {
			block("GENERATOR_INVALID", "A constant generator needs a value.")
			break
		}
		if unique && rows > 1 {
			block("GENERATOR_UNSATISFIABLE", "A constant cannot fill more than one row of a unique column.")
			break
		}
		if !dataSeedValueValid(typ, loc, *gen.Constant) {
			block("TYPE_CONVERSION_FAILED", fmt.Sprintf("Constant %q does not fit %s.", *gen.Constant, col.Type))
		}
	case "sequence":
		if typ.Family != "int" {
			block("TYPE_CONVERSION_FAILED", "A sequence requires an integer column.")
			break
		}
		start, step := int64(0), int64(1)
		if gen.Start != nil {
			start = *gen.Start
		}
		if gen.Step != nil {
			step = *gen.Step
		}
		if step == 0 {
			block("GENERATOR_INVALID", "A sequence step must not be zero.")
			break
		}
		last, ok := dataSeedSequenceLast(start, step, rows)
		if !ok {
			block("GENERATOR_UNSATISFIABLE", "The sequence overflows int64 within the requested rows.")
			break
		}
		lo, hi := dataSeedIntBounds(typ.Bits)
		if start < lo || start > hi || last < lo || last > hi {
			block("TYPE_CONVERSION_FAILED", "The sequence leaves the column's integer range.")
		}
		plan.Unique = true
	case "uuid":
		if typ.Family != "uuid" && typ.Family != "text" {
			block("TYPE_CONVERSION_FAILED", "A UUID generator requires a uuid or text column.")
			break
		}
		if typ.Family == "text" && typ.MaxLen > 0 && typ.MaxLen < 36 {
			block("GENERATOR_UNSATISFIABLE", "A text column shorter than 36 characters cannot hold a UUID.")
			break
		}
		plan.Unique = true
	case "text":
		if typ.Family != "text" {
			block("TYPE_CONVERSION_FAILED", "A text generator requires a text column.")
			break
		}
		length := 12
		if gen.Length != nil {
			length = *gen.Length
		}
		if length <= 0 {
			block("GENERATOR_INVALID", "The text length must be positive.")
			break
		}
		if typ.MaxLen > 0 && length > typ.MaxLen {
			block("TYPE_CONVERSION_FAILED", fmt.Sprintf("The requested length %d exceeds the column limit %d.", length, typ.MaxLen))
			break
		}
		if len(gen.Prefix) > length {
			block("GENERATOR_INVALID", "The prefix is longer than the generated value.")
			break
		}
		if unique && length-len(gen.Prefix) < dataSeedDigits(rows) {
			block("GENERATOR_UNSATISFIABLE", "The value is too short to hold a distinct suffix for every row.")
			break
		}
	case "number":
		if typ.Family != "int" && typ.Family != "decimal" && typ.Family != "float" {
			block("TYPE_CONVERSION_FAILED", "A number generator requires a numeric column.")
			break
		}
		if gen.Min == nil || gen.Max == nil {
			block("GENERATOR_INVALID", "A number generator needs both min and max.")
			break
		}
		lo, hi := *gen.Min, *gen.Max
		if math.IsNaN(lo) || math.IsInf(lo, 0) || math.IsNaN(hi) || math.IsInf(hi, 0) {
			block("GENERATOR_INVALID", "min and max must be finite.")
			break
		}
		if lo > hi {
			block("GENERATOR_INVALID", "min must not be greater than max.")
			break
		}
		scale := 0
		if gen.Scale != nil {
			scale = *gen.Scale
			if scale < 0 || scale > 9 {
				block("GENERATOR_INVALID", "scale must be between 0 and 9.")
				break
			}
		}
		switch typ.Family {
		case "int":
			if scale != 0 {
				block("GENERATOR_INVALID", "An integer column cannot use a decimal scale.")
				break
			}
			if math.Trunc(lo) != lo || math.Trunc(hi) != hi {
				block("TYPE_CONVERSION_FAILED", "Integer bounds must be whole numbers.")
				break
			}
			ilo, ihi := int64(lo), int64(hi)
			clo, chi := dataSeedIntBounds(typ.Bits)
			if ilo < clo || ihi > chi {
				block("TYPE_CONVERSION_FAILED", "The range leaves the column's integer range.")
				break
			}
			if unique && dataSeedCount(ilo, ihi) < int64(rows) {
				block("GENERATOR_UNSATISFIABLE", "The integer range cannot supply one distinct value per row.")
			}
		case "decimal":
			if typ.ScaleSet && scale > typ.Scale {
				block("TYPE_CONVERSION_FAILED", fmt.Sprintf("scale %d exceeds the column scale %d.", scale, typ.Scale))
				break
			}
			if unique && dataSeedDomain(lo, hi, scale).Cmp(big.NewInt(int64(rows))) < 0 {
				block("GENERATOR_UNSATISFIABLE", "The decimal range cannot supply one distinct value per row at this scale.")
			}
		case "float":
			if scale != 0 {
				block("GENERATOR_INVALID", "A floating-point column has no fixed scale.")
				break
			}
			if unique {
				block("CAPABILITY_UNSUPPORTED", "Unique floating-point values cannot be guaranteed; use a decimal column or drop the unique generator.")
			}
		}
	case "time":
		if typ.Family != "date" && typ.Family != "timestamp" {
			block("TYPE_CONVERSION_FAILED", "A time generator requires a date or timestamp column.")
			break
		}
		if gen.From == nil || gen.To == nil {
			block("GENERATOR_INVALID", "A time generator needs both from and to.")
			break
		}
		from, err := dataSeedParseTime(*gen.From, loc)
		if err != nil {
			block("GENERATOR_INVALID", err.Error())
			break
		}
		to, err := dataSeedParseTime(*gen.To, loc)
		if err != nil {
			block("GENERATOR_INVALID", err.Error())
			break
		}
		if to.Before(from) {
			block("GENERATOR_INVALID", "to must not be before from.")
			break
		}
		if unique {
			var domain int64
			if typ.Family == "date" {
				fromDay := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
				toDay := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
				domain = int64(toDay.Sub(fromDay)/(24*time.Hour)) + 1
			} else {
				domain = to.Unix() - from.Unix() + 1
			}
			if domain < int64(rows) {
				block("GENERATOR_UNSATISFIABLE", "The time range cannot supply one distinct value per row.")
			}
		}
	case "enum":
		if typ.Family != "text" && typ.Family != "enum" {
			block("TYPE_CONVERSION_FAILED", "An enum generator requires a text or enum column.")
			break
		}
		if len(gen.Values) == 0 {
			block("GENERATOR_INVALID", "An enum generator needs at least one value.")
			break
		}
		seen := make(map[string]bool, len(gen.Values))
		for _, value := range gen.Values {
			if seen[value] {
				block("GENERATOR_INVALID", fmt.Sprintf("The value %q is listed more than once.", value))
				break
			}
			seen[value] = true
			if typ.Family == "enum" && !dataSeedContains(typ.Values, value) {
				block("TYPE_CONVERSION_FAILED", fmt.Sprintf("%q is not part of the column's enum.", value))
			}
			if typ.MaxLen > 0 && utf8.RuneCountInString(value) > typ.MaxLen {
				block("TYPE_CONVERSION_FAILED", fmt.Sprintf("%q exceeds the column limit %d.", value, typ.MaxLen))
			}
		}
		if len(gen.Weights) > 0 {
			if len(gen.Weights) != len(gen.Values) {
				block("GENERATOR_INVALID", "weights must match values one to one.")
			} else {
				total := 0
				for _, weight := range gen.Weights {
					if weight < 0 {
						block("GENERATOR_INVALID", "weights must not be negative.")
						total = -1
						break
					}
					total += weight
				}
				if total == 0 {
					block("GENERATOR_INVALID", "At least one weight must be positive.")
				}
			}
		}
		if unique && rows > len(gen.Values) {
			block("GENERATOR_UNSATISFIABLE", fmt.Sprintf("%d unique rows cannot be drawn from %d values.", rows, len(gen.Values)))
		}
	case "boolean":
		if typ.Family != "bool" {
			block("TYPE_CONVERSION_FAILED", "A boolean generator requires a boolean column.")
			break
		}
		if unique && rows > 2 {
			block("GENERATOR_UNSATISFIABLE", "A boolean column has only two distinct values.")
		}
	case "json":
		if typ.Family != "json" {
			block("TYPE_CONVERSION_FAILED", "A JSON generator requires a json column.")
			break
		}
		if unique {
			block("CAPABILITY_UNSUPPORTED", "Unique JSON values are not verified; drop the unique generator.")
		}
		if len(gen.Fields) == 0 {
			block("GENERATOR_INVALID", "A JSON generator needs at least one field.")
			break
		}
		if depth >= maxDataSeedJSONDepth {
			block("GENERATOR_INVALID", fmt.Sprintf("JSON nesting is limited to %d levels.", maxDataSeedJSONDepth))
			break
		}
		names := make([]string, 0, len(gen.Fields))
		for name := range gen.Fields {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if strings.TrimSpace(name) == "" {
				block("GENERATOR_INVALID", "JSON field names must not be empty.")
				continue
			}
			field := gen.Fields[name]
			field.Column = name
			if field.Kind == "" {
				field.Kind = "text"
			}
			fcol := dataSeedJSONFieldColumn(driver, name, field)
			fplan, fissues := dataSeedColumnPlan(scope, nil, table, fcol, field, rows, depth+1, true, false)
			fplan.Field = name
			plan.Fields = append(plan.Fields, fplan)
			issues = append(issues, fissues...)
		}
	case "relation":
		if nested {
			block("GENERATOR_INVALID", "A nested JSON field cannot reference another table.")
			break
		}
		refTable := strings.TrimSpace(gen.RefTable)
		refColumn := strings.TrimSpace(gen.RefColumn)
		if refTable == "" || refColumn == "" {
			block("GENERATOR_INVALID", "A relation generator needs refTable and refColumn.")
			break
		}
		if refTable == table {
			block("CAPABILITY_UNSUPPORTED", "A self-referencing seed relation is not supported in one run.")
			break
		}
		parentMeta, ok := scope.tables[refTable]
		if !ok {
			block("INVALID_SEED_CONFIG", fmt.Sprintf("The parent table %q is not part of the inspected selection.", refTable))
			break
		}
		if parentMeta.Missing || parentMeta.Table == nil || parentMeta.Table.Table == nil {
			block("METADATA_INCOMPLETE", fmt.Sprintf("The parent table %q was not inspected successfully.", refTable))
			break
		}
		if !dataSeedFKMatches(info.Table, col.Name, refTable, refColumn) {
			block("MATCH_KEY_INVALID", fmt.Sprintf("The column has no foreign key to %s.%s.", refTable, refColumn))
			break
		}
		parentCol, ok := dataSeedColumn(parentMeta.Table.Table, refColumn)
		if !ok {
			block("COLUMN_UNKNOWN", fmt.Sprintf("The parent column %s.%s does not exist.", refTable, refColumn))
			break
		}
		if !dataSeedUniqueColumns(parentMeta.Table.Table)[refColumn] {
			block("MATCH_KEY_INVALID", fmt.Sprintf("The parent column %s.%s is not unique on its own.", refTable, refColumn))
			break
		}
		if !dataSeedRelationCompatible(typ, dataSeedColumnType(scope.driver, parentCol.Type)) {
			block("TYPE_CONVERSION_FAILED", fmt.Sprintf("The relation value %s does not fit %s.", parentCol.Type, col.Type))
			break
		}
		parentRule, ok := scope.rules[refTable]
		if !ok || !dataSeedExplicitKey(parentRule, refColumn) {
			block("CAPABILITY_UNSUPPORTED", fmt.Sprintf("The parent key %s.%s is supplied by the database; generate it explicitly so the generated child rows can reference it.", refTable, refColumn))
			break
		}
		parentRows, ready := scope.rows[refTable]
		if !ready {
			block("INVALID_SEED_CONFIG", fmt.Sprintf("The parent table %q is not ready; resolve its issues first.", refTable))
			break
		}
		if unique {
			if parentRows < rows {
				block("GENERATOR_UNSATISFIABLE", "A unique relation column needs at least as many parent rows as child rows.")
			}
			if pp := scope.rules[table].PerParent; pp != nil && (pp.Min != 1 || pp.Max != 1) {
				block("GENERATOR_UNSATISFIABLE", "A unique relation column needs exactly one child per parent (perParent 1..1).")
			}
		}
	default:
		block("GENERATOR_INVALID", fmt.Sprintf("The generator kind %q is not recognized.", kind))
	}
	return plan, issues
}

// dataSeedScope is the inspected selection shared while one assessment walks
// tables parent-first. rows holds the resolved row count of every table that
// is ready; a child whose parent is not ready is blocked instead of guessing.
type dataSeedScope struct {
	driver string
	loc    *time.Location
	seed   uint64
	tables map[string]DataSeedTableMetadata
	rows   map[string]int
	rules  map[string]DataSeedTableRule
}

// dataSeedRelationKind reports whether a generator references another table.
// An empty kind with refTable is accepted as the relation shorthand.
func dataSeedRelationKind(gen DataSeedColumnGenerator) bool {
	kind := strings.ToLower(strings.TrimSpace(gen.Kind))
	return kind == "relation" || (kind == "" && strings.TrimSpace(gen.RefTable) != "")
}

// dataSeedOrder sorts the selection so a parent is assessed before the tables
// that reference it. A cycle is returned as a path and leaves the selection in
// its original order, so every table still gets its own issues.
func dataSeedOrder(metadata DataSeedMetadata, rules map[string]DataSeedTableRule) ([]string, []string) {
	index := make(map[string]int, len(metadata.Tables))
	names := make([]string, 0, len(metadata.Tables))
	for i, meta := range metadata.Tables {
		index[meta.Name] = i
		names = append(names, meta.Name)
	}
	deps := make(map[string][]string, len(names))
	for _, meta := range metadata.Tables {
		rule := rules[meta.Name]
		seen := map[string]bool{}
		for _, gen := range rule.Columns {
			if dataSeedRelationKind(gen) && gen.RefTable != "" && gen.RefTable != meta.Name {
				seen[gen.RefTable] = true
			}
		}
		if rule.PerParent != nil && rule.PerParent.Table != "" && rule.PerParent.Table != meta.Name {
			seen[rule.PerParent.Table] = true
		}
		for dep := range seen {
			if _, ok := index[dep]; ok {
				deps[meta.Name] = append(deps[meta.Name], dep)
			}
		}
		sort.Slice(deps[meta.Name], func(i, j int) bool {
			return index[deps[meta.Name][i]] < index[deps[meta.Name][j]]
		})
	}
	const (
		white = iota
		grey
		black
	)
	state := make(map[string]int, len(names))
	order := make([]string, 0, len(names))
	var stack []string
	var cycle []string
	var visit func(string) bool
	visit = func(name string) bool {
		switch state[name] {
		case black:
			return true
		case grey:
			for i, item := range stack {
				if item == name {
					cycle = append(append([]string(nil), stack[i:]...), name)
					break
				}
			}
			return false
		}
		state[name] = grey
		stack = append(stack, name)
		for _, dep := range deps[name] {
			if !visit(dep) {
				return false
			}
		}
		stack = stack[:len(stack)-1]
		state[name] = black
		order = append(order, name)
		return true
	}
	for _, name := range names {
		if state[name] == white && !visit(name) {
			return names, cycle
		}
	}
	return order, nil
}

// dataSeedExplicitKey reports whether the parent key has a generator that
// produces values at generation time. A database-supplied key is not known
// before a write, so a preview cannot reference it.
func dataSeedExplicitKey(rule DataSeedTableRule, column string) bool {
	for _, gen := range rule.Columns {
		if gen.Column != column {
			continue
		}
		if dataSeedRelationKind(gen) {
			return true
		}
		kind := strings.ToLower(strings.TrimSpace(gen.Kind))
		if kind == "" && len(gen.Fixture) > 0 {
			kind = "fixture"
		}
		return kind != "" && kind != "omit"
	}
	return false
}

func dataSeedColumn(table *TableInfo, name string) (Column, bool) {
	if table == nil {
		return Column{}, false
	}
	for _, column := range table.Columns {
		if column.Name == name {
			return column, true
		}
	}
	return Column{}, false
}

func dataSeedFKMatches(table *TableInfo, column, refTable, refColumn string) bool {
	if table == nil {
		return false
	}
	for _, fk := range table.ForeignKeys {
		if fk.RefTable != refTable {
			continue
		}
		for i, name := range fk.Columns {
			if name == column && i < len(fk.RefColumns) && fk.RefColumns[i] == refColumn {
				return true
			}
		}
	}
	return false
}

func dataSeedRelationCompatible(child, parent dataSeedType) bool {
	if child.Family == parent.Family {
		return true
	}
	textual := func(family string) bool {
		return family == "text" || family == "uuid" || family == "enum"
	}
	return textual(child.Family) && textual(parent.Family)
}

// dataSeedPerParentCount is the deterministic number of children one parent
// row gets. It uses the same seed and identity as the rest of the generator,
// so the total does not depend on batch boundaries.
func dataSeedPerParentCount(seed uint64, child, parent string, parentRow, min, max int) int {
	if max <= min {
		return min
	}
	rng := dataSeedStream(seed, child, parent, "perParent", parentRow)
	return min + int(rng.uniform(uint64(max-min+1)))
}

func dataSeedPerParentTotal(seed uint64, child, parent string, parentRows, min, max int) int {
	total := 0
	for row := 0; row < parentRows; row++ {
		total += dataSeedPerParentCount(seed, child, parent, row, min, max)
		if total > maxDataSeedRows {
			return total
		}
	}
	return total
}

// dataSeedColumnWritable reports whether an explicit value can be inserted
// into the column. by_default identity, auto-increment and SQLite's rowid
// alias accept explicit values; computed and GENERATED ALWAYS columns do not.
func dataSeedColumnWritable(info *DataTableInfo, col Column) (bool, bool) {
	if info == nil {
		return true, true
	}
	kind, known := info.ColumnKinds[col.Name]
	if !known {
		return false, false
	}
	switch kind {
	case "ordinary":
	case "stored", "virtual", "generated":
		return false, true
	default:
		return false, false
	}
	details, known := info.ColumnDetails[col.Name]
	if !known {
		return true, true
	}
	switch details.Identity {
	case "none", "by_default", "auto_increment":
	case "always":
		return false, true
	default:
		return false, false
	}
	if details.Expression != nil {
		return false, true
	}
	return true, true
}

func dataSeedCapabilityCode(capability DataCapability) string {
	if capability.Code != "" {
		return capability.Code
	}
	if capability.Status == DataUnsupported {
		return "CAPABILITY_UNSUPPORTED"
	}
	return "METADATA_INCOMPLETE"
}

// dataSeedColumnGenerated reports whether the database supplies the column's
// value. The second result is false when the observations cannot decide.
func dataSeedColumnGenerated(info *DataTableInfo, col Column) (bool, bool) {
	if info == nil {
		return false, true
	}
	if col.AutoInc {
		return true, true
	}
	kind, known := info.ColumnKinds[col.Name]
	if !known {
		return false, false
	}
	switch kind {
	case "ordinary":
	case "stored", "virtual", "generated":
		return true, true
	default:
		return false, false
	}
	details, known := info.ColumnDetails[col.Name]
	if !known {
		// SQLite reports generation through ColumnKinds only.
		return false, true
	}
	switch details.Identity {
	case "none":
	case "always", "by_default", "auto_increment":
		return true, true
	default:
		return false, false
	}
	if details.Expression != nil {
		return true, true
	}
	return false, true
}

// dataSeedUniqueColumns lists columns that are unique on their own, so a
// generator must produce distinct values even when the recipe did not ask.
func dataSeedUniqueColumns(table *TableInfo) map[string]bool {
	out := map[string]bool{}
	if table == nil {
		return out
	}
	for _, index := range table.Indexes {
		if (index.Unique || index.Primary) && len(index.Columns) == 1 {
			out[index.Columns[0]] = true
		}
	}
	return out
}

type dataSeedType struct {
	Family   string
	Bits     int
	MaxLen   int
	Scale    int
	ScaleSet bool
	Values   []string
}

func dataSeedTypeParts(declared string) (string, string) {
	if i := strings.IndexByte(declared, '('); i >= 0 && strings.HasSuffix(declared, ")") {
		return strings.TrimSpace(declared[:i]), declared[i+1 : len(declared)-1]
	}
	return declared, ""
}

func dataSeedLen(args string) int {
	if args == "" {
		return 0
	}
	first := args
	if i := strings.IndexByte(args, ','); i >= 0 {
		first = args[:i]
	}
	n, err := strconv.Atoi(strings.TrimSpace(first))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func dataSeedNumericScale(args string) (int, bool) {
	if strings.TrimSpace(args) == "" {
		return 0, false
	}
	parts := strings.Split(args, ",")
	if len(parts) < 2 {
		return 0, true
	}
	n, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func dataSeedEnumValues(args string) []string {
	const quote = byte(39)
	out := []string{}
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(args); i++ {
		c := args[i]
		if !inQuote {
			if c == quote {
				inQuote = true
			}
			continue
		}
		if c == quote {
			if i+1 < len(args) && args[i+1] == quote {
				cur.WriteByte(quote)
				i++
				continue
			}
			inQuote = false
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	return out
}

// dataSeedColumnType maps a declared type to the family a generator is checked
// against. An unrecognized type stays "other" instead of being guessed.
func dataSeedColumnType(driver, declared string) dataSeedType {
	t := strings.ToLower(strings.TrimSpace(declared))
	if strings.HasSuffix(t, "[]") {
		return dataSeedType{Family: "other"}
	}
	t = strings.TrimSuffix(t, " unsigned")
	t = strings.TrimSuffix(t, " zerofill")
	base, args := dataSeedTypeParts(t)
	switch driver {
	case Postgres:
		switch base {
		case "smallint", "int2":
			return dataSeedType{Family: "int", Bits: 16}
		case "integer", "int", "int4":
			return dataSeedType{Family: "int", Bits: 32}
		case "bigint", "int8":
			return dataSeedType{Family: "int", Bits: 64}
		case "numeric", "decimal":
			scale, set := dataSeedNumericScale(args)
			return dataSeedType{Family: "decimal", Scale: scale, ScaleSet: set}
		case "real", "float4":
			return dataSeedType{Family: "float", Bits: 32}
		case "double precision", "float8":
			return dataSeedType{Family: "float", Bits: 64}
		case "boolean", "bool":
			return dataSeedType{Family: "bool"}
		case "uuid":
			return dataSeedType{Family: "uuid"}
		case "text":
			return dataSeedType{Family: "text"}
		case "character varying", "varchar", "character", "char":
			return dataSeedType{Family: "text", MaxLen: dataSeedLen(args)}
		case "date":
			return dataSeedType{Family: "date"}
		case "json", "jsonb":
			return dataSeedType{Family: "json"}
		case "bytea":
			return dataSeedType{Family: "binary"}
		}
		if strings.HasPrefix(base, "timestamp") {
			return dataSeedType{Family: "timestamp"}
		}
	case MySQL:
		switch base {
		case "tinyint":
			if strings.TrimSpace(args) == "1" {
				return dataSeedType{Family: "bool"}
			}
			return dataSeedType{Family: "int", Bits: 8}
		case "smallint":
			return dataSeedType{Family: "int", Bits: 16}
		case "mediumint":
			return dataSeedType{Family: "int", Bits: 24}
		case "int", "integer":
			return dataSeedType{Family: "int", Bits: 32}
		case "bigint":
			return dataSeedType{Family: "int", Bits: 64}
		case "decimal", "numeric":
			scale, set := dataSeedNumericScale(args)
			return dataSeedType{Family: "decimal", Scale: scale, ScaleSet: set}
		case "float":
			return dataSeedType{Family: "float", Bits: 32}
		case "double", "real":
			return dataSeedType{Family: "float", Bits: 64}
		case "bool", "boolean":
			return dataSeedType{Family: "bool"}
		case "bit":
			if strings.TrimSpace(args) == "1" {
				return dataSeedType{Family: "bool"}
			}
			return dataSeedType{Family: "other"}
		case "char", "varchar":
			return dataSeedType{Family: "text", MaxLen: dataSeedLen(args)}
		case "tinytext", "text", "mediumtext", "longtext":
			return dataSeedType{Family: "text"}
		case "date":
			return dataSeedType{Family: "date"}
		case "datetime", "timestamp":
			return dataSeedType{Family: "timestamp"}
		case "json":
			return dataSeedType{Family: "json"}
		case "enum":
			return dataSeedType{Family: "enum", Values: dataSeedEnumValues(args)}
		case "binary", "varbinary":
			return dataSeedType{Family: "binary", MaxLen: dataSeedLen(args)}
		case "tinyblob", "blob", "mediumblob", "longblob":
			return dataSeedType{Family: "binary"}
		}
	case SQLite:
		switch base {
		case "int", "integer", "bigint", "smallint", "tinyint", "mediumint", "int2", "int8":
			return dataSeedType{Family: "int", Bits: 64}
		case "real", "double", "double precision", "float":
			return dataSeedType{Family: "float", Bits: 64}
		case "numeric", "decimal":
			scale, set := dataSeedNumericScale(args)
			return dataSeedType{Family: "decimal", Scale: scale, ScaleSet: set}
		case "text", "clob", "char", "character", "varchar", "varying character", "nvarchar", "nchar":
			return dataSeedType{Family: "text", MaxLen: dataSeedLen(args)}
		case "blob":
			return dataSeedType{Family: "binary"}
		case "boolean", "bool":
			return dataSeedType{Family: "bool"}
		case "date":
			return dataSeedType{Family: "date"}
		case "datetime", "timestamp":
			return dataSeedType{Family: "timestamp"}
		case "json", "jsonb":
			return dataSeedType{Family: "json"}
		case "uuid":
			return dataSeedType{Family: "uuid"}
		}
	}
	return dataSeedType{Family: "other"}
}

func dataSeedJSONFieldColumn(driver, name string, gen DataSeedColumnGenerator) Column {
	typ := "text"
	switch strings.ToLower(strings.TrimSpace(gen.Kind)) {
	case "sequence":
		typ = "bigint"
	case "number":
		typ = "numeric"
	case "time":
		typ = "timestamp"
	case "boolean":
		typ = "boolean"
	case "json":
		typ = "json"
	case "uuid":
		if driver == MySQL {
			typ = "char(36)"
		} else {
			typ = "uuid"
		}
	}
	return Column{Name: name, Type: typ, Nullable: true}
}

func dataSeedValueValid(typ dataSeedType, loc *time.Location, value string) bool {
	switch typ.Family {
	case "int":
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return false
		}
		lo, hi := dataSeedIntBounds(typ.Bits)
		return n >= lo && n <= hi
	case "decimal", "float":
		f, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return false
		}
		if typ.Family == "decimal" && typ.ScaleSet {
			return dataSeedDecimalScale(value) <= typ.Scale
		}
		return true
	case "bool":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true", "false", "t", "f", "1", "0", "yes", "no":
			return true
		}
		return false
	case "uuid":
		return dataSeedValidUUID(value)
	case "date", "timestamp":
		_, err := dataSeedParseTime(value, loc)
		return err == nil
	case "enum":
		return dataSeedContains(typ.Values, value)
	case "json":
		var v any
		return json.Unmarshal([]byte(value), &v) == nil
	case "text":
		return typ.MaxLen == 0 || utf8.RuneCountInString(value) <= typ.MaxLen
	case "binary":
		return typ.MaxLen == 0 || len(value) <= typ.MaxLen
	}
	return true
}

func dataSeedParseTime(value string, loc *time.Location) (time.Time, error) {
	value = strings.TrimSpace(value)
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, value, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("time %q is not an RFC 3339 or YYYY-MM-DD value", value)
}

func dataSeedLocation(name string) (*time.Location, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.EqualFold(name, "UTC") {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("timezone %q is not a known IANA name", name)
	}
	return loc, nil
}

func dataSeedLocale(locale string) string {
	locale = strings.ToLower(strings.TrimSpace(locale))
	if locale == "" {
		return "en"
	}
	return locale
}

func dataSeedIntBounds(bits int) (int64, int64) {
	switch bits {
	case 8:
		return -128, 127
	case 16:
		return -32768, 32767
	case 24:
		return -8388608, 8388607
	case 32:
		return -2147483648, 2147483647
	}
	return seedMinInt64, seedMaxInt64
}

func dataSeedSequenceLast(start, step int64, rows int) (int64, bool) {
	if rows <= 0 {
		return start, true
	}
	last := new(big.Int).Mul(big.NewInt(step), big.NewInt(int64(rows-1)))
	last.Add(last, big.NewInt(start))
	if !last.IsInt64() {
		return 0, false
	}
	return last.Int64(), true
}

func dataSeedCount(lo, hi int64) int64 {
	if hi < lo {
		return 0
	}
	span := hi - lo
	if span < 0 || span >= seedMaxInt64 {
		return seedMaxInt64
	}
	return span + 1
}

// dataSeedScaled is floor(value * 10^scale) as an exact integer.
func dataSeedScaled(value float64, scale int) *big.Int {
	r := new(big.Rat).SetFloat64(value)
	if r == nil {
		return new(big.Int)
	}
	pow := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)
	r.Mul(r, new(big.Rat).SetInt(pow))
	q, rem := new(big.Int).QuoRem(r.Num(), r.Denom(), new(big.Int))
	if rem.Sign() != 0 && r.Sign() < 0 {
		q.Sub(q, big.NewInt(1))
	}
	return q
}

// dataSeedDomain counts the values with the given scale in [lo, hi].
func dataSeedDomain(lo, hi float64, scale int) *big.Int {
	first := dataSeedScaled(lo, scale)
	last := new(big.Int).Neg(dataSeedScaled(-hi, scale))
	n := new(big.Int).Sub(last, first)
	return n.Add(n, big.NewInt(1))
}

func dataSeedDigits(rows int) int {
	if rows <= 1 {
		return 1
	}
	n, digits := rows-1, 0
	for n > 0 {
		digits++
		n /= 36
	}
	return digits
}

func dataSeedDecimalScale(value string) int {
	v := strings.TrimSpace(value)
	if i := strings.IndexAny(v, "eE"); i >= 0 {
		exp, err := strconv.Atoi(v[i+1:])
		if err != nil {
			return 1000
		}
		mant := v[:i]
		scale := 0
		if j := strings.IndexByte(mant, '.'); j >= 0 {
			scale = len(mant) - j - 1
		}
		scale -= exp
		if scale < 0 {
			return 0
		}
		return scale
	}
	if j := strings.IndexByte(v, '.'); j >= 0 {
		return len(v) - j - 1
	}
	return 0
}

func dataSeedValidUUID(value string) bool {
	v := strings.TrimSpace(value)
	if len(v) != 36 {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return false
			}
		}
	}
	return true
}

func dataSeedContains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// BindDataSeedPlan derives a reviewable recipe from observed metadata. A
// blocked assessment yields no plan; the returned assessment still lists every
// issue so the caller can show what must be resolved.
func BindDataSeedPlan(metadata DataSeedMetadata, req DataSeedRequest) (DataSeedPlan, DataSeedAssessment, error) {
	assessment := AssessDataSeed(metadata, req)
	if DataSeedBlocked(assessment) {
		return DataSeedPlan{}, assessment, errors.New("the seed plan has blockers; resolve them and analyze again")
	}
	schema := req.Schema
	if schema == "" {
		schema = metadata.Schema
	}
	loc, err := dataSeedLocation(req.Timezone)
	if err != nil {
		return DataSeedPlan{}, assessment, err
	}
	plan := DataSeedPlan{
		Version: dataSeedPlanVersion, MetadataVersion: metadata.Version,
		GeneratorVersion: dataSeedGeneratorVersion,
		Driver:           metadata.Driver, Schema: schema,
		Seed: req.Seed, Locale: dataSeedLocale(req.Locale),
		Timezone: loc.String(), Anchor: strings.TrimSpace(req.Anchor),
		Tables: make([]DataSeedTablePlan, 0, len(assessment.Tables)),
	}
	for _, table := range assessment.Tables {
		if table.Fingerprint == "" {
			return DataSeedPlan{}, assessment, errors.New("the table metadata fingerprint is unavailable; inspect again")
		}
		plan.Tables = append(plan.Tables, table)
	}
	digest, err := dataSeedPlanDigest(plan)
	if err != nil {
		return DataSeedPlan{}, assessment, err
	}
	plan.Digest = digest
	return plan, assessment, nil
}

// DataSeedBlocked reports whether an assessment has a blocker, at the run
// level or on a table. A blocked assessment yields no plan.
func DataSeedBlocked(assessment DataSeedAssessment) bool {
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

// VerifyDataSeedPlan compares a bound plan with metadata observed again before
// execution. It performs no writes. Any change to the recipe, the selection,
// the fingerprints or the plan content makes the plan stale: analyze again
// rather than extending the reviewed scope.
func VerifyDataSeedPlan(plan DataSeedPlan, metadata DataSeedMetadata) []DataTransferIssue {
	stale := func(message string) []DataTransferIssue {
		return []DataTransferIssue{{Code: "PLAN_STALE", Severity: "blocker", Scope: "plan", Message: message}}
	}
	if plan.Version != dataSeedPlanVersion || plan.MetadataVersion != metadata.Version {
		return stale("The plan or metadata version changed; analyze again.")
	}
	if plan.GeneratorVersion != dataSeedGeneratorVersion {
		return stale("The recipe was made by another generator version; analyze again.")
	}
	if plan.Driver != metadata.Driver || plan.Schema != metadata.Schema {
		return stale("The connection or schema changed; analyze again.")
	}
	digest, err := dataSeedPlanDigest(plan)
	if err != nil || digest != plan.Digest {
		return stale("The plan content does not match its digest; analyze again.")
	}
	assessment := AssessDataSeed(metadata, dataSeedRequestOf(plan))
	if DataSeedBlocked(assessment) {
		return stale("The reviewed recipe no longer passes analysis against the current metadata; analyze again.")
	}
	if len(assessment.Tables) != len(plan.Tables) {
		return stale("The table selection changed; analyze again.")
	}
	for i := range plan.Tables {
		want, got := plan.Tables[i], assessment.Tables[i]
		if want.Table != got.Table || want.Fingerprint != got.Fingerprint {
			return stale(fmt.Sprintf("Table %q changed since the plan was bound; analyze again.", want.Table))
		}
		a, err1 := json.Marshal(want)
		b, err2 := json.Marshal(got)
		if err1 != nil || err2 != nil || !bytes.Equal(a, b) {
			return stale(fmt.Sprintf("Table %q no longer matches the reviewed plan; analyze again.", want.Table))
		}
	}
	return nil
}

func dataSeedRequestOf(plan DataSeedPlan) DataSeedRequest {
	req := DataSeedRequest{
		Schema: plan.Schema, Seed: plan.Seed, Locale: plan.Locale,
		Timezone: plan.Timezone, Anchor: plan.Anchor,
		Tables: make([]DataSeedTableRule, 0, len(plan.Tables)),
	}
	for _, table := range plan.Tables {
		rows := table.Rows
		if table.PerParent != nil {
			rows = 0
		}
		rule := DataSeedTableRule{
			Table: table.Table, Rows: rows, WritePolicy: table.WritePolicy,
			MatchKey: append([]string(nil), table.MatchKey...),
			Columns:  make([]DataSeedColumnGenerator, 0, len(table.Columns)),
		}
		if table.PerParent != nil {
			perParent := *table.PerParent
			rule.PerParent = &perParent
		}
		for _, column := range table.Columns {
			rule.Columns = append(rule.Columns, column.Config)
		}
		req.Tables = append(req.Tables, rule)
	}
	return req
}

func dataSeedPlanDigest(plan DataSeedPlan) (string, error) {
	plan.Digest = ""
	encoded, err := json.Marshal(plan)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(encoded)), nil
}
