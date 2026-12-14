// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/web"
)

// US-P4.1.1: the server-wide share switch and the share / share_public
// functions of a role. The create and open endpoints of US-P4.2.x call the
// guards first; these gate routes run only the guards.

func registerShareGates(e *env) {
	e.srv.Handle(web.Route{ID: "API-SHARE-GATE-CREATE", Pattern: "POST /api/share/gate/create", Access: web.AccessUser},
		e.api.guarded(true, func(w http.ResponseWriter, r *http.Request, s sessionCtx) {
			var in struct {
				Connection string `json:"connection"`
				Public     bool   `json:"public"`
			}
			if !readJSON(w, r, &in) {
				return
			}
			if e.api.authorizeShareCreate(w, r, s, in.Connection, in.Public) {
				writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			}
		}))
	e.srv.Handle(web.Route{ID: "API-SHARE-GATE-OPEN", Pattern: "POST /api/share/gate/open", Access: web.AccessPublic},
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Owner      string `json:"owner"`
				Connection string `json:"connection"`
				Public     bool   `json:"public"`
			}
			if !readJSON(w, r, &in) {
				return
			}
			if e.api.authorizeShareOpen(w, r, in.Owner, in.Connection, in.Public) {
				writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			}
		}))
}

type shareFixture struct {
	e                   *env
	admin, member       *session
	memberID            string
	staging, production string
}

func newShareFixture(t *testing.T) *shareFixture {
	t.Helper()
	return newShareFixtureAt(t, t.TempDir())
}

// newShareFixtureAt keeps the server's data in dataDir: a second server on it
// is the first one after a restart (US-P4.2.1 AC5).
func newShareFixtureAt(t *testing.T, dataDir string) *shareFixture {
	t.Helper()
	e, root := newConnEnvAt(t, dataDir)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	member := e.inviteAndAccept(admin, "member@example.com")
	registerShareGates(e)
	return &shareFixture{
		e: e, admin: admin, member: member, memberID: member.user["id"].(string),
		staging:    createShareConn(t, e, admin, root, "staging"),
		production: createShareConn(t, e, admin, root, "production"),
	}
}

func createShareConn(t *testing.T, e *env, admin *session, root, name string) string {
	t.Helper()
	file := filepath.Join(root, name+".db")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return createConnection(t, e, admin, map[string]any{
		"name": name, "driver": "sqlite", "database": file,
		"profiles": []map[string]any{{"name": "ro", "user": name + "_ro", "secret": "ro-secret", "readOnly": true}},
	})["id"].(string)
}

// giveRole creates a role with grants and assigns it to the member.
func (f *shareFixture) giveRole(t *testing.T, name string, grants ...map[string]any) string {
	t.Helper()
	id := makeRole(t, f.e, f.admin, name, grants...)["id"].(string)
	if w := f.e.request("POST", "/api/roles/"+id+"/assignments", map[string]string{"userId": f.memberID}, f.admin, nil); w.Code != http.StatusOK {
		t.Fatalf("assign %s: %d %s", name, w.Code, w.Body)
	}
	return id
}

func (f *shareFixture) setSwitch(t *testing.T, on bool) {
	t.Helper()
	w := f.e.request("PUT", "/api/share/settings", map[string]bool{"enabled": on}, f.admin, nil)
	if w.Code != http.StatusOK || decode(t, w)["enabled"] != on {
		t.Fatalf("switch %v: %d %s", on, w.Code, w.Body)
	}
}

func (f *shareFixture) create(conn string, public bool) int {
	return f.e.request("POST", "/api/share/gate/create", map[string]any{"connection": conn, "public": public}, f.member, nil).Code
}

func (f *shareFixture) open(conn string, public bool) int {
	return f.e.request("POST", "/api/share/gate/open", map[string]any{"owner": f.memberID, "connection": conn, "public": public}, nil, nil).Code
}

func (f *shareFixture) shareEnabled(t *testing.T) any {
	t.Helper()
	return decode(t, f.e.request("GET", "/api/me/permissions", nil, f.member, nil))["shareEnabled"]
}

// AC1: with the switch off the web hides Share (API-PERM-ME says so) and
// creating a share answers 403, even with the share function granted.
func TestShareSwitchOffDenies(t *testing.T) {
	f := newShareFixture(t)
	f.giveRole(t, "sharers", roleGrant(f.staging, []string{"*"}, []string{"browse", "query", "share"}, "ro"))

	if got := decode(t, f.e.request("GET", "/api/share/settings", nil, f.admin, nil))["enabled"]; got != false {
		t.Fatalf("the switch starts %v, want off", got)
	}
	if got := f.shareEnabled(t); got != false {
		t.Fatalf("API-PERM-ME shareEnabled with the switch off: %v", got)
	}
	if c := f.create(f.staging, false); c != http.StatusForbidden {
		t.Fatalf("create with the switch off: %d, want 403", c)
	}

	f.setSwitch(t, true)
	if got := f.shareEnabled(t); got != true {
		t.Fatalf("API-PERM-ME shareEnabled with the switch on: %v", got)
	}
	if c := f.create(f.staging, false); c != http.StatusOK {
		t.Fatalf("create with the switch on: %d, want 200", c)
	}

	// Only an admin flips the switch.
	if w := f.e.request("PUT", "/api/share/settings", map[string]bool{"enabled": false}, f.member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("a member flipped the switch: %d %s", w.Code, w.Body)
	}
}

