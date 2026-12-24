package dbc

import "testing"

func TestClassify(t *testing.T) {
	cases := []struct {
		driver, sql string
		risk        Risk
		danger      bool
	}{
		{Postgres, "SELECT * FROM t", RiskRead, false},
		{Postgres, "select 'delete from x' AS s -- drop table t", RiskRead, false},
		{Postgres, "SELECT * FROM t FOR UPDATE", RiskRead, false},
		{Postgres, "SELECT * INTO new_t FROM t", RiskWrite, false},
		{MySQL, "SELECT 1 INTO @x", RiskRead, false},
		{Postgres, "UPDATE t SET a = 1", RiskWrite, true},
		{Postgres, "UPDATE t SET a = 1 WHERE id = 2", RiskWrite, false},
		{Postgres, "DELETE FROM t WHERE 1=1", RiskWrite, true},
		{MySQL, "# old\nDELETE FROM t", RiskWrite, true},
		{Postgres, "WITH x AS (DELETE FROM t RETURNING *) SELECT * FROM x", RiskWrite, false},
		{Postgres, "WITH x AS (SELECT 1) SELECT * FROM x", RiskRead, false},
		{Postgres, "EXPLAIN SELECT 1", RiskRead, false},
		{Postgres, "EXPLAIN ANALYZE DELETE FROM t", RiskWrite, true},
		{Postgres, "EXPLAIN (ANALYZE, FORMAT JSON) UPDATE t SET a = 1 WHERE id = 1", RiskWrite, true},
		{Postgres, "EXPLAIN ANALYZE SELECT 1", RiskRead, false},
		{MySQL, "ANALYZE TABLE t", RiskRead, false},
		{Postgres, "REFRESH MATERIALIZED VIEW sales", RiskWrite, false},
		{Postgres, "DROP TABLE users", RiskDDL, true},
		{Postgres, "CREATE TABLE a (id int)", RiskDDL, false},
		{Postgres, "BEGIN", RiskTx, false},
		{Postgres, "SET search_path TO x", RiskTx, false},
		{Postgres, "CALL do_it()", RiskUnknown, false},
		{Postgres, "DO $$ BEGIN DELETE FROM t; END $$", RiskUnknown, false},
	}
	for _, c := range cases {
		got := Classify(c.sql, c.driver)
		if len(got) != 1 {
			t.Fatalf("%q: %d statements, want 1", c.sql, len(got))
		}
		if got[0].Risk != c.risk || (got[0].Danger != "") != c.danger {
			t.Errorf("%q: %s %q, want %s (danger %v)", c.sql, got[0].Risk, got[0].Danger, c.risk, c.danger)
		}
	}
}

func TestReadOnly(t *testing.T) {
	if err := ReadOnly(Classify("SELECT 1; BEGIN; SHOW tables", MySQL)); err != nil {
		t.Errorf("reads refused: %v", err)
	}
	for _, sql := range []string{"SELECT 1; UPDATE t SET a = 1 WHERE id = 1", "CALL p()", "TRUNCATE t"} {
		if ReadOnly(Classify(sql, Postgres)) == nil {
			t.Errorf("%q would run on a read-only connection", sql)
		}
	}
}

func TestClassifyMongo(t *testing.T) {
	cases := map[string]Risk{
		`db.users.find({"a": 1})`:   RiskRead,
		`db.users.deleteMany({})`:   RiskWrite,
		`db.users.drop()`:           RiskDDL,
		`db.users.aggregate([{"$match": {}}, {"$out": "x"}])`: RiskWrite,
	}
	for sql, want := range cases {
		got := Classify(sql, MongoDB)
		if len(got) != 1 || got[0].Risk != want {
			t.Errorf("%s: %+v, want %s", sql, got, want)
		}
	}
}
