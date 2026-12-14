// SPDX-License-Identifier: Apache-2.0

package transform

import (
	"context"
	"math"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/dbc"
)

func orders() *dbc.Result {
	return &dbc.Result{
		Query:   true,
		Columns: []dbc.ResultCol{{Name: "id", Type: "int8"}, {Name: "amount", Type: "float8"}, {Name: "status", Type: "text"}, {Name: "order note", Type: "text"}},
		Rows: [][]any{
			{int64(1), 100.0, "paid", "a"},
			{int64(2), 50.0, "test", "b"},
			{int64(3), nil, "paid", "c"},
		},
	}
}

// US-P5.2.1/AC2: a transform that doesn't parse, whose types are wrong or
// whose names are wrong is refused before it is saved, with where the error is.
// US-P5.2.2/AC2: so is a filter that can't give a bool.
func TestValidate(t *testing.T) {
	for _, ok := range []Spec{
		{Columns: []Column{{Name: "total_vat", Expr: "amount * 1.1"}}, Filter: `status != "test"`},
		{Columns: []Column{{Name: "note", Expr: `row["order note"] + "!"`}, {Name: "has_id", Expr: "[1, 2].exists(x, x == id)"}}},
		{Filter: "status != 'test'"},
		{Filter: `row["paid"]`}, // dyn: a bool or not only on a result
	} {
		if err := ok.Validate(); err != nil {
			t.Fatalf("%+v: %v", ok, err)
		}
	}
	for _, tc := range []struct {
		s    Spec
		want string
	}{
		{Spec{}, "needs a computed column or a filter"},
		{Spec{Columns: []Column{{Name: "x", Expr: "amount *"}}}, ":1:"},
		{Spec{Filter: "status =="}, "filter"},
		{Spec{Filter: `"yes"`}, "filter: it gives string, not bool"},
		{Spec{Filter: "1 + 2"}, "gives int, not bool"},
		{Spec{Filter: `id > 1 ? "a" : "b"`}, "not bool"},
		{Spec{Columns: []Column{{Name: "x", Expr: `1 + "x"`}}}, ":1:3: found no matching overload"},
		{Spec{Columns: []Column{{Name: "x", Expr: `"VAT " - amount`}}}, "no matching overload"},
		{Spec{Columns: []Column{{Name: "", Expr: "1"}}}, "a name of"},
		{Spec{Columns: []Column{{Name: "x", Expr: "1"}, {Name: "X", Expr: "2"}}}, "two computed columns"},
		{Spec{Columns: []Column{{Name: "x", Expr: " "}}}, "empty"},
		{Spec{Columns: []Column{{Name: "x", Expr: strings.Repeat("1+", MaxExprLen) + "1"}}}, "over"},
	} {
		if err := tc.s.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v, want %q", tc.s, err, tc.want)
		}
	}
}

// US-P5.3.3/AC2: an expression whose CEL cost on a row may run over the limit
// (a macro inside a macro over a column) is refused before it is saved; one
// pass over a column, or over the row, is not.
func TestValidateCost(t *testing.T) {
	for _, s := range []Spec{
		{Columns: []Column{{Name: "pairs", Expr: "tags.map(x, tags.map(y, x + y)).size()"}}},
		{Filter: "tags.exists(x, tags.exists(y, x == y))"},
	} {
		if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "over the limit") {
			t.Errorf("%+v: %v", s, err)
		}
	}
	ok := Spec{Columns: []Column{{Name: "doubled", Expr: "tags.map(x, x * 2).size()"}}, Filter: "row.exists(k, row[k] == null)"}
	if err := ok.Validate(); err != nil {
		t.Fatalf("%+v: %v", ok, err)
	}
}

// US-P5.2.1, US-P5.2.2, US-P5.3.1/AC1–AC2: the filter drops rows, the computed
// columns are added; a row an expression fails on is counted.
func TestApply(t *testing.T) {
	res := orders()
	s := Spec{
		Columns: []Column{{Name: "total_vat", Expr: "amount * 1.1"}, {Name: "note", Expr: `row["order note"] + "!"`}, {Name: "big", Expr: "id > 1"}},
		Filter:  `status != "test"`,
	}
	out := Apply(context.Background(), s, res)
	if !out.Applied || out.Skipped != "" || out.Total != 3 || out.Kept != 2 || out.Errors != 1 || !strings.Contains(out.Error, "total_vat") {
		t.Fatalf("%+v", out)
	}
	if len(res.Columns) != 7 || res.Columns[4].Name != "total_vat" || res.Columns[4].Type != "cel" || len(res.Rows) != 2 {
		t.Fatalf("%+v", res)
	}
	r0, r1 := res.Rows[0], res.Rows[1]
	if v, ok := r0[4].(float64); !ok || math.Abs(v-110) > 1e-9 || r0[5] != "a!" || r0[6] != false {
		t.Fatalf("row 1: %v", r0)
	}
	if r1[0] != int64(3) || r1[4] != nil || r1[5] != "c!" || r1[6] != true {
		t.Fatalf("row 3: %v", r1)
	}
}

