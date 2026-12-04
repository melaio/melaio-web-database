package dbc

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

// Schema diff: two schemas' tables (of the same engine) compared, and the plan
// that makes the target's like the source's for the tables picked — new ones
// created (in the order their foreign keys need), changed ones altered as the
// structure editor would, removed ones dropped. Foreign keys and primary keys
// of tables in both are only reported, not synced.

// TableDiff is a table of either side. Status: added (only in the source),
// removed (only in the target), changed, same. Changes: what the target needs,
// a line each (+ add, - drop, ~ change).
type TableDiff struct {
	Name    string   `json:"name"`
	Status  string   `json:"status"`
	Changes []string `json:"changes,omitempty"`
	SrcDDL  string   `json:"srcDdl,omitempty"`
	DstDDL  string   `json:"dstDdl,omitempty"`
}

// TableRename: a removed table and an added one alike enough (their columns'
// names, Jaccard ≥ 0.8) to be one renamed — a hint; sync doesn't rename.
type TableRename struct {
	From  string  `json:"from"`
	To    string  `json:"to"`
	Score float64 `json:"score"`
}

type SchemaDiff struct {
	Tables  []TableDiff   `json:"tables"`
	Renames []TableRename `json:"renames,omitempty"`
}

const maxSyncTables = 1000

// SchemaTables reads every table of a schema whole (columns, indexes, keys, DDL).
func (d *DB) SchemaTables(ctx context.Context, schema string) ([]TableInfo, error) {
	if d.mongo != nil {
		return nil, errors.New("MongoDB collections have no fixed structure to compare")
	}
	tree, err := d.Tree(ctx)
	if err != nil {
		return nil, err
	}
	for _, s := range tree {
		if s.Name != schema {
			continue
		}
		var out []TableInfo
		for _, o := range s.Objects {
			if o.Kind != "table" {
				continue
			}
			if len(out) >= maxSyncTables {
				return nil, fmt.Errorf("%s has more than %d tables — too many to compare here", schema, maxSyncTables)
			}
			t, err := d.Table(ctx, schema, o.Name)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", o.Name, err)
			}
			out = append(out, t)
		}
		return out, nil
	}
	return nil, fmt.Errorf("there's no schema %s", schema)
}

func byName(ts []TableInfo) map[string]TableInfo {
	m := make(map[string]TableInfo, len(ts))
	for _, t := range ts {
		m[t.Name] = t
	}
	return m
}

