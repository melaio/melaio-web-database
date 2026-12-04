package dbc

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// The structure editor's changes as DDL: a table's columns and indexes as
// edited (a draft) against the table as it is, per engine, with what undoes
// them — PostgreSQL ALTER … TYPE … USING, MySQL CHANGE COLUMN, ClickHouse
// MODIFY COLUMN, SQLite's rebuild when it can't change a column in place.
// A new table (Table "") is a CREATE TABLE and its indexes.

// ColumnDraft is a column as edited. Orig: its name in the table ("" = new);
// Drop: take it out. Default is an SQL expression ("" = none).
type ColumnDraft struct {
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	Nullable bool    `json:"nullable,omitempty"`
	Default  *string `json:"default,omitempty"`
	Comment  string  `json:"comment,omitempty"`
	Key      bool    `json:"key,omitempty"` // in the primary key (set when creating a table)
	autoInc  bool    // MySQL: AUTO_INCREMENT (a table copied by a schema sync)
	Orig     string  `json:"orig,omitempty"`
	Drop     bool    `json:"drop,omitempty"`
}

// IndexDraft is an index as edited (the primary key isn't one): its columns by
// their names in the draft. Orig: its name in the table ("" = new).
type IndexDraft struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique,omitempty"`
	Orig    string   `json:"orig,omitempty"`
	Drop    bool     `json:"drop,omitempty"`
}

// TableDraft is a table as the structure editor left it. Table: its name now
// ("" = a new table); Name: its name after.
type TableDraft struct {
	Database string        `json:"database,omitempty"` // PostgreSQL: another database on the server ("" = the connection's)
	Schema   string        `json:"schema"`
	Table    string        `json:"table,omitempty"`
	Name     string        `json:"name"`
	Columns  []ColumnDraft `json:"columns"`
	Indexes  []IndexDraft  `json:"indexes"`
	fks      []string      // a new table's FOREIGN KEY clauses (a table copied by a schema sync)
}

// alter is a draft's plan and how it runs.
type alter struct {
	Plan
	tx     bool     // in one transaction (the engine's DDL is transactional)
	fkOff  bool     // SQLite's rebuild: foreign keys off while it runs, or dropping the old table would act on the rows pointing at it
	checks []string // run before committing: any row one answers fails the change (PRAGMA foreign_key_check)
}

var errPKFixed = errors.New("the primary key can't be changed here yet — write the ALTER TABLE in a query tab")

// PlanAlter is what saving the draft would run, against the table as it is now; nothing runs.
func (d *DB) PlanAlter(ctx context.Context, t TableDraft) (Plan, error) {
	a, err := d.planAlter(ctx, t)
	return a.Plan, err
}

// RunAlter plans the draft again (against the table as it is now) and runs it:
// in one transaction where the engine's DDL is transactional (PostgreSQL,
// SQLite), statement by statement otherwise — a failure then says which ran.
func (d *DB) RunAlter(ctx context.Context, t TableDraft) (Plan, error) {
	a, err := d.planAlter(ctx, t)
	if err != nil {
		return Plan{}, err
	}
	if len(a.Statements) == 0 {
		return a.Plan, errors.New("nothing to change")
	}
	return a.Plan, d.runPlan(ctx, a)
}

// runPlan runs a plan's statements: in one transaction when a.tx, statement by
// statement otherwise — a failure then says which ran.
func (d *DB) runPlan(ctx context.Context, a alter) error {
	conn, err := d.sql.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if a.fkOff {
		var on int
		if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&on); err == nil && on == 1 {
			if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
				return err
			}
			defer func() { _, _ = conn.ExecContext(context.Background(), "PRAGMA foreign_keys = ON") }()
		}
	}
	if a.tx {
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		for _, s := range a.Statements {
			if _, err := tx.ExecContext(ctx, s.SQL); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("%s: %w — nothing was changed", brief(s.SQL), err)
			}
		}
		for _, check := range a.checks {
			rows, err := tx.QueryContext(ctx, check)
			if err != nil {
				_ = tx.Rollback()
				return err
			}
			bad := rows.Next()
			rows.Close()
			if bad {
				_ = tx.Rollback()
				return errors.New("after the rebuild some rows would point at rows that aren't there (PRAGMA foreign_key_check) — nothing was changed")
			}
		}
		return tx.Commit()
	}
	for i, s := range a.Statements {
		if _, err := conn.ExecContext(ctx, s.SQL); err != nil {
			if i == 0 {
				return fmt.Errorf("%s: %w — nothing was changed", brief(s.SQL), err)
			}
			return fmt.Errorf("statement %d of %d failed (%s): %w — the %d before it stay done: this engine can't take DDL back", i+1, len(a.Statements), brief(s.SQL), err, i)
		}
	}
	return nil
}

