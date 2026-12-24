package dbc

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
)

// What a statement can do, read from its first word with quotes and comments
// blanked out: the editor asks before a dangerous one, a read-only connection
// runs only what reads, and the grid's save shows its statements before they
// run. A check on the way, not a sandbox: the database's own permissions
// have the last word.

// Risk is what a statement can do.
type Risk string

const (
	RiskRead    Risk = "read"    // reads only
	RiskTx      Risk = "tx"      // a transaction or a session setting (BEGIN, COMMIT, SET, USE)
	RiskUnknown Risk = "unknown" // can't tell (CALL, DO, a command)
	RiskWrite   Risk = "write"   // changes rows
	RiskDDL     Risk = "ddl"     // changes structure or permissions, or drops
)

var riskRank = map[Risk]int{RiskRead: 0, RiskTx: 1, RiskUnknown: 2, RiskWrite: 3, RiskDDL: 4}

// Stmt is one statement and what it can do. Danger: why to ask before it
// runs ("" = no need). Text: the statement with its arguments written in —
// to show, never to run.
type Stmt struct {
	SQL    string `json:"sql"`
	Args   []any  `json:"args,omitempty"`
	Text   string `json:"text,omitempty"`
	Risk   Risk   `json:"risk"`
	Danger string `json:"danger,omitempty"`
	// Fatal: it can't be undone (DROP, TRUNCATE, a collection dropped, every key flushed).
	Fatal bool `json:"fatal,omitempty"`
}

// cantUndo ends the danger of a statement that can't be undone.
const cantUndo = "that can't be undone"

// Plan is what a change would run, statement by statement, and what to know
// first. Nothing has run.
type Plan struct {
	Statements []Stmt   `json:"statements"`
	Warnings   []string `json:"warnings,omitempty"`
	// Rollback undoes the statements, the last one first; Complete: it undoes every one of them.
	Rollback []Stmt `json:"rollback,omitempty"`
	Complete bool   `json:"rollbackComplete"`
}

func words(w ...string) map[string]bool {
	m := make(map[string]bool, len(w))
	for _, x := range w {
		m[x] = true
	}
	return m
}

var (
	readWords  = words("SELECT", "SHOW", "DESCRIBE", "DESC", "VALUES", "TABLE", "PRAGMA", "CHECK", "CHECKSUM", "HELP")
	txWords    = words("BEGIN", "START", "COMMIT", "ROLLBACK", "SAVEPOINT", "RELEASE", "END", "SET", "USE", "RESET", "DISCARD", "LOCK", "UNLOCK", "LISTEN", "UNLISTEN")
	writeWords = words("INSERT", "UPDATE", "DELETE", "MERGE", "REPLACE", "UPSERT", "COPY", "LOAD", "REFRESH") // REFRESH: a materialized view's rows, not its structure
	ddlWords   = words("CREATE", "ALTER", "DROP", "TRUNCATE", "RENAME", "GRANT", "REVOKE", "COMMENT", "REINDEX", "VACUUM", "CLUSTER", "OPTIMIZE", "ATTACH", "DETACH")

	analyzeRe  = regexp.MustCompile(`(?i)\bANALY[SZ]E\b`)
	leadOptsRe = regexp.MustCompile(`(?is)^(\s*(EXPLAIN|ANALY[SZ]E|VERBOSE|EXTENDED|PARTITIONS|QUERY\s+PLAN|FORMAT\s*=\s*\w+|\([^)]*\)))+\s*`)
	whereRe    = regexp.MustCompile(`(?i)\bWHERE\b`)
	whereAllRe = regexp.MustCompile(`(?i)\bWHERE\s+(1\s*=\s*1|TRUE|1)\s*$`)
	cteWriteRe = regexp.MustCompile(`(?i)\b(INSERT\s+INTO|DELETE\s+FROM|MERGE\s+INTO|UPDATE\s+[^\s(]+(\s+(AS\s+)?\w+)?\s+SET)\b`)
	intoRe     = regexp.MustCompile(`(?i)\bINTO\s+[^@\s]`)

	mongoWriteRe = regexp.MustCompile(`^(insert|update|delete|replace|remove|bulkWrite|findOneAnd|findAndModify|save)`)
	mongoDDLRe   = regexp.MustCompile(`^(drop|create|rename|hideIndex|unhideIndex|shard)`)
)

// Classify says what each statement of text can do — split as Exec splits it.
func Classify(text, driver string) []Stmt {
	if driver == MongoDB {
		return classifyMongo(text)
	}
	sts := Split(text, driver)
	out := make([]Stmt, 0, len(sts))
	for _, st := range sts {
		r, why := riskOf(blank(stripLead(st, driver), driver))
		out = append(out, Stmt{SQL: st, Risk: r, Danger: why, Fatal: r == RiskDDL && strings.HasSuffix(why, cantUndo)})
	}
	return out
}

// ReadOnly is nil when every statement only reads (or is a transaction or a
// session setting); otherwise why a read-only connection won't run them.
func ReadOnly(sts []Stmt) error {
	for _, s := range sts {
		if s.Risk == RiskRead || s.Risk == RiskTx {
			continue
		}
		what := "changes the database"
		if s.Risk == RiskUnknown {
			what = "may change it (Melaio can't tell what it does)"
		}
		return fmt.Errorf("this connection is read only, and %q %s — turn Read only off on its Advanced page to run it", brief(s.SQL), what)
	}
	return nil
}

