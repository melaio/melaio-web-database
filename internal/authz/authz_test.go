// SPDX-License-Identifier: Apache-2.0

package authz

import (
	"context"
	"reflect"
	"testing"

	"github.com/melaio/melaio-web-db/internal/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), store.Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func addUser(t *testing.T, st *store.Store, email string) store.User {
	t.Helper()
	u, err := st.CreateUser(context.Background(), email, "hash")
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func addConnection(t *testing.T, st *store.Store, id, name string, profiles ...string) {
	t.Helper()
	rows := make([]store.ProfileRow, 0, len(profiles))
	for _, p := range profiles {
		rows = append(rows, store.ProfileRow{ID: id + "-" + p, Name: p})
	}
	if err := st.CreateConnection(context.Background(), store.ConnectionRow{ID: id, Name: name, Driver: "postgres", Profiles: rows}); err != nil {
		t.Fatal(err)
	}
}

func addRole(t *testing.T, st *store.Store, id, name string, grants ...store.RoleGrantRow) {
	t.Helper()
	if err := st.CreateRole(context.Background(), store.RoleRow{ID: id, Name: name, Grants: grants}); err != nil {
		t.Fatal(err)
	}
}

// TestPermissionsUnion is the table for effective permissions: every role
// assigned to the user reaches them, and an identical grant collapses into
// one.
func TestPermissionsUnion(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	u := addUser(t, st, "u@example.com")
	other := addUser(t, st, "v@example.com")
	addConnection(t, st, "c1", "shop", "ro", "rw")
	addConnection(t, st, "c2", "analytics", "ro")
	addRole(t, st, "r1", "a-viewer", store.RoleGrantRow{ConnectionID: "c1", Databases: []string{"*"}, Functions: []string{"browse", "query", "monitor"}, Profile: "ro"})
	addRole(t, st, "r2", "b-writer", store.RoleGrantRow{ConnectionID: "c1", Databases: []string{"shop"}, Functions: []string{"write"}, Profile: "rw"})
	addRole(t, st, "r3", "c-monitor", store.RoleGrantRow{ConnectionID: "c2", Databases: []string{"*"}, Functions: []string{"monitor"}, Profile: "ro"})
	addRole(t, st, "r4", "d-viewer-again", store.RoleGrantRow{ConnectionID: "c1", Databases: []string{"*"}, Functions: []string{"browse", "query", "monitor"}, Profile: "ro"})
	for _, id := range []string{"r1", "r2", "r3", "r4"} {
		if err := st.AssignRoleToUser(ctx, id, u.ID); err != nil {
			t.Fatal(err)
		}
	}

	perms, err := Permissions(ctx, st, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(perms) != 3 {
		t.Fatalf("permissions: %+v", perms)
	}
	byRole := map[string]Permission{}
	for _, p := range perms {
		byRole[p.RoleID] = p
	}
	if p := byRole["r2"]; p.Profile != "rw" {
		t.Fatalf("the writer grant: %+v", p)
	}
	if p := byRole["r3"]; p.Connection != "c2" {
		t.Fatalf("the monitor grant: %+v", p)
	}
	if p := byRole["r1"]; p.Databases[0] != "*" || len(p.Functions) != 3 {
		t.Fatalf("the overlapping grant: %+v", p)
	}
	if _, ok := byRole["r4"]; ok {
		t.Fatalf("an identical grant did not collapse: %+v", perms)
	}
	if got, err := Permissions(ctx, st, other.ID); err != nil || len(got) != 0 {
		t.Fatalf("a user without a role: %v %v", got, err)
	}
}

// TestAdminPermissions: an admin needs no role — every profile of every
// connection carries every function, so reads and writes both find a profile.
func TestAdminPermissions(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	u, err := st.CreateUserWithPassword(ctx, "admin@example.com", "hash", true)
	if err != nil {
		t.Fatal(err)
	}
	addConnection(t, st, "c1", "shop", "ro", "rw")
	addConnection(t, st, "c2", "analytics", "ro")

	perms, err := Permissions(ctx, st, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(perms) != 3 {
		t.Fatalf("permissions: %+v", perms)
	}
	for _, p := range perms {
		if len(p.Functions) != len(All) || len(p.Databases) != 1 || p.Databases[0] != "*" {
			t.Fatalf("admin grant: %+v", p)
		}
	}
	profiles := []ProfileInfo{{Name: "ro", ReadOnly: true}, {Name: "rw"}}
	if d, ok := Choose(perms, "c1", "shop", Query, profiles); !ok || d.Profile != "ro" || !d.ReadOnly {
		t.Fatalf("admin read: %+v ok=%v", d, ok)
	}
	if d, ok := Choose(perms, "c1", "shop", Write, profiles); !ok || d.Profile != "rw" || d.ReadOnly {
		t.Fatalf("admin write: %+v ok=%v", d, ok)
	}
}

func TestChoose(t *testing.T) {
	perms := []Permission{
		{RoleName: "viewer", Connection: "c", Databases: []string{"*"}, Functions: []Function{Browse, Query, Monitor}, Profile: "ro"},
		{RoleName: "editor", Connection: "c", Databases: []string{"shop"}, Functions: []Function{Query, Write}, Profile: "rw"},
	}
	profiles := []ProfileInfo{{Name: "ro", ReadOnly: true}, {Name: "rw"}}
	tests := []struct {
		name, database string
		fn             Function
		want           string
		ok             bool
	}{
		{"SELECT runs as the read-only profile", "shop", Query, "ro", true},
		{"SELECT on a database only the viewer covers", "other", Query, "ro", true},
		{"UPDATE runs as the writable profile", "shop", Write, "rw", true},
		{"UPDATE outside the writable grant", "other", Write, "", false},
		{"browse prefers read-only", "shop", Browse, "ro", true},
		{"a function no grant names", "shop", DDL, "", false},
		{"the connection as a whole", "", Query, "ro", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d, ok := Choose(perms, "c", tc.database, tc.fn, profiles)
			if ok != tc.ok || d.Profile != tc.want {
				t.Fatalf("got %+v ok=%v, want %q ok=%v", d, ok, tc.want, tc.ok)
			}
		})
	}
	if _, ok := Choose([]Permission{{Connection: "c", Databases: []string{"*"}, Functions: []Function{Write}, Profile: "ro"}}, "c", "shop", Write, []ProfileInfo{{Name: "ro", ReadOnly: true}}); ok {
		t.Fatal("a read-only profile answered a write function")
	}
	if _, ok := Choose([]Permission{{Connection: "c", Databases: []string{"*"}, Functions: []Function{Query}, Profile: "gone"}}, "c", "", Query, []ProfileInfo{{Name: "ro", ReadOnly: true}}); ok {
		t.Fatal("a grant named a missing profile")
	}
}

func TestTemplates(t *testing.T) {
	byName := map[string][]Function{}
	for _, tm := range Templates {
		byName[tm.Name] = tm.Functions
	}
	if !reflect.DeepEqual(byName["viewer"], []Function{Browse, Query, Monitor}) {
		t.Fatalf("viewer: %v", byName["viewer"])
	}
	wantEditor := []Function{Browse, Query, Monitor, Write, Export, Import}
	if !reflect.DeepEqual(byName["editor"], wantEditor) {
		t.Fatalf("editor: %v", byName["editor"])
	}
	if !reflect.DeepEqual(byName["admin"], without(All, SharePublic)) {
		t.Fatalf("admin: %v", byName["admin"])
	}
	// US-P4.1.1 AC3: no built-in preset grants share_public.
	for name, fns := range byName {
		if includesFunction(fns, SharePublic) {
			t.Errorf("preset %s grants share_public: %v", name, fns)
		}
	}
}

// US-P4.1.1 AC2: share and share_public are granted per connection, and
// share_public also allows a private link.
func TestCanShare(t *testing.T) {
	perms := []Permission{
		{Connection: "staging", Databases: []string{"*"}, Functions: []Function{Query, SharePublic}, Profile: "ro"},
		{Connection: "production", Databases: []string{"shop"}, Functions: []Function{Query, Share}, Profile: "ro"},
		{Connection: "other", Databases: []string{"*"}, Functions: []Function{Query}, Profile: "ro"},
	}
	for _, tc := range []struct {
		conn   string
		public bool
		want   bool
	}{
		{"staging", true, true},
		{"staging", false, true},
		{"production", true, false},
		{"production", false, true},
		{"other", false, false},
		{"missing", false, false},
	} {
		if got := CanShare(perms, tc.conn, tc.public); got != tc.want {
			t.Errorf("CanShare(%s, public=%v) = %v, want %v", tc.conn, tc.public, got, tc.want)
		}
	}
}

func TestFilterDatabases(t *testing.T) {
	all := []string{"shop", "shop2", "other"}
	if got := FilterDatabases(all, []string{"shop"}); !reflect.DeepEqual(got, []string{"shop"}) {
		t.Fatalf("one database: %v", got)
	}
	if got := FilterDatabases(all, []string{"shop2", "other"}); !reflect.DeepEqual(got, []string{"shop2", "other"}) {
		t.Fatalf("two databases: %v", got)
	}
	if got := FilterDatabases(all, []string{"*"}); !reflect.DeepEqual(got, all) {
		t.Fatalf("every database: %v", got)
	}
	if got := FilterDatabases(all, nil); len(got) != 0 {
		t.Fatalf("no grant: %v", got)
	}
}
