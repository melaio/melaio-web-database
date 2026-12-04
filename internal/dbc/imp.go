package dbc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

// Import: a file's rows into a table — CSV / TSV, a JSON array of objects or
// JSON lines — previewed first (columns, a sample, the types they look like,
// the encoding), then inserted in batches, one transaction each.

const (
	importBatch  = 500   // rows per INSERT (fewer when there are many columns)
	importSample = 50    // rows a preview shows
	inferRows    = 10000 // rows the types are guessed from
)

// ImportOpts is how to read the file ("" = detected).
type ImportOpts struct {
	Path      string `json:"path"`
	Format    string `json:"format,omitempty"`    // csv | tsv | json | jsonl
	Delimiter string `json:"delimiter,omitempty"` // CSV
	Encoding  string `json:"encoding,omitempty"`  // utf-8 | utf-16le | utf-16be | windows-1252
	NoHeader  bool   `json:"noHeader,omitempty"`  // CSV, XLSX: the first row is data (the columns are col1, col2…)
	Sheet     string `json:"sheet,omitempty"`     // XLSX: the sheet ("" = the first)
}

// ImportPreview is the file as it reads: Types — what each column's values look
// like (int | decimal | bool | date | timestamp | text); Sample — the first rows
// (nil: NULL); Rows — every row; Fingerprint — the file as previewed.
type ImportPreview struct {
	Format      string   `json:"format"`
	Delimiter   string   `json:"delimiter,omitempty"`
	Encoding    string   `json:"encoding"`
	Columns     []string `json:"columns"`
	Types       []string `json:"types"`
	Sample      [][]any  `json:"sample"`
	Rows        int64    `json:"rows"`
	Fingerprint string   `json:"fingerprint"`
	Sheet       string   `json:"sheet,omitempty"`  // XLSX: the sheet read
	Sheets      []string `json:"sheets,omitempty"` // XLSX: every sheet of the workbook
}

// ImportCol: the file's column Source (its place in the preview's columns)
// goes to the table's column Name; a new table: its Type, and Key — in the primary key.
type ImportCol struct {
	Source int    `json:"source"`
	Name   string `json:"name"`
	Type   string `json:"type,omitempty"`
	Key    bool   `json:"key,omitempty"`
}

// ImportReq is what to import where. Mode: append | truncate (the table emptied
// first); Conflict: error | skip | update (a row whose key is there: left, or
// changed — the key must be among the columns imported).
type ImportReq struct {
	ImportOpts
	Fingerprint string      `json:"fingerprint"`
	Database    string      `json:"database,omitempty"` // PostgreSQL: another database on the server ("" = the connection's)
	Schema      string      `json:"schema"`
	Table       string      `json:"table"`
	Create      bool        `json:"create,omitempty"`
	Columns     []ImportCol `json:"columns"`
	EmptyNull   bool        `json:"emptyNull,omitempty"` // an empty cell is NULL (else an empty string)
	NullText    string      `json:"nullText,omitempty"`  // a cell that reads exactly this is NULL (\N, NULL…)
	Mode        string      `json:"mode,omitempty"`
	Conflict    string      `json:"conflict,omitempty"`
}

// ImportRes: Rows — rows read from the file and sent (a skipped one counts).
type ImportRes struct {
	Rows    int64 `json:"rows"`
	Batches int   `json:"batches"`
	Ms      int64 `json:"ms"`
	Created bool  `json:"created,omitempty"`
}

