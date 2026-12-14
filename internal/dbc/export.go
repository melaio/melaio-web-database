package dbc

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Exports write every row of a table (with its filter and sort) or of a
// query into a file as the engine streams them: no row limit, flat in memory,
// stopped by cancelling ctx (the half-written file is removed).

// Export formats.
const (
	FormatCSV      = "csv"
	FormatJSON     = "json"  // an array of objects
	FormatJSONL    = "jsonl" // one object per line
	FormatMarkdown = "md"
	FormatInsert   = "sql" // INSERT statements (MongoDB: insertOne commands)
	FormatXLSX     = "xlsx"
)

// ExportReq is what to write where: a table's rows (RowsReq; its offset and
// limit are left out), or Query's — one SQL statement that reads, run on the
// query tab's session (Session) so it sees what the tab set up.
type ExportReq struct {
	RowsReq
	Query   string `json:"query,omitempty"`
	Session string `json:"session,omitempty"`
	Format  string `json:"format"`
	Path    string `json:"path"`
	Into    string `json:"into,omitempty"` // INSERT statements: the table they insert into (default: the table exported, or "result")
	// Shape reshapes the rows on the server (spec P5: the table's transform); never from the client.
	Shape RowShaper `json:"-"`
}

// RowShaper reshapes the rows an export writes. Head answers the file's
// columns from the query's, or an error when it can't shape them: the rows
// are then written as they are. Row answers a row reshaped, or keep false to
// leave it out of the file.
type RowShaper interface {
	Head(cols []ResultCol) ([]ResultCol, error)
	Row(ctx context.Context, row []any) (out []any, keep bool)
}

// ExportRes is what was written. Cut: why it stopped before the last row.
type ExportRes struct {
	Rows int64  `json:"rows"`
	Ms   int64  `json:"ms"`
	Cut  string `json:"cut,omitempty"`
}

// sink writes rows in one format.
type sink interface {
	head(cols []ResultCol) error
	row(vals []any) error
	end() error
}

// errFull: the format holds no more rows (an XLSX sheet); what's written stays.
var errFull = errors.New("the file holds no more rows")

// Export writes the rows into q.Path; progress hears how many so far (every
// thousand, and at the end).
func (d *DB) Export(ctx context.Context, q ExportReq, progress func(int64)) (ExportRes, error) {
	switch q.Format {
	case FormatCSV, FormatJSON, FormatJSONL, FormatMarkdown, FormatInsert, FormatXLSX:
	default:
		return ExportRes{}, fmt.Errorf("can't export as %q", q.Format)
	}
	if progress == nil {
		progress = func(int64) {}
	}
	start := time.Now()
	f, err := os.Create(q.Path)
	if err != nil {
		return ExportRes{}, err
	}
	w := bufio.NewWriterSize(f, 256<<10)
	var res ExportRes
	if d.mongo != nil {
		res, err = d.mgExport(ctx, q, w, progress)
	} else {
		res, err = d.sqlExport(ctx, q, w, progress)
	}
	if err == nil {
		err = w.Flush()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(q.Path)
		return ExportRes{}, err
	}
	res.Ms = time.Since(start).Milliseconds()
	return res, nil
}

