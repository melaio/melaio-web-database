// SPDX-License-Identifier: Apache-2.0

package dbc

import (
	"regexp"
	"strings"
)

var (
	selectWordRe = regexp.MustCompile(`\bselect\b`)
	fromWordRe   = regexp.MustCompile(`\bfrom\b`)
	manyTablesRe = regexp.MustCompile(`\b(join|union|intersect|except|lateral)\b`)
)

// SingleTable is the one table a SELECT reads, when it reads exactly one and
// nothing else: no join, set operation, subquery, CTE, second table in FROM
// or table function. schema is "" when the statement doesn't name one; a
// quoted name comes unquoted. ok is false for anything else, so a caller
// that shapes a table's results (spec P5) leaves other statements alone.
func SingleTable(stmt, driver string) (schema, table string, ok bool) {
	s := strings.TrimSpace(stripLead(stmt, driver))
	b := strings.ToLower(blank(s, driver)) // same length as s: quotes and comments blanked
	if !strings.HasPrefix(b, "select") || len(selectWordRe.FindAllStringIndex(b, -1)) != 1 || manyTablesRe.MatchString(b) {
		return "", "", false
	}
	froms := fromWordRe.FindAllStringIndex(b, -1)
	if len(froms) != 1 {
		return "", "", false
	}
	i := froms[0][1]
	for i < len(s) && strings.IndexByte(" \t\r\n", s[i]) >= 0 {
		i++
	}
	var parts []string
	for {
		if i >= len(s) {
			return "", "", false
		}
		switch c := s[i]; c {
		case '"', '`', '[':
			end := c
			if c == '[' {
				end = ']'
			}
			j := strings.IndexByte(s[i+1:], end)
			if j < 0 {
				return "", "", false
			}
			next := i + 1 + j + 1
			if next < len(s) && s[next] == end { // a doubled quote inside the name: not worth guessing
				return "", "", false
			}
			parts = append(parts, s[i+1:i+1+j])
			i = next
		default:
			j := i
			for j < len(s) && identByte(s[j]) {
				j++
			}
			if j == i {
				return "", "", false
			}
			parts = append(parts, s[i:j])
			i = j
		}
		if i < len(s) && s[i] == '.' {
			i++
			continue
		}
		break
	}
	rest := strings.TrimLeft(b[i:], " \t\r\n")
	if strings.HasPrefix(rest, ",") || strings.HasPrefix(rest, "(") {
		return "", "", false // a second table, or a table function
	}
	table = parts[len(parts)-1]
	if len(parts) >= 2 {
		schema = parts[len(parts)-2]
	}
	return schema, table, true
}

func identByte(c byte) bool {
	return c == '_' || c == '$' || c >= 0x80 || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') || ('0' <= c && c <= '9')
}
