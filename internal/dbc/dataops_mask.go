package dbc

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Masking analysis is the read-only half of FR-DBA.20. A rule names one column
// and one transform; a plan binds those rules to inspected metadata. The plan
// holds no secret: the key is supplied only when a plan is applied.
const (
	dataMaskPlanVersion            = 1
	dataMaskDefaultLength          = 16
	dataMaskMinLength              = 8
	dataMaskMaxLength              = 128
	dataMaskDefaultSyntheticLength = 12
	dataMaskDefaultDays            = 30
	dataMaskMaxDays                = 3650
	dataMaskMaxRules               = 500
)

const (
	dataMaskRedact    = "redact"
	dataMaskNull      = "null"
	dataMaskSynthetic = "synthetic"
	dataMaskToken     = "token"
	dataMaskDateShift = "date_shift"
)

// DataMaskRule is one column transform. Kind decides which parameters are read.
// Domain is the declared logical domain: two columns in different tables that
// share a domain get the same mapping, so joins survive masking.
type DataMaskRule struct {
	Table        string  `json:"table"`
	Column       string  `json:"column"`
	Kind         string  `json:"kind"`
	Domain       string  `json:"domain,omitempty"`
	Constant     *string `json:"constant,omitempty"`
	Prefix       string  `json:"prefix,omitempty"`
	Suffix       string  `json:"suffix,omitempty"`
	Length       int     `json:"length,omitempty"`
	Charset      string  `json:"charset,omitempty"`
	Min          *string `json:"min,omitempty"`
	Max          *string `json:"max,omitempty"`
	Scale        *int    `json:"scale,omitempty"`
	From         *string `json:"from,omitempty"`
	To           *string `json:"to,omitempty"`
	Days         int     `json:"days,omitempty"`
	Unit         string  `json:"unit,omitempty"`
	EntityColumn string  `json:"entityColumn,omitempty"`
}

// DataMaskRequest is one masking recipe. KeyRef is a Vault/Keychain reference,
// not a secret; the caller resolves it when applying the plan.
type DataMaskRequest struct {
	Schema string         `json:"schema"`
	KeyRef string         `json:"keyRef,omitempty"`
	Rules  []DataMaskRule `json:"rules"`
}

// DataMaskColumnPlan is the validated form of one rule. Type* mirrors the
// observed column so a reviewer can see what the rule was checked against.
type DataMaskColumnPlan struct {
	Table      string       `json:"table"`
	Column     string       `json:"column"`
	Kind       string       `json:"kind"`
	Domain     string       `json:"domain,omitempty"`
	Type       string       `json:"type"`
	Family     string       `json:"family"`
	TypeBits   int          `json:"typeBits,omitempty"`
	TypeMaxLen int          `json:"typeMaxLen,omitempty"`
	TypeScale  int          `json:"typeScale,omitempty"`
	Nullable   bool         `json:"nullable,omitempty"`
	Config     DataMaskRule `json:"config"`
}

// DataMaskTablePlan is one table's rules and the columns left untouched.
type DataMaskTablePlan struct {
	Table       string               `json:"table"`
	Fingerprint string               `json:"fingerprint"`
	Columns     []DataMaskColumnPlan `json:"columns"`
	Unmasked    []string             `json:"unmasked"`
	Issues      []DataTransferIssue  `json:"issues"`
}

// DataMaskAssessment is the review of one masking recipe. It never reads rows.
type DataMaskAssessment struct {
	Request DataMaskRequest     `json:"request"`
	Tables  []DataMaskTablePlan `json:"tables"`
	Issues  []DataTransferIssue `json:"issues"`
}

// DataMaskPlan binds a non-blocked assessment to fingerprints and a digest.
// Applying it must verify it again and supply the key separately.
type DataMaskPlan struct {
	Version         int                 `json:"version"`
	MetadataVersion int                 `json:"metadataVersion"`
	Driver          string              `json:"driver"`
	Schema          string              `json:"schema"`
	Request         DataMaskRequest     `json:"request"`
	Tables          []DataMaskPlanTable `json:"tables"`
	Digest          string              `json:"digest"`
}

