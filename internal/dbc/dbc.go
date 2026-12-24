// Package dbc talks to databases for the Database tool — PostgreSQL, MySQL /
// MariaDB and SQLite through database/sql: the schema tree, a table's
// structure and DDL, pages of rows, the grid's edits saved by key in one
// transaction, and SQL from the editor, run on one session per query tab so
// BEGIN … COMMIT, SET and USE carry over from one run to the next.
package dbc

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	_ "github.com/mattn/go-sqlite3"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// Engines.
const (
	Postgres      = "postgres"
	MySQL         = "mysql"
	SQLite        = "sqlite"
	MongoDB       = "mongodb"
	ClickHouse    = "clickhouse"
	Redis         = "redis"         // reached through internal/redisc (Open doesn't take it)
	Elasticsearch = "elasticsearch" // reached through internal/esc (Open doesn't take it)
	S3            = "s3"            // object storage, reached through internal/s3c (Open doesn't take it)
)

// MaxRows is the most rows one call brings back (an export of a whole table).
const MaxRows = 100000

// Spec is how to reach a database. For SQLite, Database is the file.
type Spec struct {
	Driver   string
	Host     string
	Port     int
	User     string
	Password string
	Database string
	Token    string // S3: the session token (User: the access key ID, Password: the secret key)
	// Params: extra connection parameters, name=value joined by & ("sslmode=require").
	Params string
	// Dial opens the connections to the server (nil: the driver's own) — Settings › Network's pool for the db
	// binding (US-P44.3.4). The engines' own connect timeouts (connect_timeout, timeout, dial_timeout,
	// connectTimeoutMS) bound it through ctx. SQLite never dials.
	Dial DialFunc
}

// DialFunc opens a connection, like net.Dialer.DialContext.
type DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error)

// DefaultPort is the engine's usual port (0: SQLite has none).
func DefaultPort(driver string) int {
	switch driver {
	case Postgres:
		return 5432
	case MySQL:
		return 3306
	case MongoDB:
		return 27017
	case ClickHouse:
		return 9000
	case Redis:
		return 6379
	case Elasticsearch:
		return 9200
	}
	return 0
}

// Schema is a schema (PostgreSQL), a database (MySQL) or an attached file
// (SQLite, "main") with its tables and views. Current: the one the
// connection is in.
type Schema struct {
	Name    string   `json:"name"`
	Current bool     `json:"current,omitempty"`
	Objects []Object `json:"objects"`
	System  bool     `json:"system,omitempty"` // the server's own, read only (SystemTree)
}

// Object is a table or a view.
type Object struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`             // table | view
	Type   string `json:"type,omitempty"`   // PostgreSQL: matview | foreign | partitioned ("": a plain table or view)
	Engine string `json:"engine,omitempty"` // ClickHouse: MergeTree, MaterializedView, Dictionary, Distributed…
}

// Column is one column of a table. Key: part of the primary key.
type Column struct {
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	Nullable bool    `json:"nullable,omitempty"`
	Default  *string `json:"default,omitempty"`
	Key      bool    `json:"key,omitempty"`
	AutoInc  bool    `json:"autoInc,omitempty"`
	Comment  string  `json:"comment,omitempty"`
}

type Index struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique,omitempty"`
	Primary bool     `json:"primary,omitempty"`
}

type ForeignKey struct {
	Name       string   `json:"name"`
	Columns    []string `json:"columns"`
	RefSchema  string   `json:"refSchema,omitempty"`
	RefTable   string   `json:"refTable"`
	RefColumns []string `json:"refColumns"`
	OnUpdate   string   `json:"onUpdate,omitempty"`
	OnDelete   string   `json:"onDelete,omitempty"`
}

// TableInfo is a table's (or a view's) structure and the SQL that makes it.
type TableInfo struct {
	Schema      string       `json:"schema"`
	Name        string       `json:"name"`
	Kind        string       `json:"kind"` // table | view
	Type        string       `json:"type,omitempty"` // an Object's
	Columns     []Column     `json:"columns"`
	Indexes     []Index      `json:"indexes"`
	ForeignKeys []ForeignKey `json:"foreignKeys"`
	DDL         string       `json:"ddl"`
}

// Sort is one column the rows are ordered by.
type Sort struct {
	Col  string `json:"col"`
	Desc bool   `json:"desc,omitempty"`
}

