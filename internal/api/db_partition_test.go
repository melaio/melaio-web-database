// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/dbc"
)

// US-P6.1.4 AC1, AC2, AC3: events has a partition in another schema, one that is
// itself partitioned, a foreign one and a default one; notes_kid only inherits.
func TestDBPartitionsPostgres(t *testing.T) {
	spec := treeSpec(t, dbc.Postgres, "POSTGRES")
	name := fmt.Sprintf("part_%d", time.Now().UnixNano())
	script := func(s string) string { return strings.ReplaceAll(s, "{s}", name) }
	t.Cleanup(func() {
		treeSQL(t, spec, script(`DROP SCHEMA IF EXISTS {s} CASCADE; DROP SCHEMA IF EXISTS {s}_old CASCADE; DROP FOREIGN DATA WRAPPER IF EXISTS {s}_fdw CASCADE`))
	})
	treeSQL(t, spec, script(`CREATE SCHEMA {s};
CREATE SCHEMA {s}_old;
CREATE FOREIGN DATA WRAPPER {s}_fdw;
CREATE SERVER {s}_srv FOREIGN DATA WRAPPER {s}_fdw;
CREATE TABLE {s}.events (id integer, year integer) PARTITION BY RANGE (year);
CREATE INDEX events_id ON {s}.events (id);
CREATE TABLE {s}_old.events_2024 PARTITION OF {s}.events FOR VALUES FROM (2024) TO (2025);
CREATE TABLE {s}.events_2025 PARTITION OF {s}.events FOR VALUES FROM (2025) TO (2026);
CREATE TABLE {s}.events_2026 PARTITION OF {s}.events FOR VALUES FROM (2026) TO (2027) PARTITION BY RANGE (id);
CREATE TABLE {s}.events_2026_a PARTITION OF {s}.events_2026 FOR VALUES FROM (0) TO (1000);
CREATE FOREIGN TABLE {s}.events_2027 PARTITION OF {s}.events FOR VALUES FROM (2027) TO (2028) SERVER {s}_srv;
CREATE TABLE {s}.events_rest PARTITION OF {s}.events DEFAULT;
INSERT INTO {s}.events VALUES (4, 2024), (5, 2025), (6, 2026);
CREATE TABLE {s}.notes (id integer);
CREATE TABLE {s}.notes_kid () INHERITS ({s}.notes)`))

	e, member, c := smokeFixture(t, t.TempDir(), spec.Driver, spec.Host, spec.Port, spec.Database, spec.User, spec.Password, spec.Params)
	call := func(path string, body map[string]any) []byte {
		t.Helper()
		body["connection"] = c
		w := e.request("POST", path, body, member, nil)
		if w.Code != 200 {
			t.Fatalf("%s %v: %d %s", path, body, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}

	for table, want := range map[string]string{
		"events": `[{"name":"events_2024","kind":"partition","schema":"{s}_old","bound":"FOR VALUES FROM (2024) TO (2025)"},` +
			`{"name":"events_2025","kind":"partition","schema":"{s}","bound":"FOR VALUES FROM (2025) TO (2026)"},` +
			`{"name":"events_2026","kind":"partition","schema":"{s}","type":"partitioned","bound":"FOR VALUES FROM (2026) TO (2027)"},` +
			`{"name":"events_2027","kind":"partition","schema":"{s}","type":"foreign","bound":"FOR VALUES FROM (2027) TO (2028)"},` +
			`{"name":"events_rest","kind":"partition","schema":"{s}","bound":"DEFAULT"}]`,
		"events_2026": `[{"name":"events_2026_a","kind":"partition","schema":"{s}","bound":"FOR VALUES FROM (0) TO (1000)"}]`,
		"events_2025": `[]`,
		"notes":       `[]`,
	} {
		got := strings.TrimSpace(string(call("/api/db/objects", map[string]any{"schema": name, "table": table})))
		if got != script(want) {
			t.Errorf("partitions of %s:\n got %s\nwant %s", table, got, script(want))
		}
	}

	for _, x := range []struct{ schema, table, rows string }{
		{name + "_old", "events_2024", "[[4 2024]]"},
		{name, "events_2025", "[[5 2025]]"},
		{name, "events_2026_a", "[[6 2026]]"},
	} {
		var data struct{ Rows [][]any }
		if err := json.Unmarshal(call("/api/db/rows", map[string]any{"schema": x.schema, "table": x.table, "limit": 10}), &data); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(data.Rows); got != x.rows {
			t.Errorf("rows of %s: got %s, want %s", x.table, got, x.rows)
		}
		var info dbc.TableInfo
		if err := json.Unmarshal(call("/api/db/table", map[string]any{"schema": x.schema, "name": x.table}), &info); err != nil {
			t.Fatal(err)
		}
		if len(info.Columns) != 2 || info.Columns[0].Name != "id" || info.Columns[1].Name != "year" || len(info.Indexes) != 1 || info.Indexes[0].Name != x.table+"_id_idx" {
			t.Errorf("structure of %s: columns %v, indexes %v", x.table, info.Columns, info.Indexes)
		}
	}
}