func (d *DB) planAlter(ctx context.Context, t TableDraft) (alter, error) {
	if d.mongo != nil {
		return alter{}, errors.New("MongoDB collections have no fixed columns to change")
	}
	if t.Table == "" {
		return d.alterOf(nil, t)
	}
	cur, err := d.Table(ctx, t.Schema, t.Table)
	if err != nil {
		return alter{}, err
	}
	if cur.Kind != "table" {
		return alter{}, fmt.Errorf("%s is a view — change its query instead", t.Table)
	}
	return d.alterOf(&cur, t)
}

// alterOf plans the draft against cur (nil: a new table).
func (d *DB) alterOf(cur *TableInfo, t TableDraft) (alter, error) {
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		return alter{}, errors.New("the table needs a name")
	}
	seen := map[string]bool{}
	var keep []ColumnDraft
	for i, c := range t.Columns {
		c.Name, c.Type = strings.TrimSpace(c.Name), strings.TrimSpace(c.Type)
		t.Columns[i] = c
		if c.Drop {
			continue
		}
		switch {
		case c.Name == "":
			return alter{}, fmt.Errorf("column %d needs a name", i+1)
		case c.Type == "":
			return alter{}, fmt.Errorf("%s needs a type", c.Name)
		case seen[strings.ToLower(c.Name)]:
			return alter{}, fmt.Errorf("two columns are named %s", c.Name)
		}
		seen[strings.ToLower(c.Name)] = true
		keep = append(keep, c)
	}
	if len(keep) == 0 {
		return alter{}, errors.New("a table needs a column")
	}
	for i, x := range t.Indexes {
		x.Name = strings.TrimSpace(x.Name)
		t.Indexes[i] = x
		if x.Drop {
			continue
		}
		if x.Name == "" || len(x.Columns) == 0 {
			return alter{}, fmt.Errorf("index %d needs a name and a column", i+1)
		}
		for _, c := range x.Columns {
			if !seen[strings.ToLower(c)] {
				return alter{}, fmt.Errorf("the index %s uses %s, which isn't a column", x.Name, c)
			}
		}
	}
	if cur == nil {
		return d.createOf(t, keep)
	}
	return d.changeOf(cur, t, keep)
}

func (d *DB) createOf(t TableDraft, keep []ColumnDraft) (alter, error) {
	tbl := d.qualified(t.Schema, t.Name)
	defs := make([]string, 0, len(keep)+1)
	var pk []string
	for _, c := range keep {
		defs = append(defs, d.colDef(c, c.autoInc))
		if c.Key {
			pk = append(pk, c.Name)
		}
	}
	if len(pk) > 0 && d.driver != ClickHouse {
		defs = append(defs, "PRIMARY KEY ("+d.quoteAll(pk)+")")
	}
	defs = append(defs, t.fks...)
	st := "CREATE TABLE " + tbl + " (\n  " + strings.Join(defs, ",\n  ") + "\n)"
	if d.driver == ClickHouse {
		order := "tuple()"
		if len(pk) > 0 {
			order = "(" + d.quoteAll(pk) + ")"
		}
		st += " ENGINE = MergeTree ORDER BY " + order
	}
	a := alter{tx: d.driver == Postgres || d.driver == SQLite}
	a.Statements = []Stmt{d.stmt(st)}
	for _, c := range keep {
		if c.Comment == "" {
			continue
		}
		if d.driver == Postgres {
			a.Statements = append(a.Statements, d.stmt(d.pgComment(tbl, c.Name, c.Comment)))
		} else if d.driver == SQLite {
			a.Warnings = []string{"SQLite keeps no comments — they're left out."}
		}
	}
	for _, x := range t.Indexes {
		if x.Drop {
			continue
		}
		if d.driver == ClickHouse {
			return alter{}, errors.New("ClickHouse's data-skipping indexes aren't made here — write ALTER TABLE … ADD INDEX in a query tab")
		}
		a.Statements = append(a.Statements, d.stmt(d.createIndex(t.Schema, t.Name, liteIndexName(t.Name, x.Name, x.Columns), x.Unique, x.Columns)))
	}
	a.Rollback = []Stmt{d.stmt("DROP TABLE " + tbl)}
	a.Complete = true
	return a, nil
}

