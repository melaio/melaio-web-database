package dbc

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Subset analysis is the read-only half of FR-DBA.19. It validates a subset
// recipe against inspected catalogs, resolves traversal from real foreign keys
// and binds the result to fingerprints. It reads no rows and writes nothing; a
// bound plan is a review artifact, not a write grant.
const (
	dataSubsetMetadataVersion = 1
	dataSubsetPlanVersion     = 1
	maxDataSubsetTables       = 40
	maxDataSubsetCatalogDepth = 6
	dataSubsetDefaultRows     = 50_000
	dataSubsetMaxRows         = 1_000_000
	dataSubsetDefaultBytes    = 64 << 20
	dataSubsetMaxBytes        = 1 << 30
	dataSubsetDefaultDepth    = 8
	dataSubsetMaxDepth        = 16
	dataSubsetDefaultTimeout  = 60
	dataSubsetMaxTimeout      = 600
)

const (
	dataSubsetIncludeParents  = "include_parents"
	dataSubsetIncludeChildren = "include_children"
	dataSubsetExclude         = "exclude"
)

// DataSubsetRequest is one subset recipe. Roots are read with their filters
// and limits; every other table is reached through a real foreign key.
type DataSubsetRequest struct {
	Schema    string               `json:"schema"`
	Roots     []DataSubsetRoot     `json:"roots"`
	Relations []DataSubsetRelation `json:"relations,omitempty"`
	Caps      DataSubsetCaps       `json:"caps,omitempty"`
}

// DataSubsetRoot selects the root rows. A limit requires a stable order, the
// same rule transfer uses.
type DataSubsetRoot struct {
	Table   string              `json:"table"`
	Filter  *DataTransferFilter `json:"filter,omitempty"`
	Limit   int                 `json:"limit,omitempty"`
	OrderBy []string            `json:"orderBy,omitempty"`
}

// DataSubsetRelation overrides how one foreign key is traversed. From is the
// child table and To is the parent. Name or Columns identify the constraint
// when the pair has more than one; a relation that is not a real foreign key
// is rejected instead of being treated as a constraint.
type DataSubsetRelation struct {
	From    string              `json:"from"`
	To      string              `json:"to"`
	Name    string              `json:"name,omitempty"`
	Columns []string            `json:"columns,omitempty"`
	Mode    string              `json:"mode"`
	Filter  *DataTransferFilter `json:"filter,omitempty"`
	Limit   int                 `json:"limit,omitempty"`
	OrderBy []string            `json:"orderBy,omitempty"`
}

// DataSubsetCaps bounds the closure read. A cap that is reached before the
// closure is complete blocks the plan instead of producing an orphaned set.
type DataSubsetCaps struct {
	MaxRows        int64 `json:"maxRows,omitempty"`
	MaxBytes       int64 `json:"maxBytes,omitempty"`
	MaxDepth       int   `json:"maxDepth,omitempty"`
	TimeoutSeconds int   `json:"timeoutSeconds,omitempty"`
}

// DataSubsetTableMetadata is one inspected table. Missing records confirmed
// absence or an unsupported cross-schema reference, not a failed inspection.
type DataSubsetTableMetadata struct {
	Schema        string         `json:"schema"`
	Name          string         `json:"name"`
	Table         *DataTableInfo `json:"table,omitempty"`
	Missing       bool           `json:"missing,omitempty"`
	MissingReason string         `json:"missingReason,omitempty"`
	Fingerprint   string         `json:"fingerprint,omitempty"`
}

// DataSubsetMetadata is independently observed catalog metadata. It is neither
// a shared snapshot nor permission to read rows.
type DataSubsetMetadata struct {
	Version   int                       `json:"version"`
	Driver    string                    `json:"driver"`
	Schema    string                    `json:"schema"`
	Tables    []DataSubsetTableMetadata `json:"tables"`
	Truncated bool                      `json:"truncated,omitempty"`
	Reason    string                    `json:"reason,omitempty"`
}

// DataSubsetPlanEdge is one traversed foreign key. Mode says which direction
// the closure walks: child to parent, or parent to selected children.
type DataSubsetPlanEdge struct {
	Name          string   `json:"name"`
	From          string   `json:"from"`
	To            string   `json:"to"`
	Columns       []string `json:"columns"`
	ParentColumns []string `json:"parentColumns"`
	Mode          string   `json:"mode"`
	// FilterSQL, FilterArgs, Limit and OrderBy restrict children read for each
	// parent key when Mode is include_children.
	FilterSQL  string   `json:"filterSQL,omitempty"`
	FilterArgs []any    `json:"filterArgs,omitempty"`
	Limit      int      `json:"limit,omitempty"`
	OrderBy    []string `json:"orderBy,omitempty"`
}

// DataSubsetTableAssessment is one table's role and the facts that let it join
// the closure. State is planned only when no blocker remains.
type DataSubsetTableAssessment struct {
	Name      string   `json:"name"`
	Role      string   `json:"role"`
	State     string   `json:"state"`
	Key       []string `json:"key"`
	KeyIndex  string   `json:"keyIndex,omitempty"`
	FilterSQL string   `json:"filterSQL,omitempty"`
	FilterArgs []any   `json:"filterArgs,omitempty"`
	Limit     int      `json:"limit,omitempty"`
	OrderBy   []string `json:"orderBy,omitempty"`
	Parents   []string `json:"parents,omitempty"`
	Children  []string `json:"children,omitempty"`
	Reason    string   `json:"reason"`
	Issues    []DataTransferIssue `json:"issues"`
}