// RowsReq is a page of a table's rows. Where is a filter as typed (SQL);
// Sorts are the columns to sort by, in order (Order/Desc: one column, the
// older form).
type RowsReq struct {
	Database string `json:"database,omitempty"` // PostgreSQL: another database on the server ("" = the connection's)
	Schema string `json:"schema"`
	Table  string `json:"table"`
	Where  string `json:"where,omitempty"`
	Order  string `json:"order,omitempty"` // the older single-column form: use Sorts
	Desc   bool   `json:"desc,omitempty"`
	Sorts  []Sort `json:"sorts,omitempty"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
	Docs   bool   `json:"docs,omitempty"` // MongoDB: each document whole, as one cell (the Documents view)
}

type ResultCol struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Result is what one statement did: its rows (values as JSON can carry them:
// null, numbers, booleans, text; big integers and binary data as text), or
// how many rows it changed (-1: the engine didn't say).
type Result struct {
	Statement string      `json:"statement"`
	Columns   []ResultCol `json:"columns"`
	Rows      [][]any     `json:"rows"`
	Query     bool        `json:"query,omitempty"` // it returned rows
	Affected  int64       `json:"affected"`
	More      bool        `json:"more,omitempty"` // more rows than the limit: cut there
	Ms        int64       `json:"ms"`
	Error     string      `json:"error,omitempty"`
	ErrorPos  int         `json:"errorPos,omitempty"` // where in the statement the engine says the error is: 1-based, in characters (0: it didn't say)
	// Stats: ClickHouse, what the statement read and wrote (nil for the other engines).
	Stats *QueryStats `json:"stats,omitempty"`
	// Shell: MongoDB, the result as mongosh writes it — each document, or the value (nil for SQL).
	Shell []string `json:"shell"`
}

// Edit is one change from the grid. Key finds the row (its primary key, or
// all its values when the table has none); Values are the columns to set.
type Edit struct {
	Op     string         `json:"op"` // update | insert | delete
	Key    map[string]any `json:"key,omitempty"`
	Values map[string]any `json:"values,omitempty"`
	// Old: the row as it was (an update's or a delete's), for the SQL that undoes the save.
	Old map[string]any `json:"old,omitempty"`
}

type EditReq struct {
	Database string `json:"database,omitempty"` // PostgreSQL: another database on the server ("" = the connection's)
	Schema string `json:"schema"`
	Table  string `json:"table"`
	Edits  []Edit `json:"edits"`
}

// DB is an open database: a pool for browsing, and one connection per query
// tab (its session).
type DB struct {
	driver   string
	sql      *sql.DB
	mu       sync.Mutex
	sessions map[string]*sql.Conn
	mongo    *mongo.Client     // MongoDB (sql is nil)
	mdb      string            // MongoDB: the database a query tab starts in
	mcur     map[string]string // MongoDB: each query tab's database (use …)
	spec     Spec              // how it was opened: PostgreSQL's other databases open the same way
	cur      string            // PostgreSQL: the database the connection is in
	others   map[string]*DB    // PostgreSQL: the server's other databases, opened when browsed
	used     map[string]string // each query tab's schema (database) it was last moved into
	chRO     bool              // ClickHouse: query tabs run with readonly=1 (SetReadOnly)
}

// Open connects and checks that the database answers.
func Open(ctx context.Context, s Spec) (*DB, error) {
	if s.Driver == MongoDB {
		return openMongo(ctx, s)
	}
	name, dsn, err := dsnOf(s)
	if err != nil {
		return nil, err
	}
	db, err := openSQL(name, dsn, s.Dial)
	if err != nil {
		return nil, err
	}
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := db.PingContext(pctx); err != nil {
		db.Close()
		if pctx.Err() != nil && ctx.Err() == nil {
			return nil, errors.New("the database didn't answer in time")
		}
		return nil, err
	}
	return &DB{driver: s.Driver, sql: db, sessions: map[string]*sql.Conn{}, spec: s}, nil
}

// Databases lists the server's databases when a connection is in one at a
// time (PostgreSQL) — the tree's first level; nil for the engines whose tree
// already shows them all. (ServerDatabases is the list a connection editor offers.)
func (d *DB) Databases(ctx context.Context) ([]string, error) {
	if d.driver != Postgres {
		return nil, nil
	}
	rows, err := d.maps(ctx, `SELECT datname AS name FROM pg_database WHERE datallowconn AND NOT datistemplate ORDER BY datname`)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, str(r["name"]))
	}
	return out, nil
}

// At is the database to work in: this one ("" or its own name), or —
// PostgreSQL — another database on the same server, opened the same way
// (through the same tunnel) the first time it's used and kept with this one.
func (d *DB) At(ctx context.Context, database string) (*DB, error) {
	if d.driver != Postgres || database == "" {
		return d, nil
	}
	d.mu.Lock()
	cur := d.cur
	d.mu.Unlock()
	if cur == "" {
		_, cur = d.Info(ctx)
		d.mu.Lock()
		d.cur = cur
		d.mu.Unlock()
	}
	if database == cur {
		return d, nil
	}
	d.mu.Lock()
	o := d.others[database]
	d.mu.Unlock()
	if o != nil {
		return o, nil
	}
	s := d.spec
	s.Database = database
	o, err := Open(ctx, s)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", database, err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if old := d.others[database]; old != nil { // opened meanwhile
		go o.Close()
		return old, nil
	}
	if d.others == nil {
		d.others = map[string]*DB{}
	}
	d.others[database] = o
	return o, nil
}

func dsnOf(s Spec) (string, string, error) {
	params, err := url.ParseQuery(strings.TrimPrefix(strings.TrimSpace(s.Params), "?"))
	if err != nil {
		return "", "", fmt.Errorf("the connection parameters should be name=value pairs joined by &: %w", err)
	}
	host, port := s.Host, s.Port
	if host == "" {
		host = "127.0.0.1"
	}
	if port == 0 {
		port = DefaultPort(s.Driver)
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	switch s.Driver {
	case Postgres:
		if params.Get("connect_timeout") == "" {
			params.Set("connect_timeout", "15")
		}
		if params.Get("application_name") == "" {
			params.Set("application_name", "Melaio")
		}
		// TLS the connection doesn't set stays at the default: pgx would otherwise take PGSSLMODE, PGSSLROOTCERT…
		// from the environment and the certificates in ~/.postgresql, which the connection never asked for.
		if !params.Has("sslmode") {
			params.Set("sslmode", "prefer") // TLS when the server has it, plain when it hasn't
		}
		for _, k := range []string{"sslrootcert", "sslcert", "sslkey"} {
			if !params.Has(k) {
				params.Set(k, "")
			}
		}
		// No database: the maintenance one, not the user's name (libpq's default), which often doesn't exist.
		dbName := s.Database
		if dbName == "" {
			dbName = "postgres"
		}
		u := url.URL{Scheme: "postgres", Host: addr, Path: "/" + dbName, RawQuery: params.Encode()}
		if s.User != "" && s.Password != "" {
			u.User = url.UserPassword(s.User, s.Password)
		} else if s.User != "" {
			u.User = url.User(s.User)
		}
		return "pgx", u.String(), nil
	case MySQL:
		c := mysql.NewConfig()
		c.User, c.Passwd, c.Net, c.Addr, c.DBName = s.User, s.Password, "tcp", addr, s.Database
		c.Timeout = 15 * time.Second
		c.ClientFoundRows = true // an update reports the rows it matched, not only those it changed
		dsn := c.FormatDSN()
		if len(params) > 0 {
			sep := "?"
			if strings.Contains(dsn, "?") {
				sep = "&"
			}
			dsn += sep + params.Encode()
		}
		if _, err := mysql.ParseDSN(dsn); err != nil {
			return "", "", fmt.Errorf("the connection parameters: %w", err)
		}
		return "mysql", dsn, nil
	case ClickHouse:
		if params.Get("dial_timeout") == "" {
			params.Set("dial_timeout", "15s")
		}
		u := url.URL{Scheme: "clickhouse", Host: addr, Path: "/" + s.Database, RawQuery: params.Encode()}
		if s.User != "" {
			u.User = url.UserPassword(s.User, s.Password)
		}
		return "clickhouse", u.String(), nil
	case SQLite:
		p := strings.TrimSpace(s.Database)
		if rest, ok := strings.CutPrefix(p, "~/"); ok {
			if home, err := os.UserHomeDir(); err == nil {
				p = filepath.Join(home, rest)
			}
		}
		if !filepath.IsAbs(p) {
			return "", "", fmt.Errorf("%s isn't a full path", p)
		}
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			return "", "", fmt.Errorf("%s isn't a database file", p)
		}
		if params.Get("_busy_timeout") == "" {
			params.Set("_busy_timeout", "5000")
		}
		esc := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(p)
		return "sqlite3", "file:" + esc + "?" + params.Encode(), nil
	}
	return "", "", fmt.Errorf("unknown database type %q", s.Driver)
}

// openSQL: the database/sql pool for dsn, its connections opened by dial when there is one (SQLite: never — a file).
func openSQL(driver, dsn string, dial DialFunc) (*sql.DB, error) {
	if dial == nil {
		return sql.Open(driver, dsn)
	}
	switch driver {
	case "pgx":
		cfg, err := pgx.ParseConfig(dsn)
		if err != nil {
			return nil, err
		}
		cfg.DialFunc = dial
		// The host goes to dial as it is, not looked up here first: a proxy resolves it on its side.
		cfg.LookupFunc = func(_ context.Context, host string) ([]string, error) { return []string{host}, nil }
		return stdlib.OpenDB(*cfg), nil
	case "mysql":
		cfg, err := mysql.ParseDSN(dsn)
		if err != nil {
			return nil, err
		}
		cfg.DialFunc = dial
		conn, err := mysql.NewConnector(cfg)
		if err != nil {
			return nil, err
		}
		return sql.OpenDB(conn), nil
	case "clickhouse":
		opt, err := clickhouse.ParseDSN(dsn)
		if err != nil {
			return nil, err
		}
		// clickhouse-go bounds only its own dialer by dial_timeout: a dialer given to it gets the caller's context.
		opt.DialContext = func(ctx context.Context, addr string) (net.Conn, error) {
			if opt.DialTimeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, opt.DialTimeout)
				defer cancel()
			}
			return dial(ctx, "tcp", addr)
		}
		return clickhouse.OpenDB(opt), nil
	}
	return sql.Open(driver, dsn)
}

// Close ends the sessions and the pool.
func (d *DB) Close() error {
	d.mu.Lock()
	for id, c := range d.sessions {
		_ = c.Close()
		delete(d.sessions, id)
	}
	d.mcur = nil
	others := d.others
	d.others = nil
	d.mu.Unlock()
	for _, o := range others {
		_ = o.Close()
	}
	if d.mongo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return d.mongo.Disconnect(ctx)
	}
	return d.sql.Close()
}

// Info is the server's version and the database the connection is in.
func (d *DB) Info(ctx context.Context) (version, current string) {
	if d.mongo != nil {
		return d.mgInfo(ctx)
	}
	vq, cq := "SELECT sqlite_version()", ""
	switch d.driver {
	case ClickHouse:
		vq, cq = "SELECT version()", "SELECT currentDatabase()"
	case Postgres:
		vq, cq = "SHOW server_version", "SELECT current_database()"
	case MySQL:
		vq, cq = "SELECT VERSION()", "SELECT COALESCE(DATABASE(), '')"
	}
	var v, c sql.NullString
	_ = d.sql.QueryRowContext(ctx, vq).Scan(&v)
	if cq != "" {
		_ = d.sql.QueryRowContext(ctx, cq).Scan(&c)
	}
	return v.String, c.String
}

// ServerDatabases lists the databases on the server the user can connect to —
// offered when picking one for a connection (SQLite: none).
func (d *DB) ServerDatabases(ctx context.Context) []string {
	var q string
	switch d.driver {
	case Postgres:
		q = "SELECT datname AS name FROM pg_database WHERE datallowconn AND NOT datistemplate ORDER BY datname"
	case MySQL:
		q = "SELECT SCHEMA_NAME AS name FROM information_schema.SCHEMATA WHERE SCHEMA_NAME NOT IN (" + mysqlSystem + ") ORDER BY SCHEMA_NAME"
	default:
		return nil
	}
	rows, err := d.maps(ctx, q)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, str(r["name"]))
	}
	return out
}

// Quote quotes an identifier for the engine.
func (d *DB) Quote(name string) string { return quoteIdent(d.driver, name) }

// quoteIdent quotes an identifier for a driver, without a connection.
func quoteIdent(driver, name string) string {
	if driver == MySQL {
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	}
	if driver == ClickHouse {
		return "`" + strings.ReplaceAll(name, "`", "\\`") + "`"
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func (d *DB) qualified(schema, table string) string { return qualifiedIdent(d.driver, schema, table) }

// qualifiedIdent names a table for a driver, without a connection.
func qualifiedIdent(driver, schema, table string) string {
	if schema == "" || (driver == SQLite && schema == "main") {
		return quoteIdent(driver, table)
	}
	return quoteIdent(driver, schema) + "." + quoteIdent(driver, table)
}

// maps runs a query and gives each row as column (lower case) → value.
func (d *DB) maps(ctx context.Context, q string, args ...any) ([]map[string]any, error) {
	rows, err := d.sql.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			m[strings.ToLower(c)] = vals[i]
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case time.Time:
		return x.Format(time.RFC3339)
	}
	return fmt.Sprint(v)
}

func num(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(x)
	case bool:
		if x {
			return 1
		}
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(str(v)), 10, 64)
	return n
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case nil:
		return false
	}
	switch strings.ToLower(strings.TrimSpace(str(v))) {
	case "1", "t", "true", "y", "yes":
		return true
	}
	return false
}

func splitTab(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, "\t")
}

// pgTypes: the relkinds Object.Type tells apart from a plain table or view.
var pgTypes = map[string]string{"m": "matview", "f": "foreign", "p": "partitioned"}

const mysqlSystem = "'information_schema', 'performance_schema', 'mysql', 'sys'"

// Tree lists the schemas (MySQL: the databases the user can see; SQLite: the
// attached files) with their tables and views.
func (d *DB) Tree(ctx context.Context) ([]Schema, error) { return d.tree(ctx, false) }

// SystemTree is Tree with the server's own schemas after the others, marked
// System (US-P6.2.2): never PostgreSQL's pg_toast*, pg_temp_* and pg_toast_temp_*.
func (d *DB) SystemTree(ctx context.Context) ([]Schema, error) { return d.tree(ctx, true) }

func (d *DB) tree(ctx context.Context, system bool) ([]Schema, error) {
	if d.mongo != nil {
		return d.mgTree(ctx)
	}
	// The conditions that leave the server's own schemas out, unless they are asked for.
	notIn := func(own string) string {
		if system {
			return " <> ''"
		}
		return " NOT IN (" + own + ")"
	}
	pgShown := "left(nspname, 3) <> 'pg_' AND nspname <> 'information_schema'"
	if system {
		pgShown = "nspname !~ '^pg_(toast|temp_)'"
	}
	var names, objs []map[string]any
	var err error
	switch d.driver {
	case ClickHouse:
		if names, err = d.maps(ctx, "SELECT name, name = currentDatabase() AS cur, name IN ("+chSystem+") AS is_sys FROM system.databases WHERE name"+notIn(chSystem)+" ORDER BY is_sys, name"); err != nil {
			return nil, err
		}
		objs, err = d.maps(ctx, "SELECT database AS s, name, engine AS k FROM system.tables WHERE database"+notIn(chSystem)+" AND NOT is_temporary ORDER BY 1, 2")
	case Postgres:
		if names, err = d.maps(ctx, `SELECT nspname AS name, nspname = current_schema() AS cur, (left(nspname, 3) = 'pg_' OR nspname = 'information_schema') AS is_sys
			FROM pg_namespace WHERE `+pgShown+` ORDER BY is_sys, nspname`); err != nil {
			return nil, err
		}
		objs, err = d.maps(ctx, `SELECT n.nspname AS s, c.relname AS name, c.relkind::text AS k FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f') AND NOT c.relispartition AND `+pgShown+` ORDER BY 1, 2`)
	case MySQL:
		if names, err = d.maps(ctx, "SELECT SCHEMA_NAME AS name, SCHEMA_NAME = DATABASE() AS cur, SCHEMA_NAME IN ("+mysqlSystem+") AS is_sys FROM information_schema.SCHEMATA WHERE SCHEMA_NAME"+notIn(mysqlSystem)+" ORDER BY is_sys, SCHEMA_NAME"); err != nil {
			return nil, err
		}
		objs, err = d.maps(ctx, "SELECT TABLE_SCHEMA AS s, TABLE_NAME AS name, TABLE_TYPE AS k FROM information_schema.TABLES WHERE TABLE_SCHEMA"+notIn(mysqlSystem)+" ORDER BY 1, 2")
	default:
		dbs, lerr := d.maps(ctx, "PRAGMA database_list")
		if lerr != nil {
			return nil, lerr
		}
		for _, x := range dbs {
			s := str(x["name"])
			if s == "temp" {
				continue
			}
			names = append(names, map[string]any{"name": s, "cur": s == "main"})
			rows, lerr := d.maps(ctx, "SELECT ? AS s, name, type AS k FROM "+d.Quote(s)+".sqlite_master WHERE type IN ('table', 'view') AND substr(name, 1, 7) <> 'sqlite_' ORDER BY name", s)
			if lerr != nil {
				return nil, lerr
			}
			objs = append(objs, rows...)
		}
	}
	if err != nil {
		return nil, err
	}
	out := make([]Schema, 0, len(names))
	at := map[string]int{}
	for _, n := range names {
		name := str(n["name"])
		at[name] = len(out)
		out = append(out, Schema{Name: name, Current: truthy(n["cur"]), Objects: []Object{}, System: truthy(n["is_sys"])})
	}
	for _, o := range objs {
		i, ok := at[str(o["s"])]
		if !ok {
			continue
		}
		kind := "table"
		if k := str(o["k"]); k == "v" || k == "m" || strings.HasSuffix(strings.ToLower(k), "view") { // VIEW, SYSTEM VIEW, MaterializedView…
			kind = "view"
		}
		obj := Object{Name: str(o["name"]), Kind: kind}
		switch d.driver {
		case ClickHouse:
			obj.Engine = str(o["k"])
		case Postgres:
			obj.Type = pgTypes[str(o["k"])]
		}
		out[i].Objects = append(out[i].Objects, obj)
	}
	return out, nil
}

