package brokerc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ksqlDB (US-P111.7.1/AC3, SCR-KAFKA-KSQLDB): an editor's statements run on
// the connection's ksqlDB (ksql.*). A SELECT or a PRINT streams its rows — a
// push query until it is stopped — into a Tail the app polls like a live
// tail; every other statement runs on /ksql and answers what ksqlDB says.

// ErrNoKsql is a ksqlDB call on a connection that names none.
var ErrNoKsql = errors.New("this connection names no ksqlDB: add its URL in the connection's ksqlDB section")

// KsqlReq is statements to run and the properties they run with
// (auto.offset.reset=earliest…).
type KsqlReq struct {
	SQL        string            `json:"sql"`
	Properties map[string]string `json:"properties,omitempty"`
}

// KsqlResult is ksqlDB's answer to one statement run on /ksql: a command's
// status message, or a list (streams, tables, queries, topics…) as a table,
// and the whole answer as indented JSON.
type KsqlResult struct {
	Type      string   `json:"type"` // the answer's @type: currentStatus, streams, sourceDescription…
	Statement string   `json:"statement,omitempty"`
	Message   string   `json:"message,omitempty"`
	List      string   `json:"list,omitempty"` // the field the table comes from
	Columns   []string `json:"columns,omitempty"`
	Rows      [][]any  `json:"rows,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
	JSON      string   `json:"json"`
}

// KsqlLists is the streams, tables and running queries (AC3). Configured is
// false when the connection names no ksqlDB.
type KsqlLists struct {
	Configured bool         `json:"configured"`
	URL        string       `json:"url,omitempty"`
	Streams    []KsqlSource `json:"streams"`
	Tables     []KsqlSource `json:"tables"`
	Queries    []KsqlQuery  `json:"queries"`
}

// KsqlSource is a stream or a table.
type KsqlSource struct {
	Name        string `json:"name"`
	Topic       string `json:"topic"`
	KeyFormat   string `json:"keyFormat,omitempty"`
	ValueFormat string `json:"valueFormat,omitempty"`
	Windowed    bool   `json:"isWindowed,omitempty"`
}

// KsqlQuery is a query ksqlDB runs.
type KsqlQuery struct {
	ID    string   `json:"id"`
	Type  string   `json:"queryType,omitempty"` // PERSISTENT, PUSH…
	State string   `json:"state,omitempty"`
	SQL   string   `json:"queryString"`
	Sinks []string `json:"sinks,omitempty"`
}

// KsqlStarted is a streaming statement started: the tail the app polls (set
// by the app once it keeps it), the query's id and columns. Print: each
// message is a line of PRINT's text, not a row (a JSON array).
type KsqlStarted struct {
	Tail    string   `json:"tail"`
	QueryID string   `json:"queryId,omitempty"`
	Columns []string `json:"columns,omitempty"`
	Types   []string `json:"types,omitempty"`
	Print   bool     `json:"print,omitempty"`
}

// ksqlStatements is sql's statements: split at the semicolons outside quotes
// and comments, the comments gone, each trimmed, empty ones dropped.
func ksqlStatements(sql string) []string {
	var out []string
	var cur strings.Builder
	push := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			out = append(out, s)
		}
		cur.Reset()
	}
	for i := 0; i < len(sql); i++ {
		c := sql[i]
		switch {
		case c == '\'' || c == '"' || c == '`':
			j := i + 1
			for j < len(sql) && sql[j] != c {
				j++
			}
			if j >= len(sql) {
				j = len(sql) - 1
			}
			cur.WriteString(sql[i : j+1]) // '' in a string: two quotes in a row, the same text
			i = j
		case c == '-' && i+1 < len(sql) && sql[i+1] == '-':
			for i < len(sql) && sql[i] != '\n' {
				i++
			}
			cur.WriteByte('\n')
		case c == '/' && i+1 < len(sql) && sql[i+1] == '*':
			end := strings.Index(sql[i+2:], "*/")
			if end < 0 {
				i = len(sql)
			} else {
				i += end + 3
			}
			cur.WriteByte(' ')
		case c == ';':
			push()
		default:
			cur.WriteByte(c)
		}
	}
	push()
	return out
}

var ksqlWord = regexp.MustCompile(`^[A-Za-z_]+`)

// ksqlVerb is a statement's first word, upper case.
func ksqlVerb(stmt string) string { return strings.ToUpper(ksqlWord.FindString(stmt)) }

var ksqlReads = map[string]bool{"SELECT": true, "SHOW": true, "DESCRIBE": true, "LIST": true, "PRINT": true}

// KsqlReadOnly reports whether every statement of sql only reads — SELECT,
// SHOW, DESCRIBE, LIST, PRINT: on the web they need Query, any other DDL
// (AC6). It errs on the safe side: every piece between two semicolons must
// read too, so a ; in a quote or a comment can't hide another statement
// (such a SELECT needs DDL). No statement: false.
func KsqlReadOnly(sql string) bool {
	stmts := ksqlStatements(sql)
	for _, st := range stmts {
		if !ksqlReads[ksqlVerb(st)] {
			return false
		}
	}
	for _, piece := range strings.Split(sql, ";") {
		for _, st := range ksqlStatements(piece) {
			if !ksqlReads[ksqlVerb(st)] {
				return false
			}
		}
	}
	return len(stmts) > 0
}

