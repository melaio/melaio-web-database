package dbc

import "testing"

// A save's undo: an update set back (found by its new key), a delete inserted again, an insert deleted by its key.
func TestUndo(t *testing.T) {
	d := &DB{driver: MySQL}
	tbl := d.qualified("shop", "users")
	pk := []string{"id"}
	cases := []struct {
		e    Edit
		want string
	}{
		{Edit{Op: "update", Key: map[string]any{"id": float64(1)}, Values: map[string]any{"id": float64(2), "name": "Bo"}, Old: map[string]any{"id": float64(1), "name": "Ann", "age": float64(30)}},
			"UPDATE `shop`.`users` SET `id` = '1', `name` = 'Ann' WHERE `id` = '2'"},
		{Edit{Op: "delete", Key: map[string]any{"id": float64(3)}, Old: map[string]any{"id": float64(3), "name": nil}},
			"INSERT INTO `shop`.`users` (`id`, `name`) VALUES ('3', NULL)"},
		{Edit{Op: "insert", Values: map[string]any{"id": float64(9), "name": "Cy"}},
			"DELETE FROM `shop`.`users` WHERE `id` = '9'"},
	}
	for _, c := range cases {
		u, ok := undo(c.e, pk)
		if !ok {
			t.Fatalf("%s: no undo", c.e.Op)
		}
		st, args, err := d.editSQL(tbl, u, nil)
		if err != nil {
			t.Fatalf("%s: %v", c.e.Op, err)
		}
		if got := d.inline(st, args); got != c.want {
			t.Errorf("%s undo:\n got %s\nwant %s", c.e.Op, got, c.want)
		}
	}
	if _, ok := undo(Edit{Op: "insert", Values: map[string]any{"name": "Dee"}}, pk); ok {
		t.Error("an insert without its key has no undo")
	}
	if _, ok := undo(Edit{Op: "update", Key: map[string]any{"id": float64(1)}, Values: map[string]any{"name": "Bo"}}, pk); ok {
		t.Error("an update without the old values has no undo")
	}
}

// The grid's statements, exactly as Apply runs them and as the save shows them.
func TestEditPlanSQL(t *testing.T) {
	cases := []struct {
		name     string
		d        *DB
		schema   string
		e        Edit
		types    map[string]string
		sql, txt string
	}{
		{"postgres update", &DB{driver: Postgres}, "public",
			Edit{Op: "update", Key: map[string]any{"id": float64(1)}, Values: map[string]any{"name": "Ann"}},
			map[string]string{"id": "bigint", "name": "text"},
			`UPDATE "public"."users" SET "name" = $1::text::text WHERE "id" = $2::text::bigint`,
			`UPDATE "public"."users" SET "name" = 'Ann'::text::text WHERE "id" = '1'::text::bigint`},
		{"mysql delete", &DB{driver: MySQL}, "shop",
			Edit{Op: "delete", Key: map[string]any{"id": float64(7), "note": nil}}, nil,
			"DELETE FROM `shop`.`users` WHERE `id` = ? AND `note` IS NULL",
			"DELETE FROM `shop`.`users` WHERE `id` = '7' AND `note` IS NULL"},
		{"sqlite insert", &DB{driver: SQLite}, "main",
			Edit{Op: "insert", Values: map[string]any{"a": "x'y", "b": true}}, nil,
			`INSERT INTO "users" ("a", "b") VALUES (?, ?)`,
			`INSERT INTO "users" ("a", "b") VALUES ('x''y', 1)`},
	}
	for _, c := range cases {
		st, args, err := c.d.editSQL(c.d.qualified(c.schema, "users"), c.e, c.types)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if st != c.sql {
			t.Errorf("%s:\n got %s\nwant %s", c.name, st, c.sql)
		}
		if txt := c.d.inline(st, args); txt != c.txt {
			t.Errorf("%s shown:\n got %s\nwant %s", c.name, txt, c.txt)
		}
	}
}