// Table reads a table's (or view's) columns, indexes, foreign keys and DDL.
func (d *DB) Table(ctx context.Context, schema, name string) (TableInfo, error) {
	var t TableInfo
	var err error
	switch d.driver {
	case Postgres:
		t, err = d.pgTable(ctx, schema, name)
	case MySQL:
		t, err = d.myTable(ctx, schema, name)
	case ClickHouse:
		t, err = d.chTable(ctx, schema, name)
	case MongoDB:
		t, err = d.mgTable(ctx, schema, name)
	default:
		t, err = d.liteTable(ctx, schema, name)
	}
	if err != nil {
		return TableInfo{}, err
	}
	keys := map[string]bool{}
	for _, ix := range t.Indexes {
		if ix.Primary {
			for _, c := range ix.Columns {
				keys[c] = true
			}
		}
	}
	for i := range t.Columns {
		if keys[t.Columns[i].Name] {
			t.Columns[i].Key = true
		}
	}
	if t.Columns == nil {
		t.Columns = []Column{}
	}
	if t.Indexes == nil {
		t.Indexes = []Index{}
	}
	if t.ForeignKeys == nil {
		t.ForeignKeys = []ForeignKey{}
	}
	return t, nil
}

var pgActions = map[string]string{"a": "NO ACTION", "r": "RESTRICT", "c": "CASCADE", "n": "SET NULL", "d": "SET DEFAULT"}