// DataSubsetAssessment is the review of one subset recipe. LoadOrder indexes
// Tables and is empty when the selected relations form a cycle.
type DataSubsetAssessment struct {
	Request   DataSubsetRequest          `json:"request"`
	Caps      DataSubsetCaps             `json:"caps"`
	Tables    []DataSubsetTableAssessment `json:"tables"`
	Edges     []DataSubsetPlanEdge       `json:"edges"`
	LoadOrder []int                      `json:"loadOrder"`
	Cyclic    bool                       `json:"cyclic,omitempty"`
	Issues    []DataTransferIssue        `json:"issues"`
}

// DataSubsetPlan binds an assessment to the metadata it was derived from.
type DataSubsetPlan struct {
	Version         int                   `json:"version"`
	MetadataVersion int                   `json:"metadataVersion"`
	Driver          string                `json:"driver"`
	Schema          string                `json:"schema"`
	Request         DataSubsetRequest     `json:"request"`
	Tables          []DataSubsetPlanTable `json:"tables"`
	Edges           []DataSubsetPlanEdge  `json:"edges"`
	LoadOrder       []int                 `json:"loadOrder"`
	Cyclic          bool                  `json:"cyclic,omitempty"`
	Digest          string                `json:"digest"`
}

// DataSubsetPlanTable records the observed fingerprint a plan binds.
type DataSubsetPlanTable struct {
	Name        string   `json:"name"`
	Role        string   `json:"role"`
	Key         []string `json:"key"`
	KeyIndex    string   `json:"keyIndex,omitempty"`
	Fingerprint string   `json:"fingerprint"`
	FilterSQL   string   `json:"filterSQL,omitempty"`
	FilterArgs  []any    `json:"filterArgs,omitempty"`
	Limit       int      `json:"limit,omitempty"`
	OrderBy     []string `json:"orderBy,omitempty"`
	Reason      string   `json:"reason"`
}

// InspectDataSubset is the metadata phase of subset analysis. It reads only
// catalogs and follows outgoing foreign keys so parent closure can be assessed.
// On error the returned metadata may be partial and must not be treated as a
// completed analysis.
func InspectDataSubset(ctx context.Context, db *DB, schema string, tables []string) (DataSubsetMetadata, error) {
	out := DataSubsetMetadata{Version: dataSubsetMetadataVersion, Tables: []DataSubsetTableMetadata{}}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if db == nil {
		return out, fmt.Errorf("subset metadata requires a database connection")
	}
	switch db.driver {
	case Postgres, MySQL, SQLite:
	default:
		return out, fmt.Errorf("subset metadata for %s is not supported", db.driver)
	}
	if db.driver == SQLite && schema == "" {
		schema = "main"
	}
	if schema == "" {
		return out, fmt.Errorf("subset metadata requires an explicit schema")
	}
	if len(tables) == 0 {
		return out, fmt.Errorf("select at least one table")
	}
	if len(tables) > maxDataSubsetTables {
		return out, fmt.Errorf("subset metadata is limited to %d tables per call", maxDataSubsetTables)
	}
	out.Driver, out.Schema = db.driver, schema
	type pending struct {
		name  string
		depth int
	}
	seen := map[string]bool{}
	queue := []pending{}
	for _, name := range tables {
		if strings.TrimSpace(name) == "" {
			return out, fmt.Errorf("every selected table needs a name")
		}
		key := dataTransferObjectKey(db.driver, schema, name)
		if seen[key] {
			continue
		}
		seen[key] = true
		queue = append(queue, pending{name: name})
	}
	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]
		info, err := db.InspectDataTable(ctx, schema, item.name)
		if err != nil {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			out.Tables = append(out.Tables, DataSubsetTableMetadata{Schema: schema, Name: item.name, Missing: true, MissingReason: err.Error()})
			continue
		}
		entry := DataSubsetTableMetadata{Schema: schema, Name: item.name, Table: &info}
		if info.Table == nil {
			entry.Missing = true
			entry.MissingReason = "The table structure could not be inspected."
		} else {
			entry.Fingerprint, err = dataMetadataFingerprint(db.driver, info)
			if err != nil {
				return out, fmt.Errorf("fingerprint %s.%s: %w", schema, item.name, err)
			}
		}
		out.Tables = append(out.Tables, entry)
		if info.Table == nil {
			continue
		}
		if item.depth >= maxDataSubsetCatalogDepth {
			if len(info.Table.ForeignKeys) > 0 {
				out.Truncated = true
				out.Reason = fmt.Sprintf("The catalog walk stopped at %d levels; parents of %q were not inspected.", maxDataSubsetCatalogDepth, item.name)
			}
			continue
		}
		for _, fk := range info.Table.ForeignKeys {
			refSchema := fk.RefSchema
			if refSchema == "" {
				refSchema = schema
			}
			key := dataTransferObjectKey(db.driver, refSchema, fk.RefTable)
			if seen[key] {
				continue
			}
			if refSchema != schema {
				seen[key] = true
				out.Tables = append(out.Tables, DataSubsetTableMetadata{Schema: refSchema, Name: fk.RefTable, Missing: true, MissingReason: fmt.Sprintf("The relation points at schema %q; subset traversal is limited to one schema.", refSchema)})
				continue
			}
			if len(out.Tables) >= maxDataSubsetTables {
				out.Truncated = true
				out.Reason = fmt.Sprintf("The catalog walk reached %d tables; not every parent could be inspected.", maxDataSubsetTables)
				break
			}
			seen[key] = true
			queue = append(queue, pending{name: fk.RefTable, depth: item.depth + 1})
		}
	}
	return out, nil
}