func (d *DB) sqlExport(ctx context.Context, q ExportReq, w io.Writer, progress func(int64)) (ExportRes, error) {
	st, into := "", q.Into
	if q.Query != "" {
		sts := Split(q.Query, d.driver)
		if len(sts) != 1 {
			return ExportRes{}, errors.New("an export runs one statement — select the one whose rows to export")
		}
		st = sts[0]
		if c := Classify(st, d.driver); len(c) != 1 || c[0].Risk != RiskRead || !returnsRows(st, d.driver) {
			return ExportRes{}, errors.New("only a statement that just reads rows exports (SELECT, WITH, SHOW…)")
		}
		if into == "" {
			into = "result"
		}
	} else {
		st = "SELECT " + d.selectList(ctx, q.Schema, q.Table) + " FROM " + d.qualified(q.Schema, q.Table) + filter(q.Where)
		st += d.orderBy(sortsOf(q.Order, q.Desc, q.Sorts))
		if into == "" {
			into = d.qualified(q.Schema, q.Table)
		}
	}
	var conn *sql.Conn
	if q.Session != "" { // the query tab's own: it sees the tab's USE, temporary tables, open transaction
		c, err := d.session(ctx, q.Session)
		if err != nil {
			return ExportRes{}, err
		}
		conn = c
		defer func() {
			if ctx.Err() != nil {
				d.EndSession(q.Session) // stopped mid-statement: the connection may be in any state
			}
		}()
	} else {
		c, err := d.sql.Conn(ctx)
		if err != nil {
			return ExportRes{}, err
		}
		defer c.Close()
		conn = c
	}
	rows, err := conn.QueryContext(ctx, st)
	if err != nil {
		return ExportRes{}, err
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		return ExportRes{}, err
	}
	cols := make([]ResultCol, len(types))
	for i, t := range types {
		cols[i] = ResultCol{Name: t.Name(), Type: strings.ToLower(t.DatabaseTypeName())}
	}
	s, err := d.sinkFor(q.Format, into, q.Table, w)
	if err != nil {
		return ExportRes{}, err
	}
	head, shape := cols, q.Shape
	if shape != nil {
		if h, err := shape.Head(cols); err != nil {
			shape = nil // it can't shape these columns: the rows go as they are
		} else {
			head = h
		}
	}
	if err := s.head(head); err != nil {
		return ExportRes{}, err
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	row := make([]any, len(cols))
	var res ExportRes
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return ExportRes{}, err
		}
		for i, v := range vals {
			row[i] = jsonValue(v, cols[i].Type)
		}
		out := row
		if shape != nil {
			shaped, keep := shape.Row(ctx, row)
			if !keep {
				continue
			}
			out = shaped
		}
		if err := s.row(out); err != nil {
			if errors.Is(err, errFull) {
				res.Cut = fullWhy
				break
			}
			return ExportRes{}, err
		}
		res.Rows++
		if res.Rows%1000 == 0 {
			progress(res.Rows)
		}
	}
	if err := rows.Err(); err != nil {
		return ExportRes{}, err
	}
	if err := ctx.Err(); err != nil {
		return ExportRes{}, err
	}
	if err := s.end(); err != nil {
		return ExportRes{}, err
	}
	progress(res.Rows)
	return res, nil
}

