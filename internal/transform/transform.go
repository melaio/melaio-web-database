// SPDX-License-Identifier: Apache-2.0

// Package transform applies an admin's per-table CEL expressions to a query
// result (spec P5): a row filter, then computed columns. CEL has no loops of
// its own, no I/O and a cost limit, so an expression can't reach the network
// or files or run unbounded. A transform shapes what people see; it is not a
// security layer: whoever can query the table can read it another way.
package transform

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/checker"
	celast "cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/interpreter"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/melaio/melaio-web-db/internal/dbc"
)

// Bounds of a transform (US-P5.3.3). Variables so a test can lower them.
const (
	MaxColumns = 20
	MaxExprLen = 2000
	maxName    = 64

	// sizeHint is the size the save-time cost estimate gives a value only a
	// row knows (a column, row, what they hold): up to this many characters,
	// items or keys. A bigger one still runs under costLimit, row by row.
	sizeHint = 100
)

var (
	// costLimit bounds one expression on one row (CEL's runtime cost).
	costLimit uint64 = 10_000
	// applyTimeout bounds a whole result: over it, the result is left as it was.
	applyTimeout = 2 * time.Second
)

// Column is a computed column: its name in the result and the CEL that
// gives its value from the row's columns.
type Column struct {
	Name string `json:"name"`
	Expr string `json:"expr"`
}

// Spec is a table's transform: computed columns, and a filter (CEL giving a
// bool) that keeps a row when true. The filter sees the result's own
// columns, not the computed ones.
type Spec struct {
	Columns []Column `json:"columns,omitempty"`
	Filter  string   `json:"filter,omitempty"`
}

// Outcome is what Apply did to a result: shown with it, so people know it
// isn't the raw table.
type Outcome struct {
	Applied bool   `json:"applied"`
	Skipped string `json:"skipped,omitempty"` // why it wasn't applied
	Total   int    `json:"total"`             // rows before
	Kept    int    `json:"kept"`              // rows after the filter
	Errors  int    `json:"errors"`            // rows an expression failed on
	Error   string `json:"error,omitempty"`   // the first such failure
}

func (o *Outcome) fail(err error) {
	o.Errors++
	if o.Error == "" {
		o.Error = err.Error()
	}
}

// ident is a column name CEL can take as a variable; any other is reached
// through row, e.g. row["order id"].
var ident = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// reserved are CEL's reserved words, and row, which is the whole row.
var reserved = map[string]bool{
	"as": true, "break": true, "const": true, "continue": true, "else": true, "false": true, "for": true,
	"function": true, "if": true, "import": true, "in": true, "let": true, "loop": true, "package": true,
	"namespace": true, "null": true, "return": true, "true": true, "var": true, "void": true, "while": true,
	"row": true,
}

// env declares row, and each of vars, as dynamically typed variables.
func env(vars []string) (*cel.Env, error) {
	opts := []cel.EnvOption{cel.Variable("row", cel.MapType(cel.StringType, cel.DynType))}
	for _, v := range vars {
		opts = append(opts, cel.Variable(v, cel.DynType))
	}
	return cel.NewEnv(opts...)
}

// Validate checks a transform before it is saved: names, sizes, syntax and
// types, with line and column. Each name an expression uses is taken as a
// column of any type, so only a type error no column could fix is found here
// (1 + "x"), or a filter that can't give a bool ("yes"); which columns a
// result has is only known on it: Apply checks that there.
func (s Spec) Validate() error {
	if len(s.Columns) == 0 && strings.TrimSpace(s.Filter) == "" {
		return errors.New("a transform needs a computed column or a filter")
	}
	if len(s.Columns) > MaxColumns {
		return fmt.Errorf("at most %d computed columns", MaxColumns)
	}
	seen := map[string]bool{}
	for i, c := range s.Columns {
		if c.Name == "" || c.Name != strings.TrimSpace(c.Name) || len(c.Name) > maxName {
			return fmt.Errorf("computed column %d: a name of 1–%d characters, no spaces around it", i+1, maxName)
		}
		if key := strings.ToLower(c.Name); seen[key] {
			return fmt.Errorf("two computed columns are named %q", c.Name)
		} else {
			seen[key] = true
		}
		if _, err := check(c.Expr); err != nil {
			return fmt.Errorf("computed column %q: %w", c.Name, err)
		}
	}
	if strings.TrimSpace(s.Filter) != "" {
		typ, err := check(s.Filter)
		if err != nil {
			return fmt.Errorf("filter: %w", err)
		}
		// dyn: it depends on a column's type, only known on a result (Prepare).
		if !typ.IsExactType(cel.BoolType) && !typ.IsExactType(cel.DynType) {
			return fmt.Errorf("filter: it gives %s, not bool", typ)
		}
	}
	return nil
}