// AssessDataSubset consumes inspected metadata without querying or modifying
// the database. A load order is returned only when the closure is acyclic.
func AssessDataSubset(metadata DataSubsetMetadata, req DataSubsetRequest) DataSubsetAssessment {
	req = dataSubsetNormalizeRequest(req)
	out := DataSubsetAssessment{Request: req, Tables: []DataSubsetTableAssessment{}, Edges: []DataSubsetPlanEdge{}, Issues: []DataTransferIssue{}}
	out.Caps = dataSubsetCaps(req.Caps, &out)
	req.Caps = out.Caps
	out.Request = req
	driver := metadata.Driver
	if driver == "" {
		dataSubsetBlock(&out, "METADATA_INCOMPLETE", "inspection", "Subset analysis needs inspected catalog metadata.")
		return out
	}
	if req.Schema != "" && req.Schema != metadata.Schema {
		dataSubsetBlock(&out, "SCHEMA_MISMATCH", "inspection", fmt.Sprintf("The request names schema %q but the metadata was inspected for %q.", req.Schema, metadata.Schema))
	}
	if len(req.Roots) == 0 {
		dataSubsetBlock(&out, "SELECTION_REQUIRED", "roots", "Pick at least one root table.")
		return out
	}
	if len(req.Roots) > maxDataSubsetTables {
		dataSubsetBlock(&out, "LIMIT_EXCEEDED", "roots", fmt.Sprintf("A subset is limited to %d root tables.", maxDataSubsetTables))
	}
	if metadata.Truncated {
		reason := metadata.Reason
		if reason == "" {
			reason = "The catalog walk stopped before every parent was inspected."
		}
		dataSubsetBlock(&out, "METADATA_TRUNCATED", "inspection", reason)
	}
	tables := map[string]DataSubsetTableMetadata{}
	for _, table := range metadata.Tables {
		tables[dataTransferObjectKey(driver, table.Schema, table.Name)] = table
	}
	rootRules, validRoots := dataSubsetRoots(metadata, req, tables, &out)
	if len(validRoots) == 0 {
		return out
	}
	resolved := dataSubsetResolveRelations(metadata, req, tables, &out)
	state := &dataSubsetPlanState{driver: driver, schema: metadata.Schema, tables: tables, out: &out, included: map[string]*dataSubsetNode{}, edgeSeen: map[string]bool{}}
	for key := range validRoots {
		state.addNode(key, "root", "Selected as a root table.", 0)
	}
	sort.Slice(state.queue, func(i, j int) bool { return state.included[state.queue[i]].name < state.included[state.queue[j]].name })
	dataSubsetWalk(state, resolved)
	dataSubsetCheckReachable(state, resolved)
	childRules := dataSubsetChildRules(state, resolved)
	dataSubsetAssessTables(state, rootRules, childRules)
	dataSubsetAssessEdges(state)
	dataSubsetOrder(state)
	return out
}

// BindDataSubsetPlan binds a non-blocked assessment to fingerprints and a
// digest. The plan is a review artifact; execution must inspect again.
func BindDataSubsetPlan(metadata DataSubsetMetadata, req DataSubsetRequest) (DataSubsetPlan, DataSubsetAssessment, error) {
	assessment := AssessDataSubset(metadata, req)
	if DataSubsetBlocked(assessment) {
		return DataSubsetPlan{}, assessment, errors.New("the subset plan is blocked; resolve the reported issues")
	}
	plan := DataSubsetPlan{
		Version:         dataSubsetPlanVersion,
		MetadataVersion: metadata.Version,
		Driver:          metadata.Driver,
		Schema:          metadata.Schema,
		Request:         assessment.Request,
		Tables:          make([]DataSubsetPlanTable, 0, len(assessment.Tables)),
		Edges:           assessment.Edges,
		LoadOrder:       assessment.LoadOrder,
		Cyclic:          assessment.Cyclic,
	}
	tables := map[string]DataSubsetTableMetadata{}
	for _, table := range metadata.Tables {
		tables[dataTransferObjectKey(metadata.Driver, table.Schema, table.Name)] = table
	}
	for _, table := range assessment.Tables {
		meta := tables[dataTransferObjectKey(metadata.Driver, metadata.Schema, table.Name)]
		if meta.Fingerprint == "" {
			return DataSubsetPlan{}, assessment, fmt.Errorf("table %q has no fingerprint", table.Name)
		}
		plan.Tables = append(plan.Tables, DataSubsetPlanTable{
			Name: table.Name, Role: table.Role, Key: table.Key, KeyIndex: table.KeyIndex,
			Fingerprint: meta.Fingerprint, FilterSQL: table.FilterSQL, FilterArgs: table.FilterArgs,
			Limit: table.Limit, OrderBy: table.OrderBy, Reason: table.Reason,
		})
	}
	digest, err := dataSubsetPlanDigest(plan)
	if err != nil {
		return DataSubsetPlan{}, assessment, err
	}
	plan.Digest = digest
	return plan, assessment, nil
}

