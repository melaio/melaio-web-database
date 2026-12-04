package dbc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DataSupport describes a specific metadata scope, not permission to write.
type DataSupport string

const (
	DataSupported   DataSupport = "supported"
	DataUnsupported DataSupport = "unsupported"
	DataUnknown     DataSupport = "unknown"
)

type DataCapability struct {
	Status DataSupport `json:"status"`
	Code   string      `json:"code,omitempty"`
	Reason string      `json:"reason"`
}

type DataCapabilities struct {
	Inspection         DataCapability `json:"inspection"`
	MetadataVisibility DataCapability `json:"metadataVisibility"`
	Columns            DataCapability `json:"columns"`
	Indexes            DataCapability `json:"indexes"`
	Checks             DataCapability `json:"checks"`
	Triggers           DataCapability `json:"triggers"`
	ForeignKeys        DataCapability `json:"foreignKeys"`
	// ReferencedBy covers foreign keys in other tables that point at this one.
	ReferencedBy     DataCapability `json:"referencedBy"`
	DatabaseIdentity DataCapability `json:"databaseIdentity"`
	Permissions        DataCapability `json:"permissions"`
	// Transactions describes one rollback boundary containing both DML and DDL.
	Transactions DataCapability `json:"transactions"`
}

// DataIndexTerm retains key order. Definition describes the column or
// expression; prefix length and ordering remain separate facts. Its
// availability does not make an expression usable as a match key.
// Optional facts are unknown when absent; some types have no collation.
type DataIndexTerm struct {
	Column               *string `json:"column,omitempty"`
	Expression           bool    `json:"expression,omitempty"`
	Definition           string  `json:"definition,omitempty"`
	Collation            *string `json:"collation,omitempty"`
	OperatorClass        *string `json:"operatorClass,omitempty"`
	DefaultOperatorClass *bool   `json:"defaultOperatorClass,omitempty"`
	Desc                 bool    `json:"desc,omitempty"`
	NullsFirst           *bool   `json:"nullsFirst,omitempty"`
	// PrefixLength is catalog SUB_PART; its unit depends on the column type.
	PrefixLength *int64 `json:"prefixLength,omitempty"`
}

type DataIndexDetails struct {
	Partial          bool            `json:"partial"`
	Terms            []DataIndexTerm `json:"terms"`
	Definition       string          `json:"definition,omitempty"`
	Predicate        *string         `json:"predicate,omitempty"`
	Method           string          `json:"method,omitempty"`
	Valid            *bool           `json:"valid,omitempty"`
	Ready            *bool           `json:"ready,omitempty"`
	Immediate        *bool           `json:"immediate,omitempty"`
	NullsNotDistinct *bool           `json:"nullsNotDistinct,omitempty"`
	IncludedColumns  []string        `json:"includedColumns,omitempty"`
	Visible          *bool           `json:"visible,omitempty"`
	Ignored          *bool           `json:"ignored,omitempty"`
	Postgres         *DataPostgresIndex `json:"postgres,omitempty"`
}

type DataColumnDetails struct {
	Identity   string  `json:"identity"` // none | always | by_default | auto_increment | unknown
	Sequence   *string `json:"sequence,omitempty"`
	Expression *string `json:"expression,omitempty"`
	Collation  *string `json:"collation,omitempty"`
	Extra      string  `json:"extra,omitempty"`
}

type DataCheck struct {
	Name       string `json:"name"`
	Definition string `json:"definition"`
	Validated  *bool  `json:"validated,omitempty"`
	Enforced   *bool  `json:"enforced,omitempty"`
}

type DataForeignKeyDetails struct {
	Deferrable        *bool `json:"deferrable,omitempty"`
	InitiallyDeferred *bool `json:"initiallyDeferred,omitempty"`
	Validated         *bool `json:"validated,omitempty"`
	Enforced          *bool `json:"enforced,omitempty"`
}

// DataReference is another table's foreign key that points at the inspected
// table. It is an observation, not a guarantee about the delete action or
// whether the constraint is enforced in the execution session.
type DataReference struct {
	Schema   string `json:"schema"`
	Table    string `json:"table"`
	Name     string `json:"name,omitempty"`
	OnDelete string `json:"onDelete,omitempty"`
	OnUpdate string `json:"onUpdate,omitempty"`
}

type DataTransactions struct {
	DML DataCapability `json:"dml"`
	DDL DataCapability `json:"ddl"`
}

