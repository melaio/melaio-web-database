package dbc

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// MySQL catalogs use YES/NO for several flags. Unrecognized values must
// remain unknown rather than becoming false.
func mysqlDataYesNo(value any) *bool {
	switch strings.ToUpper(str(value)) {
	case "YES":
		return dataBool(true)
	case "NO":
		return dataBool(false)
	}
	return nil
}

// These are server-reported observations, not proof of a unique deployment.
// Server IDs and hostnames are not globally unique, copied configurations can
// reuse UUIDs, and MySQL table names do not identify an object incarnation.
type DataMySQLIdentity struct {
	Inspection          DataCapability `json:"inspection"`
	ServerProduct       string         `json:"serverProduct"`
	ServerVersion       string         `json:"serverVersion"`
	ServerUUID          *string        `json:"serverUuid,omitempty"`
	ServerID            string         `json:"serverId"`
	Hostname            string         `json:"hostname"`
	Database            string         `json:"database"`
	Table               string         `json:"table"`
	LowerCaseTableNames *int64         `json:"lowerCaseTableNames,omitempty"`
}

// DataMySQLPrivileges records session and visible-column observations from
// one statement. Column lists retain the privileges reported by the server;
// missing entries are unknown, while an empty list means none were reported.
// These lists do not resolve global/schema/table grants, role expansion,
// partial revokes or permissions needed by defaults and trigger functions.
type DataMySQLPrivileges struct {
	Inspection                 DataCapability      `json:"inspection"`
	Account                    string              `json:"account"`
	SessionUser                string              `json:"sessionUser"`
	ActiveRoles                string              `json:"activeRoles"`
	DefaultTransactionReadOnly *bool               `json:"defaultTransactionReadOnly,omitempty"`
	ServerReadOnly             *bool               `json:"serverReadOnly,omitempty"`
	Columns                    map[string][]string `json:"columns"`
}

func mysqlDataProduct(version, comment string) string {
	report := strings.ToLower(version + " " + comment)
	switch {
	case strings.Contains(report, "mariadb"):
		return "mariadb"
	case strings.Contains(report, "percona"):
		return "percona"
	case strings.Contains(report, "mysql"):
		return "mysql"
	}
	return "unknown"
}