func (d *DB) changeOf(cur *TableInfo, t TableDraft, keep []ColumnDraft) (alter, error) {
	old := make(map[string]Column, len(cur.Columns))
	for _, c := range cur.Columns {
		old[c.Name] = c
	}
	used := map[string]bool{}
	back := map[string]string{} // a kept column's name in the draft → in the table
	for _, c := range t.Columns {
		if c.Orig == "" {
			if c.Key && !c.Drop {
				return alter{}, errPKFixed
			}
			continue
		}
		o, ok := old[c.Orig]
		switch {
		case !ok:
			return alter{}, fmt.Errorf("%s isn't in the table anymore — reload its structure", c.Orig)
		case used[c.Orig]:
			return alter{}, fmt.Errorf("%s is in the draft twice", c.Orig)
		case c.Drop && o.Key:
			return alter{}, fmt.Errorf("%s is in the primary key — it can't be dropped here", c.Orig)
		case !c.Drop && c.Key != o.Key:
			return alter{}, errPKFixed
		}
		used[c.Orig] = true
		if !c.Drop {
			back[c.Name] = c.Orig
		}
	}
	for _, c := range cur.Columns {
		if !used[c.Name] {
			return alter{}, fmt.Errorf("the table has a column %s the draft doesn't — reload its structure", c.Name)
		}
	}
	inTable := func(cols []string) []string {
		out := make([]string, len(cols))
		for i, c := range cols {
			out[i] = c
			if o, ok := back[c]; ok {
				out[i] = o
			}
		}
		return out
	}
	oldIx := map[string]Index{}
	for _, x := range cur.Indexes {
		if !x.Primary {
			oldIx[x.Name] = x
		}
	}
	var dropIx []Index
	var addIx []IndexDraft
	for _, x := range t.Indexes {
		if x.Orig == "" {
			if !x.Drop {
				addIx = append(addIx, x)
			}
			continue
		}
		o, ok := oldIx[x.Orig]
		if !ok {
			return alter{}, fmt.Errorf("the index %s isn't there anymore — reload the structure", x.Orig)
		}
		if x.Drop || x.Name != o.Name || x.Unique != o.Unique || !slices.Equal(inTable(x.Columns), o.Columns) {
			dropIx = append(dropIx, o)
			if !x.Drop {
				addIx = append(addIx, x)
			}
		}
	}
	if d.driver == SQLite && liteRebuilds(cur, t, old, dropIx) {
		return d.liteRebuild(cur, t, keep, dropIx, addIx)
	}
	if d.driver == ClickHouse && (len(dropIx) > 0 || len(addIx) > 0) {
		return alter{}, errors.New("ClickHouse's data-skipping indexes aren't edited here — write ALTER TABLE … ADD INDEX in a query tab")
	}

	tbl := d.qualified(cur.Schema, cur.Name)
	p := &planner{d: d, a: alter{tx: d.driver == Postgres || d.driver == SQLite}}
	for _, o := range dropIx {
		p.add(d.dropIndex(cur.Schema, cur.Name, o.Name), d.createIndex(cur.Schema, cur.Name, o.Name, o.Unique, o.Columns))
	}
	var dropped []string
	for _, c := range t.Columns {
		if c.Drop && c.Orig != "" {
			p.add("ALTER TABLE "+tbl+" DROP COLUMN "+d.Quote(c.Orig), "")
			dropped = append(dropped, c.Orig)
		}
	}
	for _, c := range keep {
		if c.Orig != "" {
			p.change(tbl, old[c.Orig], c)
		}
	}
	for _, c := range keep {
		if c.Orig != "" {
			continue
		}
		p.add("ALTER TABLE "+tbl+" ADD COLUMN "+d.colDef(c, false), "ALTER TABLE "+tbl+" DROP COLUMN "+d.Quote(c.Name))
		if c.Comment != "" {
			switch d.driver {
			case Postgres:
				p.also(d.pgComment(tbl, c.Name, c.Comment))
			case SQLite:
				p.warn("SQLite keeps no comments — " + c.Name + "'s is left out.")
			}
		}
	}
	for _, x := range addIx {
		p.add(d.createIndex(cur.Schema, cur.Name, x.Name, x.Unique, x.Columns), d.dropIndex(cur.Schema, cur.Name, x.Name))
	}
	if t.Name != cur.Name {
		to := d.qualified(cur.Schema, t.Name)
		if d.driver == MySQL || d.driver == ClickHouse {
			p.add("RENAME TABLE "+tbl+" TO "+to, "RENAME TABLE "+to+" TO "+tbl)
		} else {
			p.add("ALTER TABLE "+tbl+" RENAME TO "+d.Quote(t.Name), "ALTER TABLE "+to+" RENAME TO "+d.Quote(cur.Name))
		}
	}
	if len(dropped) > 0 {
		p.warn("Dropping " + strings.Join(dropped, ", ") + " deletes its data — the rollback can't bring it back.")
	}
	switch d.driver {
	case MySQL:
		p.warn("MySQL commits each DDL statement on its own: when one fails, those before it stay done.")
	case ClickHouse:
		p.warn("ClickHouse runs each ALTER on its own, without a transaction: when one fails, those before it stay done.")
	}
	return p.done(), nil
}