// KsqlStreams reports whether sql is one SELECT or PRINT: it streams its
// rows (KsqlStream), it doesn't run on /ksql.
func KsqlStreams(sql string) bool {
	stmts := ksqlStatements(sql)
	return len(stmts) == 1 && (ksqlVerb(stmts[0]) == "SELECT" || ksqlVerb(stmts[0]) == "PRINT")
}

// ksqlBody is what /ksql and /query take: the statements as they were split
// (what was judged is what runs).
func ksqlBody(stmts []string, props map[string]string) map[string]any {
	if props == nil {
		props = map[string]string{}
	}
	return map[string]any{"ksql": strings.Join(stmts, ";\n") + ";", "streamsProperties": props}
}

// KsqlRun runs statements on /ksql (AC3): each one's answer, or ksqlDB's
// own error.
func KsqlRun(ctx context.Context, s Spec, req KsqlReq) ([]KsqlResult, error) {
	stmts := ksqlStatements(req.SQL)
	if len(stmts) == 0 {
		return nil, errors.New("write a statement to run")
	}
	if KsqlStreams(req.SQL) {
		return nil, errors.New("a SELECT or a PRINT streams its rows: run it on its own as a query")
	}
	sv, err := needService(s, KsqlDB, ErrNoKsql)
	if err != nil {
		return nil, err
	}
	var raw []json.RawMessage
	if err := sv.call(ctx, http.MethodPost, "/ksql", ksqlBody(stmts, req.Properties), &raw); err != nil {
		return nil, err
	}
	out := make([]KsqlResult, len(raw))
	for i, r := range raw {
		out[i] = ksqlResult(r)
	}
	return out, nil
}

