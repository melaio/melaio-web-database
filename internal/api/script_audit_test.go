// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/melaio/melaio-web-db/internal/audit"
)

// API-DB-RUN-SCRIPT must tell an admin what a script did — its digest, kinds
// and objects — and never keep the SQL: a dump carries values.
func TestRunScriptAuditKeepsSummaryNotText(t *testing.T) {
	fx := newDBFixture(t, 100)
	uid := fx.member.user["id"].(string)

	body := "-- dump\nCREATE TABLE ledger (id INTEGER, memo TEXT);\nINSERT INTO ledger VALUES (1, 'secret-value');\n"
	f, err := fx.e.api.files.Upload(uid, "dump.sql", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	w := fx.e.request("POST", "/api/db/run-script", map[string]any{"connection": fx.connID, "fileId": f.ID}, fx.member, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("run-script: %d %s", w.Code, w.Body)
	}
	row := scriptAuditRow(t, fx.e, "dump.sql")
	for _, want := range []string{"dump.sql", "sha256", "CREATE TABLE", "INSERT", "ledger"} {
		if !strings.Contains(row.Statement, want) {
			t.Errorf("audit statement %q lacks %q", row.Statement, want)
		}
	}
	for _, leak := range []string{"secret-value", "memo TEXT", "(1,"} {
		if strings.Contains(row.Statement, leak) {
			t.Errorf("audit statement leaks %q: %q", leak, row.Statement)
		}
	}

	// A script that fails halfway still says which file and where it stopped.
	bad, err := fx.e.api.files.Upload(uid, "bad.sql", strings.NewReader("CREATE TABLE ok (id INTEGER);\nINSERT INTO missing VALUES (1);\n"))
	if err != nil {
		t.Fatal(err)
	}
	w = fx.e.request("POST", "/api/db/run-script", map[string]any{"connection": fx.connID, "fileId": bad.ID}, fx.member, nil)
	if w.Code < 400 {
		t.Fatalf("a failing script should fail: %d %s", w.Code, w.Body)
	}
	row = scriptAuditRow(t, fx.e, "bad.sql")
	for _, want := range []string{"bad.sql", "failed at statement 2"} {
		if !strings.Contains(row.Statement, want) {
			t.Errorf("failed-run audit statement %q lacks %q", row.Statement, want)
		}
	}
}

func scriptAuditRow(t *testing.T, e *env, file string) audit.Entry {
	t.Helper()
	for _, row := range auditRows(t, e, "API-DB-RUN-SCRIPT") {
		if strings.Contains(row.Statement, file) {
			return row
		}
	}
	t.Fatalf("no audit row names %s", file)
	return audit.Entry{}
}
