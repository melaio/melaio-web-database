package dbc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Data compare: two tables' rows (of the same engine) matched by a key — the
// rows only in the source, only in the target, and those whose values differ.
// Up to Limit rows a side compare in full; bigger tables are sampled (random
// rows of each side looked up in the other), saying how much was looked at.

const compareShown = 1000 // rows a list holds (the counts go on)

// CompareReq: Key none = the source's primary key; Limit: rows a side compared
// in full (default 100,000); Sample: rows a side sampled past that (default 2,000).
type CompareReq struct {
	SrcSchema string   `json:"srcSchema"`
	SrcTable  string   `json:"srcTable"`
	DstSchema string   `json:"dstSchema"`
	DstTable  string   `json:"dstTable"`
	Key       []string `json:"key,omitempty"`
	Limit     int      `json:"limit,omitempty"`
	Sample    int      `json:"sample,omitempty"`
}

// CellDiff is a column whose value differs: the source's and the target's.
type CellDiff struct {
	Column string `json:"column"`
	Src    any    `json:"src"`
	Dst    any    `json:"dst"`
}

// RowDiff is a row in both whose values differ: its key, the cells, the target's row (key, then Columns).
type RowDiff struct {
	Key     []any      `json:"key"`
	Changes []CellDiff `json:"changes"`
	Dst     []any      `json:"dst"`
}

// CompareRes: rows are the key's values, then Columns'. Added: only in the
// source; Removed: only in the target. Sampled: the counts are the sample's;
// Confidence: the share of the larger table looked at. Cut: more differences
// than a list holds.
type CompareRes struct {
	Key        []string  `json:"key"`
	Columns    []string  `json:"columns"`
	Skipped    []string  `json:"skipped,omitempty"`
	SrcRows    int64     `json:"srcRows"`
	DstRows    int64     `json:"dstRows"`
	Sampled    bool      `json:"sampled,omitempty"`
	Looked     int64     `json:"looked"`
	Confidence float64   `json:"confidence"`
	Added      [][]any   `json:"added"`
	Removed    [][]any   `json:"removed"`
	Modified   []RowDiff `json:"modified"`
	AddedN     int64     `json:"addedN"`
	RemovedN   int64     `json:"removedN"`
	ModifiedN  int64     `json:"modifiedN"`
	Same       int64     `json:"same"`
	Cut        bool      `json:"cut,omitempty"`
	Ms         int64     `json:"ms"`
}

