package dbc

// AIDecision is what happens to SQL an AI asks to run: run it (it only
// reads), ask the user first, or refuse it.
type AIDecision string

const (
	AIRun   AIDecision = "run"
	AIAsk   AIDecision = "ask"
	AIBlock AIDecision = "block"
)

// AIPolicy decides for an AI's statements: what only reads runs; a write, a
// structure change or what can't be told is asked for; refused outright are a
// transaction or a session setting (each AI run has a session of its own), a
// statement on every row, one that can't be undone (DROP, TRUNCATE) — and any
// change on a read-only connection. The reason says why it's refused.
func AIPolicy(sts []Stmt, readOnly bool) (AIDecision, string) {
	if len(sts) == 0 {
		return AIBlock, "there's no statement to run"
	}
	d := AIRun
	for _, s := range sts {
		switch {
		case s.Risk == RiskRead:
			continue
		case readOnly:
			return AIBlock, "the connection is read only: " + brief(s.SQL)
		case s.Risk == RiskTx:
			return AIBlock, "transactions and session settings don't run for an AI — each run has a session of its own: " + brief(s.SQL)
		case s.Fatal:
			return AIBlock, s.Danger + " — the user can run it in a query tab: " + brief(s.SQL)
		case s.Risk == RiskWrite && s.Danger != "":
			return AIBlock, s.Danger + " — add a WHERE that names the rows: " + brief(s.SQL)
		}
		d = AIAsk
	}
	return d, ""
}