// mgExport writes a collection's documents (with its filter and sort). JSON
// and JSON lines: each document whole, as Extended JSON (mongoimport reads
// it); INSERT: insertOne commands. The tables (CSV, Markdown, XLSX) take
// their columns from the first thousand documents, in the order first seen —
// a field only later ones have isn't in the file.
func (d *DB) mgExport(ctx context.Context, q ExportReq, w io.Writer, progress func(int64)) (ExportRes, error) {
	if q.Query != "" {
		return ExportRes{}, errors.New("MongoDB exports a whole collection (with its filter) — open it and export from its tab")
	}
	f, err := parseFilter(q.Where)
	if err != nil {
		return ExportRes{}, err
	}
	c := kv("find", q.Table, "filter", f)
	if sorts := sortsOf(q.Order, q.Desc, q.Sorts); len(sorts) > 0 {
		c = append(c, bson.E{Key: "sort", Value: sortDoc(sorts)})
	}
	cur, err := d.mongo.Database(q.Schema).RunCommandCursor(ctx, c)
	if err != nil {
		return ExportRes{}, err
	}
	defer cur.Close(context.Background())
	var res ExportRes
	tick := func() {
		res.Rows++
		if res.Rows%1000 == 0 {
			progress(res.Rows)
		}
	}

	switch q.Format {
	case FormatJSON, FormatJSONL, FormatInsert:
		js := &jsonSink{w: w, lines: q.Format == FormatJSONL}
		into := q.Into
		if into == "" {
			into = "db.getCollection(" + jsonStr(q.Table) + ")"
		}
		for cur.Next(ctx) {
			var doc bson.D
			if err := cur.Decode(&doc); err != nil {
				return ExportRes{}, err
			}
			if q.Format == FormatInsert {
				if _, err := io.WriteString(w, into+".insertOne("+shellText(doc)+");\n"); err != nil {
					return ExportRes{}, err
				}
			} else {
				b, err := bson.MarshalExtJSON(doc, false, false)
				if err != nil {
					return ExportRes{}, err
				}
				if err := js.put(b); err != nil {
					return ExportRes{}, err
				}
			}
			tick()
		}
		if err := cur.Err(); err != nil {
			return ExportRes{}, err
		}
		if q.Format != FormatInsert {
			if err := js.end(); err != nil {
				return ExportRes{}, err
			}
		}
		progress(res.Rows)
		return res, nil
	}

	var first []bson.D
	for len(first) < 1000 && cur.Next(ctx) {
		var doc bson.D
		if err := cur.Decode(&doc); err != nil {
			return ExportRes{}, err
		}
		first = append(first, doc)
	}
	if err := cur.Err(); err != nil {
		return ExportRes{}, err
	}
	head := docsResult(first, len(first))
	s, err := d.sinkFor(q.Format, "", q.Table, w)
	if err != nil {
		return ExportRes{}, err
	}
	if err := s.head(head.Columns); err != nil {
		return ExportRes{}, err
	}
	at := make(map[string]int, len(head.Columns))
	for i, c := range head.Columns {
		at[c.Name] = i
	}
	put := func(row []any) (bool, error) {
		if err := s.row(row); err != nil {
			if errors.Is(err, errFull) {
				res.Cut = fullWhy
				return false, nil
			}
			return false, err
		}
		tick()
		return true, nil
	}
	ok := true
	for i := 0; ok && i < len(head.Rows); i++ {
		if ok, err = put(head.Rows[i]); err != nil {
			return ExportRes{}, err
		}
	}
	row := make([]any, len(head.Columns))
	for ok && cur.Next(ctx) {
		var doc bson.D
		if err := cur.Decode(&doc); err != nil {
			return ExportRes{}, err
		}
		clear(row)
		for _, e := range doc {
			if i, found := at[e.Key]; found {
				row[i] = mongoCell(e.Value)
			}
		}
		if ok, err = put(row); err != nil {
			return ExportRes{}, err
		}
	}
	if err := cur.Err(); err != nil {
		return ExportRes{}, err
	}
	if err := s.end(); err != nil {
		return ExportRes{}, err
	}
	progress(res.Rows)
	return res, nil
}

// sinkFor writes format; into: the table INSERT statements insert into; sheet: the XLSX sheet's name.
func (d *DB) sinkFor(format, into, sheet string, w io.Writer) (sink, error) {
	return sinkFor(format, into, sheet, d.Quote, d.driver == MySQL || d.driver == ClickHouse, w)
}

// sinkFor builds a format's sink without a connection: quote quotes an
// identifier, and backslash says the engine reads \ in a string as an escape.
func sinkFor(format, into, sheet string, quote func(string) string, backslash bool, w io.Writer) (sink, error) {
	switch format {
	case FormatCSV:
		return &csvSink{w: csv.NewWriter(w)}, nil
	case FormatJSON, FormatJSONL:
		return &jsonSink{w: w, lines: format == FormatJSONL}, nil
	case FormatMarkdown:
		return &mdSink{w: w}, nil
	case FormatInsert:
		return &insertSink{w: w, into: into, quote: quote, backslash: backslash}, nil
	case FormatXLSX:
		return newXLSX(w, sheet)
	}
	return nil, fmt.Errorf("can't export as %q", format)
}

// plainText is a cell as text (NULL: empty).
func plainText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	return fmt.Sprint(v)
}

type csvSink struct {
	w   *csv.Writer
	rec []string
}

