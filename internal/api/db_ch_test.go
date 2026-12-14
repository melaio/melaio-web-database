// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"net/http"
	"testing"

	"github.com/melaio/melaio-web-db/internal/config"
)

// API-DB-CH-QUERYLOG is behind the Monitor grant: a member who can browse and
// query but not monitor gets a 403 (US-P2.3.1 AC3).
func TestCHQueryLogNeedsMonitor(t *testing.T) {
	root := t.TempDir()
	e := newEnv(t, &config.Config{MasterKey: bytes.Repeat([]byte{7}, 32), SQLiteRoot: root, MaxRows: 100})
	admin, connID, _ := seedDB(t, e, root)
	member := e.inviteAndAccept(admin, "dev@example.com")
	role := makeRole(t, e, admin, "reader", roleGrant(connID, []string{"*"}, []string{"browse", "query"}, "rw"))
	assignRole(t, e, admin, role["id"].(string), member)

	w := e.request("POST", "/api/db/ch/query-log", map[string]any{"connection": connID, "database": "main", "view": "history"}, member, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("query-log without monitor: %d %s", w.Code, w.Body)
	}
}
