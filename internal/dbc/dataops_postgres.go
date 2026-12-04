package dbc

import (
	"context"
	"fmt"
)

// Privilege flags describe ACL observations, not whether an operation will
// succeed. Nil flags and missing map entries are unknown. Inspection reports
// completeness of this snapshot; execution must check its own role, session,
// DDL ownership and privileges required by expressions or trigger functions.
type DataPostgresPrivileges struct {
	Inspection   DataCapability                         `json:"inspection"`
	Role         string                                 `json:"role"`
	SessionUser  string                                 `json:"sessionUser"`
	ReadOnly     *bool                                  `json:"readOnly,omitempty"`
	SchemaUsage  *bool                                  `json:"schemaUsage,omitempty"`
	SchemaCreate *bool                                  `json:"schemaCreate,omitempty"`
	Select       *bool                                  `json:"select,omitempty"`
	Insert       *bool                                  `json:"insert,omitempty"`
	Update       *bool                                  `json:"update,omitempty"`
	Delete       *bool                                  `json:"delete,omitempty"`
	Columns      map[string]DataPostgresColumnPrivileges `json:"columns"`
	Sequences    map[string]DataPostgresSequencePrivileges `json:"sequences"`
}

type DataPostgresColumnPrivileges struct {
	Select *bool `json:"select,omitempty"`
	Insert *bool `json:"insert,omitempty"`
	Update *bool `json:"update,omitempty"`
}

// Sequences contains only sequences owned by the inspected table's columns.
// Defaults and functions may reference other objects; their privileges are
// outside this snapshot and must not be inferred from an empty map.
type DataPostgresSequencePrivileges struct {
	Select *bool `json:"select,omitempty"`
	Usage  *bool `json:"usage,omitempty"`
	Update *bool `json:"update,omitempty"`
}

// DataPostgresIdentity retains catalog observations from one statement.
// Identifiers remain strings to avoid losing precision through JSON. Physical
// replicas and clones can share system identifiers and catalog OIDs, and OIDs
// can eventually be reused; these facts are not a physical-server certificate.
type DataPostgresIdentity struct {
	Inspection       DataCapability `json:"inspection"`
	SystemIdentifier *string        `json:"systemIdentifier,omitempty"`
	Database         string         `json:"database"`
	DatabaseOID      string         `json:"databaseOid"`
	Schema           string         `json:"schema"`
	Table            string         `json:"table"`
	RelationOID      string         `json:"relationOid"`
	InRecovery       *bool          `json:"inRecovery,omitempty"`
}

// DataPostgresIndex retains properties outside the generic key terms.
// Nil flags are unknown; comments retain their catalog values.
type DataPostgresIndex struct {
	CustomOptions     *bool   `json:"customOptions,omitempty"`
	ExplicitTablespace *bool  `json:"explicitTablespace,omitempty"`
	Comment           *string `json:"comment,omitempty"`
	ConstraintComment *string `json:"constraintComment,omitempty"`
	// UniqueConstraint reports whether the index backs a UNIQUE constraint.
	// Constraint-backed indexes require constraint recreation, not index DDL.
	UniqueConstraint *bool `json:"uniqueConstraint,omitempty"`
}

// DataPostgresTable describes table properties relevant to recreation.
// A supported inspection means these observations were read, not that the
// table can be cloned or its ownership and grants reproduced.
type DataPostgresTable struct {
	Inspection      DataCapability `json:"inspection"`
	Persistence     string         `json:"persistence"`
	AccessMethod    string         `json:"accessMethod"`
	CustomOptions   *bool          `json:"customOptions,omitempty"`
	Typed           *bool          `json:"typed,omitempty"`
	HasRules        *bool          `json:"hasRules,omitempty"`
	HasPolicies     *bool          `json:"hasPolicies,omitempty"`
	ReplicaIdentity string         `json:"replicaIdentity"`
	Comment         *string        `json:"comment,omitempty"`
}