func (d *DB) inspectMySQLData(ctx context.Context, out *DataTableInfo) {
	t, c := out.Table, &out.Capabilities
	out.ServerProduct = "unknown"
	server, err := d.maps(ctx, "SELECT VERSION() AS version, @@version_comment AS comment")
	if err == nil && len(server) == 1 {
		out.ServerVersion = str(server[0]["version"])
		out.ServerProduct = mysqlDataProduct(out.ServerVersion, str(server[0]["comment"]))
	}
	knownProduct := out.ServerProduct == "mysql" || out.ServerProduct == "mariadb"
	rows, err := d.maps(ctx, `SELECT t.TABLE_SCHEMA AS schema_name, t.TABLE_NAME AS name,
		t.TABLE_TYPE AS kind, t.ENGINE AS engine, e.TRANSACTIONS AS transactions
		FROM information_schema.TABLES t LEFT JOIN information_schema.ENGINES e ON e.ENGINE = t.ENGINE
		WHERE t.TABLE_SCHEMA = ? AND t.TABLE_NAME = ?`, t.Schema, t.Name)
	if err != nil || len(rows) != 1 {
		c.Inspection = dataUnknown("MySQL/MariaDB table and storage-engine properties could not be verified.")
		return
	}
	r := rows[0]
	t.Schema, t.Name, out.StorageEngine = str(r["schema_name"]), str(r["name"]), str(r["engine"])
	if !strings.EqualFold(str(r["kind"]), "BASE TABLE") {
		c.Inspection = dataUnsupported("Views, system-versioned and other special table kinds require additional operation support.")
		return
	}
	c.Inspection = dataSupported("MySQL/MariaDB catalog inspection is available; each scope and metadata visibility must be checked separately.")
	if !knownProduct || out.ServerVersion == "" || out.StorageEngine == "" || t.DDL == "" {
		c.Inspection = dataUnknown("The reported server product, version, storage engine or original table DDL could not be fully verified.")
	}
	c.MetadataVisibility = dataUnknown("Catalogs can filter columns and triggers by active privileges; complete metadata visibility has not been verified.")
	c.DatabaseIdentity = dataUnknown("The physical server and database identity have not been verified.")
	c.Permissions = dataUnknown("Active roles, table/column grants, DDL privileges and execution-session restrictions have not been verified.")
	unknown := dataUnknown("Transaction semantics have not been verified for the reported server product.")
	out.Transactions = &DataTransactions{DML: unknown, DDL: unknown}
	if knownProduct {
		out.Transactions.DDL = dataUnsupported("MySQL/MariaDB table DDL implicitly commits and cannot share a user rollback boundary with data writes.")
		out.Transactions.DML = dataUnknown("The storage engine did not report whether it supports transactional DML.")
		if flag := mysqlDataYesNo(r["transactions"]); flag != nil {
			if *flag {
				out.Transactions.DML = dataSupported("The storage engine reports transactional DML; execution-session state and permissions must be checked before writing.")
			} else {
				out.Transactions.DML = dataUnsupported("The storage engine reports no transactional DML support; R1 data operations require a transactional engine.")
			}
		}
		c.Transactions = dataUnsupported("A single rollback boundary containing both table DDL and DML is not supported; inspect the separate DML and DDL capabilities.")
	}
	partitions, err := d.maps(ctx, `SELECT COUNT(*) AS n FROM information_schema.PARTITIONS
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? AND PARTITION_NAME IS NOT NULL`, t.Schema, t.Name)
	if err != nil || len(partitions) != 1 {
		c.Inspection = dataUnknown("Table partitioning could not be verified.")
	} else if num(partitions[0]["n"]) > 0 {
		c.Inspection = dataUnsupported("Partitioned MySQL/MariaDB tables require additional operation support.")
		return
	}
	d.inspectMySQLDataColumns(ctx, out)
	d.inspectMySQLDataIndexes(ctx, out)
	d.inspectMySQLDataChecks(ctx, out)
	out.ForeignKeyDetails = map[string]DataForeignKeyDetails{}
	c.ForeignKeys = dataSupported("The visible table metadata contains no foreign keys; inventory completeness is reported separately.")
	if len(t.ForeignKeys) > 0 {
		c.ForeignKeys = dataUnknown("Foreign-key definitions were read, but validation history and execution-session foreign_key_checks have not been verified.")
		for _, fk := range t.ForeignKeys {
			x := DataForeignKeyDetails{}
			if knownProduct {
				x.Deferrable, x.InitiallyDeferred = dataBool(false), dataBool(false)
			}
			out.ForeignKeyDetails[fk.Name] = x
		}
	}
	d.inspectMySQLDataTriggers(ctx, out)
	d.inspectMySQLDataIdentity(ctx, out)
	d.inspectMySQLDataPrivileges(ctx, out)
	d.inspectMySQLDataReferences(ctx, out)
}

// inspectMySQLDataReferences reads the foreign keys of other tables that point
// at this one. information_schema can be filtered by the active privileges, so
// the capability only says what this session could see.
func (d *DB) inspectMySQLDataReferences(ctx context.Context, out *DataTableInfo) {
	t, c := out.Table, &out.Capabilities
	out.ReferencedBy = []DataReference{}
	c.ReferencedBy = dataUnknown("MySQL/MariaDB foreign keys that reference this table could not be read.")
	rows, err := d.maps(ctx, `SELECT DISTINCT k.CONSTRAINT_NAME AS name, k.TABLE_SCHEMA AS schema_name, k.TABLE_NAME AS table_name,
		COALESCE(r.DELETE_RULE, '') AS on_delete, COALESCE(r.UPDATE_RULE, '') AS on_update
		FROM information_schema.KEY_COLUMN_USAGE k
		LEFT JOIN information_schema.REFERENTIAL_CONSTRAINTS r
			ON r.CONSTRAINT_SCHEMA = k.CONSTRAINT_SCHEMA AND r.CONSTRAINT_NAME = k.CONSTRAINT_NAME
		WHERE k.REFERENCED_TABLE_SCHEMA = ? AND k.REFERENCED_TABLE_NAME = ?
		ORDER BY schema_name, table_name, name`, t.Schema, t.Name)
	if err != nil {
		return
	}
	for _, row := range rows {
		out.ReferencedBy = append(out.ReferencedBy, DataReference{
			Schema: str(row["schema_name"]), Table: str(row["table_name"]), Name: str(row["name"]),
			OnDelete: strings.ToLower(str(row["on_delete"])), OnUpdate: strings.ToLower(str(row["on_update"])),
		})
	}
	c.ReferencedBy = dataSupported("MySQL/MariaDB foreign keys that reference this table were read from information_schema; active privileges can filter that catalog, and execution-session enforcement is checked separately.")
}