// Preview reads the file through: its columns, a sample, the rows counted and
// each column's type guessed.
func Preview(ctx context.Context, o ImportOpts) (ImportPreview, error) {
	fp, err := fileFingerprint(o.Path)
	if err != nil {
		return ImportPreview{}, err
	}
	s, o, err := openSource(o)
	if err != nil {
		return ImportPreview{}, err
	}
	defer s.close()
	p := ImportPreview{Format: o.Format, Delimiter: o.Delimiter, Encoding: o.Encoding, Columns: s.cols, Sample: [][]any{}, Fingerprint: fp, Sheet: o.Sheet, Sheets: s.sheets}
	gs := make([]guess, len(s.cols))
	for i := range gs {
		gs[i] = newGuess()
	}
	for {
		row, err := s.next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return p, fmt.Errorf("row %d: %w", p.Rows+1, err)
		}
		if len(p.Sample) < importSample {
			p.Sample = append(p.Sample, row)
		}
		if p.Rows < inferRows {
			for i, v := range row {
				gs[i].see(v)
			}
		}
		p.Rows++
		if p.Rows%10000 == 0 && ctx.Err() != nil {
			return p, ctx.Err()
		}
	}
	p.Types = make([]string, len(gs))
	for i, g := range gs {
		p.Types[i] = g.kind()
	}
	return p, nil
}

// Import inserts the file's rows as q says; progress hears the rows sent so far.
// Each batch is its own transaction: when one fails (or it's stopped), those
// before it stay.
func (d *DB) Import(ctx context.Context, q ImportReq, progress func(int64)) (ImportRes, error) {
	if d.mongo != nil || d.driver == ClickHouse {
		return ImportRes{}, fmt.Errorf("importing into %s isn't there yet", d.driver)
	}
	if progress == nil {
		progress = func(int64) {}
	}
	if fp, err := fileFingerprint(q.Path); err != nil {
		return ImportRes{}, err
	} else if fp != q.Fingerprint {
		return ImportRes{}, errors.New("the file changed since it was previewed — preview it again")
	}
	if len(q.Columns) == 0 {
		return ImportRes{}, errors.New("no column to import")
	}
	start := time.Now()
	src, _, err := openSource(q.ImportOpts)
	if err != nil {
		return ImportRes{}, err
	}
	defer src.close()
	for _, c := range q.Columns {
		if c.Source < 0 || c.Source >= len(src.cols) {
			return ImportRes{}, fmt.Errorf("the file has no column %d", c.Source+1)
		}
	}
	var res ImportRes
	if q.Create {
		dr := TableDraft{Schema: q.Schema, Name: q.Table}
		for _, c := range q.Columns {
			dr.Columns = append(dr.Columns, ColumnDraft{Name: c.Name, Type: c.Type, Nullable: !c.Key, Key: c.Key})
		}
		a, err := d.alterOf(nil, dr)
		if err != nil {
			return res, err
		}
		if err := d.runPlan(ctx, a); err != nil {
			return res, err
		}
		res.Created = true
	}
	info, err := d.Table(ctx, q.Schema, q.Table)
	if err != nil {
		return res, err
	}
	types := map[string]string{}
	for _, c := range info.Columns {
		types[c.Name] = c.Type
	}
	mapped := map[string]bool{}
	names := make([]string, len(q.Columns))
	for i, c := range q.Columns {
		if _, ok := types[c.Name]; !ok {
			return res, fmt.Errorf("%s isn't a column of %s", c.Name, q.Table)
		}
		if mapped[c.Name] {
			return res, fmt.Errorf("two of the file's columns go to %s", c.Name)
		}
		mapped[c.Name], names[i] = true, c.Name
	}
	tbl := d.qualified(q.Schema, q.Table)
	insert, suffix, err := d.conflictSQL(q.Conflict, info, names, mapped)
	if err != nil {
		return res, err
	}
	if q.Mode == "truncate" {
		st := "TRUNCATE TABLE " + tbl
		if d.driver == SQLite {
			st = "DELETE FROM " + tbl
		}
		if _, err := d.sql.ExecContext(ctx, st); err != nil {
			return res, fmt.Errorf("emptying %s first: %w", q.Table, err)
		}
	}
	per := max(1, min(importBatch, 30000/len(names))) // under the engines' limit on placeholders
	head := insert + tbl + " (" + d.quoteAll(names) + ") VALUES "
	batch := make([][]any, 0, per)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		var sb strings.Builder
		args := make([]any, 0, len(batch)*len(names))
		sb.WriteString(head)
		n := 0
		for i, row := range batch {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteByte('(')
			for j, v := range row {
				if j > 0 {
					sb.WriteString(", ")
				}
				n++
				if d.driver == Postgres { // values go as text, cast to the column's type (as the grid's saves)
					fmt.Fprintf(&sb, "$%d::text::%s", n, types[names[j]])
				} else {
					sb.WriteByte('?')
				}
				args = append(args, v)
			}
			sb.WriteByte(')')
		}
		sb.WriteString(suffix)
		tx, err := d.sql.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, sb.String(), args...); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("rows %d–%d: %w", res.Rows+1, res.Rows+int64(len(batch)), err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		res.Rows += int64(len(batch))
		res.Batches++
		progress(res.Rows)
		batch = batch[:0]
		return nil
	}
	stopped := func(err error) (ImportRes, error) {
		if res.Rows > 0 {
			err = fmt.Errorf("%w — %d rows were imported before it stopped (each batch is saved on its own)", err, res.Rows)
		}
		res.Ms = time.Since(start).Milliseconds()
		return res, err
	}
	for {
		row, err := src.next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return stopped(fmt.Errorf("reading row %d: %w", res.Rows+int64(len(batch))+1, err))
		}
		vals := make([]any, len(q.Columns))
		for j, c := range q.Columns {
			vals[j] = q.cell(row[c.Source])
		}
		batch = append(batch, vals)
		if len(batch) >= per {
			if err := flush(); err != nil {
				return stopped(err)
			}
		}
	}
	if err := flush(); err != nil {
		return stopped(err)
	}
	res.Ms = time.Since(start).Milliseconds()
	return res, nil
}

