package dbc

import (
	"archive/zip"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// An XLSX file (Office Open XML, one sheet) written as the rows come — the
// sheet streams into the zip, so a million rows stay flat in memory. Text is
// inline (no shared strings); the header row is bold and frozen.

const (
	xlsxMaxRows = 1 << 20 // the rows a sheet holds, the header's included
	xlsxMaxCell = 32767   // the characters a cell holds
	xlsxNS      = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	xlsxRels    = "http://schemas.openxmlformats.org/package/2006/relationships"
	xlsxRel     = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	xmlHead     = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
)

// fullWhy: an export cut at the sheet's last row.
const fullWhy = "an XLSX sheet holds 1,048,575 rows — export as CSV for all of them"

var xlsxParts = [...][2]string{
	{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
		`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>` +
		`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` +
		`</Types>`},
	{"_rels/.rels", `<Relationships xmlns="` + xlsxRels + `"><Relationship Id="rId1" Type="` + xlsxRel + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
	{"xl/workbook.xml", `<workbook xmlns="` + xlsxNS + `" xmlns:r="` + xlsxRel + `"><sheets><sheet name="{sheet}" sheetId="1" r:id="rId1"/></sheets></workbook>`},
	{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="` + xlsxRels + `">` +
		`<Relationship Id="rId1" Type="` + xlsxRel + `/worksheet" Target="worksheets/sheet1.xml"/>` +
		`<Relationship Id="rId2" Type="` + xlsxRel + `/styles" Target="styles.xml"/>` +
		`</Relationships>`},
	{"xl/styles.xml", `<styleSheet xmlns="` + xlsxNS + `">` +
		`<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>` +
		`<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>` +
		`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
		`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
		`<cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/></cellXfs>` +
		`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>` +
		`</styleSheet>`},
}

type xlsxSink struct {
	z    *zip.Writer
	w    io.Writer // the sheet
	cols []string  // the columns' letters
	n    int       // rows written, the header's included
	b    []byte
}

// newXLSX starts the file: its parts, then the sheet (named sheet), open for rows.
func newXLSX(w io.Writer, sheet string) (*xlsxSink, error) {
	z := zip.NewWriter(w)
	for _, p := range xlsxParts {
		body := p[1]
		if p[0] == "xl/workbook.xml" {
			body = strings.Replace(body, "{sheet}", string(appendXML(nil, sheetName(sheet))), 1)
		}
		f, err := z.Create(p[0])
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(f, xmlHead+body); err != nil {
			return nil, err
		}
	}
	f, err := z.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return nil, err
	}
	_, err = io.WriteString(f, xmlHead+`<worksheet xmlns="`+xlsxNS+`"><sheetViews><sheetView workbookViewId="0">`+
		`<pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><sheetData>`)
	return &xlsxSink{z: z, w: f}, err
}

func (s *xlsxSink) head(cols []ResultCol) error {
	s.cols = make([]string, len(cols))
	names := make([]any, len(cols))
	for i, c := range cols {
		s.cols[i], names[i] = colLetters(i), c.Name
	}
	return s.write(names, ` s="1"`)
}

func (s *xlsxSink) row(vals []any) error {
	if s.n >= xlsxMaxRows {
		return errFull
	}
	return s.write(vals, "")
}

// write adds a row: numbers and booleans as such, text inline, NULL an empty cell.
func (s *xlsxSink) write(vals []any, style string) error {
	s.n++
	r := strconv.Itoa(s.n)
	b := append(s.b[:0], `<row r="`...)
	b = append(append(b, r...), `">`...)
	for i, v := range vals {
		ref := s.cols[i] + r
		switch x := v.(type) {
		case nil:
			continue
		case int64:
			b = append(b, `<c r="`+ref+`"`+style+`><v>`...)
			b = append(strconv.AppendInt(b, x, 10), `</v></c>`...)
		case float64:
			b = append(b, `<c r="`+ref+`"`+style+`><v>`...)
			b = append(strconv.AppendFloat(b, x, 'g', -1, 64), `</v></c>`...)
		case bool:
			v := "0"
			if x {
				v = "1"
			}
			b = append(b, `<c r="`+ref+`" t="b"`+style+`><v>`+v+`</v></c>`...)
		default:
			b = append(b, `<c r="`+ref+`" t="inlineStr"`+style+`><is><t xml:space="preserve">`...)
			b = append(appendXML(b, clipRunes(plainText(v), xlsxMaxCell)), `</t></is></c>`...)
		}
	}
	s.b = append(b, `</row>`...)
	_, err := s.w.Write(s.b)
	return err
}

func (s *xlsxSink) end() error {
	if _, err := io.WriteString(s.w, `</sheetData></worksheet>`); err != nil {
		return err
	}
	return s.z.Close()
}

// colLetters is a column's name: A … Z, AA, AB …
func colLetters(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

// appendXML escapes text for XML; characters XML can't hold become U+FFFD.
func appendXML(b []byte, s string) []byte {
	for _, r := range s {
		switch {
		case r == '<':
			b = append(b, "&lt;"...)
		case r == '>':
			b = append(b, "&gt;"...)
		case r == '&':
			b = append(b, "&amp;"...)
		case r == '"':
			b = append(b, "&quot;"...)
		case r == '\t' || r == '\n' || r == '\r' || r >= 0x20 && r != utf8.RuneError && r != 0xFFFE && r != 0xFFFF:
			b = utf8.AppendRune(b, r)
		default:
			b = utf8.AppendRune(b, utf8.RuneError)
		}
	}
	return b
}

// clipRunes is s cut at n characters.
func clipRunes(s string, n int) string {
	i := 0
	for j := range s {
		if i == n {
			return s[:j]
		}
		i++
	}
	return s
}

// sheetName is a name Excel takes for a sheet: at most 31 characters, none of []:*?/\.
func sheetName(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\`, r) {
			return '_'
		}
		return r
	}, s)
	s = strings.Trim(clipRunes(strings.Trim(s, "'"), 31), "'")
	if strings.TrimSpace(s) == "" {
		return "Sheet1"
	}
	return s
}