func quoteLit(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func (d *DB) pgTable(ctx context.Context, schema, name string) (TableInfo, error) {
	t := TableInfo{Schema: schema, Name: name, Kind: "table"}
	rel := d.qualified(schema, name)
	k, err := d.maps(ctx, `SELECT relkind::text AS k FROM pg_class WHERE oid = $1::text::regclass`, rel)
	if err != nil {
		return t, err
	}
	if len(k) == 0 {
		return t, fmt.Errorf("%s isn't there anymore", rel)
	}
	kind := str(k[0]["k"])
	t.Type = pgTypes[kind]
	if kind == "v" || kind == "m" {
		t.Kind = "view"
	}
	cols, err := d.maps(ctx, `SELECT a.attname AS name, format_type(a.atttypid, a.atttypmod) AS type, NOT a.attnotnull AS nullable,
		pg_get_expr(ad.adbin, ad.adrelid) AS def, COALESCE(col_description(a.attrelid, a.attnum), '') AS comment, a.attidentity::text AS ident,
		COALESCE(to_jsonb(a)->>'attgenerated', '') AS generated
		FROM pg_attribute a LEFT JOIN pg_attrdef ad ON ad.adrelid = a.attrelid AND ad.adnum = a.attnum
		WHERE a.attrelid = $1::text::regclass AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum`, rel)
	if err != nil {
		return t, err
	}
	idents := map[string]string{}
	generated := map[string]string{}
	for _, c := range cols {
		col := Column{Name: str(c["name"]), Type: str(c["type"]), Nullable: truthy(c["nullable"]), Comment: str(c["comment"])}
		if c["def"] != nil {
			def := str(c["def"])
			col.Default = &def
			col.AutoInc = strings.HasPrefix(def, "nextval(")
		}
		if id := str(c["ident"]); id != "" {
			col.AutoInc, idents[col.Name] = true, id
		}
		if kind := str(c["generated"]); kind != "" {
			switch kind {
			case "s":
				generated[col.Name] = "STORED"
			case "v":
				generated[col.Name] = "VIRTUAL"
			default:
				return t, fmt.Errorf("%s has an unsupported generated column kind", col.Name)
			}
			if col.Default == nil {
				return t, fmt.Errorf("%s's generation expression could not be read", col.Name)
			}
		}
		t.Columns = append(t.Columns, col)
	}
	idx, err := d.maps(ctx, `SELECT i.relname AS name, ix.indisunique AS uniq, ix.indisprimary AS pk,
		array_to_string(ARRAY(SELECT pg_get_indexdef(ix.indexrelid, k + 1, true) FROM generate_subscripts(ix.indkey, 1) AS k ORDER BY k), chr(9)) AS cols,
		pg_get_indexdef(ix.indexrelid) AS def,
		EXISTS (SELECT 1 FROM pg_constraint con WHERE con.conindid = ix.indexrelid AND con.conrelid = ix.indrelid) AS con
		FROM pg_index ix JOIN pg_class i ON i.oid = ix.indexrelid WHERE ix.indrelid = $1::text::regclass ORDER BY ix.indisprimary DESC, i.relname`, rel)
	if err != nil {
		return t, err
	}
	var loose []string // indexes no constraint stands for: their own CREATE INDEX in the DDL
	for _, x := range idx {
		t.Indexes = append(t.Indexes, Index{Name: str(x["name"]), Columns: splitTab(str(x["cols"])), Unique: truthy(x["uniq"]), Primary: truthy(x["pk"])})
		if !truthy(x["con"]) {
			loose = append(loose, str(x["def"]))
		}
	}
	fks, err := d.maps(ctx, `SELECT con.conname AS name,
		array_to_string(ARRAY(SELECT a.attname FROM unnest(con.conkey) WITH ORDINALITY AS k(n, o) JOIN pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = k.n ORDER BY k.o), chr(9)) AS cols,
		fn.nspname AS rs, fc.relname AS rt,
		array_to_string(ARRAY(SELECT a.attname FROM unnest(con.confkey) WITH ORDINALITY AS k(n, o) JOIN pg_attribute a ON a.attrelid = con.confrelid AND a.attnum = k.n ORDER BY k.o), chr(9)) AS rcols,
		con.confupdtype::text AS upd, con.confdeltype::text AS del
		FROM pg_constraint con JOIN pg_class fc ON fc.oid = con.confrelid JOIN pg_namespace fn ON fn.oid = fc.relnamespace
		WHERE con.conrelid = $1::text::regclass AND con.contype = 'f' ORDER BY con.conname`, rel)
	if err != nil {
		return t, err
	}
	for _, x := range fks {
		t.ForeignKeys = append(t.ForeignKeys, ForeignKey{Name: str(x["name"]), Columns: splitTab(str(x["cols"])), RefSchema: str(x["rs"]), RefTable: str(x["rt"]),
			RefColumns: splitTab(str(x["rcols"])), OnUpdate: pgActions[str(x["upd"])], OnDelete: pgActions[str(x["del"])]})
	}
	if t.Kind == "view" {
		v, err := d.maps(ctx, `SELECT pg_get_viewdef($1::text::regclass, true) AS def`, rel)
		if err == nil && len(v) > 0 {
			kw := "VIEW"
			if kind == "m" {
				kw = "MATERIALIZED VIEW"
			}
			t.DDL = "CREATE " + kw + " " + rel + " AS\n" + strings.TrimSpace(str(v[0]["def"]))
		}
		return t, nil
	}
	cons, err := d.maps(ctx, `SELECT conname AS name, pg_get_constraintdef(oid, true) AS def FROM pg_constraint
		WHERE conrelid = $1::text::regclass AND contype IN ('p', 'u', 'f', 'c', 'x') ORDER BY contype <> 'p', conname`, rel)
	if err != nil {
		return t, err
	}
	lines := make([]string, 0, len(t.Columns)+len(cons))
	for _, c := range t.Columns {
		l := "    " + d.Quote(c.Name) + " " + c.Type
		switch idents[c.Name] {
		case "a":
			l += " GENERATED ALWAYS AS IDENTITY"
		case "d":
			l += " GENERATED BY DEFAULT AS IDENTITY"
		}
		if mode := generated[c.Name]; mode != "" {
			l += " GENERATED ALWAYS AS (" + *c.Default + ") " + mode
		}
		if !c.Nullable {
			l += " NOT NULL"
		}
		if c.Default != nil && generated[c.Name] == "" {
			l += " DEFAULT " + *c.Default
		}
		lines = append(lines, l)
	}
	for _, c := range cons {
		lines = append(lines, "    CONSTRAINT "+d.Quote(str(c["name"]))+" "+str(c["def"]))
	}
	var b strings.Builder
	b.WriteString("CREATE TABLE " + rel + " (\n" + strings.Join(lines, ",\n") + "\n);")
	for _, l := range loose {
		b.WriteString("\n" + l + ";")
	}
	for _, c := range t.Columns {
		if c.Comment != "" {
			b.WriteString("\nCOMMENT ON COLUMN " + rel + "." + d.Quote(c.Name) + " IS " + quoteLit(c.Comment) + ";")
		}
	}
	t.DDL = b.String()
	return t, nil
}

func (d *DB) myTable(ctx context.Context, schema, name string) (TableInfo, error) {
	t := TableInfo{Schema: schema, Name: name, Kind: "table"}
	k, err := d.maps(ctx, "SELECT TABLE_TYPE AS k FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?", schema, name)
	if err != nil {
		return t, err
	}
	if len(k) == 0 {
		return t, fmt.Errorf("%s isn't there anymore", d.qualified(schema, name))
	}
	if strings.Contains(str(k[0]["k"]), "VIEW") {
		t.Kind = "view"
	}
	cols, err := d.maps(ctx, `SELECT COLUMN_NAME AS name, COLUMN_TYPE AS type, IS_NULLABLE AS nullable, COLUMN_DEFAULT AS def, COLUMN_KEY AS ckey, EXTRA AS extra, COLUMN_COMMENT AS comment
		FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? ORDER BY ORDINAL_POSITION`, schema, name)
	if err != nil {
		return t, err
	}
	for _, c := range cols {
		col := Column{Name: str(c["name"]), Type: str(c["type"]), Nullable: str(c["nullable"]) == "YES", Key: str(c["ckey"]) == "PRI",
			AutoInc: strings.Contains(strings.ToLower(str(c["extra"])), "auto_increment"), Comment: str(c["comment"])}
		if c["def"] != nil {
			def := str(c["def"])
			col.Default = &def
		}
		t.Columns = append(t.Columns, col)
	}
	idx, err := d.maps(ctx, `SELECT INDEX_NAME AS name, NON_UNIQUE AS nonu, COALESCE(COLUMN_NAME, '') AS col FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? ORDER BY INDEX_NAME = 'PRIMARY' DESC, INDEX_NAME, SEQ_IN_INDEX`, schema, name)
	if err != nil {
		return t, err
	}
	for _, x := range idx {
		n := str(x["name"])
		if len(t.Indexes) == 0 || t.Indexes[len(t.Indexes)-1].Name != n {
			t.Indexes = append(t.Indexes, Index{Name: n, Unique: !truthy(x["nonu"]), Primary: n == "PRIMARY"})
		}
		ix := &t.Indexes[len(t.Indexes)-1]
		ix.Columns = append(ix.Columns, str(x["col"]))
	}
	fks, err := d.maps(ctx, `SELECT k.CONSTRAINT_NAME AS name, k.COLUMN_NAME AS col, k.REFERENCED_TABLE_SCHEMA AS rs, k.REFERENCED_TABLE_NAME AS rt, k.REFERENCED_COLUMN_NAME AS rcol,
		r.UPDATE_RULE AS upd, r.DELETE_RULE AS del
		FROM information_schema.KEY_COLUMN_USAGE k JOIN information_schema.REFERENTIAL_CONSTRAINTS r
			ON r.CONSTRAINT_SCHEMA = k.CONSTRAINT_SCHEMA AND r.CONSTRAINT_NAME = k.CONSTRAINT_NAME AND r.TABLE_NAME = k.TABLE_NAME
		WHERE k.TABLE_SCHEMA = ? AND k.TABLE_NAME = ? AND k.REFERENCED_TABLE_NAME IS NOT NULL ORDER BY k.CONSTRAINT_NAME, k.ORDINAL_POSITION`, schema, name)
	if err != nil {
		return t, err
	}
	for _, x := range fks {
		n := str(x["name"])
		if len(t.ForeignKeys) == 0 || t.ForeignKeys[len(t.ForeignKeys)-1].Name != n {
			t.ForeignKeys = append(t.ForeignKeys, ForeignKey{Name: n, RefSchema: str(x["rs"]), RefTable: str(x["rt"]), OnUpdate: str(x["upd"]), OnDelete: str(x["del"])})
		}
		f := &t.ForeignKeys[len(t.ForeignKeys)-1]
		f.Columns = append(f.Columns, str(x["col"]))
		f.RefColumns = append(f.RefColumns, str(x["rcol"]))
	}
	// SHOW CREATE TABLE answers for views too (as CREATE VIEW).
	if ddl, err := d.maps(ctx, "SHOW CREATE TABLE "+d.qualified(schema, name)); err == nil && len(ddl) > 0 {
		for _, key := range []string{"create table", "create view"} {
			if v, ok := ddl[0][key]; ok {
				t.DDL = str(v) + ";"
			}
		}
	}
	return t, nil
}

func (d *DB) liteTable(ctx context.Context, schema, name string) (TableInfo, error) {
	if schema == "" {
		schema = "main"
	}
	t := TableInfo{Schema: schema, Name: name, Kind: "table"}
	s, n := d.Quote(schema), d.Quote(name)
	m, err := d.maps(ctx, "SELECT type AS k, COALESCE(sql, '') AS sql FROM "+s+".sqlite_master WHERE name = ? AND type IN ('table', 'view')", name)
	if err != nil {
		return t, err
	}
	if len(m) == 0 {
		return t, fmt.Errorf("%s isn't there anymore", name)
	}
	if str(m[0]["k"]) == "view" {
		t.Kind = "view"
	}
	ddl := []string{str(m[0]["sql"]) + ";"}
	cols, err := d.maps(ctx, "PRAGMA "+s+".table_info("+n+")")
	if err != nil {
		return t, err
	}
	pkpos := map[int64]string{}
	for _, c := range cols {
		col := Column{Name: str(c["name"]), Type: str(c["type"]), Nullable: !truthy(c["notnull"])}
		if c["dflt_value"] != nil {
			def := str(c["dflt_value"])
			col.Default = &def
		}
		if p := num(c["pk"]); p > 0 {
			col.Key = true
			pkpos[p] = col.Name
		}
		t.Columns = append(t.Columns, col)
	}
	var pk []string
	for i := int64(1); i <= int64(len(pkpos)); i++ {
		pk = append(pk, pkpos[i])
	}
	if len(pk) == 1 { // INTEGER PRIMARY KEY is the rowid: it numbers itself
		for i := range t.Columns {
			if t.Columns[i].Key && strings.EqualFold(t.Columns[i].Type, "INTEGER") {
				t.Columns[i].AutoInc = true
			}
		}
	}
	il, err := d.maps(ctx, "PRAGMA "+s+".index_list("+n+")")
	if err != nil {
		return t, err
	}
	hasPK := false
	for _, x := range il {
		ix := Index{Name: str(x["name"]), Unique: truthy(x["unique"]), Primary: str(x["origin"]) == "pk"}
		info, err := d.maps(ctx, "PRAGMA "+s+".index_info("+d.Quote(ix.Name)+")")
		if err != nil {
			return t, err
		}
		for _, c := range info {
			ix.Columns = append(ix.Columns, str(c["name"]))
		}
		hasPK = hasPK || ix.Primary
		t.Indexes = append(t.Indexes, ix)
	}
	if !hasPK && len(pk) > 0 {
		t.Indexes = append([]Index{{Name: "PRIMARY", Columns: pk, Unique: true, Primary: true}}, t.Indexes...)
	}
	fks, err := d.maps(ctx, "PRAGMA "+s+".foreign_key_list("+n+")")
	if err != nil {
		return t, err
	}
	last := int64(-1)
	for _, x := range fks {
		if id := num(x["id"]); len(t.ForeignKeys) == 0 || id != last {
			last = id
			t.ForeignKeys = append(t.ForeignKeys, ForeignKey{Name: fmt.Sprintf("fk_%s_%d", name, id), RefTable: str(x["table"]), OnUpdate: str(x["on_update"]), OnDelete: str(x["on_delete"])})
		}
		f := &t.ForeignKeys[len(t.ForeignKeys)-1]
		f.Columns = append(f.Columns, str(x["from"]))
		f.RefColumns = append(f.RefColumns, str(x["to"]))
	}
	other, err := d.maps(ctx, "SELECT sql FROM "+s+".sqlite_master WHERE tbl_name = ? AND type IN ('index', 'trigger') AND sql IS NOT NULL ORDER BY type, name", name)
	if err != nil {
		return t, err
	}
	for _, x := range other {
		ddl = append(ddl, str(x["sql"])+";")
	}
	t.DDL = strings.Join(ddl, "\n")
	return t, nil
}

// filter is a WHERE clause from what was typed ("" = none), on lines of its
// own so a trailing comment can't swallow what follows.
func filter(w string) string {
	w = strings.TrimRight(strings.TrimSpace(w), "; \t\r\n")
	if w == "" {
		return ""
	}
	return "\nWHERE " + w + "\n"
}

// sortsOf is the columns to sort by: Sorts when given, else the older
// single-column Order/Desc.
func sortsOf(order string, desc bool, sorts []Sort) []Sort {
	if len(sorts) > 0 {
		return sorts
	}
	if order != "" {
		return []Sort{{Col: order, Desc: desc}}
	}
	return nil
}

// orderBy is the ORDER BY clause for sorts ("" when none), every column quoted.
func (d *DB) orderBy(sorts []Sort) string {
	if len(sorts) == 0 {
		return ""
	}
	parts := make([]string, len(sorts))
	for i, s := range sorts {
		parts[i] = d.Quote(s.Col)
		if s.Desc {
			parts[i] += " DESC"
		}
	}
	return "\nORDER BY " + strings.Join(parts, ", ")
}

// Rows reads a page of a table's rows (one more is asked for, to know there are more).
func (d *DB) Rows(ctx context.Context, q RowsReq) (Result, error) {
	if d.mongo != nil {
		return d.mgRows(ctx, q)
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 200
	}
	limit = min(limit, MaxRows)
	s := "SELECT " + d.selectList(ctx, q.Schema, q.Table) + " FROM " + d.qualified(q.Schema, q.Table) + filter(q.Where)
	s += d.orderBy(sortsOf(q.Order, q.Desc, q.Sorts))
	s += fmt.Sprintf("\nLIMIT %d OFFSET %d", limit+1, max(q.Offset, 0))
	start := time.Now()
	rows, err := d.sql.QueryContext(ctx, s)
	if err != nil {
		return Result{}, err
	}
	defer rows.Close()
	r, err := collect(rows, limit)
	r.Statement, r.Ms = s, time.Since(start).Milliseconds()
	return r, err
}

// Distinct counts a column's values (with the filter): the most frequent first,
// at most q.Limit (default 100, at most 1000; more: there are others) — columns
// value and n.
func (d *DB) Distinct(ctx context.Context, q RowsReq, col string) (Result, error) {
	if d.mongo != nil {
		return Result{}, errors.New("counting a field's values isn't there for MongoDB yet — use an aggregation ($group)")
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 1000)
	c := d.Quote(col)
	s := "SELECT " + c + " AS value, COUNT(*) AS n FROM " + d.qualified(q.Schema, q.Table) + filter(q.Where) +
		"\nGROUP BY " + c + "\nORDER BY n DESC, " + c + fmt.Sprintf("\nLIMIT %d", limit+1)
	start := time.Now()
	rows, err := d.sql.QueryContext(ctx, s)
	if err != nil {
		return Result{}, err
	}
	defer rows.Close()
	r, err := collect(rows, limit)
	r.Statement, r.Ms = s, time.Since(start).Milliseconds()
	return r, err
}

// Count counts a table's rows (with the filter).
func (d *DB) Count(ctx context.Context, q RowsReq) (int64, error) {
	if d.mongo != nil {
		return d.mgCount(ctx, q)
	}
	var n int64
	err := d.sql.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+d.qualified(q.Schema, q.Table)+filter(q.Where)).Scan(&n)
	return n, err
}