// check parses src, then type-checks it with each name it uses declared as a
// value of any type, and gives the type of its value. One whose estimated
// CEL cost on a row may run over costLimit is refused (US-P5.3.3 AC2): a
// macro inside a macro over a column multiplies the items it goes through.
func check(src string) (*cel.Type, error) {
	if strings.TrimSpace(src) == "" {
		return nil, errors.New("the expression is empty")
	}
	if len(src) > MaxExprLen {
		return nil, fmt.Errorf("the expression is over %d characters", MaxExprLen)
	}
	base, err := env(nil)
	if err != nil {
		return nil, err
	}
	parsed, iss := base.Parse(src)
	if iss != nil && iss.Err() != nil {
		return nil, iss.Err()
	}
	names := map[string]bool{}
	celast.PreOrderVisit(parsed.NativeRep().Expr(), celast.NewExprVisitor(func(x celast.Expr) {
		if x.Kind() != celast.IdentKind {
			return
		}
		// row is declared already; @-names are the accumulators of macros.
		if n := x.AsIdent(); n != "row" && !strings.HasPrefix(n, "@") {
			names[n] = true
		}
	}))
	vars := make([]string, 0, len(names))
	for n := range names {
		vars = append(vars, n)
	}
	e, err := env(vars)
	if err != nil {
		return nil, err
	}
	checked, iss := e.Check(parsed)
	if iss != nil && iss.Err() != nil {
		return nil, iss.Err()
	}
	cost, err := e.EstimateCost(checked, cellSize{})
	if err != nil {
		return nil, err
	}
	if cost.Max > costLimit {
		return nil, fmt.Errorf("its CEL cost on a row may reach %d, over the limit of %d", cost.Max, costLimit)
	}
	return checked.OutputType(), nil
}

// cellSize sizes, for the cost estimate, what only a row knows: sizeHint.
type cellSize struct{}

func (cellSize) EstimateSize(checker.AstNode) *checker.SizeEstimate {
	return &checker.SizeEstimate{Min: 0, Max: sizeHint}
}

func (cellSize) EstimateCallCost(string, string, *checker.AstNode, []checker.AstNode) *checker.CallEstimate {
	return nil
}

// program compiles src against the result's columns: one it names that the
// result lacks is the error.
func program(e *cel.Env, src string) (cel.Program, *cel.Type, error) {
	a, iss := e.Compile(src)
	if iss != nil && iss.Err() != nil {
		return nil, nil, iss.Err()
	}
	p, err := e.Program(a, cel.CostLimit(costLimit), cel.InterruptCheckFrequency(100))
	if err != nil {
		return nil, nil, err
	}
	return p, a.OutputType(), nil
}

// Runner runs a transform on the rows of one result shape, a row at a time,
// so an export can stream them. One goroutine at a time.
type Runner struct {
	spec   Spec
	cols   []cel.Program
	filter cel.Program
	act    *rowAct
}

// Prepare compiles s against a result's columns. The error says why s can't
// run on them: a column it needs isn't there, a name is taken, the filter
// isn't a bool.
func Prepare(s Spec, columns []dbc.ResultCol) (*Runner, error) {
	idx := map[string]int{}
	vars := []string{}
	for i, c := range columns {
		if _, dup := idx[c.Name]; dup {
			continue // the first column of a name is the one expressions see
		}
		idx[c.Name] = i
		if ident.MatchString(c.Name) && !reserved[c.Name] {
			vars = append(vars, c.Name)
		}
	}
	for _, c := range s.Columns {
		if _, taken := idx[c.Name]; taken {
			return nil, fmt.Errorf("the result already has a column %q", c.Name)
		}
	}
	e, err := env(vars)
	if err != nil {
		return nil, err
	}
	p := &Runner{spec: s, cols: make([]cel.Program, len(s.Columns)), act: &rowAct{idx: idx}}
	for i, c := range s.Columns {
		if p.cols[i], _, err = program(e, c.Expr); err != nil {
			return nil, fmt.Errorf("computed column %q: %w", c.Name, err)
		}
	}
	if strings.TrimSpace(s.Filter) != "" {
		f, typ, err := program(e, s.Filter)
		if err != nil {
			return nil, fmt.Errorf("filter: %w", err)
		}
		if !typ.IsExactType(cel.BoolType) && !typ.IsExactType(cel.DynType) {
			return nil, fmt.Errorf("the filter gives %s, not bool", typ)
		}
		p.filter = f
	}
	return p, nil
}

// Columns is cols with the computed columns after them.
func (p *Runner) Columns(cols []dbc.ResultCol) []dbc.ResultCol {
	out := append([]dbc.ResultCol(nil), cols...)
	for _, c := range p.spec.Columns {
		out = append(out, dbc.ResultCol{Name: c.Name, Type: "cel"})
	}
	return out
}

