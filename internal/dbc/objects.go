package dbc

import (
	"context"
	"fmt"
	"strings"
)

// A schema's other objects for the tree — functions, procedures, triggers,
// sequences — listed, and each one's DDL read; nothing here changes them.

// SchemaObject: Kind function | procedure | trigger | sequence; Of: a
// trigger's table; Key: what finds it again (PostgreSQL: its oid).
type SchemaObject struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Of   string `json:"of,omitempty"`
	Key  string `json:"key,omitempty"`
}

// Objects lists a schema's functions, procedures, triggers and sequences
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
	case d.driver == MySQL:
		rs, err := d.maps(ctx, "SELECT ROUTINE_NAME AS name, ROUTINE_TYPE AS t FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = ? ORDER BY 1", schema)
		if err != nil {
			return nil, err
		}
		add(rs, func(r map[string]any) string { return strings.ToLower(str(r["t"])) })
		trg, err := d.maps(ctx, "SELECT TRIGGER_NAME AS name, EVENT_OBJECT_TABLE AS of FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = ? ORDER BY 1", schema)
		if err != nil {
			return nil, err
		}
		add(trg, fixed("trigger"))
	case d.driver == SQLite:
		trg, err := d.maps(ctx, "SELECT name, tbl_name AS of FROM "+d.Quote(liteSchema(schema))+".sqlite_master WHERE type = 'trigger' ORDER BY name")
		if err != nil {
			return nil, err
		}
		add(trg, fixed("trigger"))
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
	case d.driver == SQLite && o.Kind == "trigger":
		return one("SELECT sql FROM "+d.Quote(liteSchema(schema))+".sqlite_master WHERE type = 'trigger' AND name = ?", "sql", o.Name)
	}
	return "", fmt.Errorf("there's no DDL to read for a %s here", o.Kind)
}