func (d *DB) inspectPostgresData(ctx context.Context, out *DataTableInfo) {
	t, c := out.Table, &out.Capabilities
	rel := d.qualified(t.Schema, t.Name)
	rows, err := d.maps(ctx, `SELECT n.nspname AS schema_name, r.relname AS name,
		r.relkind::text AS kind, r.relpersistence::text AS persistence, r.relrowsecurity AS row_security,
		(SELECT am.amname FROM pg_catalog.pg_am am WHERE am.oid = r.relam) AS access_method,
		r.reloptions IS NOT NULL AS custom_options, r.reloftype <> 0 AS typed,
		r.relreplident::text AS replica_identity, obj_description(r.oid, 'pg_class') AS table_comment,
		EXISTS (SELECT 1 FROM pg_catalog.pg_rewrite rw WHERE rw.ev_class = r.oid) AS has_rules,
		EXISTS (SELECT 1 FROM pg_catalog.pg_policy po WHERE po.polrelid = r.oid) AS has_policies,
		EXISTS (SELECT 1 FROM pg_inherits WHERE inhrelid = r.oid OR inhparent = r.oid) AS inheritance,
		EXISTS (SELECT 1 FROM pg_constraint co WHERE co.conrelid = r.oid
			AND (co.contype = 'x' OR COALESCE((to_jsonb(co)->>'conperiod')::boolean, false))) AS special_constraints
		FROM pg_class r JOIN pg_namespace n ON n.oid = r.relnamespace
		WHERE r.oid = $1::text::regclass`, rel)
	if err != nil || len(rows) != 1 {
		c.Inspection = dataUnknown("PostgreSQL relation properties could not be verified.")
		return
	}
	r := rows[0]
	t.Schema, t.Name = str(r["schema_name"]), str(r["name"])
	properties := &DataPostgresTable{
		Inspection:      dataUnknown("PostgreSQL table recreation properties are incomplete."),
		Persistence:     str(r["persistence"]),
		AccessMethod:    str(r["access_method"]),
		CustomOptions:   dataBool(r["custom_options"]),
		Typed:           dataBool(r["typed"]),
		HasRules:        dataBool(r["has_rules"]),
		HasPolicies:     dataBool(r["has_policies"]),
		ReplicaIdentity: str(r["replica_identity"]),
		Comment:         dataText(r["table_comment"]),
	}
	if properties.Persistence != "" && properties.AccessMethod != "" && properties.ReplicaIdentity != "" && properties.CustomOptions != nil && properties.Typed != nil && properties.HasRules != nil && properties.HasPolicies != nil {
		properties.Inspection = dataSupported("Persistence, access method, table options, typed-table status, rules, policies, replica identity and table comment were read from PostgreSQL catalogs.")
	}
	out.PostgresTable = properties
	if str(r["kind"]) != "r" || str(r["persistence"]) == "t" || truthy(r["inheritance"]) || truthy(r["row_security"]) || truthy(r["special_constraints"]) {
		c.Inspection = dataUnsupported("Partitioned, inherited, foreign, temporary, row-security or exclusion/temporal-constrained tables require additional operation support.")
		return
	}
	c.Inspection = dataSupported("PostgreSQL catalog inspection is available; each scope reports its own completeness.")
	c.MetadataVisibility = dataSupported("These pg_catalog inventories are not filtered by per-table or per-column grants; individual reads still report their own failures.")
	c.Transactions = dataSupported("The object is an ordinary PostgreSQL table with transactional DML and DDL; write permission is checked separately.")
	out.Transactions = &DataTransactions{DML: c.Transactions, DDL: c.Transactions}
	c.DatabaseIdentity = dataUnknown("The PostgreSQL cluster and database identity have not been verified.")
	c.Permissions = dataUnknown("Table, schema and sequence privileges must be checked for the selected operation and execution role.")
	d.inspectPostgresDataColumns(ctx, out)
	d.inspectPostgresDataIndexes(ctx, out)
	d.inspectPostgresDataConstraints(ctx, out)
	d.inspectPostgresDataTriggers(ctx, out)
	d.inspectPostgresDataIdentity(ctx, out)
	d.inspectPostgresDataPrivileges(ctx, out)
}