// Row runs the filter, then the computed columns, on one row: a new row with
// the computed values after its own, or keep false when the filter leaves it
// out. err is the first expression that failed on it: a failing filter
// leaves the row out, a failing computed column is null there.
func (p *Runner) Row(ctx context.Context, r []any) (out []any, keep bool, err error) {
	p.act.row, p.act.m = r, nil
	if p.filter != nil {
		v, _, ferr := p.filter.ContextEval(ctx, p.act)
		if ferr != nil {
			return nil, false, fmt.Errorf("filter: %w", ferr)
		}
		b, ok := v.(types.Bool)
		if !ok {
			return nil, false, fmt.Errorf("filter: gave %s, not bool", v.Type().TypeName())
		}
		if !b {
			return nil, false, nil
		}
	}
	out = make([]any, len(r), len(r)+len(p.cols))
	copy(out, r)
	for i, prg := range p.cols {
		v, _, cerr := prg.ContextEval(ctx, p.act)
		if cerr != nil {
			if err == nil {
				err = fmt.Errorf("computed column %q: %w", p.spec.Columns[i].Name, cerr)
			}
			out = append(out, nil)
			continue
		}
		out = append(out, native(v))
	}
	return out, true, err
}

// Apply runs s on a result's rows: the filter drops rows, then the computed
// columns are added at the end. A row an expression fails on is counted: the
// filter drops it, a computed column is null there. When s can't run on this
// result (a column it needs isn't there, a name is taken, the filter isn't a
// bool, it ran over applyTimeout) the result is left as it was and Skipped
// says why. The result changes only once every row is done.
func Apply(ctx context.Context, s Spec, res *dbc.Result) Outcome {
	var out Outcome
	if res == nil || !res.Query || res.Error != "" {
		return out
	}
	out.Total = len(res.Rows)
	skip := func(format string, args ...any) Outcome {
		return Outcome{Total: out.Total, Skipped: fmt.Sprintf(format, args...)}
	}
	p, err := Prepare(s, res.Columns)
	if err != nil {
		return skip("%v", err)
	}
	ctx, cancel := context.WithTimeout(ctx, applyTimeout)
	defer cancel()
	rows := make([][]any, 0, len(res.Rows))
	for _, r := range res.Rows {
		if ctx.Err() != nil {
			return skip("the transform ran over %s", applyTimeout)
		}
		nr, keep, err := p.Row(ctx, r)
		if err != nil {
			out.fail(err)
		}
		if keep {
			rows = append(rows, nr)
		}
	}
	if ctx.Err() != nil {
		return skip("the transform ran over %s", applyTimeout)
	}
	res.Columns = p.Columns(res.Columns)
	res.Rows = rows
	out.Applied, out.Kept = true, len(rows)
	return out
}

// rowAct hands one row to CEL without a map per row: each column by name,
// and row (built only when an expression uses it).
type rowAct struct {
	idx map[string]int
	row []any
	m   map[string]any
}

func (a *rowAct) ResolveName(name string) (any, bool) {
	if name == "row" {
		if a.m == nil {
			a.m = make(map[string]any, len(a.idx))
			for n, i := range a.idx {
				a.m[n] = a.row[i]
			}
		}
		return a.m, true
	}
	i, ok := a.idx[name]
	if !ok || i >= len(a.row) {
		return nil, false
	}
	return a.row[i], true
}

func (a *rowAct) Parent() interpreter.Activation { return nil }

const maxSafe = 1<<53 - 1 // the biggest integer a JavaScript number holds exactly

// native is a CEL value as a result cell carries it, like dbc's: null,
// numbers, booleans, text; big integers, binary data, times, lists and maps
// as text.
func native(v ref.Val) any {
	if v == nil || v.Type() == types.NullType {
		return nil
	}
	switch x := v.Value().(type) {
	case bool, string:
		return x
	case int64:
		if x > maxSafe || x < -maxSafe {
			return strconv.FormatInt(x, 10)
		}
		return x
	case uint64:
		if x <= maxSafe {
			return int64(x)
		}
		return strconv.FormatUint(x, 10)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return strconv.FormatFloat(x, 'g', -1, 64)
		}
		return x
	case []byte:
		if utf8.Valid(x) {
			return string(x)
		}
		return "0x" + hex.EncodeToString(x)
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano)
	case time.Duration:
		return x.String()
	}
	if pv, err := v.ConvertToNative(reflect.TypeOf(&structpb.Value{})); err == nil {
		if sv, ok := pv.(*structpb.Value); ok {
			if b, err := json.Marshal(sv.AsInterface()); err == nil {
				return string(b)
			}
		}
	}
	return fmt.Sprint(v.Value())
}
