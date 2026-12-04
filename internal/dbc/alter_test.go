package dbc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func sqls(l []Stmt) []string {
	out := make([]string, len(l))
	for i, s := range l {
		out[i] = s.SQL
	}
	return out
}

// draftOf is the table as the editor starts from it.
func draftOf(t TableInfo) TableDraft {
	dr := TableDraft{Schema: t.Schema, Table: t.Name, Name: t.Name}
	for _, c := range t.Columns {
		dr.Columns = append(dr.Columns, ColumnDraft{Name: c.Name, Type: c.Type, Nullable: c.Nullable, Default: c.Default, Comment: c.Comment, Key: c.Key, Orig: c.Name})
	}
	for _, x := range t.Indexes {
		if !x.Primary {
			dr.Indexes = append(dr.Indexes, IndexDraft{Name: x.Name, Columns: slices.Clone(x.Columns), Unique: x.Unique, Orig: x.Name})
		}
	}
	return dr
}

func TestAlterPostgres(t *testing.T) {
	d := &DB{driver: Postgres}
	def := "'x'::text"
	cur := TableInfo{Schema: "public", Name: "users", Kind: "table", Columns: []Column{
		{Name: "id", Type: "integer", Key: true},
		{Name: "name", Type: "text"},
		{Name: "note", Type: "text", Nullable: true, Default: &def},
		{Name: "age", Type: "integer", Nullable: true},
	}, Indexes: []Index{{Name: "users_pkey", Columns: []string{"id"}, Unique: true, Primary: true}, {Name: "users_name_idx", Columns: []string{"name"}}}}
	draft := TableDraft{Schema: "public", Table: "users", Name: "people", Columns: []ColumnDraft{
		{Name: "id", Type: "integer", Key: true, Orig: "id"},
		{Name: "full_name", Type: "text", Orig: "name"},
		{Name: "note", Type: "varchar(200)", Orig: "note"},
		{Name: "age", Type: "integer", Nullable: true, Orig: "age", Drop: true},
		{Name: "email", Type: "text", Nullable: true, Comment: "mail"},
	}, Indexes: []IndexDraft{
		{Name: "users_name_idx", Columns: []string{"full_name"}, Orig: "users_name_idx"}, // renamed with its column: unchanged
		{Name: "people_email_key", Columns: []string{"email"}, Unique: true},
	}}
	a, err := d.alterOf(&cur, draft)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`ALTER TABLE "public"."users" DROP COLUMN "age"`,
		`ALTER TABLE "public"."users" RENAME COLUMN "name" TO "full_name"`,
		`ALTER TABLE "public"."users" ALTER COLUMN "note" TYPE varchar(200) USING "note"::varchar(200)`,
		`ALTER TABLE "public"."users" ALTER COLUMN "note" SET NOT NULL`,
		`ALTER TABLE "public"."users" ALTER COLUMN "note" DROP DEFAULT`,
		`ALTER TABLE "public"."users" ADD COLUMN "email" text`,
		`COMMENT ON COLUMN "public"."users"."email" IS 'mail'`,
		`CREATE UNIQUE INDEX "people_email_key" ON "public"."users" ("email")`,
		`ALTER TABLE "public"."users" RENAME TO "people"`,
	}
	if got := sqls(a.Statements); !slices.Equal(got, want) {
		t.Errorf("statements:\n%q\nwant:\n%q", got, want)
	}
	wantBack := []string{
		`ALTER TABLE "public"."people" RENAME TO "users"`,
		`DROP INDEX "public"."people_email_key"`,
		`ALTER TABLE "public"."users" DROP COLUMN "email"`,
		`ALTER TABLE "public"."users" ALTER COLUMN "note" SET DEFAULT 'x'::text`,
		`ALTER TABLE "public"."users" ALTER COLUMN "note" DROP NOT NULL`,
		`ALTER TABLE "public"."users" ALTER COLUMN "note" TYPE text USING "note"::text`,
		`ALTER TABLE "public"."users" RENAME COLUMN "full_name" TO "name"`,
	}
	if got := sqls(a.Rollback); !slices.Equal(got, wantBack) {
		t.Errorf("rollback:\n%q\nwant:\n%q", got, wantBack)
	}
	if a.Complete || !a.tx {
		t.Errorf("complete %v (a column is dropped), tx %v", a.Complete, a.tx)
	}

	// The primary key can't change; a draft of a table that changed since is refused.
	pk := draftOf(cur)
	pk.Columns[1].Key = true
	if _, err := d.alterOf(&cur, pk); err != errPKFixed {
		t.Errorf("a primary key change: %v", err)
	}
	stale := draftOf(cur)
	stale.Columns[3].Orig = "gone"
	if _, err := d.alterOf(&cur, stale); err == nil {
		t.Error("a stale draft was planned")
	}
	if a, err := d.alterOf(&cur, draftOf(cur)); err != nil || len(a.Statements) != 0 {
		t.Errorf("no change: %v %q", err, sqls(a.Statements))
	}
}

