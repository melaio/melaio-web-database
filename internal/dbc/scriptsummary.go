package dbc

import (
	"sort"
	"strings"
)

// A script's audit note describes its work, never its text: the kinds of
// statements it holds and the objects they name. Literals, values and file
// paths never reach it, so an audit row can't leak what a dump carries.

const (
	// maxScriptHead is how much of one statement the summary reads.
	maxScriptHead = 512
	// maxScriptObjects is how many object names an audit note keeps.
	maxScriptObjects = 20
	// maxScriptObjectLen caps one object name.
	maxScriptObjectLen = 64
	// maxScriptKindLen caps a keyword used as a statement kind.
	maxScriptKindLen = 16
)

// ScriptKind counts the statements of one kind in a script.
type ScriptKind struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// summarizeStatements returns the kinds in stmts and the objects they touch,
// both capped and sorted. It never reads past a statement's leading keywords.
func summarizeStatements(stmts []string, driver string) ([]ScriptKind, []string) {
	counts := make(map[string]int)
	objects := make(map[string]struct{})
	for _, st := range stmts {
		kind, object := classifyStatement(st, driver)
		if kind == "" {
			continue
		}
		counts[kind]++
		if object != "" {
			objects[object] = struct{}{}
		}
	}
	return sortedKinds(counts), sortedObjects(objects)
}

