package dbc

// The Files tab (Beefile) reads a sheet of an XLSX / XLSM file and edits its
// cells: the edits go into the sheet's XML, and every other part of the
// workbook — styles, other sheets, images, macros, formulas in the cells not
// edited — is copied as it is.

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The bounds a spreadsheet has, and what the Files tab reads at a time.
const (
	sheetMaxRows  = 1048576
	sheetMaxCols  = 16384
	sheetReadCols = 256
	sheetMaxText  = 32767 // characters a cell holds
	calcChainPart = "xl/calcChain.xml"
)

// xmlSpaceNS is the XML namespace, for xml:space on a cell's text.
const xmlSpaceNS = "http://www.w3.org/XML/1998/namespace"

// ErrSheetChangedOnDisk: the file is not the one the edits were made on.
var ErrSheetChangedOnDisk = errors.New("the file changed on disk since it was opened")

// SheetBook is one sheet as the Files tab reads it.
type SheetBook struct {
	Sheets   []string   `json:"sheets"`   // the workbook's sheets, in order
	Sheet    string     `json:"sheet"`    // the one read
	StartRow int        `json:"startRow"` // the row number of Rows[0] (1-based)
	Rows     [][]string `json:"rows"`     // dense from StartRow; "" is an empty cell
	Cols     int        `json:"cols"`
	LastRow  int        `json:"lastRow"` // the last row with a value (1-based)
	Cut      bool       `json:"cut"`     // more rows than were read
	ColsCut  bool       `json:"colsCut"` // more columns than were read
	Mtime    int64      `json:"mtime"`   // unix ms, to notice the file changing on disk
	ReadOnly bool       `json:"readOnly,omitempty"`
}

// SheetEdit sets one cell: Row and Col are 1-based, Sheet its name, Text the
// new value ("" clears the cell).
type SheetEdit struct {
	Sheet string `json:"sheet"`
	Row   int    `json:"row"`
	Col   int    `json:"col"`
	Text  string `json:"text"`
}

// ReadSheetFile reads up to maxRows rows of one sheet ("" = the first) as
// text: a date as its date, a number as written, a formula's last value.
func ReadSheetFile(file, sheet string, maxRows int) (SheetBook, error) {
	b, err := openXLSX(file)
	if err != nil {
		return SheetBook{}, err
	}
	defer b.Close()
	sh, err := b.pick(sheet)
	if err != nil {
		return SheetBook{}, err
	}
	if maxRows <= 0 || maxRows > sheetMaxRows {
		maxRows = sheetMaxRows
	}
	book := SheetBook{Sheet: sh.Name, Rows: [][]string{}}
	for _, s := range b.sheets {
		book.Sheets = append(book.Sheets, s.Name)
	}
	r, err := b.open(sh.Part)
	if err != nil {
		return SheetBook{}, err
	}
	defer r.Close()
	dec := xml.NewDecoder(r)
	last := 0 // the row element read before (its number)
	for {
		t, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return SheetBook{}, err
		}
		se, ok := t.(xml.StartElement)
		if !ok || se.Name.Local != "row" {
			continue
		}
		n := last + 1
		if v, ok := attrOK(se, "r"); ok {
			if x, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && x > 0 {
				n = x
			}
		}
		if n > sheetMaxRows {
			break
		}
		last = n
		row, filled, wide, err := readSheetRow(dec, b.shared, b.dateXf)
		if err != nil {
			return SheetBook{}, err
		}
		if wide {
			book.ColsCut = true
		}
		if !filled {
			continue
		}
		if book.StartRow == 0 {
			book.StartRow = n
		}
		if n > book.StartRow+maxRows-1 {
			book.Cut = true
			break
		}
		for len(book.Rows) < n-book.StartRow+1 {
			book.Rows = append(book.Rows, []string{})
		}
		book.Rows[n-book.StartRow] = row
		book.LastRow = n
		if len(row) > book.Cols {
			book.Cols = len(row)
		}
	}
	return book, nil
}

