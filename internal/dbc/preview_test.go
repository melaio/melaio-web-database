package dbc

import "testing"

func TestPreviewDML(t *testing.T) {
	cases := []struct{ driver, in, want string }{
		{Postgres, "UPDATE orders SET status = 'paid', total = total * 2 WHERE id = 5",
			`SELECT *, 'paid' AS "status (new)", total * 2 AS "total (new)" FROM orders WHERE id = 5 LIMIT 200`},
		{Postgres, "DELETE FROM users WHERE created_at < now() - interval '1 day' RETURNING id",
			"SELECT * FROM users WHERE created_at < now() - interval '1 day' LIMIT 200"},
		{MySQL, "UPDATE t SET a = 1 LIMIT 10", "SELECT *, 1 AS `a (new)` FROM t LIMIT 10"},
		{Postgres, "UPDATE a SET x = b.y FROM b WHERE a.id = b.id", `SELECT *, b.y AS "x (new)" FROM a, b WHERE a.id = b.id LIMIT 200`},
		{Postgres, "UPDATE t SET note = 'x WHERE y' WHERE id = 1", `SELECT *, 'x WHERE y' AS "note (new)" FROM t WHERE id = 1 LIMIT 200`},
		{Postgres, "DELETE FROM a USING b WHERE a.bid = b.id", "SELECT * FROM a, b WHERE a.bid = b.id LIMIT 200"},
		{SQLite, "UPDATE t SET d = (SELECT max(x) FROM u WHERE u.id = t.id)", `SELECT *, (SELECT max(x) FROM u WHERE u.id = t.id) AS "d (new)" FROM t LIMIT 200`},
	}
	for _, c := range cases {
		got, err := PreviewDML(c.in, c.driver)
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("%q:\n got %s\nwant %s", c.in, got, c.want)
		}
	}
	for _, in := range []string{"SELECT 1", "UPDATE t SET a = 1; DELETE FROM t"} {
		if _, err := PreviewDML(in, Postgres); err == nil {
			t.Errorf("%q: previewed, want an error", in)
		}
	}
}