type DataTrigger struct {
	Name               string `json:"name"`
	Definition         string `json:"definition"`
	Enabled            string `json:"enabled,omitempty"`
	FunctionDefinition string `json:"functionDefinition,omitempty"`
}

// DataSQLiteFileIdentity records a local filesystem observation, not a pinned
// SQLite file handle. Runtime file information is intentionally not serialized.
// Renaming or replacing a file behind an open connection requires inspection
// on the execution connection before any write; paths alone are insufficient.
type DataSQLiteFileIdentity struct {
	Path         string `json:"path"`
	reportedPath string
	info         os.FileInfo
}

// DataTableInfo adds operation metadata without changing Table's browsing
// contract. Missing map entries are unknown. Basic Table metadata may still
// be present when advanced inspection is unsupported. Callers must check
// the relevant capabilities and the facts required by their operation.
type DataTableInfo struct {
	Table             *TableInfo                       `json:"table,omitempty"`
	Capabilities      DataCapabilities                 `json:"capabilities"`
	ServerProduct     string                           `json:"serverProduct,omitempty"`
	ServerVersion     string                           `json:"serverVersion,omitempty"`
	StorageEngine     string                           `json:"storageEngine,omitempty"`
	SQLiteFile        *DataSQLiteFileIdentity          `json:"sqliteFile,omitempty"`
	Transactions      *DataTransactions                `json:"transactions,omitempty"`
	ColumnKinds       map[string]string                `json:"columnKinds,omitempty"`
	ColumnDetails     map[string]DataColumnDetails     `json:"columnDetails,omitempty"`
	IndexDetails      map[string]DataIndexDetails      `json:"indexDetails,omitempty"`
	Checks            []DataCheck                      `json:"checks,omitempty"`
	ForeignKeyDetails map[string]DataForeignKeyDetails `json:"foreignKeyDetails,omitempty"`
	Triggers          []DataTrigger                    `json:"triggers,omitempty"`
	ReferencedBy      []DataReference                  `json:"referencedBy,omitempty"`

	PostgresPrivileges *DataPostgresPrivileges `json:"postgresPrivileges,omitempty"`
	MySQLPrivileges    *DataMySQLPrivileges    `json:"mysqlPrivileges,omitempty"`

	PostgresIdentity *DataPostgresIdentity `json:"postgresIdentity,omitempty"`
	MySQLIdentity    *DataMySQLIdentity    `json:"mysqlIdentity,omitempty"`
	PostgresTable    *DataPostgresTable    `json:"postgresTable,omitempty"`
}

func dataUnknown(reason string) DataCapability {
	return DataCapability{Status: DataUnknown, Code: "METADATA_INCOMPLETE", Reason: reason}
}

func dataSupported(reason string) DataCapability {
	return DataCapability{Status: DataSupported, Reason: reason}
}

func dataUnsupported(reason string) DataCapability {
	return DataCapability{Status: DataUnsupported, Code: "CAPABILITY_UNSUPPORTED", Reason: reason}
}

func dataText(value any) *string {
	if value == nil {
		return nil
	}
	text := str(value)
	return &text
}

func dataBool(value any) *bool {
	if value == nil {
		return nil
	}
	flag := truthy(value)
	return &flag
}

