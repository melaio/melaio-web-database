package dbc

import (
	"context"
	"errors"
	"fmt"
)

// Monitor (ClickHouse): what the server is doing for one database — the queries
// running in it, its mutations (the grid's edits are some), the background
// merges of its parts, its tables' storage (rows, bytes on disk, compression,
// parts) — and killing a query or a mutation. Read from the system tables;
// nothing here keeps state.

// CHQuery is a query running in the database. TotalRows: the rows it expects to
// read (0 when unknown), so ReadRows/TotalRows is its progress.
type CHQuery struct {
	ID          string `json:"id"`
	User        string `json:"user"`
	Client      string `json:"client"`
	Ms          int64  `json:"ms"`
	ReadRows    int64  `json:"readRows"`
	ReadBytes   int64  `json:"readBytes"`
	TotalRows   int64  `json:"totalRows"`
	WrittenRows int64  `json:"writtenRows"`
	Memory      int64  `json:"memory"`
	Query       string `json:"query"`
}

// CHMutation is an ALTER … UPDATE / DELETE rewriting a table's parts. Fail: the
// last error of one still running — ClickHouse retries it, and later
// mutations of the table wait for it.
type CHMutation struct {
	Table     string `json:"table"`
	ID        string `json:"id"`
	Command   string `json:"command"`
	Created   string `json:"created"`
	PartsToDo int64  `json:"partsToDo"`
	Done      bool   `json:"done"`
	Fail      string `json:"fail,omitempty"`
	FailAt    string `json:"failAt,omitempty"`
}

// CHMerge is a background merge of parts (Mutation: a mutation rewriting one).
type CHMerge struct {
	Table    string `json:"table"`
	Ms       int64  `json:"ms"`
	Progress int64  `json:"progress"` // %
	Parts    int64  `json:"parts"`
	Rows     int64  `json:"rows"`
	Bytes    int64  `json:"bytes"`
	Memory   int64  `json:"memory"`
	Mutation bool   `json:"mutation"`
	Result   string `json:"result"`
}

// CHTableStorage is a table's active parts summed up. MaxParts: the most parts
// in one partition — inserts slow down, then fail, when it grows too high.
type CHTableStorage struct {
	Name         string `json:"name"`
	Engine       string `json:"engine"`
	Rows         int64  `json:"rows"`
	Bytes        int64  `json:"bytes"`
	Compressed   int64  `json:"compressed"`
	Uncompressed int64  `json:"uncompressed"`
	Parts        int64  `json:"parts"`
	Partitions   int64  `json:"partitions"`
	MaxParts     int64  `json:"maxParts"`
	Changed      string `json:"changed,omitempty"`
}

func (d *DB) chOnly() error {
	if d.driver != ClickHouse {
		return fmt.Errorf("this view reads ClickHouse's system tables — there are none for %s", d.driver)
	}
	return nil
}

// CHMonitor reads one view of the database's activity: "queries", "mutations", "merges" or "storage".
func (d *DB) CHMonitor(ctx context.Context, database, view string) (any, error) {
	if err := d.chOnly(); err != nil {
		return nil, err
	}
	if database == "" {
		return nil, errors.New("pick the database to watch")
	}
	switch view {
	case "queries":
		return d.chQueries(ctx, database)
	case "mutations":
		return d.chMutations(ctx, database)
	case "merges":
		return d.chMerges(ctx, database)
	case "storage":
		return d.chStorage(ctx, database)
	}
	return nil, fmt.Errorf("unknown monitor view %q", view)
}

// chQueries: the queries of the connection's own ClickHouse user that run in
// the database, or read its tables from another one (US-P2.2.1); another
// user's stay theirs, to see and to kill. system.processes names no tables: a
// query counts when its text names the database before a table (db.t, `db`.t).
func (d *DB) chQueries(ctx context.Context, database string) ([]CHQuery, error) {
	rows, err := d.maps(ctx, `SELECT query_id, user, toString(address) AS client, toInt64(elapsed * 1000) AS ms,
		read_rows, read_bytes, total_rows_approx AS total, written_rows, memory_usage AS mem, substring(query, 1, 500) AS query
		FROM system.processes
		WHERE user = currentUser() AND query_id != queryID()
			AND (current_database = ? OR multiSearchAny(query, [concat(?, '.'), concat(char(96), ?, char(96), '.'), concat(char(34), ?, char(34), '.')]))
		ORDER BY elapsed DESC`, database, database, database, database)
	if err != nil {
		return nil, err
	}
	out := make([]CHQuery, 0, len(rows))
	for _, r := range rows {
		out = append(out, CHQuery{ID: str(r["query_id"]), User: str(r["user"]), Client: str(r["client"]), Ms: num(r["ms"]),
			ReadRows: num(r["read_rows"]), ReadBytes: num(r["read_bytes"]), TotalRows: num(r["total"]), WrittenRows: num(r["written_rows"]),
			Memory: num(r["mem"]), Query: str(r["query"])})
	}
	return out, nil
}

