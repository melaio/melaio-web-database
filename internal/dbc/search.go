package dbc

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Searching a schema's data: a word in every table's text columns (PostgreSQL
// ILIKE, MySQL / SQLite LIKE, ClickHouse positionCaseInsensitiveUTF8), a few
// rows per table, with the SELECT that finds them all.

// SearchReq: Tables none = every table of the schema; Limit: rows per table (default 20, at most 200).
type SearchReq struct {
	Database string   `json:"database,omitempty"` // PostgreSQL: another database on the server ("" = the connection's)
	Schema   string   `json:"schema"`
	Term     string   `json:"term"`
	Tables   []string `json:"tables,omitempty"`
	Limit    int      `json:"limit,omitempty"`
}

// SearchHit is a table the word is in. Looked: the text columns looked in;
// Query: the SELECT that finds every row (to open in a query tab); Found: the first rows.
type SearchHit struct {
	Table  string   `json:"table"`
	Looked []string `json:"looked"`
	Query  string   `json:"query"`
	Found  Result   `json:"found"`
}

// SearchRes: the tables with rows found; Searched: how many were looked in;
// Failed: those that couldn't be, and why.
type SearchRes struct {
	Hits     []SearchHit `json:"hits"`
	Searched int         `json:"searched"`
	Failed   []string    `json:"failed,omitempty"`
}

// SearchData looks for q.Term in the schema's tables, one after another.
func (d *DB) SearchData(ctx context.Context, q SearchReq) (SearchRes, error) {
	if d.mongo != nil {
		return SearchRes{}, errors.New("searching MongoDB's documents isn't there yet — use a find with $regex")
	}
	term := strings.TrimSpace(q.Term)
	if term == "" {
		return SearchRes{}, errors.New("type what to look for")
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	limit = min(limit, 200)
	tables := q.Tables
	if len(tables) == 0 {
		tree, err := d.Tree(ctx)
		if err != nil {
			return SearchRes{}, err
		}
		for _, s := range tree {
			if s.Name != q.Schema {
				continue
			}
			for _, o := range s.Objects {
				if o.Kind == "table" {
					tables = append(tables, o.Name)
				}
			}
		}
	}
	res := SearchRes{Hits: []SearchHit{}}
	for _, name := range tables {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		t, err := d.Table(ctx, q.Schema, name)
		if err != nil {
			res.Failed = append(res.Failed, name+": "+err.Error())
			continue
		}
		res.Searched++
		var cols []string
		for _, c := range t.Columns {
			if textual(c.Type) {
				cols = append(cols, c.Name)
			}
		}
		if len(cols) == 0 {
			continue
		}
		tbl := d.qualified(q.Schema, name)
		where, args := d.likeAny(cols, term, false)
		sel := d.selectOf(t.Columns)
		rows, err := d.sql.QueryContext(ctx, "SELECT "+sel+" FROM "+tbl+"\nWHERE "+where+fmt.Sprintf("\nLIMIT %d", limit+1), args...)
		if err != nil {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			res.Failed = append(res.Failed, name+": "+err.Error())
			continue
		}
		r, err := collect(rows, limit)
		rows.Close()
		if err != nil {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			res.Failed = append(res.Failed, name+": "+err.Error())
			continue
		}
		if len(r.Rows) > 0 {
			written, _ := d.likeAny(cols, term, true)
			res.Hits = append(res.Hits, SearchHit{Table: name, Looked: cols, Query: "SELECT " + sel + " FROM " + tbl + "\nWHERE " + written + ";", Found: r})
		}
	}
	return res, nil
}

// textual: a column a LIKE can look in — text, not an array, a map, JSON or an enum.
func textual(t string) bool {
	t = strings.ToLower(t)
	if strings.Contains(t, "[]") || strings.HasPrefix(t, "array(") || strings.HasPrefix(t, "map(") {
		return false
	}
	return strings.Contains(t, "char") || strings.Contains(t, "text") || strings.Contains(t, "string") || strings.Contains(t, "clob")
}

// likeAny is "any of cols has term" (case not minding; % _ \ in term as they
// are), with its arguments — or, inline, with the values written in.
func (d *DB) likeAny(cols []string, term string, inline bool) (string, []any) {
	pat := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(term) + "%"
	conds := make([]string, len(cols))
	var args []any
	for i, c := range cols {
		q := d.Quote(c)
		switch d.driver {
		case ClickHouse:
			v := "?"
			if inline {
				v = d.lit(term)
			} else {
				args = append(args, term)
			}
			conds[i] = "positionCaseInsensitiveUTF8(" + q + ", " + v + ") > 0"
		case Postgres:
			v := "$1"
			if inline {
				v = quoteLit(pat)
			} else if i == 0 {
				args = append(args, pat)
			}
			conds[i] = q + " ILIKE " + v
		default:
			v := "?"
			if inline {
				v = d.lit(pat)
			} else {
				args = append(args, pat)
			}
			conds[i] = q + " LIKE " + v
			if d.driver == SQLite { // SQLite has no escape character unless told
				conds[i] += ` ESCAPE '\'`
			}
		}
	}
	return strings.Join(conds, " OR "), args
}