// AC2: share_public on staging but not on production: a public link on
// staging is allowed, on production it answers 403.
func TestSharePublicPerConnection(t *testing.T) {
	f := newShareFixture(t)
	f.giveRole(t, "mixed",
		roleGrant(f.staging, []string{"*"}, []string{"query", "share_public"}, "ro"),
		roleGrant(f.production, []string{"*"}, []string{"query", "share"}, "ro"),
	)
	f.setSwitch(t, true)

	if c := f.create(f.staging, true); c != http.StatusOK {
		t.Fatalf("public on staging: %d, want 200", c)
	}
	if c := f.create(f.production, true); c != http.StatusForbidden {
		t.Fatalf("public on production: %d, want 403", c)
	}
	if c := f.create(f.production, false); c != http.StatusOK {
		t.Fatalf("private on production: %d, want 200", c)
	}
	if c := f.create(f.staging, false); c != http.StatusOK {
		t.Fatalf("private on staging (share_public covers it): %d, want 200", c)
	}
}

// AC3: no built-in preset of API-ROLE-LIST holds share_public.
func TestSharePresetsLackSharePublic(t *testing.T) {
	f := newShareFixture(t)
	seen := map[string]bool{}
	for _, x := range decode(t, f.e.request("GET", "/api/roles", nil, f.admin, nil))["templates"].([]any) {
		m := x.(map[string]any)
		name := m["name"].(string)
		seen[name] = true
		for _, fn := range jsonStrings(m["functions"]) {
			if fn == "share_public" {
				t.Errorf("preset %s holds share_public", name)
			}
		}
	}
	if !seen["viewer"] || !seen["editor"] {
		t.Fatalf("presets: %v", seen)
	}
}

// AC4: turning the switch off or taking the sharer's grant away makes their
// links answer 404 at the next open.
func TestShareLinksEndWhenRevoked(t *testing.T) {
	f := newShareFixture(t)
	roleID := f.giveRole(t, "sharers", roleGrant(f.staging, []string{"*"}, []string{"query", "share_public"}, "ro"))
	f.setSwitch(t, true)
	if c := f.open(f.staging, true); c != http.StatusOK {
		t.Fatalf("open: %d, want 200", c)
	}

	f.setSwitch(t, false)
	if c := f.open(f.staging, true); c != http.StatusNotFound {
		t.Fatalf("open with the switch off: %d, want 404", c)
	}
	f.setSwitch(t, true)
	if c := f.open(f.staging, true); c != http.StatusOK {
		t.Fatalf("open with the switch back on: %d, want 200", c)
	}

	w := f.e.request("PUT", "/api/roles/"+roleID, map[string]any{"name": "sharers", "grants": []map[string]any{
		roleGrant(f.staging, []string{"*"}, []string{"query"}, "ro"),
	}}, f.admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("take the grant away: %d %s", w.Code, w.Body)
	}
	for _, public := range []bool{true, false} {
		if c := f.open(f.staging, public); c != http.StatusNotFound {
			t.Fatalf("open (public=%v) after the grant went: %d, want 404", public, c)
		}
	}
}

// AC5: flipping the switch and changing share grants each write an audit row
// with the admin and the change.
func TestShareChangesAudited(t *testing.T) {
	f := newShareFixture(t)
	f.setSwitch(t, true)
	f.setSwitch(t, false)
	for _, want := range []string{"share switch: off -> on", "share switch: on -> off"} {
		shareAuditRow(t, f.e, "API-SHARE-SETTINGS", want)
	}

	role := makeRole(t, f.e, f.admin, "readers", roleGrant(f.staging, []string{"*"}, []string{"query"}, "ro"))
	w := f.e.request("PUT", "/api/roles/"+role["id"].(string), map[string]any{"name": "readers", "grants": []map[string]any{
		roleGrant(f.staging, []string{"*"}, []string{"query", "share_public"}, "ro"),
	}}, f.admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("grant share_public: %d %s", w.Code, w.Body)
	}
	shareAuditRow(t, f.e, "API-ROLE-SAVE", "+share_public on "+f.staging)

	if w := f.e.request("DELETE", "/api/roles/"+role["id"].(string), nil, f.admin, nil); w.Code != http.StatusOK {
		t.Fatalf("delete role: %d %s", w.Code, w.Body)
	}
	shareAuditRow(t, f.e, "API-ROLE-DELETE", "-share_public on "+f.staging)
}

func shareAuditRow(t *testing.T, e *env, apiID, change string) audit.Entry {
	t.Helper()
	for _, row := range auditRows(t, e, apiID) {
		if strings.Contains(row.Statement, change) {
			if row.UserEmail != "admin@example.com" {
				t.Fatalf("%s row for %q names %q, want the admin", apiID, change, row.UserEmail)
			}
			return row
		}
	}
	t.Fatalf("no %s audit row says %q", apiID, change)
	return audit.Entry{}
}