// planner collects statements, each with the one that undoes it.
type planner struct {
	d    *DB
	a    alter
	undo []string
	lost bool // a statement nothing undoes (a dropped column)
	// changed: a MySQL CHANGE COLUMN; retype: a PostgreSQL type change.
	changed, retype bool
}

// add: st, undone by back ("": nothing undoes it).
func (p *planner) add(st, back string) {
	p.a.Statements = append(p.a.Statements, p.d.stmt(st))
	if back == "" {
		p.lost = true
		return
	}
	p.undo = append(p.undo, back)
}

// also: st, undone with another statement's undo (a new column's comment).
func (p *planner) also(st string) { p.a.Statements = append(p.a.Statements, p.d.stmt(st)) }

func (p *planner) warn(s string) { p.a.Warnings = append(p.a.Warnings, s) }

// change: a column's rename, type, NULL, default and comment.
func (p *planner) change(tbl string, o Column, c ColumnDraft) {
	d := p.d
	ren, typ, null := c.Name != o.Name, c.Type != o.Type, c.Nullable != o.Nullable
	nd, od := defOf(c.Default), defOf(o.Default)
	def, com := nd != od, c.Comment != o.Comment
	if d.driver == MySQL {
		if !(ren || typ || null || def || com) {
			return
		}
		from := ColumnDraft{Name: o.Name, Type: o.Type, Nullable: o.Nullable, Comment: o.Comment}
		if o.Default != nil {
			e := d.myDefault(*o.Default)
			from.Default = &e
		}
		to := c
		if !def {
			to.Default = from.Default
		}
		p.add("ALTER TABLE "+tbl+" CHANGE COLUMN "+d.Quote(o.Name)+" "+d.colDef(to, o.AutoInc),
			"ALTER TABLE "+tbl+" CHANGE COLUMN "+d.Quote(c.Name)+" "+d.colDef(from, o.AutoInc))
		p.changed = true
		return
	}
	if ren {
		p.add("ALTER TABLE "+tbl+" RENAME COLUMN "+d.Quote(o.Name)+" TO "+d.Quote(c.Name),
			"ALTER TABLE "+tbl+" RENAME COLUMN "+d.Quote(c.Name)+" TO "+d.Quote(o.Name))
	}
	q := d.Quote(c.Name)
	switch d.driver {
	case Postgres:
		col := "ALTER TABLE " + tbl + " ALTER COLUMN " + q
		if typ {
			p.add(col+" TYPE "+c.Type+" USING "+q+"::"+c.Type, col+" TYPE "+o.Type+" USING "+q+"::"+o.Type)
			p.retype = true
		}
		if null {
			p.add(col+pgNull(c.Nullable), col+pgNull(o.Nullable))
		}
		if def {
			p.add(col+pgDefault(nd), col+pgDefault(od))
		}
		if com {
			p.add(d.pgComment(tbl, c.Name, c.Comment), d.pgComment(tbl, c.Name, o.Comment))
		}
	case ClickHouse:
		mod := func(typ, def string) string {
			s := "ALTER TABLE " + tbl + " MODIFY COLUMN " + q + " " + typ
			if def != "" {
				s += " DEFAULT " + def
			}
			return s
		}
		if typ || (def && nd != "") {
			p.add(mod(c.Type, nd), mod(o.Type, od))
		}
		if def && nd == "" {
			p.add("ALTER TABLE "+tbl+" MODIFY COLUMN "+q+" REMOVE DEFAULT", mod(o.Type, od))
		}
		if com {
			p.add("ALTER TABLE "+tbl+" COMMENT COLUMN "+q+" "+d.lit(c.Comment), "ALTER TABLE "+tbl+" COMMENT COLUMN "+q+" "+d.lit(o.Comment))
		}
		if null {
			p.warn("ClickHouse keeps NULLs by the type: write Nullable(" + c.Type + ") as " + c.Name + "'s type instead.")
		}
	case SQLite:
		if com {
			p.warn("SQLite keeps no comments — " + c.Name + "'s is left out.")
		}
	}
}