func (d *DB) inspectPostgresDataIdentity(ctx context.Context, out *DataTableInfo) {
	out.PostgresIdentity = nil
	out.Capabilities.DatabaseIdentity = dataUnknown("PostgreSQL catalog identity observations could not be read.")
	t := out.Table
	const query = `SELECT %s AS system_identifier,
		db.datname AS database_name, db.oid::text AS database_oid,
		n.nspname AS schema_name, r.relname AS table_name, r.oid::text AS relation_oid,
		pg_is_in_recovery() AS in_recovery
		FROM pg_catalog.pg_database db CROSS JOIN pg_catalog.pg_class r
		JOIN pg_catalog.pg_namespace n ON n.oid = r.relnamespace
		WHERE db.datname = current_database() AND r.oid = $1::text::regclass`
	rel := d.qualified(t.Schema, t.Name)
	rows, err := d.maps(ctx, fmt.Sprintf(query, "(SELECT system_identifier::text FROM pg_catalog.pg_control_system())"), rel)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		// Lack of permission to read control data must not erase ordinary
		// catalog observations. The fallback is a new, self-contained result;
		// never combine identity fields read from separate pooled sessions.
		rows, err = d.maps(ctx, fmt.Sprintf(query, "NULL::text"), rel)
	}
	if err != nil || len(rows) != 1 {
		return
	}
	row := rows[0]
	identity := &DataPostgresIdentity{
		Inspection:       dataUnknown("The PostgreSQL system identifier or object identity inventory is incomplete."),
		SystemIdentifier: dataText(row["system_identifier"]),
		Database:         str(row["database_name"]),
		DatabaseOID:      str(row["database_oid"]),
		Schema:           str(row["schema_name"]),
		Table:            str(row["table_name"]),
		RelationOID:      str(row["relation_oid"]),
		InRecovery:       dataBool(row["in_recovery"]),
	}
	out.PostgresIdentity = identity
	if identity.Database == "" || identity.DatabaseOID == "" || identity.RelationOID == "" || identity.Schema != t.Schema || identity.Table != t.Name || identity.InRecovery == nil {
		return
	}
	if identity.SystemIdentifier == nil || *identity.SystemIdentifier == "" {
		out.Capabilities.DatabaseIdentity = dataUnknown("PostgreSQL object OIDs were observed, but the cluster system identifier is unavailable; OIDs alone cannot identify a database across connections.")
		return
	}
	identity.Inspection = dataSupported("The system identifier, database and relation OIDs, object names and recovery state were read in one statement.")
	out.Capabilities.DatabaseIdentity = dataUnknown("Catalog identity observations are available; physical replicas or clones can share them, and connection routing and object recreation still require execution-time validation.")
}