func (d *DB) inspectMySQLDataPrivileges(ctx context.Context, out *DataTableInfo) {
	out.MySQLPrivileges = nil
	out.Capabilities.Permissions = dataUnknown("MySQL/MariaDB session and column privilege observations could not be fully read.")
	t := out.Table
	transactionFlag := "@@SESSION.transaction_read_only"
	switch out.ServerProduct {
	case "mysql":
	case "mariadb":
		transactionFlag = "@@SESSION.tx_read_only"
	default:
		out.Capabilities.Permissions = dataUnknown("The server product must be verified before interpreting MySQL/MariaDB privilege observations.")
		return
	}
	// A single statement keeps the account, active-role report and visible
	// column privileges on the same session. The transaction variable describes
	// the session default, not the access mode of every active transaction.
	const query = `SELECT CURRENT_USER() AS account_name, USER() AS session_user,
		COALESCE(CURRENT_ROLE(), 'NONE') AS active_roles,
		%s AS default_transaction_read_only, @@GLOBAL.read_only AS server_read_only,
		c.COLUMN_NAME AS column_name, c.PRIVILEGES AS column_privileges
		FROM information_schema.COLUMNS c
		WHERE c.TABLE_SCHEMA = ? AND c.TABLE_NAME = ? ORDER BY c.ORDINAL_POSITION`
	rows, err := d.maps(ctx, fmt.Sprintf(query, transactionFlag), t.Schema, t.Name)
	if err != nil && ctx.Err() == nil {
		// Variable aliases vary by product/version. Each attempt returns its
		// own complete observation; never merge fields across attempts.
		alternate := "@@SESSION.tx_read_only"
		if transactionFlag == alternate {
			alternate = "@@SESSION.transaction_read_only"
		}
		rows, err = d.maps(ctx, fmt.Sprintf(query, alternate), t.Schema, t.Name)
	}
	if err != nil || len(rows) == 0 {
		return
	}
	first := rows[0]
	p := &DataMySQLPrivileges{
		Inspection:  dataUnknown("Visible column privilege lists or session observations are incomplete or changed during inspection."),
		Account:     str(first["account_name"]),
		SessionUser: str(first["session_user"]),
		ActiveRoles: str(first["active_roles"]),
		Columns:     map[string][]string{},
	}
	// Unrecognized values must remain unknown rather than becoming false.
	switch str(first["default_transaction_read_only"]) {
	case "0", "1":
		p.DefaultTransactionReadOnly = dataBool(first["default_transaction_read_only"])
	}
	switch str(first["server_read_only"]) {
	case "0", "1":
		p.ServerReadOnly = dataBool(first["server_read_only"])
	}
	out.MySQLPrivileges = p
	complete := p.Account != "" && p.SessionUser != "" && p.ActiveRoles != "" && p.DefaultTransactionReadOnly != nil && p.ServerReadOnly != nil
	for _, row := range rows {
		name := str(row["column_name"])
		if name == "" || row["column_privileges"] == nil {
			complete = false
			continue
		}
		if _, exists := p.Columns[name]; exists {
			complete = false
			continue
		}
		privileges := []string{}
		if raw := strings.TrimSpace(str(row["column_privileges"])); raw != "" {
			for _, token := range strings.Split(raw, ",") {
				privilege := strings.ToLower(strings.TrimSpace(token))
				switch privilege {
				case "select", "insert", "update", "references":
				default:
					complete = false
				}
				privileges = append(privileges, privilege)
			}
		}
		p.Columns[name] = privileges
	}
	if len(p.Columns) != len(t.Columns) {
		complete = false
	}
	for _, column := range t.Columns {
		if _, exists := p.Columns[column.Name]; !exists {
			complete = false
		}
	}
	if complete {
		p.Inspection = dataSupported("The account, active-role report, session-default and global read-only flags, and visible column privilege lists were read in one statement; full inventory visibility is checked separately.")
		out.Capabilities.Permissions = dataUnknown("Visible column privilege observations are available; effective operation grants, DDL privileges, role expansion, object dependencies and the execution session still require validation.")
	}
}

