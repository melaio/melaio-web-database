// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/web"
)

func createRoleShop(t *testing.T, e *env, admin *session, root string) string {
	t.Helper()
	file := filepath.Join(root, "shop.db")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	in := map[string]any{
		"name": "shop", "driver": "sqlite", "database": file,
		"profiles": []map[string]any{
			{"name": "ro", "user": "shop_ro", "secret": "ro-secret", "readOnly": true},
			{"name": "rw", "user": "shop_rw", "secret": "rw-secret"},
		},
	}
	return createConnection(t, e, admin, in)["id"].(string)
}

func roleGrant(connID string, databases, functions []string, profile string) map[string]any {
	return map[string]any{"connection": connID, "databases": databases, "functions": functions, "profile": profile}
}

func makeRole(t *testing.T, e *env, s *session, name string, grants ...map[string]any) map[string]any {
	t.Helper()
	w := e.request("POST", "/api/roles", map[string]any{"name": name, "grants": grants}, s, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create role %s: %d %s", name, w.Code, w.Body)
	}
	return decode(t, w)["role"].(map[string]any)
}

func jsonStrings(v any) []string {
	xs, _ := v.([]any)
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

func TestRoleCRUDAndTemplates(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	member := e.inviteAndAccept(admin, "member@example.com")
	connID := createRoleShop(t, e, admin, root)

	role := makeRole(t, e, admin, "viewer prod", roleGrant(connID, []string{"*"}, []string{"browse", "query", "monitor"}, "ro"))
	if role["name"] != "viewer prod" {
		t.Fatalf("role: %v", role)
	}
	grant := role["grants"].([]any)[0].(map[string]any)
	if strings.Join(jsonStrings(grant["databases"]), ",") != "*" || strings.Join(jsonStrings(grant["functions"]), ",") != "browse,query,monitor" || grant["profile"] != "ro" {
		t.Fatalf("grant: %v", grant)
	}

	list := decode(t, e.request("GET", "/api/roles", nil, admin, nil))
	if roles := list["roles"].([]any); len(roles) != 1 {
		t.Fatalf("roles: %v", roles)
	}
	templates := map[string][]string{}
	for _, x := range list["templates"].([]any) {
		m := x.(map[string]any)
		templates[m["name"].(string)] = jsonStrings(m["functions"])
	}
	if strings.Join(templates["viewer"], ",") != "browse,query,monitor" {
		t.Fatalf("viewer template: %v", templates["viewer"])
	}
	if strings.Join(templates["editor"], ",") != "browse,query,monitor,write,export,import" {
		t.Fatalf("editor template: %v", templates["editor"])
	}
	// Every function but share_public, which no preset grants (US-P4.1.1 AC3).
	if len(templates["admin"]) != len(authz.All)-1 {
		t.Fatalf("admin template: %v", templates["admin"])
	}

	id := role["id"].(string)
	w := e.request("PUT", "/api/roles/"+id, map[string]any{"name": "viewer staging", "grants": []map[string]any{
		roleGrant(connID, []string{"*"}, []string{"browse", "query", "monitor"}, "ro"),
		roleGrant(connID, []string{"analytics"}, []string{"write"}, "rw"),
	}}, admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
	if updated := decode(t, w)["role"].(map[string]any); updated["name"] != "viewer staging" || len(updated["grants"].([]any)) != 2 {
		t.Fatalf("updated: %v", updated)
	}

	bad := []struct {
		name string
		body map[string]any
	}{
		{"no grants", map[string]any{"name": "x"}},
		{"empty name", map[string]any{"name": " ", "grants": []map[string]any{roleGrant(connID, []string{"*"}, []string{"query"}, "ro")}}},
		{"unknown connection", map[string]any{"name": "x", "grants": []map[string]any{roleGrant("nope", []string{"*"}, []string{"query"}, "ro")}}},
		{"unknown profile", map[string]any{"name": "x", "grants": []map[string]any{roleGrant(connID, []string{"*"}, []string{"query"}, "nope")}}},
		{"unknown function", map[string]any{"name": "x", "grants": []map[string]any{roleGrant(connID, []string{"*"}, []string{"fly"}, "ro")}}},
		{"star mixed", map[string]any{"name": "x", "grants": []map[string]any{roleGrant(connID, []string{"*", "shop"}, []string{"query"}, "ro")}}},
	}
	for _, tc := range bad {
		if w := e.request("POST", "/api/roles", tc.body, admin, nil); w.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", tc.name, w.Code, w.Body)
		}
	}

	for _, w := range []*httptest.ResponseRecorder{
		e.request("GET", "/api/roles", nil, member, nil),
		e.request("POST", "/api/roles", map[string]any{"name": "x"}, member, nil),
		e.request("PUT", "/api/roles/"+id, map[string]any{"name": "x"}, member, nil),
		e.request("DELETE", "/api/roles/"+id, nil, member, nil),
	} {
		if w.Code != http.StatusForbidden {
			t.Fatalf("non-admin role call: %d %s", w.Code, w.Body)
		}
	}

	if w := e.request("DELETE", "/api/roles/"+id, nil, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if roles := decode(t, e.request("GET", "/api/roles", nil, admin, nil))["roles"].([]any); len(roles) != 0 {
		t.Fatalf("after delete: %v", roles)
	}
}

func TestRoleAssignmentsAndMyPermissions(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	member := e.inviteAndAccept(admin, "member@example.com")
	memberID := member.user["id"].(string)
	connID := createRoleShop(t, e, admin, root)

	viewer := makeRole(t, e, admin, "viewer", roleGrant(connID, []string{"*"}, []string{"browse", "query", "monitor"}, "ro"))
	writer := makeRole(t, e, admin, "editor", roleGrant(connID, []string{"shop"}, []string{"query", "write"}, "rw"))
	viewerID, writerID := viewer["id"].(string), writer["id"].(string)
	if w := e.request("POST", "/api/roles/"+viewerID+"/assignments", map[string]string{"userId": memberID}, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("assign user: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/roles/"+writerID+"/assignments", map[string]string{"userId": memberID}, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("assign writer: %d %s", w.Code, w.Body)
	}

	perms := decode(t, e.request("GET", "/api/me/permissions", nil, member, nil))["permissions"].([]any)
	if len(perms) != 2 {
		t.Fatalf("both grants must be listed: %v", perms)
	}
	byRole := map[string]map[string]any{}
	for _, x := range perms {
		m := x.(map[string]any)
		byRole[m["role"].(string)] = m
	}
	if p := byRole["viewer"]; p["profile"] != "ro" {
		t.Fatalf("the viewer grant: %v", p)
	}
	if p := byRole["editor"]; p["profile"] != "rw" {
		t.Fatalf("the writer grant: %v", p)
	}

	if w := e.request("DELETE", "/api/roles/"+writerID+"/assignments", map[string]string{"userId": memberID}, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("unassign: %d %s", w.Code, w.Body)
	}
	if perms := decode(t, e.request("GET", "/api/me/permissions", nil, member, nil))["permissions"].([]any); len(perms) != 1 {
		t.Fatalf("the next request must not see the removed role: %v", perms)
	}
	if w := e.request("DELETE", "/api/roles/"+writerID+"/assignments", map[string]string{"userId": memberID}, admin, nil); w.Code != http.StatusNotFound {
		t.Fatalf("unassign twice: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/roles/"+viewerID+"/assignments", map[string]string{}, admin, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("no target: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/roles/nope/assignments", map[string]string{"userId": memberID}, admin, nil); w.Code != http.StatusNotFound {
		t.Fatalf("unknown role: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/roles/"+viewerID+"/assignments", map[string]string{"userId": "nope"}, admin, nil); w.Code != http.StatusNotFound {
		t.Fatalf("unknown user: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/roles/"+viewerID+"/assignments", map[string]string{"userId": memberID}, member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin assign: %d %s", w.Code, w.Body)
	}
	// An admin is not limited by roles: every profile of every connection, every
	// database and every function, with no role assigned.
	adminPerms := decode(t, e.request("GET", "/api/me/permissions", nil, admin, nil))["permissions"].([]any)
	if len(adminPerms) != 2 {
		t.Fatalf("an admin's permissions: %v", adminPerms)
	}
	for _, x := range adminPerms {
		p := x.(map[string]any)
		if p["connection"] != connID {
			t.Fatalf("an admin's connection: %v", p)
		}
		dbs, _ := p["databases"].([]any)
		if len(dbs) != 1 || dbs[0] != "*" {
			t.Fatalf("an admin's databases: %v", p)
		}
		fns, _ := p["functions"].([]any)
		if len(fns) != len(authz.All) {
			t.Fatalf("an admin's functions: %v", p)
		}
	}
}

type gateRequest struct {
	Connection string `json:"connection"`
	Database   string `json:"database"`
	Function   string `json:"function"`
	SQL        string `json:"sql"`
}

func TestDBFunctionGateAndProfile(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	member := e.inviteAndAccept(admin, "member@example.com")
	memberID := member.user["id"].(string)
	connID := createRoleShop(t, e, admin, root)

	touched := false
	e.srv.Handle(web.Route{ID: "API-TEST-GATE", Pattern: "POST /api/test/gate", Function: "query", Access: web.AccessFunction}, e.api.guarded(false, func(w http.ResponseWriter, r *http.Request, s sessionCtx) {
		var in gateRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		d, ok := e.api.authorize(w, r, s, in.Connection, in.Database, authz.Function(in.Function), in.SQL)
		if !ok {
			return
		}
		touched = true
		writeJSON(w, http.StatusOK, map[string]any{"profile": d.Profile, "readOnly": d.ReadOnly})
	}))
	call := func(fn, sql string) *httptest.ResponseRecorder {
		return e.request("POST", "/api/test/gate", map[string]any{"connection": connID, "database": "main", "function": fn, "sql": sql}, member, nil)
	}

	w := call("query", "SELECT 1")
	if w.Code != http.StatusForbidden {
		t.Fatalf("without a grant: %d %s", w.Code, w.Body)
	}
	if m := decode(t, w); m["error"] != "forbidden" || m["function"] != "query" {
		t.Fatalf("body: %v", m)
	}
	if touched {
		t.Fatal("the DB handler ran without a grant")
	}

	viewer := makeRole(t, e, admin, "viewer", roleGrant(connID, []string{"*"}, []string{"browse", "query", "monitor"}, "ro"))
	editor := makeRole(t, e, admin, "editor", roleGrant(connID, []string{"*"}, []string{"browse", "query", "write"}, "rw"))
	for _, role := range []map[string]any{viewer, editor} {
		if w := e.request("POST", "/api/roles/"+role["id"].(string)+"/assignments", map[string]string{"userId": memberID}, admin, nil); w.Code != http.StatusOK {
			t.Fatalf("assign: %d %s", w.Code, w.Body)
		}
	}

	w = call("query", "SELECT 1")
	if w.Code != http.StatusOK || decode(t, w)["profile"] != "ro" {
		t.Fatalf("SELECT must run as ro: %d %s", w.Code, w.Body)
	}
	touched = false
	w = call("query", "UPDATE shop SET x = 1")
	if w.Code != http.StatusForbidden || decode(t, w)["function"] != "query" {
		t.Fatalf("a write through query: %d %s", w.Code, w.Body)
	}
	if touched {
		t.Fatal("the write statement reached the DB")
	}
	w = call("write", "UPDATE shop SET x = 1")
	if w.Code != http.StatusOK || decode(t, w)["profile"] != "rw" {
		t.Fatalf("UPDATE must run as rw: %d %s", w.Code, w.Body)
	}
}

func TestVisibleConnectionsFromRoles(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	member := e.inviteAndAccept(admin, "member@example.com")
	memberID := member.user["id"].(string)
	one := createConnection(t, e, admin, driverInput(t, root, "c-one", "postgres"))
	two := createConnection(t, e, admin, driverInput(t, root, "c-two", "postgres"))
	createConnection(t, e, admin, driverInput(t, root, "c-three", "postgres"))

	r1 := makeRole(t, e, admin, "one", roleGrant(one["id"].(string), []string{"*"}, []string{"browse"}, "ro"))
	r2 := makeRole(t, e, admin, "two", roleGrant(two["id"].(string), []string{"shop", "analytics"}, []string{"browse"}, "ro"))
	for _, role := range []map[string]any{r1, r2} {
		if w := e.request("POST", "/api/roles/"+role["id"].(string)+"/assignments", map[string]string{"userId": memberID}, admin, nil); w.Code != http.StatusOK {
			t.Fatalf("assign: %d %s", w.Code, w.Body)
		}
	}

	w := e.request("GET", "/api/connections", nil, member, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	body := w.Body.String()
	if strings.Contains(body, "\"host\"") || strings.Contains(body, "\"profiles\"") || strings.Contains(body, "\"ssh\"") {
		t.Fatalf("the member list leaks details: %s", body)
	}
	conns := decode(t, w)["connections"].([]any)
	if len(conns) != 2 {
		t.Fatalf("connections: %v", conns)
	}
	byID := map[string]map[string]any{}
	for _, x := range conns {
		m := x.(map[string]any)
		byID[m["id"].(string)] = m
	}
	if got := strings.Join(jsonStrings(byID[one["id"].(string)]["databases"]), ","); got != "*" {
		t.Fatalf("c-one databases: %q", got)
	}
	if got := strings.Join(jsonStrings(byID[two["id"].(string)]["databases"]), ","); got != "analytics,shop" {
		t.Fatalf("c-two databases: %q", got)
	}
}

func TestRoleRemovalClosesDBSessions(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	member := e.inviteAndAccept(admin, "member@example.com")
	memberID := member.user["id"].(string)
	connID := createRoleShop(t, e, admin, root)

	viewer := makeRole(t, e, admin, "viewer", roleGrant(connID, []string{"*"}, []string{"browse", "query"}, "ro"))
	viewerID := viewer["id"].(string)
	if w := e.request("POST", "/api/roles/"+viewerID+"/assignments", map[string]string{"userId": memberID}, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("assign: %d %s", w.Code, w.Body)
	}
	closed := 0
	opened := e.api.TrackDBSession(memberID, connID, "ro", func() error { closed++; return nil })
	defer opened.Close()

	if w := e.request("DELETE", "/api/roles/"+viewerID, nil, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("delete role: %d %s", w.Code, w.Body)
	}
	if closed != 1 {
		t.Fatalf("the session stayed open after its role went, closed=%d", closed)
	}
	if perms := decode(t, e.request("GET", "/api/me/permissions", nil, member, nil))["permissions"].([]any); len(perms) != 0 {
		t.Fatalf("permissions after the removal: %v", perms)
	}

	first := makeRole(t, e, admin, "first", roleGrant(connID, []string{"*"}, []string{"browse"}, "ro"))
	second := makeRole(t, e, admin, "second", roleGrant(connID, []string{"*"}, []string{"browse"}, "ro"))
	for _, role := range []map[string]any{first, second} {
		if w := e.request("POST", "/api/roles/"+role["id"].(string)+"/assignments", map[string]string{"userId": memberID}, admin, nil); w.Code != http.StatusOK {
			t.Fatalf("assign: %d %s", w.Code, w.Body)
		}
	}
	closed = 0
	opened = e.api.TrackDBSession(memberID, connID, "ro", func() error { closed++; return nil })
	defer opened.Close()
	if w := e.request("DELETE", "/api/roles/"+first["id"].(string), nil, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("delete first: %d %s", w.Code, w.Body)
	}
	if closed != 0 {
		t.Fatal("a session still granted by another role was closed")
	}
	if w := e.request("DELETE", "/api/roles/"+second["id"].(string), nil, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("delete second: %d %s", w.Code, w.Body)
	}
	if closed != 1 {
		t.Fatalf("the session outlived its last grant, closed=%d", closed)
	}
}