func (p *planner) done() alter {
	if p.changed {
		p.warn("MySQL's CHANGE COLUMN writes the whole column again: what isn't shown here (ON UPDATE, character set, collation) goes back to the defaults.")
	}
	if p.retype {
		p.warn("Changing a type rewrites the table and locks it while it does; USING col::type converts the values (a value that doesn't convert stops it all).")
	}
	for i := len(p.undo) - 1; i >= 0; i-- {
		p.a.Rollback = append(p.a.Rollback, p.d.stmt(p.undo[i]))
	}
	if p.a.Statements == nil {
		p.a.Statements = []Stmt{}
	}
	p.a.Complete = !p.lost && len(p.a.Statements) > 0
	return p.a
}

// liteRebuilds: SQLite can't make the change in place (a column's type, NULL or
// default; a column some index or key uses dropped; a NOT NULL column added
// without a default; a UNIQUE constraint's index changed).
func liteRebuilds(cur *TableInfo, t TableDraft, old map[string]Column, dropIx []Index) bool {
	keyed := map[string]bool{}
	for _, x := range cur.Indexes {
		for _, c := range x.Columns {
			keyed[c] = true
		}
	}
	for _, f := range cur.ForeignKeys {
		for _, c := range f.Columns {
			keyed[c] = true
		}
	}
	for _, x := range dropIx {
		if strings.HasPrefix(x.Name, "sqlite_autoindex_") {
			return true
		}
	}
	for _, c := range t.Columns {
		switch {
		case c.Orig == "":
			if !c.Drop && !c.Nullable && defOf(c.Default) == "" {
				return true
			}
		case c.Drop:
			if keyed[c.Orig] {
				return true
			}
		default:
			o := old[c.Orig]
			if c.Type != o.Type || c.Nullable != o.Nullable || defOf(c.Default) != defOf(o.Default) {
				return true
			}
		}
	}
	return false
}

