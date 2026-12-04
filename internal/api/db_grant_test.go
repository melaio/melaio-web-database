// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"net/http"
	"testing"

	"github.com/melaio/melaio-web-db/internal/config"
)

// A request that names no database runs in the connection's own database: a
// grant that names other databases must not reach it through a blank one.
func TestBlankDatabaseIsTheConnectionsOwn(t *testing.T) {
	root := t.TempDir()
	e := newEnv(t, &config.Config{MasterKey: bytes.Repeat([]byte{7}, 32), SQLiteRoot: root, MaxRows: 100})
	admin, connID, _ := seedDB(t, e, root)
	member := e.inviteAndAccept(admin, "scoped@example.com")
	role := makeRole(t, e, admin, "elsewhere", roleGrant(connID, []string{"elsewhere"}, []string{"browse", "query", "ddl"}, "rw"))
	assignRole(t, e, admin, role["id"].(string), member)

	// Opening the connection only needs a browse grant on the connection itself.
	if w := e.request("POST", "/api/db/open", map[string]any{"connection": connID}, member, nil); w.Code != http.StatusOK {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	// A blank database is the connection's own, which this grant doesn't name.
	if w := e.request("POST", "/api/db/exec", map[string]any{"connection": connID, "session": "tab-1", "database": "", "sql": "SELECT 1"}, member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("exec with a blank database: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/db/run-script", map[string]any{"connection": connID, "database": "", "fileId": "missing"}, member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("run-script with a blank database: %d %s", w.Code, w.Body)
	}
}