// DataMaskPlanTable records the observed fingerprint a plan binds.
type DataMaskPlanTable struct {
	Table       string               `json:"table"`
	Fingerprint string               `json:"fingerprint"`
	Columns     []DataMaskColumnPlan `json:"columns"`
	Unmasked    []string             `json:"unmasked"`
}

// AssessDataMask validates rules against the same catalog observation subset
// analysis uses. It reads no rows and writes nothing.
func AssessDataMask(metadata DataSubsetMetadata, req DataMaskRequest) DataMaskAssessment {
	req = dataMaskNormalizeRequest(req)
	out := DataMaskAssessment{Request: req, Tables: []DataMaskTablePlan{}, Issues: []DataTransferIssue{}}
	if metadata.Driver == "" {
		dataMaskBlock(&out, `METADATA_INCOMPLETE`, `inspection`, "", "", `Masking needs inspected catalog metadata.`)
		return out
	}
	if req.Schema != "" && req.Schema != metadata.Schema {
		dataMaskBlock(&out, `SCHEMA_MISMATCH`, `inspection`, "", "", fmt.Sprintf(`The request names schema %q but the metadata was inspected for %q.`, req.Schema, metadata.Schema))
	}
	if len(req.Rules) == 0 {
		dataMaskBlock(&out, `MASK_RULES_REQUIRED`, `rules`, "", "", `Add at least one masking rule.`)
		return out
	}
	if len(req.Rules) > dataMaskMaxRules {
		dataMaskBlock(&out, `LIMIT_EXCEEDED`, `rules`, "", "", fmt.Sprintf(`A masking plan is limited to %d rules.`, dataMaskMaxRules))
		return out
	}
	tables := map[string]DataSubsetTableMetadata{}
	for _, table := range metadata.Tables {
		tables[dataTransferObjectKey(metadata.Driver, table.Schema, table.Name)] = table
	}
	byTable := map[string]*DataMaskTablePlan{}
	order := []string{}
	seen := map[string]bool{}
	domains := map[string]string{}
	for _, rule := range req.Rules {
		if rule.Table == "" || rule.Column == "" {
			dataMaskBlock(&out, `MASK_RULE_INVALID`, `rules`, rule.Table, rule.Column, `Every masking rule needs a table and a column.`)
			continue
		}
		key := rule.Table + "\x00" + rule.Column
		if seen[key] {
			dataMaskBlock(&out, `MASK_RULE_DUPLICATE`, `rules`, rule.Table, rule.Column, `A column has more than one masking rule.`)
			continue
		}
		seen[key] = true
		meta, ok := tables[dataTransferObjectKey(metadata.Driver, metadata.Schema, rule.Table)]
		if !ok || meta.Missing || meta.Table == nil || meta.Table.Table == nil {
			dataMaskBlock(&out, `MASK_TABLE_MISSING`, `table`, rule.Table, rule.Column, `The table is not part of the inspected metadata.`)
			continue
		}
		info := meta.Table.Table
		column, ok := dataMaskColumn(info, rule.Column)
		if !ok {
			dataMaskBlock(&out, `MASK_COLUMN_MISSING`, `table`, rule.Table, rule.Column, `The column is not part of the inspected table.`)
			continue
		}
		tablePlan := byTable[rule.Table]
		if tablePlan == nil {
			tablePlan = &DataMaskTablePlan{Table: rule.Table, Fingerprint: meta.Fingerprint, Columns: []DataMaskColumnPlan{}, Unmasked: []string{}, Issues: []DataTransferIssue{}}
			byTable[rule.Table] = tablePlan
			order = append(order, rule.Table)
		}
		typ := dataSeedColumnType(metadata.Driver, column.Type)
		planColumn := DataMaskColumnPlan{
			Table: rule.Table, Column: rule.Column, Kind: rule.Kind, Domain: rule.Domain,
			Type: column.Type, Family: typ.Family, TypeBits: typ.Bits, TypeMaxLen: typ.MaxLen, TypeScale: typ.Scale,
			Nullable: column.Nullable, Config: rule,
		}
		if reason := dataMaskKeyReason(info, column); reason != "" {
			tablePlan.block(`MASK_KEY_UNSUPPORTED`, rule.Column, reason)
			continue
		}
		if !dataMaskValidateRule(tablePlan, metadata.Driver, info, column, planColumn) {
			continue
		}
		if config := dataMaskDomainConfig(rule); config != "" && rule.Domain != "" {
			if previous, ok := domains[rule.Domain]; ok && previous != config {
				tablePlan.block(`MASK_DOMAIN_CONFLICT`, rule.Column, fmt.Sprintf(`Domain %q is used with different masking settings; one domain must map the same way in every table.`, rule.Domain))
				continue
			}
			domains[rule.Domain] = config
		}
		tablePlan.Columns = append(tablePlan.Columns, planColumn)
	}
	for _, name := range order {
		tablePlan := byTable[name]
		meta := tables[dataTransferObjectKey(metadata.Driver, metadata.Schema, name)]
		if meta.Table != nil && meta.Table.Table != nil {
			masked := map[string]bool{}
			for _, column := range tablePlan.Columns {
				masked[column.Column] = true
			}
			for _, column := range meta.Table.Table.Columns {
				if !masked[column.Name] {
					tablePlan.Unmasked = append(tablePlan.Unmasked, column.Name)
				}
			}
		}
		out.Tables = append(out.Tables, *tablePlan)
	}
	return out
}