func (d *DB) inspectMySQLDataIdentity(ctx context.Context, out *DataTableInfo) {
	out.MySQLIdentity = nil
	out.Capabilities.DatabaseIdentity = dataUnknown("MySQL/MariaDB server and object identity observations could not be read.")
	t := out.Table
	const query = `SELECT VERSION() AS version, @@version_comment AS comment,
		%s AS server_uuid, CAST(@@GLOBAL.server_id AS CHAR) AS server_id,
		@@hostname AS hostname, @@lower_case_table_names AS lower_case_table_names,
		t.TABLE_SCHEMA AS database_name, t.TABLE_NAME AS table_name
		FROM information_schema.TABLES t WHERE t.TABLE_SCHEMA = ? AND t.TABLE_NAME = ?`
	expression := "NULL"
	if out.ServerProduct == "mysql" {
		expression = "@@GLOBAL.server_uuid"
	}
	rows, err := d.maps(ctx, fmt.Sprintf(query, expression), t.Schema, t.Name)
	if err != nil && expression != "NULL" && ctx.Err() == nil {
		// MariaDB and restricted or compatible servers may not expose a UUID.
		// Retain the fallback result alone so fields from different sessions
		// cannot be combined into an apparent server identity.
		rows, err = d.maps(ctx, fmt.Sprintf(query, "NULL"), t.Schema, t.Name)
	}
	if err != nil || len(rows) != 1 {
		return
	}
	row := rows[0]
	identity := &DataMySQLIdentity{
		Inspection:    dataUnknown("A persistent MySQL/MariaDB server identifier or object-name inventory is incomplete."),
		ServerVersion: str(row["version"]),
		ServerUUID:    dataText(row["server_uuid"]),
		ServerID:      str(row["server_id"]),
		Hostname:      str(row["hostname"]),
		Database:      str(row["database_name"]),
		Table:         str(row["table_name"]),
	}
	identity.ServerProduct = mysqlDataProduct(identity.ServerVersion, str(row["comment"]))
	switch str(row["lower_case_table_names"]) {
	case "0", "1", "2":
		mode := num(row["lower_case_table_names"])
		identity.LowerCaseTableNames = &mode
	}
	out.MySQLIdentity = identity
	if identity.ServerVersion == "" || identity.ServerID == "" || identity.Hostname == "" || identity.Database != t.Schema || identity.Table != t.Name || identity.LowerCaseTableNames == nil {
		return
	}
	if identity.ServerProduct == "mysql" && identity.ServerUUID != nil && *identity.ServerUUID != "" {
		identity.Inspection = dataSupported("Server UUID, server ID, reported hostname, object names and identifier case rules were read in one statement.")
	}
	out.Capabilities.DatabaseIdentity = dataUnknown("Server and object-name observations are available; server-ID or UUID reuse, connection routing and table recreation prevent treating them as verified physical identity.")
}