// DataSubsetBlocked reports whether any global or table issue is a blocker.
func DataSubsetBlocked(assessment DataSubsetAssessment) bool {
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

// VerifyDataSubsetPlan rechecks a reviewed plan against fresh metadata.
func VerifyDataSubsetPlan(plan DataSubsetPlan, metadata DataSubsetMetadata) []DataTransferIssue {
	issues := []DataTransferIssue{}
	add := func(code, message string) {
		issues = append(issues, DataTransferIssue{Code: code, Severity: "blocker", Side: "source", Scope: "plan", Message: message})
	}
	if plan.Version != dataSubsetPlanVersion {
		add("PLAN_VERSION", fmt.Sprintf("The plan version %d is not supported.", plan.Version))
	}
	if plan.MetadataVersion != metadata.Version {
		add("METADATA_VERSION", fmt.Sprintf("The plan was reviewed against metadata version %d, not %d.", plan.MetadataVersion, metadata.Version))
	}
	if plan.Driver != metadata.Driver || plan.Schema != metadata.Schema {
		add("PLAN_STALE", "The plan was reviewed against a different driver or schema.")
	}
	tables := map[string]DataSubsetTableMetadata{}
	for _, table := range metadata.Tables {
		tables[dataTransferObjectKey(metadata.Driver, table.Schema, table.Name)] = table
	}
	for _, table := range plan.Tables {
		meta, ok := tables[dataTransferObjectKey(metadata.Driver, metadata.Schema, table.Name)]
		if !ok || meta.Missing {
			add("TABLE_MISSING", fmt.Sprintf("Table %q is no longer available.", table.Name))
			continue
		}
		if meta.Fingerprint != table.Fingerprint {
			add("PLAN_STALE", fmt.Sprintf("Table %q changed since the plan was reviewed.", table.Name))
		}
	}
	digest, err := dataSubsetPlanDigest(plan)
	if err != nil || digest != plan.Digest {
		add("PLAN_STALE", "The reviewed plan was changed.")
	}
	return issues
}

type dataSubsetNode struct {
	name   string
	role   string
	reason string
	depth  int
}

type dataSubsetPlanState struct {
	driver   string
	schema   string
	tables   map[string]DataSubsetTableMetadata
	out      *DataSubsetAssessment
	included map[string]*dataSubsetNode
	edges    []DataSubsetPlanEdge
	edgeSeen map[string]bool
	queue    []string
}

func (s *dataSubsetPlanState) block(code, scope, message string) {
	dataSubsetBlock(s.out, code, scope, message)
}

func (s *dataSubsetPlanState) addNode(key, role, reason string, depth int) bool {
	if _, ok := s.included[key]; ok {
		return true
	}
	if len(s.included) >= maxDataSubsetTables {
		s.block("CAP_TABLES", "subset", fmt.Sprintf("The subset is limited to %d tables; narrow the roots or relations.", maxDataSubsetTables))
		return false
	}
	if depth > s.out.Caps.MaxDepth {
		s.block("CAP_DEPTH", "subset", fmt.Sprintf("Relation traversal is limited to %d levels; narrow the roots or raise the cap.", s.out.Caps.MaxDepth))
		return false
	}
	meta, ok := s.tables[key]
	if !ok || meta.Table == nil || meta.Table.Table == nil {
		return false
	}
	s.included[key] = &dataSubsetNode{name: meta.Name, role: role, reason: reason, depth: depth}
	s.queue = append(s.queue, key)
	return true
}

func (s *dataSubsetPlanState) addEdge(edge DataSubsetPlanEdge) {
	key := dataSubsetEdgeKey(
		dataTransferObjectKey(s.driver, s.schema, edge.From),
		dataTransferObjectKey(s.driver, s.schema, edge.To),
		edge.Name,
	) + "\x00" + edge.Mode
	if s.edgeSeen[key] {
		return
	}
	s.edgeSeen[key] = true
	s.edges = append(s.edges, edge)
}

type dataSubsetResolvedRelation struct {
	rel     DataSubsetRelation
	fk      ForeignKey
	fromKey string
	toKey   string
}

func dataSubsetRoots(metadata DataSubsetMetadata, req DataSubsetRequest, tables map[string]DataSubsetTableMetadata, out *DataSubsetAssessment) (map[string]DataSubsetRoot, map[string]bool) {
	rules := map[string]DataSubsetRoot{}
	valid := map[string]bool{}
	for _, root := range req.Roots {
		if strings.TrimSpace(root.Table) == "" {
			dataSubsetBlock(out, "ROOT_INVALID", "roots", "Every root needs a table name.")
			continue
		}
		key := dataTransferObjectKey(metadata.Driver, metadata.Schema, root.Table)
		if _, dup := rules[key]; dup {
			dataSubsetBlock(out, "ROOT_DUPLICATE", "roots", fmt.Sprintf("Root table %q is selected more than once.", root.Table))
			continue
		}
		meta, ok := tables[key]
		switch {
		case !ok:
			dataSubsetBlock(out, "TABLE_NOT_INSPECTED", "inspection", fmt.Sprintf("Root table %q was not inspected.", root.Table))
			continue
		case meta.Missing:
			dataSubsetBlock(out, "TABLE_MISSING", "inspection", fmt.Sprintf("Root table %q is unavailable: %s", root.Table, meta.MissingReason))
			continue
		case meta.Table == nil || meta.Table.Table == nil:
			dataSubsetBlock(out, "METADATA_INCOMPLETE", "inspection", fmt.Sprintf("Root table %q has no inspected structure.", root.Table))
			continue
		case meta.Table.Table.Kind != "table":
			dataSubsetBlock(out, "TABLE_KIND_UNSUPPORTED", "inspection", fmt.Sprintf("Root %q is a %s; subset traversal needs a table.", root.Table, meta.Table.Table.Kind))
			continue
		}
		rules[key] = root
		valid[key] = true
	}
	return rules, valid
}

func dataSubsetResolveRelations(metadata DataSubsetMetadata, req DataSubsetRequest, tables map[string]DataSubsetTableMetadata, out *DataSubsetAssessment) []dataSubsetResolvedRelation {
	resolved := []dataSubsetResolvedRelation{}
	seen := map[string]bool{}
	for _, rel := range req.Relations {
		if strings.TrimSpace(rel.From) == "" || strings.TrimSpace(rel.To) == "" {
			dataSubsetBlock(out, "RELATION_INVALID", "relations", "Every relation needs a child (from) and a parent (to) table.")
			continue
		}
		switch rel.Mode {
		case dataSubsetExclude:
			if rel.Filter != nil || rel.Limit != 0 || len(rel.OrderBy) != 0 {
				dataSubsetBlock(out, "RELATION_FILTER_INVALID", "relations", fmt.Sprintf("Excluded relation %s → %s cannot carry a filter or limit.", rel.From, rel.To))
			}
		case dataSubsetIncludeParents:
			if rel.Filter != nil || rel.Limit != 0 || len(rel.OrderBy) != 0 {
				dataSubsetBlock(out, "RELATION_FILTER_INVALID", "relations", fmt.Sprintf("Relation %s → %s is parent closure; a parent cannot be filtered or limited.", rel.From, rel.To))
			}
		case dataSubsetIncludeChildren:
		default:
			dataSubsetBlock(out, "RELATION_MODE_INVALID", "relations", fmt.Sprintf("Relation %s → %s has unknown mode %q.", rel.From, rel.To, rel.Mode))
			continue
		}
		fromKey := dataTransferObjectKey(metadata.Driver, metadata.Schema, rel.From)
		toKey := dataTransferObjectKey(metadata.Driver, metadata.Schema, rel.To)
		fromMeta, ok := tables[fromKey]
		if !ok || fromMeta.Table == nil || fromMeta.Table.Table == nil {
			dataSubsetBlock(out, "RELATION_UNKNOWN_TABLE", "relations", fmt.Sprintf("Relation %q → %q names a table that was not inspected.", rel.From, rel.To))
			continue
		}
		matches := []ForeignKey{}
		for _, fk := range fromMeta.Table.Table.ForeignKeys {
			refSchema := fk.RefSchema
			if refSchema == "" {
				refSchema = metadata.Schema
			}
			if dataTransferObjectKey(metadata.Driver, refSchema, fk.RefTable) != toKey {
				continue
			}
			if rel.Name != "" && fk.Name != rel.Name {
				continue
			}
			if len(rel.Columns) > 0 && !dataTransferSameColumnSet(fk.Columns, rel.Columns) {
				continue
			}
			matches = append(matches, fk)
		}
		switch len(matches) {
		case 0:
			dataSubsetBlock(out, "RELATION_UNKNOWN", "relations", fmt.Sprintf("No foreign key from %q to %q matches the relation; a name-column relation must be declared as a real constraint.", rel.From, rel.To))
			continue
		case 1:
		default:
			dataSubsetBlock(out, "RELATION_AMBIGUOUS", "relations", fmt.Sprintf("%q has more than one foreign key to %q; name the constraint or its child columns.", rel.From, rel.To))
			continue
		}
		fk := matches[0]
		edgeKey := dataSubsetEdgeKey(fromKey, toKey, fk.Name)
		if seen[edgeKey] {
			dataSubsetBlock(out, "RELATION_DUPLICATE", "relations", fmt.Sprintf("Foreign key %q is declared more than once.", fk.Name))
			continue
		}
		seen[edgeKey] = true
		resolved = append(resolved, dataSubsetResolvedRelation{rel: rel, fk: fk, fromKey: fromKey, toKey: toKey})
	}
	return resolved
}

func dataSubsetWalk(state *dataSubsetPlanState, resolved []dataSubsetResolvedRelation) {
	byEdge := map[string]int{}
	for i, rr := range resolved {
		byEdge[dataSubsetEdgeKey(rr.fromKey, rr.toKey, rr.fk.Name)] = i
	}
	for len(state.queue) > 0 {
		key := state.queue[0]
		state.queue = state.queue[1:]
		node := state.included[key]
		meta := state.tables[key]
		if meta.Table == nil || meta.Table.Table == nil {
			continue
		}
		for _, fk := range meta.Table.Table.ForeignKeys {
			refSchema := fk.RefSchema
			if refSchema == "" {
				refSchema = state.schema
			}
			toKey := dataTransferObjectKey(state.driver, refSchema, fk.RefTable)
			edgeKey := dataSubsetEdgeKey(key, toKey, fk.Name)
			if idx, ok := byEdge[edgeKey]; ok && resolved[idx].rel.Mode == dataSubsetExclude {
				state.block("RELATION_EXCLUDES_PARENT", "relations", fmt.Sprintf("Foreign key %q from %q is excluded; the included child rows would reference parents outside the subset.", fk.Name, node.name))
				continue
			}
			edge := DataSubsetPlanEdge{
				Name: fk.Name, From: node.name, To: fk.RefTable,
				Columns:       append([]string(nil), fk.Columns...),
				ParentColumns: append([]string(nil), fk.RefColumns...),
				Mode:          dataSubsetIncludeParents,
			}
			if toKey == key {
				edge.To = node.name
				state.addEdge(edge)
				continue
			}
			parentMeta, ok := state.tables[toKey]
			if !ok || parentMeta.Missing || parentMeta.Table == nil || parentMeta.Table.Table == nil {
				reason := "the table was not inspected"
				if ok && parentMeta.MissingReason != "" {
					reason = parentMeta.MissingReason
				}
				state.block("RELATION_PARENT_MISSING", "relations", fmt.Sprintf("Parent %q of %q is unavailable: %s.", fk.RefTable, node.name, reason))
				continue
			}
			if !state.addNode(toKey, "parent", fmt.Sprintf("Parent of %s through %s.", node.name, fk.Name), node.depth+1) {
				continue
			}
			edge.To = parentMeta.Name
			state.addEdge(edge)
		}
		for _, rr := range resolved {
			if rr.rel.Mode != dataSubsetIncludeChildren || rr.toKey != key {
				continue
			}
			childMeta, ok := state.tables[rr.fromKey]
			if !ok || childMeta.Missing || childMeta.Table == nil || childMeta.Table.Table == nil {
				state.block("RELATION_CHILD_MISSING", "relations", fmt.Sprintf("Child %q of %q is unavailable.", rr.rel.From, node.name))
				continue
			}
			if !state.addNode(rr.fromKey, "child", fmt.Sprintf("Children of %s through %s, as selected.", node.name, rr.fk.Name), node.depth+1) {
				continue
			}
			state.addEdge(DataSubsetPlanEdge{
				Name: rr.fk.Name, From: childMeta.Name, To: node.name,
				Columns:       append([]string(nil), rr.fk.Columns...),
				ParentColumns: append([]string(nil), rr.fk.RefColumns...),
				Mode:          dataSubsetIncludeChildren,
			})
		}
	}
}

func dataSubsetCheckReachable(state *dataSubsetPlanState, resolved []dataSubsetResolvedRelation) {
	for _, rr := range resolved {
		if rr.rel.Mode == dataSubsetExclude {
			continue
		}
		if _, ok := state.included[rr.fromKey]; !ok {
			state.block("RELATION_UNREACHABLE", "relations", fmt.Sprintf("%q is not reachable from the selected roots.", rr.rel.From))
		}
		if _, ok := state.included[rr.toKey]; !ok {
			state.block("RELATION_UNREACHABLE", "relations", fmt.Sprintf("%q is not reachable from the selected roots.", rr.rel.To))
		}
	}
}

func dataSubsetChildRules(state *dataSubsetPlanState, resolved []dataSubsetResolvedRelation) map[string]DataSubsetRelation {
	rules := map[string]DataSubsetRelation{}
	for _, rr := range resolved {
		if rr.rel.Mode != dataSubsetIncludeChildren {
			continue
		}
		if _, dup := rules[rr.fromKey]; dup {
			state.block("RELATION_CHILD_CONFLICT", "relations", fmt.Sprintf("%q is selected as children of more than one parent; one child rule per table is supported.", rr.rel.From))
			continue
		}
		rules[rr.fromKey] = rr.rel
	}
	for key := range rules {
		if node, ok := state.included[key]; ok && node.role == "root" {
			state.block("ROLE_CONFLICT", "relations", fmt.Sprintf("%q is both a root and a child selection; use one filter per table.", node.name))
		}
	}
	return rules
}

func dataSubsetAssessTables(state *dataSubsetPlanState, rootRules map[string]DataSubsetRoot, childRules map[string]DataSubsetRelation) {
	keys := make([]string, 0, len(state.included))
	for key := range state.included {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := state.included[keys[i]], state.included[keys[j]]
		if a.depth != b.depth {
			return a.depth < b.depth
		}
		return a.name < b.name
	})
	for _, key := range keys {
		node := state.included[key]
		meta := state.tables[key]
		table := DataSubsetTableAssessment{Name: node.name, Role: node.role, State: "planned", Reason: node.reason}
		if meta.Table == nil || meta.Table.Table == nil {
			table.block("METADATA_INCOMPLETE", "inspection", "", "The table structure is unavailable.")
		} else {
			columns, indexName, capability := dataSubsetStableKey(state.driver, *meta.Table)
			if capability.Status != DataSupported {
				code := capability.Code
				if code == "" {
					code = "KEY_UNSTABLE"
				}
				table.block(code, "key", "", capability.Reason)
			} else {
				table.Key, table.KeyIndex = columns, indexName
			}
			if meta.Fingerprint == "" {
				table.block("METADATA_INCOMPLETE", "inspection", "", "The table fingerprint is unavailable; inspect it again.")
			}
			var filter *DataTransferFilter
			var limit int
			var orderBy []string
			if node.role == "root" {
				if rule, ok := rootRules[key]; ok {
					filter, limit, orderBy = rule.Filter, rule.Limit, rule.OrderBy
				}
			}
			if node.role == "child" {
				if rule, ok := childRules[key]; ok {
					filter, limit, orderBy = rule.Filter, rule.Limit, rule.OrderBy
				}
			}
			scratch := DataTransferTableAssessment{SourceName: node.name}
			assessDataTransferFilter(&scratch, state.driver, *meta.Table, filter)
			assessDataTransferRowLimit(&scratch, state.driver, *meta.Table, DataTransferTableRule{Limit: limit, OrderBy: orderBy})
			table.FilterSQL, table.FilterArgs = scratch.FilterSQL, scratch.FilterArgs
			table.Limit, table.OrderBy = limit, orderBy
			for _, issue := range scratch.Issues {
				if issue.Table == "" {
					issue.Table = node.name
				}
				table.Issues = append(table.Issues, issue)
			}
		}
		for _, edge := range state.edges {
			if edge.From == node.name && edge.Mode == dataSubsetIncludeParents {
				table.Parents = dataSubsetAppendUnique(table.Parents, edge.To)
			}
			if edge.To == node.name && edge.Mode == dataSubsetIncludeChildren {
				table.Children = dataSubsetAppendUnique(table.Children, edge.From)
			}
		}
		if dataTransferHasBlocker(table.Issues) {
			table.State = "blocked"
		}
		state.out.Tables = append(state.out.Tables, table)
	}
}

