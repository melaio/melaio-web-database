// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/melaio/melaio-web-db/internal/config"
	"github.com/melaio/melaio-web-db/internal/ops"
)

func sideMap(conn string) map[string]any {
	return map[string]any{"conn": conn, "schema": "main"}
}

func uploadForTest(t *testing.T, e *env, s *session, name string, data []byte) string {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/files", &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.AddCookie(s.cookie)
	r.Header.Set(CSRFHeader, s.csrf)
	w := httptest.NewRecorder()
	e.srv.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	return decode(t, w)["fileId"].(string)
}

func downloadForTest(t *testing.T, e *env, s *session, id string) []byte {
	t.Helper()
	w := e.request("GET", "/api/files/"+id, nil, s, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("download %s: %d %s", id, w.Code, w.Body)
	}
	return w.Body.Bytes()
}

func TestDBExportDownloadAndOwnership(t *testing.T) {
	f := newDBFixture(t, 0)
	w := f.call(t, f.member, "export", map[string]any{"connection": f.connID, "schema": "main", "table": "widget", "format": "csv"})
	if w.Code != http.StatusOK {
		t.Fatalf("export: %d %s", w.Code, w.Body)
	}
	var res map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	fileID, _ := res["fileId"].(string)
	if fileID == "" {
		t.Fatalf("no fileId: %s", w.Body)
	}
	if rows, _ := res["rows"].(float64); rows != 5 {
		t.Fatalf("rows = %v", res["rows"])
	}
	data := downloadForTest(t, f.e, f.member, fileID)
	if !strings.Contains(string(data), "alpha") {
		t.Fatalf("csv: %q", data)
	}
	other := f.invite(t, "other@example.com")
	if w := f.e.request("GET", "/api/files/"+fileID, nil, other, nil); w.Code != http.StatusNotFound {
		t.Fatalf("another user's file: %d %s", w.Code, w.Body)
	}
	if w := f.call(t, f.member, "export-progress", map[string]any{"token": res["token"]}); w.Code != http.StatusOK {
		t.Fatalf("export-progress: %d %s", w.Code, w.Body)
	}
}

func TestDBImportXLSX(t *testing.T) {
	f := newDBFixture(t, 0)
	w := f.call(t, f.member, "export", map[string]any{"connection": f.connID, "schema": "main", "table": "widget", "format": "xlsx"})
	if w.Code != http.StatusOK {
		t.Fatalf("export xlsx: %d %s", w.Code, w.Body)
	}
	var exported map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &exported); err != nil {
		t.Fatal(err)
	}
	fileID := uploadForTest(t, f.e, f.member, "widgets.xlsx", downloadForTest(t, f.e, f.member, exported["fileId"].(string)))

	w = f.call(t, f.member, "import-preview", map[string]any{"connection": f.connID, "fileId": fileID})
	if w.Code != http.StatusOK {
		t.Fatalf("import-preview: %d %s", w.Code, w.Body)
	}
	var pv struct {
		Columns     []string `json:"columns"`
		Types       []string `json:"types"`
		Fingerprint string   `json:"fingerprint"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &pv); err != nil {
		t.Fatal(err)
	}
	if len(pv.Columns) != 2 || pv.Fingerprint == "" {
		t.Fatalf("preview: %s", w.Body)
	}
	cols := make([]map[string]any, len(pv.Columns))
	for i, name := range pv.Columns {
		col := map[string]any{"source": i, "name": name}
		if i < len(pv.Types) {
			col["type"] = pv.Types[i]
		}
		if name == "id" {
			col["key"] = true
		}
		cols[i] = col
	}
	w = f.call(t, f.member, "import", map[string]any{
		"connection": f.connID, "fileId": fileID, "schema": "main", "table": "widget_copy",
		"create": true, "fingerprint": pv.Fingerprint, "columns": cols,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("import: %d %s", w.Code, w.Body)
	}
	w = f.call(t, f.member, "rows", map[string]any{"connection": f.connID, "schema": "main", "table": "widget_copy", "limit": 10})
	if w.Code != http.StatusOK {
		t.Fatalf("rows: %d %s", w.Code, w.Body)
	}
	var read map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &read); err != nil {
		t.Fatal(err)
	}
	if rows, _ := read["rows"].([]any); len(rows) != 5 {
		t.Fatalf("imported rows: %v", read["rows"])
	}
}

func TestDBMaskPreview(t *testing.T) {
	f := newDBFixture(t, 0)
	w := f.call(t, f.member, "generate-mask-key", map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("generate-mask-key: %d %s", w.Code, w.Body)
	}
	ref := decode(t, w)["ref"].(string)
	w = f.call(t, f.member, "analyze-mask", map[string]any{
		"side":   map[string]any{"conn": f.connID, "schema": "main"},
		"tables": []string{"widget"},
		"recipe": map[string]any{"schema": "main", "keyRef": ref, "rules": []map[string]any{
			{"table": "widget", "column": "name", "kind": "token", "domain": "person.name", "length": 8},
		}},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("analyze-mask: %d %s", w.Code, w.Body)
	}
	var analyzed map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &analyzed); err != nil {
		t.Fatal(err)
	}
	if analyzed["planId"] == nil {
		t.Fatalf("mask plan blocked: %s", w.Body)
	}
	w = f.call(t, f.member, "preview-mask", map[string]any{"planId": analyzed["planId"], "digest": analyzed["digest"], "rowsPerTable": 2})
	if w.Code != http.StatusOK {
		t.Fatalf("preview-mask: %d %s", w.Code, w.Body)
	}
	var preview struct {
		Complete bool  `json:"complete"`
		Tables   []any `json:"tables"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.Complete || len(preview.Tables) != 1 {
		t.Fatalf("preview: %s", w.Body)
	}
}