// US-P5.3.1/AC3: a transform that can't run on this result leaves it as it
// was and says why.
func TestApplySkipped(t *testing.T) {
	for _, tc := range []struct {
		s    Spec
		want string
	}{
		{Spec{Columns: []Column{{Name: "x", Expr: "price * 2.0"}}}, "price"},
		{Spec{Filter: "discount > 0"}, "discount"},
		{Spec{Columns: []Column{{Name: "status", Expr: "1"}}}, "already has a column"},
		{Spec{Filter: `"yes"`}, "not bool"},
	} {
		res := orders()
		out := Apply(context.Background(), tc.s, res)
		if out.Applied || !strings.Contains(out.Skipped, tc.want) || len(res.Columns) != 4 || len(res.Rows) != 3 {
			t.Errorf("%+v: %+v", tc.s, out)
		}
	}
	// Not a query (an UPDATE), or a failed one: nothing to do, nothing said.
	if out := Apply(context.Background(), Spec{Filter: "true"}, &dbc.Result{Affected: 3}); out.Applied || out.Skipped != "" {
		t.Fatalf("%+v", out)
	}
}

// US-P5.3.2: an export runs the transform a row at a time.
func TestPrepareRow(t *testing.T) {
	cols := orders().Columns
	p, err := Prepare(Spec{Columns: []Column{{Name: "twice", Expr: "id * 2"}}, Filter: `status == "paid"`}, cols)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Columns(cols); len(got) != 5 || got[4].Name != "twice" || len(cols) != 4 {
		t.Fatalf("columns: %v (in: %v)", got, cols)
	}
	if out, keep, err := p.Row(context.Background(), []any{int64(3), 1.0, "paid", "x"}); !keep || err != nil || out[4] != int64(6) {
		t.Fatalf("%v %v %v", out, keep, err)
	}
	if _, keep, err := p.Row(context.Background(), []any{int64(4), 1.0, "test", "x"}); keep || err != nil {
		t.Fatalf("filtered: %v %v", keep, err)
	}
	if _, err := Prepare(Spec{Filter: "missing > 1"}, cols); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing column: %v", err)
	}
}

// US-P5.2.2/AC3: a filter that gives no bool on a row drops it, counted.
func TestApplyFilterNotBool(t *testing.T) {
	res := orders()
	out := Apply(context.Background(), Spec{Filter: `row["status"] == "paid" ? true : amount`}, res)
	if !out.Applied || out.Kept != 2 || out.Errors != 1 {
		t.Fatalf("%+v", out)
	}
}

// US-P5.2.2/AC3: a filter that fails on a row (a null column) drops that row
// and counts it; the other rows are filtered as usual.
func TestApplyFilterRowError(t *testing.T) {
	res := orders() // row 3's amount is null
	out := Apply(context.Background(), Spec{Filter: "amount > 60.0"}, res)
	if !out.Applied || out.Total != 3 || out.Kept != 1 || out.Errors != 1 || !strings.Contains(out.Error, "filter") {
		t.Fatalf("%+v", out)
	}
	if len(res.Rows) != 1 || res.Rows[0][0] != int64(1) {
		t.Fatalf("%v", res.Rows)
	}
}

// US-P5.3.3: an expression over the cost limit fails on that row; a
// transform over applyTimeout leaves the result as it was.
func TestApplyBounds(t *testing.T) {
	limit, timeout := costLimit, applyTimeout
	t.Cleanup(func() { costLimit, applyTimeout = limit, timeout })
	costLimit = 10
	res := orders()
	out := Apply(context.Background(), Spec{Columns: []Column{{Name: "n", Expr: "[1,2,3,4,5,6,7,8,9,10].map(x, x * 2).size()"}}}, res)
	if !out.Applied || out.Errors != 3 || res.Rows[0][4] != nil {
		t.Fatalf("cost: %+v %v", out, res.Rows)
	}
	costLimit = limit

	applyTimeout = time.Nanosecond
	res = orders()
	if out := Apply(context.Background(), Spec{Filter: "true"}, res); out.Applied || !strings.Contains(out.Skipped, "ran over") || len(res.Rows) != 3 {
		t.Fatalf("timeout: %+v", out)
	}
}

// US-P5.3.3/AC1: 100 000 rows with 3 computed columns and a filter in well
// under 500 ms. The best of 3 runs is timed so one run slowed by other test
// packages doesn't fail it; shared CI runners (CI set) are 2-3x slower than a
// dev machine and get a looser budget that still catches a gross regression.
func TestApplySpeed(t *testing.T) {
	if testing.Short() {
		t.Skip("timing")
	}
	budget := 500 * time.Millisecond
	if os.Getenv("CI") != "" {
		budget = 1500 * time.Millisecond
	}
	s := Spec{
		Columns: []Column{{Name: "a", Expr: "amount * 1.1"}, {Name: "b", Expr: "id % 7"}, {Name: "c", Expr: `status + "-x"`}},
		Filter:  `status == "paid"`,
	}
	best := time.Duration(math.MaxInt64)
	for range 3 {
		// Apply rewrites the result in place: each run gets fresh rows.
		res := &dbc.Result{Query: true, Columns: []dbc.ResultCol{{Name: "id"}, {Name: "amount"}, {Name: "status"}}}
		for i := 0; i < dbc.MaxRows; i++ {
			res.Rows = append(res.Rows, []any{int64(i), float64(i) / 3, "paid"})
		}
		runtime.GC()
		start := time.Now()
		out := Apply(context.Background(), s, res)
		took := time.Since(start)
		if !out.Applied || out.Errors != 0 {
			t.Fatalf("%+v", out)
		}
		best = min(best, took)
	}
	if best > budget {
		t.Fatalf("best of 3 runs took %s, budget %s", best, budget)
	}
}
