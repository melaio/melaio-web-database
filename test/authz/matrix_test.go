// SPDX-License-Identifier: AGPL-3.0-only

// Package matrix proves that every declared API-… enforces the access level
// it declares, on SQLite and Postgres (US-DBS1.3.3 AC5, AC6).
package matrix

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "github.com/mattn/go-sqlite3"

	"github.com/melaio/melaio-web-db/internal/api"
	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/auth"
	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/config"
	"github.com/melaio/melaio-web-db/internal/store"
	"github.com/melaio/melaio-web-db/internal/web"
)

const matrixPassword = "matrix-password-123"

type session struct {
	cookie *http.Cookie
	csrf   string
	user   map[string]any
}

type env struct {
	t    *testing.T
	st   *store.Store
	srv  *web.Server
	api  *api.API
	root string
}

func newEnv(t *testing.T, st *store.Store) *env {
	t.Helper()
	root := t.TempDir()
	public, _ := url.Parse("https://db.example.com")
	cfg := &config.Config{MasterKey: bytes.Repeat([]byte{5}, 32), SQLiteRoot: root, PublicURL: public}
	srv := web.New(cfg, st, nil)
	return &env{t: t, st: st, srv: srv, api: api.New(cfg, st, srv), root: root}
}

func (e *env) call(method, path string, body any, s *session) *httptest.ResponseRecorder {
	e.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	r := httptest.NewRequest(method, path, rdr)
	r.Header.Set("Content-Type", "application/json")
	if s != nil {
		if s.cookie != nil {
			r.AddCookie(s.cookie)
		}
		if s.csrf != "" {
			r.Header.Set(api.CSRFHeader, s.csrf)
		}
	}
	w := httptest.NewRecorder()
	e.srv.ServeHTTP(w, r)
	return w
}

func decode(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("body %q: %v", w.Body.String(), err)
	}
	return m
}

func (e *env) login(email string) *session {
	e.t.Helper()
	w := e.call("POST", "/api/auth/login", map[string]string{"email": email, "password": matrixPassword}, nil)
	if w.Code != http.StatusOK {
		e.t.Fatalf("login %s: %d %s", email, w.Code, w.Body)
	}
	m := decode(e.t, w)
	s := &session{csrf: m["csrfToken"].(string), user: m["user"].(map[string]any)}
	for _, c := range w.Result().Cookies() {
		if c.Name == api.SessionCookie {
			s.cookie = c
		}
	}
	return s
}

func (e *env) invite(admin *session, email string) *session {
	e.t.Helper()
	w := e.call("POST", "/api/users/invite", map[string]string{"email": email}, admin)
	if w.Code != http.StatusCreated {
		e.t.Fatalf("invite %s: %d %s", email, w.Code, w.Body)
	}
	link := decode(e.t, w)["link"].(string)
	i := strings.Index(link, "token=")
	if i < 0 {
		e.t.Fatalf("invite link %q has no token", link)
	}
	w = e.call("POST", "/api/auth/accept-invite", map[string]string{"token": link[i+len("token="):], "password": matrixPassword}, nil)
	if w.Code != http.StatusCreated {
		e.t.Fatalf("accept %s: %d %s", email, w.Code, w.Body)
	}
	return e.login(email)
}

func routePath(rt web.Route) (method, path string) {
	var ok bool
	method, path, ok = strings.Cut(rt.Pattern, " ")
	if !ok {
		method, path = http.MethodGet, rt.Pattern
	}
	path = strings.ReplaceAll(path, "{id}", "missing-id")
	path = strings.ReplaceAll(path, "{userID}", "missing-user")
	return method, path
}