// liteRebuild: the table made anew as the draft says, its rows copied in, the
// old one dropped and the new one renamed; its primary key, foreign keys and
// indexes carried over (columns renamed with them). Nothing undoes it.
func (d *DB) liteRebuild(cur *TableInfo, t TableDraft, keep []ColumnDraft, dropIx []Index, addIx []IndexDraft) (alter, error) {
	fwd := map[string]string{} // a kept column's name in the table → in the draft
	for _, c := range keep {
		if c.Orig != "" {
			fwd[c.Orig] = c.Name
		}
	}
	moved := func(cols []string) ([]string, bool) {
		out := make([]string, len(cols))
		for i, c := range cols {
			n, ok := fwd[c]
			if !ok {
				return nil, false
			}
			out[i] = n
		}
		return out, true
	}
	gone := map[string]bool{}
	for _, x := range dropIx {
		gone[x.Name] = true
	}
	a := alter{tx: true, fkOff: true}
	defs := make([]string, 0, len(keep)+2)
	for _, c := range keep {
		defs = append(defs, d.colDef(c, false))
	}
	for _, x := range cur.Indexes {
		if x.Primary {
			if cols, ok := moved(x.Columns); ok {
				defs = append(defs, "PRIMARY KEY ("+d.quoteAll(cols)+")")
			}
		}
	}
	for _, f := range cur.ForeignKeys {
		cols, ok := moved(f.Columns)
		ref, refCols := f.RefTable, f.RefColumns
		if ok && ref == cur.Name { // it points at itself
			refCols, ok = moved(f.RefColumns)
			ref = t.Name
		}
		if !ok {
			a.Warnings = append(a.Warnings, "The foreign key on "+strings.Join(f.Columns, ", ")+" goes with the column dropped.")
			continue
		}
		fk := "FOREIGN KEY (" + d.quoteAll(cols) + ") REFERENCES " + d.Quote(ref) + " (" + d.quoteAll(refCols) + ")"
		for _, on := range [][2]string{{"UPDATE", f.OnUpdate}, {"DELETE", f.OnDelete}} {
			if on[1] != "" && !strings.EqualFold(on[1], "NO ACTION") {
				fk += " ON " + on[0] + " " + on[1]
			}
		}
		defs = append(defs, fk)
	}
	tbl, tmp := d.qualified(cur.Schema, cur.Name), d.qualified(cur.Schema, t.Name+"__new")
	add := func(st string) { a.Statements = append(a.Statements, d.stmt(st)) }
	add("CREATE TABLE " + tmp + " (\n  " + strings.Join(defs, ",\n  ") + "\n)")
	var to, from []string
	for _, c := range keep {
		if c.Orig != "" {
			to, from = append(to, d.Quote(c.Name)), append(from, d.Quote(c.Orig))
		}
	}
	if len(to) > 0 {
		add("INSERT INTO " + tmp + " (" + strings.Join(to, ", ") + ")\nSELECT " + strings.Join(from, ", ") + " FROM " + tbl)
	}
	add("DROP TABLE " + tbl)
	add("ALTER TABLE " + tmp + " RENAME TO " + d.Quote(t.Name))
	for _, x := range cur.Indexes {
		if x.Primary || gone[x.Name] {
			continue
		}
		cols, ok := moved(x.Columns)
		if !ok {
			return alter{}, fmt.Errorf("the index %s uses a column the draft drops — drop the index too", x.Name)
		}
		add(d.createIndex(cur.Schema, t.Name, liteIndexName(t.Name, x.Name, cols), x.Unique, cols))
	}
	for _, x := range addIx {
		add(d.createIndex(cur.Schema, t.Name, liteIndexName(t.Name, x.Name, x.Columns), x.Unique, x.Columns))
	}
	a.checks = []string{"PRAGMA " + d.Quote(cur.Schema) + ".foreign_key_check(" + d.Quote(t.Name) + ")"}
	a.Warnings = append([]string{"SQLite can't change a column in place, so the table is rebuilt: created anew as " + t.Name +
		"__new, its rows copied, the old one dropped and the new one renamed — in one transaction, with foreign keys off while it runs. No rollback can be written for a rebuild."}, a.Warnings...)
	if ddl := strings.ToUpper(cur.DDL); strings.Contains(ddl, "TRIGGER") || strings.Contains(ddl, "CHECK") || strings.Contains(ddl, "AUTOINCREMENT") ||
		strings.Contains(ddl, "COLLATE") || strings.Contains(ddl, "GENERATED") {
		a.Warnings = append(a.Warnings, "Triggers, CHECK constraints and COLLATE / AUTOINCREMENT / GENERATED clauses in its CREATE TABLE aren't carried over — look at the DDL tab and add them again after.")
	}
	for _, c := range keep {
		if c.Comment != "" {
			a.Warnings = append(a.Warnings, "SQLite keeps no comments — they're left out.")
			break
		}
	}
	return a, nil
}

