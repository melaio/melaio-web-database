// SPDX-License-Identifier: Apache-2.0

package api

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/melaio/melaio-web-db/internal/authz"
)

// US-P111.1.1/AC6 (NFR-P111.2): every Kafka op brokerOp serves, and every one
// the web client sends, has its row in brokerOps naming a function of
// authz.All; brokerOps names no Kafka op brokerOp doesn't serve.
func TestKafkaOpsAllHavePermissions(t *testing.T) {
	served := brokerOpCases(t)
	if len(served) == 0 {
		t.Fatal("found no Kafka case in brokerOp")
	}
	ops := append(slices.Clone(served), webKafkaOps(t)...)
	for _, op := range ops {
		fn, ok := brokerOps[op]
		if !ok {
			t.Errorf("%s has no row in brokerOps", op)
			continue
		}
		if !authz.Valid(fn) {
			t.Errorf("%s needs %q, which isn't in authz.All", op, fn)
		}
	}
	for op := range brokerOps {
		if strings.HasPrefix(op, "Kafka") && !slices.Contains(served, op) {
			t.Errorf("brokerOps has %s, which brokerOp doesn't serve", op)
		}
	}
	t.Logf("%d Kafka ops served, all in brokerOps", len(served))
}

// brokerOpCases is the Kafka ops of brokerOp's switch, read from broker.go.
func brokerOpCases(t *testing.T) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "broker.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ops []string
	ast.Inspect(f, func(n ast.Node) bool {
		if fd, ok := n.(*ast.FuncDecl); ok && fd.Name.Name != "brokerOp" {
			return false
		}
		cc, ok := n.(*ast.CaseClause)
		if !ok {
			return true
		}
		for _, e := range cc.List {
			if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if s, err := strconv.Unquote(lit.Value); err == nil && strings.HasPrefix(s, "Kafka") {
					ops = append(ops, s)
				}
			}
		}
		return true
	})
	return ops
}

// webKafkaOps is the Kafka ops the web client sends to API-BROKER-OP.
func webKafkaOps(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("../../web/src/lib/wails-http.ts")
	if errors.Is(err, fs.ErrNotExist) {
		t.Log("no web/ checkout: only the server's ops are checked")
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var ops []string
	for _, m := range regexp.MustCompile(`\b(Kafka[A-Za-z]+):\s*\[`).FindAllStringSubmatch(string(b), -1) {
		ops = append(ops, m[1])
	}
	if len(ops) == 0 {
		t.Fatal("found no Kafka op in wails-http.ts")
	}
	return ops
}
