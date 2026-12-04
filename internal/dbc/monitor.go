package dbc

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Monitor (PostgreSQL): what the server is doing in this database — its
// sessions, the locks held and waited on, the counters behind a dashboard — and
// cancelling or ending a session. Read from the catalogs; nothing here keeps state.

// Session is one client connection to the database. Ms: how long it has been in
// its state. BlockedBy: the sessions it waits for.
type Session struct {
	PID       int64   `json:"pid"`
	User      string  `json:"user"`
	App       string  `json:"app"`
	Client    string  `json:"client"`
	State     string  `json:"state"`
	Wait      string  `json:"wait,omitempty"` // "Lock:relation"
	Ms        int64   `json:"ms"`
	BlockedBy []int64 `json:"blockedBy"`
	Query     string  `json:"query"`
}

// LockRow is one lock a session holds (Granted) or waits for.
type LockRow struct {
	PID       int64   `json:"pid"`
	User      string  `json:"user"`
	Type      string  `json:"type"`
	Mode      string  `json:"mode"`
	Granted   bool    `json:"granted"`
	Relation  string  `json:"relation,omitempty"`
	State     string  `json:"state"`
	Ms        int64   `json:"ms"`
	BlockedBy []int64 `json:"blockedBy"`
	Query     string  `json:"query"`
}

// DashStats is one reading of the database's counters. The counters only grow:
// a rate (transactions a second, cache hit) is the difference of two readings.
type DashStats struct {
	At        int64            `json:"at"` // unix ms
	Size      int64            `json:"size"`
	Conns     int64            `json:"conns"`
	Commits   int64            `json:"commits"`
	Rollbacks int64            `json:"rollbacks"`
	BlksHit   int64            `json:"blksHit"`
	BlksRead  int64            `json:"blksRead"`
	Returned  int64            `json:"returned"`
	Fetched   int64            `json:"fetched"`
	Inserted  int64            `json:"inserted"`
	Updated   int64            `json:"updated"`
	Deleted   int64            `json:"deleted"`
	Deadlocks int64            `json:"deadlocks"`
	TempFiles int64            `json:"tempFiles"`
	TempBytes int64            `json:"tempBytes"`
	Waiting   int64            `json:"waiting"` // sessions waiting on a lock
	States    map[string]int64 `json:"states"`  // sessions by state: active, idle, idle in transaction…
}

// TableSize is a table's total size (with its indexes and TOAST) and estimated rows.
type TableSize struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
	Rows  int64  `json:"rows"`
}

func (d *DB) pgOnly() error {
	if d.driver != Postgres {
		return fmt.Errorf("this view reads PostgreSQL's catalogs — there is none for %s yet", d.driver)
	}
	return nil
}