func (e *env) bodyFor(rt web.Route, connID string) any {
	if strings.HasPrefix(rt.ID, "API-DB-") {
		return dbMatrixBody(rt.ID, connID)
	}
	switch rt.ID {
	case "API-TEST-MATRIX":
		return map[string]any{"connection": connID, "database": "main", "function": "query", "sql": "SELECT 1"}
	case "API-AUTH-LOGIN":
		// Public, and a bad sign-in is its own 401: call it with real credentials.
		return map[string]string{"email": "admin@example.com", "password": matrixPassword}
	case "API-AUTH-PASSWORD":
		return map[string]string{"currentPassword": matrixPassword, "newPassword": matrixPassword}
	}
	method, _, _ := strings.Cut(rt.Pattern, " ")
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
		return map[string]any{}
	}
	return nil
}

// dbMatrixBody is one database action's smallest valid body. The SQLite
// connection is empty, so a table action answers 400, never 403: the matrix
// only checks that a granted user passes the function gate.
func dbMatrixBody(apiID, connID string) any {
	base := map[string]any{"connection": connID, "database": "main"}
	switch apiID {
	case "API-DB-OPEN", "API-DB-CLOSE", "API-DB-DATABASES":
		return map[string]any{"connection": connID}
	case "API-DB-END-SESSION":
		return map[string]any{"connection": connID, "session": "matrix-tab"}
	case "API-DB-OPEN-IDS", "API-DB-COL-RULES":
		return map[string]any{}
	case "API-DB-TREE":
		return base
	case "API-DB-TABLE":
		base["schema"], base["name"] = "main", "missing"
		return base
	case "API-DB-ROWS", "API-DB-COUNT":
		base["schema"], base["table"] = "main", "missing"
		return base
	case "API-DB-DISTINCT":
		base["schema"], base["table"], base["col"] = "main", "missing", "id"
		return base
	case "API-DB-SEARCH-DATA":
		base["schema"], base["term"] = "main", "x"
		return base
	case "API-DB-OBJECTS":
		base["schema"] = "main"
		return base
	case "API-DB-OBJECT-DDL":
		base["schema"] = "main"
		base["object"] = map[string]any{"name": "missing", "kind": "function"}
		return base
	case "API-DB-EXEC":
		return map[string]any{"connection": connID, "session": "matrix-tab", "database": "main", "sql": "SELECT 1", "limit": 10}
	case "API-DB-APPLY", "API-DB-PLAN-EDITS":
		base["schema"], base["table"] = "main", "missing"
		base["edits"] = []any{}
		return base
	case "API-DB-PREVIEW-DML":
		return map[string]any{"connection": connID, "session": "matrix-tab", "database": "main", "sql": "UPDATE missing SET x = 1"}
	case "API-DB-EXPORT":
		return map[string]any{"connection": connID, "database": "main", "schema": "main", "table": "missing", "format": "csv"}
	case "API-DB-EXPORT-PROGRESS", "API-DB-IMPORT-PROGRESS":
		return map[string]any{"token": "matrix"}
	case "API-DB-IMPORT-PREVIEW":
		return map[string]any{"connection": connID, "fileId": "missing"}
	case "API-DB-IMPORT":
		return map[string]any{"connection": connID, "fileId": "missing", "schema": "main", "table": "missing"}
	case "API-DB-DUMP":
		return map[string]any{"connection": connID, "database": "main", "schema": "main", "structure": true, "data": false}
	case "API-DB-RUN-SCRIPT":
		return map[string]any{"connection": connID, "fileId": "missing", "database": "main"}
	case "API-DB-COMPARE", "API-DB-DIFF-SCHEMA", "API-DB-PLAN-SYNC", "API-DB-SYNC", "API-DB-TRANSFER", "API-DB-ANALYZE-TRANSFER":
		return map[string]any{"src": sideBody(connID), "dst": sideBody(connID), "tables": []any{}}
	case "API-DB-PLAN-ALTER", "API-DB-ALTER":
		return map[string]any{"connection": connID, "database": "main", "schema": "main", "table": "missing", "name": "missing", "columns": []any{}, "indexes": []any{}}
	case "API-DB-ANALYZE-SEED", "API-DB-ANALYZE-SUBSET", "API-DB-ANALYZE-MASK":
		return map[string]any{"side": sideBody(connID), "tables": []any{}}
	case "API-DB-PREVIEW-SEED", "API-DB-PREVIEW-SUBSET", "API-DB-PREVIEW-MASK", "API-DB-EXPORT-SEED", "API-DB-EXPORT-MASK", "API-DB-START-OPERATION", "API-DB-START-SEED-OPERATION":
		return map[string]any{"planId": "missing-plan", "digest": "missing-digest"}
	case "API-DB-GENERATE-MASK-KEY":
		return map[string]any{}
	case "API-DB-CLASSIFY":
		return map[string]any{"connection": connID, "sql": "SELECT 1"}
	case "API-DB-HISTORY":
		return map[string]any{"connection": connID, "limit": 10}
	case "API-DB-TERMINATE":
		base["pid"] = 1
		return base
	case "API-DB-ES-REQUEST":
		return map[string]any{"connection": connID, "method": "GET", "path": "/"}
	}
	return map[string]any{"connection": connID}
}

