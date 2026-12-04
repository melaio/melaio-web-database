package dbc

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestPreviewXLSX(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	// What the export writes reads back.
	p1 := filepath.Join(dir, "people.xlsx")
	f, err := os.Create(p1)
	if err != nil {
		t.Fatal(err)
	}
	x, err := newXLSX(f, "People")
	if err != nil {
		t.Fatal(err)
	}
	if err := x.head([]ResultCol{{Name: "id"}, {Name: "name"}, {Name: "score"}, {Name: "ok"}}); err != nil {
		t.Fatal(err)
	}
	_ = x.row([]any{int64(1), "Ann", 1.5, true})
	_ = x.row([]any{int64(2), nil, nil, false})
	if err := x.end(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	p, err := Preview(ctx, ImportOpts{Path: p1})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%v %v %v %v", p.Format, p.Sheets, p.Columns, p.Types); got != "xlsx [People] [id name score ok] [int text decimal bool]" {
		t.Errorf("read back: %s", got)
	}
	if got := fmt.Sprint(p.Sample); got != "[[1 Ann 1.5 true] [2 <nil> <nil> false]]" {
		t.Errorf("read back: %s", got)
	}

	// Shared strings, a date format, the second sheet.
	p2 := filepath.Join(dir, "book.xlsx")
	zf, err := os.Create(p2)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(zf)
	for name, body := range map[string]string{
		"xl/workbook.xml": `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
			`<sheets><sheet name="Notes" sheetId="1" r:id="rId1"/><sheet name="Data" sheetId="2" r:id="rId2"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Target="worksheets/data.xml"/></Relationships>`,
		"xl/sharedStrings.xml": `<sst><si><t>name</t></si><si><t>when</t></si><si><r><t>An</t></r><r><t>n</t></r><rPh><t>x</t></rPh></si></sst>`,
		"xl/styles.xml":        `<styleSheet><cellXfs count="2"><xf numFmtId="0"/><xf numFmtId="14"/></cellXfs></styleSheet>`,
		"xl/worksheets/data.xml": `<worksheet><sheetData>` +
			`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>` +
			`<row r="2"><c r="A2" t="s"><v>2</v></c><c r="B2" s="1"><v>45292</v></c></row>` +
			`<row r="3"/>` +
			`<row r="4"><c r="B4" s="1"><v>45292.5</v></c></row>` +
			`</sheetData></worksheet>`,
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(w, body)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	zf.Close()
	p, err = Preview(ctx, ImportOpts{Path: p2, Sheet: "Data"})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%v %v %v %v %v", p.Sheets, p.Sheet, p.Columns, p.Types, p.Rows); got != "[Notes Data] Data [name when] [text timestamp] 2" {
		t.Errorf("workbook: %s", got)
	}
	if got := fmt.Sprint(p.Sample); got != "[[Ann 2024-01-01] [<nil> 2024-01-01 12:00:00]]" {
		t.Errorf("workbook rows: %s", got)
	}
	if _, err := Preview(ctx, ImportOpts{Path: p2, Sheet: "Nope"}); err == nil {
		t.Error("a sheet that isn't there was read")
	}
}
