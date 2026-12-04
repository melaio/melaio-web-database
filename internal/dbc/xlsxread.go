package dbc

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

// Reading an XLSX file to import: its sheets, one of them row by row (the
// sheet's XML streamed), text from the shared strings or inline, numbers as
// written, a number in a date format as a date (with its time when it has one).

func (s *source) xlsx(o *ImportOpts) error {
	b, err := openXLSX(o.Path)
	if err != nil {
		return err
	}
	s.close = b.Close
	for _, sh := range b.sheets {
		s.sheets = append(s.sheets, sh.Name)
	}
	sh, err := b.pick(o.Sheet)
	if err != nil {
		return err
	}
	o.Sheet = sh.Name
	r, err := b.open(sh.Part)
	if err != nil {
		return err
	}
	s.close = func() error { r.Close(); return b.Close() }
	dec := xml.NewDecoder(r)
	// readRow is the next row with a value in it (its cells placed by their reference; a missing one nil).
	readRow := func() ([]any, error) {
		for {
			t, err := dec.Token()
			if err != nil {
				return nil, err
			}
			se, ok := t.(xml.StartElement)
			if !ok || se.Name.Local != "row" {
				continue
			}
			var row []any
			filled := false
			for done := false; !done; {
				t, err := dec.Token()
				if err != nil {
					if err == io.EOF {
						err = io.ErrUnexpectedEOF
					}
					return nil, err
				}
				switch x := t.(type) {
				case xml.StartElement:
					if x.Name.Local != "c" {
						if err := dec.Skip(); err != nil {
							return nil, err
						}
						continue
					}
					var c xcell
					if err := dec.DecodeElement(&c, &x); err != nil {
						return nil, err
					}
					i := colIndex(c.R, len(row))
					for len(row) <= i {
						row = append(row, nil)
					}
					if v := c.value(b.shared, b.dateXf); v != nil {
						row[i], filled = v, true
					}
				case xml.EndElement:
					done = x.Name.Local == "row"
				}
			}
			if filled {
				return row, nil
			}
		}
	}
	first, err := readRow()
	if err == io.EOF {
		return errors.New("the sheet is empty")
	}
	if err != nil {
		return err
	}
	var pending []any
	if o.NoHeader {
		pending = first
		for i := range first {
			s.cols = append(s.cols, fmt.Sprintf("col%d", i+1))
		}
	} else {
		names := make([]string, len(first))
		for i, v := range first {
			if t, ok := v.(string); ok {
				names[i] = t
			}
		}
		s.cols = headerNames(names)
	}
	s.next = func() ([]any, error) {
		rec := pending
		pending = nil
		if rec == nil {
			var err error
			if rec, err = readRow(); err != nil {
				return nil, err
			}
		}
		row := make([]any, len(s.cols)) // a long row's extra cells are left out
		copy(row, rec)
		return row, nil
	}
	return nil
}

// xcell is a sheet's <c>: its reference (B3), type (s: a shared string,
// inlineStr, b: a boolean, str: a formula's text, e: an error), style, value.
type xcell struct {
	R  string `xml:"r,attr"`
	T  string `xml:"t,attr"`
	S  int    `xml:"s,attr"`
	V  string `xml:"v"`
	IS struct {
		T string `xml:"t"`
		R []struct {
			T string `xml:"t"`
		} `xml:"r"`
	} `xml:"is"`
}

func (c xcell) value(shared []string, dateXf []bool) any {
	switch c.T {
	case "s":
		if i, err := strconv.Atoi(strings.TrimSpace(c.V)); err == nil && i >= 0 && i < len(shared) {
			return shared[i]
		}
		return nil
	case "inlineStr":
		t := c.IS.T
		for _, r := range c.IS.R {
			t += r.T
		}
		return t
	case "b":
		if strings.TrimSpace(c.V) == "1" {
			return "true"
		}
		return "false"
	case "str", "e":
		return c.V
	}
	if c.V == "" {
		return nil
	}
	if c.S >= 0 && c.S < len(dateXf) && dateXf[c.S] {
		if f, err := strconv.ParseFloat(c.V, 64); err == nil {
			return excelDate(f)
		}
	}
	return c.V
}

// colIndex is a cell reference's column (B3: 1); none: the next one.
func colIndex(ref string, next int) int {
	n := 0
	for _, r := range ref {
		if r < 'A' || r > 'Z' {
			break
		}
		n = n*26 + int(r-'A'+1)
	}
	if n == 0 {
		return next
	}
	return n - 1
}

// sharedStrings reads the workbook's text table (none: every text is inline).
func sharedStrings(open func(string) (io.ReadCloser, error)) ([]string, error) {
	r, err := open("xl/sharedStrings.xml")
	if err != nil {
		return nil, nil
	}
	defer r.Close()
	dec := xml.NewDecoder(r)
	var out []string
	var cur strings.Builder
	inSI, inT := false, false
	for {
		t, err := dec.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		switch x := t.(type) {
		case xml.StartElement:
			switch x.Name.Local {
			case "si":
				inSI = true
				cur.Reset()
			case "t":
				inT = inSI
			case "rPh": // a phonetic hint, not the text
				if err := dec.Skip(); err != nil {
					return nil, err
				}
			}
		case xml.EndElement:
			switch x.Name.Local {
			case "si":
				out = append(out, cur.String())
				inSI = false
			case "t":
				inT = false
			}
		case xml.CharData:
			if inT {
				cur.Write(x)
			}
		}
	}
}

// dateCode: a number format that shows a date or a time (y, d or h outside
// quoted text and [colors]).
func dateCode(code string) bool {
	if code == "" {
		return false
	}
	var b strings.Builder
	quoted, bracket := false, false
	for _, r := range code {
		switch {
		case r == '"':
			quoted = !quoted
		case quoted:
		case r == '[':
			bracket = true
		case r == ']':
			bracket = false
		case bracket:
		default:
			b.WriteRune(r)
		}
	}
	return strings.ContainsAny(strings.ToLower(b.String()), "ydh")
}

// excelDate is a date serial (days since 1899-12-30) as text: a date, a date
// with its time, or a time alone (under one day).
func excelDate(f float64) string {
	secs := math.Round(f * 86400)
	t := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).Add(time.Duration(secs) * time.Second)
	switch {
	case f < 1:
		return t.Format("15:04:05")
	case math.Mod(secs, 86400) == 0:
		return t.Format("2006-01-02")
	}
	return t.Format("2006-01-02 15:04:05")
}