// readSheetRow reads a row's cells as text (wide: a cell past sheetReadCols).
func readSheetRow(dec *xml.Decoder, shared []string, dateXf []bool) (row []string, filled, wide bool, err error) {
	for done := false; !done; {
		t, err := dec.Token()
		if err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return nil, false, false, err
		}
		switch x := t.(type) {
		case xml.StartElement:
			if x.Name.Local != "c" {
				if err := dec.Skip(); err != nil {
					return nil, false, false, err
				}
				continue
			}
			var c xcell
			if err := dec.DecodeElement(&c, &x); err != nil {
				return nil, false, false, err
			}
			i := colIndex(c.R, len(row))
			if i >= sheetReadCols {
				wide = true
				continue
			}
			for len(row) <= i {
				row = append(row, "")
			}
			if v := c.value(shared, dateXf); v != nil {
				row[i] = fmt.Sprint(v)
				filled = true
			}
		case xml.EndElement:
			done = x.Name.Local == "row"
		}
	}
	return row, filled, wide, nil
}

// WriteSheetFile applies cell edits and keeps every other part of the workbook
// as it is. baseMtime is the file's mtime when it was read; a file that changed
// since is refused unless force. It returns the file's new mtime.
func WriteSheetFile(file string, edits []SheetEdit, baseMtime int64, force bool) (int64, error) {
	st, err := os.Stat(file)
	if err != nil {
		return 0, err
	}
	if !st.Mode().IsRegular() {
		return 0, fmt.Errorf("%s is not a file", file)
	}
	if !force && baseMtime > 0 && st.ModTime().UnixMilli() != baseMtime {
		return 0, ErrSheetChangedOnDisk
	}
	z, err := zip.OpenReader(file)
	if err != nil {
		return 0, fmt.Errorf("this isn't an XLSX file: %w", err)
	}
	defer z.Close()
	files := map[string]*zip.File{}
	for _, f := range z.File {
		files[f.Name] = f
	}
	open := func(name string) (io.ReadCloser, error) {
		f := files[name]
		if f == nil {
			return nil, fmt.Errorf("the file has no %s — is it an XLSX workbook?", name)
		}
		return f.Open()
	}
	sheets, err := workbookSheets(open)
	if err != nil {
		return 0, err
	}
	dateXf, err := dateStyles(open)
	if err != nil {
		return 0, err
	}
	byPart := map[string][]SheetEdit{}
	for _, e := range edits {
		e.Text = clipRunes(e.Text, sheetMaxText)
		if e.Row < 1 || e.Row > sheetMaxRows {
			return 0, fmt.Errorf("row %d is outside a sheet", e.Row)
		}
		if e.Col < 1 || e.Col > sheetMaxCols {
			return 0, fmt.Errorf("column %d is outside a sheet", e.Col)
		}
		part := ""
		for _, sh := range sheets {
			if sh.Name == e.Sheet {
				part = sh.Part
			}
		}
		if part == "" {
			return 0, fmt.Errorf("the workbook has no sheet %q", e.Sheet)
		}
		byPart[part] = append(byPart[part], e)
	}
	if len(byPart) == 0 {
		return st.ModTime().UnixMilli(), nil
	}
	rewritten := map[string][]byte{}
	formulaGone := false
	for part, es := range byPart {
		data, err := readZipFile(open, part)
		if err != nil {
			return 0, err
		}
		out, gone, err := rewriteSheetXML(data, es, dateXf)
		if err != nil {
			return 0, err
		}
		rewritten[part] = out
		formulaGone = formulaGone || gone
	}
	// A formula removed must not stay listed in the calcChain: Excel would
	// repair the workbook for it.
	dropCalc := formulaGone && files[calcChainPart] != nil
	tmp := file + ".melaio-tmp"
	if err := writeRewritten(tmp, z.File, rewritten, dropCalc, open, st.Mode().Perm()); err != nil {
		os.Remove(tmp)
		return 0, err
	}
	if err := os.Rename(tmp, file); err != nil {
		os.Remove(tmp)
		return 0, err
	}
	st, err = os.Stat(file)
	if err != nil {
		return 0, err
	}
	return st.ModTime().UnixMilli(), nil
}

