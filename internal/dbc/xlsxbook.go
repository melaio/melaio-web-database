package dbc

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// An XLSX workbook opened for reading: its zip parts, its sheets in order
// (each with the part it lives in), its shared text and which cell styles mean
// a date. The Files tab reads a sheet through it, and the Database tool
// imports one.

type xlsxSheet struct {
	Name string
	Part string
}

type xlsxBook struct {
	z      *zip.ReadCloser
	files  map[string]*zip.File
	sheets []xlsxSheet
	shared []string
	dateXf []bool
}

// openXLSX reads the workbook's sheet list, its shared strings and its date
// styles. A sheet's rows are read later, one at a time.
func openXLSX(file string) (*xlsxBook, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return nil, fmt.Errorf("this isn't an XLSX file: %w", err)
	}
	b := &xlsxBook{z: z, files: map[string]*zip.File{}}
	for _, f := range z.File {
		b.files[f.Name] = f
	}
	if b.sheets, err = workbookSheets(b.open); err != nil {
		z.Close()
		return nil, err
	}
	if b.shared, err = sharedStrings(b.open); err != nil {
		z.Close()
		return nil, err
	}
	if b.dateXf, err = dateStyles(b.open); err != nil {
		z.Close()
		return nil, err
	}
	return b, nil
}

func (b *xlsxBook) Close() error { return b.z.Close() }

func (b *xlsxBook) open(name string) (io.ReadCloser, error) {
	f := b.files[name]
	if f == nil {
		return nil, fmt.Errorf("the file has no %s — is it an XLSX workbook?", name)
	}
	return f.Open()
}

// parsePart decodes one part into v (need: it must be there).
func parsePart(open func(string) (io.ReadCloser, error), name string, v any, need bool) error {
	r, err := open(name)
	if err != nil {
		if need {
			return err
		}
		return nil
	}
	defer r.Close()
	return xml.NewDecoder(r).Decode(v)
}

// workbookSheets reads the workbook's sheets, each with the part it lives in
// (sheet1.xml, unless the workbook's relationships say otherwise).
func workbookSheets(open func(string) (io.ReadCloser, error)) ([]xlsxSheet, error) {
	var wb struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			RID  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := parsePart(open, "xl/workbook.xml", &wb, true); err != nil {
		return nil, err
	}
	if len(wb.Sheets) == 0 {
		return nil, errors.New("the workbook has no sheets")
	}
	var rels struct {
		Rels []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := parsePart(open, "xl/_rels/workbook.xml.rels", &rels, false); err != nil {
		return nil, err
	}
	out := make([]xlsxSheet, len(wb.Sheets))
	for i, sh := range wb.Sheets {
		part := fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1)
		for _, r := range rels.Rels {
			if r.ID != sh.RID {
				continue
			}
			if strings.HasPrefix(r.Target, "/") {
				part = strings.TrimPrefix(r.Target, "/")
			} else {
				part = path.Join("xl", r.Target)
			}
		}
		out[i] = xlsxSheet{Name: sh.Name, Part: part}
	}
	return out, nil
}

// pick finds a sheet by name ("" = the first).
func (b *xlsxBook) pick(name string) (xlsxSheet, error) {
	if name == "" {
		return b.sheets[0], nil
	}
	for _, sh := range b.sheets {
		if sh.Name == name {
			return sh, nil
		}
	}
	return xlsxSheet{}, fmt.Errorf("the workbook has no sheet %q", name)
}

// dateStyles marks the cell styles that show a date or a time.
func dateStyles(open func(string) (io.ReadCloser, error)) ([]bool, error) {
	var styles struct {
		NumFmts []struct {
			ID   int    `xml:"numFmtId,attr"`
			Code string `xml:"formatCode,attr"`
		} `xml:"numFmts>numFmt"`
		Xfs []struct {
			ID int `xml:"numFmtId,attr"`
		} `xml:"cellXfs>xf"`
	}
	if err := parsePart(open, "xl/styles.xml", &styles, false); err != nil {
		return nil, err
	}
	codes := map[int]string{}
	for _, f := range styles.NumFmts {
		codes[f.ID] = f.Code
	}
	dateXf := make([]bool, len(styles.Xfs)) // by a cell's style: a date format
	for i, x := range styles.Xfs {
		dateXf[i] = (x.ID >= 14 && x.ID <= 22) || (x.ID >= 45 && x.ID <= 47) || dateCode(codes[x.ID])
	}
	return dateXf, nil
}