func collect(rows *sql.Rows, limit int) (Result, error) {
	types, err := rows.ColumnTypes()
	if err != nil {
		return Result{Rows: [][]any{}}, err
	}
	r := Result{Columns: make([]ResultCol, len(types)), Rows: [][]any{}, Query: len(types) > 0}
	for i, t := range types {
		r.Columns[i] = ResultCol{Name: t.Name(), Type: strings.ToLower(t.DatabaseTypeName())}
	}
	vals := make([]any, len(types))
	ptrs := make([]any, len(types))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if len(r.Rows) >= limit {
			r.More = true
			break
		}
		if err := rows.Scan(ptrs...); err != nil {
			return r, err
		}
		row := make([]any, len(vals))
		for i, v := range vals {
			row[i] = jsonValue(v, r.Columns[i].Type)
		}
		r.Rows = append(r.Rows, row)
	}
	return r, rows.Err()
}

const maxSafe = 1<<53 - 1 // the biggest integer a JavaScript number holds exactly

func jsonValue(v any, typ string) any {
	switch x := v.(type) {
	case nil, bool, string:
		return x
	case int64:
		if x > maxSafe || x < -maxSafe {
			return strconv.FormatInt(x, 10)
		}
		return x
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return strconv.FormatFloat(x, 'g', -1, 64)
		}
		return x
	case []byte:
		if utf8.Valid(x) && !binaryType(typ) {
			return string(x)
		}
		return binaryText(x)
	case time.Time:
		return timeText(x, typ)
	}
	// ClickHouse hands native Go types: unsigned and small integers, decimals, UUIDs, arrays, maps.
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil
		}
		return jsonValue(rv.Elem().Interface(), typ)
	}
	if s, ok := v.(fmt.Stringer); ok {
		return s.String()
	}
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return jsonValue(rv.Int(), typ)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		if u := rv.Uint(); u <= maxSafe {
			return int64(u)
		}
		return strconv.FormatUint(rv.Uint(), 10)
	case reflect.Float32:
		return jsonValue(rv.Float(), typ)
	case reflect.Slice, reflect.Array, reflect.Map, reflect.Struct:
		if b, err := json.Marshal(v); err == nil {
			return string(b)
		}
	}
	return fmt.Sprint(v)
}