// writeRewritten writes the workbook to path: the parts in rewritten as given,
// every other part copied as it came (calcChain left out when dropCalc).
func writeRewritten(path string, entries []*zip.File, rewritten map[string][]byte, dropCalc bool, open func(string) (io.ReadCloser, error), mode os.FileMode) error {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)
	err = func() error {
		for _, f := range entries {
			if dropCalc && f.Name == calcChainPart {
				continue
			}
			body, ok := rewritten[f.Name]
			if !ok && dropCalc && (f.Name == "[Content_Types].xml" || f.Name == "xl/_rels/workbook.xml.rels") {
				raw, err := readZipFile(open, f.Name)
				if err != nil {
					return err
				}
				if body, err = dropPartRef(f.Name, raw); err != nil {
					return err
				}
				ok = true
			}
			if !ok {
				if err := zw.Copy(f); err != nil {
					return err
				}
				continue
			}
			w, err := zw.Create(f.Name)
			if err != nil {
				return err
			}
			if _, err := w.Write(body); err != nil {
				return err
			}
		}
		return zw.Close()
	}()
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

func readZipFile(open func(string) (io.ReadCloser, error), name string) ([]byte, error) {
	r, err := open(name)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

// dropPartRef takes the calcChain's reference out of [Content_Types].xml or
// the workbook's relationships.
func dropPartRef(name string, src []byte) ([]byte, error) {
	contentTypes := name == "[Content_Types].xml"
	return rewriteXML(src, func(se xml.StartElement) bool {
		if contentTypes {
			return se.Name.Local == "Override" && strings.EqualFold(attrOf(se, "PartName"), "/"+calcChainPart)
		}
		return se.Name.Local == "Relationship" && strings.EqualFold(path.Base(attrOf(se, "Target")), "calcChain.xml")
	})
}

// rewriteXML drops the elements drop picks (with their content) and writes
// every other token as it came.
func rewriteXML(src []byte, drop func(xml.StartElement) bool) ([]byte, error) {
	dec := xml.NewDecoder(bytes.NewReader(src))
	var out bytes.Buffer
	enc := xml.NewEncoder(&out)
	open := 0
	for {
		t, err := dec.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if open > 0 {
			switch t.(type) {
			case xml.StartElement:
				open++
			case xml.EndElement:
				open--
			}
			continue
		}
		if se, ok := t.(xml.StartElement); ok && drop(se) {
			open = 1
			continue
		}
		if err := enc.EncodeToken(t); err != nil {
			return nil, err
		}
	}
	if err := enc.Flush(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// rewriteSheetXML applies edits to one sheet's XML: an edited cell is replaced
// (its style kept), a cell the row doesn't have is added, and a row the sheet
// doesn't have is created. Every other part of the sheet is written as it came.
// formulaGone reports an edited cell that held a formula.
func rewriteSheetXML(src []byte, edits []SheetEdit, dateXf []bool) ([]byte, bool, error) {
	sort.Slice(edits, func(i, j int) bool {
		if edits[i].Row != edits[j].Row {
			return edits[i].Row < edits[j].Row
		}
		return edits[i].Col < edits[j].Col
	})
	var editRows []int
	byRow := map[int][]SheetEdit{}
	for _, e := range edits {
		if len(byRow[e.Row]) == 0 {
			editRows = append(editRows, e.Row)
		}
		byRow[e.Row] = append(byRow[e.Row], e)
	}

	var out bytes.Buffer
	dec := xml.NewDecoder(bytes.NewReader(src))
	enc := xml.NewEncoder(&out)
	pfx := "" // the worksheet's prefix, for the cells added
	formulaGone := false
	depth := 0
	sheetDepth, rowDepth := -1, -1
	inRow := false
	rowNum, lastRow, lastCol := 0, 0, 0
	var pending []SheetEdit
	next := 0
	// newRows writes the edit rows before row n that the sheet doesn't have.
	newRows := func(n int) error {
		for next < len(editRows) && editRows[next] < n {
			if err := writeRow(enc, pfx, editRows[next], byRow[editRows[next]]); err != nil {
				return err
			}
			next++
		}
		return nil
	}

	for {
		tok, err := dec.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, false, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			consumed := false
			switch {
			case depth == 0: // the worksheet: its namespace for the cells added
				pfx = worksheetNS(t)
				err = enc.EncodeToken(t)
			case sheetDepth < 0 && t.Name.Local == "sheetData":
				sheetDepth = depth
				err = enc.EncodeToken(t)
			case sheetDepth >= 0 && !inRow && depth == sheetDepth+1 && t.Name.Local == "row":
				n := rowNumber(t, lastRow)
				if err = newRows(n); err != nil {
					return nil, false, err
				}
				for next < len(editRows) && editRows[next] <= n {
					next++ // the row is in the sheet: its cells are edited in place
				}
				inRow, rowNum, lastRow, lastCol = true, n, n, 0
				pending = append([]SheetEdit(nil), byRow[n]...)
				rowDepth = depth
				err = enc.EncodeToken(t)
			case inRow && depth == rowDepth+1 && t.Name.Local == "c":
				col := colIndex(attrOf(t, "r"), lastCol) + 1
				i := cellEdit(pending, col)
				if i < 0 {
					if col > lastCol {
						lastCol = col
					}
					err = enc.EncodeToken(t)
					break
				}
				consumed = true // the cell, read through, becomes the new one
				var f bool
				if f, err = skipElement(dec); err != nil {
					return nil, false, err
				}
				formulaGone = formulaGone || f
				style := attrOf(t, "s")
				isDate := false
				if x, e := strconv.Atoi(style); e == nil && x >= 0 && x < len(dateXf) {
					isDate = dateXf[x]
				}
				err = writeCell(enc, pfx, rowNum, col, pending[i].Text, style, isDate)
				pending = append(pending[:i], pending[i+1:]...)
			case t.Name.Local == "dimension" && attrOf(t, "ref") != "":
				t.Attr = setAttr(t.Attr, "ref", extendRef(attrOf(t, "ref"), edits))
				err = enc.EncodeToken(t)
			default:
				err = enc.EncodeToken(t)
			}
			if err != nil {
				return nil, false, err
			}
			if !consumed {
				depth++
			}
		case xml.EndElement:
			if inRow && depth-1 == rowDepth {
				for _, e := range pending {
					if err := writeCell(enc, pfx, rowNum, e.Col, e.Text, "", false); err != nil {
						return nil, false, err
					}
				}
				pending = nil
				inRow = false
			} else if sheetDepth >= 0 && depth-1 == sheetDepth {
				if err := newRows(sheetMaxRows + 1); err != nil {
					return nil, false, err
				}
				sheetDepth = -1
			}
			if err := enc.EncodeToken(t); err != nil {
				return nil, false, err
			}
			depth--
		default:
			if err := enc.EncodeToken(tok); err != nil {
				return nil, false, err
			}
		}
	}
	if err := enc.Flush(); err != nil {
		return nil, false, err
	}
	return out.Bytes(), formulaGone, nil
}

// worksheetNS is the namespace the sheet's cells go in: "" when the document
// uses a default namespace (the cells added inherit it), the URI when it uses a
// prefix, so a cell added to either stays in the spreadsheet namespace.
func worksheetNS(se xml.StartElement) string {
	if se.Name.Space == "" {
		return ""
	}
	for _, a := range se.Attr {
		if a.Name.Space == "xmlns" && a.Name.Local == se.Name.Space {
			return a.Value
		}
	}
	return ""
}

// skipElement reads through the end of the element just started and reports
// whether it held a formula.
func skipElement(dec *xml.Decoder) (bool, error) {
	open, formula := 1, false
	for open > 0 {
		t, err := dec.RawToken()
		if err != nil {
			return formula, err
		}
		switch x := t.(type) {
		case xml.StartElement:
			if x.Name.Local == "f" {
				formula = true
			}
			open++
		case xml.EndElement:
			open--
		}
	}
	return formula, nil
}

// writeRow writes a row the sheet didn't have, with its cells.
func writeRow(enc *xml.Encoder, pfx string, n int, edits []SheetEdit) error {
	any := false
	for _, e := range edits {
		if e.Text != "" {
			any = true
			break
		}
	}
	if !any {
		return nil
	}
	start := xml.StartElement{Name: xml.Name{Space: pfx, Local: "row"}, Attr: []xml.Attr{{Name: xml.Name{Local: "r"}, Value: strconv.Itoa(n)}}}
	if err := enc.EncodeToken(start); err != nil {
		return err
	}
	for _, e := range edits {
		if e.Text == "" {
			continue
		}
		if err := writeCell(enc, pfx, n, e.Col, e.Text, "", false); err != nil {
			return err
		}
	}
	return enc.EncodeToken(start.End())
}

// writeCell writes one cell: a number as a number, a date in a date cell as
// its serial, text inline, "" clears it (its style kept, so its formatting
// stays).
func writeCell(enc *xml.Encoder, pfx string, row, col int, text, style string, isDate bool) error {
	ref := colLetters(col-1) + strconv.Itoa(row)
	attrs := []xml.Attr{{Name: xml.Name{Local: "r"}, Value: ref}}
	if style != "" {
		attrs = append(attrs, xml.Attr{Name: xml.Name{Local: "s"}, Value: style})
	}
	start := xml.StartElement{Name: xml.Name{Space: pfx, Local: "c"}, Attr: attrs}
	if text == "" {
		if style == "" {
			return nil // the cell goes
		}
		if err := enc.EncodeToken(start); err != nil {
			return err
		}
		return enc.EncodeToken(start.End())
	}
	if v, ok := numberText(text); ok {
		if err := enc.EncodeToken(start); err != nil {
			return err
		}
		if err := enc.EncodeElement(v, xml.StartElement{Name: xml.Name{Space: pfx, Local: "v"}}); err != nil {
			return err
		}
		return enc.EncodeToken(start.End())
	}
	if isDate {
		if v, ok := dateSerial(text); ok {
			if err := enc.EncodeToken(start); err != nil {
				return err
			}
			if err := enc.EncodeElement(v, xml.StartElement{Name: xml.Name{Space: pfx, Local: "v"}}); err != nil {
				return err
			}
			return enc.EncodeToken(start.End())
		}
	}
	start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: "t"}, Value: "inlineStr"})
	if err := enc.EncodeToken(start); err != nil {
		return err
	}
	is := xml.StartElement{Name: xml.Name{Space: pfx, Local: "is"}}
	if err := enc.EncodeToken(is); err != nil {
		return err
	}
	t := xml.StartElement{Name: xml.Name{Space: pfx, Local: "t"}, Attr: []xml.Attr{{Name: xml.Name{Space: xmlSpaceNS, Local: "space"}, Value: "preserve"}}}
	if err := enc.EncodeElement(text, t); err != nil {
		return err
	}
	if err := enc.EncodeToken(is.End()); err != nil {
		return err
	}
	return enc.EncodeToken(start.End())
}