func (d *DB) inspectMySQLDataColumns(ctx context.Context, out *DataTableInfo) {
	t := out.Table
	rows, err := d.maps(ctx, `SELECT * FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? ORDER BY ORDINAL_POSITION`, t.Schema, t.Name)
	if err != nil || len(rows) != len(t.Columns) {
		out.Capabilities.Columns = dataUnknown("MySQL/MariaDB column details could not be read or the visible column list changed.")
		return
	}
	oldNames := map[string]bool{}
	for _, col := range t.Columns {
		oldNames[col.Name] = true
	}
	columns := make([]Column, 0, len(rows))
	kinds := make(map[string]string, len(rows))
	details := make(map[string]DataColumnDetails, len(rows))
	capability := dataSupported("Visible column types, defaults as reported by the server, generation expressions, AUTO_INCREMENT, collations and EXTRA flags were read; metadata visibility is checked separately.")
	for _, row := range rows {
		name := str(row["column_name"])
		if !oldNames[name] {
			out.Capabilities.Columns = dataUnknown("The visible column list changed during inspection.")
			return
		}
		col := Column{Name: name, Type: str(row["column_type"]), Nullable: str(row["is_nullable"]) == "YES", Key: str(row["column_key"]) == "PRI", Default: dataText(row["column_default"]), Comment: str(row["column_comment"])}
		extra := str(row["extra"])
		flags := strings.Fields(strings.ToUpper(extra))
		x := DataColumnDetails{Identity: "none", Collation: dataText(row["collation_name"]), Extra: extra}
		if slices.Contains(flags, "AUTO_INCREMENT") {
			col.AutoInc, x.Identity = true, "auto_increment"
		}
		kind := "ordinary"
		_, hasGenerationMetadata := row["generation_expression"]
		if !hasGenerationMetadata {
			capability = dataUnknown("The server did not expose generation-expression metadata for every visible column.")
		}
		expression := str(row["generation_expression"])
		virtual := slices.Contains(flags, "VIRTUAL")
		stored := slices.Contains(flags, "STORED") || slices.Contains(flags, "PERSISTENT")
		generated := expression != "" || virtual || stored || slices.Contains(flags, "GENERATED") || strings.EqualFold(str(row["is_generated"]), "ALWAYS")
		if generated {
			x.Expression, col.Default = dataText(row["generation_expression"]), nil
			switch {
			case virtual && !stored:
				kind = "virtual"
			case stored && !virtual:
				kind = "stored"
			default:
				kind = "unknown"
				capability = dataUnknown("A generated column's storage mode could not be established from catalog flags.")
			}
			if expression == "" {
				capability = dataUnknown("A generated column has no readable generation expression.")
			}
		}
		if col.Type == "" || row["is_nullable"] == nil || row["extra"] == nil {
			capability = dataUnknown("A visible column has incomplete type, nullability or generation flags.")
		}
		columns = append(columns, col)
		kinds[name], details[name] = kind, x
	}
	t.Columns, out.ColumnKinds, out.ColumnDetails = columns, kinds, details
	out.Capabilities.Columns = capability
}

func (d *DB) inspectMySQLDataIndexes(ctx context.Context, out *DataTableInfo) {
	t := out.Table
	// SELECT s.* keeps optional EXPRESSION, IS_VISIBLE and IGNORED fields
	// compatible with catalogs that do not expose those fields.
	rows, err := d.maps(ctx, `SELECT s.*, c.COLLATION_NAME AS column_collation
		FROM information_schema.STATISTICS s LEFT JOIN information_schema.COLUMNS c
			ON c.TABLE_SCHEMA = s.TABLE_SCHEMA AND c.TABLE_NAME = s.TABLE_NAME AND c.COLUMN_NAME = s.COLUMN_NAME
		WHERE s.TABLE_SCHEMA = ? AND s.TABLE_NAME = ? ORDER BY s.INDEX_NAME, s.SEQ_IN_INDEX`, t.Schema, t.Name)
	if err != nil {
		out.Capabilities.Indexes = dataUnknown("MySQL/MariaDB index terms could not be read.")
		return
	}
	indexes := []Index{}
	details := map[string]DataIndexDetails{}
	capability := dataSupported("Visible BTREE key columns, prefix lengths, order, column collations and available visibility flags were read; inventory completeness is checked separately.")
	for _, row := range rows {
		name := str(row["index_name"])
		x, exists := details[name]
		if !exists {
			x = DataIndexDetails{Terms: []DataIndexTerm{}, Method: strings.ToLower(str(row["index_type"])), Visible: mysqlDataYesNo(row["is_visible"]), Ignored: mysqlDataYesNo(row["ignored"])}
			indexes = append(indexes, Index{Name: name, Columns: []string{}, Unique: !truthy(row["non_unique"]), Primary: name == "PRIMARY"})
			if x.Method != "btree" || row["non_unique"] == nil {
				capability = dataUnknown("An index has an unsupported access method or incomplete uniqueness metadata.")
			}
		}
		term := DataIndexTerm{Column: dataText(row["column_name"]), Collation: dataText(row["column_collation"])}
		term.Expression = term.Column == nil || str(row["expression"]) != ""
		if term.Expression {
			term.Definition = str(row["expression"])
			capability = dataUnknown("A functional index requires additional result-type and collation inspection; its available expression is retained.")
		} else {
			term.Definition = d.Quote(*term.Column)
		}
		if row["sub_part"] != nil {
			length := num(row["sub_part"])
			if length > 0 {
				term.PrefixLength = &length
			} else {
				capability = dataUnknown("An index prefix length could not be interpreted.")
			}
		}
		switch str(row["collation"]) {
		case "A":
		case "D":
			term.Desc = true
		default:
			capability = dataUnknown("An index term's ordering could not be established.")
		}
		if num(row["seq_in_index"]) != int64(len(x.Terms)+1) {
			capability = dataUnknown("An index key sequence is incomplete.")
		}
		x.Terms = append(x.Terms, term)
		indexes[len(indexes)-1].Columns = append(indexes[len(indexes)-1].Columns, str(row["column_name"]))
		details[name] = x
	}
	if len(indexes) != len(t.Indexes) {
		out.Capabilities.Indexes = dataUnknown("The visible index list changed during inspection.")
		return
	}
	for _, index := range t.Indexes {
		if _, ok := details[index.Name]; !ok {
			out.Capabilities.Indexes = dataUnknown("The visible index list changed during inspection.")
			return
		}
	}
	t.Indexes, out.IndexDetails = indexes, details
	out.Capabilities.Indexes = capability
}