// InspectDataTable only reads catalogs. These observations are not a shared
// snapshot or a write grant; the operation planner must revalidate before use.
func (d *DB) InspectDataTable(ctx context.Context, schema, name string) (DataTableInfo, error) {
	unknown := dataUnknown("Advanced metadata has not been verified for this table.")
	out := DataTableInfo{Capabilities: DataCapabilities{
		Inspection: unknown, MetadataVisibility: unknown, Columns: unknown,
		Indexes: unknown, Checks: unknown, Triggers: unknown, ForeignKeys: unknown, ReferencedBy: unknown,
		DatabaseIdentity: unknown, Permissions: unknown, Transactions: unknown,
	}}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	switch d.driver {
	case Postgres, MySQL, SQLite:
	default:
		out.Capabilities.Inspection = dataUnsupported(fmt.Sprintf("Data-operation inspection for %s is not supported.", d.driver))
		return out, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	t, err := d.Table(ctx, schema, name)
	if err != nil {
		return out, err
	}
	out.Table = &t
	if t.Kind != "table" {
		out.Capabilities.Inspection = dataUnsupported("Data operations require a table; views are not supported here.")
		return out, nil
	}
	switch d.driver {
	case Postgres:
		d.inspectPostgresData(ctx, &out)
	case SQLite:
		d.inspectSQLiteData(ctx, &out)
	case MySQL:
		d.inspectMySQLData(ctx, &out)
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	return out, nil
}

func (d *DB) inspectSQLiteData(ctx context.Context, out *DataTableInfo) {
	t, c := out.Table, &out.Capabilities
	s := d.Quote(t.Schema)
	c.Checks = dataUnknown("CHECK expressions are not exposed by these SQLite PRAGMAs; the original DDL is retained for review.")
	c.DatabaseIdentity = dataUnknown("The physical SQLite file identity has not been verified.")
	c.Permissions = dataUnknown("Successful catalog reads do not establish write or DDL permission.")
	c.ForeignKeys = dataUnknown("SQLite foreign_key_list does not expose constraint deferrability; no deferral mode is assumed.")
	if len(t.ForeignKeys) == 0 {
		c.ForeignKeys = dataSupported("The inspected table has no foreign keys.")
	}

	regular, withoutRowid := false, false
	flags, err := d.maps(ctx, "PRAGMA "+s+".table_list")
	if err == nil {
		for _, row := range flags {
			if str(row["name"]) != t.Name || str(row["schema"]) != t.Schema {
				continue
			}
			if str(row["type"]) != "table" {
				c.Inspection = dataUnsupported("Virtual and module-managed SQLite tables are not supported for data operations.")
				return
			}
			if row["wr"] != nil {
				regular, withoutRowid = true, truthy(row["wr"])
			}
			break
		}
	}
	if regular {
		c.Inspection = dataSupported("SQLite catalog inspection is available; completeness is reported separately for each scope.")
		c.MetadataVisibility = dataSupported("The selected SQLite schema catalog is not filtered by table or column grants; individual reads still report their own failures.")
		c.Transactions = dataSupported("The object is an ordinary SQLite table with transactional DML and DDL; write permission is checked separately.")
		out.Transactions = &DataTransactions{DML: c.Transactions, DDL: c.Transactions}
		d.inspectSQLiteDataFile(ctx, out)
	} else {
		c.Inspection = dataUnknown("SQLite table flags could not be verified.")
		c.Transactions = dataUnknown("Transaction support is not assumed without verified table flags.")
	}

	columnsRead := d.inspectSQLiteDataColumns(ctx, out)
	hasPrimaryIndex, indexesRead := d.inspectSQLiteDataIndexes(ctx, out)
	if columnsRead && regular && indexesRead {
		var key []int
		for i := range t.Columns {
			if t.Columns[i].Key {
				key = append(key, i)
			}
		}
		// An INTEGER key is a rowid alias only when the table has rowids
		// and SQLite did not create a separate primary-key index.
		if !withoutRowid && !hasPrimaryIndex && len(key) == 1 {
			col := &t.Columns[key[0]]
			if strings.EqualFold(strings.TrimSpace(col.Type), "INTEGER") {
				col.AutoInc, col.Nullable = true, false
			}
		}
	} else if columnsRead {
		c.Columns = dataUnknown("Columns were read, but rowid generation could not be verified from table and index metadata.")
	}

	d.inspectSQLiteDataReferences(ctx, out)
	triggers, err := d.maps(ctx, "SELECT name, sql FROM "+s+".sqlite_master WHERE tbl_name = ? AND type = 'trigger' ORDER BY name", t.Name)
	if err != nil {
		c.Triggers = dataUnknown("Persistent trigger definitions could not be read.")
		return
	}
	out.Triggers = make([]DataTrigger, 0, len(triggers))
	c.Triggers = dataSupported("Persistent triggers in the selected schema were read; connection-local temporary triggers are outside this scope.")
	for _, row := range triggers {
		definition := str(row["sql"])
		out.Triggers = append(out.Triggers, DataTrigger{Name: str(row["name"]), Definition: definition})
		if definition == "" {
			c.Triggers = dataUnknown("A persistent trigger has no readable definition.")
		}
	}
}

// inspectSQLiteDataReferences reads the foreign keys of every table in the
// schema that point at this one. SQLite has no reverse catalog, so each
// table's foreign_key_list is read; the work is bounded by the schema.
func (d *DB) inspectSQLiteDataReferences(ctx context.Context, out *DataTableInfo) {
	t, c := out.Table, &out.Capabilities
	out.ReferencedBy = []DataReference{}
	c.ReferencedBy = dataUnknown("SQLite tables that reference this one could not be read.")
	s := d.Quote(t.Schema)
	tables, err := d.maps(ctx, "SELECT name FROM "+s+".sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		return
	}
	seen := map[string]bool{}
	for _, row := range tables {
		name := str(row["name"])
		fks, err := d.maps(ctx, "PRAGMA "+s+".foreign_key_list("+d.Quote(name)+")")
		if err != nil {
			return
		}
		for _, fk := range fks {
			if !strings.EqualFold(str(fk["table"]), t.Name) {
				continue
			}
			id := str(fk["id"])
			key := name + "\x00" + id
			if seen[key] {
				continue
			}
			seen[key] = true
			out.ReferencedBy = append(out.ReferencedBy, DataReference{
				Schema: t.Schema, Table: name, Name: "fk_" + name + "_" + id,
				OnDelete: str(fk["on_delete"]), OnUpdate: str(fk["on_update"]),
			})
		}
	}
	c.ReferencedBy = dataSupported("SQLite tables in the selected schema were read for foreign keys that reference this table; connection-local state and trigger effects remain separate.")
}

func (d *DB) inspectSQLiteDataFile(ctx context.Context, out *DataTableInfo) {
	out.SQLiteFile = nil
	out.Capabilities.DatabaseIdentity = dataUnknown("The SQLite database path or local filesystem identity could not be verified.")
	// Attached and temporary databases belong to individual connections, while
	// these catalog reads use a pool. Do not identify them from another session.
	if out.Table.Schema != "main" {
		out.Capabilities.DatabaseIdentity = dataUnknown("Attached and temporary SQLite databases require inspection on a pinned execution connection.")
		return
	}
	rows, err := d.maps(ctx, "PRAGMA database_list")
	if err != nil {
		return
	}
	var reported string
	for _, row := range rows {
		if str(row["name"]) == "main" {
			reported = str(row["file"])
			break
		}
	}
	if reported == "" {
		out.Capabilities.DatabaseIdentity = dataUnknown("SQLite did not report a filesystem path; in-memory and temporary databases have no verifiable file identity here.")
		return
	}
	before, err := os.Stat(reported)
	if err != nil || !before.Mode().IsRegular() {
		return
	}
	canonical, err := filepath.EvalSymlinks(reported)
	if err != nil {
		return
	}
	canonical, err = filepath.Abs(canonical)
	if err != nil {
		return
	}
	after, err := os.Stat(canonical)
	if err != nil || !os.SameFile(before, after) {
		return
	}
	out.SQLiteFile = &DataSQLiteFileIdentity{Path: canonical, reportedPath: reported, info: after}
	out.Capabilities.DatabaseIdentity = dataSupported("The main database's canonical local path and filesystem identity were observed; the execution connection must revalidate before writing.")
}

// SameSQLiteFile compares filesystem observations, including hardlink aliases.
// A nil result means unknown. A non-nil result does not establish which file
// an existing SQLite handle references after an external rename/replacement,
// and must not by itself authorize writes or destructive operations.
func (a DataTableInfo) SameSQLiteFile(b DataTableInfo) (*bool, DataCapability) {
	if a.Capabilities.DatabaseIdentity.Status != DataSupported || b.Capabilities.DatabaseIdentity.Status != DataSupported {
		return nil, dataUnknown("Both SQLite filesystem identities must be inspected before comparison.")
	}
	for _, identity := range []*DataSQLiteFileIdentity{a.SQLiteFile, b.SQLiteFile} {
		if identity == nil || identity.info == nil || identity.Path == "" || identity.reportedPath == "" {
			return nil, dataUnknown("Runtime SQLite file observations are missing; serialized paths are not identity evidence.")
		}
		for _, path := range []string{identity.reportedPath, identity.Path} {
			current, err := os.Stat(path)
			if err != nil || !os.SameFile(identity.info, current) {
				return nil, dataUnknown("A SQLite file path changed or became unavailable after inspection; inspect again before use.")
			}
		}
	}
	return dataBool(os.SameFile(a.SQLiteFile.info, b.SQLiteFile.info)), dataSupported("The local filesystem observations were compared and still match their observed paths; this is not an execution grant.")
}

func (d *DB) inspectSQLiteDataColumns(ctx context.Context, out *DataTableInfo) bool {
	t := out.Table
	rows, err := d.maps(ctx, "PRAGMA "+d.Quote(t.Schema)+".table_xinfo("+d.Quote(t.Name)+")")
	if err != nil || len(rows) == 0 {
		out.Capabilities.Columns = dataUnknown("SQLite table_xinfo could not provide the full column list.")
		return false
	}
	sort.Slice(rows, func(i, j int) bool { return num(rows[i]["cid"]) < num(rows[j]["cid"]) })
	columns := make([]Column, 0, len(rows))
	kinds := make(map[string]string, len(rows))
	capability := dataSupported("Column types, defaults, nullability and ordinary column kinds were read from SQLite catalogs.")
	for _, row := range rows {
		if row["hidden"] == nil {
			out.Capabilities.Columns = dataUnknown("SQLite did not return column generation flags.")
			return false
		}
		col := Column{Name: str(row["name"]), Type: str(row["type"]), Nullable: !truthy(row["notnull"]), Key: num(row["pk"]) > 0}
		if row["dflt_value"] != nil {
			def := str(row["dflt_value"])
			col.Default = &def
		}
		kind := "ordinary"
		switch num(row["hidden"]) {
		case 0:
		case 2:
			kind = "virtual"
			capability = dataUnknown("Generated column kinds were read, but their expressions require additional inspection; they must not be inserted into directly.")
		case 3:
			kind = "stored"
			capability = dataUnknown("Generated column kinds were read, but their expressions require additional inspection; they must not be inserted into directly.")
		case 1:
			kind = "hidden"
			capability = dataUnknown("A hidden column requires module-specific metadata.")
		default:
			out.Capabilities.Columns = dataUnknown("SQLite returned an unrecognized column generation flag.")
			return false
		}
		columns = append(columns, col)
		kinds[col.Name] = kind
	}
	t.Columns, out.ColumnKinds = columns, kinds
	out.Capabilities.Columns = capability
	return true
}

func (d *DB) inspectSQLiteDataIndexes(ctx context.Context, out *DataTableInfo) (bool, bool) {
	t := out.Table
	rows, err := d.maps(ctx, "PRAGMA "+d.Quote(t.Schema)+".index_list("+d.Quote(t.Name)+")")
	if err != nil {
		out.Capabilities.Indexes = dataUnknown("SQLite index_list could not be read.")
		return false, false
	}
	out.IndexDetails = make(map[string]DataIndexDetails, len(rows))
	capability := dataSupported("Plain index key terms, order and collations were read from SQLite catalogs.")
	hasPrimary := false
	for _, row := range rows {
		if row["partial"] == nil || row["origin"] == nil {
			out.Capabilities.Indexes = dataUnknown("SQLite did not return index classification flags.")
			return false, false
		}
		name := str(row["name"])
		hasPrimary = hasPrimary || str(row["origin"]) == "pk"
		terms, err := d.maps(ctx, "PRAGMA "+d.Quote(t.Schema)+".index_xinfo("+d.Quote(name)+")")
		if err != nil || len(terms) == 0 {
			out.Capabilities.Indexes = dataUnknown("SQLite index_xinfo could not provide all index terms.")
			return hasPrimary, false
		}
		sort.Slice(terms, func(i, j int) bool { return num(terms[i]["seqno"]) < num(terms[j]["seqno"]) })
		details := DataIndexDetails{Partial: truthy(row["partial"]), Terms: []DataIndexTerm{}}
		if details.Partial {
			capability = dataUnknown("A partial index requires its predicate to be inspected; it must not be treated as an ordinary unique key.")
		}
		for _, term := range terms {
			if term["key"] == nil {
				out.Capabilities.Indexes = dataUnknown("SQLite did not distinguish index key terms from auxiliary terms.")
				return hasPrimary, false
			}
			if !truthy(term["key"]) {
				continue
			}
			x := DataIndexTerm{Expression: num(term["cid"]) == -2, Desc: truthy(term["desc"])}
			if term["name"] != nil {
				column := str(term["name"])
				x.Column = &column
			}
			if term["coll"] != nil {
				collation := str(term["coll"])
				x.Collation = &collation
			}
			if x.Expression || x.Column == nil || x.Collation == nil || term["desc"] == nil {
				capability = dataUnknown("An index term needs additional expression, column, order or collation metadata before it can be used as a match key.")
			}
			details.Terms = append(details.Terms, x)
		}
		out.IndexDetails[name] = details
	}
	for _, index := range t.Indexes {
		if _, ok := out.IndexDetails[index.Name]; !ok {
			capability = dataUnknown("A primary key or index has no matching index_xinfo entry; missing details must not be inferred.")
		}
	}
	out.Capabilities.Indexes = capability
	return hasPrimary, true
}