func allNames(a, b map[string]TableInfo) []string {
	var out []string
	for n := range a {
		out = append(out, n)
	}
	for n := range b {
		if _, ok := a[n]; !ok {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// DiffSchemas compares the source's tables with the target's.
func DiffSchemas(src, dst []TableInfo) SchemaDiff {
	sm, dm := byName(src), byName(dst)
	out := SchemaDiff{Tables: []TableDiff{}}
	var added, removed []string
	for _, n := range allNames(sm, dm) {
		s, inS := sm[n]
		t, inD := dm[n]
		td := TableDiff{Name: n}
		switch {
		case !inD:
			td.Status, td.SrcDDL = "added", s.DDL
			added = append(added, n)
		case !inS:
			td.Status, td.DstDDL = "removed", t.DDL
			removed = append(removed, n)
		default:
			td.SrcDDL, td.DstDDL, td.Changes = s.DDL, t.DDL, tableChanges(s, t)
			td.Status = "same"
			if len(td.Changes) > 0 {
				td.Status = "changed"
			}
		}
		out.Tables = append(out.Tables, td)
	}
	for _, r := range removed {
		for _, a := range added {
			if j := jaccard(colNames(dm[r]), colNames(sm[a])); j >= 0.8 {
				out.Renames = append(out.Renames, TableRename{From: r, To: a, Score: math.Round(j*100) / 100})
			}
		}
	}
	return out
}

// tableChanges: what t (the target) needs to be like s (the source).
func tableChanges(s, t TableInfo) []string {
	var out []string
	sc, tc := map[string]Column{}, map[string]Column{}
	for _, c := range s.Columns {
		sc[c.Name] = c
	}
	for _, c := range t.Columns {
		tc[c.Name] = c
	}
	for _, c := range s.Columns {
		o, ok := tc[c.Name]
		if !ok {
			out = append(out, "+ column "+c.Name+" "+c.Type)
			continue
		}
		if o.Type != c.Type {
			out = append(out, fmt.Sprintf("~ %s: type %s → %s", c.Name, o.Type, c.Type))
		}
		if o.Nullable != c.Nullable {
			out = append(out, fmt.Sprintf("~ %s: %s → %s", c.Name, nullText(o.Nullable), nullText(c.Nullable)))
		}
		if a, b := defOf(o.Default), defOf(c.Default); a != b {
			out = append(out, fmt.Sprintf("~ %s: default %s → %s", c.Name, orNone(a), orNone(b)))
		}
		if o.Comment != c.Comment {
			out = append(out, fmt.Sprintf("~ %s: comment %q → %q", c.Name, o.Comment, c.Comment))
		}
		if o.Key != c.Key {
			out = append(out, "~ "+c.Name+": primary key (not synced — change it in a query tab)")
		}
	}
	for _, c := range t.Columns {
		if _, ok := sc[c.Name]; !ok {
			out = append(out, "- column "+c.Name)
		}
	}
	si, ti := plainIndexes(s), plainIndexes(t)
	for _, x := range s.Indexes {
		if x.Primary {
			continue
		}
		o, ok := ti[x.Name]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("+ index %s (%s)%s", x.Name, strings.Join(x.Columns, ", "), uniqueText(x.Unique)))
		case !slices.Equal(o.Columns, x.Columns) || o.Unique != x.Unique:
			out = append(out, fmt.Sprintf("~ index %s: (%s)%s → (%s)%s", x.Name, strings.Join(o.Columns, ", "), uniqueText(o.Unique), strings.Join(x.Columns, ", "), uniqueText(x.Unique)))
		}
	}
	for _, x := range t.Indexes {
		if _, ok := si[x.Name]; !ok && !x.Primary {
			out = append(out, "- index "+x.Name)
		}
	}
	if !slices.Equal(fkSigs(s), fkSigs(t)) {
		out = append(out, "~ foreign keys differ (not synced — change them in a query tab)")
	}
	return out
}

func plainIndexes(t TableInfo) map[string]Index {
	m := map[string]Index{}
	for _, x := range t.Indexes {
		if !x.Primary {
			m[x.Name] = x
		}
	}
	return m
}

// fkSigs: a table's foreign keys as text to compare (their names left out).
func fkSigs(t TableInfo) []string {
	out := make([]string, 0, len(t.ForeignKeys))
	for _, f := range t.ForeignKeys {
		out = append(out, strings.Join(f.Columns, ",")+"→"+f.RefTable+"("+strings.Join(f.RefColumns, ",")+") "+f.OnUpdate+" "+f.OnDelete)
	}
	sort.Strings(out)
	return out
}

func colNames(t TableInfo) []string {
	out := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		out[i] = strings.ToLower(c.Name)
	}
	return out
}

// jaccard: how alike two sets are, |a ∩ b| / |a ∪ b|.
func jaccard(a, b []string) float64 {
	set := map[string]int{}
	for _, x := range a {
		set[x] |= 1
	}
	for _, x := range b {
		set[x] |= 2
	}
	both := 0
	for _, v := range set {
		if v == 3 {
			both++
		}
	}
	if len(set) == 0 {
		return 0
	}
	return float64(both) / float64(len(set))
}