func ksqlResult(raw json.RawMessage) KsqlResult {
	var m map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	_ = d.Decode(&m)
	r := KsqlResult{Type: str(m["@type"]), Statement: str(m["statementText"])}
	if cs, ok := m["commandStatus"].(map[string]any); ok {
		r.Message = str(cs["message"])
	}
	if ws, ok := m["warnings"].([]any); ok {
		for _, w := range ws {
			if wm, ok := w.(map[string]any); ok && str(wm["message"]) != "" {
				r.Warnings = append(r.Warnings, str(wm["message"]))
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		list, ok := m[k].([]any)
		if !ok || k == "warnings" || !objects(list) || (len(list) == 0 && k != r.Type) {
			continue
		}
		r.List = k
		r.Columns, r.Rows = tabulate(list)
		break
	}
	var b bytes.Buffer
	if json.Indent(&b, raw, "", "  ") == nil {
		r.JSON = b.String()
	} else {
		r.JSON = string(raw)
	}
	return r
}

func objects(list []any) bool {
	for _, x := range list {
		if _, ok := x.(map[string]any); !ok {
			return false
		}
	}
	return true
}

// tabulate is a list of objects as columns (name and id first, then the
// others by name) and rows; a value that is an object or a list is its JSON.
func tabulate(list []any) ([]string, [][]any) {
	seen := map[string]bool{}
	var cols []string
	for _, x := range list {
		for k := range x.(map[string]any) {
			if !seen[k] {
				seen[k] = true
				cols = append(cols, k)
			}
		}
	}
	rank := func(k string) int {
		switch k {
		case "name":
			return 0
		case "id":
			return 1
		}
		return 2
	}
	slices.SortFunc(cols, func(a, b string) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	rows := make([][]any, len(list))
	for i, x := range list {
		m := x.(map[string]any)
		row := make([]any, len(cols))
		for j, c := range cols {
			switch v := m[c].(type) {
			case map[string]any, []any:
				b, _ := json.Marshal(v)
				row[j] = string(b)
			default:
				row[j] = v
			}
		}
		rows[i] = row
	}
	return cols, rows
}

// KsqlInfo is the streams, tables and running queries (AC3); with no ksqlDB
// named, Configured is false and nothing is an error.
func KsqlInfo(ctx context.Context, s Spec) (KsqlLists, error) {
	out := KsqlLists{Streams: []KsqlSource{}, Tables: []KsqlSource{}, Queries: []KsqlQuery{}}
	sv, ok, err := serviceOf(s, KsqlDB)
	if err != nil || !ok {
		return out, err
	}
	var raw []struct {
		Type    string       `json:"@type"`
		Streams []KsqlSource `json:"streams"`
		Tables  []KsqlSource `json:"tables"`
		Queries []KsqlQuery  `json:"queries"`
	}
	if err := sv.call(ctx, http.MethodPost, "/ksql", ksqlBody([]string{"SHOW STREAMS", "SHOW TABLES", "SHOW QUERIES"}, nil), &raw); err != nil {
		return KsqlLists{}, err
	}
	out.Configured, out.URL = true, sv.URL
	for _, e := range raw {
		out.Streams = append(out.Streams, e.Streams...)
		out.Tables = append(out.Tables, e.Tables...)
		out.Queries = append(out.Queries, e.Queries...)
	}
	byName := func(a, b KsqlSource) int { return strings.Compare(a.Name, b.Name) }
	slices.SortFunc(out.Streams, byName)
	slices.SortFunc(out.Tables, byName)
	slices.SortFunc(out.Queries, func(a, b KsqlQuery) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

var ksqlQueryID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// KsqlTerminate ends a running query (AC3).
func KsqlTerminate(ctx context.Context, s Spec, query string) error {
	if !ksqlQueryID.MatchString(query) {
		return fmt.Errorf("%q isn't a query id", query)
	}
	sv, err := needService(s, KsqlDB, ErrNoKsql)
	if err != nil {
		return err
	}
	return sv.call(ctx, http.MethodPost, "/ksql", ksqlBody([]string{"TERMINATE " + query}, nil), nil)
}

// KsqlStream starts a SELECT (on /query-stream) or a PRINT (on /query). Its
// rows come into the Tail as they arrive — each a message whose value is the
// row as a JSON array (PRINT: a line of text) — until it ends or is closed:
// Close is Stop, the stream closes and ksqlDB ends the query (AC3).
// serviceTimeout bounds the wait for the query to start, not its rows.
func KsqlStream(ctx context.Context, s Spec, req KsqlReq) (*Tail, KsqlStarted, error) {
	stmts := ksqlStatements(req.SQL)
	if !KsqlStreams(req.SQL) || !KsqlReadOnly(req.SQL) {
		return nil, KsqlStarted{}, errors.New("only one SELECT or PRINT streams its rows: run any other statement with Run")
	}
	sv, err := needService(s, KsqlDB, ErrNoKsql)
	if err != nil {
		return nil, KsqlStarted{}, err
	}
	lctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	head := KsqlStarted{Print: ksqlVerb(stmts[0]) == "PRINT"}
	var res *http.Response
	var done func()
	if head.Print {
		res, done, err = sv.stream(lctx, http.MethodPost, "/query", ksqlBody(stmts, req.Properties), "application/vnd.ksql.v1+json")
	} else {
		props := req.Properties
		if props == nil {
			props = map[string]string{}
		}
		res, done, err = sv.stream(lctx, http.MethodPost, "/query-stream", map[string]any{"sql": stmts[0] + ";", "properties": props}, "application/vnd.ksqlapi.delimited.v1")
	}
	if err != nil {
		cancel()
		return nil, KsqlStarted{}, err
	}
	stop := func() { done(); cancel() }
	rd := bufio.NewReaderSize(res.Body, 64<<10)
	if !head.Print {
		// The first line names the query and its columns, once it runs.
		timer := time.AfterFunc(serviceTimeout, stop)
		line, err := ksqlLine(rd)
		late := !timer.Stop()
		if err == nil {
			err = ksqlError(line)
		}
		var h struct {
			QueryID string   `json:"queryId"`
			Columns []string `json:"columnNames"`
			Types   []string `json:"columnTypes"`
		}
		if err == nil && !late {
			err = json.Unmarshal(line, &h)
		}
		if late {
			stop()
			return nil, KsqlStarted{}, sv.silent()
		}
		if err != nil {
			stop()
			return nil, KsqlStarted{}, fmt.Errorf("%s: %w", sv.what(), err)
		}
		head.QueryID, head.Columns, head.Types = h.QueryID, h.Columns, h.Types
	}
	t := &Tail{stop: stop, began: time.Now()}
	go func() {
		defer stop()
		for {
			line, err := ksqlLine(rd)
			if len(line) > 0 {
				if e := ksqlError(line); e != nil {
					t.end(fmt.Errorf("%s: %w", sv.what(), e))
					return
				}
				if head.Print || line[0] == '[' {
					t.add(ksqlRow(head.QueryID, line))
				}
			}
			if err != nil {
				if err == io.EOF || lctx.Err() != nil {
					t.end(nil)
				} else {
					t.end(fmt.Errorf("%s: %w", sv.what(), err))
				}
				return
			}
		}
	}()
	return t, head, nil
}

func ksqlLine(rd *bufio.Reader) ([]byte, error) {
	line, err := rd.ReadBytes('\n')
	return bytes.TrimSpace(line), err
}

// ksqlError is the error a line of a stream says, when it is one.
func ksqlError(line []byte) error {
	if len(line) == 0 || line[0] != '{' {
		return nil
	}
	var e struct {
		Type    string `json:"@type"`
		Code    int    `json:"error_code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil || e.Message == "" || (e.Code == 0 && !strings.Contains(e.Type, "error")) {
		return nil
	}
	return errors.New(e.Message)
}

func ksqlRow(query string, line []byte) Message {
	text, bin, cut := value(line)
	return Message{At: time.Now().UnixMilli(), Topic: query, Value: text, ValueBin: bin, Size: len(line), Cut: cut}
}
