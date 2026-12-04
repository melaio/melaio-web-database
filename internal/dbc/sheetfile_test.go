package dbc

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A workbook written by newXLSX, read and edited through the Files tab's sheet
// functions: values come back as they were written, an edit lands in the sheet,
// a new cell and a new row are created, and the other parts stay.
func TestSheetFileReadWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.xlsx")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := newXLSX(f, "Data")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.head([]ResultCol{{Name: "Fruit"}, {Name: "Color"}}); err != nil {
		t.Fatal(err)
	}
	for _, r := range [][]any{{"apple", "red"}, {"plum", "purple"}} {
		if err := s.row(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.end(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	book, err := ReadSheetFile(path, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if book.Sheet != "Data" || len(book.Sheets) != 1 || book.StartRow != 1 || book.LastRow != 3 {
		t.Fatalf("book: %+v", book)
	}
	if got := book.Rows[1][0]; got != "apple" {
		t.Fatalf("row 2: %v", book.Rows)
	}

	if _, err := WriteSheetFile(path, []SheetEdit{
		{Sheet: "Data", Row: 2, Col: 2, Text: "green"},
		{Sheet: "Data", Row: 2, Col: 3, Text: "42"},
		{Sheet: "Data", Row: 5, Col: 1, Text: "later"},
	}, 0, false); err != nil {
		t.Fatal(err)
	}

	book, err = ReadSheetFile(path, "Data", 100)
	if err != nil {
		t.Fatal(err)
	}
	if got := book.Rows[1][1]; got != "green" {
		t.Fatalf("edited cell: %q", got)
	}
	if got := book.Rows[1][2]; got != "42" {
		t.Fatalf("added cell: %q", got)
	}
	if got := book.Rows[4][0]; got != "later" {
		t.Fatalf("added row: %+v", book.Rows)
	}

	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	parts := map[string]bool{}
	for _, f := range z.File {
		parts[f.Name] = true
	}
	if !parts["xl/styles.xml"] {
		t.Fatal("styles.xml is gone")
	}
}

// A file that changed since it was read is refused.
func TestSheetFileChangedOnDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.xlsx")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := newXLSX(f, "Data")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.head([]ResultCol{{Name: "A"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.row([]any{"one"}); err != nil {
		t.Fatal(err)
	}
	if err := s.end(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = WriteSheetFile(path, []SheetEdit{{Sheet: "Data", Row: 2, Col: 1, Text: "two"}}, st.ModTime().UnixMilli()-1, false)
	if !errors.Is(err, ErrSheetChangedOnDisk) {
		t.Fatalf("changed on disk: %v", err)
	}
}