// cell is a file's value as it goes in: NULL when it's null, empty (EmptyNull) or reads NullText.
func (q ImportReq) cell(v any) any {
	s, ok := v.(string)
	if !ok || (q.EmptyNull && s == "") || (q.NullText != "" && s == q.NullText) {
		return nil
	}
	return s
}

// conflictSQL is the INSERT's start and end for the conflict policy.
func (d *DB) conflictSQL(policy string, info TableInfo, names []string, mapped map[string]bool) (string, string, error) {
	switch policy {
	case "", "error":
		return "INSERT INTO ", "", nil
	case "skip":
		switch d.driver {
		case SQLite:
			return "INSERT OR IGNORE INTO ", "", nil
		case MySQL:
			return "INSERT IGNORE INTO ", "", nil
		}
		return "INSERT INTO ", " ON CONFLICT DO NOTHING", nil
	case "update":
		var key []string
		for _, c := range info.Columns {
			if c.Key {
				key = append(key, c.Name)
				if !mapped[c.Name] {
					return "", "", fmt.Errorf("updating the rows already there needs the key %s among the columns imported", c.Name)
				}
			}
		}
		if len(key) == 0 {
			return "", "", errors.New("updating the rows already there needs a primary key — the table has none")
		}
		var sets []string
		for _, n := range names {
			if slicesContains(key, n) {
				continue
			}
			q := d.Quote(n)
			if d.driver == MySQL {
				sets = append(sets, q+" = VALUES("+q+")")
			} else {
				sets = append(sets, q+" = excluded."+q)
			}
		}
		if len(sets) == 0 { // only the key is imported: nothing to update
			return d.conflictSQL("skip", info, names, mapped)
		}
		if d.driver == MySQL {
			return "INSERT INTO ", " ON DUPLICATE KEY UPDATE " + strings.Join(sets, ", "), nil
		}
		return "INSERT INTO ", " ON CONFLICT (" + d.quoteAll(key) + ") DO UPDATE SET " + strings.Join(sets, ", "), nil
	}
	return "", "", fmt.Errorf("no conflict policy %q — error, skip or update", policy)
}

