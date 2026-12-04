package dbc

import "testing"

func TestAIPolicy(t *testing.T) {
	cases := []struct {
		sql  string
		ro   bool
		want AIDecision
	}{
		{"SELECT 1; SELECT 2", false, AIRun},
		{"SELECT 1", true, AIRun},
		{"UPDATE t SET a = 1 WHERE id = 3", false, AIAsk},
		{"INSERT INTO t VALUES (1)", false, AIAsk},
		{"CREATE INDEX i ON t(a)", false, AIAsk},
		{"ALTER TABLE t ADD COLUMN b int", false, AIAsk},
		{"CALL p()", false, AIAsk},
		{"DELETE FROM t", false, AIBlock},
		{"DROP TABLE t", false, AIBlock},
		{"TRUNCATE t", false, AIBlock},
		{"BEGIN; UPDATE t SET a = 1 WHERE id = 1; COMMIT", false, AIBlock},
		{"UPDATE t SET a = 1 WHERE id = 3", true, AIBlock},
	}
	for _, c := range cases {
		if got, why := AIPolicy(Classify(c.sql, Postgres), c.ro); got != c.want {
			t.Errorf("%q (read only %v): %s %q, want %s", c.sql, c.ro, got, why, c.want)
		}
	}
	if got, _ := AIPolicy(Classify(`db.users.drop()`, MongoDB), false); got != AIBlock {
		t.Errorf("mongo drop: %s, want block", got)
	}
}