func dataSubsetAssessEdges(state *dataSubsetPlanState) {
	index := map[string]int{}
	for i, table := range state.out.Tables {
		index[table.Name] = i
	}
	attach := func(name string, issue DataTransferIssue) {
		i, ok := index[name]
		if !ok {
			return
		}
		state.out.Tables[i].Issues = append(state.out.Tables[i].Issues, issue)
		if issue.Severity == "blocker" {
			state.out.Tables[i].State = "blocked"
		}
	}
	for i := range state.edges {
		edge := &state.edges[i]
		childMeta, ok := state.tables[dataTransferObjectKey(state.driver, state.schema, edge.From)]
		if !ok || childMeta.Table == nil || childMeta.Table.Table == nil {
			continue
		}
		parentMeta, ok := state.tables[dataTransferObjectKey(state.driver, state.schema, edge.To)]
		if !ok || parentMeta.Table == nil || parentMeta.Table.Table == nil {
			continue
		}
		childColumns := map[string]Column{}
		for _, column := range childMeta.Table.Table.Columns {
			childColumns[column.Name] = column
		}
		parentColumns := map[string]Column{}
		for _, column := range parentMeta.Table.Table.Columns {
			parentColumns[column.Name] = column
		}
		valid := true
		if len(edge.Columns) == 0 || len(edge.Columns) != len(edge.ParentColumns) {
			attach(edge.From, DataTransferIssue{Code: "RELATION_COLUMNS_INVALID", Severity: "blocker", Side: "source", Scope: "relation", Table: edge.From, Message: fmt.Sprintf("Foreign key %q does not map child columns to parent columns.", edge.Name)})
			valid = false
		}
		for _, name := range edge.Columns {
			if column, ok := childColumns[name]; !ok || column.Type == "" {
				attach(edge.From, DataTransferIssue{Code: "RELATION_COLUMNS_INVALID", Severity: "blocker", Side: "source", Scope: "relation", Table: edge.From, Column: name, Message: fmt.Sprintf("Child column %q is missing or has no inspected type.", name)})
				valid = false
			}
		}
		for _, name := range edge.ParentColumns {
			if column, ok := parentColumns[name]; !ok || column.Type == "" {
				attach(edge.From, DataTransferIssue{Code: "RELATION_COLUMNS_INVALID", Severity: "blocker", Side: "source", Scope: "relation", Table: edge.To, Column: name, Message: fmt.Sprintf("Parent column %q is missing or has no inspected type.", name)})
				valid = false
			}
		}
		if valid {
			if _, _, capability := dataTransferUniqueKey(state.driver, *parentMeta.Table, edge.ParentColumns); capability.Status != DataSupported {
				code := capability.Code
				if code == "" {
					code = "RELATION_KEY_INVALID"
				}
				attach(edge.From, DataTransferIssue{Code: code, Severity: "blocker", Side: "source", Scope: "relation", Table: edge.To, Message: fmt.Sprintf("Parent key %s on %q cannot be looked up uniquely: %s", strings.Join(edge.ParentColumns, ", "), edge.To, capability.Reason)})
			}
		}
		if edge.Mode == dataSubsetIncludeChildren {
			if i, ok := index[edge.From]; ok {
				table := state.out.Tables[i]
				edge.FilterSQL, edge.FilterArgs = table.FilterSQL, table.FilterArgs
				edge.Limit, edge.OrderBy = table.Limit, table.OrderBy
			}
		}
	}
	state.out.Edges = state.edges
}