func sortedKinds(counts map[string]int) []ScriptKind {
	out := make([]ScriptKind, 0, len(counts))
	for kind, n := range counts {
		out = append(out, ScriptKind{Kind: kind, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

func sortedObjects(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	if len(out) > maxScriptObjects {
		out = out[:maxScriptObjects]
	}
	return out
}

var createKinds = map[string]bool{
	"TABLE": true, "INDEX": true, "VIEW": true, "SCHEMA": true, "DATABASE": true,
	"SEQUENCE": true, "FUNCTION": true, "PROCEDURE": true, "TRIGGER": true,
	"TYPE": true, "EXTENSION": true, "ROLE": true, "USER": true, "POLICY": true,
	"DOMAIN": true, "PUBLICATION": true, "SUBSCRIPTION": true,
}

var alterKinds = map[string]bool{
	"TABLE": true, "INDEX": true, "VIEW": true, "SCHEMA": true, "DATABASE": true,
	"SEQUENCE": true, "FUNCTION": true, "PROCEDURE": true, "TRIGGER": true,
	"TYPE": true, "EXTENSION": true, "ROLE": true, "USER": true, "POLICY": true,
	"DOMAIN": true,
}

// classifyStatement names one statement's kind and the first object it names.
// Only the statement's leading keywords are looked at.
func classifyStatement(st, driver string) (kind, object string) {
	head := strings.TrimLeft(stripLead(st, driver), "( \t\r\n")
	toks := scriptTokens(head)
	if len(toks) == 0 {
		return "", ""
	}
	if !toks[0].ident || toks[0].quoted {
		return "OTHER", ""
	}
	word := func(i int) string {
		if i < 0 || i >= len(toks) || !toks[i].ident || toks[i].quoted {
			return ""
		}
		return strings.ToUpper(toks[i].text)
	}
	switch word(0) {
	case "CREATE":
		i := skipScriptWords(toks, 1, "OR", "REPLACE", "ALTER")
		i = skipScriptWords(toks, i, "UNIQUE", "TEMP", "TEMPORARY", "UNLOGGED", "GLOBAL", "LOCAL", "VIRTUAL", "EXTERNAL")
		mat := word(i) == "MATERIALIZED"
		if mat {
			i++
		}
		k := word(i)
		if createKinds[k] {
			kind = "CREATE " + k
			if mat && k == "VIEW" {
				kind = "CREATE MATERIALIZED VIEW"
			}
			i++
		} else {
			kind = "CREATE"
		}
		i = skipScriptWords(toks, i, "CONCURRENTLY", "IF", "NOT", "EXISTS")
		object = objectAt(toks, i)
	case "DROP":
		i := skipScriptWords(toks, 1, "TEMP", "TEMPORARY")
		k := word(i)
		if createKinds[k] {
			kind = "DROP " + k
			i++
		} else {
			kind = "DROP"
		}
		i = skipScriptWords(toks, i, "CONCURRENTLY", "IF", "EXISTS")
		object = objectAt(toks, i)
	case "ALTER":
		i := 1
		k := word(i)
		known := alterKinds[k]
		if known {
			kind = "ALTER " + k
			i++
		} else {
			kind = "ALTER"
		}
		i = skipScriptWords(toks, i, "IF", "EXISTS", "ONLY", "COLUMN")
		if known {
			object = objectAt(toks, i)
		}
	case "INSERT":
		i := skipScriptWords(toks, 1, "OR", "REPLACE", "IGNORE", "INTO")
		kind = "INSERT"
		object = objectAt(toks, i)
	case "UPDATE":
		i := skipScriptWords(toks, 1, "OR", "ROLLBACK", "ABORT", "REPLACE", "FAIL", "IGNORE", "LOW_PRIORITY", "DELAYED", "HIGH_PRIORITY")
		kind = "UPDATE"
		object = objectAt(toks, i)
	case "DELETE":
		i := skipScriptWords(toks, 1, "LOW_PRIORITY", "QUICK", "IGNORE", "FROM")
		kind = "DELETE"
		object = objectAt(toks, i)
	case "TRUNCATE":
		i := skipScriptWords(toks, 1, "TABLE", "ONLY", "TEMP", "TEMPORARY", "IF", "EXISTS")
		kind = "TRUNCATE"
		object = objectAt(toks, i)
	case "MERGE":
		i := skipScriptWords(toks, 1, "INTO")
		kind = "MERGE"
		object = objectAt(toks, i)
	case "COPY":
		kind = "COPY"
		object = objectAt(toks, 1)
	case "SELECT", "WITH", "VALUES", "TABLE", "SHOW", "EXPLAIN", "DESCRIBE", "DESC",
		"PRAGMA", "SET", "RESET", "USE", "GRANT", "REVOKE", "COMMENT", "RENAME",
		"CALL", "DO", "BEGIN", "COMMIT", "ROLLBACK", "START", "SAVEPOINT",
		"RELEASE", "END", "ANALYZE", "VACUUM", "REINDEX", "CLUSTER", "REFRESH",
		"LOCK", "UNLOCK":
		kind = word(0)
	default:
		if u := word(0); len(u) <= maxScriptKindLen {
			kind = u
		} else {
			kind = "OTHER"
		}
	}
	return kind, object
}

// skipScriptWords moves past any of words at i, in any order.
func skipScriptWords(toks []scriptToken, i int, words ...string) int {
	for i < len(toks) && toks[i].ident && !toks[i].quoted {
		u := strings.ToUpper(toks[i].text)
		found := false
		for _, w := range words {
			if u == w {
				found = true
				break
			}
		}
		if !found {
			return i
		}
		i++
	}
	return i
}

// objectAt reads a possibly schema-qualified name at i; quotes are identifiers,
// never literals.
func objectAt(toks []scriptToken, i int) string {
	if i >= len(toks) || !toks[i].ident || toks[i].text == "" {
		return ""
	}
	parts := []string{toks[i].text}
	i++
	for i+1 < len(toks) && !toks[i].ident && toks[i].text == "." && toks[i+1].ident {
		parts = append(parts, toks[i+1].text)
		i += 2
	}
	name := strings.Join(parts, ".")
	if r := []rune(name); len(r) > maxScriptObjectLen {
		return string(r[:maxScriptObjectLen]) + "…"
	}
	return name
}

type scriptToken struct {
	text   string
	ident  bool // a word or a quoted identifier
	quoted bool
}

// scriptTokens cuts the head of a statement into words, quoted identifiers and
// single punctuation marks. A single-quoted literal is skipped whole, so a
// value can never become a token.
func scriptTokens(s string) []scriptToken {
	if len(s) > maxScriptHead {
		s = s[:maxScriptHead]
	}
	var out []scriptToken
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case c == '\'':
			i = skipScriptString(s, i)
		case c == '"' || c == '`' || c == '[':
			closing := byte('"')
			if c == '`' {
				closing = '`'
			}
			if c == '[' {
				closing = ']'
			}
			j := strings.IndexByte(s[i+1:], closing)
			if j < 0 {
				out = append(out, scriptToken{text: s[i+1:], ident: true, quoted: true})
				return out
			}
			out = append(out, scriptToken{text: s[i+1 : i+1+j], ident: true, quoted: true})
			i += j + 2
		case scriptWordStart(c):
			j := i + 1
			for j < len(s) && scriptWordPart(s[j]) {
				j++
			}
			out = append(out, scriptToken{text: s[i:j], ident: true})
			i = j
		default:
			out = append(out, scriptToken{text: string(c)})
			i++
		}
	}
	return out
}

func skipScriptString(s string, i int) int {
	for j := i + 1; j < len(s); j++ {
		if s[j] != '\'' {
			continue
		}
		if j+1 < len(s) && s[j+1] == '\'' {
			j++
			continue
		}
		return j + 1
	}
	return len(s)
}

func scriptWordStart(c byte) bool {
	return c == '_' || c == '#' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

func scriptWordPart(c byte) bool {
	return scriptWordStart(c) || c >= '0' && c <= '9' || c == '$'
}