// numberText is a value Excel holds as a number ("007" and "1,234" stay text).
func numberText(s string) (string, bool) {
	t := strings.TrimSpace(s)
	if t == "" {
		return "", false
	}
	mant := t
	if i := strings.IndexAny(mant, "eE"); i >= 0 {
		if _, err := strconv.Atoi(mant[i+1:]); err != nil {
			return "", false
		}
		mant = mant[:i]
	}
	mant = strings.TrimPrefix(mant, "-")
	intPart, frac := mant, ""
	if i := strings.IndexByte(mant, '.'); i >= 0 {
		intPart, frac = mant[:i], mant[i+1:]
	}
	if intPart == "" && frac == "" {
		return "", false
	}
	for _, r := range intPart + frac {
		if r < '0' || r > '9' {
			return "", false
		}
	}
	if len(intPart) > 1 && intPart[0] == '0' {
		return "", false
	}
	if len(intPart) > 15 { // more digits than Excel keeps
		return "", false
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return "", false
	}
	return strconv.FormatFloat(f, 'g', -1, 64), true
}

var sheetEpoch = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)

// dateSerial is a date or a time typed into a date cell, as Excel's number.
func dateSerial(s string) (string, bool) {
	t := strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if d, err := time.ParseInLocation(layout, t, time.UTC); err == nil {
			secs := math.Round(d.Sub(sheetEpoch).Hours() / 24 * 86400)
			return strconv.FormatFloat(secs/86400, 'g', -1, 64), true
		}
	}
	if d, err := time.Parse("15:04:05", t); err == nil {
		secs := float64(d.Hour()*3600 + d.Minute()*60 + d.Second())
		return strconv.FormatFloat(secs/86400, 'g', -1, 64), true
	}
	return "", false
}

