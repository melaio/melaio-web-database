// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/web"
)

func auditTotal(t *testing.T, e *env) int {
	t.Helper()
	var n int
	if err := e.st.DB.QueryRow(`SELECT COUNT(*) FROM audit`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func auditRows(t *testing.T, e *env, apiID string) []audit.Entry {
	t.Helper()
	rows, err := e.st.AuditRows(context.Background(), audit.Filter{APIID: apiID, Limit: 5000})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// registerAuditGate adds a DB-shaped route so the test can prove the audit
// row carries connection, database, function, profile, statement and rows.
func registerAuditGate(t *testing.T, e *env) {
	t.Helper()
	e.srv.Handle(web.Route{ID: "API-AUDIT-GATE", Pattern: "POST /api/audit/gate", Function: "query", Access: web.AccessFunction},
		e.api.guarded(false, func(w http.ResponseWriter, r *http.Request, s sessionCtx) {
			var in gateRequest
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeError(w, http.StatusBadRequest, "invalid JSON body")
				return
			}
			if _, ok := e.api.authorize(w, r, s, in.Connection, in.Database, authz.Function(in.Function), in.SQL); !ok {
				return
			}
			if rec, ok := audit.From(r.Context()); ok {
				rec.SetRows(1)
			}
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		}))
}

func TestAuditOneRowPerRequest(t *testing.T) {
	e, root := newConnEnv(t)
	before := auditTotal(t, e)
	if w := e.request("GET", "/healthz", nil, nil, nil); w.Code != http.StatusOK {
		t.Fatalf("healthz: %d %s", w.Code, w.Body)
	}
	if got := auditTotal(t, e); got != before {
		t.Fatalf("healthz wrote %d audit rows", got-before)
	}

	if w := e.request("POST", "/api/setup", map[string]string{"email": "admin@example.com", "password": goodPassword}, nil, nil); w.Code != http.StatusCreated {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	if got := auditTotal(t, e); got != before+1 {
		t.Fatalf("setup wrote %d audit rows", got-before)
	}
	admin := e.loginOK("admin@example.com", goodPassword)
	loginRows := auditRows(t, e, "API-AUTH-LOGIN")
	if len(loginRows) != 1 {
		t.Fatalf("login rows: %d", len(loginRows))
	}
	row := loginRows[0]
	if row.UserID == "" || row.UserEmail != "admin@example.com" || row.IP == "" || row.Result != audit.OK || row.TS.IsZero() {
		t.Fatalf("login row: %+v", row)
	}

	member := e.inviteAndAccept(admin, "member@example.com")
	memberID := member.user["id"].(string)
	if n := len(auditRows(t, e, "API-USER-INVITE")); n != 1 {
		t.Fatalf("invite rows: %d", n)
	}
	connID := createRoleShop(t, e, admin, root)
	if n := len(auditRows(t, e, "API-CONN-SAVE")); n != 1 {
		t.Fatalf("connection rows: %d", n)
	}
	role := makeRole(t, e, admin, "viewer", roleGrant(connID, []string{"*"}, []string{"query"}, "ro"))
	if n := len(auditRows(t, e, "API-ROLE-SAVE")); n != 1 {
		t.Fatalf("role rows: %d", n)
	}
	if w := e.request("POST", "/api/roles/"+role["id"].(string)+"/assignments", map[string]string{"userId": memberID}, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("assign: %d %s", w.Code, w.Body)
	}
	if n := len(auditRows(t, e, "API-ROLE-ASSIGN")); n != 1 {
		t.Fatalf("assignment rows: %d", n)
	}

	registerAuditGate(t, e)
	w := e.request("POST", "/api/audit/gate", map[string]any{"connection": connID, "database": "main", "function": "query", "sql": "SELECT 1"}, member, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("gate: %d %s", w.Code, w.Body)
	}
	rows := auditRows(t, e, "API-AUDIT-GATE")
	if len(rows) != 1 {
		t.Fatalf("gate rows: %d", len(rows))
	}
	row = rows[0]
	if row.Connection != connID || row.Database != "main" || row.Function != "query" || row.Profile != "ro" || row.Statement != "SELECT 1" || row.Rows != 1 || row.Result != audit.OK {
		t.Fatalf("gate row: %+v", row)
	}

	big := "SELECT '" + strings.Repeat("a", 20000) + "'"
	if w := e.request("POST", "/api/audit/gate", map[string]any{"connection": connID, "database": "main", "function": "query", "sql": big}, member, nil); w.Code != http.StatusOK {
		t.Fatalf("big gate: %d %s", w.Code, w.Body)
	}
	rows = auditRows(t, e, "API-AUDIT-GATE")
	if len(rows[0].Statement) != audit.MaxStatement {
		t.Fatalf("statement length %d, want %d", len(rows[0].Statement), audit.MaxStatement)
	}

	// A successful read of the connection list is not worth a row: it is
	// exactly the noise that fills the log an admin reads.
	if w := e.request("GET", "/api/connections", nil, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("connections: %d %s", w.Code, w.Body)
	}
	if n := len(auditRows(t, e, "API-CONN-LIST")); n != 0 {
		t.Fatalf("a successful connection list wrote %d audit rows", n)
	}

	if w := e.request("POST", "/api/auth/logout", nil, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("logout: %d %s", w.Code, w.Body)
	}
	if n := len(auditRows(t, e, "API-AUTH-LOGOUT")); n != 1 {
		t.Fatalf("logout rows: %d", n)
	}

	if w := e.request("GET", "/api/roles", nil, member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("denied list: %d %s", w.Code, w.Body)
	}
	rows = auditRows(t, e, "API-ROLE-LIST")
	if len(rows) != 1 || rows[0].Result != audit.Denied || rows[0].UserID != memberID {
		t.Fatalf("denied row: %+v", rows)
	}
}

func TestAuditKeepsNoSecrets(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)

	const dbSecret = "audit-secret-4f2a"
	file := filepath.Join(root, "shop.db")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	createConnection(t, e, admin, map[string]any{
		"name": "shop", "driver": "sqlite", "database": file,
		"profiles": []map[string]any{{"name": "ro", "user": "u", "secret": dbSecret, "readOnly": true}},
	})
	e.loginOK("admin@example.com", goodPassword)
	if w := e.request("GET", "/api/auth/me", nil, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("me: %d %s", w.Code, w.Body)
	}

	rows, err := e.st.DB.Query(`SELECT user_id, user_email, ip, api_id, connection_id, database_name, function_name, profile, statement, result FROM audit`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var all strings.Builder
	for rows.Next() {
		var v [10]string
		if err := rows.Scan(&v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6], &v[7], &v[8], &v[9]); err != nil {
			t.Fatal(err)
		}
		all.WriteString(strings.Join(v[:], "\n"))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	csvBody := e.request("GET", "/api/audit/export.csv", nil, admin, nil).Body.String()
	for _, secret := range []string{goodPassword, dbSecret, admin.csrf, admin.cookie.Value, "bind-value-77c1"} {
		if secret == "" {
			t.Fatal("the test did not exercise a secret")
		}
		if strings.Contains(all.String(), secret) {
			t.Fatalf("the audit holds %q", secret)
		}
		if strings.Contains(csvBody, secret) {
			t.Fatalf("the audit CSV holds %q", secret)
		}
	}
}

func TestAuditListFiltersAndExport(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	member := e.inviteAndAccept(admin, "member@example.com")
	memberID := member.user["id"].(string)
	connID := createRoleShop(t, e, admin, root)
	role := makeRole(t, e, admin, "viewer", roleGrant(connID, []string{"*"}, []string{"browse", "query"}, "ro"))
	if w := e.request("POST", "/api/roles/"+role["id"].(string)+"/assignments", map[string]string{"userId": memberID}, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("assign: %d %s", w.Code, w.Body)
	}
	registerAuditGate(t, e)

	if w := e.request("GET", "/api/roles", nil, member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("denied admin route: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/audit/gate", map[string]any{"connection": connID, "database": "main", "function": "query", "sql": "SELECT 1"}, member, nil); w.Code != http.StatusOK {
		t.Fatalf("gate read: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/audit/gate", map[string]any{"connection": connID, "database": "main", "function": "query", "sql": "UPDATE shop SET x = 1"}, member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("gate write: %d %s", w.Code, w.Body)
	}

	list := func(query url.Values) (map[string]any, int) {
		w := e.request("GET", "/api/audit?"+query.Encode(), nil, admin, nil)
		return decode(t, w), w.Code
	}
	entries := func(query url.Values) []any {
		m, code := list(query)
		if code != http.StatusOK {
			t.Fatalf("%v: %d %v", query, code, m)
		}
		return m["entries"].([]any)
	}
	if got := entries(url.Values{}); len(got) == 0 {
		t.Fatal("no audit rows")
	}
	for _, x := range entries(url.Values{"user": {"member@example.com"}}) {
		if m := x.(map[string]any); m["email"] != "member@example.com" {
			t.Fatalf("user filter: %v", m)
		}
	}
	byConn := entries(url.Values{"connection": {connID}, "function": {"query"}})
	if len(byConn) == 0 {
		t.Fatal("connection+function filter is empty")
	}
	for _, x := range byConn {
		m := x.(map[string]any)
		if m["connection"] != connID || m["function"] != "query" {
			t.Fatalf("connection+function filter: %v", m)
		}
	}
	denied := entries(url.Values{"result": {"denied"}})
	if len(denied) == 0 {
		t.Fatal("result filter is empty")
	}
	for _, x := range denied {
		if m := x.(map[string]any); m["result"] != "denied" {
			t.Fatalf("result filter: %v", m)
		}
	}
	now := time.Now().UTC()
	from := now.Add(-time.Hour).Format(time.RFC3339)
	to := now.Add(time.Hour).Format(time.RFC3339)
	if len(entries(url.Values{"from": {from}, "to": {to}})) == 0 {
		t.Fatal("time filter is empty")
	}
	if got := entries(url.Values{"from": {"2999-01-01T00:00:00Z"}}); len(got) != 0 {
		t.Fatalf("future from: %v", got)
	}
	for _, q := range []url.Values{
		{"result": {"nope"}},
		{"from": {"not-a-time"}},
		{"limit": {"0"}},
		{"from": {to}, "to": {from}},
	} {
		if _, code := list(q); code != http.StatusBadRequest {
			t.Fatalf("%v: status %d, want 400", q, code)
		}
	}
	if w := e.request("GET", "/api/audit", nil, member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("member list: %d %s", w.Code, w.Body)
	}

	w := e.request("GET", "/api/audit/export.csv?result=denied", nil, admin, nil)
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("export: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	body := w.Body.String()
	if !strings.HasPrefix(body, "ts,user_id,user_email,ip,api_id,") || !strings.Contains(body, "denied") {
		t.Fatalf("csv: %q", body)
	}
	if w := e.request("GET", "/api/audit/export.csv", nil, member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("member export: %d %s", w.Code, w.Body)
	}
}

func TestAuditAppendOnlyAndRetention(t *testing.T) {
	e := newEnv(t, nil)
	found := 0
	for _, rt := range e.srv.Routes() {
		if strings.HasPrefix(rt.ID, "API-AUDIT-") {
			found++
			if !strings.HasPrefix(rt.Pattern, "GET ") {
				t.Errorf("%s is not read-only: %s", rt.ID, rt.Pattern)
			}
		}
	}
	if found != 2 {
		t.Fatalf("audit routes: %d", found)
	}
	now := time.Now().UTC()
	for _, x := range []audit.Entry{
		{TS: now.AddDate(0, 0, -400), APIID: "API-AUDIT-OLD", Result: audit.OK},
		{TS: now.Add(-time.Hour), APIID: "API-AUDIT-RECENT", Result: audit.OK},
	} {
		if err := e.st.WriteAudit(context.Background(), x); err != nil {
			t.Fatal(err)
		}
	}
	n, err := e.st.PurgeAudit(context.Background(), now.AddDate(0, 0, -365))
	if err != nil || n != 1 {
		t.Fatalf("purge: n=%d err=%v", n, err)
	}
	if rows := auditRows(t, e, "API-AUDIT-OLD"); len(rows) != 0 {
		t.Fatalf("old rows: %v", rows)
	}
	if rows := auditRows(t, e, "API-AUDIT-RECENT"); len(rows) != 1 {
		t.Fatalf("recent rows: %d", len(rows))
	}
}