// DataMaskBlocked reports whether any rule still has a blocker.
func DataMaskBlocked(assessment DataMaskAssessment) bool {
	if dataTransferHasBlocker(assessment.Issues) {
		return true
	}
	for _, table := range assessment.Tables {
		if dataTransferHasBlocker(table.Issues) {
			return true
		}
	}
	return false
}

// BindDataMaskPlan binds a non-blocked assessment to fingerprints and a digest.
func BindDataMaskPlan(metadata DataSubsetMetadata, req DataMaskRequest) (DataMaskPlan, DataMaskAssessment, error) {
	assessment := AssessDataMask(metadata, req)
	if DataMaskBlocked(assessment) {
		return DataMaskPlan{}, assessment, errors.New(`the masking plan is blocked; resolve the reported issues`)
	}
	plan := DataMaskPlan{Version: dataMaskPlanVersion, MetadataVersion: metadata.Version, Driver: metadata.Driver, Schema: metadata.Schema, Request: assessment.Request, Tables: []DataMaskPlanTable{}}
	for _, table := range assessment.Tables {
		plan.Tables = append(plan.Tables, DataMaskPlanTable{Table: table.Table, Fingerprint: table.Fingerprint, Columns: table.Columns, Unmasked: table.Unmasked})
	}
	digest, err := dataMaskPlanDigest(plan)
	if err != nil {
		return DataMaskPlan{}, assessment, err
	}
	plan.Digest = digest
	return plan, assessment, nil
}