func dataSubsetOrder(state *dataSubsetPlanState) {
	names := make([]string, 0, len(state.out.Tables))
	index := map[string]int{}
	for i, table := range state.out.Tables {
		names = append(names, table.Name)
		index[table.Name] = i
	}
	parents := make([]map[int]bool, len(names))
	for _, edge := range state.edges {
		child, ok := index[edge.From]
		if !ok {
			continue
		}
		parent, ok := index[edge.To]
		if !ok {
			continue
		}
		if parents[child] == nil {
			parents[child] = map[int]bool{}
		}
		parents[child][parent] = true
	}
	order, cyclic := dataSubsetTopo(names, parents)
	state.out.LoadOrder = order
	state.out.Cyclic = cyclic
	if cyclic {
		state.out.Issues = append(state.out.Issues, DataTransferIssue{Code: "SUBSET_CYCLE", Severity: "info", Side: "source", Scope: "relations", Message: "The selected relations form a cycle; selection uses a visited set, and the target must accept the resulting load order."})
	}
}

func dataSubsetTopo(names []string, parents []map[int]bool) ([]int, bool) {
	remaining := make([]int, len(names))
	children := make([][]int, len(names))
	for i := range names {
		remaining[i] = len(parents[i])
		for parent := range parents[i] {
			children[parent] = append(children[parent], i)
		}
	}
	ready := []int{}
	for i := range names {
		if remaining[i] == 0 {
			ready = append(ready, i)
		}
	}
	order := []int{}
	for len(ready) > 0 {
		sort.Ints(ready)
		next := ready[0]
		ready = ready[1:]
		order = append(order, next)
		for _, child := range children[next] {
			remaining[child]--
			if remaining[child] == 0 {
				ready = append(ready, child)
			}
		}
	}
	return order, len(order) != len(names)
}