// Compare matches src's table with dst's by the key.
func Compare(ctx context.Context, src, dst *DB, q CompareReq) (CompareRes, error) {
	res := CompareRes{Added: [][]any{}, Removed: [][]any{}, Modified: []RowDiff{}}
	switch {
	case src.driver != dst.driver:
		return res, fmt.Errorf("comparing %s with %s needs their types mapped — pick two of the same engine", src.driver, dst.driver)
	case src.mongo != nil || src.driver == ClickHouse:
		return res, fmt.Errorf("comparing %s data isn't there yet", src.driver)
	}
	start := time.Now()
	st, err := src.Table(ctx, q.SrcSchema, q.SrcTable)
	if err != nil {
		return res, err
	}
	dt, err := dst.Table(ctx, q.DstSchema, q.DstTable)
	if err != nil {
		return res, err
	}
	sTypes, dTypes := map[string]string{}, map[string]string{}
	for _, c := range st.Columns {
		sTypes[c.Name] = c.Type
	}
	for _, c := range dt.Columns {
		dTypes[c.Name] = c.Type
	}
	key := q.Key
	if len(key) == 0 {
		for _, c := range st.Columns {
			if c.Key {
				key = append(key, c.Name)
			}
		}
	}
	if len(key) == 0 {
		return res, errors.New("the source table has no primary key — name the columns that tell its rows apart")
	}
	inKey := map[string]bool{}
	for _, k := range key {
		if _, ok := sTypes[k]; !ok {
			return res, fmt.Errorf("%s isn't a column of %s", k, q.SrcTable)
		}
		if _, ok := dTypes[k]; !ok {
			return res, fmt.Errorf("%s isn't a column of %s", k, q.DstTable)
		}
		inKey[k] = true
	}
	res.Key = key
	for _, c := range st.Columns {
		if inKey[c.Name] {
			continue
		}
		if dtyp, ok := dTypes[c.Name]; ok && !binaryType(strings.ToLower(c.Type)) && !binaryType(strings.ToLower(dtyp)) {
			res.Columns = append(res.Columns, c.Name)
		} else {
			res.Skipped = append(res.Skipped, c.Name)
		}
	}
	for _, c := range dt.Columns {
		if _, ok := sTypes[c.Name]; !ok {
			res.Skipped = append(res.Skipped, c.Name)
		}
	}
	if res.SrcRows, err = src.Count(ctx, RowsReq{Schema: q.SrcSchema, Table: q.SrcTable}); err != nil {
		return res, err
	}
	if res.DstRows, err = dst.Count(ctx, RowsReq{Schema: q.DstSchema, Table: q.DstTable}); err != nil {
		return res, err
	}
	all := append(append([]string{}, key...), res.Columns...)
	k := len(key)
	limit := q.Limit
	if limit <= 0 {
		limit = 100000
	}
	sSel := "SELECT " + src.quoteAll(all) + " FROM " + src.qualified(q.SrcSchema, q.SrcTable)
	dSel := "SELECT " + dst.quoteAll(all) + " FROM " + dst.qualified(q.DstSchema, q.DstTable)

	if res.SrcRows <= int64(limit) && res.DstRows <= int64(limit) {
		// In full: the target's rows by key, then the source's matched against them.
		dRows := map[string][]any{}
		var order []string
		if err := dst.readKeyed(ctx, dSel, nil, func(_, norm []any, _ []string) error {
			ks := keyOf(norm[:k])
			dRows[ks] = norm
			order = append(order, ks)
			return nil
		}); err != nil {
			return res, err
		}
		if err := src.readKeyed(ctx, sSel, nil, func(_, norm []any, _ []string) error {
			ks := keyOf(norm[:k])
			d, ok := dRows[ks]
			if !ok {
				res.add(norm)
				return nil
			}
			delete(dRows, ks)
			res.match(norm, d, k)
			return nil
		}); err != nil {
			return res, err
		}
		for _, ks := range order {
			if d, ok := dRows[ks]; ok {
				res.remove(d)
				delete(dRows, ks)
			}
		}
		res.Looked, res.Confidence = max(res.SrcRows, res.DstRows), 1
		res.Ms = time.Since(start).Milliseconds()
		return res, nil
	}

	// Sampled: random rows of each side looked up in the other.
	res.Sampled = true
	n := q.Sample
	if n <= 0 {
		n = 2000
	}
	n = min(n, 20000)
	rnd := "random()"
	if src.driver == MySQL {
		rnd = "RAND()"
	}
	type sample struct{ raw, norm []any }
	keyTypes := func(types map[string]string) []string {
		out := make([]string, k)
		for i, c := range key {
			out[i] = types[c]
		}
		return out
	}
	look := func(from *DB, sel string, into *DB, schema, table string, types map[string]string) ([]sample, map[string][]any, error) {
		var got []sample
		var valTypes []string
		if err := from.readKeyed(ctx, sel+"\nORDER BY "+rnd+fmt.Sprintf("\nLIMIT %d", n), nil, func(raw, norm []any, t []string) error {
			valTypes = t
			got = append(got, sample{raw, norm})
			return nil
		}); err != nil {
			return nil, nil, err
		}
		keys := make([][]any, len(got))
		for i, s := range got {
			keys[i] = s.raw[:k]
		}
		found, err := into.byKeys(ctx, "SELECT "+into.quoteAll(all)+" FROM "+into.qualified(schema, table), all, k, keyTypes(types), keys, valTypes)
		return got, found, err
	}
	ss, inDst, err := look(src, sSel, dst, q.DstSchema, q.DstTable, dTypes)
	if err != nil {
		return res, err
	}
	for _, s := range ss {
		if d, ok := inDst[keyOf(s.norm[:k])]; ok {
			res.match(s.norm, d, k)
		} else {
			res.add(s.norm)
		}
	}
	ds, inSrc, err := look(dst, dSel, src, q.SrcSchema, q.SrcTable, sTypes)
	if err != nil {
		return res, err
	}
	for _, d := range ds {
		if _, ok := inSrc[keyOf(d.norm[:k])]; !ok {
			res.remove(d.norm)
		}
	}
	res.Looked = int64(max(len(ss), len(ds)))
	res.Confidence = float64(res.Looked) / float64(max(res.SrcRows, res.DstRows, 1))
	res.Ms = time.Since(start).Milliseconds()
	return res, nil
}