// VerifyDataMaskPlan rechecks a reviewed plan against fresh metadata.
func VerifyDataMaskPlan(plan DataMaskPlan, metadata DataSubsetMetadata) []DataTransferIssue {
	issues := []DataTransferIssue{}
	add := func(code, message string) {
		issues = append(issues, DataTransferIssue{Code: code, Severity: `blocker`, Side: `source`, Scope: `plan`, Message: message})
	}
	if plan.Version != dataMaskPlanVersion {
		add(`PLAN_VERSION`, fmt.Sprintf(`The plan version %d is not supported.`, plan.Version))
	}
	if plan.MetadataVersion != metadata.Version {
		add(`METADATA_VERSION`, fmt.Sprintf(`The plan was reviewed against metadata version %d, not %d.`, plan.MetadataVersion, metadata.Version))
	}
	if plan.Driver != metadata.Driver || plan.Schema != metadata.Schema {
		add(`PLAN_STALE`, `The plan was reviewed against a different driver or schema.`)
	}
	digest, err := dataMaskPlanDigest(plan)
	if err != nil || digest != plan.Digest {
		add(`PLAN_STALE`, `The plan does not match its digest; analyze it again.`)
	}
	for _, table := range plan.Tables {
		meta, ok := dataSubsetMetadataTable(metadata, table.Table)
		if !ok || meta.Missing || meta.Table == nil || meta.Table.Table == nil {
			add(`METADATA_INCOMPLETE`, fmt.Sprintf(`Table %q is missing from the inspected metadata.`, table.Table))
			continue
		}
		if table.Fingerprint != "" && meta.Fingerprint != table.Fingerprint {
			add(`PLAN_STALE`, fmt.Sprintf(`Table %q changed since the plan was reviewed.`, table.Table))
			continue
		}
		for _, column := range table.Columns {
			observed, ok := dataMaskColumn(meta.Table.Table, column.Column)
			if !ok {
				add(`MASK_COLUMN_MISSING`, fmt.Sprintf(`Column %q is missing from table %q.`, column.Column, table.Table))
				continue
			}
			if observed.Type != column.Type {
				add(`PLAN_STALE`, fmt.Sprintf(`Column %q changed type since the plan was reviewed.`, column.Column))
			}
		}
	}
	return issues
}

func dataMaskNormalizeRequest(req DataMaskRequest) DataMaskRequest {
	rules := make([]DataMaskRule, len(req.Rules))
	copy(rules, req.Rules)
	req.Rules = rules
	req.Schema = strings.TrimSpace(req.Schema)
	req.KeyRef = strings.TrimSpace(req.KeyRef)
	for i := range req.Rules {
		rule := &req.Rules[i]
		rule.Table = strings.TrimSpace(rule.Table)
		rule.Column = strings.TrimSpace(rule.Column)
		rule.Kind = strings.ToLower(strings.TrimSpace(rule.Kind))
		rule.Domain = strings.TrimSpace(rule.Domain)
		rule.Charset = strings.ToLower(strings.TrimSpace(rule.Charset))
		rule.Unit = strings.ToLower(strings.TrimSpace(rule.Unit))
		rule.EntityColumn = strings.TrimSpace(rule.EntityColumn)
		if rule.Kind == dataMaskToken && rule.Length == 0 {
			rule.Length = dataMaskDefaultLength
		}
		if rule.Kind == dataMaskToken && rule.Charset == "" {
			rule.Charset = `alnum`
		}
		if rule.Kind == dataMaskSynthetic && rule.Charset == "" {
			rule.Charset = `alnum`
		}
		if rule.Kind == dataMaskDateShift {
			if rule.Days == 0 {
				rule.Days = dataMaskDefaultDays
			}
			if rule.Unit == "" {
				rule.Unit = `day`
			}
		}
	}
	return req
}

