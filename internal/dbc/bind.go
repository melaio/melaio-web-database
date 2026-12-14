// SPDX-License-Identifier: Apache-2.0

package dbc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// A dashboard tile (US-P3.3.2, US-P3.3.3) runs a saved Script with the
// dashboard's filters as :name parameters. Their values never go into the SQL:
// each :name becomes the engine's own placeholder — $1 (PostgreSQL), ?
// (MySQL, SQLite), {name:String} (ClickHouse) — and the values travel apart.

// Bound is a statement whose :name parameters are the engine's placeholders.
type Bound struct {
	SQL   string            // the statement as the engine gets it
	Args  []any             // the $n / ? values, in order
	Named map[string]string // ClickHouse's query parameters
	Used  []string          // the names, in the order first seen
}

var dollarTagRe = regexp.MustCompile(`^\$([A-Za-z_][A-Za-z0-9_]*)?\$`)

func identStart(c byte) bool {
	return c == '_' || ((c|0x20) >= 'a' && (c|0x20) <= 'z')
}

func identChar(c byte) bool { return identStart(c) || (c >= '0' && c <= '9') }

// scanParams calls hit for each :name of text, where it starts and ends:
// outside strings, quoted names, comments and PostgreSQL's $tag$ bodies; not a
// ::cast, := or a name:Type such as ClickHouse's own {name:Type}.
func scanParams(text, driver string, hit func(at, end int, name string)) {
	n := len(text)
	for i := 0; i < n; {
		c := text[i]
		switch {
		case c == '\'' || c == '"' || c == '`':
			j := i + 1
			for j < n {
				if text[j] == '\\' && (driver == MySQL || driver == ClickHouse) {
					j += 2
					continue
				}
				if text[j] == c {
					if j+1 < n && text[j+1] == c {
						j += 2
						continue
					}
					break
				}
				j++
			}
			i = j + 1
		case (c == '-' && i+1 < n && text[i+1] == '-') || (c == '#' && driver == MySQL):
			if j := strings.IndexByte(text[i:], '\n'); j >= 0 {
				i += j + 1
			} else {
				i = n
			}
		case c == '/' && i+1 < n && text[i+1] == '*':
			if j := strings.Index(text[i+2:], "*/"); j >= 0 {
				i += j + 4
			} else {
				i = n
			}
		case c == '$' && driver == Postgres:
			tag := dollarTagRe.FindString(text[i:])
			if tag == "" {
				i++
				continue
			}
			if j := strings.Index(text[i+len(tag):], tag); j >= 0 {
				i += len(tag) + j + len(tag)
			} else {
				i = n
			}
		case c == ':':
			if i+1 < n && text[i+1] == ':' { // ::cast
				i += 2
				continue
			}
			if i > 0 && identChar(text[i-1]) { // name:Type, a:b
				i++
				continue
			}
			j := i + 1
			if j < n && identStart(text[j]) {
				for j < n && identChar(text[j]) {
					j++
				}
				hit(i, j, text[i+1:j])
				i = j
				continue
			}
			i++
		default:
			i++
		}
	}
}

// Params lists the :name parameters of text, each once, in the order first seen.
func Params(text, driver string) []string {
	var out []string
	seen := map[string]bool{}
	scanParams(text, driver, func(_, _ int, name string) {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	})
	return out
}

// Bind makes each :name of text the engine's placeholder, its value taken from
// values and sent apart from the SQL. A :name with no value is an error.
func Bind(text, driver string, values map[string]string) (Bound, error) {
	if driver == MongoDB {
		return Bound{}, errors.New("parameters bind in SQL only")
	}
	var b strings.Builder
	out := Bound{Named: map[string]string{}}
	pgAt := map[string]int{}
	seen := map[string]bool{}
	last, missing := 0, ""
	scanParams(text, driver, func(at, end int, name string) {
		v, ok := values[name]
		if !ok {
			if missing == "" {
				missing = name
			}
			return
		}
		b.WriteString(text[last:at])
		last = end
		if !seen[name] {
			seen[name] = true
			out.Used = append(out.Used, name)
		}
		switch driver {
		case ClickHouse:
			b.WriteString("{" + name + ":String}")
			out.Named[name] = v
		case Postgres:
			k, ok := pgAt[name]
			if !ok {
				out.Args = append(out.Args, v)
				k = len(out.Args)
				pgAt[name] = k
			}
			b.WriteString("$" + strconv.Itoa(k))
		default:
			out.Args = append(out.Args, v)
			b.WriteString("?")
		}
	})
	if missing != "" {
		return Bound{}, fmt.Errorf("the dashboard gives no value for :%s", missing)
	}
	b.WriteString(text[last:])
	out.SQL = b.String()
	return out, nil
}

// RunBound runs one statement that only reads — a dashboard tile — with its
// parameters bound by the engine, on a connection of its own that closes after
// (schema: as Exec takes it). ClickHouse runs it with readonly=1. As in Exec, a
// failure the engine reports comes back in the result.
func (d *DB) RunBound(ctx context.Context, schema string, b Bound, limit int) (Result, error) {
	if d.mongo != nil {
		return Result{}, errors.New("dashboards run SQL only")
	}
	if limit <= 0 {
		limit = 1000
	}
	limit = min(limit, MaxRows)
	id := make([]byte, 8)
	_, _ = rand.Read(id)
	session := "bound-" + hex.EncodeToString(id)
	conn, err := d.session(ctx, session)
	if err != nil {
		return Result{}, err
	}
	defer d.EndSession(session)
	if err := d.use(ctx, conn, session, schema); err != nil {
		return Result{}, fmt.Errorf("couldn't switch to %s: %w", schema, err)
	}
	start := time.Now()
	qctx, stats := ctx, (*QueryStats)(nil)
	if d.driver == ClickHouse {
		qctx, stats = chQueryCtx(ctx, clickhouse.Settings{"readonly": 1})
		qctx = clickhouse.Context(qctx, clickhouse.WithParameters(clickhouse.Parameters(b.Named)))
	}
	r := Result{Rows: [][]any{}}
	rows, err := conn.QueryContext(qctx, b.SQL, b.Args...)
	if err != nil && stats != nil && chSettingsRefused(err) { // the user is read only on the server already
		rows, err = conn.QueryContext(clickhouse.Context(qctx, clickhouse.WithSettings(nil)), b.SQL, b.Args...)
	}
	if err == nil {
		r, err = collect(rows, limit)
		_ = rows.Close()
	}
	if r.Rows == nil {
		r.Rows = [][]any{}
	}
	r.Statement, r.Ms, r.Stats = b.SQL, time.Since(start).Milliseconds(), stats
	if err != nil {
		r.Error, r.ErrorPos = d.readErr(err), errorPos(err)
		if ctx.Err() != nil && stats != nil { // ClickHouse runs on after the client goes
			go d.chKillQuery(stats.QueryID)
		}
	}
	return r, nil
}
