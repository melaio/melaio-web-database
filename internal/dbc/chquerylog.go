package dbc

import (
	"context"
	"errors"
	"fmt"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// History (ClickHouse, spec P2 FR-P2.3): what ran in a database, read from
// system.query_log, query by query, or the queries alike but for their
// literals summed up by normalized_query_hash (Top queries). Only the first
// query of each (is_initial_query) once it ended (no QueryStart rows), and only
// the connection's own ClickHouse user's: another user's queries stay theirs.

const (
	chLogHours    = 24     // how far back History reads unless asked
	chLogMaxHours = 7 * 24 // and at most
	chLogRows     = 500    // History's rows at most, the latest first
	chTopRows     = 100    // Top queries' rows at most
	chLogText     = 4000   // a query's text kept, in characters
)

// CHLogReq is what History reads. Comment: only the queries with this
// log_comment ("" = all of the user's); the API sets it, never the client.
type CHLogReq struct {
	Database string `json:"database"`
	View     string `json:"view"`   // "history" (default) or "top"
	Hours    int    `json:"hours"`  // how far back: 24 by default, 168 (7 days) at most
	Errors   bool   `json:"errors"` // only those that failed
	Sort     string `json:"sort"`   // top: "time" (default), "memory", "errors" or "count"
	Comment  string `json:"-"`
}

// CHLogEntry is one query that ran. Cut: its text is longer than what is kept.
// Indexes: the data skipping indexes it used.
type CHLogEntry struct {
	At          string   `json:"at"`
	ID          string   `json:"id"`
	Kind        string   `json:"kind"` // query_kind: Select, Insert…
	DB          string   `json:"db"`   // the database it ran in
	Ms          int64    `json:"ms"`
	ReadRows    int64    `json:"readRows"`
	ReadBytes   int64    `json:"readBytes"`
	ResultRows  int64    `json:"resultRows"`
	WrittenRows int64    `json:"writtenRows"`
	Memory      int64    `json:"memory"`
	Error       string   `json:"error,omitempty"`
	Query       string   `json:"query"`
	Cut         bool     `json:"cut,omitempty"`
	Comment     string   `json:"comment,omitempty"`
	Indexes     []string `json:"indexes,omitempty"`
	Hash        string   `json:"hash"`
}

// CHTopQuery is the queries alike but for their literals, summed up.
type CHTopQuery struct {
	Hash       string `json:"hash"`
	Query      string `json:"query"` // one of them
	Count      int64  `json:"count"`
	TotalMs    int64  `json:"totalMs"`
	AvgMs      int64  `json:"avgMs"`
	MaxMs      int64  `json:"maxMs"`
	PeakMemory int64  `json:"peakMemory"`
	ReadRows   int64  `json:"readRows"`
	Errors     int64  `json:"errors"`
	Last       string `json:"last"`
}

// CHQueryLog reads History: []CHLogEntry, or []CHTopQuery for the view "top".
func (d *DB) CHQueryLog(ctx context.Context, q CHLogReq) (any, error) {
	if err := d.chOnly(); err != nil {
		return nil, err
	}
	if q.Database == "" {
		return nil, errors.New("pick the database whose history to read")
	}
	where, args := chLogWhere(q)
	var out any
	var err error
	switch q.View {
	case "", "history":
		out, err = d.chHistory(ctx, where, args)
	case "top":
		order, oerr := chTopOrder(q.Sort)
		if oerr != nil {
			return nil, oerr
		}
		out, err = d.chTop(ctx, where, args, order)
	default:
		return nil, fmt.Errorf("unknown history view %q", q.View)
	}
	if err != nil {
		return nil, chLogErr(err)
	}
	return out, nil
}

// chLogHoursOf is how far back to read: 24 hours unless asked, 7 days at most.
func chLogHoursOf(h int) int {
	if h <= 0 {
		return chLogHours
	}
	return min(h, chLogMaxHours)
}

// chLogWhere picks the rows of system.query_log History shows.
func chLogWhere(q CHLogReq) (string, []any) {
	h := chLogHoursOf(q.Hours)
	w := `event_date >= toDate(now() - toIntervalHour(?)) AND event_time >= now() - toIntervalHour(?)
		AND is_initial_query = 1 AND type != 'QueryStart' AND user = currentUser()
		AND (current_database = ? OR has(databases, ?))`
	args := []any{h, h, q.Database, q.Database}
	if q.Errors {
		w += ` AND exception_code != 0`
	}
	if q.Comment != "" {
		w += ` AND log_comment = ?`
		args = append(args, q.Comment)
	}
	return w, args
}

// chTopOrder is the column Top queries are ranked by.
func chTopOrder(sort string) (string, error) {
	switch sort {
	case "", "time":
		return "total_ms", nil
	case "memory":
		return "peak_mem", nil
	case "errors":
		return "errors", nil
	case "count":
		return "n", nil
	}
	return "", fmt.Errorf("unknown ranking %q: time, memory, errors or count", sort)
}

func (d *DB) chHistory(ctx context.Context, where string, args []any) ([]CHLogEntry, error) {
	rows, err := d.maps(ctx, fmt.Sprintf(`SELECT toString(event_time) AS at, query_id, toString(query_kind) AS kind, current_database AS db,
		query_duration_ms AS ms, read_rows, read_bytes, result_rows, written_rows, memory_usage AS mem,
		substringUTF8(exception, 1, 2000) AS error, substringUTF8(query, 1, %d) AS query, lengthUTF8(query) > %d AS cut,
		log_comment, used_data_skipping_indices AS indexes, toString(normalized_query_hash) AS hash
		FROM system.query_log WHERE %s ORDER BY event_time DESC LIMIT %d`, chLogText, chLogText, where, chLogRows), args...)
	if err != nil {
		return nil, err
	}
	out := make([]CHLogEntry, 0, len(rows))
	for _, r := range rows {
		out = append(out, CHLogEntry{At: str(r["at"]), ID: str(r["query_id"]), Kind: str(r["kind"]), DB: str(r["db"]), Ms: num(r["ms"]),
			ReadRows: num(r["read_rows"]), ReadBytes: num(r["read_bytes"]), ResultRows: num(r["result_rows"]), WrittenRows: num(r["written_rows"]),
			Memory: num(r["mem"]), Error: str(r["error"]), Query: str(r["query"]), Cut: truthy(r["cut"]), Comment: str(r["log_comment"]),
			Indexes: strList(r["indexes"]), Hash: str(r["hash"])})
	}
	return out, nil
}

func (d *DB) chTop(ctx context.Context, where string, args []any, order string) ([]CHTopQuery, error) {
	rows, err := d.maps(ctx, fmt.Sprintf(`SELECT toString(normalized_query_hash) AS hash, substringUTF8(any(query), 1, %d) AS query, count() AS n,
		sum(query_duration_ms) AS total_ms, toUInt64(avg(query_duration_ms)) AS avg_ms, max(query_duration_ms) AS max_ms,
		max(memory_usage) AS peak_mem, sum(read_rows) AS read_rows, countIf(exception_code != 0) AS errors, toString(max(event_time)) AS last
		FROM system.query_log WHERE %s GROUP BY normalized_query_hash ORDER BY %s DESC, total_ms DESC LIMIT %d`, chLogText, where, order, chTopRows), args...)
	if err != nil {
		return nil, err
	}
	out := make([]CHTopQuery, 0, len(rows))
	for _, r := range rows {
		out = append(out, CHTopQuery{Hash: str(r["hash"]), Query: str(r["query"]), Count: num(r["n"]), TotalMs: num(r["total_ms"]),
			AvgMs: num(r["avg_ms"]), MaxMs: num(r["max_ms"]), PeakMemory: num(r["peak_mem"]), ReadRows: num(r["read_rows"]),
			Errors: num(r["errors"]), Last: str(r["last"])})
	}
	return out, nil
}

// chLogErr says what to do when ClickHouse won't give its query_log
// (US-P2.3.1 AC4) instead of a bare error code.
func chLogErr(err error) error {
	var ex *clickhouse.Exception
	if errors.As(err, &ex) {
		switch ex.Code {
		case 497: // ACCESS_DENIED
			return errors.New("the ClickHouse user of this connection can't read system.query_log: grant it SELECT ON system.query_log to see the history")
		case 60: // UNKNOWN_TABLE
			return errors.New("this ClickHouse server keeps no system.query_log (query_log is off in its config)")
		}
	}
	return err
}

// strList reads an Array(String) column.
func strList(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, s := range x {
			out = append(out, str(s))
		}
		return out
	}
	return nil
}