func slicesContains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func fileFingerprint(path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if st.IsDir() {
		return "", fmt.Errorf("%s is a folder", path)
	}
	return fmt.Sprintf("%d:%d", st.Size(), st.ModTime().UnixNano()), nil
}

// source is a file's rows: its columns, then each row's cells in their order
// (a string, or nil: NULL); next answers io.EOF at the end.
type source struct {
	cols   []string
	next   func() ([]any, error)
	close  func() error
	sheets []string // XLSX: the workbook's sheets
}

// openSource opens the file as o says, what's left out detected (o comes back filled in).
func openSource(o ImportOpts) (*source, ImportOpts, error) {
	if o.Format == "" && strings.EqualFold(filepath.Ext(o.Path), ".xlsx") {
		o.Format = "xlsx"
	}
	if o.Format == "xlsx" { // a zip: no text encoding, no delimiter
		o.Encoding, o.Delimiter = "", ""
		s := &source{}
		if err := s.xlsx(&o); err != nil {
			if s.close != nil {
				_ = s.close()
			}
			return nil, o, err
		}
		return s, o, nil
	}
	f, err := os.Open(o.Path)
	if err != nil {
		return nil, o, err
	}
	raw := bufio.NewReaderSize(f, 1<<20)
	if o.Encoding == "" {
		b, _ := raw.Peek(64 << 10)
		o.Encoding = detectEncoding(b)
	}
	dec, err := decoder(o.Encoding)
	if err != nil {
		f.Close()
		return nil, o, err
	}
	br := bufio.NewReaderSize(transform.NewReader(raw, dec), 1<<20)
	head, _ := br.Peek(64 << 10)
	if o.Format == "" {
		o.Format = formatOf(o.Path, head)
	}
	s := &source{close: f.Close}
	switch o.Format {
	case "csv", "tsv":
		if o.Format == "tsv" {
			o.Delimiter = "\t"
		} else if o.Delimiter == "" {
			o.Delimiter = string(guessDelim(head))
		}
		err = s.csv(br, o)
	case "json", "jsonl":
		o.Delimiter = ""
		err = s.json(br, o.Format == "json")
	default:
		err = fmt.Errorf("can't import %q files — CSV, TSV, JSON or JSON lines", o.Format)
	}
	if err != nil {
		f.Close()
		return nil, o, err
	}
	return s, o, nil
}

// detectEncoding: a byte order mark says; else UTF-16 by its zero bytes;
// else UTF-8 when it reads as such, Windows-1252 when it doesn't.
func detectEncoding(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		return "utf-8"
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}):
		return "utf-16le"
	case bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		return "utf-16be"
	}
	if n := min(len(b), 4096); n >= 4 {
		odd, even := 0, 0
		for i := 0; i < n; i++ {
			if b[i] == 0 {
				if i%2 == 1 {
					odd++
				} else {
					even++
				}
			}
		}
		if odd > n/4 {
			return "utf-16le"
		}
		if even > n/4 {
			return "utf-16be"
		}
	}
	if utf8.Valid(b) || (len(b) >= 64<<10 && validCut(b)) {
		return "utf-8"
	}
	return "windows-1252"
}

// validCut: b is UTF-8 but for one character cut at its end (the sample stops mid-file).
func validCut(b []byte) bool {
	for k := 1; k <= 3 && k <= len(b); k++ {
		if !utf8.FullRune(b[len(b)-k:]) && utf8.Valid(b[:len(b)-k]) {
			return true
		}
	}
	return false
}

