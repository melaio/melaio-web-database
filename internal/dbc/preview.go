package dbc

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

// PreviewLimit is how many rows a preview of an UPDATE or a DELETE shows.
const PreviewLimit = 200

// PreviewDML turns one UPDATE or DELETE into the SELECT of the rows it would
// touch — an UPDATE with each new value beside them ("status (new)") — so
// they can be looked at before it runs. Nothing runs here. Words are read as
// Classify reads them: outside strings, comments and parentheses.
func PreviewDML(text, driver string) (string, error) {
	if driver == MongoDB || driver == ClickHouse {
		return "", errors.New("a preview of the rows is for UPDATE and DELETE in PostgreSQL, MySQL and SQLite")
	}
	sts := Split(text, driver)
	if len(sts) != 1 {
		return "", errors.New("pick one UPDATE or DELETE to preview — select it, or put the caret in it")
	}
	st := strings.TrimSpace(stripLead(sts[0], driver))
	b := blank(st, driver)
	ws := topWords(b)
	if len(ws) == 0 {
		return "", errors.New("only an UPDATE or a DELETE can be previewed")
	}
	// find: where the first of words is, from after on (-1: nowhere); end: or the end.
	find := func(after int, words ...string) int {
		for _, t := range ws {
			if t.at >= after && slices.Contains(words, t.w) {
				return t.at
			}
		}
		return -1
	}
	end := func(after int, words ...string) int {
		if i := find(after, words...); i >= 0 {
			return i
		}
		return len(st)
	}
	sub := func(a, z int) string { return strings.TrimSpace(st[a:z]) }
	starts := func(at int, w string) bool { return at < len(st) && strings.HasPrefix(strings.ToUpper(st[at:]), w) }
	// tail: WHERE, ORDER BY, LIMIT as they are (RETURNING dropped), with a LIMIT when there's none.
	tail := func(rest int) string {
		z := end(rest, "RETURNING")
		part := sub(rest, z)
		if l := find(rest, "LIMIT"); l < 0 || l >= z {
			part = strings.TrimSpace(part + " LIMIT " + strconv.Itoa(PreviewLimit))
		}
		return " " + part
	}
	head := ws[0]
	switch head.w {
	case "UPDATE":
		set := find(head.at+len(head.w), "SET")
		if set < 0 {
			return "", errors.New("an UPDATE without SET")
		}
		setEnd := end(set+3, "FROM", "WHERE", "RETURNING", "ORDER", "LIMIT")
		cols := []string{"*"}
		for _, r := range splitTop(b, set+3, setEnd, ',') {
			eq := strings.IndexByte(b[r[0]:r[1]], '=')
			if eq < 0 {
				continue
			}
			col, expr := sub(r[0], r[0]+eq), sub(r[0]+eq+1, r[1])
			if strings.HasPrefix(col, "(") || expr == "" { // (a, b) = (…): the rows still show, without the new values
				continue
			}
			name := strings.Trim(col[strings.LastIndexByte(col, '.')+1:], "\"`")
			cols = append(cols, expr+" AS "+quoteName(driver, name+" (new)"))
		}
		from, rest := sub(head.at+len(head.w), set), setEnd
		if starts(setEnd, "FROM") { // PostgreSQL's UPDATE … FROM: those tables join in
			z := end(setEnd+4, "WHERE", "RETURNING", "ORDER", "LIMIT")
			from, rest = from+", "+sub(setEnd+4, z), z
		}
		return "SELECT " + strings.Join(cols, ", ") + " FROM " + from + tail(rest), nil
	case "DELETE":
		f := find(head.at+len(head.w), "FROM")
		if f < 0 {
			return "", errors.New("a DELETE without FROM")
		}
		z := end(f+4, "USING", "WHERE", "RETURNING", "ORDER", "LIMIT")
		from, rest := sub(f+4, z), z
		if starts(z, "USING") { // PostgreSQL's DELETE … USING
			u := end(z+5, "WHERE", "RETURNING", "ORDER", "LIMIT")
			from, rest = from+", "+sub(z+5, u), u
		}
		return "SELECT * FROM " + from + tail(rest), nil
	}
	return "", errors.New("only an UPDATE or a DELETE can be previewed")
}

type word struct {
	w  string
	at int
}

func wordStart(c byte) bool { return c == '_' || (c|0x20 >= 'a' && c|0x20 <= 'z') }
func wordByte(c byte) bool  { return wordStart(c) || c == '$' || (c >= '0' && c <= '9') }

// topWords are a blanked statement's words outside parentheses, upper case, with where each starts.
func topWords(b string) []word {
	var out []word
	depth := 0
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c == '(':
			depth++
			i++
		case c == ')':
			depth--
			i++
		case wordStart(c) && (i == 0 || !wordByte(b[i-1])):
			j := i
			for j < len(b) && wordByte(b[j]) {
				j++
			}
			if depth == 0 {
				out = append(out, word{strings.ToUpper(b[i:j]), i})
			}
			i = j
		default:
			i++
		}
	}
	return out
}

// splitTop cuts b[from:to] at sep outside parentheses: the parts' ranges.
func splitTop(b string, from, to int, sep byte) [][2]int {
	var out [][2]int
	depth, start := 0, from
	for i := from; i < to; i++ {
		switch b[i] {
		case '(':
			depth++
		case ')':
			depth--
		case sep:
			if depth == 0 {
				out = append(out, [2]int{start, i})
				start = i + 1
			}
		}
	}
	return append(out, [2]int{start, to})
}

// quoteName quotes a column's name as the engine does.
func quoteName(driver, name string) string {
	if driver == MySQL || driver == ClickHouse {
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