func sideBody(connID string) map[string]any {
	return map[string]any{"conn": connID, "database": "main", "schema": "main"}
}

func (e *env) gate(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(api.SessionCookie)
	if err != nil || c.Value == "" {
		replyErr(w, http.StatusUnauthorized, "not authenticated")
		return
	}
	sess, err := e.st.SessionByID(r.Context(), auth.HashToken(c.Value))
	if err != nil || !time.Now().Before(sess.ExpiresAt) {
		replyErr(w, http.StatusUnauthorized, "not authenticated")
		return
	}
	u, err := e.st.UserByID(r.Context(), sess.UserID)
	if err != nil || u.Disabled {
		replyErr(w, http.StatusUnauthorized, "not authenticated")
		return
	}
	var in struct {
		Connection string `json:"connection"`
		Database   string `json:"database"`
		Function   string `json:"function"`
		SQL        string `json:"sql"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		replyErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	row, err := e.st.ConnectionByID(r.Context(), in.Connection)
	if errors.Is(err, store.ErrNotFound) {
		replyErr(w, http.StatusNotFound, "connection not found")
		return
	}
	if err != nil {
		replyErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	perms, err := authz.Permissions(r.Context(), e.st, u.ID)
	if err != nil {
		replyErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	profiles := make([]authz.ProfileInfo, 0, len(row.Profiles))
	for _, p := range row.Profiles {
		profiles = append(profiles, authz.ProfileInfo{Name: p.Name, ReadOnly: p.ReadOnly})
	}
	decision, err := authz.Check(perms, authz.Request{
		Connection: in.Connection, Database: in.Database, Function: authz.Function(in.Function), SQL: in.SQL, Driver: row.Driver,
	}, profiles, authz.Options{})
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB(in.Connection, in.Database, in.Function, "", in.SQL)
	}
	if err != nil {
		replyErr(w, http.StatusForbidden, "forbidden")
		return
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetProfile(decision.Profile)
		rec.SetRows(1)
	}
	replyOK(w, map[string]any{"profile": decision.Profile})
}

func replyOK(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(v)
}

func replyErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func auditCount(t *testing.T, st *store.Store, apiID, result string) int {
	t.Helper()
	q := `SELECT COUNT(*) FROM audit WHERE api_id = ?`
	args := []any{apiID}
	if result != "" {
		q += ` AND result = ?`
		args = append(args, result)
	}
	var n int
	if err := st.DB.QueryRow(st.Rebind(q), args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func runMatrix(t *testing.T, st *store.Store) {
	e := newEnv(t, st)
	if _, err := e.api.SeedAdmin(context.Background(), "admin@example.com", matrixPassword); err != nil {
		t.Fatal(err)
	}
	admin := e.login("admin@example.com")
	member := e.invite(admin, "member@example.com")

	file := filepath.Join(e.root, "shop.db")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w := e.call("POST", "/api/connections", map[string]any{
		"name": "shop", "driver": "sqlite", "database": file,
		"profiles": []map[string]any{
			{"name": "ro", "readOnly": true},
			{"name": "rw"},
		},
	}, admin)
	if w.Code != http.StatusCreated {
		t.Fatalf("connection: %d %s", w.Code, w.Body)
	}
	connID := decode(t, w)["connection"].(map[string]any)["id"].(string)

	// Every function the way US-DBS1.3.2 maps it to a profile: reads on ro,
	// writes and DDL on rw. A role can name both profiles in two grants.
	readFns := []string{"browse", "query", "monitor", "export", "compare", "dump"}
	writeFns := []string{"write", "ddl", "import", "dataops", "terminate"}
	grants := func(without string) []map[string]any {
		keep := func(in []string) []string {
			out := make([]string, 0, len(in))
			for _, f := range in {
				if f != without {
					out = append(out, f)
				}
			}
			return out
		}
		out := []map[string]any{}
		if r := keep(readFns); len(r) > 0 {
			out = append(out, map[string]any{"connection": connID, "databases": []string{"*"}, "functions": r, "profile": "ro"})
		}
		if wr := keep(writeFns); len(wr) > 0 {
			out = append(out, map[string]any{"connection": connID, "databases": []string{"*"}, "functions": wr, "profile": "rw"})
		}
		return out
	}
	role := func(name, without string) string {
		w := e.call("POST", "/api/roles", map[string]any{"name": name, "grants": grants(without)}, admin)
		if w.Code != http.StatusCreated {
			t.Fatalf("role %s: %d %s", name, w.Code, w.Body)
		}
		return decode(t, w)["role"].(map[string]any)["id"].(string)
	}
	assign := func(roleID string, s *session) {
		w := e.call("POST", "/api/roles/"+roleID+"/assignments", map[string]string{"userId": s.user["id"].(string)}, admin)
		if w.Code != http.StatusOK {
			t.Fatalf("assign: %d %s", w.Code, w.Body)
		}
	}
	all := e.invite(admin, "all@example.com")
	assign(role("all-functions", ""), all)
	missing := map[string]*session{}
	for _, f := range authz.All {
		u := e.invite(admin, "without-"+string(f)+"@example.com")
		assign(role("without-"+string(f), string(f)), u)
		missing[string(f)] = u
	}

	e.srv.Handle(web.Route{ID: "API-TEST-MATRIX", Pattern: "POST /api/test/matrix", Function: "query", Access: web.AccessFunction}, http.HandlerFunc(e.gate))

	for _, rt := range e.srv.Routes() {
		if rt.ID == "API-SYS-HEALTH" {
			// AC1 excludes healthz from the audit log, so there is no row to count.
			if w := e.call("GET", "/healthz", nil, nil); w.Code != http.StatusOK {
				t.Errorf("healthz: %d %s", w.Code, w.Body)
			}
			continue
		}
		if rt.ID == "API-WS-EVENTS" {
			// /ws needs a WebSocket handshake and an Origin; its access rules
			// are proved by TestWSEventsOriginSessionAndIsolation.
			if w := e.call("GET", "/ws", nil, nil); w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
				t.Errorf("API-WS-EVENTS anonymous: %d", w.Code)
			}
			if w := e.call("GET", "/ws", nil, e.login("member@example.com")); w.Code != http.StatusForbidden {
				t.Errorf("API-WS-EVENTS without an Origin: %d", w.Code)
			}
			continue
		}
		method, path := routePath(rt)
		body := e.bodyFor(rt, connID)
		denied := func(who string, s *session) {
			before := auditCount(t, st, rt.ID, "denied")
			w := e.call(method, path, body, s)
			if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
				t.Errorf("%s as %s: status %d, want 401 or 403 (%s)", rt.ID, who, w.Code, w.Body)
			}
			if after := auditCount(t, st, rt.ID, "denied"); after != before+1 {
				t.Errorf("%s as %s: denied audit rows %d -> %d", rt.ID, who, before, after)
			}
		}
		allowed := func(who string, s *session) {
			if w := e.call(method, path, body, s); w.Code == http.StatusForbidden {
				t.Errorf("%s as %s: got 403 (%s)", rt.ID, who, w.Body)
			}
		}
		switch rt.Access {
		case web.AccessPublic:
			before := auditCount(t, st, rt.ID, "")
			if w := e.call(method, path, body, nil); w.Code == http.StatusUnauthorized || w.Code == http.StatusForbidden {
				t.Errorf("%s public: status %d", rt.ID, w.Code)
			}
			after := auditCount(t, st, rt.ID, "")
			if rt.Quiet {
				// A quiet route reads or polls: a successful call writes no row.
				if after != before {
					t.Errorf("%s public quiet: audit rows %d -> %d", rt.ID, before, after)
				}
			} else if after != before+1 {
				t.Errorf("%s public: audit rows %d -> %d", rt.ID, before, after)
			}
		case web.AccessUser:
			denied("anonymous", nil)
			allowed("a signed-in user", e.login("admin@example.com"))
		case web.AccessAdmin:
			denied("anonymous", nil)
			denied("member", member)
			allowed("admin", admin)
		case web.AccessFunction:
			denied("anonymous", nil)
			denied("member", member)
			if missing[rt.Function] == nil {
				t.Errorf("%s declares function %q, which no user misses", rt.ID, rt.Function)
				continue
			}
			denied("without "+rt.Function, missing[rt.Function])
			allowed("all functions", all)
		default:
			t.Errorf("%s has no declared access level", rt.ID)
		}
	}
}

func backends() []string {
	out := []string{"sqlite"}
	if os.Getenv("TEST_DATABASE_URL") != "" {
		out = append(out, "postgres")
	}
	return out
}

func openStore(t *testing.T, backend string) *store.Store {
	t.Helper()
	ctx := context.Background()
	if backend == "sqlite" {
		s, err := store.Open(ctx, store.Options{DataDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	raw := os.Getenv("TEST_DATABASE_URL")
	admin, err := sql.Open("pgx", raw)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("dbs_matrix_%d", time.Now().UnixNano())
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		admin.Exec("DROP SCHEMA " + schema + " CASCADE")
		admin.Close()
	})
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	s, err := store.Open(ctx, store.Options{DatabaseURL: u.String()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestAuthzMatrix(t *testing.T) {
	for _, backend := range backends() {
		t.Run(backend, func(t *testing.T) {
			runMatrix(t, openStore(t, backend))
		})
	}
}

func TestRouteDeclarations(t *testing.T) {
	e := newEnv(t, openStore(t, "sqlite"))
	routes := e.srv.Routes()
	if len(routes) == 0 {
		t.Fatal("the router declares no route")
	}
	for _, rt := range routes {
		if !web.ValidAPIID(rt.ID) {
			t.Errorf("route %q (%s) has no API-… ID", rt.ID, rt.Pattern)
		}
		if rt.Pattern == "" {
			t.Errorf("route %q has no pattern", rt.ID)
		}
	}

	e.srv.Handle(web.Route{ID: "not-an-api-id", Pattern: "GET /api/test/undeclared"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		replyOK(w, map[string]bool{"ok": true})
	}))
	if w := e.call("GET", "/api/test/undeclared", nil, nil); w.Code != http.StatusForbidden {
		t.Fatalf("undeclared route: %d %s", w.Code, w.Body)
	}
	if w := e.call("GET", "/api/definitely-missing", nil, nil); w.Code != http.StatusForbidden {
		t.Fatalf("unknown /api path: %d %s", w.Code, w.Body)
	}
}