func decoder(enc string) (*encoding.Decoder, error) {
	switch enc {
	case "utf-8":
		return unicode.UTF8BOM.NewDecoder(), nil // a byte order mark is dropped
	case "utf-16le":
		return unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder(), nil
	case "utf-16be":
		return unicode.UTF16(unicode.BigEndian, unicode.UseBOM).NewDecoder(), nil
	case "windows-1252":
		return charmap.Windows1252.NewDecoder(), nil
	}
	return nil, fmt.Errorf("can't read %q text — utf-8, utf-16le, utf-16be or windows-1252", enc)
}

// formatOf: by the file's extension; a .json file by its first character ([: an array; {: lines).
func formatOf(path string, head []byte) string {
	first := byte(0)
	if t := bytes.TrimLeft(head, " \t\r\n"); len(t) > 0 {
		first = t[0]
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".tsv", ".tab":
		return "tsv"
	case ".jsonl", ".ndjson":
		return "jsonl"
	case ".json":
		if first == '{' {
			return "jsonl"
		}
		return "json"
	}
	return "csv"
}

// guessDelim is the first line's most frequent of , ; tab | (outside quotes).
func guessDelim(head []byte) rune {
	line := head
	if i := bytes.IndexByte(head, '\n'); i >= 0 {
		line = head[:i]
	}
	best, most := ',', 0
	for _, c := range []rune{',', ';', '\t', '|'} {
		q, k := false, 0
		for _, x := range line {
			if x == '"' {
				q = !q
			} else if rune(x) == c && !q {
				k++
			}
		}
		if k > most {
			best, most = c, k
		}
	}
	return best
}

func (s *source) csv(r io.Reader, o ImportOpts) error {
	d := []rune(o.Delimiter)
	if len(d) != 1 || d[0] == '"' || d[0] == '\n' || d[0] == '\r' {
		return errors.New("the delimiter is one character, not a quote or a line break")
	}
	cr := csv.NewReader(r)
	cr.Comma, cr.LazyQuotes, cr.FieldsPerRecord = d[0], true, -1
	first, err := cr.Read()
	if err == io.EOF {
		return errors.New("the file is empty")
	}
	if err != nil {
		return err
	}
	var pending []string
	if o.NoHeader {
		pending = first
		for i := range first {
			s.cols = append(s.cols, fmt.Sprintf("col%d", i+1))
		}
	} else {
		s.cols = headerNames(first)
	}
	s.next = func() ([]any, error) {
		rec := pending
		pending = nil
		if rec == nil {
			var err error
			if rec, err = cr.Read(); err != nil {
				return nil, err
			}
		}
		row := make([]any, len(s.cols)) // a short row's missing cells: NULL; a long one's extra: left out
		for i := range row {
			if i < len(rec) {
				row[i] = rec[i]
			}
		}
		return row, nil
	}
	return nil
}

// headerNames: a header row's names trimmed, the empty ones colN, the same ones name_2…
func headerNames(rec []string) []string {
	out := make([]string, len(rec))
	seen := map[string]bool{}
	for i, n := range rec {
		n = strings.TrimSpace(n)
		if n == "" {
			n = fmt.Sprintf("col%d", i+1)
		}
		base := n
		for k := 2; seen[strings.ToLower(n)]; k++ {
			n = fmt.Sprintf("%s_%d", base, k)
		}
		seen[strings.ToLower(n)] = true
		out[i] = n
	}
	return out
}

type jkv struct {
	k string
	v any
}