func binaryType(t string) bool {
	return t == "bytea" || strings.Contains(t, "blob") || strings.Contains(t, "binary")
}

// binaryText shows binary data as hex (\x…), the first 32 KB of it.
func binaryText(b []byte) string {
	const most = 32 << 10
	if len(b) > most {
		return `\x` + hex.EncodeToString(b[:most]) + "…"
	}
	return `\x` + hex.EncodeToString(b)
}

// timeText writes a time the way the engine reads it back (an edit saves it as text).
func timeText(t time.Time, typ string) string {
	switch {
	case typ == "date":
		return t.Format("2006-01-02")
	case strings.HasSuffix(typ, "tz") || strings.Contains(typ, "with time zone"):
		return t.Format("2006-01-02 15:04:05.999999Z07:00")
	}
	return t.Format("2006-01-02 15:04:05.999999")
}

// Exec runs SQL from a query tab, statement by statement, on the tab's own
// session — moved first into schema, the one picked for the tab ("" = where
// it is). It stops at the first failure: that result carries the error.
func (d *DB) Exec(ctx context.Context, session, schema, text string, limit int) ([]Result, error) {
	if d.mongo != nil {
		return d.mgExec(ctx, session, schema, text, limit)
	}
	stmts := Split(text, d.driver)
	if len(stmts) == 0 {
		return nil, errors.New("nothing to run")
	}
	if limit <= 0 {
		limit = 1000
	}
	limit = min(limit, MaxRows) // "Load all": the grid draws only the rows on screen
	conn, err := d.session(ctx, session)
	if err != nil {
		return nil, err
	}
	if err := d.use(ctx, conn, session, schema); err != nil {
		return nil, fmt.Errorf("couldn't switch to %s: %w", schema, err)
	}
	out := make([]Result, 0, len(stmts))
	for _, st := range stmts {
		start := time.Now()
		sctx, stats := ctx, (*QueryStats)(nil)
		if d.driver == ClickHouse {
			sctx, stats = chQueryCtx(ctx, d.chSettings(ctx))
		}
		r, err := d.run(sctx, conn, st, limit)
		if err != nil && stats != nil && chSettingsRefused(err) { // the user is read only on the server already
			r, err = d.run(clickhouse.Context(sctx, clickhouse.WithSettings(nil)), conn, st, limit)
		}
		r.Statement, r.Ms, r.Stats = st, time.Since(start).Milliseconds(), stats
		if err != nil {
			r.Error, r.ErrorPos = d.readErr(err), errorPos(err)
			out = append(out, r)
			if ctx.Err() != nil {
				if stats != nil { // ClickHouse runs on after the client goes: kill it there
					go d.chKillQuery(stats.QueryID)
				}
				d.EndSession(session) // stopped mid-statement: the connection may be in any state
			}
			break
		}
		out = append(out, r)
	}
	return out, nil
}