func dataMaskValidateRule(table *DataMaskTablePlan, driver string, info *TableInfo, column Column, plan DataMaskColumnPlan) bool {
	typ := dataSeedColumnType(driver, column.Type)
	rule := plan.Config
	switch plan.Kind {
	case dataMaskRedact:
		if rule.Constant == nil {
			table.block(`MASK_RULE_INVALID`, plan.Column, `A redact rule needs a constant value.`)
			return false
		}
		switch typ.Family {
		case `text`, `int`, `decimal`, `float`, `bool`, `uuid`, `date`, `timestamp`:
		default:
			table.block(`MASK_TYPE_UNSUPPORTED`, plan.Column, fmt.Sprintf(`A redact mask does not support the %s type.`, typ.Family))
			return false
		}
		if typ.Family == `text` && typ.MaxLen > 0 && utf8.RuneCountInString(*rule.Constant) > typ.MaxLen {
			table.block(`CONSTANT_INVALID`, plan.Column, fmt.Sprintf(`The value is longer than the column limit of %d characters.`, typ.MaxLen))
			return false
		}
	case dataMaskNull:
		if !column.Nullable {
			table.block(`MASK_NULL_INVALID`, plan.Column, `A NULL mask needs a nullable column.`)
			return false
		}
	case dataMaskToken:
		if rule.Domain == "" {
			table.block(`MASK_DOMAIN_REQUIRED`, plan.Column, `A token rule needs a declared domain so the same value maps the same way across tables.`)
			return false
		}
		if typ.Family != `text` {
			table.block(`MASK_TYPE_UNSUPPORTED`, plan.Column, `A token rule needs a text column; use synthetic for other types.`)
			return false
		}
		if code, message := dataMaskTextShape(typ, rule, dataMaskMinLength, dataMaskDefaultLength); code != "" {
			table.block(code, plan.Column, message)
			return false
		}
	case dataMaskSynthetic:
		switch typ.Family {
		case `text`, `int`, `decimal`, `float`, `bool`, `uuid`, `date`, `timestamp`:
		default:
			table.block(`MASK_TYPE_UNSUPPORTED`, plan.Column, fmt.Sprintf(`A synthetic mask does not support the %s type.`, typ.Family))
			return false
		}
		if typ.Family == `text` {
			if code, message := dataMaskTextShape(typ, rule, 1, dataMaskDefaultSyntheticLength); code != "" {
				table.block(code, plan.Column, message)
				return false
			}
		}
		if code, message := dataMaskSyntheticShape(typ, rule); code != "" {
			table.block(code, plan.Column, message)
			return false
		}
	case dataMaskDateShift:
		if typ.Family != `date` && typ.Family != `timestamp` {
			table.block(`MASK_TYPE_UNSUPPORTED`, plan.Column, `A date shift needs a date or timestamp column.`)
			return false
		}
		if rule.Domain == "" {
			table.block(`MASK_DOMAIN_REQUIRED`, plan.Column, `A date shift needs a declared domain so the same entity shifts the same way across tables.`)
			return false
		}
		if rule.Days <= 0 || rule.Days > dataMaskMaxDays {
			table.block(`MASK_RULE_INVALID`, plan.Column, fmt.Sprintf(`The shift must be between 1 and %d days.`, dataMaskMaxDays))
			return false
		}
		switch rule.Unit {
		case `day`, `hour`, `minute`, `second`:
		default:
			table.block(`MASK_RULE_INVALID`, plan.Column, fmt.Sprintf(`The shift unit %q is not supported.`, rule.Unit))
			return false
		}
		if typ.Family == `date` && rule.Unit != `day` {
			table.block(`MASK_TYPE_UNSUPPORTED`, plan.Column, `A date column shifts by whole days.`)
			return false
		}
		if rule.EntityColumn != "" {
			if _, ok := dataMaskColumn(info, rule.EntityColumn); !ok {
				table.block(`MASK_ENTITY_MISSING`, plan.Column, fmt.Sprintf(`The entity column %q is missing from table %q.`, rule.EntityColumn, plan.Table))
				return false
			}
		}
	default:
		table.block(`MASK_RULE_INVALID`, plan.Column, fmt.Sprintf(`The masking kind %q is not recognized.`, plan.Kind))
		return false
	}
	return true
}