func TestDBOperationOwnershipAndCancel(t *testing.T) {
	f := newDBFixture(t, 0)
	userID := f.member.user["id"].(string)
	var cancelled atomic.Bool
	h, started, err := f.e.api.ops.StartRun(ops.Run{
		UserID: userID, Kind: "transfer", PlanID: "plan", Digest: "digest",
		State: ops.StateRunning, Phase: "running", CreatedAt: time.Now().UnixMilli(),
		Tables: []ops.TableProgress{}, Issues: []ops.Issue{},
	})
	if err != nil || !started {
		t.Fatalf("start: %v started=%v", err, started)
	}
	h.SetCancel(func() {
		cancelled.Store(true)
		h.Update(func(r *ops.Run) { r.State = ops.StateCancelled; r.Phase = "cancelled" })
	})
	body := map[string]any{"id": h.Snapshot().ID}
	if w := f.call(t, f.member, "operation", body); w.Code != http.StatusOK {
		t.Fatalf("owner operation: %d %s", w.Code, w.Body)
	}
	other := f.invite(t, "other@example.com")
	if w := f.call(t, other, "operation", body); w.Code != http.StatusNotFound {
		t.Fatalf("another user's operation: %d %s", w.Code, w.Body)
	}
	if w := f.call(t, f.admin, "operation", body); w.Code != http.StatusOK {
		t.Fatalf("admin operation: %d %s", w.Code, w.Body)
	}
	if w := f.call(t, other, "cancel-operation", body); w.Code != http.StatusNotFound {
		t.Fatalf("another user's cancel: %d %s", w.Code, w.Body)
	}
	if w := f.call(t, f.member, "cancel-operation", body); w.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", w.Code, w.Body)
	}
	if !cancelled.Load() {
		t.Fatal("the run's cancel function did not run")
	}
	w := f.call(t, f.member, "operation", body)
	if got := decode(t, w)["state"]; got != string(ops.StateCancelled) {
		t.Fatalf("state after cancel = %v", got)
	}
	w = f.call(t, f.member, "operation-runs", map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("operation-runs: %d %s", w.Code, w.Body)
	}
	var runs []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &runs); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, run := range runs {
		if run["id"] == body["id"] {
			found = true
		}
	}
	if !found {
		t.Fatalf("the run is not listed: %s", w.Body)
	}
}