func (d *DB) inspectPostgresDataPrivileges(ctx context.Context, out *DataTableInfo) {
	out.PostgresPrivileges = nil
	out.Capabilities.Permissions = dataUnknown("PostgreSQL privilege observations could not be fully read.")
	t := out.Table
	// One statement keeps the principal, session restrictions and ACL checks on
	// the same connection. Do not combine flags read from different sessions.
	rows, err := d.maps(ctx, `SELECT current_user::text AS role_name, session_user::text AS login_role,
		current_setting('transaction_read_only')::boolean AS read_only,
		has_schema_privilege(current_user, n.oid, 'USAGE') AS schema_usage,
		has_schema_privilege(current_user, n.oid, 'CREATE') AS schema_create,
		has_table_privilege(current_user, r.oid, 'SELECT') AS table_select,
		has_table_privilege(current_user, r.oid, 'INSERT') AS table_insert,
		has_table_privilege(current_user, r.oid, 'UPDATE') AS table_update,
		has_table_privilege(current_user, r.oid, 'DELETE') AS table_delete,
		a.attname AS column_name,
		has_column_privilege(current_user, r.oid, a.attnum, 'SELECT') AS column_select,
		has_column_privilege(current_user, r.oid, a.attnum, 'INSERT') AS column_insert,
		has_column_privilege(current_user, r.oid, a.attnum, 'UPDATE') AS column_update,
		seq.name AS sequence_name,
		has_sequence_privilege(current_user, seq.name, 'SELECT') AS sequence_select,
		has_sequence_privilege(current_user, seq.name, 'USAGE') AS sequence_usage,
		has_sequence_privilege(current_user, seq.name, 'UPDATE') AS sequence_update
		FROM pg_class r JOIN pg_namespace n ON n.oid = r.relnamespace
		LEFT JOIN pg_attribute a ON a.attrelid = r.oid AND a.attnum > 0 AND NOT a.attisdropped
		LEFT JOIN LATERAL (SELECT CASE WHEN a.attnum IS NOT NULL
			THEN pg_get_serial_sequence($1::text, a.attname) END AS name) seq ON true
		WHERE r.oid = $1::text::regclass ORDER BY a.attnum`, d.qualified(t.Schema, t.Name))
	if err != nil || len(rows) == 0 {
		return
	}
	first := rows[0]
	p := &DataPostgresPrivileges{
		Inspection:   dataUnknown("PostgreSQL ACL observations are incomplete or the column inventory changed during inspection."),
		Role:         str(first["role_name"]),
		SessionUser:  str(first["login_role"]),
		ReadOnly:     dataBool(first["read_only"]),
		SchemaUsage:  dataBool(first["schema_usage"]),
		SchemaCreate: dataBool(first["schema_create"]),
		Select:       dataBool(first["table_select"]),
		Insert:       dataBool(first["table_insert"]),
		Update:       dataBool(first["table_update"]),
		Delete:       dataBool(first["table_delete"]),
		Columns:      map[string]DataPostgresColumnPrivileges{},
		Sequences:    map[string]DataPostgresSequencePrivileges{},
	}
	out.PostgresPrivileges = p
	complete := p.Role != "" && p.SessionUser != ""
	flags := []*bool{p.ReadOnly, p.SchemaUsage, p.SchemaCreate, p.Select, p.Insert, p.Update, p.Delete}
	for _, row := range rows {
		// PostgreSQL permits zero-column tables; the LEFT JOIN then has no
		// column or sequence privilege facts to add.
		if row["column_name"] == nil {
			continue
		}
		name := str(row["column_name"])
		if _, exists := p.Columns[name]; exists || name == "" {
			complete = false
		}
		column := DataPostgresColumnPrivileges{
			Select: dataBool(row["column_select"]),
			Insert: dataBool(row["column_insert"]),
			Update: dataBool(row["column_update"]),
		}
		p.Columns[name] = column
		flags = append(flags, column.Select, column.Insert, column.Update)
		if row["sequence_name"] != nil {
			sequence := str(row["sequence_name"])
			if sequence == "" {
				complete = false
				continue
			}
			privileges := DataPostgresSequencePrivileges{
				Select: dataBool(row["sequence_select"]),
				Usage:  dataBool(row["sequence_usage"]),
				Update: dataBool(row["sequence_update"]),
			}
			p.Sequences[sequence] = privileges
			flags = append(flags, privileges.Select, privileges.Usage, privileges.Update)
		}
	}
	if len(p.Columns) != len(t.Columns) {
		complete = false
	}
	for _, column := range t.Columns {
		if _, exists := p.Columns[column.Name]; !exists {
			complete = false
		}
	}
	for _, flag := range flags {
		if flag == nil {
			complete = false
		}
	}
	if complete {
		p.Inspection = dataSupported("Current-role schema, table, column and owned-sequence ACLs and the observed session's read-only flag were read in one statement.")
		out.Capabilities.Permissions = dataUnknown("ACL observations are available; operation-specific DDL ownership, expression/function dependencies and execution-session restrictions still require validation.")
	}
}