func dataMaskTextShape(typ dataSeedType, rule DataMaskRule, minLength, defaultLength int) (string, string) {
	length := rule.Length
	if length == 0 {
		length = defaultLength
	}
	if length < minLength {
		return `MASK_RULE_INVALID`, fmt.Sprintf(`The token length must be at least %d characters.`, minLength)
	}
	if length > dataMaskMaxLength {
		return `MASK_RULE_INVALID`, fmt.Sprintf(`The token length is limited to %d characters.`, dataMaskMaxLength)
	}
	charset := rule.Charset
	if charset == "" {
		charset = `alnum`
	}
	switch charset {
	case `alnum`, `lower`, `upper`, `digits`, `hex`:
	default:
		return `MASK_RULE_INVALID`, fmt.Sprintf(`The charset %q is not supported.`, charset)
	}
	if !utf8.ValidString(rule.Prefix) || strings.IndexByte(rule.Prefix, 0) >= 0 || !utf8.ValidString(rule.Suffix) || strings.IndexByte(rule.Suffix, 0) >= 0 {
		return `MASK_RULE_INVALID`, `The prefix and suffix must be valid UTF-8 without NUL characters.`
	}
	if typ.MaxLen > 0 && utf8.RuneCountInString(rule.Prefix)+length+utf8.RuneCountInString(rule.Suffix) > typ.MaxLen {
		return `MASK_RULE_INVALID`, fmt.Sprintf(`The value would exceed the column limit of %d characters.`, typ.MaxLen)
	}
	return "", ""
}

func dataMaskKeyReason(info *TableInfo, column Column) string {
	if column.Key || column.AutoInc {
		return fmt.Sprintf(`Column %q is a primary or identity key; R3 masking does not change keys.`, column.Name)
	}
	for _, index := range info.Indexes {
		if !index.Unique && !index.Primary {
			continue
		}
		for _, name := range index.Columns {
			if name == column.Name {
				kind := `unique`
				if index.Primary {
					kind = `primary`
				}
				return fmt.Sprintf(`Column %q is part of the %s key %q; R3 masking does not change keys.`, column.Name, kind, index.Name)
			}
		}
	}
	for _, fk := range info.ForeignKeys {
		for _, name := range fk.Columns {
			if name == column.Name {
				return fmt.Sprintf(`Column %q is part of foreign key %q; R3 masking does not change keys.`, column.Name, fk.Name)
			}
		}
	}
	return ""
}

func dataMaskDomainConfig(rule DataMaskRule) string {
	switch rule.Kind {
	case dataMaskToken:
		return fmt.Sprintf(`token|%s|%d|%s|%s`, rule.Charset, rule.Length, rule.Prefix, rule.Suffix)
	case dataMaskSynthetic:
		length := rule.Length
		if length == 0 {
			length = dataMaskDefaultSyntheticLength
		}
		charset := rule.Charset
		if charset == "" {
			charset = `alnum`
		}
		return fmt.Sprintf(`synthetic|%s|%d|%s|%s|%s|%s|%d`, charset, length, rule.Prefix, rule.Suffix, dataMaskPtr(rule.Min), dataMaskPtr(rule.Max), dataMaskScale(rule.Scale))
	case dataMaskDateShift:
		return fmt.Sprintf(`shift|%s|%d`, rule.Unit, rule.Days)
	}
	return ""
}

func dataMaskColumn(info *TableInfo, name string) (Column, bool) {
	for _, column := range info.Columns {
		if column.Name == name {
			return column, true
		}
	}
	return Column{}, false
}

func dataMaskBlock(out *DataMaskAssessment, code, scope, table, column, message string) {
	out.Issues = append(out.Issues, DataTransferIssue{Code: code, Severity: `blocker`, Side: `source`, Scope: scope, Table: table, Column: column, Message: message})
}

func (t *DataMaskTablePlan) block(code, column, message string) {
	t.Issues = append(t.Issues, DataTransferIssue{Code: code, Severity: `blocker`, Side: `source`, Scope: `mask`, Table: t.Table, Column: column, Message: message})
}

func dataMaskPlanDigest(plan DataMaskPlan) (string, error) {
	plan.Digest = ""
	encoded, err := json.Marshal(plan)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`sha256:%x`, sha256.Sum256(encoded)), nil
}

func dataMaskPtr(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func dataMaskScale(value *int) int {
	if value == nil {
		return -1
	}
	return *value
}