func dataSubsetStableKey(driver string, info DataTableInfo) ([]string, string, DataCapability) {
	if info.Table == nil {
		return nil, "", dataUnknown("Table metadata is unavailable.")
	}
	columns := map[string]Column{}
	for _, column := range info.Table.Columns {
		columns[column.Name] = column
	}
	candidates := []Index{}
	for _, index := range info.Table.Indexes {
		if (index.Primary || index.Unique) && len(index.Columns) > 0 {
			candidates = append(candidates, index)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].Primary && !candidates[j].Primary })
	unknown := false
	for _, index := range candidates {
		usable := true
		for _, name := range index.Columns {
			column, ok := columns[name]
			if !ok || column.Nullable {
				usable = false
				break
			}
		}
		if !usable {
			continue
		}
		_, _, capability := dataTransferUniqueKey(driver, info, index.Columns)
		if capability.Status == DataSupported {
			return index.Columns, index.Name, capability
		}
		if capability.Status == DataUnknown {
			unknown = true
		}
	}
	if unknown {
		return nil, "", dataUnknown("Unique key metadata needed to identify rows is incomplete; inspect the table again.")
	}
	return nil, "", DataCapability{Status: DataUnsupported, Code: "KEY_UNSTABLE", Reason: "No NOT NULL primary key or unique constraint can identify a row; relation traversal needs a stable key."}
}