func (d *DB) inspectPostgresDataColumns(ctx context.Context, out *DataTableInfo) {
	t := out.Table
	rel := d.qualified(t.Schema, t.Name)
	rows, err := d.maps(ctx, `SELECT a.attname AS name, format_type(a.atttypid, a.atttypmod) AS type,
		NOT (a.attnotnull OR ty.typnotnull) AS nullable, ty.typtype::text AS type_kind,
		pg_get_expr(ad.adbin, ad.adrelid) AS def, a.attidentity::text AS identity,
		COALESCE(to_jsonb(a)->>'attgenerated', '') AS generated,
		pg_get_serial_sequence($1::text, a.attname) AS sequence,
		COALESCE(col_description(a.attrelid, a.attnum), '') AS comment,
		CASE WHEN co.oid IS NOT NULL THEN quote_ident(cn.nspname) || '.' || quote_ident(co.collname) END AS collation,
		EXISTS (SELECT 1 FROM pg_constraint pk WHERE pk.conrelid = a.attrelid
			AND pk.contype = 'p' AND a.attnum = ANY(pk.conkey)) AS key
		FROM pg_attribute a JOIN pg_type ty ON ty.oid = a.atttypid
		LEFT JOIN pg_attrdef ad ON ad.adrelid = a.attrelid AND ad.adnum = a.attnum
		LEFT JOIN pg_collation co ON co.oid = a.attcollation
		LEFT JOIN pg_namespace cn ON cn.oid = co.collnamespace
		WHERE a.attrelid = $1::text::regclass AND a.attnum > 0 AND NOT a.attisdropped
		ORDER BY a.attnum`, rel)
	if err != nil || len(rows) != len(t.Columns) {
		out.Capabilities.Columns = dataUnknown("PostgreSQL column details could not be read or the column list changed during inspection.")
		return
	}
	columns := make([]Column, 0, len(rows))
	kinds := make(map[string]string, len(rows))
	details := make(map[string]DataColumnDetails, len(rows))
	capability := dataSupported("Column types, defaults, generation expressions, identity modes, owned sequences and collations were read from PostgreSQL catalogs.")
	for _, row := range rows {
		col := Column{Name: str(row["name"]), Type: str(row["type"]), Nullable: truthy(row["nullable"]), Key: truthy(row["key"]), Comment: str(row["comment"]), Default: dataText(row["def"])}
		x := DataColumnDetails{Identity: "none", Sequence: dataText(row["sequence"]), Collation: dataText(row["collation"])}
		switch str(row["identity"]) {
		case "":
		case "a":
			x.Identity = "always"
		case "d":
			x.Identity = "by_default"
		default:
			x.Identity = "unknown"
			capability = dataUnknown("A PostgreSQL identity mode is not recognized.")
		}
		kind := "ordinary"
		switch str(row["generated"]) {
		case "":
		case "s":
			kind = "stored"
		case "v":
			kind = "virtual"
		default:
			out.Capabilities.Columns = dataUnknown("A PostgreSQL generated column kind is not recognized.")
			return
		}
		if kind != "ordinary" {
			x.Expression, col.Default = col.Default, nil
			if x.Expression == nil {
				capability = dataUnknown("A generated column has no readable generation expression.")
			}
		}
		col.AutoInc = x.Identity == "always" || x.Identity == "by_default" || x.Sequence != nil
		if str(row["type_kind"]) == "d" {
			capability = dataUnknown("Domain constraints require additional inspection before this table can be used for data operations.")
		}
		columns = append(columns, col)
		kinds[col.Name], details[col.Name] = kind, x
	}
	t.Columns, out.ColumnKinds, out.ColumnDetails = columns, kinds, details
	out.Capabilities.Columns = capability
}

