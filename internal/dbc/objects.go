package dbc

import (
	"context"
	"fmt"
	"strings"
)

// A schema's other objects for the tree — functions, procedures, triggers,
// sequences, indexes — listed, and each one's DDL read; nothing here changes them.

// SchemaObject: Kind function | procedure | trigger | sequence | index; Of: a
// trigger's or an index's table; Key: what finds it again (PostgreSQL: its oid).
type SchemaObject struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Of   string `json:"of,omitempty"`
	Key  string `json:"key,omitempty"`
}

// Objects lists a schema's functions, procedures, triggers, sequences and indexes
// (what the engine has of them; ClickHouse and MongoDB: none).
func (d *DB) Objects(ctx context.Context, schema string) ([]SchemaObject, error) {
	out := []SchemaObject{}
	add := func(rows []map[string]any, kind func(map[string]any) string) {
		for _, r := range rows {
			out = append(out, SchemaObject{Name: str(r["name"]), Kind: kind(r), Of: str(r["of"]), Key: str(r["k"])})
		}
	}
	fixed := func(k string) func(map[string]any) string { return func(map[string]any) string { return k } }
	switch {
	case d.mongo != nil, d.driver == ClickHouse:
		return out, nil
	case d.driver == Postgres:
		fns, err := d.maps(ctx, `SELECT p.oid::text AS k, p.proname || '(' || pg_get_function_identity_arguments(p.oid) || ')' AS name, p.prokind::text AS pk
			FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
			WHERE n.nspname = $1 AND p.prokind IN ('f', 'p')
				AND NOT EXISTS (SELECT 1 FROM pg_depend dp WHERE dp.objid = p.oid AND dp.deptype = 'e')
			ORDER BY 2`, schema)
		if err != nil {
			return nil, err
		}
		add(fns, func(r map[string]any) string {
			if str(r["pk"]) == "p" {
				return "procedure"
			}
			return "function"
		})
		trg, err := d.maps(ctx, `SELECT t.oid::text AS k, t.tgname AS name, c.relname AS of
			FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = $1 AND NOT t.tgisinternal ORDER BY 2, 3`, schema)
		if err != nil {
			return nil, err
		}
		add(trg, fixed("trigger"))
		seq, err := d.maps(ctx, `SELECT sequencename AS name FROM pg_sequences WHERE schemaname = $1 ORDER BY 1`, schema)
		if err != nil {
			return nil, err
		}
		add(seq, fixed("sequence"))
		idx, err := d.maps(ctx, `SELECT i.oid::text AS k, i.relname AS name, c.relname AS of
			FROM pg_index ix JOIN pg_class i ON i.oid = ix.indexrelid JOIN pg_class c ON c.oid = ix.indrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = $1 ORDER BY 2`, schema)
		if err != nil {
			return nil, err
		}
		add(idx, fixed("index"))
	case d.driver == MySQL:
		rs, err := d.maps(ctx, "SELECT ROUTINE_NAME AS name, ROUTINE_TYPE AS t FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = ? ORDER BY 1", schema)
		if err != nil {
			return nil, err
		}
		add(rs, func(r map[string]any) string { return strings.ToLower(str(r["t"])) })
		trg, err := d.maps(ctx, "SELECT TRIGGER_NAME AS name, EVENT_OBJECT_TABLE AS `of` FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = ? ORDER BY 1", schema)
		if err != nil {
			return nil, err
		}
		add(trg, fixed("trigger"))
		idx, err := d.maps(ctx, "SELECT DISTINCT INDEX_NAME AS name, TABLE_NAME AS `of` FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = ? ORDER BY 1, 2", schema)
		if err != nil {
			return nil, err
		}
		add(idx, fixed("index"))
	case d.driver == SQLite:
		trg, err := d.maps(ctx, "SELECT name, tbl_name AS of FROM "+d.Quote(liteSchema(schema))+".sqlite_master WHERE type = 'trigger' ORDER BY name")
		if err != nil {
			return nil, err
		}
		add(trg, fixed("trigger"))
		idx, err := d.maps(ctx, "SELECT name, tbl_name AS of FROM "+d.Quote(liteSchema(schema))+".sqlite_master WHERE type = 'index' ORDER BY name")
		if err != nil {
			return nil, err
		}
		add(idx, fixed("index"))
	}
	return out, nil
}

// Partition is a direct partition of a PostgreSQL partitioned table. Schema is its
// own: it may not be the table's. Type is an Object's: partitioned (it has
// partitions of its own) or foreign; Bound: FOR VALUES … or DEFAULT.
type Partition struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"` // partition
	Schema string `json:"schema"`
	Type   string `json:"type,omitempty"`
	Bound  string `json:"bound"`
}

// Partitions lists a partitioned table's direct partitions (none on the other engines).
func (d *DB) Partitions(ctx context.Context, schema, table string) ([]Partition, error) {
	out := []Partition{}
	if d.driver != Postgres {
		return out, nil
	}
	rows, err := d.maps(ctx, `SELECT c.relname AS name, n.nspname AS s, c.relkind::text AS k, pg_get_expr(c.relpartbound, c.oid) AS bound
		FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			JOIN pg_class p ON p.oid = i.inhparent JOIN pg_namespace pn ON pn.oid = p.relnamespace
		WHERE pn.nspname = $1 AND p.relname = $2 AND p.relkind = 'p' ORDER BY 1, 2`, schema, table)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out = append(out, Partition{Name: str(r["name"]), Kind: "partition", Schema: str(r["s"]), Type: pgTypes[str(r["k"])], Bound: str(r["bound"])})
	}
	return out, nil
}

func liteSchema(s string) string {
	if s == "" {
		return "main"
	}
	return s
}