func dataSubsetCaps(in DataSubsetCaps, out *DataSubsetAssessment) DataSubsetCaps {
	caps := in
	if caps.MaxRows == 0 {
		caps.MaxRows = dataSubsetDefaultRows
	}
	if caps.MaxRows < 0 || caps.MaxRows > dataSubsetMaxRows {
		dataSubsetBlock(out, "CAP_INVALID", "caps", fmt.Sprintf("maxRows must be between 1 and %d.", dataSubsetMaxRows))
		caps.MaxRows = dataSubsetDefaultRows
	}
	if caps.MaxBytes == 0 {
		caps.MaxBytes = dataSubsetDefaultBytes
	}
	if caps.MaxBytes < 0 || caps.MaxBytes > dataSubsetMaxBytes {
		dataSubsetBlock(out, "CAP_INVALID", "caps", fmt.Sprintf("maxBytes must be between 1 and %d.", dataSubsetMaxBytes))
		caps.MaxBytes = dataSubsetDefaultBytes
	}
	if caps.MaxDepth == 0 {
		caps.MaxDepth = dataSubsetDefaultDepth
	}
	if caps.MaxDepth < 1 || caps.MaxDepth > dataSubsetMaxDepth {
		dataSubsetBlock(out, "CAP_INVALID", "caps", fmt.Sprintf("maxDepth must be between 1 and %d.", dataSubsetMaxDepth))
		caps.MaxDepth = dataSubsetDefaultDepth
	}
	if caps.TimeoutSeconds == 0 {
		caps.TimeoutSeconds = dataSubsetDefaultTimeout
	}
	if caps.TimeoutSeconds < 1 || caps.TimeoutSeconds > dataSubsetMaxTimeout {
		dataSubsetBlock(out, "CAP_INVALID", "caps", fmt.Sprintf("timeoutSeconds must be between 1 and %d.", dataSubsetMaxTimeout))
		caps.TimeoutSeconds = dataSubsetDefaultTimeout
	}
	return caps
}

func dataSubsetNormalizeRequest(req DataSubsetRequest) DataSubsetRequest {
	for i := range req.Relations {
		if req.Relations[i].Mode == "" {
			req.Relations[i].Mode = dataSubsetIncludeParents
		}
	}
	return req
}

func dataSubsetPlanDigest(plan DataSubsetPlan) (string, error) {
	plan.Digest = ""
	encoded, err := json.Marshal(plan)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(encoded)), nil
}

func dataSubsetEdgeKey(from, to, name string) string {
	return from + "\x00" + to + "\x00" + name
}

func dataSubsetAppendUnique(list []string, value string) []string {
	for _, item := range list {
		if item == value {
			return list
		}
	}
	return append(list, value)
}

func dataSubsetBlock(out *DataSubsetAssessment, code, scope, message string) {
	out.Issues = append(out.Issues, DataTransferIssue{Code: code, Severity: "blocker", Side: "source", Scope: scope, Message: message})
}

func (t *DataSubsetTableAssessment) block(code, scope, column, message string) {
	t.Issues = append(t.Issues, DataTransferIssue{Code: code, Severity: "blocker", Side: "source", Scope: scope, Table: t.Name, Column: column, Message: message})
}