func (d *DB) inspectMySQLDataChecks(ctx context.Context, out *DataTableInfo) {
	t := out.Table
	constraints, err := d.maps(ctx, `SELECT * FROM information_schema.TABLE_CONSTRAINTS
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? AND CONSTRAINT_TYPE = 'CHECK' ORDER BY CONSTRAINT_NAME`, t.Schema, t.Name)
	if err != nil {
		out.Capabilities.Checks = dataUnknown("The visible CHECK constraint list could not be read.")
		return
	}
	out.Checks = make([]DataCheck, 0, len(constraints))
	out.Capabilities.Checks = dataSupported("The visible table-constraint catalog contains no CHECK constraints; inventory completeness is checked separately.")
	for _, constraint := range constraints {
		x := DataCheck{Name: str(constraint["constraint_name"]), Enforced: mysqlDataYesNo(constraint["enforced"])}
		rows, err := d.maps(ctx, `SELECT * FROM information_schema.CHECK_CONSTRAINTS
			WHERE CONSTRAINT_SCHEMA = ? AND CONSTRAINT_NAME = ?`, t.Schema, x.Name)
		matches := 0
		if err == nil {
			for _, row := range rows {
				// MariaDB catalogs can additionally scope constraint names by table.
				if table, exists := row["table_name"]; exists && str(table) != t.Name {
					continue
				}
				matches++
				x.Definition = str(row["check_clause"])
			}
		}
		if err != nil || matches != 1 || x.Definition == "" {
			x.Definition = ""
			out.Capabilities.Checks = dataUnknown("A CHECK definition could not be resolved unambiguously for this table.")
		} else {
			out.Capabilities.Checks = dataUnknown("CHECK definitions and available enforcement flags were read; validation history and execution-session check settings have not been verified.")
		}
		// No validated flag is synthesized from the presence of a definition.
		out.Checks = append(out.Checks, x)
	}
}

func (d *DB) inspectMySQLDataTriggers(ctx context.Context, out *DataTableInfo) {
	t := out.Table
	rows, err := d.maps(ctx, `SELECT TRIGGER_NAME AS name FROM information_schema.TRIGGERS
		WHERE EVENT_OBJECT_SCHEMA = ? AND EVENT_OBJECT_TABLE = ? ORDER BY TRIGGER_NAME`, t.Schema, t.Name)
	if err != nil {
		out.Capabilities.Triggers = dataUnknown("The visible trigger list could not be read.")
		return
	}
	out.Triggers = make([]DataTrigger, 0, len(rows))
	out.Capabilities.Triggers = dataUnknown("Visible trigger DDL can be read, but complete visibility and creation-time execution context have not been verified.")
	for _, row := range rows {
		name := str(row["name"])
		definition, err := d.ObjectDDL(ctx, t.Schema, SchemaObject{Name: name, Kind: "trigger"})
		if err != nil {
			out.Capabilities.Triggers = dataUnknown("A visible trigger definition could not be read.")
		}
		out.Triggers = append(out.Triggers, DataTrigger{Name: name, Definition: definition})
	}
}