// riskOf is what a statement (blanked) can do, and why to ask first.
func riskOf(b string) (Risk, string) {
	b = strings.TrimSpace(strings.TrimLeft(b, "( \t\r\n"))
	head := strings.ToUpper(wordRe.FindString(b))
	switch {
	case head == "EXPLAIN" || head == "ANALYZE" || head == "ANALYSE":
		// EXPLAIN shows a plan; with ANALYZE it runs the statement (as MariaDB's ANALYZE <statement> does).
		if head == "EXPLAIN" && !analyzeRe.MatchString(b) {
			return RiskRead, ""
		}
		r, why := riskOf(leadOptsRe.ReplaceAllString(b, ""))
		if r != RiskWrite && r != RiskDDL {
			return RiskRead, ""
		}
		if why == "" {
			why = "it changes the database"
		}
		return r, "EXPLAIN ANALYZE runs the statement: " + why
	case head == "WITH":
		if cteWriteRe.MatchString(b) {
			return RiskWrite, ""
		}
		return RiskRead, ""
	case readWords[head]:
		if head == "SELECT" && intoRe.MatchString(b) { // SELECT … INTO a new table (PostgreSQL), or a file (MySQL)
			return RiskWrite, ""
		}
		return RiskRead, ""
	case txWords[head]:
		return RiskTx, ""
	case writeWords[head]:
		if (head == "UPDATE" || head == "DELETE") && (!whereRe.MatchString(b) || whereAllRe.MatchString(b)) {
			if head == "DELETE" {
				return RiskWrite, "it deletes every row of the table (no WHERE, or one that's always true)"
			}
			return RiskWrite, "it changes every row of the table (no WHERE, or one that's always true)"
		}
		return RiskWrite, ""
	case ddlWords[head]:
		switch head {
		case "DROP":
			return RiskDDL, "it drops what it names — that can't be undone"
		case "TRUNCATE":
			return RiskDDL, "it empties the table — that can't be undone"
		case "ALTER", "RENAME":
			return RiskDDL, "it changes the structure"
		case "GRANT", "REVOKE":
			return RiskDDL, "it changes permissions"
		}
		return RiskDDL, ""
	}
	return RiskUnknown, ""
}

// classifyMongo: mongosh commands, by the methods they call.
func classifyMongo(text string) []Stmt {
	sts, err := parseShell(text)
	if err != nil || len(sts) == 0 {
		if t := strings.TrimSpace(text); t != "" {
			return []Stmt{{SQL: t, Risk: RiskUnknown}}
		}
		return nil
	}
	out := make([]Stmt, 0, len(sts))
	for _, st := range sts {
		s := Stmt{SQL: st.text, Risk: RiskRead}
		if st.use != "" {
			s.Risk = RiskTx
		}
		for _, c := range st.calls {
			if r, why := mongoRisk(c); riskRank[r] > riskRank[s.Risk] {
				s.Risk, s.Danger = r, why
			}
		}
		s.Fatal = s.Risk == RiskDDL && strings.HasSuffix(s.Danger, cantUndo)
		out = append(out, s)
	}
	return out
}

func mongoRisk(c mcall) (Risk, string) {
	switch {
	case c.name == "aggregate":
		if t := fmt.Sprint(c.args...); strings.Contains(t, "$out") || strings.Contains(t, "$merge") {
			return RiskWrite, ""
		}
		return RiskRead, ""
	case c.name == "runCommand" || c.name == "adminCommand" || c.name == "eval":
		return RiskUnknown, ""
	case mongoDDLRe.MatchString(c.name):
		if strings.HasPrefix(c.name, "drop") {
			return RiskDDL, "it drops what it names — that can't be undone"
		}
		return RiskDDL, ""
	case mongoWriteRe.MatchString(c.name):
		many := strings.HasSuffix(c.name, "Many") && !strings.HasPrefix(c.name, "insert")
		if (many || c.name == "remove") && emptyFilter(c.args) {
			return RiskWrite, "an empty filter — it changes every document of the collection"
		}
		return RiskWrite, ""
	}
	return RiskRead, ""
}

// emptyFilter: the first argument (a filter) is missing or {}.
func emptyFilter(args []any) bool {
	if len(args) == 0 || args[0] == nil {
		return true
	}
	v := reflect.ValueOf(args[0])
	return (v.Kind() == reflect.Map || v.Kind() == reflect.Slice) && v.Len() == 0
}

// blank is s with what's inside quotes and comments turned into spaces, so
// words in strings, quoted names and comments don't count as SQL.
func blank(s, driver string) string {
	b := []byte(s)
	n := len(b)
	fill := func(from, to int) {
		for k := max(from, 0); k < to && k < n; k++ {
			if b[k] != '\n' {
				b[k] = ' '
			}
		}
	}
	for i := 0; i < n; {
		c := s[i]
		switch {
		case c == '\'' || c == '"' || (c == '`' && (driver == MySQL || driver == ClickHouse)):
			j := skipQuoted(s, i, driver)
			fill(i+1, j-1)
			i = j
		case c == '-' && i+1 < n && s[i+1] == '-', c == '#' && driver == MySQL:
			j := strings.IndexByte(s[i:], '\n')
			if j < 0 {
				j = n - i
			}
			fill(i, i+j)
			i += j
		case c == '/' && i+1 < n && s[i+1] == '*':
			end := n
			if j := strings.Index(s[i+2:], "*/"); j >= 0 {
				end = i + j + 4
			}
			fill(i, end)
			i = end
		case c == '$' && driver == Postgres:
			tag := dollarRe.FindString(s[i:])
			if tag == "" {
				i++
				continue
			}
			end := n
			if j := strings.Index(s[i+len(tag):], tag); j >= 0 {
				end = i + 2*len(tag) + j
			}
			fill(i+len(tag), end-len(tag))
			i = end
		default:
			i++
		}
	}
	return string(b)
}

// brief is a statement's start on one line, to name it in a message.
func brief(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		s = string(r[:59]) + "…"
	}
	return s
}
