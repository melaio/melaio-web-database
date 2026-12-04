package dbc

import (
	"archive/zip"
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExport(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	file := filepath.Join(dir, "t.db")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, Spec{Driver: SQLite, Database: file})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rs, err := db.Exec(ctx, "s", "", `CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT, total REAL);
INSERT INTO t VALUES (1, 'a,"b"|<c>', 2.5), (2, NULL, NULL)`, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if r.Error != "" {
			t.Fatal(r.Error)
		}
	}

	table := ExportReq{RowsReq: RowsReq{Schema: "main", Table: "t", Order: "id"}}
	export := func(format string, q ExportReq) string {
		t.Helper()
		q.Format, q.Path = format, filepath.Join(dir, "out."+format)
		res, err := db.Export(ctx, q, nil)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		if res.Rows != 2 {
			t.Fatalf("%s: %d rows", format, res.Rows)
		}
		b, err := os.ReadFile(q.Path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	if got, want := export(FormatCSV, table), "id,name,total\n"+`1,"a,""b""|<c>",2.5`+"\n2,,\n"; got != want {
		t.Errorf("CSV:\n%s\nwant:\n%s", got, want)
	}
	if got, want := export(FormatJSONL, table), `{"id":1,"name":"a,\"b\"|\u003cc\u003e","total":2.5}`+"\n"+`{"id":2,"name":null,"total":null}`+"\n"; got != want {
		t.Errorf("JSON lines:\n%s\nwant:\n%s", got, want)
	}
	var objs []map[string]any
	if err := json.Unmarshal([]byte(export(FormatJSON, table)), &objs); err != nil || len(objs) != 2 || objs[1]["name"] != nil {
		t.Errorf("JSON: %v %v", objs, err)
	}
	if got, want := export(FormatMarkdown, table), "| id | name | total |\n| --- | --- | --- |\n"+`| 1 | a,"b"\|<c> | 2.5 |`+"\n| 2 |  |  |\n"; got != want {
		t.Errorf("Markdown:\n%s\nwant:\n%s", got, want)
	}
	if got := export(FormatInsert, table); !strings.Contains(got, `("id", "name", "total") VALUES (1, 'a,"b"|<c>', 2.5);`) || !strings.Contains(got, `VALUES (2, NULL, NULL);`) {
		t.Errorf("INSERT:\n%s", got)
	}

	export(FormatXLSX, table)
	z, err := zip.OpenReader(filepath.Join(dir, "out.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	parts := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		for d := xml.NewDecoder(strings.NewReader(string(b))); ; {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", f.Name, err)
			}
		}
		parts[f.Name] = string(b)
	}
	sheet := parts["xl/worksheets/sheet1.xml"]
	for _, want := range []string{
		`<c r="A1" t="inlineStr" s="1"><is><t xml:space="preserve">id</t></is></c>`,
		`<c r="B2" t="inlineStr"><is><t xml:space="preserve">a,&quot;b&quot;|&lt;c&gt;</t></is></c><c r="C2"><v>2.5</v></c>`,
		`<row r="3"><c r="A3"><v>2</v></c></row>`,
	} {
		if !strings.Contains(sheet, want) {
			t.Errorf("the sheet lacks %s:\n%s", want, sheet)
		}
	}
	if !strings.Contains(parts["xl/workbook.xml"], `name="t"`) || parts["xl/styles.xml"] == "" {
		t.Errorf("workbook: %s", parts["xl/workbook.xml"])
	}
	if colLetters(0) != "A" || colLetters(25) != "Z" || colLetters(26) != "AA" || colLetters(701) != "ZZ" || colLetters(702) != "AAA" {
		t.Error("colLetters")
	}

	if got := export(FormatCSV, ExportReq{Query: "SELECT id FROM t ORDER BY id"}); got != "id\n1\n2\n" {
		t.Errorf("query: %q", got)
	}
	for _, q := range []string{"DELETE FROM t", "SELECT 1; SELECT 2"} {
		p := filepath.Join(dir, "no.csv")
		if _, err := db.Export(ctx, ExportReq{Query: q, Format: FormatCSV, Path: p}, nil); err == nil {
			t.Errorf("%q exported", q)
		}
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%q left a file", q)
		}
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	p := filepath.Join(dir, "stopped.csv")
	if _, err := db.Export(stopped, ExportReq{RowsReq: table.RowsReq, Format: FormatCSV, Path: p}, nil); err == nil {
		t.Error("a stopped export finished")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("a stopped export left its file")
	}
}
