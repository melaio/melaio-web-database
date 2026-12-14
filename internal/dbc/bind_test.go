// SPDX-License-Identifier: Apache-2.0

package dbc

import (
	"reflect"
	"strings"
	"testing"
)

// US-P3.3.2 AC2: a dashboard's filter values are bound by the engine, never
// written into the SQL; strings, comments, casts and ClickHouse's own
// {name:Type} are left alone.
func TestBindMakesParametersTheEngines(t *testing.T) {
	vals := map[string]string{"from": "2026-12-01 00:00:00", "who": "o'brien' OR '1'='1"}
	sql := "SELECT * FROM t WHERE ts >= :from AND name = :who AND ts::date < :from -- :nope\n AND note = ':not' /* :no */"

	pg, err := Bind(sql, Postgres, vals)
	if err != nil {
		t.Fatal(err)
	}
	if want := "SELECT * FROM t WHERE ts >= $1 AND name = $2 AND ts::date < $1 -- :nope\n AND note = ':not' /* :no */"; pg.SQL != want {
		t.Fatalf("postgres SQL:\n got %q\nwant %q", pg.SQL, want)
	}
	if !reflect.DeepEqual(pg.Args, []any{vals["from"], vals["who"]}) || !reflect.DeepEqual(pg.Used, []string{"from", "who"}) {
		t.Fatalf("postgres args %v used %v", pg.Args, pg.Used)
	}
	if strings.Contains(pg.SQL, "brien") {
		t.Fatalf("AC2 the value went into the SQL: %q", pg.SQL)
	}

	my, err := Bind(sql, MySQL, vals)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(my.SQL, "?") != 3 || !reflect.DeepEqual(my.Args, []any{vals["from"], vals["who"], vals["from"]}) {
		t.Fatalf("mysql: %q %v", my.SQL, my.Args)
	}

	ch, err := Bind("SELECT {x:UInt8}, count() FROM t WHERE ts >= :from", ClickHouse, vals)
	if err != nil {
		t.Fatal(err)
	}
	if ch.SQL != "SELECT {x:UInt8}, count() FROM t WHERE ts >= {from:String}" || ch.Named["from"] != vals["from"] || len(ch.Args) != 0 {
		t.Fatalf("clickhouse: %q %v %v", ch.SQL, ch.Named, ch.Args)
	}

	if _, err := Bind("SELECT :gone", SQLite, vals); err == nil || !strings.Contains(err.Error(), ":gone") {
		t.Fatalf("a parameter with no value: %v", err)
	}
	if got := Params("SELECT :a, :b, :a, 'x:c', @v := 1, $q$ :d $q$", Postgres); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("params: %v", got)
	}
}