// json reads an array of objects (or one per line): the columns are the
// fields of the first thousand, in the order first seen — a field only later
// ones have is left out.
func (s *source) json(r io.Reader, array bool) error {
	dec := json.NewDecoder(r)
	if array {
		t, err := dec.Token()
		if d, ok := t.(json.Delim); err != nil || !ok || d != '[' {
			return errors.New("a JSON file to import is an array of objects: [{…}, {…}]")
		}
	}
	done := false
	read := func() ([]jkv, error) {
		if done {
			return nil, io.EOF
		}
		if !dec.More() {
			done = true
			return nil, io.EOF
		}
		return readObject(dec)
	}
	var buf [][]jkv
	for len(buf) < 1000 {
		o, err := read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		buf = append(buf, o)
	}
	pos := map[string]int{}
	for _, o := range buf {
		for _, e := range o {
			if _, ok := pos[e.k]; !ok {
				pos[e.k] = len(s.cols)
				s.cols = append(s.cols, e.k)
			}
		}
	}
	if len(s.cols) == 0 {
		return errors.New("no objects with fields in the file")
	}
	s.next = func() ([]any, error) {
		var o []jkv
		if len(buf) > 0 {
			o, buf = buf[0], buf[1:]
		} else {
			var err error
			if o, err = read(); err != nil {
				return nil, err
			}
		}
		row := make([]any, len(s.cols)) // a missing field: NULL
		for _, e := range o {
			if i, ok := pos[e.k]; ok {
				row[i] = e.v
			}
		}
		return row, nil
	}
	return nil
}

// readObject reads one object, its fields in order: null → nil, a string as
// it is, a number or a boolean as written, an object or an array as JSON.
func readObject(dec *json.Decoder) ([]jkv, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("each item to import is an object {…}, not %v", t)
	}
	var out []jkv
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, _ := kt.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		out = append(out, jkv{k, jsonCell(raw)})
	}
	if _, err := dec.Token(); err != nil { // }
		return nil, err
	}
	return out, nil
}

func jsonCell(raw json.RawMessage) any {
	switch {
	case string(raw) == "null":
		return nil
	case len(raw) > 0 && raw[0] == '"':
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return s
		}
	case len(raw) > 0 && (raw[0] == '{' || raw[0] == '['):
		var b bytes.Buffer
		if json.Compact(&b, raw) == nil {
			return b.String()
		}
	}
	return string(raw)
}

// The kinds of value a column can look like.
const (
	kInt = 1 << iota
	kDec
	kBool
	kDate
	kTime
)

var (
	intRe = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,17})$`) // no leading zero (007 stays text); fits 64 bits
	decRe = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][-+]?[0-9]+)?$`)
	// stampLayouts: what a timestamp may look like (a fraction is optional in each; a date alone is one too,
	// so a column of dates and dates with a time is a timestamp one).
	stampLayouts = []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02 15:04", "2006-01-02"}
)

// guess narrows a column's kind down as its values are seen (empty ones don't count).
type guess struct {
	can  int
	seen bool
}

func newGuess() guess { return guess{can: kInt | kDec | kBool | kDate | kTime} }

func (g *guess) see(v any) {
	s, ok := v.(string)
	if !ok {
		return
	}
	if s = strings.TrimSpace(s); s == "" {
		return
	}
	g.seen = true
	if g.can&kInt != 0 && !intRe.MatchString(s) {
		g.can &^= kInt
	}
	if g.can&kDec != 0 && !decRe.MatchString(s) {
		g.can &^= kDec
	}
	if g.can&kBool != 0 {
		switch strings.ToLower(s) {
		case "true", "false", "yes", "no":
		default:
			g.can &^= kBool
		}
	}
	if g.can&kDate != 0 {
		if _, err := time.Parse("2006-01-02", s); err != nil {
			g.can &^= kDate
		}
	}
	if g.can&kTime != 0 {
		ok := false
		for _, l := range stampLayouts {
			if _, err := time.Parse(l, s); err == nil {
				ok = true
				break
			}
		}
		if !ok {
			g.can &^= kTime
		}
	}
}

// kind: date, timestamp, int, decimal, bool — the first every value fits — else text.
func (g guess) kind() string {
	switch {
	case !g.seen:
		return "text"
	case g.can&kDate != 0:
		return "date"
	case g.can&kTime != 0:
		return "timestamp"
	case g.can&kInt != 0:
		return "int"
	case g.can&kDec != 0:
		return "decimal"
	case g.can&kBool != 0:
		return "bool"
	}
	return "text"
}