func nullText(nullable bool) string {
	if nullable {
		return "NULL"
	}
	return "NOT NULL"
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func uniqueText(u bool) string {
	if u {
		return " unique"
	}
	return ""
}

// PlanSync is what syncing the picked tables runs on this (the target) schema
// — read now — to make them like the source's; nothing runs.
func (d *DB) PlanSync(ctx context.Context, src []TableInfo, srcSchema, dstSchema string, picks []string) (Plan, error) {
	dst, err := d.SchemaTables(ctx, dstSchema)
	if err != nil {
		return Plan{}, err
	}
	a := d.syncOf(src, dst, srcSchema, dstSchema, picks)
	return a.Plan, nil
}

// RunSync plans the sync again against the target as it is now and runs it
// (in one transaction where the engine's DDL is transactional).
func (d *DB) RunSync(ctx context.Context, src []TableInfo, srcSchema, dstSchema string, picks []string) (Plan, error) {
	dst, err := d.SchemaTables(ctx, dstSchema)
	if err != nil {
		return Plan{}, err
	}
	a := d.syncOf(src, dst, srcSchema, dstSchema, picks)
	if len(a.Statements) == 0 {
		return a.Plan, errors.New("nothing to change")
	}
	return a.Plan, d.runPlan(ctx, a)
}

// syncOf plans the picked tables: drops first (those pointing at others before
// them), then the changed ones, then the new ones in the order their foreign
// keys need. A table that can't be synced is left out, saying why.
func (d *DB) syncOf(src, dst []TableInfo, srcSchema, dstSchema string, picks []string) alter {
	sm, dm := byName(src), byName(dst)
	picked := map[string]bool{}
	for _, p := range picks {
		picked[p] = true
	}
	var drops, changes, creates []string
	for _, n := range allNames(sm, dm) {
		if !picked[n] {
			continue
		}
		s, inS := sm[n]
		t, inD := dm[n]
		switch {
		case !inD:
			creates = append(creates, n)
		case !inS:
			drops = append(drops, n)
		case len(tableChanges(s, t)) > 0:
			changes = append(changes, n)
		}
	}
	a := alter{Plan: Plan{Statements: []Stmt{}}, tx: d.driver == Postgres || d.driver == SQLite}
	complete := true
	var backs [][]Stmt // each part's rollback, in the order they run
	seen := map[string]bool{}
	part := func(name string, p alter, err error) {
		if err != nil {
			a.Warnings = append(a.Warnings, name+" isn't synced: "+err.Error())
			return
		}
		a.Statements = append(a.Statements, p.Statements...)
		for _, w := range p.Warnings {
			if !seen[w] {
				seen[w] = true
				a.Warnings = append(a.Warnings, name+": "+w)
			}
		}
		a.checks = append(a.checks, p.checks...)
		a.fkOff = a.fkOff || p.fkOff
		complete = complete && p.Complete
		backs = append(backs, p.Rollback)
	}

	dropOrder, ok := fkOrder(drops, func(n string) []string { return refsOf(dm[n]) })
	slices.Reverse(dropOrder) // those pointing at others go first
	for _, n := range dropOrder {
		part(n, alter{Plan: Plan{Statements: []Stmt{d.stmt("DROP TABLE " + d.qualified(dstSchema, n))}, Warnings: []string{"dropping it deletes its rows — the rollback can't bring them back."}}}, nil)
	}
	for _, n := range changes {
		cur := dm[n]
		p, err := d.alterOf(&cur, d.syncDraft(sm[n], cur))
		part(n, p, err)
	}
	createOrder, ok2 := fkOrder(creates, func(n string) []string { return refsOf(sm[n]) })
	for _, n := range createOrder {
		dr, warn := d.createDraft(sm[n], srcSchema, dstSchema)
		p, err := d.alterOf(nil, dr)
		p.Warnings = append(p.Warnings, warn...)
		part(n, p, err)
	}
	if !ok || !ok2 {
		a.Warnings = append(a.Warnings, "Some tables' foreign keys point at each other in a circle: no order makes every one of them first — the statements may fail on a reference.")
	}
	for i := len(backs) - 1; i >= 0; i-- {
		a.Rollback = append(a.Rollback, backs[i]...)
	}
	a.Complete = complete && len(a.Statements) > 0
	return a
}

// syncDraft: t (the target table) with the source's columns and indexes — what
// the structure editor would send to make it like s.
func (d *DB) syncDraft(s, t TableInfo) TableDraft {
	dr := TableDraft{Schema: t.Schema, Table: t.Name, Name: t.Name}
	sc := map[string]Column{}
	for _, c := range s.Columns {
		sc[c.Name] = c
	}
	have := map[string]bool{}
	for _, c := range t.Columns {
		have[c.Name] = true
		x, ok := sc[c.Name]
		if !ok {
			dr.Columns = append(dr.Columns, ColumnDraft{Name: c.Name, Type: c.Type, Nullable: c.Nullable, Default: c.Default, Comment: c.Comment, Key: c.Key, Orig: c.Name, Drop: true})
			continue
		}
		def := x.Default
		if d.driver == MySQL && x.Default != nil && (c.Default == nil || *c.Default != *x.Default) { // MySQL gives text defaults bare
			e := d.myDefault(*x.Default)
			def = &e
		}
		dr.Columns = append(dr.Columns, ColumnDraft{Name: c.Name, Type: x.Type, Nullable: x.Nullable, Default: def, Comment: x.Comment, Key: x.Key, Orig: c.Name})
	}
	for _, c := range s.Columns {
		if !have[c.Name] {
			dr.Columns = append(dr.Columns, d.newColumn(c))
		}
	}
	si := plainIndexes(s)
	inT := map[string]bool{}
	for _, x := range t.Indexes {
		if x.Primary {
			continue
		}
		inT[x.Name] = true
		if o, ok := si[x.Name]; ok {
			dr.Indexes = append(dr.Indexes, IndexDraft{Name: x.Name, Columns: o.Columns, Unique: o.Unique, Orig: x.Name})
		} else {
			dr.Indexes = append(dr.Indexes, IndexDraft{Name: x.Name, Columns: x.Columns, Unique: x.Unique, Orig: x.Name, Drop: true})
		}
	}
	for _, x := range s.Indexes {
		if !x.Primary && !inT[x.Name] {
			dr.Indexes = append(dr.Indexes, IndexDraft{Name: x.Name, Columns: x.Columns, Unique: x.Unique})
		}
	}
	return dr
}

// newColumn is a source column as one to add (MySQL: its default quoted).
func (d *DB) newColumn(c Column) ColumnDraft {
	def := c.Default
	if d.driver == MySQL && c.Default != nil {
		e := d.myDefault(*c.Default)
		def = &e
	}
	return ColumnDraft{Name: c.Name, Type: c.Type, Nullable: c.Nullable, Default: def, Comment: c.Comment, Key: c.Key, autoInc: c.AutoInc}
}

// createDraft: a source table as a new one in the target — its foreign keys
// into the source's schema pointed at the target's.
func (d *DB) createDraft(s TableInfo, srcSchema, dstSchema string) (TableDraft, []string) {
	dr := TableDraft{Schema: dstSchema, Name: s.Name}
	var warn []string
	for _, c := range s.Columns {
		cd := d.newColumn(c)
		if d.driver == Postgres && c.AutoInc && (c.Default == nil || strings.HasPrefix(*c.Default, "nextval(")) {
			if c.Default != nil {
				warn = append(warn, c.Name+" is numbered by a sequence there; here it's an identity column (GENERATED BY DEFAULT AS IDENTITY).")
			}
			cd.Type, cd.Default = c.Type+" GENERATED BY DEFAULT AS IDENTITY", nil
		}
		dr.Columns = append(dr.Columns, cd)
	}
	for _, x := range s.Indexes {
		if !x.Primary {
			dr.Indexes = append(dr.Indexes, IndexDraft{Name: x.Name, Columns: x.Columns, Unique: x.Unique})
		}
	}
	if d.driver == ClickHouse {
		return dr, warn
	}
	for _, f := range s.ForeignKeys {
		ref := d.Quote(f.RefTable)
		if d.driver != SQLite {
			rs := f.RefSchema
			if rs == "" || rs == srcSchema {
				rs = dstSchema
			}
			ref = d.qualified(rs, f.RefTable)
		}
		fk := "FOREIGN KEY (" + d.quoteAll(f.Columns) + ") REFERENCES " + ref + " (" + d.quoteAll(f.RefColumns) + ")"
		for _, on := range [][2]string{{"UPDATE", f.OnUpdate}, {"DELETE", f.OnDelete}} {
			if on[1] != "" && !strings.EqualFold(on[1], "NO ACTION") {
				fk += " ON " + on[0] + " " + on[1]
			}
		}
		dr.fks = append(dr.fks, fk)
	}
	return dr, warn
}

func refsOf(t TableInfo) []string {
	out := make([]string, 0, len(t.ForeignKeys))
	for _, f := range t.ForeignKeys {
		out = append(out, f.RefTable)
	}
	return out
}

// fkOrder puts tables after those they point at (among names); false when
// their keys go in a circle (those left come last, in name order).
func fkOrder(names []string, refs func(string) []string) ([]string, bool) {
	in := map[string]bool{}
	for _, n := range names {
		in[n] = true
	}
	done := map[string]bool{}
	out := make([]string, 0, len(names))
	for len(out) < len(names) {
		moved := false
		for _, n := range names {
			if done[n] {
				continue
			}
			ready := true
			for _, r := range refs(n) {
				if r != n && in[r] && !done[r] {
					ready = false
					break
				}
			}
			if ready {
				out, done[n], moved = append(out, n), true, true
			}
		}
		if !moved {
			for _, n := range names {
				if !done[n] {
					out = append(out, n)
				}
			}
			return out, false
		}
	}
	return out, true
}