func TestDBTwoSideAuthz(t *testing.T) {
	f := newDBFixture(t, 0)
	fileB := filepath.Join(f.root, "shopb.db")
	if err := os.WriteFile(fileB, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	connB := createConnection(t, f.e, f.admin, map[string]any{
		"name": "shopb", "driver": "sqlite", "database": fileB,
		"profiles": []map[string]any{{"name": "ro", "readOnly": true}, {"name": "rw"}},
	})
	b := connB["id"].(string)
	readFns := []string{"browse", "query", "export", "monitor", "compare", "dump"}
	writeFns := []string{"write", "ddl", "import", "dataops", "terminate"}

	onlyA := makeRole(t, f.e, f.admin, "only-a",
		roleGrant(f.connID, []string{"*"}, readFns, "ro"),
		roleGrant(f.connID, []string{"*"}, writeFns, "rw"))
	u := f.e.inviteAndAccept(f.admin, "only-a@example.com")
	assignRole(t, f.e, f.admin, onlyA["id"].(string), u)
	transfer := map[string]any{"src": sideMap(f.connID), "dst": sideMap(b), "structure": true, "data": false}
	if w := f.e.request("POST", "/api/db/transfer", transfer, u, nil); w.Code != http.StatusForbidden {
		t.Fatalf("transfer with no grant on the target: %d %s", w.Code, w.Body)
	}
	if w := f.e.request("POST", "/api/db/analyze-transfer", map[string]any{"src": sideMap(f.connID), "dst": sideMap(b), "tables": []any{}}, u, nil); w.Code != http.StatusForbidden {
		t.Fatalf("analyze with no grant on the target: %d %s", w.Code, w.Body)
	}

	noExport := makeRole(t, f.e, f.admin, "no-export-src",
		roleGrant(f.connID, []string{"*"}, []string{"dataops"}, "rw"),
		roleGrant(b, []string{"*"}, []string{"write", "ddl"}, "rw"))
	u2 := f.e.inviteAndAccept(f.admin, "no-export@example.com")
	assignRole(t, f.e, f.admin, noExport["id"].(string), u2)
	if w := f.e.request("POST", "/api/db/transfer", transfer, u2, nil); w.Code != http.StatusForbidden {
		t.Fatalf("transfer without export on the source: %d %s", w.Code, w.Body)
	}
}

func TestDBRecipePerUserAndRecheck(t *testing.T) {
	f := newDBFixture(t, 0)
	fileB := filepath.Join(f.root, "shopb.db")
	if err := os.WriteFile(fileB, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	connB := createConnection(t, f.e, f.admin, map[string]any{
		"name": "shopb", "driver": "sqlite", "database": fileB,
		"profiles": []map[string]any{{"name": "ro", "readOnly": true}, {"name": "rw"}},
	})
	b := connB["id"].(string)
	readFns := []string{"browse", "query", "export", "monitor", "compare", "dump"}
	writeFns := []string{"write", "ddl", "import", "dataops", "terminate"}
	role := makeRole(t, f.e, f.admin, "both-sides",
		roleGrant(f.connID, []string{"*"}, readFns, "ro"),
		roleGrant(f.connID, []string{"*"}, writeFns, "rw"),
		roleGrant(b, []string{"*"}, readFns, "ro"),
		roleGrant(b, []string{"*"}, writeFns, "rw"))
	user := f.e.inviteAndAccept(f.admin, "recipe@example.com")
	assignRole(t, f.e, f.admin, role["id"].(string), user)

	w := f.e.request("POST", "/api/db/recipes", map[string]any{
		"name": "copy", "kind": "transfer",
		"src":    map[string]any{"conn": f.connID, "schema": "main"},
		"dst":    map[string]any{"conn": b, "schema": "main"},
		"tables": []map[string]any{{"source": "widget", "target": "widget"}},
	}, user, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("save recipe: %d %s", w.Code, w.Body)
	}
	rec := decode(t, w)
	id := rec["id"].(string)
	other := f.invite(t, "other@example.com")
	if w := f.e.request("GET", "/api/db/recipes/"+id, nil, other, nil); w.Code != http.StatusNotFound {
		t.Fatalf("another user's recipe: %d %s", w.Code, w.Body)
	}

	if w := f.e.request("DELETE", "/api/roles/"+role["id"].(string)+"/assignments", map[string]string{"userId": user.user["id"].(string)}, f.admin, nil); w.Code != http.StatusOK {
		t.Fatalf("unassign: %d %s", w.Code, w.Body)
	}
	w = f.e.request("POST", "/api/db/analyze-transfer", map[string]any{
		"src": sideMap(f.connID), "dst": sideMap(b), "tables": []any{},
		"recipeId": id, "recipeRevision": rec["revision"],
	}, user, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("running a recipe after the grant was removed: %d %s", w.Code, w.Body)
	}
}

func TestDBDumpPostgres(t *testing.T) {
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	port := 5432
	if p := u.Port(); p != "" {
		if port, err = strconv.Atoi(p); err != nil {
			t.Fatal(err)
		}
	}
	dbname := strings.TrimPrefix(u.Path, "/")
	if dbname == "" {
		dbname = "postgres"
	}
	var user, password string
	if u.User != nil {
		user = u.User.Username()
		password, _ = u.User.Password()
	}
	e := newEnv(t, &config.Config{MasterKey: bytes.Repeat([]byte{8}, 32), SQLiteRoot: t.TempDir()})
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	conn := createConnection(t, e, admin, map[string]any{
		"name": "pg-dump", "driver": "postgres", "host": u.Hostname(), "port": port,
		"database": dbname, "params": u.RawQuery,
		"profiles": []map[string]any{
			{"name": "ro", "user": user, "secret": password, "readOnly": true},
			{"name": "rw", "user": user, "secret": password},
		},
	})
	c := conn["id"].(string)
	role := makeRole(t, e, admin, "all",
		roleGrant(c, []string{"*"}, []string{"browse", "query", "export", "compare", "dump"}, "ro"),
		roleGrant(c, []string{"*"}, []string{"write", "ddl", "import", "dataops"}, "rw"))
	member := e.inviteAndAccept(admin, "member@example.com")
	assignRole(t, e, admin, role["id"].(string), member)
	if w := e.request("POST", "/api/db/exec", map[string]any{"connection": c, "session": "dump", "database": dbname,
		"sql": "DROP TABLE IF EXISTS public.dbs_dump; CREATE TABLE public.dbs_dump (id int primary key, name text); INSERT INTO public.dbs_dump VALUES (1, 'a'), (2, 'b');"}, member, nil); w.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	w := e.request("POST", "/api/db/dump", map[string]any{"connection": c, "database": dbname, "schema": "public", "structure": true, "data": true}, member, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("dump: %d %s", w.Code, w.Body)
	}
	fileID := decode(t, w)["fileId"].(string)
	data := downloadForTest(t, e, member, fileID)
	if !bytes.Contains(data, []byte("CREATE TABLE")) {
		t.Fatalf("dump has no DDL: %.200s", data)
	}
}

func TestDBTransferPostgres(t *testing.T) {
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	port := 5432
	if p := u.Port(); p != "" {
		if port, err = strconv.Atoi(p); err != nil {
			t.Fatal(err)
		}
	}
	dbname := strings.TrimPrefix(u.Path, "/")
	if dbname == "" {
		dbname = "postgres"
	}
	var user, password string
	if u.User != nil {
		user = u.User.Username()
		password, _ = u.User.Password()
	}
	e := newEnv(t, &config.Config{MasterKey: bytes.Repeat([]byte{9}, 32), SQLiteRoot: t.TempDir()})
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	conn := createConnection(t, e, admin, map[string]any{
		"name": "pg-transfer", "driver": "postgres", "host": u.Hostname(), "port": port,
		"database": dbname, "params": u.RawQuery,
		"profiles": []map[string]any{
			{"name": "ro", "user": user, "secret": password, "readOnly": true},
			{"name": "rw", "user": user, "secret": password},
		},
	})
	c := conn["id"].(string)
	role := makeRole(t, e, admin, "all",
		roleGrant(c, []string{"*"}, []string{"browse", "query", "export", "compare", "dump"}, "ro"),
		roleGrant(c, []string{"*"}, []string{"write", "ddl", "import", "dataops"}, "rw"))
	member := e.inviteAndAccept(admin, "member@example.com")
	assignRole(t, e, admin, role["id"].(string), member)
	setup := "DROP SCHEMA IF EXISTS dbs_transfer_dst CASCADE;" +
		" CREATE SCHEMA dbs_transfer_dst;" +
		" DROP TABLE IF EXISTS public.dbs_transfer;" +
		" CREATE TABLE public.dbs_transfer (id int primary key, name text);" +
		" INSERT INTO public.dbs_transfer VALUES (1, 'a'), (2, 'b');" +
		" CREATE TABLE dbs_transfer_dst.dbs_transfer (id int primary key, name text);"
	if w := e.request("POST", "/api/db/exec", map[string]any{"connection": c, "session": "transfer", "database": dbname, "sql": setup}, member, nil); w.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	src := map[string]any{"conn": c, "database": dbname, "schema": "public"}
	dst := map[string]any{"conn": c, "database": dbname, "schema": "dbs_transfer_dst"}
	an := e.request("POST", "/api/db/analyze-transfer", map[string]any{
		"src": src, "dst": dst,
		"tables": []map[string]any{{"source": "dbs_transfer", "target": "dbs_transfer"}},
	}, member, nil)
	if an.Code != http.StatusOK {
		t.Fatalf("analyze: %d %s", an.Code, an.Body)
	}
	var plan map[string]any
	if err := json.Unmarshal(an.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	if plan["planId"] == nil {
		t.Fatalf("transfer plan blocked: %s", an.Body)
	}
	run := e.request("POST", "/api/db/start-operation", map[string]any{"planId": plan["planId"], "digest": plan["digest"]}, member, nil)
	if run.Code != http.StatusOK {
		t.Fatalf("start: %d %s", run.Code, run.Body)
	}
	id := decode(t, run)["id"].(string)
	op := map[string]any{}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		w := e.request("POST", "/api/db/operation", map[string]any{"id": id}, member, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("operation: %d %s", w.Code, w.Body)
		}
		op = decode(t, w)
		state, _ := op["state"].(string)
		if state == "succeeded" || state == "succeeded_with_warnings" || state == "failed" || state == "cancelled" || state == "outcome_unknown" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	state, _ := op["state"].(string)
	if state != "succeeded" && state != "succeeded_with_warnings" {
		t.Fatalf("operation ended %v: %v", op["state"], op["issues"])
	}
	w := e.request("POST", "/api/db/rows", map[string]any{"connection": c, "database": dbname, "schema": "dbs_transfer_dst", "table": "dbs_transfer", "limit": 10}, member, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("rows: %d %s", w.Code, w.Body)
	}
	var read map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &read); err != nil {
		t.Fatal(err)
	}
	if rows, _ := read["rows"].([]any); len(rows) != 2 {
		t.Fatalf("transferred rows: %v", read["rows"])
	}
}

func TestDBOpsProgressOnWS(t *testing.T) {
	ts := httptest.NewUnstartedServer(nil)
	origin := "http://" + ts.Listener.Addr().String()
	u, err := url.Parse(origin)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	e := newEnv(t, &config.Config{MasterKey: bytes.Repeat([]byte{6}, 32), SQLiteRoot: root, PublicURL: u})
	ts.Config.Handler = e.srv
	ts.Start()
	t.Cleanup(ts.Close)
	admin, connID, roleID := seedDB(t, e, root)
	member := e.inviteAndAccept(admin, "member@example.com")
	assignRole(t, e, admin, roleID, member)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	h := http.Header{}
	h.Set("Origin", origin)
	h.Set("Cookie", member.cookie.Name+"="+member.cookie.Value)
	c, _, err := websocket.Dial(ctx, "ws://"+ts.Listener.Addr().String()+"/ws", &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close(websocket.StatusNormalClosure, "")

	w := e.request("POST", "/api/db/export", map[string]any{"connection": connID, "schema": "main", "table": "widget", "format": "csv"}, member, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("export: %d %s", w.Code, w.Body)
	}
	m := readWSEvent(t, c, 3*time.Second)
	if m["apiId"] != "API-DB-EXPORT" {
		t.Fatalf("event: %v", m)
	}
}