func TestAlterMySQL(t *testing.T) {
	d := &DB{driver: MySQL}
	def := "new"
	cur := TableInfo{Schema: "shop", Name: "orders", Kind: "table", Columns: []Column{
		{Name: "id", Type: "int", Key: true, AutoInc: true},
		{Name: "status", Type: "varchar(20)", Default: &def},
	}}
	dr := draftOf(cur)
	dr.Columns[1].Name, dr.Columns[1].Type = "state", "varchar(30)"
	a, err := d.alterOf(&cur, dr)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := sqls(a.Statements), []string{"ALTER TABLE `shop`.`orders` CHANGE COLUMN `status` `state` varchar(30) NOT NULL DEFAULT 'new'"}; !slices.Equal(got, want) {
		t.Errorf("statements: %q", got)
	}
	if got, want := sqls(a.Rollback), []string{"ALTER TABLE `shop`.`orders` CHANGE COLUMN `state` `status` varchar(20) NOT NULL DEFAULT 'new'"}; !slices.Equal(got, want) {
		t.Errorf("rollback: %q", got)
	}
	if a.tx || !a.Complete {
		t.Errorf("tx %v complete %v", a.tx, a.Complete)
	}
	if d.myDefault("CURRENT_TIMESTAMP") != "CURRENT_TIMESTAMP" || d.myDefault("0") != "0" || d.myDefault(`a\b`) != `'a\\b'` {
		t.Error("myDefault")
	}
}

func TestAlterSQLite(t *testing.T) {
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

	// A new table.
	zero := "0"
	newT := TableDraft{Schema: "main", Name: "parent", Columns: []ColumnDraft{
		{Name: "id", Type: "INTEGER", Key: true},
		{Name: "name", Type: "TEXT"},
		{Name: "note", Type: "TEXT", Nullable: true},
		{Name: "total", Type: "REAL", Nullable: true, Default: &zero},
	}, Indexes: []IndexDraft{{Name: "parent_total", Columns: []string{"total"}}}}
	plan, err := db.PlanAlter(ctx, newT)
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.Statements[0].SQL; got != "CREATE TABLE \"parent\" (\n  \"id\" INTEGER NOT NULL,\n  \"name\" TEXT NOT NULL,\n  \"note\" TEXT,\n  \"total\" REAL DEFAULT 0,\n  PRIMARY KEY (\"id\")\n)" {
		t.Errorf("CREATE TABLE:\n%s", got)
	}
	if _, err := db.RunAlter(ctx, newT); err != nil {
		t.Fatal(err)
	}
	rs, err := db.Exec(ctx, "s", "", `CREATE UNIQUE INDEX parent_name ON parent(name);
CREATE TABLE child (id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES parent(id) ON DELETE CASCADE);
INSERT INTO parent VALUES (1, 'a', 'n1', 1.5), (2, 'b', NULL, 2);
INSERT INTO child VALUES (10, 1), (11, 2)`, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if r.Error != "" {
			t.Fatal(r.Error)
		}
	}

	// A rebuild: a type changed, a column dropped, one renamed (its unique index with it), one added.
	cur, err := db.Table(ctx, "main", "parent")
	if err != nil {
		t.Fatal(err)
	}
	dr := draftOf(cur)
	for i := range dr.Columns {
		switch dr.Columns[i].Orig {
		case "name":
			dr.Columns[i].Name = "title"
		case "note":
			dr.Columns[i].Drop = true
		case "total":
			dr.Columns[i].Type = "NUMERIC"
		}
	}
	for i := range dr.Indexes {
		if slices.Equal(dr.Indexes[i].Columns, []string{"name"}) {
			dr.Indexes[i].Columns = []string{"title"}
		}
	}
	dr.Columns = append(dr.Columns, ColumnDraft{Name: "flag", Type: "INTEGER", Default: &zero})
	p, err := db.RunAlter(ctx, dr)
	if err != nil {
		t.Fatalf("%v\n%q", err, sqls(p.Statements))
	}
	if p.Complete || len(p.Warnings) == 0 {
		t.Errorf("a rebuild: complete %v, warnings %q", p.Complete, p.Warnings)
	}
	rs, err = db.Exec(ctx, "s2", "", "SELECT id, title, total, flag FROM parent ORDER BY id; SELECT COUNT(*) FROM child", 10)
	if err != nil || len(rs) != 2 || rs[0].Error != "" || rs[1].Error != "" {
		t.Fatalf("%v %+v", err, rs)
	}
	if got := fmt.Sprint(rs[0].Rows); got != "[[1 a 1.5 0] [2 b 2 0]]" {
		t.Errorf("rows after the rebuild: %s", got)
	}
	if got := fmt.Sprint(rs[1].Rows); got != "[[2]]" {
		t.Errorf("child rows after the rebuild: %s", got)
	}
	after, err := db.Table(ctx, "main", "parent")
	if err != nil {
		t.Fatal(err)
	}
	var cols, ixs []string
	for _, c := range after.Columns {
		cols = append(cols, c.Name+" "+c.Type)
	}
	for _, x := range after.Indexes {
		ixs = append(ixs, x.Name)
	}
	if got := fmt.Sprint(cols); got != "[id INTEGER title TEXT total NUMERIC flag INTEGER]" {
		t.Errorf("columns: %s", got)
	}
	if !slices.Contains(ixs, "parent_total") || !slices.Contains(ixs, "parent_name") {
		t.Errorf("indexes: %q", ixs)
	}

	// In place: a rename only.
	dr = draftOf(after)
	dr.Columns[3].Name = "flagged"
	p, err = db.PlanAlter(ctx, dr)
	if err != nil || !slices.Equal(sqls(p.Statements), []string{`ALTER TABLE "parent" RENAME COLUMN "flag" TO "flagged"`}) || !p.Complete {
		t.Errorf("a rename: %v %q", err, sqls(p.Statements))
	}
}