func (d *DB) inspectPostgresDataIndexes(ctx context.Context, out *DataTableInfo) {
	t := out.Table
	rows, err := d.maps(ctx, `SELECT i.relname AS name, ix.indisunique AS unique, ix.indisprimary AS primary,
		ix.indisvalid AS valid, ix.indisready AS ready, ix.indimmediate AS immediate,
		COALESCE((to_jsonb(ix)->>'indnullsnotdistinct')::boolean, false) AS nulls_not_distinct,
		i.reloptions IS NOT NULL AS custom_options, i.reltablespace <> 0 AS explicit_tablespace,
		obj_description(i.oid, 'pg_class') AS index_comment,
		(SELECT obj_description(co.oid, 'pg_constraint') FROM pg_catalog.pg_constraint co
			WHERE co.conindid = ix.indexrelid AND co.contype = 'p') AS constraint_comment,
		EXISTS (SELECT 1 FROM pg_catalog.pg_constraint co
			WHERE co.conindid = ix.indexrelid AND co.contype = 'u') AS unique_constraint,
		am.amname AS method, pg_get_indexdef(ix.indexrelid) AS definition,
		pg_get_expr(ix.indpred, ix.indrelid) AS predicate,
		p.n >= COALESCE((to_jsonb(ix)->>'indnkeyatts')::integer, ix.indnatts::integer) AS included,
		a.attname AS column_name, ix.indkey[p.n] = 0 AS expression,
		pg_get_indexdef(ix.indexrelid, p.n + 1, true) AS term_definition,
		CASE WHEN co.oid IS NOT NULL THEN quote_ident(cn.nspname) || '.' || quote_ident(co.collname) END AS collation,
		CASE WHEN opc.oid IS NOT NULL THEN quote_ident(onsp.nspname) || '.' || quote_ident(opc.opcname) END AS operator_class,
		opc.opcdefault AS default_operator_class,
		(ix.indoption[p.n] & 1) <> 0 AS descending, (ix.indoption[p.n] & 2) <> 0 AS nulls_first
		FROM pg_index ix JOIN pg_class i ON i.oid = ix.indexrelid
		JOIN pg_am am ON am.oid = i.relam
		CROSS JOIN LATERAL generate_series(0, ix.indnatts::integer - 1) AS p(n)
		LEFT JOIN pg_attribute a ON a.attrelid = ix.indrelid AND a.attnum = ix.indkey[p.n]
		LEFT JOIN pg_collation co ON co.oid = ix.indcollation[p.n]
		LEFT JOIN pg_namespace cn ON cn.oid = co.collnamespace
		LEFT JOIN pg_opclass opc ON opc.oid = ix.indclass[p.n]
		LEFT JOIN pg_namespace onsp ON onsp.oid = opc.opcnamespace
		WHERE ix.indrelid = $1::text::regclass ORDER BY i.relname, p.n`, d.qualified(t.Schema, t.Name))
	if err != nil {
		out.Capabilities.Indexes = dataUnknown("PostgreSQL index definitions and key terms could not be read.")
		return
	}
	indexes := []Index{}
	details := map[string]DataIndexDetails{}
	capability := dataSupported("Index key terms, INCLUDE columns, predicates, operator classes, validity and uniqueness timing were read from PostgreSQL catalogs.")
	for _, row := range rows {
		name := str(row["name"])
		x, exists := details[name]
		if !exists {
			x = DataIndexDetails{Terms: []DataIndexTerm{}, Definition: str(row["definition"]), Predicate: dataText(row["predicate"]), Method: str(row["method"]), Valid: dataBool(row["valid"]), Ready: dataBool(row["ready"]), Immediate: dataBool(row["immediate"]), NullsNotDistinct: dataBool(row["nulls_not_distinct"]), Postgres: &DataPostgresIndex{CustomOptions: dataBool(row["custom_options"]), ExplicitTablespace: dataBool(row["explicit_tablespace"]), Comment: dataText(row["index_comment"]), ConstraintComment: dataText(row["constraint_comment"]), UniqueConstraint: dataBool(row["unique_constraint"])}}
			x.Partial = x.Predicate != nil
			indexes = append(indexes, Index{Name: name, Columns: []string{}, Unique: truthy(row["unique"]), Primary: truthy(row["primary"])})
			if x.Method != "btree" {
				capability = dataUnknown("An index uses an access method that requires additional operation-specific handling; its definition is retained.")
			}
			if x.Postgres.CustomOptions == nil || x.Postgres.ExplicitTablespace == nil {
				capability = dataUnknown("PostgreSQL index options or tablespace observations are incomplete.")
			}
		}
		if truthy(row["included"]) {
			if row["column_name"] == nil {
				capability = dataUnknown("An INCLUDE column could not be identified.")
			} else {
				x.IncludedColumns = append(x.IncludedColumns, str(row["column_name"]))
			}
		} else {
			term := DataIndexTerm{Column: dataText(row["column_name"]), Expression: truthy(row["expression"]), Definition: str(row["term_definition"]), Collation: dataText(row["collation"]), OperatorClass: dataText(row["operator_class"]), DefaultOperatorClass: dataBool(row["default_operator_class"]), Desc: truthy(row["descending"]), NullsFirst: dataBool(row["nulls_first"])}
			x.Terms = append(x.Terms, term)
			indexes[len(indexes)-1].Columns = append(indexes[len(indexes)-1].Columns, str(row["column_name"]))
			if term.Definition == "" || term.OperatorClass == nil || term.DefaultOperatorClass == nil || term.NullsFirst == nil || (!term.Expression && term.Column == nil) {
				capability = dataUnknown("A PostgreSQL index key term has incomplete metadata.")
			}
		}
		details[name] = x
	}
	if len(indexes) != len(t.Indexes) {
		out.Capabilities.Indexes = dataUnknown("The index list changed during inspection.")
		return
	}
	for _, index := range t.Indexes {
		if _, ok := details[index.Name]; !ok {
			out.Capabilities.Indexes = dataUnknown("The index list changed during inspection.")
			return
		}
	}
	t.Indexes, out.IndexDetails = indexes, details
	out.Capabilities.Indexes = capability
}