// rowNumber is a row's number (1-based): its r attribute, else the one after last.
func rowNumber(se xml.StartElement, last int) int {
	if v, ok := attrOK(se, "r"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			return n
		}
	}
	return last + 1
}

// extendRef grows a sheet's dimension to hold the edited cells (A1 → A1:B5).
func extendRef(ref string, edits []SheetEdit) string {
	first, lastCell := ref, ref
	if i := strings.IndexByte(ref, ':'); i >= 0 {
		first, lastCell = ref[:i], ref[i+1:]
	}
	minRow, minCol := refCell(first)
	maxRow, maxCol := refCell(lastCell)
	if minRow == 0 || maxRow == 0 {
		return ref
	}
	if minRow > maxRow {
		minRow, maxRow = maxRow, minRow
	}
	if minCol > maxCol {
		minCol, maxCol = maxCol, minCol
	}
	for _, e := range edits {
		if e.Row > maxRow {
			maxRow = e.Row
		}
		if e.Col > maxCol {
			maxCol = e.Col
		}
	}
	return colLetters(minCol-1) + strconv.Itoa(minRow) + ":" + colLetters(maxCol-1) + strconv.Itoa(maxRow)
}

// refCell is a cell reference's place (1-based; 0,0 when it isn't one).
func refCell(ref string) (row, col int) {
	i := 0
	for i < len(ref) && ref[i] >= 'A' && ref[i] <= 'Z' {
		i++
	}
	if i == 0 || i == len(ref) {
		return 0, 0
	}
	n, err := strconv.Atoi(ref[i:])
	if err != nil || n < 1 {
		return 0, 0
	}
	return n, colIndex(ref[:i], 0) + 1
}

// attrOf is a start element's attribute, "" when it isn't there.
func attrOf(se xml.StartElement, name string) string {
	v, _ := attrOK(se, name)
	return v
}

func attrOK(se xml.StartElement, name string) (string, bool) {
	for _, a := range se.Attr {
		if a.Name.Local == name && a.Name.Space == "" {
			return a.Value, true
		}
	}
	return "", false
}

// setAttr returns attrs with name set to value.
func setAttr(attrs []xml.Attr, name, value string) []xml.Attr {
	out := append([]xml.Attr(nil), attrs...)
	for i := range out {
		if out[i].Name.Local == name && out[i].Name.Space == "" {
			out[i].Value = value
			return out
		}
	}
	return append(out, xml.Attr{Name: xml.Name{Local: name}, Value: value})
}

// cellEdit is the place of the edit that sets a column (-1: none).
func cellEdit(edits []SheetEdit, col int) int {
	for i, e := range edits {
		if e.Col == col {
			return i
		}
	}
	return -1
}