// errorPos is where in the statement the engine says the error is
// (PostgreSQL: 1-based, in characters); 0 when it didn't say.
func errorPos(err error) int {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return int(pe.Position)
	}
	return 0
}

func (d *DB) run(ctx context.Context, conn *sql.Conn, st string, limit int) (Result, error) {
	if returnsRows(st, d.driver) {
		rows, err := conn.QueryContext(ctx, st)
		if err != nil {
			return Result{Rows: [][]any{}}, err
		}
		defer rows.Close()
		return collect(rows, limit)
	}
	res, err := conn.ExecContext(ctx, st)
	if err != nil {
		return Result{Rows: [][]any{}}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		n = -1
	}
	return Result{Rows: [][]any{}, Affected: n}, nil
}

// use moves a query tab's session into the schema picked for it (MySQL,
// ClickHouse: USE; PostgreSQL: the search path) — only when the pick changed
// or the session is new, so a USE typed in the editor carries over until then.
func (d *DB) use(ctx context.Context, conn *sql.Conn, session, schema string) error {
	if schema == "" || d.driver == SQLite {
		return nil
	}
	d.mu.Lock()
	same := d.used[session] == schema
	d.mu.Unlock()
	if same {
		return nil
	}
	st := "USE " + d.Quote(schema)
	if d.driver == Postgres {
		st = "SET search_path TO " + d.Quote(schema) + ", public"
	}
	if _, err := conn.ExecContext(ctx, st); err != nil {
		return err
	}
	d.mu.Lock()
	if d.used == nil {
		d.used = map[string]string{}
	}
	d.used[session] = schema
	d.mu.Unlock()
	return nil
}

// session is a query tab's own connection (opened the first time).
func (d *DB) session(ctx context.Context, id string) (*sql.Conn, error) {
	d.mu.Lock()
	c := d.sessions[id]
	d.mu.Unlock()
	if c != nil {
		if c.PingContext(ctx) == nil {
			return c, nil
		}
		d.EndSession(id)
	}
	c, err := d.sql.Conn(ctx)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	if old := d.sessions[id]; old != nil { // another run opened one meanwhile
		d.mu.Unlock()
		_ = c.Close()
		return old, nil
	}
	d.sessions[id] = c
	d.mu.Unlock()
	return c, nil
}

// EndSession closes a query tab's session (an open transaction rolls back).
func (d *DB) EndSession(id string) {
	d.mu.Lock()
	c := d.sessions[id]
	delete(d.sessions, id)
	delete(d.mcur, id)
	delete(d.used, id)
	others := make([]*DB, 0, len(d.others))
	for _, o := range d.others {
		others = append(others, o)
	}
	d.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
	for _, o := range others { // the tab may have run in another database
		o.EndSession(id)
	}
}

// Sessions is how many query tabs have a session open.
func (d *DB) Sessions() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := len(d.sessions) + len(d.mcur)
	for _, o := range d.others {
		n += o.Sessions()
	}
	return n
}