func (d *DB) inspectPostgresDataConstraints(ctx context.Context, out *DataTableInfo) {
	t := out.Table
	rows, err := d.maps(ctx, `SELECT co.conname AS name, co.contype::text AS kind,
		pg_get_constraintdef(co.oid, false) AS definition, co.convalidated AS validated,
		co.condeferrable AS deferrable, co.condeferred AS initially_deferred,
		COALESCE((to_jsonb(co)->>'conenforced')::boolean, true) AS enforced
		FROM pg_constraint co WHERE co.conrelid = $1::text::regclass AND co.contype IN ('c', 'f')
		ORDER BY co.contype, co.conname`, d.qualified(t.Schema, t.Name))
	if err != nil {
		out.Capabilities.Checks = dataUnknown("PostgreSQL CHECK definitions and enforcement metadata could not be read.")
		out.Capabilities.ForeignKeys = dataUnknown("PostgreSQL foreign-key validation and deferral metadata could not be read.")
		return
	}
	out.Checks = []DataCheck{}
	out.ForeignKeyDetails = map[string]DataForeignKeyDetails{}
	out.Capabilities.Checks = dataSupported("Table CHECK definitions, validation and enforcement states were read from PostgreSQL catalogs.")
	out.Capabilities.ForeignKeys = dataSupported("Foreign-key validation, enforcement and deferral states were read from PostgreSQL catalogs.")
	for _, row := range rows {
		name := str(row["name"])
		if str(row["kind"]) == "c" {
			x := DataCheck{Name: name, Definition: str(row["definition"]), Validated: dataBool(row["validated"]), Enforced: dataBool(row["enforced"])}
			out.Checks = append(out.Checks, x)
			if x.Definition == "" || x.Validated == nil || x.Enforced == nil {
				out.Capabilities.Checks = dataUnknown("A CHECK constraint has incomplete metadata.")
			}
		} else {
			x := DataForeignKeyDetails{Deferrable: dataBool(row["deferrable"]), InitiallyDeferred: dataBool(row["initially_deferred"]), Validated: dataBool(row["validated"]), Enforced: dataBool(row["enforced"])}
			out.ForeignKeyDetails[name] = x
			if x.Deferrable == nil || x.InitiallyDeferred == nil || x.Validated == nil || x.Enforced == nil {
				out.Capabilities.ForeignKeys = dataUnknown("A foreign key has incomplete metadata.")
			}
		}
	}
	if len(out.ForeignKeyDetails) != len(t.ForeignKeys) {
		out.Capabilities.ForeignKeys = dataUnknown("The foreign-key list changed during inspection.")
	}
	for _, fk := range t.ForeignKeys {
		if _, ok := out.ForeignKeyDetails[fk.Name]; !ok {
			out.Capabilities.ForeignKeys = dataUnknown("The foreign-key list changed during inspection.")
		}
	}
	d.inspectPostgresDataReferences(ctx, out)
}

