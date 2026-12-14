// SPDX-License-Identifier: Apache-2.0

package api

import (
	"testing"

	"github.com/melaio/melaio-web-db/internal/dbc"
)

// TestRefSnapshotKeep: a ref link shows only the columns its sharer picked,
// in the query's order; a blurred one among them stays masked, and a picked
// column the query no longer gives is left out rather than showing the rest.
func TestRefSnapshotKeep(t *testing.T) {
	res := dbc.Result{
		Columns: []dbc.ResultCol{{Name: "id", Type: "int"}, {Name: "email", Type: "text"}, {Name: "secret", Type: "text"}},
		Rows:    [][]any{{1, "a@x", "s1"}, {2, "b@x", "s2"}},
	}

	all, err := refSnapshot(res, nil, nil)
	if err != nil || len(all.Columns) != 3 {
		t.Fatalf("no keep: %d columns, err %v", len(all.Columns), err)
	}

	s, err := refSnapshot(res, []string{"email"}, []string{"email", "id"})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Columns) != 2 || s.Columns[0].Name != "id" || s.Columns[1].Name != "email" {
		t.Fatalf("columns: %+v", s.Columns)
	}
	if got := string(s.Rows[0][0]); got != "1" {
		t.Fatalf("id: %s", got)
	}
	if got := string(s.Rows[1][1]); got != `"••••••"` {
		t.Fatalf("masked email: %s", got)
	}
	for _, row := range s.Rows {
		if len(row) != 2 {
			t.Fatalf("row width %d", len(row))
		}
	}

	gone, err := refSnapshot(res, nil, []string{"dropped"})
	if err != nil || len(gone.Columns) != 0 {
		t.Fatalf("keep of a column the query no longer gives: %+v, err %v", gone.Columns, err)
	}
}