func (r *CompareRes) add(row []any) {
	r.AddedN++
	if len(r.Added) < compareShown {
		r.Added = append(r.Added, row)
	} else {
		r.Cut = true
	}
}

func (r *CompareRes) remove(row []any) {
	r.RemovedN++
	if len(r.Removed) < compareShown {
		r.Removed = append(r.Removed, row)
	} else {
		r.Cut = true
	}
}

// match compares a source row with the target's (k: the key's cells first).
func (r *CompareRes) match(s, d []any, k int) {
	var ch []CellDiff
	for i := k; i < len(s); i++ {
		if !sameValue(s[i], d[i]) {
			ch = append(ch, CellDiff{Column: r.Columns[i-k], Src: s[i], Dst: d[i]})
		}
	}
	if len(ch) == 0 {
		r.Same++
		return
	}
	r.ModifiedN++
	if len(r.Modified) < compareShown {
		r.Modified = append(r.Modified, RowDiff{Key: s[:k], Changes: ch, Dst: d})
	} else {
		r.Cut = true
	}
}

// sameValue: two cells alike as JSON writes them (1 and 1.0 alike; "1" and 1 not).
func sameValue(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

func keyOf(k []any) string {
	b, _ := json.Marshal(k)
	return string(b)
}

// readKeyed runs a SELECT and hands each row: its values as read (raw: for
// lookups), as the grid shows them (norm: to compare), and the columns' types.
func (d *DB) readKeyed(ctx context.Context, st string, args []any, each func(raw, norm []any, types []string) error) error {
	rows, err := d.sql.QueryContext(ctx, st, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	ct, err := rows.ColumnTypes()
	if err != nil {
		return err
	}
	types := make([]string, len(ct))
	for i, c := range ct {
		types[i] = strings.ToLower(c.DatabaseTypeName())
	}
	vals := make([]any, len(ct))
	ptrs := make([]any, len(ct))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		raw, norm := make([]any, len(vals)), make([]any, len(vals))
		for i, v := range vals {
			raw[i], norm[i] = v, jsonValue(v, types[i])
		}
		if err := each(raw, norm, types); err != nil {
			return err
		}
	}
	return rows.Err()
}

// byKeys reads the rows whose keys (the first k of all) are among keys —
// IN lists of 300 (tuples for a key of several columns) — by their key.
// keyTypes: this table's key columns' types (PostgreSQL casts to them);
// valTypes: the types the values were read as.
func (d *DB) byKeys(ctx context.Context, sel string, all []string, k int, keyTypes []string, keys [][]any, valTypes []string) (map[string][]any, error) {
	out := map[string][]any{}
	lhs := d.quoteAll(all[:k])
	if k > 1 {
		lhs = "(" + lhs + ")"
	}
	for start := 0; start < len(keys); start += 300 {
		chunk := keys[start:min(start+300, len(keys))]
		var args []any
		n := 0
		parts := make([]string, len(chunk))
		for i, kv := range chunk {
			ps := make([]string, k)
			for j := 0; j < k; j++ {
				n++
				args = append(args, d.argOf(kv[j], valTypes[j]))
				ps[j] = "?"
				if d.driver == Postgres {
					ps[j] = fmt.Sprintf("$%d::text::%s", n, keyTypes[j])
				}
			}
			parts[i] = strings.Join(ps, ", ")
			if k > 1 {
				parts[i] = "(" + parts[i] + ")"
			}
		}
		st := sel + "\nWHERE " + lhs + " IN (" + strings.Join(parts, ", ") + ")"
		if err := d.readKeyed(ctx, st, args, func(_, norm []any, _ []string) error {
			out[keyOf(norm[:k])] = norm
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}