func (s *csvSink) head(cols []ResultCol) error {
	s.rec = make([]string, len(cols))
	for i, c := range cols {
		s.rec[i] = c.Name
	}
	return s.w.Write(s.rec)
}

func (s *csvSink) row(vals []any) error {
	for i, v := range vals {
		s.rec[i] = plainText(v)
	}
	return s.w.Write(s.rec)
}

func (s *csvSink) end() error {
	s.w.Flush()
	return s.w.Error()
}

// jsonSink: an array of objects, or one per line.
type jsonSink struct {
	w        io.Writer
	lines    bool
	keys     [][]byte
	n        int
	buf, obj []byte
}

func (s *jsonSink) head(cols []ResultCol) error {
	s.keys = make([][]byte, len(cols))
	for i, c := range cols {
		s.keys[i], _ = json.Marshal(c.Name)
	}
	return nil
}

func (s *jsonSink) row(vals []any) error {
	b := append(s.obj[:0], '{')
	for i, v := range vals {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(append(b, s.keys[i]...), ':')
		j, err := json.Marshal(v)
		if err != nil {
			return err
		}
		b = append(b, j...)
	}
	s.obj = append(b, '}')
	return s.put(s.obj)
}

// put writes one object.
func (s *jsonSink) put(obj []byte) error {
	b := s.buf[:0]
	switch {
	case s.lines:
	case s.n == 0:
		b = append(b, "[\n  "...)
	default:
		b = append(b, ",\n  "...)
	}
	b = append(b, obj...)
	if s.lines {
		b = append(b, '\n')
	}
	s.buf, s.n = b, s.n+1
	_, err := s.w.Write(b)
	return err
}

func (s *jsonSink) end() error {
	tail := "\n]\n"
	switch {
	case s.lines:
		return nil
	case s.n == 0:
		tail = "[]\n"
	}
	_, err := io.WriteString(s.w, tail)
	return err
}

var mdEsc = strings.NewReplacer("|", `\|`, "\r\n", "<br>", "\n", "<br>", "\r", "<br>")

type mdSink struct {
	w     io.Writer
	cells []string
}

func (s *mdSink) line(cells []string) error {
	_, err := io.WriteString(s.w, "| "+strings.Join(cells, " | ")+" |\n")
	return err
}

func (s *mdSink) head(cols []ResultCol) error {
	s.cells = make([]string, len(cols))
	for i, c := range cols {
		s.cells[i] = mdEsc.Replace(c.Name)
	}
	if err := s.line(s.cells); err != nil {
		return err
	}
	for i := range s.cells {
		s.cells[i] = "---"
	}
	return s.line(s.cells)
}

func (s *mdSink) row(vals []any) error {
	for i, v := range vals {
		s.cells[i] = mdEsc.Replace(plainText(v))
	}
	return s.line(s.cells)
}

func (s *mdSink) end() error { return nil }

// insertSink: one INSERT per row. backslash: the engine reads \ in a string
// as an escape (MySQL, ClickHouse), so it's doubled.
type insertSink struct {
	w         io.Writer
	into      string
	quote     func(string) string
	backslash bool
	prefix    string
	lits      []string
}

func (s *insertSink) head(cols []ResultCol) error {
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = s.quote(c.Name)
	}
	s.prefix = "INSERT INTO " + s.into + " (" + strings.Join(names, ", ") + ") VALUES ("
	s.lits = make([]string, len(cols))
	return nil
}

func (s *insertSink) row(vals []any) error {
	for i, v := range vals {
		s.lits[i] = s.lit(v)
	}
	_, err := io.WriteString(s.w, s.prefix+strings.Join(s.lits, ", ")+");\n")
	return err
}

func (s *insertSink) lit(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case json.Number:
		return string(x)
	case bool:
		if x {
			return "TRUE"
		}
		return "FALSE"
	}
	t := plainText(v)
	if s.backslash {
		t = strings.ReplaceAll(t, `\`, `\\`)
	}
	return quoteLit(t)
}

func (s *insertSink) end() error { return nil }
