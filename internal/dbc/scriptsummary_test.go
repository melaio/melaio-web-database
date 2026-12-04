package dbc

import (
	"strings"
	"testing"
)

func TestScriptSummaryNamesKindsAndObjectsNotValues(t *testing.T) {
	text := "-- dump\n" +
		`CREATE TABLE "t users" (id INTEGER PRIMARY KEY);` + "\n" +
		`CREATE UNIQUE INDEX IF NOT EXISTS ix_users ON "t users" (id);` + "\n" +
		`INSERT INTO public.users VALUES ('secret@example.com');` + "\n" +
		`UPDATE accounts SET password = 'hunter2';` + "\n" +
		`DELETE FROM audit_log WHERE who = 'x';` + "\n" +
		`DROP TABLE IF EXISTS old_events;` + "\n" +
		`ALTER TABLE accounts ADD COLUMN note TEXT;` + "\n" +
		`TRUNCATE TABLE scratch;` + "\n" +
		`SELECT 'not a value either';` + "\n"

	kinds, objects := summarizeStatements(Split(text, SQLite), SQLite)
	counts := map[string]int{}
	for _, k := range kinds {
		counts[k.Kind] = k.Count
	}
	want := map[string]int{
		"CREATE TABLE": 1, "CREATE INDEX": 1, "INSERT": 1, "UPDATE": 1,
		"DELETE": 1, "DROP TABLE": 1, "ALTER TABLE": 1, "TRUNCATE": 1, "SELECT": 1,
	}
	for kind, n := range want {
		if counts[kind] != n {
			t.Errorf("%s: %d, want %d (all: %v)", kind, counts[kind], n, counts)
		}
	}

	seen := map[string]bool{}
	for _, name := range objects {
		seen[name] = true
	}
	for _, wantObj := range []string{"t users", "ix_users", "public.users", "accounts", "audit_log", "old_events", "scratch"} {
		if !seen[wantObj] {
			t.Errorf("object %q missing from %v", wantObj, objects)
		}
	}

	all := strings.Join(objects, " ")
	for _, k := range kinds {
		all += " " + k.Kind
	}
	for _, leak := range []string{"secret@example.com", "hunter2", "not a value", "who ="} {
		if strings.Contains(all, leak) {
			t.Errorf("summary leaks %q: %s", leak, all)
		}
	}
}
