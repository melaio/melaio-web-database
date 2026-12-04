package dbc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSearchData(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "t.db")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, Spec{Driver: SQLite, Database: file})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rs, err := db.Exec(ctx, "s", "", `CREATE TABLE a (id INTEGER PRIMARY KEY, name TEXT, note VARCHAR(20));
CREATE TABLE b (id INTEGER PRIMARY KEY, n INTEGER);
INSERT INTO a VALUES (1, 'Hello_World', NULL), (2, 'helloxworld', '50% off'), (3, 'x', '500');
INSERT INTO b (n) VALUES (500)`, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if r.Error != "" {
			t.Fatal(r.Error)
		}
	}
	find := func(term string) SearchRes {
		t.Helper()
		r, err := db.SearchData(ctx, SearchReq{Schema: "main", Term: term})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// Case doesn't matter; _ is an underscore, not any character.
	r := find("o_W")
	if r.Searched != 2 || len(r.Hits) != 1 || len(r.Hits[0].Found.Rows) != 1 || fmt.Sprint(r.Hits[0].Found.Rows[0][0]) != "1" {
		t.Errorf("o_W: %+v", r)
	}
	if h := r.Hits[0]; !strings.Contains(h.Query, `ESCAPE '\'`) || !slices.Equal(h.Looked, []string{"name", "note"}) {
		t.Errorf("hit: %q %q", h.Query, h.Looked)
	}
	// % is a percent sign; numbers aren't looked in.
	r = find("50%")
	if len(r.Hits) != 1 || len(r.Hits[0].Found.Rows) != 1 || fmt.Sprint(r.Hits[0].Found.Rows[0][0]) != "2" {
		t.Errorf("50%%: %+v", r)
	}
	if r := find("nothing here"); len(r.Hits) != 0 {
		t.Errorf("nothing: %+v", r)
	}
	if _, err := db.SearchData(ctx, SearchReq{Schema: "main", Term: " "}); err == nil {
		t.Error("an empty search ran")
	}
}