// pids reads "12,40" (array_to_string of pg_blocking_pids).
func pids(s string) []int64 {
	out := []int64{}
	for _, f := range strings.Split(s, ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(f), 10, 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// Activity lists the database's client sessions, the active ones and the longest in their state first.
func (d *DB) Activity(ctx context.Context) ([]Session, error) {
	if err := d.pgOnly(); err != nil {
		return nil, err
	}
	rows, err := d.maps(ctx, `SELECT pid, COALESCE(usename, '') AS usename, COALESCE(application_name, '') AS app, COALESCE(host(client_addr), '') AS client,
		COALESCE(state, '') AS state, COALESCE(wait_event_type, '') AS wtype, COALESCE(wait_event, '') AS wevent,
		COALESCE(floor(extract(epoch FROM (now() - COALESCE(state_change, query_start, backend_start))) * 1000)::bigint, 0) AS ms,
		array_to_string(pg_blocking_pids(pid), ',') AS blocked, left(COALESCE(query, ''), 500) AS query
		FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid() AND backend_type = 'client backend'
		ORDER BY (state = 'active') DESC NULLS LAST, ms DESC`)
	if err != nil {
		return nil, err
	}
	out := make([]Session, 0, len(rows))
	for _, r := range rows {
		s := Session{PID: num(r["pid"]), User: str(r["usename"]), App: str(r["app"]), Client: str(r["client"]), State: str(r["state"]),
			Ms: num(r["ms"]), BlockedBy: pids(str(r["blocked"])), Query: str(r["query"])}
		if t := str(r["wtype"]); t != "" {
			s.Wait = t + ":" + str(r["wevent"])
		}
		out = append(out, s)
	}
	return out, nil
}

// Locks lists the locks of the database's sessions: the waiting ones first, then the longest held.
func (d *DB) Locks(ctx context.Context) ([]LockRow, error) {
	if err := d.pgOnly(); err != nil {
		return nil, err
	}
	rows, err := d.maps(ctx, `SELECT l.pid, COALESCE(a.usename, '') AS usename, l.locktype, l.mode, l.granted,
		COALESCE(l.relation::regclass::text, '') AS relation, COALESCE(a.state, '') AS state,
		COALESCE(floor(extract(epoch FROM (now() - COALESCE(a.query_start, a.backend_start))) * 1000)::bigint, 0) AS ms,
		array_to_string(pg_blocking_pids(l.pid), ',') AS blocked, left(COALESCE(a.query, ''), 300) AS query
		FROM pg_locks l JOIN pg_stat_activity a ON a.pid = l.pid
		WHERE a.datname = current_database() AND l.pid <> pg_backend_pid()
		ORDER BY l.granted, ms DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	out := make([]LockRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, LockRow{PID: num(r["pid"]), User: str(r["usename"]), Type: str(r["locktype"]), Mode: str(r["mode"]), Granted: num(r["granted"]) == 1,
			Relation: str(r["relation"]), State: str(r["state"]), Ms: num(r["ms"]), BlockedBy: pids(str(r["blocked"])), Query: str(r["query"])})
	}
	return out, nil
}

// Dashboard reads the database's counters once (cheap enough to repeat every few seconds).
func (d *DB) Dashboard(ctx context.Context) (DashStats, error) {
	if err := d.pgOnly(); err != nil {
		return DashStats{}, err
	}
	rows, err := d.maps(ctx, `SELECT pg_database_size(current_database()) AS size, numbackends, xact_commit, xact_rollback, blks_hit, blks_read,
		tup_returned, tup_fetched, tup_inserted, tup_updated, tup_deleted, deadlocks, temp_files, temp_bytes
		FROM pg_stat_database WHERE datname = current_database()`)
	if err != nil {
		return DashStats{}, err
	}
	if len(rows) == 0 {
		return DashStats{}, errors.New("the server has no statistics for this database")
	}
	r := rows[0]
	st := DashStats{At: time.Now().UnixMilli(), Size: num(r["size"]), Conns: num(r["numbackends"]), Commits: num(r["xact_commit"]), Rollbacks: num(r["xact_rollback"]),
		BlksHit: num(r["blks_hit"]), BlksRead: num(r["blks_read"]), Returned: num(r["tup_returned"]), Fetched: num(r["tup_fetched"]), Inserted: num(r["tup_inserted"]),
		Updated: num(r["tup_updated"]), Deleted: num(r["tup_deleted"]), Deadlocks: num(r["deadlocks"]), TempFiles: num(r["temp_files"]), TempBytes: num(r["temp_bytes"]),
		States: map[string]int64{}}
	ss, err := d.maps(ctx, `SELECT COALESCE(state, 'other') AS state, count(*) AS n, count(*) FILTER (WHERE wait_event_type = 'Lock') AS waiting
		FROM pg_stat_activity WHERE datname = current_database() AND backend_type = 'client backend' GROUP BY 1`)
	if err != nil {
		return st, err
	}
	for _, s := range ss {
		st.States[str(s["state"])] = num(s["n"])
		st.Waiting += num(s["waiting"])
	}
	return st, nil
}

// TopTables is the database's biggest tables (n of them), by total size.
func (d *DB) TopTables(ctx context.Context, n int) ([]TableSize, error) {
	if err := d.pgOnly(); err != nil {
		return nil, err
	}
	n = max(1, min(n, 100))
	rows, err := d.maps(ctx, `SELECT n.nspname || '.' || c.relname AS name, pg_total_relation_size(c.oid) AS bytes, GREATEST(c.reltuples, 0)::bigint AS rows
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'm', 'p') AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname !~ '^pg_toast'
		ORDER BY 2 DESC LIMIT `+strconv.Itoa(n))
	if err != nil {
		return nil, err
	}
	out := make([]TableSize, 0, len(rows))
	for _, r := range rows {
		out = append(out, TableSize{Name: str(r["name"]), Bytes: num(r["bytes"]), Rows: num(r["rows"])})
	}
	return out, nil
}

// Terminate cancels the session's running query, or (end) closes the session.
// Only a session of this database, and never the connection doing it.
func (d *DB) Terminate(ctx context.Context, pid int64, end bool) error {
	if err := d.pgOnly(); err != nil {
		return err
	}
	fn := "pg_cancel_backend"
	if end {
		fn = "pg_terminate_backend"
	}
	rows, err := d.maps(ctx, "SELECT "+fn+"(pid) AS ok FROM pg_stat_activity WHERE pid = $1 AND datname = current_database() AND pid <> pg_backend_pid()", pid)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return errors.New("that session isn't in this database any more")
	}
	if num(rows[0]["ok"]) != 1 {
		return errors.New("PostgreSQL refused — the role may not signal that session")
	}
	return nil
}