// chMutations: those still running, and those done in the last day.
func (d *DB) chMutations(ctx context.Context, database string) ([]CHMutation, error) {
	rows, err := d.maps(ctx, `SELECT table, mutation_id AS id, command, toString(create_time) AS created, parts_to_do, is_done,
		latest_fail_reason AS fail, if(latest_fail_time > toDateTime(0), toString(latest_fail_time), '') AS fail_at
		FROM system.mutations WHERE database = ? AND (NOT is_done OR create_time > now() - INTERVAL 1 DAY)
		ORDER BY is_done, create_time DESC LIMIT 200`, database)
	if err != nil {
		return nil, err
	}
	out := make([]CHMutation, 0, len(rows))
	for _, r := range rows {
		m := CHMutation{Table: str(r["table"]), ID: str(r["id"]), Command: str(r["command"]), Created: str(r["created"]),
			PartsToDo: num(r["parts_to_do"]), Done: truthy(r["is_done"]), Fail: str(r["fail"])}
		if m.Fail != "" {
			m.FailAt = str(r["fail_at"])
		}
		out = append(out, m)
	}
	return out, nil
}

func (d *DB) chMerges(ctx context.Context, database string) ([]CHMerge, error) {
	rows, err := d.maps(ctx, `SELECT table, toInt64(elapsed * 1000) AS ms, toInt64(least(progress, 1) * 100) AS pct, num_parts AS parts,
		rows_read AS rows, total_size_bytes_compressed AS bytes, memory_usage AS mem, is_mutation AS mutation, result_part_name AS result
		FROM system.merges WHERE database = ? ORDER BY elapsed DESC`, database)
	if err != nil {
		return nil, err
	}
	out := make([]CHMerge, 0, len(rows))
	for _, r := range rows {
		out = append(out, CHMerge{Table: str(r["table"]), Ms: num(r["ms"]), Progress: num(r["pct"]), Parts: num(r["parts"]), Rows: num(r["rows"]),
			Bytes: num(r["bytes"]), Memory: num(r["mem"]), Mutation: truthy(r["mutation"]), Result: str(r["result"])})
	}
	return out, nil
}

// chStorage: every table of the database (views left out), the biggest on disk
// first. A table without parts (Memory, Log…) has the rows system.tables counts.
func (d *DB) chStorage(ctx context.Context, database string) ([]CHTableStorage, error) {
	rows, err := d.maps(ctx, `SELECT t.name AS name, t.engine AS engine, p.parts AS parts,
		if(p.parts > 0, p.rows, ifNull(t.total_rows, 0)) AS rows, if(p.parts > 0, p.bytes, ifNull(t.total_bytes, 0)) AS bytes,
		p.comp AS comp, p.uncomp AS uncomp, p.partitions AS partitions, m.maxp AS maxp, if(p.parts > 0, toString(p.changed), '') AS changed
		FROM system.tables AS t
		LEFT JOIN (
			SELECT table, sum(rows) AS rows, sum(bytes_on_disk) AS bytes, sum(data_compressed_bytes) AS comp, sum(data_uncompressed_bytes) AS uncomp,
				count() AS parts, uniqExact(partition_id) AS partitions, max(modification_time) AS changed
			FROM system.parts WHERE database = ? AND active GROUP BY table
		) AS p ON p.table = t.name
		LEFT JOIN (
			SELECT table, max(n) AS maxp FROM (
				SELECT table, partition_id, count() AS n FROM system.parts WHERE database = ? AND active GROUP BY table, partition_id
			) GROUP BY table
		) AS m ON m.table = t.name
		WHERE t.database = ? AND NOT t.is_temporary AND t.engine NOT LIKE '%View'
		ORDER BY bytes DESC, name`, database, database, database)
	if err != nil {
		return nil, err
	}
	out := make([]CHTableStorage, 0, len(rows))
	for _, r := range rows {
		out = append(out, CHTableStorage{Name: str(r["name"]), Engine: str(r["engine"]), Rows: num(r["rows"]), Bytes: num(r["bytes"]),
			Compressed: num(r["comp"]), Uncompressed: num(r["uncomp"]), Parts: num(r["parts"]), Partitions: num(r["partitions"]),
			MaxParts: num(r["maxp"]), Changed: str(r["changed"])})
	}
	return out, nil
}

// CHKill kills a query running in the database (kind "query", id its query_id)
// or one of its mutations (kind "mutation", id its mutation_id). A query is
// only the connection's own ClickHouse user's to kill: another user's is left
// running (US-P2.2.1).
func (d *DB) CHKill(ctx context.Context, database, kind, id string) error {
	if err := d.chOnly(); err != nil {
		return err
	}
	if database == "" || id == "" {
		return errors.New("name the database and the query or mutation to kill")
	}
	var q, gone string
	switch kind {
	case "query":
		q = "KILL QUERY WHERE query_id = " + chLit(id, "") + " AND user = currentUser() ASYNC"
		gone = "that query isn't running any more, or it isn't this connection's ClickHouse user's"
	case "mutation":
		q = "KILL MUTATION WHERE database = " + chLit(database, "") + " AND mutation_id = " + chLit(id, "")
		gone = "that mutation isn't there any more"
	default:
		return fmt.Errorf("unknown kill %q", kind)
	}
	rows, err := d.maps(ctx, q)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return errors.New(gone)
	}
	if str(rows[0]["kill_status"]) == "cant_cancel" {
		return errors.New("ClickHouse can't cancel it at this stage")
	}
	return nil
}