// liteIndexName: the index behind a UNIQUE constraint (sqlite_autoindex_…) can't
// be made by that name — it becomes <table>_<columns>_key.
func liteIndexName(table, name string, cols []string) string {
	if strings.HasPrefix(name, "sqlite_") {
		return table + "_" + strings.Join(cols, "_") + "_key"
	}
	return name
}

// stmt is a statement of a plan, classified like the editor's.
func (d *DB) stmt(st string) Stmt {
	if c := Classify(st, d.driver); len(c) == 1 {
		s := c[0]
		s.SQL = st
		return s
	}
	return Stmt{SQL: st, Risk: RiskDDL}
}

// colDef is a column as CREATE TABLE / ADD COLUMN write it.
func (d *DB) colDef(c ColumnDraft, autoInc bool) string {
	s := d.Quote(c.Name) + " " + c.Type
	if !c.Nullable && d.driver != ClickHouse { // ClickHouse: Nullable(T) is the type
		s += " NOT NULL"
	}
	if e := defOf(c.Default); e != "" {
		s += " DEFAULT " + e
	}
	if autoInc && d.driver == MySQL {
		s += " AUTO_INCREMENT"
	}
	if c.Comment != "" && (d.driver == MySQL || d.driver == ClickHouse) {
		s += " COMMENT " + d.lit(c.Comment)
	}
	return s
}

func (d *DB) createIndex(schema, table, name string, unique bool, cols []string) string {
	u := ""
	if unique {
		u = "UNIQUE "
	}
	ix, on := d.Quote(name), d.qualified(schema, table)
	if d.driver == SQLite { // the schema goes on the index's name, not the table's
		ix, on = d.qualified(schema, name), d.Quote(table)
	}
	return "CREATE " + u + "INDEX " + ix + " ON " + on + " (" + d.quoteAll(cols) + ")"
}

func (d *DB) dropIndex(schema, table, name string) string {
	if d.driver == MySQL {
		return "DROP INDEX " + d.Quote(name) + " ON " + d.qualified(schema, table)
	}
	return "DROP INDEX " + d.qualified(schema, name)
}

func (d *DB) pgComment(tbl, col, comment string) string {
	v := "NULL"
	if comment != "" {
		v = quoteLit(comment)
	}
	return "COMMENT ON COLUMN " + tbl + "." + d.Quote(col) + " IS " + v
}

func pgNull(nullable bool) string {
	if nullable {
		return " DROP NOT NULL"
	}
	return " SET NOT NULL"
}

func pgDefault(e string) string {
	if e == "" {
		return " DROP DEFAULT"
	}
	return " SET DEFAULT " + e
}

func (d *DB) quoteAll(cols []string) string {
	q := make([]string, len(cols))
	for i, c := range cols {
		q[i] = d.Quote(c)
	}
	return strings.Join(q, ", ")
}

// lit is a string literal; MySQL and ClickHouse read \ in one as an escape.
func (d *DB) lit(s string) string {
	if d.driver == MySQL || d.driver == ClickHouse {
		s = strings.ReplaceAll(s, `\`, `\\`)
	}
	return quoteLit(s)
}

// defOf is a default as written ("": none).
func defOf(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

// myDefault is a MySQL column's default as SQL: information_schema gives a
// text default bare (MariaDB quotes it), so it's quoted unless it reads as a
// number, NULL, an expression or a function (CURRENT_TIMESTAMP…).
func (d *DB) myDefault(v string) string {
	u := strings.ToUpper(v)
	switch {
	case v == "":
		return "''"
	case u == "NULL", strings.HasPrefix(v, "'"), strings.HasPrefix(v, "("),
		strings.HasPrefix(u, "CURRENT_"), strings.HasPrefix(u, "NOW("), strings.HasPrefix(u, "LOCALTIME"):
		return v
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil {
		return v
	}
	return d.lit(v)
}