// inspectPostgresDataReferences reads the foreign keys of other tables that
// point at this one, with their delete and update actions.
func (d *DB) inspectPostgresDataReferences(ctx context.Context, out *DataTableInfo) {
	t, c := out.Table, &out.Capabilities
	out.ReferencedBy = []DataReference{}
	c.ReferencedBy = dataUnknown("PostgreSQL foreign keys that reference this table could not be read.")
	rows, err := d.maps(ctx, `SELECT con.conname AS name, ns.nspname AS schema_name, rel.relname AS table_name,
		con.confdeltype::text AS on_delete, con.confupdtype::text AS on_update
		FROM pg_constraint con
		JOIN pg_class rel ON rel.oid = con.conrelid
		JOIN pg_namespace ns ON ns.oid = rel.relnamespace
		WHERE con.contype = 'f' AND con.confrelid = $1::text::regclass
		ORDER BY ns.nspname, rel.relname, con.conname`, d.qualified(t.Schema, t.Name))
	if err != nil {
		return
	}
	for _, row := range rows {
		out.ReferencedBy = append(out.ReferencedBy, DataReference{
			Schema: str(row["schema_name"]), Table: str(row["table_name"]), Name: str(row["name"]),
			OnDelete: dataPostgresForeignKeyAction(str(row["on_delete"])),
			OnUpdate: dataPostgresForeignKeyAction(str(row["on_update"])),
		})
	}
	c.ReferencedBy = dataSupported("PostgreSQL foreign keys that reference this table were read; constraint enforcement in the execution session is checked separately.")
}

func dataPostgresForeignKeyAction(code string) string {
	switch code {
	case "a":
		return "no action"
	case "r":
		return "restrict"
	case "c":
		return "cascade"
	case "n":
		return "set null"
	case "d":
		return "set default"
	}
	return code
}

func (d *DB) inspectPostgresDataTriggers(ctx context.Context, out *DataTableInfo) {
	t := out.Table
	rows, err := d.maps(ctx, `SELECT tg.tgname AS name, pg_get_triggerdef(tg.oid, false) AS definition,
		tg.tgenabled::text AS enabled, pg_get_functiondef(tg.tgfoid) AS function_definition
		FROM pg_trigger tg WHERE tg.tgrelid = $1::text::regclass AND NOT tg.tgisinternal ORDER BY tg.tgname`, d.qualified(t.Schema, t.Name))
	if err != nil {
		out.Capabilities.Triggers = dataUnknown("PostgreSQL user trigger definitions or their functions could not be read.")
		return
	}
	out.Triggers = make([]DataTrigger, 0, len(rows))
	out.Capabilities.Triggers = dataSupported("User trigger definitions, enabled modes and directly invoked function definitions were read; transitive effects are not analyzed.")
	for _, row := range rows {
		x := DataTrigger{Name: str(row["name"]), Definition: str(row["definition"]), Enabled: str(row["enabled"]), FunctionDefinition: str(row["function_definition"])}
		out.Triggers = append(out.Triggers, x)
		if x.Definition == "" || x.FunctionDefinition == "" || x.Enabled == "" {
			out.Capabilities.Triggers = dataUnknown("A user trigger has incomplete definition or enabled-mode metadata.")
		}
	}
}