// ObjectDDL is an object's definition as the engine gives it (a sequence's
// written from its settings, its last value in a comment).
func (d *DB) ObjectDDL(ctx context.Context, schema string, o SchemaObject) (string, error) {
	one := func(q, col string, args ...any) (string, error) {
		m, err := d.maps(ctx, q, args...)
		if err != nil {
			return "", err
		}
		if len(m) == 0 {
			return "", fmt.Errorf("%s isn't there anymore", o.Name)
		}
		s := strings.TrimSpace(str(m[0][col]))
		if s == "" {
			return "", fmt.Errorf("%s's definition can't be read — the user may lack the privileges to see it", o.Name)
		}
		if !strings.HasSuffix(s, ";") {
			s += ";"
		}
		return s, nil
	}
	switch {
	case d.driver == Postgres && (o.Kind == "function" || o.Kind == "procedure"):
		return one(`SELECT pg_get_functiondef($1::text::oid) AS def`, "def", o.Key)
	case d.driver == Postgres && o.Kind == "trigger":
		return one(`SELECT pg_get_triggerdef($1::text::oid, true) AS def`, "def", o.Key)
	case d.driver == Postgres && o.Kind == "index":
		return one(`SELECT pg_get_indexdef($1::text::oid) AS def`, "def", o.Key)
	case d.driver == Postgres && o.Kind == "sequence":
		m, err := d.maps(ctx, `SELECT start_value AS s, min_value AS lo, max_value AS hi, increment_by AS inc, cycle AS cy, cache_size AS ca, last_value AS last
			FROM pg_sequences WHERE schemaname = $1 AND sequencename = $2`, schema, o.Name)
		if err != nil {
			return "", err
		}
		if len(m) == 0 {
			return "", fmt.Errorf("%s isn't there anymore", o.Name)
		}
		x := m[0]
		cyc, last := "", "never used"
		if truthy(x["cy"]) {
			cyc = "\n  CYCLE"
		}
		if x["last"] != nil {
			last = str(x["last"])
		}
		return fmt.Sprintf("CREATE SEQUENCE %s\n  INCREMENT BY %s\n  MINVALUE %s\n  MAXVALUE %s\n  START WITH %s\n  CACHE %s%s;\n-- last value: %s",
			d.qualified(schema, o.Name), str(x["inc"]), str(x["lo"]), str(x["hi"]), str(x["s"]), str(x["ca"]), cyc, last), nil
	case d.driver == MySQL && (o.Kind == "function" || o.Kind == "procedure"):
		return one("SHOW CREATE "+strings.ToUpper(o.Kind)+" "+d.qualified(schema, o.Name), "create "+o.Kind)
	case d.driver == MySQL && o.Kind == "trigger":
		return one("SHOW CREATE TRIGGER "+d.qualified(schema, o.Name), "sql original statement")
	case d.driver == MySQL && o.Kind == "index":
		return d.mysqlIndexDDL(ctx, schema, o)
	case d.driver == SQLite && o.Kind == "index":
		m, err := d.maps(ctx, "SELECT sql FROM "+d.Quote(liteSchema(schema))+".sqlite_master WHERE type = 'index' AND name = ?", o.Name)
		if err != nil {
			return "", err
		}
		if len(m) == 0 {
			return "", fmt.Errorf("%s isn't there anymore", o.Name)
		}
		if def := str(m[0]["sql"]); def != "" {
			return def + ";", nil
		}
		return "-- auto-generated index: SQLite made it for a PRIMARY KEY or UNIQUE constraint, it has no CREATE INDEX of its own", nil
	case d.driver == SQLite && o.Kind == "trigger":
		return one("SELECT sql FROM "+d.Quote(liteSchema(schema))+".sqlite_master WHERE type = 'trigger' AND name = ?", "sql", o.Name)
	}
	return "", fmt.Errorf("there's no DDL to read for a %s here", o.Kind)
}

// mysqlExpr takes off the escaping STATISTICS.EXPRESSION puts on an index's expression.
var mysqlExpr = strings.NewReplacer(`\\`, `\`, `\'`, `'`)

// mysqlIndexDDL writes an index's CREATE INDEX from information_schema.STATISTICS.
func (d *DB) mysqlIndexDDL(ctx context.Context, schema string, o SchemaObject) (string, error) {
	// SELECT *: MariaDB and MySQL before 8.0.13 have no EXPRESSION.
	rows, err := d.maps(ctx, `SELECT * FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? AND INDEX_NAME = ? ORDER BY SEQ_IN_INDEX`, schema, o.Of, o.Name)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", fmt.Errorf("%s isn't there anymore", o.Name)
	}
	class := ""
	switch t := str(rows[0]["index_type"]); {
	case t == "FULLTEXT" || t == "SPATIAL":
		class = t + " "
	case !truthy(rows[0]["non_unique"]):
		class = "UNIQUE "
	}
	terms := make([]string, len(rows))
	for i, r := range rows {
		if e := str(r["expression"]); e != "" {
			terms[i] = "(" + mysqlExpr.Replace(e) + ")"
		} else {
			terms[i] = d.Quote(str(r["column_name"]))
			// A spatial index has a SUB_PART too, but takes no prefix length.
			if r["sub_part"] != nil && class != "SPATIAL " {
				terms[i] += "(" + str(r["sub_part"]) + ")"
			}
		}
		if str(r["collation"]) == "D" {
			terms[i] += " DESC"
		}
	}
	def := fmt.Sprintf("CREATE %sINDEX %s ON %s (%s);", class, d.Quote(o.Name), d.qualified(schema, o.Of), strings.Join(terms, ", "))
	if o.Name == "PRIMARY" {
		def += "\n-- the table's primary key: MySQL makes it with ALTER TABLE … ADD PRIMARY KEY, not with CREATE INDEX"
	}
	return def, nil
}