// Apply saves the grid's edits in one transaction. An update or a delete must
// touch exactly one row: when one would touch none (the row changed or went)
// or several (nothing tells them apart), nothing is saved.
func (d *DB) Apply(ctx context.Context, req EditReq) (int64, error) {
	if d.mongo != nil {
		return d.mgApply(ctx, req)
	}
	if d.driver == ClickHouse {
		return d.chApply(ctx, req)
	}
	if len(req.Edits) == 0 {
		return 0, nil
	}
	types := map[string]string{}
	if d.driver == Postgres { // values go as text, cast to the column's type
		t, err := d.Table(ctx, req.Schema, req.Table)
		if err != nil {
			return 0, err
		}
		for _, c := range t.Columns {
			types[c.Name] = c.Type
		}
	}
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	tbl := d.qualified(req.Schema, req.Table)
	var total int64
	for i, e := range req.Edits {
		st, args, err := d.editSQL(tbl, e, types)
		if err == nil {
			var res sql.Result
			if res, err = tx.ExecContext(ctx, st, args...); err == nil {
				n, _ := res.RowsAffected()
				switch {
				case e.Op != "insert" && n == 0:
					err = errors.New("the row isn't there as shown anymore — refresh and try again")
				case e.Op != "insert" && n > 1:
					err = fmt.Errorf("it would change %d rows — nothing tells them apart (no primary key)", n)
				}
				total += n
			}
		}
		if err != nil {
			return 0, fmt.Errorf("change %d of %d (%s): %w — nothing was saved", i+1, len(req.Edits), e.Op, err)
		}
	}
	return total, tx.Commit()
}

func (d *DB) editSQL(tbl string, e Edit, types map[string]string) (string, []any, error) {
	var args []any
	ph := func(col string, v any) string {
		args = append(args, d.arg(v))
		if d.driver != Postgres {
			return "?"
		}
		p := "$" + strconv.Itoa(len(args))
		if t := types[col]; t != "" {
			return p + "::text::" + t
		}
		return p
	}
	where := func() (string, error) {
		if len(e.Key) == 0 {
			return "", errors.New("no key to find the row by")
		}
		parts := make([]string, 0, len(e.Key))
		for _, k := range sortedKeys(e.Key) {
			if e.Key[k] == nil {
				parts = append(parts, d.Quote(k)+" IS NULL")
			} else {
				parts = append(parts, d.Quote(k)+" = "+ph(k, e.Key[k]))
			}
		}
		return " WHERE " + strings.Join(parts, " AND "), nil
	}
	cols := sortedKeys(e.Values)
	switch e.Op {
	case "insert":
		if len(cols) == 0 {
			if d.driver == MySQL {
				return "INSERT INTO " + tbl + " () VALUES ()", nil, nil
			}
			return "INSERT INTO " + tbl + " DEFAULT VALUES", nil, nil
		}
		names, vals := make([]string, len(cols)), make([]string, len(cols))
		for i, c := range cols {
			names[i], vals[i] = d.Quote(c), ph(c, e.Values[c])
		}
		return "INSERT INTO " + tbl + " (" + strings.Join(names, ", ") + ") VALUES (" + strings.Join(vals, ", ") + ")", args, nil
	case "update":
		if len(cols) == 0 {
			return "", nil, errors.New("nothing changed")
		}
		set := make([]string, len(cols))
		for i, c := range cols {
			set[i] = d.Quote(c) + " = " + ph(c, e.Values[c])
		}
		w, err := where()
		if err != nil {
			return "", nil, err
		}
		return "UPDATE " + tbl + " SET " + strings.Join(set, ", ") + w, args, nil
	case "delete":
		w, err := where()
		if err != nil {
			return "", nil, err
		}
		return "DELETE FROM " + tbl + w, args, nil
	}
	return "", nil, fmt.Errorf("unknown change %q", e.Op)
}

// arg turns a value from the grid (JSON) into a query argument: text the
// engine converts to the column's type.
func (d *DB) arg(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case bool:
		if d.driver == Postgres {
			return strconv.FormatBool(x)
		}
		if x {
			return int64(1)
		}
		return int64(0)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		return x
	}
	return fmt.Sprint(v)
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var (
	dollarRe    = regexp.MustCompile(`^\$([A-Za-z_][A-Za-z0-9_]*)?\$`)
	wordRe      = regexp.MustCompile(`^[A-Za-z]+`)
	returningRe = regexp.MustCompile(`(?i)\bRETURNING\b`)
	triggerRe   = regexp.MustCompile(`(?is)^CREATE\s+(TEMP\s+|TEMPORARY\s+)?TRIGGER\b`)
	endRe       = regexp.MustCompile(`(?i)\bEND$`)
)

// Split cuts SQL into statements at semicolons outside quotes, comments,
// PostgreSQL's dollar-quoted bodies and SQLite's trigger bodies. Statements
// that are only comments are dropped.
func Split(text, driver string) []string {
	var out []string
	n, start := len(text), 0
	flush := func(end int) {
		if st := strings.TrimSpace(text[start:end]); stripLead(st, driver) != "" {
			out = append(out, st)
		}
	}
	for i := 0; i < n; {
		c := text[i]
		switch {
		case c == '\'' || c == '"' || (c == '`' && (driver == MySQL || driver == ClickHouse)):
			i = skipQuoted(text, i, driver)
		case c == '-' && i+1 < n && text[i+1] == '-', c == '#' && driver == MySQL:
			for i < n && text[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < n && text[i+1] == '*':
			if j := strings.Index(text[i+2:], "*/"); j >= 0 {
				i += j + 4
			} else {
				i = n
			}
		case c == '$' && driver == Postgres:
			if tag := dollarRe.FindString(text[i:]); tag != "" {
				if j := strings.Index(text[i+len(tag):], tag); j >= 0 {
					i += 2*len(tag) + j
				} else {
					i = n
				}
			} else {
				i++
			}
		case c == ';':
			if driver == SQLite && inTrigger(text[start:i]) {
				i++
				continue
			}
			flush(i)
			i++
			start = i
		default:
			i++
		}
	}
	if start < n {
		flush(n)
	}
	return out
}

// skipQuoted skips a quoted string or identifier starting at i (a doubled
// quote stays inside; MySQL also escapes with a backslash).
func skipQuoted(s string, i int, driver string) int {
	q, n := s[i], len(s)
	for i++; i < n; {
		switch {
		case s[i] == '\\' && (driver == MySQL || driver == ClickHouse) && q != '`':
			i += 2
		case s[i] == q:
			if i+1 < n && s[i+1] == q {
				i += 2
				continue
			}
			return i + 1
		default:
			i++
		}
	}
	return n
}

// inTrigger: the statement so far is a CREATE TRIGGER whose body hasn't reached END.
func inTrigger(seg string) bool {
	st := strings.TrimSpace(stripLead(seg, SQLite))
	return triggerRe.MatchString(st) && !endRe.MatchString(st)
}

// stripLead drops leading spaces and comments ("" = nothing but comments).
func stripLead(s, driver string) string {
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		switch {
		case strings.HasPrefix(s, "--"), driver == MySQL && strings.HasPrefix(s, "#"):
			j := strings.IndexByte(s, '\n')
			if j < 0 {
				return ""
			}
			s = s[j+1:]
		case strings.HasPrefix(s, "/*"):
			j := strings.Index(s[2:], "*/")
			if j < 0 {
				return ""
			}
			s = s[j+4:]
		default:
			return s
		}
	}
}

// returnsRows: a statement that answers with rows (SELECT, SHOW, … RETURNING).
func returnsRows(st, driver string) bool {
	head := strings.TrimLeft(stripLead(st, driver), "( \t\r\n")
	switch strings.ToUpper(wordRe.FindString(head)) {
	case "SELECT", "WITH", "SHOW", "EXPLAIN", "DESCRIBE", "DESC", "PRAGMA", "VALUES", "TABLE":
		return true
	case "ANALYZE": // MySQL's ANALYZE TABLE and MariaDB's ANALYZE <query> answer with rows; PostgreSQL's doesn't
		return driver == MySQL
	}
	return returningRe.MatchString(st)
}
